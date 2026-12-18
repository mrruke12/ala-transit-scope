// Package analysis evaluates transport accessibility on a regular metric grid.
package analysis

import (
	"errors"
	"fmt"
	"math"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

// MaxGridCells bounds per-analysis allocation before any result arrays are built.
const MaxGridCells = 1_300_000

type Grid struct {
	projection geo.Projection
	origin     geo.XY
	bounds     geo.Bounds
	cellSize   float64
	width      int
	height     int
}

type Cell struct {
	Index  int
	Center geo.GeoPoint
	Bounds geo.Bounds
}

// BuildGrid centers a regular metric grid over the requested bounds. Full
// boundary cells can extend past the area, but all centers lie inside it.
func BuildGrid(projection geo.Projection, area geo.Bounds, cellSizeMeters float64, maxCells int) (Grid, error) {
	if !projection.Valid() || !validArea(area) {
		return Grid{}, errors.New("grid requires a valid projection and nonempty bounds")
	}
	if cellSizeMeters <= 0 || !finite(cellSizeMeters) {
		return Grid{}, errors.New("cell size must be positive and finite")
	}
	if maxCells < 0 {
		return Grid{}, errors.New("maximum cell count must be nonnegative")
	}
	limit := MaxGridCells
	if maxCells > 0 {
		limit = min(limit, maxCells)
	}

	lo, hi := projection.Project(area.Min), projection.Project(area.Max)
	dx, dy := hi.X-lo.X, hi.Y-lo.Y
	if dx <= 0 || dy <= 0 {
		return Grid{}, errors.New("grid bounds are too small for the projection")
	}
	cols := max(1, math.Ceil(dx/cellSizeMeters))
	rows := max(1, math.Ceil(dy/cellSizeMeters))
	if cols*rows > float64(limit) {
		return Grid{}, fmt.Errorf("grid requires %.0f cells, limit is %d", cols*rows, limit)
	}

	spanX, spanY := cols*cellSizeMeters, rows*cellSizeMeters
	origin := geo.XY{X: lo.X - (spanX-dx)/2, Y: lo.Y - (spanY-dy)/2}
	outer := geo.Bounds{
		Min: projection.Unproject(origin),
		Max: projection.Unproject(geo.XY{X: origin.X + spanX, Y: origin.Y + spanY}),
	}
	if !validArea(outer) {
		return Grid{}, errors.New("grid extends outside the geographic coordinate range")
	}

	return Grid{
		projection: projection, origin: origin, bounds: outer, cellSize: cellSizeMeters,
		width: int(cols), height: int(rows),
	}, nil
}

func (g Grid) Dimensions() (width, height int) { return g.width, g.height }
func (g Grid) Len() int                        { return g.width * g.height }
func (g Grid) Origin() geo.XY                  { return g.origin }
func (g Grid) Bounds() geo.Bounds              { return g.bounds }
func (g Grid) CellSizeMeters() float64         { return g.cellSize }
func (g Grid) Projection() geo.Projection      { return g.projection }

func (g Grid) Center(index int) (geo.GeoPoint, bool) {
	if index < 0 || index >= g.Len() {
		return geo.GeoPoint{}, false
	}
	return g.point(index, 0.5), true
}

func (g Grid) Cell(index int) (Cell, bool) {
	center, ok := g.Center(index)
	if !ok {
		return Cell{}, false
	}
	return Cell{
		Index: index, Center: center,
		Bounds: geo.Bounds{Min: g.point(index, 0), Max: g.point(index, 1)},
	}, true
}

func (g Grid) point(index int, offset float64) geo.GeoPoint {
	row, col := index/g.width, index%g.width
	return g.projection.Unproject(geo.XY{
		X: g.origin.X + (float64(col)+offset)*g.cellSize,
		Y: g.origin.Y + (float64(row)+offset)*g.cellSize,
	})
}

func orderedBounds(b geo.Bounds) bool {
	return b.Min.Valid() && b.Max.Valid() && b.Min.Lat <= b.Max.Lat && b.Min.Lon <= b.Max.Lon
}

func validArea(b geo.Bounds) bool {
	return orderedBounds(b) && b.Min.Lat < b.Max.Lat && b.Min.Lon < b.Max.Lon
}

func finite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}
