package analysis

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/routing"
)

const (
	coveragePaddingMeters = 1000
	maxTargets            = 3
	scenarioCount         = 2
)

var scenarios = [scenarioCount]graph.Scenario{graph.Optimistic, graph.Pessimistic}

type Target struct {
	Point  geo.GeoPoint
	Weight float64
}

// A nil Area uses padded coverage. Zero CellSizeMeters uses the default size,
// zero MaxCells uses the engine ceiling, and empty Aggregation selects Mean.
type Request struct {
	Area           *geo.Bounds
	Targets        []Target
	CellSizeMeters float64
	MaxCells       int
	Aggregation    config.Aggregation
}

type Engine struct {
	router     *routing.Engine
	projection geo.Projection
	coverage   geo.Bounds
}

func New(router *routing.Engine, projection geo.Projection, coverage geo.Bounds) (*Engine, error) {
	if router == nil || !projection.Valid() || !orderedBounds(coverage) {
		return nil, errors.New("analysis requires a router, projection and valid dataset coverage")
	}
	lo, hi := projection.Project(coverage.Min), projection.Project(coverage.Max)
	padded := geo.Bounds{
		Min: geographicPoint(projection.Unproject(geo.XY{X: lo.X - coveragePaddingMeters, Y: lo.Y - coveragePaddingMeters})),
		Max: geographicPoint(projection.Unproject(geo.XY{X: hi.X + coveragePaddingMeters, Y: hi.Y + coveragePaddingMeters})),
	}
	return &Engine{router: router, projection: projection, coverage: padded}, nil
}

func geographicPoint(p geo.GeoPoint) geo.GeoPoint {
	return geo.GeoPoint{Lat: max(-90, min(90, p.Lat)), Lon: max(-180, min(180, p.Lon))}
}

type Result struct {
	router    *routing.Engine
	grid      Grid
	targets   []Target
	tables    [][scenarioCount]*routing.Table
	searches  int
	aggregate Surface
	perTarget []Surface
}

func (r *Result) Grid() Grid         { return r.grid }
func (r *Result) Targets() []Target  { return slices.Clone(r.targets) }
func (r *Result) SearchCount() int   { return r.searches }
func (r *Result) Aggregate() Surface { return r.aggregate }

func (r *Result) ForTarget(index int) (Surface, bool) {
	if index < 0 || index >= len(r.perTarget) {
		return Surface{}, false
	}
	return r.perTarget[index], true
}

// Analyze constructs at most one reverse table per target and waiting scenario.
// Grid evaluation and later route restoration use only those saved tables.
func (e *Engine) Analyze(ctx context.Context, request Request) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	targets := slices.Clone(request.Targets)
	aggregation, err := newAggregation(request.Aggregation, targets)
	if err != nil {
		return nil, err
	}
	area, err := e.requestArea(request.Area)
	if err != nil {
		return nil, err
	}
	step := request.CellSizeMeters
	if step == 0 {
		step = config.Defaults().CellSizeMeters
	}
	grid, err := BuildGrid(e.projection, area, step, request.MaxCells)
	if err != nil {
		return nil, err
	}
	result := &Result{
		router: e.router, grid: grid, targets: targets,
		tables: make([][scenarioCount]*routing.Table, len(targets)),
	}
	for i, target := range targets {
		for _, scenario := range scenarios {
			table, err := e.router.BuildTable(ctx, target.Point, scenario)
			if err != nil {
				return nil, fmt.Errorf("target %d scenario %d: %w", i, scenario, err)
			}
			result.tables[i][scenario] = table
			result.searches++
		}
	}
	if err := result.evaluate(ctx, aggregation); err != nil {
		return nil, err
	}
	return result, nil
}

func (e *Engine) requestArea(requested *geo.Bounds) (geo.Bounds, error) {
	if requested == nil {
		return e.coverage, nil
	}
	if !validArea(*requested) {
		return geo.Bounds{}, errors.New("requested area must have valid, ordered bounds with positive extent")
	}
	intersection := geo.Bounds{
		Min: geo.GeoPoint{Lat: max(requested.Min.Lat, e.coverage.Min.Lat), Lon: max(requested.Min.Lon, e.coverage.Min.Lon)},
		Max: geo.GeoPoint{Lat: min(requested.Max.Lat, e.coverage.Max.Lat), Lon: min(requested.Max.Lon, e.coverage.Max.Lon)},
	}
	if !validArea(intersection) {
		return geo.Bounds{}, errors.New("requested area does not overlap dataset coverage")
	}
	return intersection, nil
}

func (r *Result) evaluate(ctx context.Context, aggregation aggregation) error {
	count := r.grid.Len()
	r.aggregate = newSurface(count)
	r.perTarget = make([]Surface, len(r.targets))
	for i := range r.perTarget {
		r.perTarget[i] = newSurface(count)
	}
	var times [scenarioCount][maxTargets]timeValue
	for cell := range count {
		point, _ := r.grid.Center(cell)
		origin, err := r.router.ConnectOrigin(ctx, point)
		if err != nil {
			return err
		}
		for i, tables := range r.tables {
			for _, scenario := range scenarios {
				candidate, err := tables[scenario].BestConnectedOrigin(origin)
				if err != nil {
					return err
				}
				seconds, reachable := candidate.Time()
				value := timeValue{seconds, reachable}
				times[scenario][i] = value
				r.perTarget[i].put(scenario, cell, value)
			}
		}
		for _, scenario := range scenarios {
			r.aggregate.put(scenario, cell, aggregation.combine(times[scenario][:len(r.targets)]))
		}
	}
	for i := range r.perTarget {
		if err := r.perTarget[i].normalize(ctx); err != nil {
			return err
		}
	}
	return r.aggregate.normalize(ctx)
}

// RoutesFrom restores the two scenarios for every goal in request order. The
// supplied coordinates are used as the origin.
func (r *Result) RoutesFrom(ctx context.Context, point geo.GeoPoint) ([]routing.Comparison, error) {
	origin, err := r.router.ConnectOrigin(ctx, point)
	if err != nil {
		return nil, err
	}
	routes := make([]routing.Comparison, len(r.targets))
	for i, tables := range r.tables {
		var trips [scenarioCount]routing.Trip
		for _, scenario := range scenarios {
			candidate, err := tables[scenario].BestConnectedOrigin(origin)
			if err != nil {
				return nil, err
			}
			trips[scenario], err = tables[scenario].RestoreRoute(ctx, candidate)
			if err != nil {
				return nil, err
			}
		}
		routes[i] = routing.Comparison{Optimistic: trips[graph.Optimistic], Pessimistic: trips[graph.Pessimistic]}
	}
	return routes, nil
}
