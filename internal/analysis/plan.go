package analysis

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/routing"
)

// Plan is a validated snapshot of a request, including the clipped grid.
type Plan struct {
	router      *routing.Engine
	grid        Grid
	targets     []Target
	aggregation aggregation
	workers     int
}

func (e *Engine) Prepare(request Request) (*Plan, error) {
	if request.Workers < 0 {
		return nil, errors.New("workers must be nonnegative")
	}
	targets := slices.Clone(request.Targets)
	a, err := newAggregation(request.Aggregation, targets)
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
	workers := request.Workers
	if e.router.HasWalkingNetwork() && workers == 0 {
		workers = 2
	}
	return &Plan{e.router, grid, targets, a, workers}, nil
}

func (p *Plan) Grid() Grid          { return p.grid }
func (p *Plan) TableCount() int     { return len(p.targets) * scenarioCount }
func (p *Plan) SearchWorkers() int  { return workerCount(p.workers, p.TableCount()) }
func (p *Plan) GridWorkers() int    { return workerCount(p.workers, blocks(p.grid.Len())) }
func (p *Plan) SurfaceBytes() int64 { return int64(len(p.targets)+1) * surfaceBytes(p.grid.Len()) }

func surfaceBytes(cells int) int64 {
	return int64(cells) * scenarioCount * (8 + 8 + 1) // time, score, reachability
}

// Analyze uses the bounded worker pools without retaining results in a cache.
func (e *Engine) Analyze(ctx context.Context, request Request) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	plan, err := e.Prepare(request)
	if err != nil {
		return nil, err
	}
	return plan.Run(ctx, nil, nil)
}

type RunStats struct {
	Searches        int
	ReusedTables    int
	ReusedGrid      bool
	ReusedAggregate bool
}

// Run publishes only complete surfaces. Canceled jobs can leave complete
// immutable table entries in the cache.
func (p *Plan) Run(ctx context.Context, cache *Cache, report func(Progress)) (*Result, error) {
	result := &Result{
		router: p.router, grid: p.grid, targets: p.targets,
		tables: make([][scenarioCount]*routing.Table, len(p.targets)),
	}
	key := gridKey{grid: p.grid, goals: len(p.targets)}
	for i, target := range p.targets {
		for _, scenario := range scenarios {
			key.tables[i][scenario] = p.router.TableKey(target.Point, scenario)
		}
	}
	built := make([]cachedTable, p.TableCount())
	err := runTasks(ctx, p.workers, len(built), Searching, report, func(ctx context.Context, task int) error {
		i, scenario := task/scenarioCount, graph.Scenario(task%scenarioCount)
		tableKey := key.tables[i][scenario]
		table, found := p.router.ReuseTable(cache.getTable(tableKey))
		if !found {
			var err error
			table, err = p.router.BuildTable(ctx, p.targets[i].Point, scenario)
			if err != nil {
				if errors.Is(err, routing.ErrTargetUnsnapped) {
					if name := p.targets[i].Name; name != "" {
						return fmt.Errorf("Цель %d «%s»: %w", i+1, name, err)
					}
					return fmt.Errorf("Цель %d: %w", i+1, err)
				}
				return fmt.Errorf("target %d scenario %d: %w", i, scenario, err)
			}
			built[task] = cachedTable{key: tableKey, table: table, bytes: table.EstimatedBytes()}
		}
		result.tables[i][scenario] = table
		return nil
	})
	if err != nil {
		return nil, err
	}
	cache.putTables(built)
	for _, entry := range built {
		if entry.table != nil {
			result.stats.Searches++
		} else {
			result.stats.ReusedTables++
		}
	}

	cached, hit := cache.getGrid(key)
	if hit {
		result.perTarget = cached.surfaces
		result.stats.ReusedGrid = true
		finished(report, Evaluating)
	} else if err := result.evaluate(ctx, p.workers, report); err != nil {
		return nil, err
	}

	if hit && cached.hasAggregate && cached.settings == p.aggregation {
		result.aggregate = cached.aggregate
		result.stats.ReusedAggregate = true
		finished(report, Aggregating)
	} else if err := result.aggregateCells(ctx, p.aggregation, p.workers, report); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cache.putGrid(cachedGrid{
		key: key, surfaces: result.perTarget, settings: p.aggregation,
		aggregate: result.aggregate, hasAggregate: true,
	})
	return result, nil
}

func finished(report func(Progress), stage Stage) {
	if report != nil {
		report(Progress{stage, 1, 1})
	}
}

func (r *Result) evaluate(ctx context.Context, workers int, report func(Progress)) error {
	count := r.grid.Len()
	r.perTarget = make([]Surface, len(r.targets))
	for i := range r.perTarget {
		r.perTarget[i] = newSurface(count)
	}
	if err := runTasks(ctx, workers, blocks(count), Evaluating, report, func(ctx context.Context, block int) error {
		first := block * cellBlockSize
		for cell := first; cell < min(first+cellBlockSize, count); cell++ {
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
					r.perTarget[i].put(scenario, cell, timeValue{seconds, reachable})
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for i := range r.perTarget {
		if err := r.perTarget[i].normalize(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *Result) aggregateCells(ctx context.Context, method aggregation, workers int, report func(Progress)) error {
	count := r.grid.Len()
	r.aggregate = newSurface(count)
	if err := runTasks(ctx, workers, blocks(count), Aggregating, report, func(ctx context.Context, block int) error {
		first := block * cellBlockSize
		var values [maxTargets]timeValue
		for cell := first; cell < min(first+cellBlockSize, count); cell++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			for _, scenario := range scenarios {
				for i := range r.perTarget {
					layer := r.perTarget[i].layers[scenario]
					values[i] = timeValue{layer.seconds[cell], layer.reachable[cell]}
				}
				r.aggregate.put(scenario, cell, method.combine(values[:len(r.targets)]))
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return r.aggregate.normalize(ctx)
}
