package application

import (
	"context"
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
