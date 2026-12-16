package analysis

import (
	"bytes"
	"os"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
)

func TestRealAccessibilityGrid(t *testing.T) {
	routes, routeErr := os.ReadFile("../../routes.json")
	stops, stopErr := os.ReadFile("../../stops.json")
	if os.IsNotExist(routeErr) && os.IsNotExist(stopErr) {
		t.Skip("local transport JSON files are absent")
	}
	if routeErr != nil || stopErr != nil {
		t.Fatalf("read local snapshot: %v, %v", routeErr, stopErr)
	}
	d, _, err := dataset.Load(bytes.NewReader(routes), bytes.NewReader(stops))
	if err != nil {
		t.Fatal(err)
	}
	e := makeEngine(t, d, config.Defaults())
	r, err := e.Analyze(t.Context(), Request{Targets: []Target{
		{Point: geo.GeoPoint{Lat: 43.232, Lon: 76.855}},
		{Point: geo.GeoPoint{Lat: 43.251, Lon: 76.945}},
		{Point: geo.GeoPoint{Lat: 43.247, Lon: 76.889}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if r.SearchCount() != 6 || r.Grid().CellSizeMeters() != 150 || !r.Aggregate().Scale().Available {
		t.Fatalf("wrong full-grid analysis: %d searches, step %g, scale %+v",
			r.SearchCount(), r.Grid().CellSizeMeters(), r.Aggregate().Scale())
	}
	checkScores(t, r.Grid(), r.Aggregate())
	for i := range r.Targets() {
		surface, _ := r.ForTarget(i)
		checkScores(t, r.Grid(), surface)
	}
	width, height := r.Grid().Dimensions()
	t.Logf("default coverage: %d by %d, %d cells, %d searches", width, height, r.Grid().Len(), r.SearchCount())

	point := geo.GeoPoint{Lat: 43.245, Lon: 76.919}
	trips, err := r.RoutesFrom(t.Context(), point)
	if err != nil || len(trips) != 3 {
		t.Fatalf("failed to restore saved routes: %v", err)
	}
	for i, target := range r.Targets() {
		direct, err := e.router.Plan(t.Context(), point, target.Point)
		if err != nil {
			t.Fatal(err)
		}
		for _, scenario := range scenarios {
			want, got := direct.Optimistic, trips[i].Optimistic
			if scenario == graph.Pessimistic {
				want, got = direct.Pessimistic, trips[i].Pessimistic
			}
			if !got.Reachable || !want.Reachable || got.Origin != point || got.Target != target.Point {
				t.Fatalf("unexpected restored route: %+v", got)
			}
			near(t, got.TotalSeconds, want.TotalSeconds)
		}
	}
}
