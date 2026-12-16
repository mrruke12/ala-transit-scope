package analysis

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/routing"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
)

const fixtureRoutes = `[{"id":1,"typeId":0,"name":{"ru":"1","kk":"1","en":"1"},"directions":[
	{"index":0,"ladId":1,"distance":3250,"line":[[43.25,76.9],[43.25,76.94]],"stops":[
		{"stopId":1,"latitude":43.25,"longitude":76.9,"distance":0,"offsetDistance":0},
		{"stopId":2,"latitude":43.25,"longitude":76.94,"distance":3250,"offsetDistance":0}]}]}]`
const fixtureStops = `[
	{"id":1,"name":{"ru":"A","kk":"A","en":"A"},"point":[43.25,76.9],"routes":[1]},
	{"id":2,"name":{"ru":"B","kk":"B","en":"B"},"point":[43.25,76.94],"routes":[1]}]`

var start = geo.GeoPoint{Lat: 43.25, Lon: 76.9}
var end = geo.GeoPoint{Lat: 43.25, Lon: 76.94}

func TestAnalyzeOneToThreeTargets(t *testing.T) {
	cfg := config.Defaults()
	cfg.AccessRadiusMeters = 120
	engine := fixture(t, cfg)
	area := around(engine, start, 175)
	targets := []Target{
		{Point: end, Weight: 2},
		{Point: start, Weight: 1},
		{Point: geo.GeoPoint{Lat: 43.2505, Lon: 76.915}, Weight: 3},
	}
	cases := []struct {
		method config.Aggregation
		n      int
	}{{config.Mean, 1}, {config.WeightedMean, 2}, {config.Max, 3}}
	for _, tc := range cases {
		t.Run(string(tc.method), func(t *testing.T) {
			r, err := engine.Analyze(t.Context(), Request{
				Area: &area, Targets: targets[:tc.n], Aggregation: tc.method, CellSizeMeters: 150,
			})
			if err != nil {
				t.Fatal(err)
			}
			if r.SearchCount() != 2*tc.n || r.Grid().Len() != 9 {
				t.Fatalf("searches %d, cells %d", r.SearchCount(), r.Grid().Len())
			}
			if _, ok := r.ForTarget(tc.n); ok {
				t.Fatal("accepted out of range target")
			}
			for cell := range r.Grid().Len() {
				point, _ := r.Grid().Center(cell)
				var expected [scenarioCount]float64
				denominator := 0.0
				for i, target := range targets[:tc.n] {
					trips, err := engine.router.Plan(t.Context(), point, target.Point)
					if err != nil {
						t.Fatal(err)
					}
					weight := 1.0
					if tc.method == config.WeightedMean {
						weight = target.Weight
					}
					denominator += weight
					surface, _ := r.ForTarget(i)
					for j, trip := range [...]routing.Trip{trips.Optimistic, trips.Pessimistic} {
						value := sample(t, surface, graph.Scenario(j), cell)
						if !trip.Reachable || !value.Reachable {
							t.Fatalf("unexpected unreachable test route: %+v", value)
						}
						near(t, value.Seconds, trip.TotalSeconds)
						if tc.method == config.Max {
							expected[j] = max(expected[j], trip.TotalSeconds)
						} else {
							expected[j] += trip.TotalSeconds * weight
						}
					}
				}
				for j, want := range expected {
					if tc.method != config.Max {
						want /= denominator
					}
					value := sample(t, r.Aggregate(), graph.Scenario(j), cell)
					if !value.Reachable {
						t.Fatal("expected reachable aggregate")
					}
					near(t, value.Seconds, want)
					near(t, value.Minutes(), want/60)
				}
			}
			for i := range tc.n {
				surface, _ := r.ForTarget(i)
				checkScores(t, r.Grid(), surface)
			}
			checkScores(t, r.Grid(), r.Aggregate())

			origin := geo.GeoPoint{Lat: 43.251234, Lon: 76.900456}
			restored, err := r.RoutesFrom(t.Context(), origin)
			if err != nil {
				t.Fatal(err)
			}
			if len(restored) != tc.n || r.SearchCount() != 2*tc.n {
				t.Fatalf("unexpected restored count or search count: %d, %d", len(restored), r.SearchCount())
			}
			for i, trips := range restored {
				direct, err := engine.router.Plan(t.Context(), origin, targets[i].Point)
				if err != nil {
					t.Fatal(err)
				}
				for j, trip := range [...]routing.Trip{trips.Optimistic, trips.Pessimistic} {
					want := [...]routing.Trip{direct.Optimistic, direct.Pessimistic}[j]
					if trip.Origin != origin || trip.Target != targets[i].Point ||
						!trip.Reachable || trip.Boardings != want.Boardings {
						t.Fatalf("invalid restored trip: %+v", trip)
					}
					near(t, trip.TotalSeconds, want.TotalSeconds)
				}
			}
		})
	}
}

func TestUnreachableAndSingleton(t *testing.T) {
	cfg := config.Defaults()
	cfg.AccessRadiusMeters = 100
	cfg.MaxTripMinutes = 10
	engine := fixture(t, cfg)
	area := around(engine, start, 25)
	far := geo.GeoPoint{Lat: 44.5, Lon: 77.5}
	targets := []Target{{Point: end, Weight: 1}, {Point: far, Weight: 0}}
	r, err := engine.Analyze(t.Context(), Request{Area: &area, Targets: targets, Aggregation: config.WeightedMean})
	if err != nil || r.Grid().Len() != 1 {
		t.Fatalf("singleton grid analysis: %v", err)
	}
	first, _ := r.ForTarget(0)
	optimistic := sample(t, first, graph.Optimistic, 0)
	if !optimistic.Reachable || optimistic.Score != 1 {
		t.Fatalf("singleton finite value must score 1: %+v", optimistic)
	}
	if got := sample(t, first, graph.Pessimistic, 0); got != (Value{}) {
		t.Fatalf("pessimistic scenario should be unreachable: %+v", got)
	}
	if scale := first.Scale(); !scale.Available || scale.MinSeconds != scale.MaxSeconds {
		t.Fatalf("invalid singleton scale: %+v", scale)
	}
	farSurface, _ := r.ForTarget(1)
	for _, surface := range []Surface{farSurface, r.Aggregate()} {
		if surface.Scale().Available {
			t.Fatal("scale exists for unreachable surface")
		}
		for _, scenario := range scenarios {
			if got := sample(t, surface, scenario, 0); got != (Value{}) {
				t.Fatalf("unreachable or zero-weight mandatory goal was ignored: %+v", got)
			}
		}
	}

	trips, err := r.RoutesFrom(t.Context(), start)
	if err != nil || !trips[0].Optimistic.Reachable || trips[0].Pessimistic.Reachable ||
		trips[1].Optimistic.Reachable || trips[1].Pessimistic.Reachable {
		t.Fatalf("unexpected route availability: %+v, %v", trips, err)
	}
}

func TestAnalysisValidatesRequestAndClipsArea(t *testing.T) {
	engine := fixture(t, config.Defaults())
	area := around(engine, start, 90)
	req := Request{Area: &area, Targets: []Target{{Point: end}}}
	for _, bad := range []Request{
		{}, {Area: &area, Targets: make([]Target, 4)},
		{Area: &area, Targets: []Target{{Point: geo.GeoPoint{Lat: 100}}}},
		{Area: &area, Targets: []Target{{Point: start, Weight: math.NaN()}}},
		{Area: &area, Targets: []Target{{Point: start, Weight: -1}}},
		{Area: &area, Targets: req.Targets, Aggregation: config.WeightedMean},
		{Area: &area, Targets: req.Targets, Aggregation: "invalid"},
		{Area: &area, Targets: req.Targets, MaxCells: 1},
		{Area: &area, Targets: req.Targets, CellSizeMeters: -1},
		{Area: &geo.Bounds{Min: geo.GeoPoint{Lat: 44, Lon: 76}, Max: geo.GeoPoint{Lat: 45, Lon: 77}}, Targets: req.Targets},
	} {
		if result, err := engine.Analyze(t.Context(), bad); err == nil || result != nil {
			t.Fatalf("accepted invalid request: %+v", bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := engine.Analyze(ctx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled analysis error = %v", err)
	}

	partial := engine.coverage
	partial.Min.Lon -= 1
	partial.Max.Lon = start.Lon
	req.Area = &partial
	r, err := engine.Analyze(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.Grid().Len() {
		point, _ := r.Grid().Center(i)
		if point.Lon < engine.coverage.Min.Lon || point.Lon > partial.Max.Lon {
			t.Fatalf("cell center escaped clipped area: %+v", point)
		}
	}
	req.Targets[0].Point = start
	copy := r.Targets()
	copy[0].Point = start
	if r.Targets()[0].Point != end {
		t.Fatal("target metadata was not snapshotted")
	}
	if _, err := r.RoutesFrom(ctx, start); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled route restoration error = %v", err)
	}
}

func TestSurfaceSharedScale(t *testing.T) {
	s := newSurface(3)
	s.put(graph.Optimistic, 0, timeValue{4, true})
	s.put(graph.Optimistic, 1, timeValue{8, true})
	s.put(graph.Pessimistic, 0, timeValue{8, true})
	s.put(graph.Pessimistic, 1, timeValue{12, true})
	if err := s.normalize(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.Scale() != (Scale{MinSeconds: 4, MaxSeconds: 12, Available: true}) {
		t.Fatalf("wrong scale: %+v", s.Scale())
	}
	near(t, sample(t, s, graph.Optimistic, 0).Score, 1)
	near(t, sample(t, s, graph.Optimistic, 1).Score, 0.5)
	near(t, sample(t, s, graph.Pessimistic, 0).Score, 0.5)
	worst := sample(t, s, graph.Pessimistic, 1)
	missing := sample(t, s, graph.Pessimistic, 2)
	if worst.Score != 0 || !worst.Reachable || missing != (Value{}) {
		t.Fatalf("score zero and unreachable must remain distinct: %+v / %+v", worst, missing)
	}
	if _, ok := s.At(graph.Scenario(2), 0); ok {
		t.Fatal("accepted invalid scenario")
	}
	equal := newSurface(2)
	for _, scenario := range scenarios {
		equal.put(scenario, 0, timeValue{8, true})
		equal.put(scenario, 1, timeValue{8, true})
	}
	if err := equal.normalize(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range scenarios {
		for i := range 2 {
			value := sample(t, equal, scenario, i)
			if !value.Reachable || value.Score != 1 {
				t.Fatalf("equal travel times must score 1: %+v", value)
			}
		}
	}
}

func TestAggregationAvoidsOverflow(t *testing.T) {
	targets := []Target{{Point: start, Weight: math.MaxFloat64}, {Point: end, Weight: math.MaxFloat64}}
	for _, method := range []config.Aggregation{config.Mean, config.WeightedMean, config.Max} {
		a, err := newAggregation(method, targets)
		if err != nil {
			t.Fatal(err)
		}
		largest := timeValue{seconds: math.MaxFloat64, reachable: true}
		if got := a.combine([]timeValue{largest, largest}); got != largest {
			t.Fatalf("%s overflowed when combining large finite values: %+v", method, got)
		}
		if got := a.combine([]timeValue{{}, largest}); got.reachable {
			t.Fatalf("%s ignored unreachable value", method)
		}
	}
}

func sample(t *testing.T, surface Surface, scenario graph.Scenario, cell int) Value {
	t.Helper()
	value, ok := surface.At(scenario, cell)
	if !ok {
		t.Fatalf("missing result for scenario %d, cell %d", scenario, cell)
	}
	return value
}

func checkScores(t *testing.T, grid Grid, surface Surface) {
	t.Helper()
	scale := surface.Scale()
	minimum, maximum := math.Inf(1), math.Inf(-1)
	for cell := range grid.Len() {
		opt, optOK := surface.At(graph.Optimistic, cell)
		pess, pessOK := surface.At(graph.Pessimistic, cell)
		if !optOK || !pessOK {
			t.Fatalf("missing scenario result for cell %d", cell)
		}
		if pess.Reachable && (!opt.Reachable || pess.Seconds < opt.Seconds || pess.Score > opt.Score) {
			t.Fatalf("scenarios have inconsistent order for cell %d: %+v / %+v", cell, opt, pess)
		}
		for _, v := range []Value{opt, pess} {
			if !v.Reachable {
				if v != (Value{}) {
					t.Fatalf("unreachable value not masked: %+v", v)
				}
				continue
			}
			minimum, maximum = min(minimum, v.Seconds), max(maximum, v.Seconds)
			if !scale.Available || !finite(v.Score) || v.Score < 0 || v.Score > 1 {
				t.Fatalf("invalid score or missing scale: %+v, %+v", v, scale)
			}
			expected := 1.0
			if scale.MinSeconds != scale.MaxSeconds {
				expected -= (v.Seconds - scale.MinSeconds) / (scale.MaxSeconds - scale.MinSeconds)
			}
			if math.Abs(v.Score-expected) > 1e-8 {
				t.Fatalf("cell %d score %g, want %g", cell, v.Score, expected)
			}
		}
	}
	if scale.Available && (scale.MinSeconds != minimum || scale.MaxSeconds != maximum) {
		t.Fatalf("scale does not cover both scenarios exactly: %+v, %g-%g", scale, minimum, maximum)
	}
}

func fixture(t *testing.T, settings config.UserConfig) *Engine {
	t.Helper()
	d, _, err := dataset.Load(strings.NewReader(fixtureRoutes), strings.NewReader(fixtureStops))
	if err != nil {
		t.Fatal(err)
	}
	return makeEngine(t, d, settings)
}

func makeEngine(t *testing.T, d *dataset.Dataset, settings config.UserConfig) *Engine {
	t.Helper()
	c, err := settings.Validate()
	if err != nil {
		t.Fatal(err)
	}
	index, err := spatial.Build(d.Projection(), d.StopPoints())
	if err != nil {
		t.Fatal(err)
	}
	g, err := graph.Build(d, index, c.TransferRadiusMeters)
	if err != nil {
		t.Fatal(err)
	}
	router, err := routing.New(g, index, c)
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(router, d.Projection(), d.Bounds())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func around(e *Engine, point geo.GeoPoint, halfMeters float64) geo.Bounds {
	xy := e.projection.Project(point)
	return geo.Bounds{
		Min: e.projection.Unproject(geo.XY{X: xy.X - halfMeters, Y: xy.Y - halfMeters}),
		Max: e.projection.Unproject(geo.XY{X: xy.X + halfMeters, Y: xy.Y + halfMeters}),
	}
}

func near(t *testing.T, got, want float64) {
	t.Helper()
	if !finite(got) || math.Abs(got-want) > 1e-8 {
		t.Fatalf("got %.12g, want %.12g", got, want)
	}
}
