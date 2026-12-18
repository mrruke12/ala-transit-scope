// Package desktop adapts the application service to Wails bindings.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mrruke12/ala-transit-scope/internal/analysis"
	"github.com/mrruke12/ala-transit-scope/internal/application"
	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
)

const (
	pageSize         = 32768
	progressInterval = 100 * time.Millisecond
)

// Session holds the lifecycle hooks; only Bridge is registered as a binding.
type Session struct {
	API       *Bridge
	directory string
	emit      func(context.Context, string, any)
	once      sync.Once
}

type Bridge struct {
	mu                                    sync.Mutex
	ctx                                   context.Context
	cancel                                context.CancelFunc
	service                               *application.Service
	metadata                              Metadata
	notify                                func(string, any)
	workers                               sync.WaitGroup
	started, domReady, readySent, closing bool
}

func NewSession(directory string, emit func(context.Context, string, any)) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{
		API:       &Bridge{ctx: ctx, cancel: cancel, metadata: Metadata{State: "loading"}},
		directory: directory, emit: emit,
	}
}

func (s *Session) Startup(runtimeCtx context.Context) {
	b := s.API
	b.mu.Lock()
	if b.started || b.closing {
		b.mu.Unlock()
		return
	}
	b.started = true
	if s.emit != nil {
		b.notify = func(name string, payload any) { s.emit(runtimeCtx, name, payload) }
	}
	b.workers.Add(1)
	b.mu.Unlock()

	go func() {
		defer b.workers.Done()
		d, diagnostics, err := loadDataset(s.directory)
		if err != nil {
			b.mu.Lock()
			b.metadata = Metadata{State: "failed", Error: err.Error()}
			b.mu.Unlock()
			return
		}
		walkIndex, err := loadWalking(b.ctx, s.directory)
		if err != nil {
			b.mu.Lock()
			b.metadata = Metadata{State: "failed", Error: err.Error()}
			b.mu.Unlock()
			return
		}
		limits := application.DefaultWalkingLimits()
		svc, err := application.NewWithWalking(d, walkIndex, config.Defaults(), limits)
		if err != nil {
			b.mu.Lock()
			b.metadata = Metadata{State: "failed", Error: err.Error()}
			b.mu.Unlock()
			return
		}
		meta := datasetMetadata(d, diagnostics)
		meta.Limits = Limits{
			MaxCells: analysis.MaxGridCells, MaxAreaSquareMeters: limits.MaxAreaSquareMeters,
			MaxResults: limits.MaxResults, MaxGraphEdges: limits.MaxGraphEdges, MemoryBytes: limits.MemoryBytes,
		}
		b.mu.Lock()
		if b.closing {
			b.mu.Unlock()
			_ = svc.Close(context.Background())
			return
		}
		b.service, b.metadata = svc, meta
		b.mu.Unlock()
		b.publishReady()
	}()
}

func (s *Session) DOMReady(_ context.Context) {
	b := s.API
	b.mu.Lock()
	b.domReady = true
	b.mu.Unlock()
	b.publishReady()
}

func (s *Session) Shutdown(_ context.Context) {
	s.once.Do(func() {
		b := s.API
		b.mu.Lock()
		b.closing = true
		b.cancel()
		svc := b.service
		b.mu.Unlock()
		if svc != nil {
			_ = svc.Close(context.Background())
		}
		b.workers.Wait()
	})
}

func (b *Bridge) publishReady() {
	b.mu.Lock()
	if b.closing || !b.domReady || b.readySent || b.metadata.State != "ready" || b.notify == nil {
		b.mu.Unlock()
		return
	}
	b.readySent = true
	notify, payload := b.notify, b.metadata
	b.mu.Unlock()
	notify("engine.ready", payload)
}

func (b *Bridge) GetMetadata() Metadata {
	b.mu.Lock()
	defer b.mu.Unlock()
	metadata := b.metadata
	metadata.Diagnostics = slices.Clone(metadata.Diagnostics)
	if metadata.Coverage != nil {
		coverage := *metadata.Coverage
		metadata.Coverage = &coverage
	}
	return metadata
}

func (b *Bridge) GetDefaultConfig() Config {
	return Config(config.Defaults())
}

func (b *Bridge) GetConfig() (ConfigSnapshot, error) {
	svc, err := b.getService()
	if err != nil {
		return ConfigSnapshot{}, err
	}
	settings, revision := svc.Config()
	return configSnapshot(settings, revision), nil
}

func (b *Bridge) UpdateConfig(settings Config) (ConfigSnapshot, error) {
	svc, err := b.getService()
	if err != nil {
		return ConfigSnapshot{}, err
	}
	cfg := config.UserConfig(settings)
	revision, err := svc.UpdateConfig(cfg)
	if err != nil {
		return ConfigSnapshot{}, err
	}
	return configSnapshot(cfg, revision), nil
}

func configSnapshot(settings config.UserConfig, revision uint64) ConfigSnapshot {
	return ConfigSnapshot{Settings: Config(settings), Revision: strconv.FormatUint(revision, 10)}
}

func (b *Bridge) StartAnalysis(request AnalysisRequest) (string, error) {
	if len(request.Targets) < 1 || len(request.Targets) > 3 {
		return "", errors.New("analysis requires one to three targets")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	svc, err := b.serviceLocked()
	if err != nil {
		return "", err
	}
	id, err := svc.Start(b.ctx, analysisInput(request))
	if err != nil {
		return "", err
	}
	b.workers.Add(1)
	go b.watch(svc, id)
	return strconv.FormatUint(uint64(id), 10), nil
}

func (b *Bridge) GetAnalysisStatus(id string) (JobStatus, error) {
	svc, key, err := b.job(id)
	if err != nil {
		return JobStatus{}, err
	}
	status, err := svc.Status(key)
	return statusDTO(status), err
}

func (b *Bridge) GetAnalysisResult(id string) (AnalysisResult, error) {
	svc, key, err := b.job(id)
	if err != nil {
		return AnalysisResult{}, err
	}
	status, err := svc.Status(key)
	if err != nil {
		return AnalysisResult{}, err
	}
	params, err := svc.Parameters(key)
	if err != nil {
		return AnalysisResult{}, err
	}
	dto := AnalysisResult{
		Status: statusDTO(status), Settings: Config(params.Settings), Request: analysisRequestDTO(params.Request),
		TargetScales: []Scale{},
	}
	if status.State != application.Completed {
		return dto, nil
	}
	result, err := svc.Result(key)
	if err != nil {
		return AnalysisResult{}, err
	}
	grid := gridDTO(result.Grid())
	aggregate := scaleDTO(result.Aggregate().Scale())
	dto.Grid, dto.AggregateScale = &grid, &aggregate
	dto.Searches = result.SearchCount()
	for i := range dto.Request.Targets {
		surface, _ := result.ForTarget(i)
		dto.TargetScales = append(dto.TargetScales, scaleDTO(surface.Scale()))
	}
	return dto, nil
}

func (b *Bridge) GetAnalysisLayer(request LayerRequest) (LayerPage, error) {
	svc, key, err := b.job(request.AnalysisID)
	if err != nil {
		return LayerPage{}, err
	}
	result, err := svc.Result(key)
	if err != nil {
		return LayerPage{}, err
	}
	var scenario graph.Scenario
	switch request.Scenario {
	case "optimistic":
		scenario = graph.Optimistic
	case "pessimistic":
		scenario = graph.Pessimistic
	default:
		return LayerPage{}, errors.New("unknown analysis scenario")
	}
	surface := result.Aggregate()
	if request.TargetIndex != -1 {
		var ok bool
		surface, ok = result.ForTarget(request.TargetIndex)
		if !ok {
			return LayerPage{}, errors.New("target index is out of range")
		}
	}
	total := result.Grid().Len()
	if request.Offset < 0 || request.Offset > total || request.Count < 0 || request.Count > pageSize {
		return LayerPage{}, errors.New("layer page is out of range")
	}
	count := request.Count
	if count == 0 {
		count = pageSize
	}
	count = min(count, total-request.Offset)
	page := LayerPage{
		Offset: request.Offset, Total: total, Seconds: make([]float64, count),
		Scores: make([]float64, count), Reachable: make([]bool, count),
	}
	for i := range count {
		v, _ := surface.At(scenario, request.Offset+i)
		page.Seconds[i], page.Scores[i], page.Reachable[i] = v.Seconds, v.Score, v.Reachable
	}
	return page, nil
}

func (b *Bridge) GetRoutes(request RoutesRequest) ([]RouteComparison, error) {
	svc, key, err := b.job(request.AnalysisID)
	if err != nil {
		return nil, err
	}
	params, err := svc.Parameters(key)
	if err != nil {
		return nil, err
	}
	results, err := svc.Routes(b.ctx, key, geo.GeoPoint(request.Origin))
	if err != nil {
		return nil, err
	}
	dto := make([]RouteComparison, len(results))
	for i, trip := range results {
		dto[i] = RouteComparison{
			Target:     targetDTO(params.Request.Targets[i]),
			Optimistic: tripDTO(trip.Optimistic), Pessimistic: tripDTO(trip.Pessimistic),
		}
	}
	return dto, nil
}

func (b *Bridge) CancelAnalysis(id string) error {
	svc, key, err := b.job(id)
	if err != nil {
		return err
	}
	return svc.Cancel(key)
}

func (b *Bridge) ReleaseAnalysis(id string) error {
	svc, key, err := b.job(id)
	if err != nil {
		return err
	}
	return svc.Release(key)
}

func (b *Bridge) job(id string) (*application.Service, application.ID, error) {
	value, err := strconv.ParseUint(id, 10, 64)
	if err != nil || value == 0 || strconv.FormatUint(value, 10) != id {
		return nil, 0, errors.New("invalid analysis ID")
	}
	svc, err := b.getService()
	return svc, application.ID(value), err
}

func (b *Bridge) getService() (*application.Service, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.serviceLocked()
}

func (b *Bridge) serviceLocked() (*application.Service, error) {
	if b.closing {
		return nil, application.ErrClosed
	}
	if b.service == nil {
		if b.metadata.Error != "" {
			return nil, fmt.Errorf("transport dataset: %s", b.metadata.Error)
		}
		return nil, errors.New("transport dataset is loading")
	}
	return b.service, nil
}

func (b *Bridge) publish(name string, value any) {
	b.mu.Lock()
	notify, closing := b.notify, b.closing
	b.mu.Unlock()
	if !closing && notify != nil {
		notify(name, value)
	}
}

func (b *Bridge) watch(svc *application.Service, id application.ID) {
	defer b.workers.Done()
	status, err := svc.Status(id)
	if err != nil {
		return
	}
	started := statusDTO(status)
	started.State, started.Stage = string(application.Running), "preparing"
	started.Done, started.Total, started.Fraction, started.ElapsedMilliseconds, started.Error = 0, 0, 0, 0, ""
	b.publish("analysis.started", started)
	ticker := time.NewTicker(progressInterval)
	defer ticker.Stop()
	for {
		if status.State == application.Running {
			b.publish("analysis.progress", statusDTO(status))
		} else {
			b.publish("analysis."+string(status.State), statusDTO(status))
			return
		}
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
			status, err = svc.Status(id)
			if err != nil {
				return
			}
		}
	}
}
