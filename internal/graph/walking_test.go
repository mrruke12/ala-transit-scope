package graph

import (
	"context"
	"math"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

func combinedFixture(t *testing.T) (*Graph, *Graph) {
	d, index := fixture(t)
	base := mustBuild(t, d, index, 200)
	a, b := geo.GeoPoint{Lat: 43, Lon: 76}, geo.GeoPoint{Lat: 43, Lon: 76.02}
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 42.9, Lon: 75.9}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}}, Nodes: []walking.Node{{Point: a}, {Point: b}}, Edges: []walking.Edge{{From: 0, To: 1, WayID: 1, Meters: geo.Distance(a, b)}}}
	wi, e := walking.NewIndex(context.Background(), n)
	if e != nil {
		t.Fatal(e)
	}
	g, e := base.WithWalkingNetwork(context.Background(), wi, 30)
	if e != nil {
		t.Fatal(e)
	}
	return base, g
}
func TestCombinedSplitAndTransit(t *testing.T) {
	base, g := combinedFixture(t)
	if base.HasWalkingNetwork() || !g.HasWalkingNetwork() {
		t.Fatal("base mutated")
	}
	for _, s := range g.StopAttachments() {
		if !s.Attached {
			t.Fatalf("unattached stop %+v", s)
		}
	}
	// Coincident physical stops A and C use one cut, distinct transit nodes.
	find := func(node NodeID) NodeID {
		for id := range g.Outgoing(node) {
			e, _ := g.Edge(id)
			if e.Kind == Walk {
				return e.To
			}
		}
		t.Fatal("missing connector")
		return 0
	}
	if find(0) != find(2) {
		t.Fatal("repeated coordinate created duplicate split")
	}
	for _, e := range g.edges {
		if e.Kind == Walk && int(e.From) < g.StopCount() && int(e.To) < g.StopCount() {
			t.Fatal("legacy straight transfer retained")
		}
	}
	for _, e := range base.edges {
		if e.Kind == Walk {
			continue
		}
		found := false
		for id := range g.Outgoing(e.From) {
			v, _ := g.Edge(id)
			if v == e {
				found = true
			}
		}
		if !found {
			t.Fatalf("lost transit edge %+v", e)
		}
	}
	for j, e := range g.edges {
		geometry, err := g.EdgeGeometry(EdgeID(j))
		if err != nil || len(geometry) == 0 {
			t.Fatal("missing geometry", err)
		}
		found := false
		for id := range g.Incoming(e.To) {
			if int(id) == j {
				found = true
			}
		}
		if !found {
			t.Fatal("reverse CSR lost edge")
		}
	}
	// Real walk edges are measured; the legacy factor is not applied.
	c, err := config.Defaults().Validate()
	if err != nil {
		t.Fatal(err)
	}
	c.TransferRadiusMeters = 200
	w, err := g.NewWeights(c)
	if err != nil {
		t.Fatal(err)
	}
	for j, e := range g.edges {
		if e.Kind == Walk {
			seconds, _ := w.Seconds(EdgeID(j), Optimistic)
			if math.Abs(seconds-e.Meters/c.WalkMPS) > 1e-8 {
				t.Fatal("walking factor applied twice")
			}
		}
	}
}
func TestVirtualCutsAndSameSegment(t *testing.T) {
	_, g := combinedFixture(t)
	before := g.NodeCount()
	a, e := g.AttachPoint(geo.GeoPoint{Lat: 43, Lon: 76.001}, 1)
	if e != nil {
		t.Fatal(e)
	}
	b, e := g.AttachPoint(geo.GeoPoint{Lat: 43, Lon: 76.003}, 1)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Outgoing) != 1 || len(a.Incoming) != 1 {
		t.Fatal("direction lost")
	}
	x, _ := g.NodePoint(a.Outgoing[0].Node)
	if math.Abs(x.Lon-76.002) > 1e-9 {
		t.Fatal("did not use nearest split")
	}
	if _, ok := g.DirectWalkingMeters(a, b); !ok {
		t.Fatal("same segment forward missing")
	}
	if _, ok := g.DirectWalkingMeters(b, a); ok {
		t.Fatal("same segment reversed")
	}
	if g.NodeCount() != before {
		t.Fatal("virtual snap mutated graph")
	}
	exact, e := g.AttachPoint(geo.GeoPoint{Lat: 43, Lon: 76.002}, 1)
	if e != nil || len(exact.Outgoing) != 1 || exact.Outgoing[0].Meters > 1e-6 {
		t.Fatal("exact split attachment", e)
	}
}

func walkingReachable(g *Graph, from, to NodeID) bool {
	seen := map[NodeID]bool{from: true}
	queue := []NodeID{from}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		if v == to {
			return true
		}
		for id := range g.Outgoing(v) {
			e, _ := g.Edge(id)
			if e.Kind == Walk && !seen[e.To] {
				seen[e.To] = true
				queue = append(queue, e.To)
			}
		}
	}
	return false
}
func TestWalkingTransfersRespectDirection(t *testing.T) {
	_, g := combinedFixture(t)
	if !walkingReachable(g, 0, 1) {
		t.Fatal("walking transfer forward lost")
	}
	if walkingReachable(g, 1, 0) {
		t.Fatal("walking transfer ignores one-way")
	}
	c, _ := config.Defaults().Validate()
	c.TransferRadiusMeters = 200
	c.MinWaitSeconds = 12
	c.MaxWaitSeconds = 120
	w, e := g.NewWeights(c)
	if e != nil {
		t.Fatal(e)
	}
	for j, v := range g.edges {
		if v.Kind == Board {
			a, _ := w.Seconds(EdgeID(j), Optimistic)
			b, _ := w.Seconds(EdgeID(j), Pessimistic)
			if a != 12 || b != 120 {
				t.Fatal("boarding waits changed")
			}
		}
	}
}
func TestStopsAcrossWallStayDisconnected(t *testing.T) {
	a, b := geo.GeoPoint{Lat: 43, Lon: 76.005}, geo.GeoPoint{Lat: 43.0004, Lon: 76.005}
	base := &Graph{stops: []StopNode{{Point: a}, {Point: b}}, edges: []Edge{{From: 0, To: 1, Kind: Walk, Meters: 40}, {From: 1, To: 0, Kind: Walk, Meters: 40}}}
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 42.9, Lon: 75.9}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}},
		Nodes:     []walking.Node{{Point: geo.GeoPoint{Lat: 43, Lon: 76}}, {Point: geo.GeoPoint{Lat: 43, Lon: 76.01}}, {Point: geo.GeoPoint{Lat: 43.0004, Lon: 76}}, {Point: geo.GeoPoint{Lat: 43.0004, Lon: 76.01}}},
		Edges:     []walking.Edge{{From: 0, To: 1, WayID: 1, Meters: 800}, {From: 1, To: 0, WayID: 1, Meters: 800}, {From: 2, To: 3, WayID: 2, Meters: 800}, {From: 3, To: 2, WayID: 2, Meters: 800}},
		Obstacles: []walking.Obstacle{{Tags: map[string]string{"barrier": "wall"}, Points: []geo.GeoPoint{{Lat: 43.0002, Lon: 76}, {Lat: 43.0002, Lon: 76.01}}}}}
	wi, e := walking.NewIndex(context.Background(), n)
	if e != nil {
		t.Fatal(e)
	}
	g, e := base.WithWalkingNetwork(context.Background(), wi, 50)
	if e != nil {
		t.Fatal(e)
	}
	if walkingReachable(g, 0, 1) || walkingReachable(g, 1, 0) {
		t.Fatal("straight transfer bridged disconnected components")
	}
	for _, s := range g.StopAttachments() {
		if !s.Attached {
			t.Fatal("stop should attach to its own side")
		}
	}
}
func TestUnattachedStopAndCancellation(t *testing.T) {
	base, _ := combinedFixture(t)
	n := &walking.Network{Bounds: geo.Bounds{Min: geo.GeoPoint{Lat: 42.9, Lon: 75.9}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}}}
	wi, e := walking.NewIndex(context.Background(), n)
	if e != nil {
		t.Fatal(e)
	}
	g, e := base.WithWalkingNetwork(context.Background(), wi, 50)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range g.StopAttachments() {
		if s.Attached || s.Reason == "" {
			t.Fatal("unattached stop missing diagnostic")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = base.WithWalkingNetwork(ctx, wi, 50); e != context.Canceled {
		t.Fatal(e)
	}
}
