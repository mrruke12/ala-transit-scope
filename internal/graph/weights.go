package graph

import (
	"errors"
	"fmt"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
)

type Scenario uint8

const (
	Optimistic Scenario = iota
	Pessimistic
)

// Weights shares a prepared travel-time table between both waiting scenarios.
// Board edges use scenario-specific wait durations. All values are in seconds.
type Weights struct {
	graph *Graph
	base  []float64
	waits [2]float64
}

// NewWeights applies speed, walking factor, and wait settings to the existing
// topology. Combined pedestrian edges use measured lengths without the factor.
// A new legacy transfer radius requires a graph built for that radius.
func (g *Graph) NewWeights(c config.Config) (*Weights, error) {
	if g.walkIndex == nil && c.TransferRadiusMeters != g.radius {
		return nil, errors.New("weights require a graph built for the configured transfer radius")
	}
	speeds := [3]float64{dataset.Bus: c.BusMPS, dataset.Trolleybus: c.TrolleybusMPS, dataset.Metro: c.MetroMPS}
	for _, speed := range [...]float64{c.WalkMPS, c.BusMPS, c.TrolleybusMPS, c.MetroMPS} {
		if speed <= 0 || !finiteNonnegative(speed) {
			return nil, errors.New("weights require finite positive transport and walking speeds")
		}
	}
	if c.WalkingFactor < 1 || !finiteNonnegative(c.WalkingFactor) {
		return nil, errors.New("walking factor must be finite and at least one")
	}
	if !finiteNonnegative(c.MinWaitSeconds) || !finiteNonnegative(c.MaxWaitSeconds) || c.MinWaitSeconds > c.MaxWaitSeconds {
		return nil, errors.New("wait times must be finite, nonnegative and ordered")
	}

	w := &Weights{
		graph: g, base: make([]float64, len(g.edges)), waits: [2]float64{c.MinWaitSeconds, c.MaxWaitSeconds},
	}
	for id, edge := range g.edges {
		var seconds float64
		switch edge.Kind {
		case Ride:
			v := g.visits[edge.From-NodeID(len(g.stops))]
			seconds = edge.Meters / speeds[g.directions[v.direction].routeType]
		case Walk:
			if g.walkIndex != nil {
				seconds = edge.Meters / c.WalkMPS
			} else {
				seconds = c.WalkingSeconds(edge.Meters)
			}
		}
		if !finiteNonnegative(seconds) {
			return nil, fmt.Errorf("edge %d has a non-finite or negative duration", id)
		}
		w.base[id] = seconds
	}
	return w, nil
}

func (w *Weights) Seconds(id EdgeID, scenario Scenario) (float64, bool) {
	if uint64(id) >= uint64(len(w.base)) || scenario > Pessimistic {
		return 0, false
	}
	if w.graph.edges[id].Kind == Board {
		return w.waits[scenario], true
	}
	return w.base[id], true
}
