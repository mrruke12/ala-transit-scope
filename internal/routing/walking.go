package routing

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

// Labels retain both duration and the walking resource since the next
// boarding. Dominated labels are unlinked, but retained for path restoration.
type walkLabel struct {
	seconds, meters            float64
	node                       graph.NodeID
	next, chain                int32
	edge                       graph.EdgeID
	transit, dead, via, ridden bool
}
type labelItem struct {
	id      int32
	seconds float64
}
type labelQueue []labelItem

func (q labelQueue) Len() int { return len(q) }
func (q labelQueue) Less(a, b int) bool {
	if q[a].seconds == q[b].seconds {
		return q[a].id < q[b].id
	}
	return q[a].seconds < q[b].seconds
}
func (q labelQueue) Swap(a, b int) { q[a], q[b] = q[b], q[a] }
func (q *labelQueue) Push(v any)   { *q = append(*q, v.(labelItem)) }
func (q *labelQueue) Pop() any     { last := len(*q) - 1; v := (*q)[last]; *q = (*q)[:last]; return v }

var ErrTargetUnsnapped = errors.New("не удалось подключить цель к пешеходной сети")

var ErrLabelBudget = errors.New("pedestrian search label budget exceeded")

func (e *Engine) MaxSearchLabels() int    { return max(4096, 4*e.graph.NodeCount()) }
func (e *Engine) HasWalkingNetwork() bool { return e.graph.HasWalkingNetwork() }
func (e *Engine) resourceWalking() bool {
	return e.graph.HasWalkingNetwork() || e.config.SimplifiedWalking
}

func (e *Engine) buildNetworkTable(ctx context.Context, target geo.GeoPoint, scenario graph.Scenario) (*Table, error) {
	t := &Table{engine: e, target: target, scenario: scenario, heads: make([]int32, e.graph.NodeCount())}
	for j := range t.heads {
		t.heads[j] = -1
	}
	a, err := e.attachPoint(target)
	if err != nil {
		if errors.Is(err, walking.ErrNoSnap) {
			return nil, fmt.Errorf("%w (%.6f, %.6f). Переместите цель ближе к доступному проходу", ErrTargetUnsnapped, target.Lat, target.Lon)
		}
		return nil, err
	}
	t.attachment, t.snapped = a, true
	q := labelQueue{}
	insert := func(l walkLabel) error {
		if l.seconds > e.config.MaxTripSeconds {
			return nil
		}
		head := t.heads[l.node]
		for id := head; id >= 0; id = t.labels[id].chain {
			v := t.labels[id]
			if v.transit == l.transit && v.ridden == l.ridden && v.seconds <= l.seconds && v.meters <= l.meters {
				return nil
			}
		}
		if len(t.labels) >= e.MaxSearchLabels() {
			return ErrLabelBudget
		}
		// Unlink dominated active labels. Their immutable successor remains valid.
		var prev int32 = -1
		for id := head; id >= 0; {
			v := &t.labels[id]
			next := v.chain
			if v.transit == l.transit && v.ridden == l.ridden && l.seconds <= v.seconds && l.meters <= v.meters {
				v.dead = true
				if prev < 0 {
					head = next
				} else {
					t.labels[prev].chain = next
				}
			} else {
				prev = id
			}
			id = next
		}
		l.chain = head
		id := int32(len(t.labels))
		t.labels = append(t.labels, l)
		t.heads[l.node] = id
		heap.Push(&q, labelItem{id, l.seconds})
		return nil
	}
	for _, v := range a.Incoming {
		if err := insert(walkLabel{node: v.Node, seconds: v.Meters / e.config.WalkMPS, meters: v.Meters, next: -1}); err != nil {
			return nil, err
		}
	}
	for q.Len() > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		current := heap.Pop(&q).(labelItem)
		l := t.labels[current.id]
		if l.dead {
			continue
		}
		for id := range e.graph.Incoming(l.node) {
			edge, _ := e.graph.Edge(id)
			weight, _ := e.weights.Seconds(id, scenario)
			v := walkLabel{node: edge.From, seconds: l.seconds + weight, meters: l.meters, next: current.id, edge: id, transit: l.transit, ridden: l.ridden, via: true}
			switch edge.Kind {
			case graph.Walk:
				v.meters += edge.Meters
				if v.transit && v.meters > max(e.config.AccessRadiusMeters, e.config.TransferRadiusMeters) {
					continue
				}
			case graph.Alight:
				budget := e.config.AccessRadiusMeters
				if l.transit {
					budget = e.config.TransferRadiusMeters
				}
				if l.meters > budget {
					continue
				}
				v.meters = 0
				v.transit = true
				v.ridden = false
			case graph.Ride:
				v.ridden = l.ridden || edge.Meters > 0
			case graph.Board:
				if !l.ridden {
					continue
				}
				v.ridden = false
				v.meters = 0
				v.transit = true
			}
			if err := insert(v); err != nil {
				return nil, err
			}
		}
	}
	return t, ctx.Err()
}
func (t *Table) networkTime(node graph.NodeID) (float64, bool) {
	if int(node) >= len(t.heads) {
		return 0, false
	}
	best := math.Inf(1)
	for id := t.heads[node]; id >= 0; id = t.labels[id].chain {
		l := t.labels[id]
		if !l.transit || l.meters <= t.engine.config.AccessRadiusMeters {
			best = min(best, l.seconds)
		}
	}
	return best, !math.IsInf(best, 1)
}
func (t *Table) bestNetworkOrigin(o Origin) Candidate {
	best := Candidate{table: t, origin: o.point, label: -1, attachment: o.attachment}
	if !o.snapped || !t.snapped {
		return best
	}
	e := t.engine
	limit := e.config.MaxTripSeconds
	meters, ok := e.graph.DirectWalkingMeters(o.attachment, t.attachment)
	if e.config.SimplifiedWalking {
		meters, ok = geo.Distance(o.point, t.target), true
	}
	if ok && meters/e.config.WalkMPS <= limit {
		best.mode, best.seconds, best.accessMeters = directWalk, meters/e.config.WalkMPS, meters
	}
	for _, arc := range o.attachment.Outgoing {
		for id := t.heads[arc.Node]; id >= 0; id = t.labels[id].chain {
			l := t.labels[id]
			if l.transit && l.meters+arc.Meters > e.config.AccessRadiusMeters {
				continue
			}
			seconds := l.seconds + arc.Meters/e.config.WalkMPS
			if seconds <= limit && (best.mode == unreachable || seconds < best.seconds) {
				best.mode, best.stop, best.accessMeters, best.seconds, best.label = viaStop, arc.Node, arc.Meters, seconds, id
			}
		}
	}
	return best
}
func (t *Table) restoreNetwork(ctx context.Context, trip *Trip, c Candidate) error {
	g := t.engine.graph
	if c.mode == directWalk {
		points := []geo.GeoPoint{c.origin, c.attachment.Snap.Point, t.attachment.Snap.Point, t.target}
		if t.engine.config.SimplifiedWalking {
			points = []geo.GeoPoint{c.origin, t.target}
		}
		trip.addMeasuredWalk(points, nil, nil, c.accessMeters, c.seconds)
		return nil
	}
	point, _ := g.NodePoint(c.stop)
	startPoints := []geo.GeoPoint{c.origin, c.attachment.Snap.Point, point}
	if t.engine.config.SimplifiedWalking {
		startPoints = []geo.GeoPoint{c.origin, point}
	}
	if c.accessMeters == 0 && point == c.origin {
		startPoints = []geo.GeoPoint{point}
	}
	trip.addMeasuredWalk(startPoints, nil, nil, c.accessMeters, c.accessMeters/t.engine.config.WalkMPS)
	for id, steps := c.label, 0; id >= 0 && steps <= len(t.labels); steps++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		l := t.labels[id]
		if !l.via {
			end, _ := g.NodePoint(l.node)
			endPoints := []geo.GeoPoint{end, t.attachment.Snap.Point, t.target}
			if t.engine.config.SimplifiedWalking {
				endPoints = []geo.GeoPoint{end, t.target}
			}
			if l.meters == 0 && end == t.target {
				endPoints = []geo.GeoPoint{end}
			}
			trip.addMeasuredWalk(endPoints, nil, nil, l.meters, l.seconds)
			return nil
		}
		edge, ok := g.Edge(l.edge)
		if !ok || edge.From != l.node {
			return errors.New("invalid pedestrian route successor")
		}
		if err := t.addEdge(trip, l.edge, edge); err != nil {
			return err
		}
		id = l.next
	}
	return errors.New("invalid pedestrian label chain")
}

// Existing bound stop vertices need no off-network round trip when the user
// selects their exact coordinate. This creates no connection to unbound stops.
func (e *Engine) attachPoint(point geo.GeoPoint) (graph.PointAttachment, error) {
	if e.config.SimplifiedWalking {
		stops, err := e.index.WithinRadius(point, e.config.AccessRadiusMeters)
		if err != nil {
			return graph.PointAttachment{}, err
		}
		links := make([]graph.Connection, len(stops))
		for j, stop := range stops {
			links[j] = graph.Connection{Node: graph.NodeID(stop.StopIndex), Meters: stop.Meters}
		}
		return graph.PointAttachment{Outgoing: links, Incoming: links}, nil
	}
	radius := min(1000.0, max(50.0, e.config.AccessRadiusMeters))
	a, err := e.graph.AttachPoint(point, min(50, radius))
	for searchRadius := min(100.0, radius); errors.Is(err, walking.ErrNoSnap); searchRadius = min(searchRadius*2, radius) {
		a, err = e.graph.AttachPoint(point, searchRadius)
		if searchRadius == radius {
			break
		}
	}
	if err != nil {
		return a, err
	}
	for _, node := range e.exactStops[point] {
		a.Outgoing = append(a.Outgoing, graph.Connection{Node: node})
		a.Incoming = append(a.Incoming, graph.Connection{Node: node})
	}
	return a, nil
}
func (t *Trip) addMeasuredWalk(points []geo.GeoPoint, start, end *graph.StopNode, meters, seconds float64) {
	clean := make([]geo.GeoPoint, 0, len(points))
	for _, p := range points {
		if len(clean) == 0 || p != clean[len(clean)-1] {
			clean = append(clean, p)
		}
	}
	t.WalkSeconds += seconds
	t.Meters += meters
	if n := len(t.Legs); n > 0 && t.Legs[n-1].Kind == Walk {
		leg := &t.Legs[n-1]
		if len(clean) > 0 && leg.Geometry[len(leg.Geometry)-1] == clean[0] {
			clean = clean[1:]
		}
		leg.Geometry = append(leg.Geometry, clean...)
		leg.Meters += meters
		leg.Seconds += seconds
		leg.ToStop = end
		return
	}
	t.Legs = append(t.Legs, Leg{Kind: Walk, FromStop: start, ToStop: end, Meters: meters, Seconds: seconds, Geometry: clean})
}
