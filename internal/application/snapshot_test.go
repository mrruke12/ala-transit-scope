package application

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/analysis"
	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

func TestRealHeadlessService(t *testing.T) {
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
	s, err := New(d, config.Defaults(), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())

	request := analysis.Request{Targets: []analysis.Target{
		{Point: geo.GeoPoint{Lat: 43.232, Lon: 76.855}},
		{Point: geo.GeoPoint{Lat: 43.251, Lon: 76.945}},
		{Point: geo.GeoPoint{Lat: 43.247, Lon: 76.889}},
	}}
	_, first := completed(t, s, request)
	id, replay := completed(t, s, request)
	if first.SearchCount() != 6 || !first.Aggregate().Scale().Available ||
		replay.Stats() != (analysis.RunStats{ReusedTables: 6, ReusedGrid: true, ReusedAggregate: true}) {
		t.Fatalf("unexpected real analysis: first %+v, replay %+v", first.Stats(), replay.Stats())
	}
	routesFrom, err := s.Routes(t.Context(), id, geo.GeoPoint{Lat: 43.245, Lon: 76.919})
	if err != nil || len(routesFrom) != len(request.Targets) {
		t.Fatalf("restore saved real routes: %v", err)
	}
	for _, trip := range routesFrom {
		if !trip.Optimistic.Reachable || !trip.Pessimistic.Reachable {
			t.Fatal("expected both real routes to be reachable")
		}
	}
}
