package graph

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
)

const maxCompactCount = uint64(^uint32(0))

// Build assigns contiguous physical stop IDs first, in dataset order, then
// one vertex for each ordered visit. index must use the same physical stops.
func Build(snapshot *dataset.Dataset, index *spatial.Index, transferRadiusMeters float64) (*Graph, error) {
	return BuildContext(context.Background(), snapshot, index, transferRadiusMeters, 0)
}

// BuildContext supports cancellation and an optional upper bound on directed edges.
func BuildContext(ctx context.Context, snapshot *dataset.Dataset, index *spatial.Index, transferRadiusMeters float64, maxEdges int) (*Graph, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxEdges < 0 {
		return nil, errors.New("edge limit must be nonnegative")
	}
	if snapshot == nil || index == nil {
		return nil, errors.New("graph requires a dataset and spatial index")
	}
	if !finiteNonnegative(transferRadiusMeters) {
		return nil, errors.New("transfer radius must be finite and nonnegative")
	}
	stops := snapshot.Stops()
	if len(stops) == 0 || !index.MatchesPoints(snapshot.StopPoints()) {
		return nil, errors.New("graph requires a nonempty dataset and an index in dataset stop order")
	}
	routes := snapshot.Routes()
	var visits, directions uint64
	for _, route := range routes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, d := range route.Directions {
			directions++
			visits += uint64(len(d.Stops))
		}
	}
	nodeCount := uint64(len(stops)) + visits
	transitEdges := 3*visits - directions // Board and Alight per visit, Ride between visits.
	maxSliceLen := uint64(^uint(0) >> 1)
	edgeLimit := min(maxCompactCount, maxSliceLen)
	if maxEdges > 0 {
		edgeLimit = min(edgeLimit, uint64(maxEdges))
	}
	if nodeCount > maxCompactCount || nodeCount >= maxSliceLen ||
		transitEdges > edgeLimit {
		return nil, errors.New("transport graph exceeds node capacity or configured edge limit")
	}

	g := &Graph{
		stops: make([]StopNode, len(stops)), visits: make([]visit, 0, int(visits)),
		directions: make([]direction, 0, int(directions)),
		stopIDs:    make(map[int64]NodeID, len(stops)), directionIDs: make(map[directionKey]int, int(directions)),
		edges: make([]Edge, 0, int(transitEdges)), radius: transferRadiusMeters,
	}
	for i, stop := range stops {
		g.stops[i] = StopNode{StopID: stop.ID, Name: stop.Name, Point: stop.Point}
		g.stopIDs[stop.ID] = NodeID(i)
	}
	for _, route := range routes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, d := range route.Directions {
			if err := g.addDirection(route, d); err != nil {
				return nil, fmt.Errorf("route %d direction %d: %w", route.ID, d.Index, err)
			}
		}
	}

	for i, stop := range g.stops {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		neighbors, err := index.WithinRadius(stop.Point, transferRadiusMeters)
		if err != nil {
			return nil, fmt.Errorf("transfers from stop %d: %w", stop.StopID, err)
		}
		for _, other := range neighbors {
			// The index returns both directions of each pair. Emit them together
			// with one shared distance, and exclude self-pairs.
			if other.StopIndex <= i {
				continue
			}
			if uint64(len(g.edges))+2 > edgeLimit {
				return nil, errors.New("walking transfers exceed the configured edge limit")
			}
			a, b := NodeID(i), NodeID(other.StopIndex)
			g.edges = append(g.edges,
				Edge{From: a, To: b, Kind: Walk, Meters: other.Meters},
				Edge{From: b, To: a, Kind: Walk, Meters: other.Meters},
			)
		}
	}
	g.outgoing = buildAdjacency(g.NodeCount(), g.edges, false)
	g.incoming = buildAdjacency(g.NodeCount(), g.edges, true)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return g, nil
}

func (g *Graph) addDirection(route dataset.Route, d dataset.Direction) error {
	first := NodeID(len(g.stops) + len(g.visits))
	key := directionKey{route.ID, d.Index}
	directionIndex := len(g.directions)
	g.directionIDs[key] = directionIndex
	g.directions = append(g.directions, direction{
		key: key, name: route.Name, routeType: route.Type, line: d.Line, first: first, count: len(d.Stops),
	})
	for i, v := range d.Stops {
		stop, node := NodeID(v.StopIndex), first+NodeID(i)
		g.visits = append(g.visits, visit{directionIndex, stop, v.LinePosition})
		g.edges = append(g.edges,
			Edge{From: stop, To: node, Kind: Board},
			Edge{From: node, To: stop, Kind: Alight},
		)
		if i > 0 {
			meters := v.LinePosition.Meters - d.Stops[i-1].LinePosition.Meters
			if !finiteNonnegative(meters) {
				return fmt.Errorf("invalid ride length at visit %d", i)
			}
			g.edges = append(g.edges, Edge{From: node - 1, To: node, Kind: Ride, Meters: meters})
		}
	}
	return nil
}

func buildAdjacency(nodes int, edges []Edge, transpose bool) adjacency {
	offsets := make([]uint32, nodes+1)
	endpoint := func(e Edge) NodeID {
		if transpose {
			return e.To
		}
		return e.From
	}
	for _, edge := range edges {
		offsets[endpoint(edge)+1]++
	}
	for i := 1; i < len(offsets); i++ {
		offsets[i] += offsets[i-1]
	}
	ids := make([]EdgeID, len(edges))
	cursor := append([]uint32(nil), offsets[:nodes]...)
	for i, edge := range edges {
		node := endpoint(edge)
		ids[cursor[node]] = EdgeID(i)
		cursor[node]++
	}
	return adjacency{offsets: offsets, edgeIDs: ids}
}

func finiteNonnegative(x float64) bool {
	return x >= 0 && !math.IsInf(x, 0)
}
