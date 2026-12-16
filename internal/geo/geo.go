// Package geo provides spherical distances and local metric coordinates.
package geo

import (
	"errors"
	"math"
)

const (
	earthRadius = 6_371_008.8
	radians     = math.Pi / 180
)

type GeoPoint struct {
	Lat float64
	Lon float64
}

func (p GeoPoint) Valid() bool {
	return math.Abs(p.Lat) <= 90 && math.Abs(p.Lon) <= 180
}

func Distance(a, b GeoPoint) float64 {
	if a.Lat == b.Lat && math.Abs(a.Lat) == 90 {
		return 0
	}
	lat := (b.Lat - a.Lat) * radians / 2
	lon := math.Remainder(b.Lon-a.Lon, 360) * radians / 2
	sinLat, sinLon := math.Sin(lat), math.Sin(lon)
	h := sinLat*sinLat + math.Cos(a.Lat*radians)*math.Cos(b.Lat*radians)*sinLon*sinLon
	return 2 * earthRadius * math.Asin(math.Sqrt(min(1, h)))
}

type XY struct {
	X float64
	Y float64
}

type Bounds struct {
	Min GeoPoint
	Max GeoPoint
}

func (b Bounds) Center() GeoPoint {
	return GeoPoint{Lat: (b.Min.Lat + b.Max.Lat) / 2, Lon: (b.Min.Lon + b.Max.Lon) / 2}
}

type Projection struct {
	origin       GeoPoint
	metersPerLon float64
}

func NewProjection(origin GeoPoint) (Projection, error) {
	if !origin.Valid() || math.Abs(origin.Lat) == 90 {
		return Projection{}, errors.New("projection origin must be a valid point away from the poles")
	}
	return Projection{origin: origin, metersPerLon: earthRadius * radians * math.Cos(origin.Lat*radians)}, nil
}

func (p Projection) Valid() bool {
	return p.metersPerLon > 0
}

func (p Projection) Project(point GeoPoint) XY {
	return XY{
		X: (point.Lon - p.origin.Lon) * p.metersPerLon,
		Y: (point.Lat - p.origin.Lat) * earthRadius * radians,
	}
}

func (p Projection) Unproject(point XY) GeoPoint {
	return GeoPoint{
		Lat: p.origin.Lat + point.Y/(earthRadius*radians),
		Lon: p.origin.Lon + point.X/p.metersPerLon,
	}
}

// RadiusBounds returns one or two conservative rectangles for the spherical cap.
// The caller must supply a valid center and a nonnegative finite radius.
func RadiusBounds(center GeoPoint, meters float64) []Bounds {
	// Round outwards before converting to degrees and selecting buckets.
	const roundingMargin = 1e-12
	angular := min(math.Pi, meters/earthRadius) + roundingMargin
	lat := center.Lat * radians
	minLat := max(-90, (lat-angular)/radians)
	maxLat := min(90, (lat+angular)/radians)
	rect := func(minLon, maxLon float64) Bounds {
		return Bounds{GeoPoint{minLat, minLon}, GeoPoint{maxLat, maxLon}}
	}
	if minLat == -90 || maxLat == 90 {
		return []Bounds{rect(-180, 180)}
	}

	delta := math.Asin(min(1, math.Sin(angular)/math.Cos(lat)))/radians + roundingMargin
	west, east := center.Lon-delta, center.Lon+delta
	switch {
	case west < -180:
		return []Bounds{rect(-180, east), rect(west+360, 180)}
	case east > 180:
		return []Bounds{rect(west, 180), rect(-180, east-360)}
	default:
		return []Bounds{rect(west, east)}
	}
}
