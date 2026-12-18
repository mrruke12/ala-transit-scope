// Package graph represents immutable stop, onboard and pedestrian states.
package graph

import (
	"fmt"
	"iter"

	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

type NodeID uint32
type EdgeID uint32

type EdgeKind uint8

const (
	Ride EdgeKind = iota
	Board
	Alight
	Walk
)

// Meters is the measured length: along the line for Ride, geographic distance
// for legacy Walk, and zero for Board and Alight. Combined graphs use measured
// walking lengths, without the legacy walking factor.
type Edge struct {
	From, To NodeID
	Kind     EdgeKind
	Meters   float64
}

type StopNode struct {
	StopID int64
	Name   dataset.Name
	Point  geo.GeoPoint
}

type RouteNode struct {
	RouteID        int64
	RouteName      dataset.Name
	RouteType      dataset.RouteType
	DirectionIndex int
	StopPosition   int
	Stop           NodeID
	LinePosition   geo.LinePosition
}

type directionKey struct {
	routeID int64
	index   int
}

type direction struct {
	key       directionKey
	name      dataset.Name
	routeType dataset.RouteType
	line      geo.Line
	first     NodeID
	count     int
}

type visit struct {
	direction int
	stop      NodeID
	position  geo.LinePosition
}

type adjacency struct {
	offsets []uint32
	edgeIDs []EdgeID
}

type Graph struct {
	stops        []StopNode
	visits       []visit
	directions   []direction
	stopIDs      map[int64]NodeID
	directionIDs map[directionKey]int

	edges      []Edge
	outgoing   adjacency
	incoming   adjacency
	radius     float64
	walkPoints []geo.GeoPoint
	walkIndex  *walking.Index
	walkCuts   [][]walkCut
	stopSnaps  []StopAttachment
}

func (g *Graph) NodeCount() int                { return len(g.stops) + len(g.visits) + len(g.walkPoints) }
func (g *Graph) StopCount() int                { return len(g.stops) }
func (g *Graph) EdgeCount() int                { return len(g.edges) }
func (g *Graph) TransferRadiusMeters() float64 { return g.radius }

func (g *Graph) StopNodeID(stopID int64) (NodeID, bool) {
	id, ok := g.stopIDs[stopID]
	return id, ok
}

func (g *Graph) RouteNodeID(routeID int64, directionIndex, stopPosition int) (NodeID, bool) {
	i, ok := g.directionIDs[directionKey{routeID, directionIndex}]
	if !ok || stopPosition < 0 || stopPosition >= g.directions[i].count {
		return 0, false
	}
	return g.directions[i].first + NodeID(stopPosition), true
}

func (g *Graph) StopNode(id NodeID) (StopNode, bool) {
	if uint64(id) >= uint64(len(g.stops)) {
		return StopNode{}, false
	}
	return g.stops[id], true
}

func (g *Graph) RouteNode(id NodeID) (RouteNode, bool) {
	if uint64(id) < uint64(len(g.stops)) || uint64(id) >= uint64(len(g.stops)+len(g.visits)) {
		return RouteNode{}, false
	}
	v := g.visits[id-NodeID(len(g.stops))]
	d := g.directions[v.direction]
	return RouteNode{
		RouteID: d.key.routeID, RouteName: d.name, RouteType: d.routeType, DirectionIndex: d.key.index,
		StopPosition: int(id - d.first), Stop: v.stop, LinePosition: v.position,
	}, true
}

func (g *Graph) Edge(id EdgeID) (Edge, bool) {
	if uint64(id) >= uint64(len(g.edges)) {
		return Edge{}, false
	}
	return g.edges[id], true
}

// Outgoing iterates original edges whose From equals node.
func (g *Graph) Outgoing(node NodeID) iter.Seq[EdgeID] {
	return g.outgoing.edgesAt(node)
}

// Incoming iterates original edges whose To equals node. To walk the
// transpose, follow Edge.From. IDs, weights and geometry stay in original orientation.
func (g *Graph) Incoming(node NodeID) iter.Seq[EdgeID] {
	return g.incoming.edgesAt(node)
}

func (a adjacency) edgesAt(node NodeID) iter.Seq[EdgeID] {
	return func(yield func(EdgeID) bool) {
		if uint64(node)+1 >= uint64(len(a.offsets)) {
			return
		}
		for _, id := range a.edgeIDs[a.offsets[node]:a.offsets[node+1]] {
			if !yield(id) {
				return
			}
		}
	}
}

// EdgeGeometry returns a fresh slice in travel order. Board and Alight have a
// single point at the physical stop. Walk follows its endpoint coordinates.
func (g *Graph) EdgeGeometry(id EdgeID) ([]geo.GeoPoint, error) {
	e, ok := g.Edge(id)
	if !ok {
		return nil, fmt.Errorf("unknown edge ID %d", id)
	}
	switch e.Kind {
	case Ride:
		stopCount := NodeID(len(g.stops))
		from, to := g.visits[e.From-stopCount], g.visits[e.To-stopCount]
		return g.directions[from.direction].line.Slice(from.position, to.position)
	case Walk:
		a, _ := g.NodePoint(e.From)
		b, _ := g.NodePoint(e.To)
		return []geo.GeoPoint{a, b}, nil
	case Board:
		return []geo.GeoPoint{g.stops[e.From].Point}, nil
	case Alight:
		return []geo.GeoPoint{g.stops[e.To].Point}, nil
	default:
		return nil, fmt.Errorf("unknown edge kind %d", e.Kind)
	}
}
