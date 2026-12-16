package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/routing"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
)

// BenchmarkNative uses the local real snapshot. Transport and JSON encoding
// benchmarks exclude desktop bindings and rendering.
func BenchmarkNative(b *testing.B) {
	routes, routeErr := os.ReadFile("../../routes.json")
	stops, stopErr := os.ReadFile("../../stops.json")
	if os.IsNotExist(routeErr) && os.IsNotExist(stopErr) {
		b.Skip("local transport JSON files are absent")
	}
	if routeErr != nil || stopErr != nil {
		b.Fatalf("read local snapshot: %v, %v", routeErr, stopErr)
	}
	load := func() (*dataset.Dataset, error) {
		d, _, err := dataset.Load(bytes.NewReader(routes), bytes.NewReader(stops))
		return d, err
	}
	b.Run("Load", func(b *testing.B) {
		for b.Loop() {
			if _, err := load(); err != nil {
				b.Fatal(err)
			}
		}
	})
	d, err := load()
	if err != nil {
		b.Fatal(err)
	}
	points := d.StopPoints()
	b.Run("Index", func(b *testing.B) {
		for b.Loop() {
			if _, err := spatial.Build(d.Projection(), points); err != nil {
				b.Fatal(err)
			}
		}
	})
	index, err := spatial.Build(d.Projection(), points)
	if err != nil {
		b.Fatal(err)
	}
	c, err := config.Defaults().Validate()
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Graph", func(b *testing.B) {
		for b.Loop() {
			if _, err := graph.Build(d, index, c.TransferRadiusMeters); err != nil {
				b.Fatal(err)
			}
		}
	})
	g, err := graph.Build(d, index, c.TransferRadiusMeters)
	if err != nil {
		b.Fatal(err)
	}
	router, err := routing.New(g, index, c)
	if err != nil {
		b.Fatal(err)
	}
	engine, err := New(router, d.Projection(), d.Bounds())
	if err != nil {
		b.Fatal(err)
	}
	goals := []Target{
		{Point: geo.GeoPoint{Lat: 43.232, Lon: 76.855}},
		{Point: geo.GeoPoint{Lat: 43.251, Lon: 76.945}},
		{Point: geo.GeoPoint{Lat: 43.247, Lon: 76.889}},
	}
	ctx := b.Context()
	b.Run("ReverseOne", func(b *testing.B) {
		for b.Loop() {
			if _, err := router.BuildTable(ctx, goals[0].Point, graph.Optimistic); err != nil {
				b.Fatal(err)
			}
		}
	})
	for _, workers := range []int{1, 2, 4, 0} {
		b.Run(fmt.Sprintf("ReverseSix/w%d", workers), func(b *testing.B) {
			for b.Loop() {
				err := runTasks(ctx, workers, 6, Searching, nil, func(ctx context.Context, i int) error {
					_, err := router.BuildTable(ctx, goals[i/2].Point, graph.Scenario(i%2))
					return err
				})
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	cases := []struct {
		step           float64
		goals, workers int
	}{{150, 3, 1}, {150, 3, 2}, {150, 3, 4}, {150, 3, 0}, {300, 3, 0}, {150, 1, 0}}
	for _, tc := range cases {
		b.Run(fmt.Sprintf("Grid/%.0fm/%dgoals/w%d", tc.step, tc.goals, tc.workers), func(b *testing.B) {
			plan, err := engine.Prepare(Request{Targets: goals[:tc.goals], CellSizeMeters: tc.step, Workers: tc.workers})
			if err != nil {
				b.Fatal(err)
			}
			cache := NewCache(32 << 20)
			if _, err := plan.Run(ctx, cache, nil); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				// Retain the route tables; evaluate and normalize every cell again.
				cache.grid = cachedGrid{}
				result, err := plan.Run(ctx, cache, nil)
				if err != nil {
					b.Fatal(err)
				}
				if result.SearchCount() != 0 {
					b.Fatal("grid benchmark unexpectedly rebuilt tables")
				}
			}
			b.ReportMetric(float64(plan.Grid().Len()), "cells/grid")
			b.ReportMetric(float64(plan.SurfaceBytes())/(1<<20), "MiB/surfaces")
		})
	}
	result, err := engine.Analyze(ctx, Request{Targets: goals})
	if err != nil {
		b.Fatal(err)
	}
	origin := geo.GeoPoint{Lat: 43.245, Lon: 76.919}
	b.Run("RestoreSix", func(b *testing.B) {
		for b.Loop() {
			if _, err := result.RoutesFrom(ctx, origin); err != nil {
				b.Fatal(err)
			}
		}
	})
	type plane struct {
		Seconds, Scores []float64
		Reachable       []bool
	}
	var flat [scenarioCount]plane
	for i, l := range result.aggregate.layers {
		flat[i] = plane{l.seconds, l.scores, l.reachable}
	}
	b.Run("EncodeAggregateJSON", func(b *testing.B) {
		var last []byte
		for b.Loop() {
			last, err = json.Marshal(flat)
			if err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(len(last)), "bytes/payload")
	})
}
