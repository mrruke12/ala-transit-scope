package routing

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
)

const routesJSON = `[
	{"id":1,"typeId":0,"name":{"ru":"1","kk":"1","en":"1"},"directions":[
		{"index":0,"ladId":1,"distance":812,"line":[[43,76],[43,76.01]],"stops":[
			{"stopId":101,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},
			{"stopId":102,"latitude":43,"longitude":76.01,"distance":812,"offsetDistance":0}]}]},
	{"id":2,"typeId":0,"name":{"ru":"2","kk":"2","en":"2"},"directions":[
		{"index":3,"ladId":2,"distance":2408,"line":[[43,76.0104],[43,76.02],[43,76.04]],"stops":[
			{"stopId":103,"latitude":43,"longitude":76.0104,"distance":0,"offsetDistance":0},
			{"stopId":104,"latitude":43,"longitude":76.02,"distance":781,"offsetDistance":0},
			{"stopId":105,"latitude":43,"longitude":76.04,"distance":2408,"offsetDistance":0}]}]},
	{"id":3,"typeId":1,"name":{"ru":"3","kk":"3","en":"3"},"directions":[
		{"index":8,"ladId":3,"distance":3253,"line":[[43,76],[43,76.04]],"stops":[
			{"stopId":101,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},
			{"stopId":105,"latitude":43,"longitude":76.04,"distance":3253,"offsetDistance":0}]}]}
]`

const stopsJSON = `[
	{"id":101,"name":{"ru":"A","kk":"A","en":"A"},"point":[43,76],"routes":[1,3]},
	{"id":102,"name":{"ru":"B","kk":"B","en":"B"},"point":[43,76.01],"routes":[1]},
	{"id":103,"name":{"ru":"C","kk":"C","en":"C"},"point":[43,76.0104],"routes":[2]},
	{"id":104,"name":{"ru":"D","kk":"D","en":"D"},"point":[43,76.02],"routes":[2]},
	{"id":105,"name":{"ru":"E","kk":"E","en":"E"},"point":[43,76.04],"routes":[2,3]}
]`

func fixture(t *testing.T, transferRadius float64) *Engine {
	t.Helper()
	d, _, err := dataset.Load(strings.NewReader(routesJSON), strings.NewReader(stopsJSON))
	if err != nil {
		t.Fatal(err)
	}
	settings := config.Defaults()
	settings.TransferRadiusMeters = transferRadius
	settings.AccessRadiusMeters = 100
	settings.TrolleybusKMH = 18
	cfg, err := settings.Validate()
	if err != nil {
		t.Fatal(err)
	}
	return makeEngine(t, d, cfg)
}

func makeEngine(t *testing.T, d *dataset.Dataset, c config.Config) *Engine {
	t.Helper()
	index, err := spatial.Build(d.Projection(), d.StopPoints())
	if err != nil {
		t.Fatal(err)
	}
	g, err := graph.Build(d, index, c.TransferRadiusMeters)
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(g, index, c)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPlanChoosesDifferentServices(t *testing.T) {
	e := fixture(t, 40)
	origin := geo.GeoPoint{Lat: 43.0004, Lon: 75.9998}
	target := geo.GeoPoint{Lat: 43.0005, Lon: 76.0402}
	trips, err := e.Plan(t.Context(), origin, target)
	if err != nil {
		t.Fatal(err)
	}
	opt, pess := trips.Optimistic, trips.Pessimistic
	expectTrip(t, opt, origin, target, graph.Optimistic)
	expectTrip(t, pess, origin, target, graph.Pessimistic)
	checkNear(t, opt.TotalSeconds, referenceBetween(e, origin, target, graph.Optimistic))
	checkNear(t, pess.TotalSeconds, referenceBetween(e, origin, target, graph.Pessimistic))

	wantOpt := []LegKind{Walk, Wait, Ride, Walk, Wait, Ride, Walk}
	wantPess := []LegKind{Walk, Wait, Ride, Walk}
	if !slices.Equal(legKinds(opt), wantOpt) || !slices.Equal(legKinds(pess), wantPess) {
		t.Fatalf("unexpected legs: optimistic %v, pessimistic %v", legKinds(opt), legKinds(pess))
	}
	if opt.Boardings != 2 || opt.Transfers != 1 || opt.WaitSeconds != 0 ||
		pess.Boardings != 1 || pess.Transfers != 0 || pess.WaitSeconds != 900 ||
		opt.TotalSeconds >= pess.TotalSeconds {
		t.Fatalf("unexpected scenarios: optimistic %+v, pessimistic %+v", opt, pess)
	}

	transfer := opt.Legs[3]
	if transfer.FromStop.StopID != 102 || transfer.ToStop.StopID != 103 || transfer.Meters <= 0 {
		t.Fatalf("incorrect pedestrian transfer: %+v", transfer)
	}
	secondRide := opt.Legs[5]
	wantShape := []geo.GeoPoint{{Lat: 43, Lon: 76.0104}, {Lat: 43, Lon: 76.02}, {Lat: 43, Lon: 76.04}}
	if secondRide.Service.RouteID != 2 || secondRide.Service.DirectionIndex != 3 ||
		secondRide.ToStop.StopID != 105 || !slices.Equal(secondRide.Geometry, wantShape) {
		t.Fatalf("ride pieces were not combined: %+v", secondRide)
	}
	if pess.Legs[2].Service.RouteID != 3 || pess.Legs[2].Service.Mode != dataset.Trolleybus {
		t.Fatalf("pessimistic scenario should use the direct trolleybus: %+v", pess)
	}
	cfg := e.config
	cfg.MinWaitSeconds = 30
	updated, err := New(e.graph, e.index, cfg)
	if err != nil {
		t.Fatal(err)
	}
	withWaiting, err := updated.Plan(t.Context(), origin, target)
	if err != nil {
		t.Fatal(err)
	}
	if withWaiting.Optimistic.Boardings != 2 || withWaiting.Optimistic.WaitSeconds != 60 {
		t.Fatalf("two boardings must each pay the waiting cost: %+v", withWaiting.Optimistic)
	}
}

func TestDirectWalkOutsideStopRadius(t *testing.T) {
	e := fixture(t, 40)
	origin := geo.GeoPoint{Lat: 44, Lon: 77}
	target := geo.GeoPoint{Lat: 44, Lon: 77.002}
	cfg := e.config
	cfg.MaxTripSeconds = cfg.WalkingSeconds(geo.Distance(origin, target))
	e, err := New(e.graph, e.index, cfg)
	if err != nil {
		t.Fatal(err)
	}
	trips, err := e.Plan(t.Context(), origin, target)
	if err != nil {
		t.Fatal(err)
	}
	for _, trip := range []Trip{trips.Optimistic, trips.Pessimistic} {
		expectTrip(t, trip, origin, target, trip.Scenario)
		if !slices.Equal(legKinds(trip), []LegKind{Walk}) || trip.Boardings != 0 ||
			trip.Transfers != 0 || trip.Legs[0].FromStop != nil || trip.Legs[0].ToStop != nil {
			t.Fatalf("expected direct walking: %+v", trip)
		}
		checkNear(t, trip.TotalSeconds, e.config.MaxTripSeconds)
	}
	same, err := e.Plan(t.Context(), origin, origin)
	if err != nil || !same.Optimistic.Reachable || same.Optimistic.TotalSeconds != 0 ||
		!slices.Equal(same.Optimistic.Legs[0].Geometry, []geo.GeoPoint{origin}) {
		t.Fatalf("zero-length trip: %+v, %v", same, err)
	}
}

func TestTripLimitIncludesBothConnectors(t *testing.T) {
	e := fixture(t, 40)
	origin := geo.GeoPoint{Lat: 43.0004, Lon: 75.9998}
	target := geo.GeoPoint{Lat: 43.0005, Lon: 76.0402}
	table, err := e.BuildTable(t.Context(), target, graph.Optimistic)
	if err != nil {
		t.Fatal(err)
	}
	best, err := table.BestOrigin(t.Context(), origin)
	if seconds, ok := best.Time(); err != nil || !ok || seconds <= 0 {
		t.Fatalf("initial candidate: %+v, %v", best, err)
	}
	for _, limit := range []float64{best.seconds, math.Nextafter(best.seconds, 0)} {
		cfg := e.config
		cfg.MaxTripSeconds = limit
		limited, err := New(e.graph, e.index, cfg)
		if err != nil {
			t.Fatal(err)
		}
		throttled, err := limited.BuildTable(t.Context(), target, graph.Optimistic)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := e.graph.StopNodeID(101)
		if tail, ok := throttled.TimeFromNode(id); !ok || tail >= limit {
			t.Fatalf("tail should still be reachable within the limit: %g, %v", tail, ok)
		}
		c, err := throttled.BestOrigin(t.Context(), origin)
		if err != nil {
			t.Fatal(err)
		}
		trip, err := throttled.RestoreRoute(t.Context(), c)
		if want := limit == best.seconds; err != nil || trip.Reachable != want {
			t.Fatalf("trial at limit %.17g: %+v, %v, reachable want %t", limit, trip, err, want)
		}
		if !trip.Reachable && (trip.TotalSeconds != 0 || len(trip.Legs) != 0) {
			t.Fatalf("unreachable trip exposes a partial result: %+v", trip)
		}
	}

	cfg := e.config
	cfg.MaxTripSeconds = 1
	limited, err := New(e.graph, e.index, cfg)
	if err != nil {
		t.Fatal(err)
	}
	throttled, err := limited.BuildTable(t.Context(), target, graph.Optimistic)
	if err != nil {
		t.Fatal(err)
	}
	final, _ := e.graph.StopNodeID(105)
	if _, ok := throttled.TimeFromNode(final); ok {
		t.Fatal("target connector exceeds the full trip limit")
	}
}

func TestSearchConsidersStopsBeyondTheNearest(t *testing.T) {
	e := fixture(t, 0)
	a := geo.GeoPoint{Lat: 43, Lon: 76}
	b := geo.GeoPoint{Lat: 43, Lon: 76.01}
	c := geo.GeoPoint{Lat: 43, Lon: 76.0104}
	last := geo.GeoPoint{Lat: 43, Lon: 76.04}

	departure, err := e.Plan(t.Context(), b, last)
	if err != nil {
		t.Fatal(err)
	}
	legs := departure.Optimistic.Legs
	if len(legs) != 3 || legs[0].Kind != Walk || legs[0].ToStop == nil ||
		legs[0].ToStop.StopID != 103 || legs[2].Service == nil || legs[2].Service.RouteID != 2 {
		t.Fatalf("should approach the farther boarding stop from a terminal: %+v", legs)
	}
	arrival, err := e.Plan(t.Context(), a, c)
	if err != nil {
		t.Fatal(err)
	}
	legs = arrival.Optimistic.Legs
	if len(legs) != 3 || legs[1].Service == nil || legs[1].Service.RouteID != 1 || legs[2].Kind != Walk ||
		legs[2].FromStop == nil || legs[2].FromStop.StopID != 102 {
		t.Fatalf("should reach the target on foot via a different stop: %+v", legs)
	}
	back, err := e.Plan(t.Context(), last, a)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(legKinds(back.Optimistic), []LegKind{Walk}) {
		t.Fatalf("one-way rides should not run in reverse: %+v", back.Optimistic)
	}
}

func TestCandidatesAndCancellation(t *testing.T) {
	e := fixture(t, 40)
	origin := geo.GeoPoint{Lat: 43, Lon: 76}
	target := geo.GeoPoint{Lat: 43, Lon: 76.04}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := e.BuildTable(ctx, target, graph.Optimistic); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search error = %v", err)
	}
	if _, err := e.BuildTable(t.Context(), target, 2); err == nil {
		t.Fatal("accepted invalid scenario")
	}
	if _, err := e.BuildTable(t.Context(), geo.GeoPoint{Lat: 91}, graph.Optimistic); err == nil {
		t.Fatal("accepted invalid target")
	}
	table, err := e.BuildTable(t.Context(), target, graph.Optimistic)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.BestOrigin(ctx, origin); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled origin lookup error = %v", err)
	}
	c, err := table.BestOrigin(t.Context(), origin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.RestoreRoute(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled restoration error = %v", err)
	}
	other, err := e.BuildTable(t.Context(), target, graph.Pessimistic)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.RestoreRoute(t.Context(), c); err == nil {
		t.Fatal("accepted a candidate from a different table")
	}
}

func legKinds(trip Trip) []LegKind {
	kinds := make([]LegKind, len(trip.Legs))
	for i, leg := range trip.Legs {
		kinds[i] = leg.Kind
	}
	return kinds
}

func expectTrip(t *testing.T, trip Trip, origin, target geo.GeoPoint, scenario graph.Scenario) {
	t.Helper()
	if !trip.Reachable || trip.Origin != origin || trip.Target != target || trip.Scenario != scenario {
		t.Fatalf("unexpected result: %+v", trip)
	}
	var distance, walk, wait, ride float64
	boardings := 0
	for _, leg := range trip.Legs {
		if len(leg.Geometry) == 0 || !finiteNonnegative(leg.Seconds) || !finiteNonnegative(leg.Meters) {
			t.Fatalf("invalid trip leg: %+v", leg)
		}
		distance += leg.Meters
		switch leg.Kind {
		case Walk:
			walk += leg.Seconds
		case Wait:
			wait += leg.Seconds
			boardings++
		case Ride:
			ride += leg.Seconds
		}
	}
	if trip.Boardings != boardings || trip.Transfers != max(0, boardings-1) {
		t.Fatalf("inconsistent boarding/transfer counts: %+v", trip)
	}
	checkNear(t, trip.WalkSeconds, walk)
	checkNear(t, trip.WaitSeconds, wait)
	checkNear(t, trip.RideSeconds, ride)
	checkNear(t, trip.Meters, distance)
	checkNear(t, trip.TotalSeconds, walk+wait+ride)
}

func checkNear(t *testing.T, got, want float64) {
	t.Helper()
	if !finiteNonnegative(got) || !finiteNonnegative(want) || math.Abs(got-want) > 1e-8 {
		t.Fatalf("got %.12g, want %.12g", got, want)
	}
}
