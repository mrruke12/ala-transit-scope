package routing

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
)

func TestReverseTableAgainstForwardReference(t *testing.T) {
	e := fixture(t, 40)
	// This is reachable from the graph, but not vice versa for every node.
	target := geo.GeoPoint{Lat: 43.0005, Lon: 76.02}
	for _, scenario := range []graph.Scenario{graph.Optimistic, graph.Pessimistic} {
		table, err := e.BuildTable(t.Context(), target, scenario)
		if err != nil {
			t.Fatal(err)
		}
		for i := range e.graph.NodeCount() {
			start := graph.NodeID(i)
			times := infiniteTimes(e.graph.NodeCount())
			times[start] = 0
			forwardDijkstra(e, times, scenario)
			want := referenceTail(e, times, target)
			got, ok := table.TimeFromNode(start)
			if ok == math.IsInf(want, 1) {
				t.Fatalf("node %d, scenario %d: got %g (%t), reference %g", start, scenario, got, ok, want)
			}
			if ok {
				checkNear(t, got, want)
				checkForwardLinks(t, table, start)
			}
		}
	}
}

func checkForwardLinks(t *testing.T, table *Table, node graph.NodeID) {
	t.Helper()
	g := table.engine.graph
	for range g.NodeCount() {
		step := table.entries[node]
		if !step.viaEdge {
			if _, ok := g.StopNode(node); !ok || !finiteNonnegative(step.seconds) {
				t.Fatalf("invalid terminal link at node %d", node)
			}
			return
		}
		edge, ok := g.Edge(step.next)
		if !ok || edge.From != node {
			t.Fatalf("invalid forward edge at node %d", node)
		}
		seconds, _ := table.engine.weights.Seconds(step.next, table.scenario)
		checkNear(t, step.seconds, seconds+table.entries[edge.To].seconds)
		node = edge.To
	}
	t.Fatal("forward links form a cycle")
}

func TestRealTrips(t *testing.T) {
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
	c, err := config.Defaults().Validate()
	if err != nil {
		t.Fatal(err)
	}
	e := makeEngine(t, d, c)
	origin := geo.GeoPoint{Lat: 43.232, Lon: 76.855}
	target := geo.GeoPoint{Lat: 43.251, Lon: 76.945}
	trips, err := e.Plan(t.Context(), origin, target)
	if err != nil {
		t.Fatal(err)
	}
	for _, trip := range []Trip{trips.Optimistic, trips.Pessimistic} {
		expectTrip(t, trip, origin, target, trip.Scenario)
		checkNear(t, trip.TotalSeconds, referenceBetween(e, origin, target, trip.Scenario))
		if trip.Boardings == 0 {
			t.Fatalf("scenario %d should use public transport", trip.Scenario)
		}
		t.Logf("scenario %d: %.3f seconds, %d boardings", trip.Scenario, trip.TotalSeconds, trip.Boardings)
	}
}

// The small-graph reference uses forward Dijkstra with a linear minimum scan.
func forwardDijkstra(e *Engine, times []float64, scenario graph.Scenario) {
	settled := make([]bool, len(times))
	for {
		next := -1
		best := math.Inf(1)
		for i, seconds := range times {
			if !settled[i] && seconds < best {
				next, best = i, seconds
			}
		}
		if next < 0 {
			return
		}
		settled[next] = true
		for id := range e.graph.Outgoing(graph.NodeID(next)) {
			edge, _ := e.graph.Edge(id)
			seconds, _ := e.weights.Seconds(id, scenario)
			if total := best + seconds; total <= e.config.MaxTripSeconds && total < times[edge.To] {
				times[edge.To] = total
			}
		}
	}
}

func infiniteTimes(count int) []float64 {
	times := make([]float64, count)
	for i := range times {
		times[i] = math.Inf(1)
	}
	return times
}

// Forward Bellman-Ford with exhaustive edge scans is the independent
// reference. It uses original edges and never reads a reverse table or queue.
func forwardRelax(e *Engine, times []float64, scenario graph.Scenario) {
	for range len(times) - 1 {
		changed := false
		for i := range e.graph.EdgeCount() {
			id := graph.EdgeID(i)
			edge, _ := e.graph.Edge(id)
			seconds, _ := e.weights.Seconds(id, scenario)
			travel := times[edge.From] + seconds
			if travel <= e.config.MaxTripSeconds && travel < times[edge.To] {
				times[edge.To] = travel
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

func referenceTail(e *Engine, times []float64, target geo.GeoPoint) float64 {
	best := math.Inf(1)
	for i := range e.graph.StopCount() {
		stop, _ := e.graph.StopNode(graph.NodeID(i))
		meters := geo.Distance(stop.Point, target)
		if meters <= e.config.AccessRadiusMeters {
			seconds := times[i] + meters*e.config.WalkingFactor/e.config.WalkMPS
			if seconds <= e.config.MaxTripSeconds {
				best = min(best, seconds)
			}
		}
	}
	return best
}

func referenceBetween(e *Engine, origin, target geo.GeoPoint, scenario graph.Scenario) float64 {
	times := infiniteTimes(e.graph.NodeCount())
	for i := range e.graph.StopCount() {
		stop, _ := e.graph.StopNode(graph.NodeID(i))
		meters := geo.Distance(stop.Point, origin)
		if meters <= e.config.AccessRadiusMeters {
			times[i] = meters * e.config.WalkingFactor / e.config.WalkMPS
		}
	}
	forwardRelax(e, times, scenario)
	best := referenceTail(e, times, target)
	if direct := geo.Distance(origin, target) * e.config.WalkingFactor / e.config.WalkMPS; direct <= e.config.MaxTripSeconds {
		best = min(best, direct)
	}
	return best
}
