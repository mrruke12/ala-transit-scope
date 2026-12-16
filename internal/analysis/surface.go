package analysis

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
)

type timeValue struct {
	seconds   float64
	reachable bool
}

type aggregation struct {
	method  config.Aggregation
	weights [maxTargets]float64
}

func newAggregation(method config.Aggregation, targets []Target) (aggregation, error) {
	if len(targets) == 0 || len(targets) > maxTargets {
		return aggregation{}, fmt.Errorf("analysis requires 1 to %d targets", maxTargets)
	}
	if method == "" {
		method = config.Mean
	}
	switch method {
	case config.Mean, config.WeightedMean, config.Max:
	default:
		return aggregation{}, fmt.Errorf("unknown aggregation method %q", method)
	}
	var largestWeight float64
	for i, target := range targets {
		if !target.Point.Valid() {
			return aggregation{}, fmt.Errorf("invalid coordinates for target %d", i)
		}
		if target.Weight < 0 || !finite(target.Weight) {
			return aggregation{}, fmt.Errorf("weight for target %d must be finite and nonnegative", i)
		}
		largestWeight = max(largestWeight, target.Weight)
	}
	if method == config.WeightedMean && largestWeight == 0 {
		return aggregation{}, errors.New("weighted mean requires at least one positive weight")
	}
	a := aggregation{method: method}
	var total float64
	for i, target := range targets {
		a.weights[i] = 1
		if method == config.WeightedMean {
			a.weights[i] = target.Weight / largestWeight
		}
		total += a.weights[i]
	}
	for i := range targets {
		a.weights[i] /= total
	}
	return a, nil
}

func (a aggregation) combine(values []timeValue) timeValue {
	smallest := math.Inf(1)
	var largest, weighted float64
	for i, value := range values {
		if !value.reachable {
			return timeValue{}
		}
		smallest = min(smallest, value.seconds)
		largest = max(largest, value.seconds)
		weighted += value.seconds * a.weights[i]
	}
	if a.method == config.Max {
		return timeValue{largest, true}
	}
	// Normalized nonnegative weights keep both scenarios on the same
	// monotone cost function. Clamp at the observed range for rounding.
	return timeValue{max(smallest, min(largest, weighted)), true}
}

type Scale struct {
	MinSeconds float64
	MaxSeconds float64
	Available  bool
}

type Value struct {
	Seconds   float64
	Score     float64
	Reachable bool
}

func (v Value) Minutes() float64 { return v.Seconds / 60 }

type layer struct {
	seconds   []float64
	scores    []float64
	reachable []bool
}

// Surface holds aligned flat arrays in row-major order with a shared scale for
// both scenarios. An unreachable cell has zero-valued seconds and score.
type Surface struct {
	layers [scenarioCount]layer
	scale  Scale
}

func newSurface(cells int) Surface {
	var surface Surface
	for i := range surface.layers {
		surface.layers[i] = layer{
			seconds: make([]float64, cells), scores: make([]float64, cells), reachable: make([]bool, cells),
		}
	}
	return surface
}

func (s Surface) Scale() Scale { return s.scale }

func (s Surface) At(scenario graph.Scenario, cell int) (Value, bool) {
	if scenario > graph.Pessimistic || cell < 0 || cell >= len(s.layers[scenario].seconds) {
		return Value{}, false
	}
	l := s.layers[scenario]
	return Value{Seconds: l.seconds[cell], Score: l.scores[cell], Reachable: l.reachable[cell]}, true
}

func (s *Surface) put(scenario graph.Scenario, cell int, value timeValue) {
	if !value.reachable {
		return
	}
	l := &s.layers[scenario]
	l.seconds[cell], l.reachable[cell] = value.seconds, true
}

func (s *Surface) normalize(ctx context.Context) error {
	var scale Scale
	for _, l := range s.layers {
		for cell, seconds := range l.seconds {
			if cell%1024 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			if !l.reachable[cell] {
				continue
			}
			if !scale.Available {
				scale = Scale{MinSeconds: seconds, MaxSeconds: seconds, Available: true}
			} else {
				scale.MinSeconds = min(scale.MinSeconds, seconds)
				scale.MaxSeconds = max(scale.MaxSeconds, seconds)
			}
		}
	}
	s.scale = scale
	if !s.scale.Available {
		return ctx.Err()
	}
	span := s.scale.MaxSeconds - s.scale.MinSeconds
	for _, l := range s.layers {
		for cell, seconds := range l.seconds {
			if cell%1024 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			if !l.reachable[cell] {
				continue
			}
			if span == 0 {
				l.scores[cell] = 1
			} else {
				l.scores[cell] = max(0, min(1, 1-(seconds-s.scale.MinSeconds)/span))
			}
		}
	}
	return ctx.Err()
}
