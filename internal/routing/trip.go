package routing

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
)

type LegKind string

const (
	Walk LegKind = "walk"
	Wait LegKind = "wait"
	Ride LegKind = "ride"
)

type Service struct {
	RouteID        int64
	Name           dataset.Name
	Mode           dataset.RouteType
	DirectionIndex int
}

// A nil stop marks an endpoint at a user coordinate. Service is set on Wait
// and Ride. A Wait leg represents one boarding, including a zero-second wait.
type Leg struct {
	Kind             LegKind
	FromStop, ToStop *graph.StopNode
	Service          *Service
	Seconds, Meters  float64
	Geometry         []geo.GeoPoint
}

type Trip struct {
	Origin, Target                                      geo.GeoPoint
	Scenario                                            graph.Scenario
	Reachable                                           bool
	TotalSeconds, WalkSeconds, WaitSeconds, RideSeconds float64
	Meters                                              float64
	Boardings, Transfers                                int
	Legs                                                []Leg
}

// RestoreRoute follows stored edges in original orientation and adds the
// virtual walking legs. It never runs a second search.
func (t *Table) RestoreRoute(ctx context.Context, c Candidate) (Trip, error) {
	if err := ctx.Err(); err != nil {
		return Trip{}, err
	}
	if c.table != t {
		return Trip{}, errors.New("origin candidate does not belong to this table")
	}
	trip := Trip{Origin: c.origin, Target: t.target, Scenario: t.scenario}
	trip.TotalSeconds, trip.Reachable = c.Time()
	if !trip.Reachable {
		return trip, nil
	}
	if t.engine.resourceWalking() {
		if err := t.restoreNetwork(ctx, &trip, c); err != nil {
			return Trip{}, err
		}
	} else if c.mode == directWalk {
		trip.addWalk(t.engine.config, c.origin, t.target, nil, nil, c.accessMeters, trip.TotalSeconds)
	} else if err := t.restoreViaStop(ctx, &trip, c); err != nil {
		return Trip{}, err
	}
	if !finiteNonnegative(trip.Meters) {
		return Trip{}, errors.New("trip distance cannot be represented")
	}
	if err := ctx.Err(); err != nil {
		return Trip{}, err
	}
	trip.Transfers = max(0, trip.Boardings-1)
	return trip, nil
}

func (t *Table) restoreViaStop(ctx context.Context, trip *Trip, c Candidate) error {
	g, cfg := t.engine.graph, t.engine.config
	node := c.stop
	start, _ := g.StopNode(node)
	if c.origin != start.Point {
		trip.addWalk(cfg, c.origin, start.Point, nil, &start, c.accessMeters, cfg.WalkingSeconds(c.accessMeters))
	}

	for range g.NodeCount() {
		if err := ctx.Err(); err != nil {
			return err
		}
		step := t.entries[node]
		if !step.viaEdge {
			end, ok := g.StopNode(node)
			if !ok || !finiteNonnegative(step.seconds) {
				return fmt.Errorf("invalid destination link at node %d", node)
			}
			if end.Point != t.target {
				trip.addWalk(cfg, end.Point, t.target, &end, nil, geo.Distance(end.Point, t.target), step.seconds)
			}
			return nil
		}
		edge, ok := g.Edge(step.next)
		if !ok || edge.From != node {
			return fmt.Errorf("invalid next edge at node %d", node)
		}
		if err := t.addEdge(trip, step.next, edge); err != nil {
			return err
		}
		node = edge.To
	}
	return errors.New("route restoration exceeded graph vertex count")
}

func (t *Table) addEdge(trip *Trip, id graph.EdgeID, edge graph.Edge) error {
	g := t.engine.graph
	seconds, _ := t.engine.weights.Seconds(id, t.scenario)
	switch edge.Kind {
	case graph.Board:
		stop, _ := g.StopNode(edge.From)
		visit, _ := g.RouteNode(edge.To)
		trip.Legs = append(trip.Legs, Leg{
			Kind: Wait, FromStop: &stop, ToStop: &stop, Service: service(visit),
			Seconds: seconds, Geometry: []geo.GeoPoint{stop.Point},
		})
		trip.WaitSeconds += seconds
		trip.Boardings++
	case graph.Walk:
		if g.HasWalkingNetwork() || t.engine.config.SimplifiedWalking {
			points, err := g.EdgeGeometry(id)
			if err != nil {
				return err
			}
			var a, b *graph.StopNode
			if v, ok := g.StopNode(edge.From); ok {
				a = &v
			}
			if v, ok := g.StopNode(edge.To); ok {
				b = &v
			}
			trip.addMeasuredWalk(points, a, b, edge.Meters, seconds)
		} else {
			from, _ := g.StopNode(edge.From)
			to, _ := g.StopNode(edge.To)
			trip.addWalk(t.engine.config, from.Point, to.Point, &from, &to, edge.Meters, seconds)
		}
	case graph.Ride:
		points, err := g.EdgeGeometry(id)
		if err != nil {
			return fmt.Errorf("ride edge %d: %w", id, err)
		}
		from, _ := g.RouteNode(edge.From)
		to, _ := g.RouteNode(edge.To)
		start, _ := g.StopNode(from.Stop)
		end, _ := g.StopNode(to.Stop)
		trip.addRide(&start, &end, from, points, edge.Meters, seconds)
	case graph.Alight:
		// Zero-duration transition. The preceding Ride carries the alighting stop.
	}
	return nil
}

func (t *Trip) addWalk(c config.Config, from, to geo.GeoPoint, start, end *graph.StopNode, meters, seconds float64) {
	length := meters * c.WalkingFactor
	if c.SimplifiedWalking {
		length = meters
	}
	points := []geo.GeoPoint{from}
	if from != to {
		points = append(points, to)
	}
	t.Legs = append(t.Legs, Leg{
		Kind: Walk, FromStop: start, ToStop: end, Seconds: seconds, Meters: length, Geometry: points,
	})
	t.WalkSeconds += seconds
	t.Meters += length
}

func (t *Trip) addRide(start, end *graph.StopNode, from graph.RouteNode, points []geo.GeoPoint, meters, seconds float64) {
	t.RideSeconds += seconds
	t.Meters += meters
	if n := len(t.Legs); n > 0 && t.Legs[n-1].Kind == Ride {
		last := &t.Legs[n-1]
		if last.Geometry[len(last.Geometry)-1] == points[0] {
			points = points[1:]
		}
		last.Geometry = append(last.Geometry, points...)
		last.ToStop = end
		last.Meters += meters
		last.Seconds += seconds
		return
	}
	t.Legs = append(t.Legs, Leg{
		Kind: Ride, FromStop: start, ToStop: end, Service: service(from),
		Seconds: seconds, Meters: meters, Geometry: points,
	})
}

func service(v graph.RouteNode) *Service {
	return &Service{RouteID: v.RouteID, Name: v.RouteName, Mode: v.RouteType, DirectionIndex: v.DirectionIndex}
}
