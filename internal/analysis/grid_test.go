package analysis

import (
	"math"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

func TestGridMetricLayout(t *testing.T) {
	p, err := geo.NewProjection(geo.GeoPoint{Lat: 43.25, Lon: 76.95})
	if err != nil {
		t.Fatal(err)
	}
	area := geo.Bounds{
		Min: p.Unproject(geo.XY{X: -75, Y: -50}),
		Max: p.Unproject(geo.XY{X: 345, Y: 202}),
	}
	grid, err := BuildGrid(p, area, 100, 15)
	if err != nil {
		t.Fatal(err)
	}
	if width, height := grid.Dimensions(); width != 5 || height != 3 || grid.Len() != 15 {
		t.Fatalf("grid is %d × %d, want 5 × 3", width, height)
	}
	near(t, grid.Origin().X, -115)
	near(t, grid.Origin().Y, -74)
	for i, want := range map[int]geo.XY{
		0: {X: -65, Y: -24}, 1: {X: 35, Y: -24}, 5: {X: -65, Y: 76}, 14: {X: 335, Y: 176},
	} {
		cell, ok := grid.Cell(i)
		if !ok || cell.Index != i {
			t.Fatalf("missing cell %d", i)
		}
		center := p.Project(cell.Center)
		near(t, center.X, want.X)
		near(t, center.Y, want.Y)
		lo, hi := p.Project(cell.Bounds.Min), p.Project(cell.Bounds.Max)
		near(t, hi.X-lo.X, 100)
		near(t, hi.Y-lo.Y, 100)
	}
	if _, ok := grid.Cell(-1); ok {
		t.Fatal("accepted negative cell index")
	}
	if _, ok := grid.Center(grid.Len()); ok {
		t.Fatal("accepted out of range cell index")
	}
	if _, err := BuildGrid(p, area, 100, 14); err == nil {
		t.Fatal("accepted insufficient cell budget")
	}
	if _, err := BuildGrid(p, area, 0.001, math.MaxInt); err == nil {
		t.Fatal("accepted a grid beyond the engine ceiling")
	}
	for _, step := range []float64{0, -1, math.NaN(), math.Inf(1), math.MaxFloat64, math.SmallestNonzeroFloat64} {
		if _, err := BuildGrid(p, area, step, 0); err == nil {
			t.Fatalf("accepted invalid grid step %g", step)
		}
	}
}
