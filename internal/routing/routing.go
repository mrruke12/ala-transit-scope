// Package routing finds minimum-time trips in the static transport model.
package routing

import (
	"container/heap"
	"context"
	"errors"
	"math"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

// Engine shares immutable topology, weights and the stop index across searches.
type Engine struct {
	graph      *graph.Graph
	index      *spatial.Index
	weights    *graph.Weights
	config     config.Config
	exactStops map[geo.GeoPoint][]graph.NodeID
}

func New(g *graph.Graph, index *spatial.Index, c config.Config) (*Engine, error) {
	if g == nil || index == nil || g.StopCount() == 0 {
		return nil, errors.New("routing requires a nonempty graph and spatial index")
	}
	if c.SimplifiedWalking && g.HasWalkingNetwork() {
		return nil, errors.New("simplified walking requires a transport-only graph")
	}
	if !finiteNonnegative(c.AccessRadiusMeters) || !finiteNonnegative(c.TransferRadiusMeters) || !finiteNonnegative(c.MaxTripSeconds) || c.MaxTripSeconds == 0 {
		return nil, errors.New("routing requires finite nonnegative walking radii and a finite positive trip limit")
	}
	points := make([]geo.GeoPoint, g.StopCount())
	for i := range points {
		stop, _ := g.StopNode(graph.NodeID(i))
		points[i] = stop.Point
	}
	if !index.MatchesPoints(points) {
		return nil, errors.New("routing requires an index in graph stop order")
	}
	weights, err := g.NewWeights(c)
	if err != nil {
		return nil, err
	}
	e := &Engine{graph: g, index: index, weights: weights, config: c}
	if g.HasWalkingNetwork() {
		e.exactStops = make(map[geo.GeoPoint][]graph.NodeID)
		for j, p := range points {
			if g.WalkingStopAttached(graph.NodeID(j)) {
				e.exactStops[p] = append(e.exactStops[p], graph.NodeID(j))
			}
		}
	}
	return e, nil
}

type Comparison struct {
	Optimistic  Trip
	Pessimistic Trip
}

// Plan runs two independent searches for a pair of coordinates.
func (e *Engine) Plan(ctx context.Context, origin, target geo.GeoPoint) (Comparison, error) {
	connection, err := e.ConnectOrigin(ctx, origin)
	if err != nil {
		return Comparison{}, err
	}
	var trips [2]Trip
	for _, scenario := range [...]graph.Scenario{graph.Optimistic, graph.Pessimistic} {
		table, err := e.BuildTable(ctx, target, scenario)
		if err != nil {
			return Comparison{}, err
		}
		candidate, err := table.BestConnectedOrigin(connection)
		if err != nil {
			return Comparison{}, err
		}
		trips[scenario], err = table.RestoreRoute(ctx, candidate)
		if err != nil {
			return Comparison{}, err
		}
	}
	return Comparison{Optimistic: trips[graph.Optimistic], Pessimistic: trips[graph.Pessimistic]}, nil
}

type entry struct {
	seconds float64
	next    graph.EdgeID
	viaEdge bool // A finite entry without an edge walks directly to the target.
}

// Table is an immutable destination and scenario-specific search result.
type Table struct {
	engine     *Engine
	target     geo.GeoPoint
	scenario   graph.Scenario
	entries    []entry
	labels     []walkLabel
	heads      []int32
	attachment graph.PointAttachment
	snapped    bool
}

func (t *Table) TimeFromNode(node graph.NodeID) (float64, bool) {
	if t.engine.resourceWalking() {
		return t.networkTime(node)
	}
	if uint64(node) >= uint64(len(t.entries)) {
		return 0, false
	}
	seconds := t.entries[node].seconds
	if math.IsInf(seconds, 1) {
		return 0, false
	}
	return seconds, true
}

// BuildTable computes shortest times to target with a multi-source Dijkstra
// over incoming edges. Every stored next edge points to an already settled node.
func (e *Engine) BuildTable(ctx context.Context, target geo.GeoPoint, scenario graph.Scenario) (*Table, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if scenario != graph.Optimistic && scenario != graph.Pessimistic {
		return nil, errors.New("invalid waiting scenario")
	}
	if !target.Valid() {
		return nil, errors.New("invalid trip target")
	}
	if e.resourceWalking() {
		return e.buildNetworkTable(ctx, target, scenario)
	}
	stops, err := e.index.WithinRadius(target, e.config.AccessRadiusMeters)
	if err != nil {
		return nil, err
	}
	entries := make([]entry, e.graph.NodeCount())
	settled := make([]bool, len(entries))
	for i := range entries {
		entries[i].seconds = math.Inf(1)
	}
	limit := e.config.MaxTripSeconds
	queue := make(priorityQueue, 0, len(stops))
	for _, stop := range stops {
		seconds := e.config.WalkingSeconds(stop.Meters)
		if seconds <= limit {
			node := graph.NodeID(stop.StopIndex)
			entries[node].seconds = seconds
			queue = append(queue, queueItem{node, seconds})
		}
	}
	heap.Init(&queue)

	for queue.Len() > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		current := heap.Pop(&queue).(queueItem)
		if settled[current.node] || current.seconds != entries[current.node].seconds {
			continue
		}
		settled[current.node] = true
		for id := range e.graph.Incoming(current.node) {
			edge, _ := e.graph.Edge(id)
			if settled[edge.From] {
				continue
			}
			weight, _ := e.weights.Seconds(id, scenario)
			seconds := weight + current.seconds
			if seconds <= limit && seconds < entries[edge.From].seconds {
				entries[edge.From] = entry{seconds: seconds, next: id, viaEdge: true}
				heap.Push(&queue, queueItem{edge.From, seconds})
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Table{engine: e, target: target, scenario: scenario, entries: entries}, nil
}

type originMode uint8

const (
	unreachable originMode = iota
	directWalk
	viaStop
)

// Candidate holds the best origin option for one table without materializing
// route steps or geometry.
type Candidate struct {
	table        *Table
	origin       geo.GeoPoint
	mode         originMode
	stop         graph.NodeID
	accessMeters float64
	seconds      float64
	label        int32
	attachment   graph.PointAttachment
}

func (c Candidate) Time() (float64, bool) {
	return c.seconds, c.mode != unreachable
}

// Origin contains the reusable connection between a point and the physical
// stops in its walking radius.
type Origin struct {
	engine     *Engine
	point      geo.GeoPoint
	stops      []spatial.StopDistance
	attachment graph.PointAttachment
	snapped    bool
}

func (e *Engine) ConnectOrigin(ctx context.Context, point geo.GeoPoint) (Origin, error) {
	if err := ctx.Err(); err != nil {
		return Origin{}, err
	}
	if !point.Valid() {
		return Origin{}, errors.New("invalid trip origin")
	}
	if e.resourceWalking() {
		a, err := e.attachPoint(point)
		if err != nil && !errors.Is(err, walking.ErrNoSnap) {
			return Origin{}, err
		}
		return Origin{engine: e, point: point, attachment: a, snapped: err == nil}, ctx.Err()
	}
	stops, err := e.index.WithinRadius(point, e.config.AccessRadiusMeters)
	if err != nil {
		return Origin{}, err
	}
	if err := ctx.Err(); err != nil {
		return Origin{}, err
	}
	return Origin{engine: e, point: point, stops: stops}, nil
}

func (t *Table) BestOrigin(ctx context.Context, point geo.GeoPoint) (Candidate, error) {
	origin, err := t.engine.ConnectOrigin(ctx, point)
	if err != nil {
		return Candidate{}, err
	}
	best, err := t.BestConnectedOrigin(origin)
	if err != nil {
		return Candidate{}, err
	}
	if err := ctx.Err(); err != nil {
		return Candidate{}, err
	}
	return best, nil
}

// BestConnectedOrigin compares direct walking and the approach through every
// attached stop. On a tie, direct walking or the lowest stop index wins.
func (t *Table) BestConnectedOrigin(origin Origin) (Candidate, error) {
	if origin.engine != t.engine {
		return Candidate{}, errors.New("origin connection belongs to a different routing engine")
	}
	if t.engine.resourceWalking() {
		return t.bestNetworkOrigin(origin), nil
	}
	e := t.engine
	limit := e.config.MaxTripSeconds
	best := Candidate{table: t, origin: origin.point}
	meters := geo.Distance(origin.point, t.target)
	if seconds := e.config.WalkingSeconds(meters); seconds <= limit {
		best.mode, best.seconds, best.accessMeters = directWalk, seconds, meters
	}
	for _, stop := range origin.stops {
		node := graph.NodeID(stop.StopIndex)
		tail, ok := t.TimeFromNode(node)
		if !ok {
			continue
		}
		seconds := e.config.WalkingSeconds(stop.Meters) + tail
		if seconds <= limit && (best.mode == unreachable || seconds < best.seconds) {
			best.mode, best.stop, best.accessMeters, best.seconds = viaStop, node, stop.Meters, seconds
		}
	}
	return best, nil
}

func finiteNonnegative(x float64) bool {
	return x >= 0 && !math.IsInf(x, 0)
}
