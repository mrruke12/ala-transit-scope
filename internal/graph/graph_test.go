package graph

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
)

const fixtureStops = `[
	{"id":101,"name":{"ru":"A","kk":"A","en":"A"},"point":[43,76],"routes":[11]},
	{"id":502,"name":{"ru":"B","kk":"B","en":"B"},"point":[43,76.002],"routes":[11,12]},
	{"id":9001,"name":{"ru":"C","kk":"C","en":"C"},"point":[43,76],"routes":[12,13]},
	{"id":20271501,"name":{"ru":"D","kk":"D","en":"D"},"point":[43,76.02],"routes":[13]}
]`

const fixtureRoutes = `[
	{"id":11,"typeId":0,"name":{"ru":"bus","kk":"bus","en":"bus"},"directions":[
		{"index":2,"ladId":1,"distance":400,"line":[[43,76],[43,76.002],[43.001,76.002],[43,76]],"stops":[
			{"stopId":101,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},
			{"stopId":502,"latitude":43,"longitude":76.002,"distance":160,"offsetDistance":0},
			{"stopId":101,"latitude":43,"longitude":76,"distance":400,"offsetDistance":0}]},
		{"index":7,"ladId":2,"distance":160,"line":[[43,76.002],[43,76]],"stops":[
			{"stopId":502,"latitude":43,"longitude":76.002,"distance":0,"offsetDistance":0},
			{"stopId":101,"latitude":43,"longitude":76,"distance":160,"offsetDistance":0}]}]},
	{"id":12,"typeId":1,"name":{"ru":"trolley","kk":"trolley","en":"trolley"},"directions":[
		{"index":9,"ladId":3,"distance":160,"line":[[43,76],[43,76.002]],"stops":[
			{"stopId":9001,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},
			{"stopId":502,"latitude":43,"longitude":76.002,"distance":160,"offsetDistance":0}]}]},
	{"id":13,"typeId":2,"name":{"ru":"metro","kk":"metro","en":"metro"},"directions":[
		{"index":0,"ladId":4,"distance":1600,"line":[[43,76],[43,76.02]],"stops":[
			{"stopId":9001,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},
			{"stopId":20271501,"latitude":43,"longitude":76.02,"distance":1600,"offsetDistance":0}]}]}
]`

func TestGraphTopology(t *testing.T) {
	d, index := fixture(t)
	g := mustBuild(t, d, index, 200)
	if g.NodeCount() != 13 || g.StopCount() != 4 || g.EdgeCount() != 29 {
		t.Fatalf("unexpected graph size: nodes %d, stops %d, edges %d", g.NodeCount(), g.StopCount(), g.EdgeCount())
	}
	checkTopology(t, d, g)

	physical, ok := g.StopNodeID(101)
	if !ok || physical != 0 {
		t.Fatalf("physical stop lookup: %d, %t", physical, ok)
	}
	first, middle, last := routeID(t, g, 11, 2, 0), routeID(t, g, 11, 2, 1), routeID(t, g, 11, 2, 2)
	if first == last {
		t.Fatal("terminal visit shares the departure vertex")
	}
	for _, node := range []NodeID{first, last, routeID(t, g, 11, 7, 1)} {
		visit, _ := g.RouteNode(node)
		if visit.Stop != physical {
			t.Fatalf("visit %d should reference the physical stop: %+v", node, visit)
		}
		requireEdge(t, g, physical, node, Board)
		requireEdge(t, g, node, physical, Alight)
	}
	ride := requireEdge(t, g, middle, last, Ride)
	want := []geo.GeoPoint{{Lat: 43, Lon: 76.002}, {Lat: 43.001, Lon: 76.002}, {Lat: 43, Lon: 76}}
	path, err := g.EdgeGeometry(ride)
	if err != nil || !slices.Equal(path, want) {
		t.Fatalf("ride geometry %v, %v; want %v", path, err, want)
	}
	path[0] = geo.GeoPoint{}
	path, err = g.EdgeGeometry(ride)
	if err != nil || !slices.Equal(path, want) {
		t.Fatalf("geometry exposed mutable graph data: %v, %v", path, err)
	}
	if _, ok := g.RouteNodeID(11, 2, 3); ok {
		t.Fatal("out-of-bounds route visit was accepted")
	}
	if _, ok := g.Edge(EdgeID(g.EdgeCount())); ok {
		t.Fatal("out-of-bounds edge was accepted")
	}
	if got := slices.Collect(g.Incoming(NodeID(g.NodeCount()))); len(got) != 0 {
		t.Fatalf("out-of-bounds incoming edges: %v", got)
	}
	// An early break must not corrupt adjacency or state shared by later readers.
	for range g.Outgoing(physical) {
		break
	}
	checkTopology(t, d, g)
}

func TestRepeatedConsecutiveStop(t *testing.T) {
	const first = `{"stopId":101,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},`
	repeated := strings.Replace(fixtureRoutes, first, first+first, 1)
	d, _, err := dataset.Load(strings.NewReader(repeated), strings.NewReader(fixtureStops))
	if err != nil {
		t.Fatal(err)
	}
	index, err := spatial.Build(d.Projection(), d.StopPoints())
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Defaults().Validate()
	if err != nil {
		t.Fatal(err)
	}
	g := mustBuild(t, d, index, c.TransferRadiusMeters)
	from, to := routeID(t, g, 11, 2, 0), routeID(t, g, 11, 2, 1)
	if from == to {
		t.Fatal("consecutive visits were merged")
	}
	id := requireEdge(t, g, from, to, Ride)
	e, _ := g.Edge(id)
	points, err := g.EdgeGeometry(id)
	if e.Meters != 0 || err != nil || len(points) != 1 {
		t.Fatalf("expected a zero-length Ride, geometry %v, edge %+v, error %v", points, e, err)
	}
	w, err := g.NewWeights(c)
	if err != nil {
		t.Fatal(err)
	}
	checkSeconds(t, w, id, 0, 0)
}

func TestTransferRadius(t *testing.T) {
	d, index := fixture(t)
	points := d.StopPoints()
	boundary := geo.Distance(points[0], points[1])
	for _, tc := range []struct {
		radius float64
		edges  int
	}{{0, 2}, {math.Nextafter(boundary, 0), 2}, {boundary, 6}} {
		g := mustBuild(t, d, index, tc.radius)
		if got := checkTopology(t, d, g)[Walk]; got != tc.edges {
			t.Fatalf("radius %g: got %d Walk edges, want %d", tc.radius, got, tc.edges)
		}
	}
	points[0], points[1] = points[1], points[0]
	wrong, err := spatial.Build(d.Projection(), points)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(d, wrong, boundary); err == nil {
		t.Fatal("accepted an index with a different stop order")
	}
	if _, err := Build(d, index, math.NaN()); err == nil {
		t.Fatal("accepted an invalid transfer radius")
	}
}

func TestWeights(t *testing.T) {
	d, index := fixture(t)
	u := config.Defaults()
	u.TransferRadiusMeters = 200
	u.BusKMH, u.TrolleybusKMH, u.MetroKMH = 36, 72, 108
	g := mustBuild(t, d, index, u.TransferRadiusMeters)
	c, err := u.Validate()
	if err != nil {
		t.Fatal(err)
	}
	w, err := g.NewWeights(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		route int64
		dir   int
		speed float64
	}{{11, 2, 10}, {12, 9, 20}, {13, 0, 30}} {
		from, to := routeID(t, g, tc.route, tc.dir, 0), routeID(t, g, tc.route, tc.dir, 1)
		ride := requireEdge(t, g, from, to, Ride)
		e, _ := g.Edge(ride)
		checkSeconds(t, w, ride, e.Meters/tc.speed, e.Meters/tc.speed)
	}
	board := requireEdge(t, g, 0, routeID(t, g, 11, 2, 0), Board)
	checkSeconds(t, w, board, 0, 900)
	walk := requireEdge(t, g, 0, 1, Walk)
	e, _ := g.Edge(walk)
	checkSeconds(t, w, walk, e.Meters*c.WalkingFactor/c.WalkMPS, e.Meters*c.WalkingFactor/c.WalkMPS)
	alight := requireEdge(t, g, routeID(t, g, 11, 2, 0), 0, Alight)
	checkSeconds(t, w, alight, 0, 0)

	c.BusMPS *= 2
	c.WalkMPS *= 2
	c.MinWaitSeconds, c.MaxWaitSeconds = 15, 90
	updated, err := g.NewWeights(c)
	if err != nil {
		t.Fatal(err)
	}
	checkSeconds(t, updated, board, 15, 90)
	checkSeconds(t, w, board, 0, 900)
	checkSeconds(t, updated, walk, e.Meters*c.WalkingFactor/c.WalkMPS, e.Meters*c.WalkingFactor/c.WalkMPS)
	from, to := routeID(t, g, 11, 2, 0), routeID(t, g, 11, 2, 1)
	ride := requireEdge(t, g, from, to, Ride)
	edge, _ := g.Edge(ride)
	checkSeconds(t, updated, ride, edge.Meters/20, edge.Meters/20)
	checkSeconds(t, w, ride, edge.Meters/10, edge.Meters/10)

	for _, change := range []func(*config.Config){
		func(c *config.Config) { c.TransferRadiusMeters++ },
		func(c *config.Config) { c.MinWaitSeconds = c.MaxWaitSeconds + 1 },
		func(c *config.Config) { c.WalkMPS = math.NaN() },
		func(c *config.Config) { c.BusMPS = math.SmallestNonzeroFloat64 },
		func(c *config.Config) { c.WalkingFactor = math.Inf(1) },
	} {
		invalid := c
		change(&invalid)
		if _, err := g.NewWeights(invalid); err == nil {
			t.Fatalf("accepted invalid weights configuration: %+v", invalid)
		}
	}
	if _, ok := w.Seconds(board, 2); ok {
		t.Fatal("accepted an invalid scenario")
	}
}

func TestConcurrentGraphReads(t *testing.T) {
	d, index := fixture(t)
	c, err := config.Defaults().Validate()
	if err != nil {
		t.Fatal(err)
	}
	g := mustBuild(t, d, index, c.TransferRadiusMeters)
	w, err := g.NewWeights(c)
	if err != nil {
		t.Fatal(err)
	}
	for range 8 {
		t.Run("worker", func(t *testing.T) {
			t.Parallel()
			checkTopology(t, d, g)
			for id := range g.EdgeCount() {
				if seconds, ok := w.Seconds(EdgeID(id), Pessimistic); !ok || !finiteNonnegative(seconds) {
					t.Fatalf("edge %d has invalid duration %g", id, seconds)
				}
			}
		})
	}
}

func fixture(t *testing.T) (*dataset.Dataset, *spatial.Index) {
	t.Helper()
	d, _, err := dataset.Load(strings.NewReader(fixtureRoutes), strings.NewReader(fixtureStops))
	if err != nil {
		t.Fatal(err)
	}
	index, err := spatial.Build(d.Projection(), d.StopPoints())
	if err != nil {
		t.Fatal(err)
	}
	return d, index
}

func mustBuild(t *testing.T, d *dataset.Dataset, index *spatial.Index, radius float64) *Graph {
	t.Helper()
	g, err := Build(d, index, radius)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func routeID(t *testing.T, g *Graph, route int64, dir, visit int) NodeID {
	t.Helper()
	id, ok := g.RouteNodeID(route, dir, visit)
	if !ok {
		t.Fatalf("missing node for %d/%d/%d", route, dir, visit)
	}
	return id
}

func requireEdge(t *testing.T, g *Graph, from, to NodeID, kind EdgeKind) EdgeID {
	t.Helper()
	for id := range g.Outgoing(from) {
		if edge, _ := g.Edge(id); edge.Kind == kind && edge.To == to {
			return id
		}
	}
	t.Fatalf("missing edge of kind %d from %d to %d", kind, from, to)
	return 0
}

func checkSeconds(t *testing.T, w *Weights, id EdgeID, optimistic, pessimistic float64) {
	t.Helper()
	for scenario, want := range []float64{optimistic, pessimistic} {
		if got, ok := w.Seconds(id, Scenario(scenario)); !ok || math.Abs(got-want) > 1e-9 {
			t.Fatalf("edge %d, scenario %d: duration %g, want %g", id, scenario, got, want)
		}
	}
}

func checkTopology(t *testing.T, d *dataset.Dataset, g *Graph) [4]int {
	t.Helper()
	outSeen, inSeen := make([]int, g.EdgeCount()), make([]int, g.EdgeCount())
	for n := range g.NodeCount() {
		for id := range g.Outgoing(NodeID(n)) {
			if e, ok := g.Edge(id); !ok || e.From != NodeID(n) {
				t.Fatalf("outgoing edge %d at node %d: %+v", id, n, e)
			}
			outSeen[id]++
		}
		for id := range g.Incoming(NodeID(n)) {
			if e, ok := g.Edge(id); !ok || e.To != NodeID(n) {
				t.Fatalf("incoming edge %d at node %d: %+v", id, n, e)
			}
			inSeen[id]++
		}
	}

	var counts [4]int
	for i := range g.EdgeCount() {
		if outSeen[i] != 1 || inSeen[i] != 1 {
			t.Fatalf("edge %d appears %d/%d times", i, outSeen[i], inSeen[i])
		}
		e, _ := g.Edge(EdgeID(i))
		if !finiteNonnegative(e.Meters) {
			t.Fatalf("edge %d has invalid length %g", i, e.Meters)
		}
		fromVisit, fromOnboard := g.RouteNode(e.From)
		toVisit, toOnboard := g.RouteNode(e.To)
		switch e.Kind {
		case Ride:
			if !fromOnboard || !toOnboard || fromVisit.RouteID != toVisit.RouteID ||
				fromVisit.DirectionIndex != toVisit.DirectionIndex || fromVisit.StopPosition+1 != toVisit.StopPosition ||
				e.Meters != toVisit.LinePosition.Meters-fromVisit.LinePosition.Meters {
				t.Fatalf("invalid Ride edge: %+v", e)
			}
			if line, err := g.EdgeGeometry(EdgeID(i)); err != nil || len(line) == 0 {
				t.Fatalf("invalid Ride geometry for edge %d: %v", i, err)
			}
		case Board:
			if fromOnboard || !toOnboard || e.From != toVisit.Stop || e.Meters != 0 {
				t.Fatalf("invalid Board edge: %+v", e)
			}
		case Alight:
			if !fromOnboard || toOnboard || e.To != fromVisit.Stop || e.Meters != 0 {
				t.Fatalf("invalid Alight edge: %+v", e)
			}
		case Walk:
			a, aOK := g.StopNode(e.From)
			b, bOK := g.StopNode(e.To)
			if !aOK || !bOK || e.From == e.To || e.Meters > g.TransferRadiusMeters() ||
				e.Meters != geo.Distance(a.Point, b.Point) {
				t.Fatalf("invalid Walk edge: %+v", e)
			}
			back, _ := g.Edge(requireEdge(t, g, e.To, e.From, Walk))
			if back.Meters != e.Meters {
				t.Fatalf("asymmetric Walk edge: %+v and %+v", e, back)
			}
		default:
			t.Fatalf("unknown edge kind: %+v", e)
		}
		counts[e.Kind]++
	}
	var visits, rides int
	for _, route := range d.Routes() {
		for _, dir := range route.Directions {
			for p, v := range dir.Stops {
				node := routeID(t, g, route.ID, dir.Index, p)
				stop := NodeID(v.StopIndex)
				requireEdge(t, g, stop, node, Board)
				requireEdge(t, g, node, stop, Alight)
				if p > 0 {
					last := routeID(t, g, route.ID, dir.Index, p-1)
					requireEdge(t, g, last, node, Ride)
					rides++
				}
				visits++
			}
		}
	}
	if counts[Board] != visits || counts[Alight] != visits || counts[Ride] != rides || g.NodeCount() != g.StopCount()+visits {
		t.Fatalf("wrong transit counts: %v, visits %d, rides %d", counts, visits, rides)
	}
	return counts
}
