package spatial

import (
	"math"
	"slices"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

func TestWithinRadiusBoundaries(t *testing.T) {
	origin := geo.GeoPoint{Lat: 43.25, Lon: 76.95}
	p, err := geo.NewProjection(origin)
	if err != nil {
		t.Fatal(err)
	}
	points := []geo.GeoPoint{
		p.Unproject(geo.XY{X: -500, Y: -500}),
		p.Unproject(geo.XY{X: 500, Y: -500}),
		p.Unproject(geo.XY{X: -500, Y: 500}),
		p.Unproject(geo.XY{X: 500, Y: 500}),
		origin,
		origin,
		{Lat: 43.5, Lon: 76.95},
	}
	index, err := Build(p, points)
	if err != nil {
		t.Fatal(err)
	}
	edge := geo.Distance(origin, points[0])
	for _, radius := range []float64{0, 500, math.Nextafter(edge, 0), edge, 1000, math.MaxFloat64} {
		checkSearch(t, index, points, origin, radius)
	}
	if _, err := index.WithinRadius(origin, -1); err == nil {
		t.Fatal("accepted negative radius")
	}
	if _, err := index.WithinRadius(origin, math.Inf(1)); err == nil {
		t.Fatal("accepted infinite radius")
	}
	if _, err := index.WithinRadius(geo.GeoPoint{Lat: 91}, 0); err == nil {
		t.Fatal("accepted invalid center")
	}
}

func TestWithinRadiusAntimeridianAndPoles(t *testing.T) {
	p, err := geo.NewProjection(geo.GeoPoint{Lat: 89.9999})
	if err != nil {
		t.Fatal(err)
	}
	points := []geo.GeoPoint{
		{Lat: 85, Lon: -180}, {Lat: 85, Lon: 180}, {Lat: 85, Lon: -179.9999},
		{Lat: 90, Lon: 2}, {Lat: 90, Lon: -177}, {Lat: 89.999, Lon: 150},
	}
	index, err := Build(p, points)
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range points {
		for _, radius := range []float64{0, 2, 500, 100_000} {
			checkSearch(t, index, points, point, radius)
		}
	}
}

func checkSearch(t *testing.T, index *Index, points []geo.GeoPoint, center geo.GeoPoint, radius float64) {
	t.Helper()
	got, err := index.WithinRadius(center, radius)
	if err != nil {
		t.Fatal(err)
	}
	var want []StopDistance
	for id, point := range points {
		if distance := geo.Distance(center, point); distance <= radius {
			want = append(want, StopDistance{id, distance})
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("search from %+v within %g m: got %v, want %v", center, radius, got, want)
	}
}
