package routing

import (
	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSimpleWalkingCannotChainTransfersBeyondLimit(t *testing.T) {
	stops := `[{"id":1,"name":{"ru":"A","kk":"A","en":"A"},"point":[43,76],"routes":[1]},{"id":2,"name":{"ru":"B","kk":"B","en":"B"},"point":[43,76.01],"routes":[1]},{"id":3,"name":{"ru":"M","kk":"M","en":"M"},"point":[43,76.015],"routes":[]},{"id":4,"name":{"ru":"D","kk":"D","en":"D"},"point":[43,76.02],"routes":[2]},{"id":5,"name":{"ru":"E","kk":"E","en":"E"},"point":[43,76.04],"routes":[2]}]`
	routes := `[{"id":1,"typeId":0,"name":{"ru":"1","kk":"1","en":"1"},"directions":[{"index":0,"ladId":1,"distance":813,"line":[[43,76],[43,76.01]],"stops":[{"stopId":1,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},{"stopId":2,"latitude":43,"longitude":76.01,"distance":813,"offsetDistance":0}]}]},{"id":2,"typeId":0,"name":{"ru":"2","kk":"2","en":"2"},"directions":[{"index":0,"ladId":2,"distance":1626,"line":[[43,76.02],[43,76.04]],"stops":[{"stopId":4,"latitude":43,"longitude":76.02,"distance":0,"offsetDistance":0},{"stopId":5,"latitude":43,"longitude":76.04,"distance":1626,"offsetDistance":0}]}]}]`
	stops = strings.Replace(stops, `"routes":[]`, `"routes":[3]`, 1)
	stops = strings.TrimSuffix(stops, "]") + `,{"id":6,"name":{"ru":"F","kk":"F","en":"F"},"point":[43,76.5],"routes":[3]}]`
	routes = strings.TrimSuffix(routes, "]") + `,{"id":3,"typeId":0,"name":{"ru":"3","kk":"3","en":"3"},"directions":[{"index":0,"ladId":3,"distance":40000,"line":[[43,76.015],[43,76.5]],"stops":[{"stopId":3,"latitude":43,"longitude":76.015,"distance":0,"offsetDistance":0},{"stopId":6,"latitude":43,"longitude":76.5,"distance":40000,"offsetDistance":0}]}]}]`
	d, _, err := dataset.Load(strings.NewReader(routes), strings.NewReader(stops))
	if err != nil {
		t.Fatal(err)
	}
	for _, radius := range []float64{500, 900} {
		u := config.Defaults()
		u.SimplifiedWalking = true
		u.AccessRadiusMeters = 0
		u.TransferRadiusMeters = radius
		c, err := u.Validate()
		if err != nil {
			t.Fatal(err)
		}
		e := makeEngine(t, d, c)
		pair, err := e.Plan(t.Context(), geo.GeoPoint{Lat: 43, Lon: 76}, geo.GeoPoint{Lat: 43, Lon: 76.04})
		if err != nil {
			t.Fatal(err)
		}
		trip := pair.Optimistic
		if radius == 500 && trip.Boardings != 0 {
			t.Fatalf("transfer budget bypassed by a chain: %+v", trip)
		}
		if radius == 900 && trip.Boardings != 2 {
			t.Fatalf("valid straight transfer lost: %+v", trip)
		}
		assertMeasuredTrip(t, trip)
	}
}
func TestRealSimpleWalkingRouting(t *testing.T) {
	dir := os.Getenv("ALMATY_OSM_DATA_DIR")
	if dir == "" {
		t.Skip("set ALMATY_OSM_DATA_DIR for real transport data")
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
	u := config.Defaults()
	u.SimplifiedWalking = true
	c, _ := u.Validate()
	e := makeEngine(t, d, c)
	origin, target := geo.GeoPoint{Lat: 43.232, Lon: 76.855}, geo.GeoPoint{Lat: 43.251, Lon: 76.945}
	for _, scenario := range []graph.Scenario{graph.Optimistic, graph.Pessimistic} {
		table, err := e.BuildTable(t.Context(), target, scenario)
		if err != nil {
			t.Fatal(err)
		}
		candidate, err := table.BestOrigin(t.Context(), origin)
		if err != nil {
			t.Fatal(err)
		}
		trip, err := table.RestoreRoute(t.Context(), candidate)
		if err != nil {
			t.Fatal(err)
		}
		assertMeasuredTrip(t, trip)
		if !trip.Reachable || math.IsNaN(trip.TotalSeconds) {
			t.Fatal("simple real route is unreachable")
		}
		t.Logf("scenario %d: nodes=%d labels=%d table=%d bytes trip=%.2fs", scenario, e.graph.NodeCount(), len(table.labels), table.EstimatedBytes(), trip.TotalSeconds)
	}
}

func TestSimpleWalkingRejectsOSMTopology(t *testing.T) {
	e := networkEngine(t, 40)
	c := e.config
	c.SimplifiedWalking = true
	if _, err := New(e.graph, e.index, c); err == nil {
		t.Fatal("simplified mode accepted the full OSM graph")
	}
}
