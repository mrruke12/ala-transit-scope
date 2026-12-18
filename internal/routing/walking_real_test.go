package routing

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

func TestRealOSMResourceRouting(t *testing.T) {
	dir := os.Getenv("ALMATY_OSM_DATA_DIR")
	if dir == "" {
		t.Skip("set ALMATY_OSM_DATA_DIR for offline OSM integration")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	start := time.Now()
	n, err := walking.Load(filepath.Join(dir, "almaty.walk.bin"))
	if err != nil {
		t.Fatal(err)
	}
	wi, err := walking.NewIndex(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	rf, err := os.Open(filepath.Join(dir, "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer rf.Close()
	sf, err := os.Open(filepath.Join(dir, "stops.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer sf.Close()
	d, _, err := dataset.Load(rf, sf)
	if err != nil {
		t.Fatal(err)
	}
	si, err := spatial.Build(d.Projection(), d.StopPoints())
	if err != nil {
		t.Fatal(err)
	}
	g, err := graph.Build(d, si, 0)
	if err != nil {
		t.Fatal(err)
	}
	g, err = g.WithWalkingNetwork(ctx, wi, 50)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := config.Defaults().Validate()
	e, err := New(g, si, c)
	if err != nil {
		t.Fatal(err)
	}
	origin, target := geo.GeoPoint{Lat: 43.232, Lon: 76.855}, geo.GeoPoint{Lat: 43.251, Lon: 76.945}
	for _, p := range []geo.GeoPoint{origin, target} {
		_, err := g.AttachPoint(p, 50)
		t.Logf("snap %+v: %v", p, err)
	}
	type measurement struct {
		Scenario   graph.Scenario
		Seconds    float64
		Reachable  bool
		Labels     int
		TableBytes int64
		SearchTime string
		WalkMeters float64
		Boardings  int
	}
	var measurements []measurement
	for _, scenario := range []graph.Scenario{graph.Optimistic, graph.Pessimistic} {
		before := time.Now()
		table, err := e.BuildTable(ctx, target, scenario)
		if err != nil {
			t.Fatal(err)
		}
		candidate, err := table.BestOrigin(ctx, origin)
		if err != nil {
			t.Fatal(err)
		}
		trip, err := table.RestoreRoute(ctx, candidate)
		if err != nil {
			t.Fatal(err)
		}
		assertMeasuredTrip(t, trip)
		m := measurement{Scenario: scenario, Seconds: trip.TotalSeconds, Reachable: trip.Reachable, Labels: len(table.labels), TableBytes: table.EstimatedBytes(), SearchTime: time.Since(before).String(), Boardings: trip.Boardings}
		for _, leg := range trip.Legs {
			if leg.Kind == Walk {
				m.WalkMeters += leg.Meters
			}
		}
		measurements = append(measurements, m)
	}
	report, _ := json.MarshalIndent(struct {
		Total        string
		Measurements []measurement
	}{time.Since(start).String(), measurements}, "", "  ")
	t.Log(string(report))
	if out := os.Getenv("ALMATY_OSM_REPORT"); out != "" {
		if err := os.WriteFile(out, append(report, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !measurements[0].Reachable || !measurements[1].Reachable {
		t.Fatal("real pair should be reachable on the pedestrian/transit network")
	}
	if measurements[0].Seconds > measurements[1].Seconds {
		t.Fatal("waiting scenario order")
	}
}
