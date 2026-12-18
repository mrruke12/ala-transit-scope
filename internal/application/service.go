// Package application owns the lifecycle and resources of headless analyses.
package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/mrruke12/ala-transit-scope/internal/analysis"
	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/routing"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

var (
	ErrBusy     = errors.New("an analysis is already running")
	ErrClosed   = errors.New("analysis service is closed")
	ErrUnknown  = errors.New("unknown or released analysis")
	ErrNoResult = errors.New("analysis has no completed result")
	ErrBudget   = errors.New("analysis exceeds the resource budget")
)

type Limits struct {
	MaxResults          int
	MaxGraphEdges       int
	MaxAreaSquareMeters float64
	MemoryBytes         int64
	CacheBytes          int64
}

func DefaultLimits() Limits {
	return Limits{
		MaxResults: 3, MaxGraphEdges: 500_000, MaxAreaSquareMeters: 16_000_000_000,
		MemoryBytes: 512 << 20, CacheBytes: 128 << 20,
	}
}

type ID uint64
type State string

const (
	Running   State = "running"
	Completed State = "completed"
	Cancelled State = "cancelled"
	Failed    State = "failed"
)

type Status struct {
	ID                    ID
	Revision              uint64
	State                 State
	Stage                 string
	Done, Total           int
	Fraction              float64
	StartedAt, FinishedAt time.Time
	Elapsed               time.Duration
	Stale                 bool
	Error                 string
}

type Parameters struct {
	Settings config.UserConfig
	Request  analysis.Request
}

type job struct {
	parameters Parameters
	status     Status
	done       chan struct{}
	cancel     context.CancelFunc
	result     *analysis.Result
	bytes      int64
	lastUpdate time.Time
}

type Service struct {
	mu       sync.Mutex
	snapshot *dataset.Dataset
	index    *spatial.Index
	limits   Limits
	user     config.UserConfig
	cfg      config.Config
	revision uint64
	latest   ID
	jobs     map[ID]*job
	active   *job
	closed   bool

	shutdown     context.Context
	stop         context.CancelFunc
	closedDone   chan struct{}
	routeReaders int

	// The active job owns topology and cache. Close joins it before clearing them.
	walking       *walking.Index
	walkingLoader func(context.Context) (*walking.Index, error)
	topology      *graph.Graph
	cache         *analysis.Cache
	cacheBudget   int64
}

func New(snapshot *dataset.Dataset, settings config.UserConfig, limits Limits) (*Service, error) {
	if snapshot == nil {
		return nil, errors.New("analysis service requires a nonempty dataset")
	}
	if limits.MaxResults < 1 || limits.MaxGraphEdges < 1 || limits.MemoryBytes < 1 ||
		limits.CacheBytes < 0 || limits.CacheBytes >= limits.MemoryBytes ||
		!(limits.MaxAreaSquareMeters > 0) || math.IsInf(limits.MaxAreaSquareMeters, 0) {
		return nil, errors.New("invalid analysis service limits")
	}
	c, err := settings.Validate()
	if err != nil {
		return nil, err
	}
	points := snapshot.StopPoints()
	if len(points) == 0 {
		return nil, errors.New("analysis service requires a nonempty dataset")
	}
	index, err := spatial.Build(snapshot.Projection(), points)
	if err != nil {
		return nil, err
	}
	shutdown, stop := context.WithCancel(context.Background())
	return &Service{
		snapshot: snapshot, index: index, limits: limits, user: settings, cfg: c,
		revision: 1, jobs: make(map[ID]*job), cache: analysis.NewCache(limits.CacheBytes), cacheBudget: limits.CacheBytes,
		shutdown: shutdown, stop: stop, closedDone: make(chan struct{}),
	}, nil
}

func (s *Service) Config() (config.UserConfig, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.user, s.revision
}

func (s *Service) UpdateConfig(settings config.UserConfig) (uint64, error) {
	c, err := settings.Validate()
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, ErrClosed
	}
	if settings != s.user {
		s.user, s.cfg = settings, c
		s.revision++
	}
	return s.revision, nil
}

// Start snapshots the current settings and returns a job ID before computing.
func (s *Service) Start(ctx context.Context, request analysis.Request) (ID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, ErrClosed
	}
	if s.active != nil {
		return 0, ErrBusy
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if s.latest == ^ID(0) {
		return 0, errors.New("analysis IDs exhausted")
	}
	c := s.cfg
	request.Targets = slices.Clone(request.Targets)
	if request.Area != nil {
		area := *request.Area
		request.Area = &area
	}
	if request.CellSizeMeters == 0 {
		request.CellSizeMeters = c.CellSizeMeters
	}
	if request.Aggregation == "" {
		request.Aggregation = c.Aggregation
	}
	if c.MaxCells > 0 && (request.MaxCells == 0 || request.MaxCells > c.MaxCells) {
		request.MaxCells = c.MaxCells
	}
	if request.Workers == 0 {
		request.Workers = c.Workers
	}

	for len(s.jobs) >= s.limits.MaxResults {
		s.evictOldest()
	}
	workCtx, cancel := context.WithCancel(ctx)
	s.latest++
	j := &job{
		parameters: Parameters{Settings: s.user, Request: request},
		status:     Status{ID: s.latest, Revision: s.revision, State: Running, Stage: "preparing", StartedAt: time.Now()},
		done:       make(chan struct{}), cancel: cancel,
	}
	s.jobs[s.latest], s.active = j, j
	go s.run(workCtx, j, c, request)
	return s.latest, nil
}

func (s *Service) Parameters(id ID) (Parameters, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobs[id]
	if j == nil {
		return Parameters{}, ErrUnknown
	}
	p := j.parameters
	p.Request.Targets = slices.Clone(p.Request.Targets)
	if p.Request.Area != nil {
		area := *p.Request.Area
		p.Request.Area = &area
	}
	return p, nil
}

func (s *Service) Status(id ID) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, exists := s.jobs[id]
	if !exists {
		return Status{}, ErrUnknown
	}
	return s.statusLocked(j), nil
}

func (s *Service) statusLocked(j *job) Status {
	status := j.status
	status.Stale = status.Revision != s.revision || status.ID != s.latest
	end := status.FinishedAt
	if end.IsZero() {
		end = time.Now()
	}
	status.Elapsed = end.Sub(status.StartedAt)
	return status
}

func (s *Service) Wait(ctx context.Context, id ID) (Status, error) {
	s.mu.Lock()
	j := s.jobs[id]
	s.mu.Unlock()
	if j == nil {
		return Status{}, ErrUnknown
	}
	select {
	case <-ctx.Done():
		return Status{}, ctx.Err()
	case <-j.done:
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.statusLocked(j), nil
	}
}

func (s *Service) Cancel(id ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobs[id]
	if j == nil {
		return ErrUnknown
	}
	if j == s.active {
		j.cancel()
	}
	return nil
}

func (s *Service) Result(id ID) (*analysis.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobs[id]
	if j == nil {
		return nil, ErrUnknown
	}
	if j.result == nil {
		return nil, ErrNoResult
	}
	return j.result, nil
}

func (s *Service) Routes(ctx context.Context, id ID, origin geo.GeoPoint) ([]routing.Comparison, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrClosed
	}
	j := s.jobs[id]
	if j == nil {
		s.mu.Unlock()
		return nil, ErrUnknown
	}
	result := j.result
	if result == nil {
		s.mu.Unlock()
		return nil, ErrNoResult
	}
	s.routeReaders++
	s.mu.Unlock()

	workCtx, cancel := context.WithCancel(ctx)
	unbind := context.AfterFunc(s.shutdown, cancel)
	if s.shutdown.Err() != nil {
		cancel()
	}
	defer func() {
		unbind()
		cancel()
		s.mu.Lock()
		s.routeReaders--
		s.finishCloseLocked()
		s.mu.Unlock()
	}()
	return result.RoutesFrom(workCtx, origin)
}

func (s *Service) Release(id ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobs[id]
	if j == nil {
		return ErrUnknown
	}
	if j == s.active {
		return ErrBusy
	}
	delete(s.jobs, id)
	return nil
}

// Close rejects new work, cancels outstanding operations and waits for them.
func (s *Service) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.stop()
	if s.active != nil {
		s.active.cancel()
	}
	s.finishCloseLocked()
	s.mu.Unlock()
	select {
	case <-s.closedDone:
		return nil
	default:
	}
	select {
	case <-s.closedDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) finishCloseLocked() {
	if !s.closed || s.active != nil || s.routeReaders != 0 || s.snapshot == nil {
		return
	}
	clear(s.jobs)
	s.walking = nil
	s.walkingLoader = nil
	s.topology, s.cache = nil, nil
	s.snapshot, s.index = nil, nil
	close(s.closedDone)
}

func (s *Service) evictOldest() bool {
	var oldest ID
	for id, job := range s.jobs {
		if job != s.active && (oldest == 0 || id < oldest) {
			oldest = id
		}
	}
	if oldest == 0 {
		return false
	}
	delete(s.jobs, oldest)
	return true
}

func (s *Service) run(ctx context.Context, j *job, c config.Config, request analysis.Request) {
	result, bytes, err := s.execute(ctx, j, c, request)
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		j.status.State = Cancelled
	} else if err != nil {
		j.status.State, j.status.Error = Failed, err.Error()
	} else {
		j.status.State, j.status.Stage, j.status.Fraction = Completed, "completed", 1
		j.result, j.bytes = result, bytes
	}
	j.status.FinishedAt = time.Now()
	j.cancel()
	s.active = nil
	close(j.done)
	s.finishCloseLocked()
}

func (s *Service) execute(ctx context.Context, j *job, c config.Config, request analysis.Request) (*analysis.Result, int64, error) {
	limits := s.limits
	if c.SimplifiedWalking {
		limits.MemoryBytes = min(limits.MemoryBytes, int64(512<<20))
		limits.MaxGraphEdges = min(limits.MaxGraphEdges, 500_000)
		limits.CacheBytes = min(limits.CacheBytes, limits.MemoryBytes/4)
	}
	if s.cacheBudget != limits.CacheBytes {
		s.cache = analysis.NewCache(limits.CacheBytes)
		s.cacheBudget = limits.CacheBytes
	}
	detailed := !c.SimplifiedWalking && (s.walking != nil || s.walkingLoader != nil)
	modeChanged := s.topology != nil && s.topology.HasWalkingNetwork() != detailed
	releaseWalking := !detailed && s.walkingLoader != nil && s.walking != nil
	if modeChanged || releaseWalking {
		s.mu.Lock()
		for id, old := range s.jobs {
			if old != j {
				delete(s.jobs, id)
			}
		}
		s.mu.Unlock()
		s.topology = nil
		s.cache = analysis.NewCache(limits.CacheBytes)
		if !detailed && s.walkingLoader != nil {
			s.walking = nil
		}
		debug.FreeOSMemory()
	}
	if detailed && s.walking == nil {
		index, err := s.walkingLoader(ctx)
		if err != nil {
			return nil, 0, err
		}
		if index == nil {
			return nil, 0, errors.New("walking loader returned no index")
		}
		s.walking = index
	}
	if s.topology == nil || !detailed && s.topology.TransferRadiusMeters() != c.TransferRadiusMeters {
		budget := limits.MemoryBytes - limits.CacheBytes
		// Allow for graph storage and its temporary builders before analysis can
		// perform a more precise estimate from actual node and edge counts.
		maxEdges := min(int64(limits.MaxGraphEdges), budget/192)
		if maxEdges == 0 {
			return nil, 0, ErrBudget
		}
		if err := s.reserve(maxEdges*128, limits); err != nil {
			return nil, 0, err
		}
		// Retained results keep their own topology and remain usable.
		s.topology, s.cache = nil, analysis.NewCache(limits.CacheBytes)
		radius := c.TransferRadiusMeters
		if detailed {
			radius = 0
		}
		g, err := graph.BuildContext(ctx, s.snapshot, s.index, radius, int(maxEdges))
		if err != nil {
			return nil, 0, err
		}
		if detailed {
			g, err = g.WithWalkingNetwork(ctx, s.walking, 50)
			if err != nil {
				return nil, 0, err
			}
			if g.EdgeCount() > limits.MaxGraphEdges {
				return nil, 0, ErrBudget
			}
		}
		s.topology = g
	}
	router, err := routing.New(s.topology, s.index, c)
	if err != nil {
		return nil, 0, err
	}
	engine, err := analysis.New(router, s.snapshot.Projection(), s.snapshot.Bounds())
	if err != nil {
		return nil, 0, err
	}
	plan, err := engine.Prepare(request)
	if err != nil {
		return nil, 0, err
	}
	grid := plan.Grid()
	if grid.CellSizeMeters()*grid.CellSizeMeters()*float64(grid.Len()) > limits.MaxAreaSquareMeters {
		return nil, 0, fmt.Errorf("%w: metric grid area exceeds %.0f m²", ErrBudget, limits.MaxAreaSquareMeters)
	}
	nodes, edges := int64(s.topology.NodeCount()), int64(s.topology.EdgeCount())
	retained := plan.SurfaceBytes() + int64(plan.TableCount())*nodes*16 + nodes*128 + edges*72
	searchScratch := int64(plan.SearchWorkers()) * (64*edges + 16*nodes)
	gridScratch := int64(plan.GridWorkers()) * int64(s.topology.StopCount()) * 64
	if detailed || c.SimplifiedWalking {
		labelBudget := int64(router.MaxSearchLabels())
		retained = plan.SurfaceBytes() + int64(plan.TableCount())*(80*labelBudget+4*nodes) + nodes*192 + edges*96
		searchScratch = int64(plan.SearchWorkers()) * (32*labelBudget + nodes*8)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if err := s.reserve(retained+max(searchScratch, gridScratch), limits); err != nil {
		return nil, 0, err
	}
	result, err := plan.Run(ctx, s.cache, func(p analysis.Progress) { s.progress(j, p) })
	return result, retained, err
}

func (s *Service) reserve(bytes int64, limits Limits) error {
	available := limits.MemoryBytes - limits.CacheBytes
	if bytes > available {
		return fmt.Errorf("%w: estimate %d bytes, available %d bytes", ErrBudget, bytes, available)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		var retained int64
		for _, j := range s.jobs {
			retained += j.bytes
		}
		if retained <= available-bytes {
			return nil
		}
		if !s.evictOldest() {
			return ErrBudget
		}
	}
}

func (s *Service) progress(j *job, progress analysis.Progress) {
	now := time.Now()
	stage := string(progress.Stage)
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.status.Stage == stage && progress.Done != progress.Total && now.Sub(j.lastUpdate) < 100*time.Millisecond {
		return
	}
	var base, span float64
	switch progress.Stage {
	case analysis.Searching:
		base, span = 0.05, 0.25
	case analysis.Evaluating:
		base, span = 0.30, 0.55
	case analysis.Aggregating:
		base, span = 0.85, 0.14
	}
	j.status.Stage, j.status.Done, j.status.Total = stage, progress.Done, progress.Total
	if progress.Total > 0 {
		j.status.Fraction = max(j.status.Fraction, base+span*float64(progress.Done)/float64(progress.Total))
	}
	j.lastUpdate = now
}

// DefaultWalkingLimits is a conservative admission budget, not an allocation.
func DefaultWalkingLimits() Limits {
	l := DefaultLimits()
	l.MaxGraphEdges = 4_000_000
	l.MemoryBytes = 3 << 30
	l.CacheBytes = 128 << 20
	return l
}
func NewWithWalking(snapshot *dataset.Dataset, index *walking.Index, settings config.UserConfig, limits Limits) (*Service, error) {
	if index == nil {
		return nil, errors.New("walking index is required")
	}
	s, err := New(snapshot, settings, limits)
	if err != nil {
		return nil, err
	}
	s.walking = index
	return s, nil
}

func NewWithWalkingLoader(snapshot *dataset.Dataset, loader func(context.Context) (*walking.Index, error), settings config.UserConfig, limits Limits) (*Service, error) {
	if loader == nil {
		return nil, errors.New("walking loader is required")
	}
	s, err := New(snapshot, settings, limits)
	if err != nil {
		return nil, err
	}
	s.walkingLoader = loader
	return s, nil
}
