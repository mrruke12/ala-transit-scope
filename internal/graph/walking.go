package graph

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

type walkCut struct {
	fraction float64
	node     NodeID
}
type StopAttachment struct {
	Stop     NodeID
	Snap     walking.Snap
	Attached bool
	Reason   string
}
type Connection struct {
	Node   NodeID
	Meters float64
}

// PointAttachment connects a virtual point to existing cuts. Outgoing means
// point -> node, Incoming means node -> point, both in original travel order.
type PointAttachment struct {
	graph              *Graph
	Snap               walking.Snap
	Outgoing, Incoming []Connection
}

func (g *Graph) HasWalkingNetwork() bool           { return g.walkIndex != nil }
func (g *Graph) StopAttachments() []StopAttachment { return slices.Clone(g.stopSnaps) }
func (g *Graph) WalkingStopAttached(id NodeID) bool {
	return int(id) < len(g.stopSnaps) && g.stopSnaps[id].Attached
}
func (g *Graph) NodePoint(id NodeID) (geo.GeoPoint, bool) {
	if int(id) < len(g.stops) {
		return g.stops[id].Point, true
	}
	if int(id) < len(g.stops)+len(g.visits) {
		return g.stops[g.visits[int(id)-len(g.stops)].stop].Point, true
	}
	at := int(id) - len(g.stops) - len(g.visits)
	if at < 0 || at >= len(g.walkPoints) {
		return geo.GeoPoint{}, false
	}
	return g.walkPoints[at], true
}

// WithWalkingNetwork replaces every legacy straight walking transfer. Transport
// node IDs and Board/Alight/Ride semantics are preserved. Input graph and index
// remain immutable; callers may share the returned graph across searches.
func (g *Graph) WithWalkingNetwork(ctx context.Context, index *walking.Index, radius float64) (*Graph, error) {
	if g == nil || index == nil || g.walkIndex != nil || radius < 0 || radius > 1000 || math.IsNaN(radius) {
		return nil, errors.New("invalid combined graph inputs")
	}
	if uint64(g.NodeCount())+uint64(index.NodeCount()) > maxCompactCount {
		return nil, errors.New("combined graph exceeds node capacity")
	}
	out := *g
	out.edges = make([]Edge, 0, len(g.edges)+2*index.SegmentCount())
	out.walkPoints = make([]geo.GeoPoint, index.NodeCount())
	out.walkCuts = make([][]walkCut, index.SegmentCount())
	out.walkIndex = index
	out.stopSnaps = make([]StopAttachment, len(g.stops))
	for _, e := range g.edges {
		if e.Kind != Walk {
			out.edges = append(out.edges, e)
		}
	}
	offset := g.NodeCount()
	for j := range out.walkPoints {
		out.walkPoints[j], _ = index.NodePoint(uint32(j))
	}
	for j := range out.walkCuts {
		s, _ := index.Segment(j)
		out.walkCuts[j] = []walkCut{{0, NodeID(offset + int(s.A))}, {1, NodeID(offset + int(s.B))}}
	}
	type pending struct {
		stop NodeID
		snap walking.Snap
	}
	var stops []pending
	for j, s := range g.stops {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		snap, err := index.Snap(s.Point, radius)
		out.stopSnaps[j] = StopAttachment{Stop: NodeID(j), Snap: snap, Attached: err == nil}
		if err != nil {
			out.stopSnaps[j].Reason = err.Error()
			continue
		}
		stops = append(stops, pending{NodeID(j), snap})
	}
	sort.Slice(stops, func(a, b int) bool {
		x, y := stops[a], stops[b]
		if x.snap.Segment != y.snap.Segment {
			return x.snap.Segment < y.snap.Segment
		}
		if x.snap.Fraction != y.snap.Fraction {
			return x.snap.Fraction < y.snap.Fraction
		}
		return x.stop < y.stop
	})
	add := func(a, b NodeID, m float64) error {
		if uint64(len(out.edges)) >= maxCompactCount {
			return errors.New("combined graph exceeds edge capacity")
		}
		out.edges = append(out.edges, Edge{From: a, To: b, Kind: Walk, Meters: m})
		return nil
	}
	for _, v := range stops {
		cuts := out.walkCuts[v.snap.Segment]
		at := sort.Search(len(cuts), func(j int) bool { return cuts[j].fraction >= v.snap.Fraction })
		var node NodeID
		if at < len(cuts) && cuts[at].fraction == v.snap.Fraction {
			node = cuts[at].node
		} else {
			if uint64(out.NodeCount()) >= maxCompactCount {
				return nil, errors.New("split nodes exceed capacity")
			}
			node = NodeID(out.NodeCount())
			out.walkPoints = append(out.walkPoints, v.snap.Point)
			cuts = append(cuts, walkCut{})
			copy(cuts[at+1:], cuts[at:])
			cuts[at] = walkCut{v.snap.Fraction, node}
			out.walkCuts[v.snap.Segment] = cuts
		}
		if err := add(v.stop, node, v.snap.Meters); err != nil {
			return nil, err
		}
		if err := add(node, v.stop, v.snap.Meters); err != nil {
			return nil, err
		}
	}
	for j, cuts := range out.walkCuts {
		if j%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		s, _ := index.Segment(j)
		for k := 1; k < len(cuts); k++ {
			a, b := cuts[k-1], cuts[k]
			m := (b.fraction - a.fraction) * s.Meters
			if s.Forward {
				if err := add(a.node, b.node, m); err != nil {
					return nil, err
				}
			}
			if s.Backward {
				if err := add(b.node, a.node, m); err != nil {
					return nil, err
				}
			}
		}
	}
	out.outgoing = buildAdjacency(out.NodeCount(), out.edges, false)
	out.incoming = buildAdjacency(out.NodeCount(), out.edges, true)
	return &out, ctx.Err()
}
func (g *Graph) AttachPoint(point geo.GeoPoint, radius float64) (PointAttachment, error) {
	if g.walkIndex == nil {
		return PointAttachment{}, errors.New("graph has no walking network")
	}
	snap, err := g.walkIndex.Snap(point, radius)
	if err != nil {
		return PointAttachment{}, err
	}
	s, _ := g.walkIndex.Segment(snap.Segment)
	cuts := g.walkCuts[snap.Segment]
	at := sort.Search(len(cuts), func(j int) bool { return cuts[j].fraction >= snap.Fraction })
	result := PointAttachment{Snap: snap, graph: g}
	if at < len(cuts) && cuts[at].fraction == snap.Fraction {
		c := Connection{cuts[at].node, snap.Meters}
		result.Outgoing = []Connection{c}
		result.Incoming = []Connection{c}
		return result, nil
	}
	if at == 0 || at == len(cuts) {
		return PointAttachment{}, fmt.Errorf("invalid snap fraction %g", snap.Fraction)
	}
	left, right := cuts[at-1], cuts[at]
	l := Connection{left.node, snap.Meters + (snap.Fraction-left.fraction)*s.Meters}
	r := Connection{right.node, snap.Meters + (right.fraction-snap.Fraction)*s.Meters}
	if s.Forward {
		result.Outgoing = append(result.Outgoing, r)
		result.Incoming = append(result.Incoming, l)
	}
	if s.Backward {
		result.Outgoing = append(result.Outgoing, l)
		result.Incoming = append(result.Incoming, r)
	}
	return result, nil
}
func (g *Graph) DirectWalkingMeters(from, to PointAttachment) (float64, bool) {
	if g.walkIndex == nil || from.graph != g || to.graph != g {
		return 0, false
	}
	return g.walkIndex.DirectMeters(from.Snap, to.Snap)
}
