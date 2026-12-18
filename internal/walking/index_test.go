package walking

import (
	"context"
	"math/rand/v2"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

func sampleNetwork() *Network {
	a, b := geo.GeoPoint{Lat: 43, Lon: 76}, geo.GeoPoint{Lat: 43, Lon: 76.01}
	return &Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 42.9, Lon: 75.9}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}},
		Nodes: []Node{{ID: 1, Point: a}, {ID: 2, Point: b}},
		Edges: []Edge{{From: 0, To: 1, WayID: 1, Meters: geo.Distance(a, b)}}}
}
func mustIndex(t *testing.T, n *Network) *Index {
	t.Helper()
	i, e := NewIndex(context.Background(), n)
	if e != nil {
		t.Fatal(e)
	}
	return i
}
func TestSnapDirectionAndLevel(t *testing.T) {
	n := sampleNetwork()
	i := mustIndex(t, n)
	a, e := i.Snap(geo.GeoPoint{Lat: 43, Lon: 76.002}, 1)
	if e != nil {
		t.Fatal(e)
	}
	b, e := i.Snap(geo.GeoPoint{Lat: 43, Lon: 76.008}, 1)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := i.DirectMeters(a, b); !ok {
		t.Fatal("forward path lost")
	}
	if _, ok := i.DirectMeters(b, a); ok {
		t.Fatal("oneway reversed")
	}
	for _, kind := range []string{"bridge", "tunnel", "layer", "level"} {
		n := sampleNetwork()
		switch kind {
		case "bridge":
			n.Edges[0].Bridge = true
		case "tunnel":
			n.Edges[0].Tunnel = true
		case "layer":
			n.Edges[0].Layer = "1"
		case "level":
			n.Edges[0].Level = "2"
		}
		if _, err := mustIndex(t, n).Snap(geo.GeoPoint{Lat: 43, Lon: 76.005}, 50); err != ErrNoSnap {
			t.Fatalf("%s snap: %v", kind, err)
		}
	}
}
func TestConnectorObstacles(t *testing.T) {
	point := geo.GeoPoint{Lat: 43.0002, Lon: 76.005}
	wall := []geo.GeoPoint{{Lat: 43.0001, Lon: 76.004}, {Lat: 43.0001, Lon: 76.006}}
	n := sampleNetwork()
	n.Obstacles = []Obstacle{{Tags: map[string]string{"barrier": "wall"}, Points: wall}}
	if _, e := mustIndex(t, n).Snap(point, 50); e != ErrNoSnap {
		t.Fatal("crossed wall", e)
	}
	n.Obstacles[0].Tags = map[string]string{"barrier": "gate", "foot": "yes"}
	if _, e := mustIndex(t, n).Snap(point, 50); e != nil {
		t.Fatal("permitted gate blocked", e)
	}
	n.Obstacles = nil
	n.Barriers = []Node{{Point: geo.GeoPoint{Lat: 43.0001, Lon: 76.005}, Blocked: true}}
	if _, e := mustIndex(t, n).Snap(point, 50); e != ErrNoSnap {
		t.Fatal("crossed blocked node", e)
	}
	n.Barriers = nil
	n.UnsafeAreas = []geo.Bounds{{Min: geo.GeoPoint{Lat: 42.9999, Lon: 76.004}, Max: geo.GeoPoint{Lat: 43.0003, Lon: 76.006}}}
	if _, e := mustIndex(t, n).Snap(point, 50); e != ErrNoSnap {
		t.Fatal("ignored incomplete polygon", e)
	}
}
func TestPolygonHole(t *testing.T) {
	ring := func(d float64) []geo.GeoPoint {
		return []geo.GeoPoint{{Lat: 43 - d, Lon: 76.005 - d}, {Lat: 43 - d, Lon: 76.005 + d}, {Lat: 43 + d, Lon: 76.005 + d}, {Lat: 43 + d, Lon: 76.005 - d}, {Lat: 43 - d, Lon: 76.005 - d}}
	}
	n := sampleNetwork()
	n.Polygons = []Polygon{{Outer: [][]geo.GeoPoint{ring(.01)}, Inner: [][]geo.GeoPoint{ring(.001)}}}
	i := mustIndex(t, n)
	if _, e := i.Snap(geo.GeoPoint{Lat: 43.0001, Lon: 76.005}, 30); e != nil {
		t.Fatal("hole inaccessible", e)
	}
	if _, e := i.Snap(geo.GeoPoint{Lat: 43.0011, Lon: 76.005}, 150); e != ErrNoSnap {
		t.Fatal("crossed polygon interior", e)
	}
}
func TestSnapFallsBackAndPreservesComponents(t *testing.T) {
	n := sampleNetwork()
	n.Nodes = append(n.Nodes, Node{Point: geo.GeoPoint{Lat: 43.0004, Lon: 76}}, Node{Point: geo.GeoPoint{Lat: 43.0004, Lon: 76.01}})
	n.Edges = append(n.Edges, Edge{From: 2, To: 3, WayID: 2, Meters: n.Edges[0].Meters})
	n.Obstacles = []Obstacle{{Tags: map[string]string{"barrier": "wall"}, Points: []geo.GeoPoint{{Lat: 43.0001, Lon: 76}, {Lat: 43.0001, Lon: 76.01}}}}
	i := mustIndex(t, n)
	s, e := i.Snap(geo.GeoPoint{Lat: 43.00015, Lon: 76.005}, 50)
	if e != nil || s.Segment != 1 {
		t.Fatalf("unsafe nearest candidate chosen: %+v %v", s, e)
	}
	if len(i.segments) != 2 {
		t.Fatal("components merged")
	}
}
func TestTreeAgainstBruteForce(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	boxes := make([]rect, 300)
	for j := range boxes {
		x, y := rng.Float64()*100, rng.Float64()*100
		boxes[j] = boundsOf(geo.XY{X: x, Y: y}, geo.XY{X: x + 5, Y: y + 10})
	}
	tree := newTree(boxes)
	for k := 0; k < 100; k++ {
		x, y := rng.Float64()*100, rng.Float64()*100
		q := boundsOf(geo.XY{X: x, Y: y}, geo.XY{X: x + 10, Y: y + 10})
		seen := map[int]bool{}
		tree.query(q, func(j int) bool { seen[j] = true; return true })
		for j, b := range boxes {
			if seen[j] != b.overlaps(q) {
				t.Fatalf("query %d box %d mismatch", k, j)
			}
		}
	}
}
func TestIndexCancelledAndInvalid(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := NewIndex(ctx, sampleNetwork()); e != context.Canceled {
		t.Fatal(e)
	}
	i := mustIndex(t, sampleNetwork())
	if _, e := i.Snap(geo.GeoPoint{Lat: 43, Lon: 76}, 1001); e == nil {
		t.Fatal("unbounded radius")
	}
}

func TestSnapReverseAndOutOfBounds(t *testing.T) {
	n := sampleNetwork()
	n.Edges[0].From, n.Edges[0].To = 1, 0
	i := mustIndex(t, n)
	a, e := i.Snap(geo.GeoPoint{Lat: 43, Lon: 76.002}, 1)
	if e != nil {
		t.Fatal(e)
	}
	b, e := i.Snap(geo.GeoPoint{Lat: 43, Lon: 76.008}, 1)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := i.DirectMeters(b, a); !ok {
		t.Fatal("reverse-only direction lost")
	}
	if _, ok := i.DirectMeters(a, b); ok {
		t.Fatal("reverse-only segment traversed forward")
	}
	if _, e := i.Snap(geo.GeoPoint{Lat: 43, Lon: 76.10001}, 1000); e != ErrNoSnap {
		t.Fatal("point outside extraction accepted", e)
	}
}

func TestEndpointCanExitOwnBuildingButNotCrossOtherObstacles(t *testing.T) {
	ring := func(south, north float64) []geo.GeoPoint {
		return []geo.GeoPoint{{Lat: south, Lon: 76.004}, {Lat: south, Lon: 76.006}, {Lat: north, Lon: 76.006}, {Lat: north, Lon: 76.004}, {Lat: south, Lon: 76.004}}
	}
	n := sampleNetwork()
	own := Obstacle{Tags: map[string]string{"building": "yes"}, Points: ring(43.0001, 43.0003)}
	n.Obstacles = []Obstacle{own}
	point := geo.GeoPoint{Lat: 43.0002, Lon: 76.005}
	if _, e := mustIndex(t, n).Snap(point, 50); e != nil {
		t.Fatal("endpoint trapped inside its own building", e)
	}
	// An unrelated building between the endpoint and the road is still solid.
	n.Obstacles = append(n.Obstacles, Obstacle{Tags: map[string]string{"building": "yes"}, Points: ring(43.00002, 43.00008)})
	if _, e := mustIndex(t, n).Snap(point, 50); e != ErrNoSnap {
		t.Fatal("crossed a different building")
	}
	n.Obstacles = []Obstacle{own, {Tags: map[string]string{"barrier": "wall"}, Points: []geo.GeoPoint{{Lat: 43.00005, Lon: 76.004}, {Lat: 43.00005, Lon: 76.006}}}}
	if _, e := mustIndex(t, n).Snap(point, 50); e != ErrNoSnap {
		t.Fatal("building exemption crossed an explicit wall")
	}
	n.Obstacles = []Obstacle{{Tags: map[string]string{"natural": "water"}, Points: own.Points}}
	if _, e := mustIndex(t, n).Snap(point, 50); e != ErrNoSnap {
		t.Fatal("water treated as an endpoint building")
	}
	n.Obstacles = []Obstacle{{Tags: map[string]string{"building": "yes", "access": "no"}, Points: own.Points}}
	if _, e := mustIndex(t, n).Snap(point, 50); e != ErrNoSnap {
		t.Fatal("explicit access restriction ignored")
	}
}
func TestBuildingExitCannotReenterConcaveFootprint(t *testing.T) {
	rings := [][]geo.XY{{{X: 0, Y: 0}, {X: 3, Y: 0}, {X: 3, Y: 3}, {X: 2, Y: 3}, {X: 2, Y: 1}, {X: 1, Y: 1}, {X: 1, Y: 3}, {X: 0, Y: 3}, {X: 0, Y: 0}}}
	if buildingExit(geo.XY{X: .5, Y: 2}, geo.XY{X: 4, Y: 2}, rings) {
		t.Fatal("exit crossed another wing of the building")
	}
	if !buildingExit(geo.XY{X: .5, Y: 2}, geo.XY{X: -1, Y: 2}, rings) {
		t.Fatal("simple exit disallowed")
	}
}
