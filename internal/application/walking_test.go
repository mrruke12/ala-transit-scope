package application

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/analysis"
	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

func walkingService(t *testing.T) *Service {
	t.Helper()
	d, _, err := dataset.Load(strings.NewReader(testRoutes), strings.NewReader(testStops))
	if err != nil {
		t.Fatal(err)
	}
	m := geo.Distance(testStart, testEnd)
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 43, Lon: 76}, Max: geo.GeoPoint{Lat: 44, Lon: 77}}, Nodes: []walking.Node{{Point: testStart}, {Point: testEnd}}, Edges: []walking.Edge{{From: 0, To: 1, WayID: 1, Meters: m}, {From: 1, To: 0, WayID: 1, Meters: m}}}
	wi, err := walking.NewIndex(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewWithWalking(d, wi, config.Defaults(), DefaultWalkingLimits())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return s
}
func TestWalkingAnalysisParallelCacheAndRestoredCells(t *testing.T) {
	var results [2]*analysis.Result
	for run, workers := range []int{1, 3} {
		s := walkingService(t)
		area := geo.Bounds{Min: geo.GeoPoint{Lat: 43.2498, Lon: 76.9}, Max: geo.GeoPoint{Lat: 43.2502, Lon: 76.903}}
		request := analysis.Request{Area: &area, Targets: []analysis.Target{{Point: testStart, Weight: 1}, {Point: testEnd, Weight: 1}, {Point: geo.GeoPoint{Lat: 43.25, Lon: 76.92}, Weight: 1}}, CellSizeMeters: 40, Workers: workers}
		id, r := completed(t, s, request)
		results[run] = r
		if r.SearchCount() != 6 {
			t.Fatal("expected independent six searches")
		}
		for cell := 0; cell < r.Grid().Len(); cell++ {
			origin, _ := r.Grid().Center(cell)
			trips, err := s.Routes(t.Context(), id, origin)
			if err != nil {
				t.Fatal(err)
			}
			for j, comparison := range trips {
				surface, _ := r.ForTarget(j)
				for k, trip := range []struct {
					seconds   float64
					reachable bool
				}{{comparison.Optimistic.TotalSeconds, comparison.Optimistic.Reachable}, {comparison.Pessimistic.TotalSeconds, comparison.Pessimistic.Reachable}} {
					value, ok := surface.At(graph.Scenario(k), cell)
					if !ok || value.Reachable != trip.reachable || trip.reachable && math.Abs(value.Seconds-trip.seconds) > 1e-7 {
						t.Fatal("grid differs from restored route")
					}
				}
			}
		}
		topology := s.topology
		_, cached := completed(t, s, request)
		if cached.Stats().ReusedTables != 6 || !cached.Stats().ReusedGrid {
			t.Fatal("walking tables not reused")
		}
		settings, _ := s.Config()
		settings.TransferRadiusMeters++
		if _, err := s.UpdateConfig(settings); err != nil {
			t.Fatal(err)
		}
		_, changed := completed(t, s, request)
		if changed.Stats().Searches != 6 || s.topology != topology {
			t.Fatal("walking radius must invalidate searches without rebuilding topology")
		}
	}
	for j := 0; j < 3; j++ {
		a, _ := results[0].ForTarget(j)
		b, _ := results[1].ForTarget(j)
		for cell := 0; cell < results[0].Grid().Len(); cell++ {
			for _, scenario := range []graph.Scenario{graph.Optimistic, graph.Pessimistic} {
				x, _ := a.At(scenario, cell)
				y, _ := b.At(scenario, cell)
				if x != y {
					t.Fatal("parallel walking analysis differs")
				}
			}
		}
	}
}

func TestUnsnappableGoalFailsWithNameInsteadOfPublishingEmptyMap(t *testing.T) {
	s := walkingService(t)
	request := analysis.Request{Targets: []analysis.Target{{Name: "Первая", Point: testEnd, Weight: 1}, {Name: "Проверочная цель", Point: geo.GeoPoint{Lat: 43.35, Lon: 76.94}, Weight: 1}}, Workers: 1}
	id, err := s.Start(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	status := await(t, s, id)
	if status.State != Failed || !strings.Contains(status.Error, "Цель 2 «Проверочная цель»") {
		t.Fatalf("missing actionable goal error: %+v", status)
	}
	if _, err = s.Result(id); err == nil {
		t.Fatal("failed attachment published an empty completed map")
	}
}

func TestWalkingModelSwitchLoadsLazilyAndReleasesDetailedState(t *testing.T) {
	d, _, err := dataset.Load(strings.NewReader(testRoutes), strings.NewReader(testStops))
	if err != nil {
		t.Fatal(err)
	}
	corner := geo.GeoPoint{Lat: 43.253, Lon: 76.92}
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 43, Lon: 76}, Max: geo.GeoPoint{Lat: 44, Lon: 77}}, Nodes: []walking.Node{{Point: testStart}, {Point: corner}, {Point: testEnd}}}
	for _, pair := range [][2]uint32{{0, 1}, {1, 2}} {
		a, b := pair[0], pair[1]
		meters := geo.Distance(n.Nodes[a].Point, n.Nodes[b].Point)
		n.Edges = append(n.Edges, walking.Edge{From: a, To: b, WayID: int64(a + 1), Meters: meters}, walking.Edge{From: b, To: a, WayID: int64(a + 1), Meters: meters})
	}
	calls := 0
	loader := func(ctx context.Context) (*walking.Index, error) { calls++; return walking.NewIndex(ctx, n) }
	settings := config.Defaults()
	settings.SimplifiedWalking = true
	settings.BusKMH = 1
	s, err := NewWithWalkingLoader(d, loader, settings, DefaultWalkingLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	request := analysis.Request{Targets: []analysis.Target{{Point: testEnd, Weight: 1}}, CellSizeMeters: 1000, Workers: 1}
	first, simple := completed(t, s, request)
	if calls != 0 || s.walking != nil || s.topology.HasWalkingNetwork() {
		t.Fatal("simple analysis loaded OSM")
	}
	straight, err := simple.RoutesFrom(t.Context(), testStart)
	if err != nil {
		t.Fatal(err)
	}
	distance := geo.Distance(testStart, testEnd)
	if math.Abs(straight[0].Optimistic.Meters-distance) > 1e-6 || straight[0].Optimistic.Boardings != 0 {
		t.Fatal("simple cost does not use straight distance")
	}
	for _, leg := range straight[0].Optimistic.Legs {
		if len(leg.Geometry) != 2 {
			t.Fatal("simple geometry is not a straight line")
		}
	}
	settings.SimplifiedWalking = false
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	_, detailed := completed(t, s, request)
	if calls != 1 || !s.topology.HasWalkingNetwork() {
		t.Fatal("detailed graph was not loaded on demand")
	}
	if _, err := s.Status(first); err == nil {
		t.Fatal("old result retained across mode switch")
	}
	route, err := detailed.RoutesFrom(t.Context(), testStart)
	if err != nil {
		t.Fatal(err)
	}
	if route[0].Optimistic.Meters <= distance+10 {
		t.Fatal("detailed path lost its detour")
	}
	_, cached := completed(t, s, request)
	if calls != 1 || cached.Stats().ReusedTables != 2 {
		t.Fatal("detailed cache was not reused")
	}
	settings.SimplifiedWalking = true
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	_, again := completed(t, s, request)
	if calls != 1 || s.walking != nil || s.topology.HasWalkingNetwork() || again.Stats().ReusedTables != 0 {
		t.Fatal("switch to simple kept detailed data or tables")
	}
	settings.SimplifiedWalking = false
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	completed(t, s, request)
	if calls != 2 {
		t.Fatal("returning to OSM did not reload released index")
	}
}
func TestSimplifiedWalkingNeverCallsMissingOSMLoader(t *testing.T) {
	d, _, err := dataset.Load(strings.NewReader(testRoutes), strings.NewReader(testStops))
	if err != nil {
		t.Fatal(err)
	}
	settings := config.Defaults()
	settings.SimplifiedWalking = true
	calls := 0
	s, err := NewWithWalkingLoader(d, func(context.Context) (*walking.Index, error) { calls++; return nil, errors.New("OSM absent") }, settings, DefaultWalkingLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	request := analysis.Request{Targets: []analysis.Target{{Point: testEnd, Weight: 1}}, CellSizeMeters: 1000}
	completed(t, s, request)
	if calls != 0 {
		t.Fatal("simple mode attempted to load the graph")
	}
	settings.SimplifiedWalking = false
	s.UpdateConfig(settings)
	id, err := s.Start(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	status := await(t, s, id)
	if status.State != Failed || calls != 1 || !strings.Contains(status.Error, "OSM absent") {
		t.Fatalf("missing OSM silently fell back: %+v", status)
	}
}

func TestSimpleModeReleasesIndexLeftByCancelledPreparation(t *testing.T) {
	d, _, err := dataset.Load(strings.NewReader(testRoutes), strings.NewReader(testStops))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 43, Lon: 76}, Max: geo.GeoPoint{Lat: 44, Lon: 77}}, Nodes: []walking.Node{{Point: testStart}, {Point: testEnd}}, Edges: []walking.Edge{{From: 0, To: 1, WayID: 1, Meters: geo.Distance(testStart, testEnd)}}}
	settings := config.Defaults()
	s, err := NewWithWalkingLoader(d, func(ctx context.Context) (*walking.Index, error) {
		index, err := walking.NewIndex(ctx, n)
		cancel()
		return index, err
	}, settings, DefaultWalkingLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	request := analysis.Request{Targets: []analysis.Target{{Point: testEnd, Weight: 1}}, CellSizeMeters: 1000}
	id, err := s.Start(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if status := await(t, s, id); status.State != Cancelled {
		t.Fatal(status.State)
	}
	if s.walking == nil || s.topology != nil {
		t.Fatal("test did not reach loaded-index preparation")
	}
	settings.SimplifiedWalking = true
	s.UpdateConfig(settings)
	completed(t, s, request)
	if s.walking != nil || s.topology.HasWalkingNetwork() {
		t.Fatal("cancelled detailed preparation kept its index in simple mode")
	}
}
