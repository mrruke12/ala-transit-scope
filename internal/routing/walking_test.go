package routing

import (
	"context"
	"errors"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
	"math"
	"testing"
)

func networkEngine(t *testing.T, transfer float64) *Engine {
	t.Helper()
	e := fixture(t, transfer)
	points := []geo.GeoPoint{{Lat: 43, Lon: 76}, {Lat: 43, Lon: 76.01}, {Lat: 43, Lon: 76.0104}, {Lat: 43, Lon: 76.02}, {Lat: 43, Lon: 76.04}}
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 42.9, Lon: 75.9}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}}}
	for _, p := range points {
		n.Nodes = append(n.Nodes, walking.Node{Point: p})
	}
	// Integral edge costs permit an independent finite expanded-state reference.
	for j, m := range []float64{800, 32, 800, 1600} {
		n.Edges = append(n.Edges, walking.Edge{From: uint32(j), To: uint32(j + 1), WayID: int64(j + 1), Meters: m}, walking.Edge{From: uint32(j + 1), To: uint32(j), WayID: int64(j + 1), Meters: m})
	}
	wi, err := walking.NewIndex(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.graph.WithWalkingNetwork(t.Context(), wi, 50)
	if err != nil {
		t.Fatal(err)
	}
	e, err = New(g, e.index, e.config)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func assertMeasuredTrip(t *testing.T, trip Trip) {
	t.Helper()
	if !trip.Reachable {
		return
	}
	var total, meters float64
	for _, leg := range trip.Legs {
		total += leg.Seconds
		meters += leg.Meters
		if len(leg.Geometry) == 0 {
			t.Fatal("empty geometry")
		}
	}
	if math.Abs(total-trip.TotalSeconds) > 1e-7 || math.Abs(meters-trip.Meters) > 1e-7 || math.Abs(trip.WalkSeconds+trip.WaitSeconds+trip.RideSeconds-trip.TotalSeconds) > 1e-7 {
		t.Fatalf("restored cost mismatch %+v", trip)
	}
}
func TestNetworkTransfersAndConstraints(t *testing.T) {
	start, end := geo.GeoPoint{Lat: 43, Lon: 76}, geo.GeoPoint{Lat: 43, Lon: 76.04}
	for _, radius := range []float64{31, 32, 40} {
		e := networkEngine(t, radius)
		result, err := e.Plan(t.Context(), start, end)
		if err != nil {
			t.Fatal(err)
		}
		for _, trip := range []Trip{result.Optimistic, result.Pessimistic} {
			assertMeasuredTrip(t, trip)
		}
		if result.Optimistic.TotalSeconds > result.Pessimistic.TotalSeconds {
			t.Fatal("waiting scenarios inverted")
		}
		if radius < 32 && result.Optimistic.Transfers != 0 {
			t.Fatal("transfer exceeded walking budget")
		}
		if radius >= 32 && result.Optimistic.Transfers != 1 {
			t.Fatalf("network transfer missing: %+v", result.Optimistic)
		}
	}
}
func TestNetworkSameSegmentAndIsolation(t *testing.T) {
	e := networkEngine(t, 40)
	a, b := geo.GeoPoint{Lat: 43, Lon: 76.021}, geo.GeoPoint{Lat: 43, Lon: 76.022}
	result, err := e.Plan(t.Context(), a, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, trip := range []Trip{result.Optimistic, result.Pessimistic} {
		if !trip.Reachable || trip.Boardings != 0 || math.Abs(trip.Meters-80) > 1e-6 {
			t.Fatalf("direct subsegment %+v", trip)
		}
		assertMeasuredTrip(t, trip)
	}
	off := geo.GeoPoint{Lat: 43.01, Lon: 76.022}
	result, err = e.Plan(t.Context(), off, b)
	if err != nil {
		t.Fatal(err)
	}
	if result.Optimistic.Reachable || result.Pessimistic.Reachable {
		t.Fatal("off-network point used straight fallback")
	}
	e.config.MaxTripSeconds = 1
	result, err = e.Plan(t.Context(), a, b)
	if err != nil {
		t.Fatal(err)
	}
	if result.Optimistic.Reachable {
		t.Fatal("ignored full trip limit")
	}
}
func TestNetworkAccessBudgetAndCancellation(t *testing.T) {
	e := networkEngine(t, 40)
	// A point 160m before the boarding stop cannot use that service with 100m access.
	start, end := geo.GeoPoint{Lat: 43, Lon: 76.008}, geo.GeoPoint{Lat: 43, Lon: 76.04}
	trip, err := e.Plan(t.Context(), start, end)
	if err != nil {
		t.Fatal(err)
	}
	if trip.Optimistic.Boardings != 0 {
		t.Fatalf("initial access exceeded: %+v", trip.Optimistic)
	}
	// Ending 160m after a stop cannot alight there with a 100m egress limit.
	trip, err = e.Plan(t.Context(), geo.GeoPoint{Lat: 43, Lon: 76}, geo.GeoPoint{Lat: 43, Lon: 76.022})
	if err != nil {
		t.Fatal(err)
	}
	assertMeasuredTrip(t, trip.Optimistic)
	for _, leg := range trip.Optimistic.Legs {
		if leg.Kind == Ride && leg.ToStop != nil && leg.ToStop.StopID == 104 {
			t.Fatal("final egress exceeded")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = e.BuildTable(ctx, end, graph.Optimistic); err != context.Canceled {
		t.Fatal(err)
	}
}

type referenceState struct {
	node    graph.NodeID
	walk    int
	transit bool
	ridden  bool
}

// Independent forward label-correcting search over integer resource states;
// it does not use reverse labels, dominance, or the production search queue.
func forwardNetworkReference(e *Engine, from, to graph.NodeID, scenario graph.Scenario) float64 {
	first := referenceState{node: from}
	costs := map[referenceState]float64{first: 0}
	queue := []referenceState{first}
	best := math.Inf(1)
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		seconds := costs[s]
		if seconds > e.config.MaxTripSeconds || seconds >= best {
			continue
		}
		if s.node == to && (!s.transit || float64(s.walk) <= e.config.AccessRadiusMeters) {
			best = min(best, seconds)
		}
		for id := range e.graph.Outgoing(s.node) {
			edge, _ := e.graph.Edge(id)
			weight, _ := e.weights.Seconds(id, scenario)
			next := s
			next.node = edge.To
			switch edge.Kind {
			case graph.Walk:
				next.walk += int(math.Round(edge.Meters))
				if next.transit && float64(next.walk) > max(e.config.AccessRadiusMeters, e.config.TransferRadiusMeters) {
					continue
				}
			case graph.Board:
				budget := e.config.AccessRadiusMeters
				if s.transit {
					budget = e.config.TransferRadiusMeters
				}
				if float64(s.walk) > budget {
					continue
				}
				next.walk = 0
				next.transit = true
				next.ridden = false
			case graph.Ride:
				next.ridden = s.ridden || edge.Meters > 0
			case graph.Alight:
				if !s.ridden {
					continue
				}
				next.ridden = false
				next.walk = 0
			}
			value := seconds + weight
			if old, ok := costs[next]; (!ok || value < old) && value <= e.config.MaxTripSeconds {
				costs[next] = value
				queue = append(queue, next)
			}
		}
	}
	return best
}
func TestNetworkReverseAgainstForwardResourceReference(t *testing.T) {
	e := networkEngine(t, 40)
	for _, access := range []float64{0, 100, 900} {
		e.config.AccessRadiusMeters = access
		for _, scenario := range []graph.Scenario{graph.Optimistic, graph.Pessimistic} {
			for target := 0; target < e.graph.StopCount(); target++ {
				stop, _ := e.graph.StopNode(graph.NodeID(target))
				table, err := e.BuildTable(t.Context(), stop.Point, scenario)
				if err != nil {
					t.Fatal(err)
				}
				for origin := 0; origin < e.graph.StopCount(); origin++ {
					s, _ := e.graph.StopNode(graph.NodeID(origin))
					candidate, err := table.BestOrigin(t.Context(), s.Point)
					if err != nil {
						t.Fatal(err)
					}
					got, ok := candidate.Time()
					want := forwardNetworkReference(e, graph.NodeID(origin), graph.NodeID(target), scenario)
					if ok == math.IsInf(want, 1) || ok && math.Abs(got-want) > 1e-6 {
						t.Fatalf("access %g scenario %d %d->%d got %g (%t) want %g", access, scenario, origin, target, got, ok, want)
					}
					trip, err := table.RestoreRoute(t.Context(), candidate)
					if err != nil {
						t.Fatal(err)
					}
					assertMeasuredTrip(t, trip)
				}
			}
		}
	}
}

func TestNetworkWalkGeometryFollowsDetourAndComponents(t *testing.T) {
	e := fixture(t, 40)
	a, corner, b := geo.GeoPoint{Lat: 43.01, Lon: 76}, geo.GeoPoint{Lat: 43.011, Lon: 76}, geo.GeoPoint{Lat: 43.011, Lon: 76.001}
	c, d := geo.GeoPoint{Lat: 43.012, Lon: 76.001}, geo.GeoPoint{Lat: 43.012, Lon: 76.002}
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 42.9, Lon: 75.9}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}}, Nodes: []walking.Node{{Point: a}, {Point: corner}, {Point: b}, {Point: c}, {Point: d}}}
	for _, pair := range [][2]uint32{{0, 1}, {1, 2}, {3, 4}} {
		x, y := pair[0], pair[1]
		m := geo.Distance(n.Nodes[x].Point, n.Nodes[y].Point)
		n.Edges = append(n.Edges, walking.Edge{From: x, To: y, WayID: int64(x + 1), Meters: m}, walking.Edge{From: y, To: x, WayID: int64(x + 1), Meters: m})
	}
	wi, err := walking.NewIndex(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.graph.WithWalkingNetwork(t.Context(), wi, 50)
	if err != nil {
		t.Fatal(err)
	}
	e, err = New(g, e.index, e.config)
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.Plan(t.Context(), a, b)
	if err != nil {
		t.Fatal(err)
	}
	trip := result.Optimistic
	want := geo.Distance(a, corner) + geo.Distance(corner, b)
	if !trip.Reachable || trip.Boardings != 0 || math.Abs(trip.Meters-want) > 1e-6 || len(trip.Legs) != 1 {
		t.Fatalf("detour route %+v", trip)
	}
	found := false
	for _, p := range trip.Legs[0].Geometry {
		if p == corner {
			found = true
		}
	}
	if !found {
		t.Fatal("corner omitted from network geometry")
	}
	assertMeasuredTrip(t, trip)
	result, err = e.Plan(t.Context(), a, d)
	if err != nil {
		t.Fatal(err)
	}
	if result.Optimistic.Reachable || result.Pessimistic.Reachable {
		t.Fatal("isolated components bridged by direct walking")
	}
}

func TestNetworkCannotRenewWalkBudgetWithoutRiding(t *testing.T) {
	e := networkEngine(t, 40)
	e.config.AccessRadiusMeters = 0
	result, err := e.Plan(t.Context(), geo.GeoPoint{Lat: 43, Lon: 76}, geo.GeoPoint{Lat: 43, Lon: 76.0104})
	if err != nil {
		t.Fatal(err)
	}
	// Alighting 32m before the goal, followed by boarding and immediately
	// alighting another service at the goal, must not bypass a zero egress limit.
	if result.Optimistic.Boardings != 0 || math.Abs(result.Optimistic.Meters-832) > 1e-6 {
		t.Fatalf("phantom boarding renewed walking budget: %+v", result.Optimistic)
	}
}

func TestNetworkRejectsInvalidTransferBudget(t *testing.T) {
	e := networkEngine(t, 40)
	for _, value := range []float64{-1, math.Inf(1), math.NaN()} {
		c := e.config
		c.TransferRadiusMeters = value
		if _, err := New(e.graph, e.index, c); err == nil {
			t.Fatal("invalid transfer budget accepted")
		}
	}
}

func TestNetworkExactStopAvoidsConnectorRoundTrip(t *testing.T) {
	e := fixture(t, 40)
	a, b := geo.GeoPoint{Lat: 43.0001, Lon: 76}, geo.GeoPoint{Lat: 43.0001, Lon: 76.04}
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 42.9, Lon: 75.9}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}}, Nodes: []walking.Node{{Point: a}, {Point: b}}, Edges: []walking.Edge{{From: 0, To: 1, WayID: 1, Meters: 3200}, {From: 1, To: 0, WayID: 1, Meters: 3200}}}
	wi, err := walking.NewIndex(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.graph.WithWalkingNetwork(t.Context(), wi, 50)
	if err != nil {
		t.Fatal(err)
	}
	e.config.AccessRadiusMeters = 0
	e, err = New(g, e.index, e.config)
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.Plan(t.Context(), geo.GeoPoint{Lat: 43, Lon: 76}, geo.GeoPoint{Lat: 43, Lon: 76.04})
	if err != nil {
		t.Fatal(err)
	}
	for _, trip := range []Trip{result.Optimistic, result.Pessimistic} {
		if !trip.Reachable || trip.WalkSeconds != 0 || trip.Boardings != 1 {
			t.Fatalf("exact stop forced connector round trip %+v", trip)
		}
		for _, leg := range trip.Legs {
			if leg.Kind == Walk && (leg.Meters != 0 || len(leg.Geometry) != 1) {
				t.Fatal("phantom walking geometry at exact stop")
			}
		}
		assertMeasuredTrip(t, trip)
	}
}

func TestTargetWithoutSnapIsErrorNotEmptyAccessibilityTable(t *testing.T) {
	e := networkEngine(t, 40)
	_, err := e.BuildTable(t.Context(), geo.GeoPoint{Lat: 43.09, Lon: 76.09}, graph.Optimistic)
	if !errors.Is(err, ErrTargetUnsnapped) {
		t.Fatalf("invalid target silently produced an empty map: %v", err)
	}
}
func TestCoordinateAttachmentUsesConfiguredApproachBeyondFiftyMeters(t *testing.T) {
	e := networkEngine(t, 40)
	e.config.AccessRadiusMeters = 200
	point := geo.GeoPoint{Lat: 43.001, Lon: 76.025}
	origin, err := e.ConnectOrigin(t.Context(), point)
	if err != nil {
		t.Fatal(err)
	}
	if !origin.snapped || origin.attachment.Snap.Meters < 100 {
		t.Fatal("coordinate retained hidden 50m ceiling")
	}
	table, err := e.BuildTable(t.Context(), geo.GeoPoint{Lat: 43, Lon: 76.03}, graph.Optimistic)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := table.BestConnectedOrigin(origin)
	if err != nil {
		t.Fatal(err)
	}
	trip, err := table.RestoreRoute(t.Context(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	if !trip.Reachable {
		t.Fatal("safe approach beyond 50m remains unreachable")
	}
	assertMeasuredTrip(t, trip)
}
