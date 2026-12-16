// Package spatial indexes physical stops by their local metric coordinates.
package spatial

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

const bucketSizeMeters = 500

type StopDistance struct {
	StopIndex int
	Meters    float64
}

type cell struct {
	x, y int
}

type Index struct {
	projection geo.Projection
	points     []geo.GeoPoint
	buckets    map[cell][]int
}

// Build uses the original slice order as the compact stop index.
func Build(projection geo.Projection, points []geo.GeoPoint) (*Index, error) {
	if !projection.Valid() {
		return nil, errors.New("spatial index requires a valid projection")
	}
	index := &Index{projection: projection, points: slices.Clone(points), buckets: make(map[cell][]int)}
	for i, point := range index.points {
		if !point.Valid() {
			return nil, fmt.Errorf("stop index %d: invalid geographic coordinates", i)
		}
		key := index.key(point)
		index.buckets[key] = append(index.buckets[key], i)
	}
	return index, nil
}

// MatchesPoints reports whether ids refer to the supplied points in order.
func (i *Index) MatchesPoints(points []geo.GeoPoint) bool {
	return slices.Equal(i.points, points)
}

func (i *Index) key(point geo.GeoPoint) cell {
	xy := i.projection.Project(point)
	return cell{int(math.Floor(xy.X / bucketSizeMeters)), int(math.Floor(xy.Y / bucketSizeMeters))}
}

// WithinRadius returns every stop at or below the threshold in stop index order.
func (i *Index) WithinRadius(center geo.GeoPoint, meters float64) ([]StopDistance, error) {
	if !center.Valid() || meters < 0 || math.IsNaN(meters) || math.IsInf(meters, 0) {
		return nil, errors.New("radius query requires a valid center and a finite nonnegative radius")
	}

	bounds := geo.RadiusBounds(center, meters)
	var found []StopDistance
	for _, b := range bounds {
		i.visit(i.key(b.Min), i.key(b.Max), func(ids []int) {
			for _, id := range ids {
				if d := geo.Distance(center, i.points[id]); d <= meters {
					found = append(found, StopDistance{id, d})
				}
			}
		})
	}
	slices.SortFunc(found, func(a, b StopDistance) int { return a.StopIndex - b.StopIndex })
	if len(bounds) > 1 {
		// Rectangles on opposite sides of the antimeridian can share a bucket
		// if longitude has a small projection scale near the poles.
		found = slices.CompactFunc(found, func(a, b StopDistance) bool { return a.StopIndex == b.StopIndex })
	}
	return found, nil
}

func (i *Index) visit(lo, hi cell, consume func([]int)) {
	cellCount := int64(hi.x-lo.x+1) * int64(hi.y-lo.y+1)
	if cellCount > int64(len(i.buckets)) {
		// Wide queries can span millions of empty cells.
		for key, ids := range i.buckets {
			if key.x >= lo.x && key.x <= hi.x && key.y >= lo.y && key.y <= hi.y {
				consume(ids)
			}
		}
		return
	}
	for y := lo.y; y <= hi.y; y++ {
		for x := lo.x; x <= hi.x; x++ {
			consume(i.buckets[cell{x, y}])
		}
	}
}
