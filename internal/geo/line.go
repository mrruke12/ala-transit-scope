package geo

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

type LinePosition struct {
	Segment  int
	Fraction float64
	Meters   float64
}

// Line stores a private copy of route vertices and their cumulative lengths.
type Line struct {
	points []GeoPoint
	prefix []float64
}

func NewLine(points []GeoPoint) (Line, error) {
	if len(points) < 2 {
		return Line{}, errors.New("line needs at least two vertices")
	}
	line := Line{points: slices.Clone(points), prefix: make([]float64, len(points))}
	for i, point := range points {
		if !point.Valid() {
			return Line{}, fmt.Errorf("vertex %d: invalid geographic coordinates", i)
		}
		if i > 0 {
			line.prefix[i] = line.prefix[i-1] + Distance(points[i-1], point)
		}
	}
	if line.Length() == 0 {
		return Line{}, errors.New("line has zero length")
	}
	return line, nil
}

func (l Line) Length() float64 {
	if len(l.prefix) == 0 {
		return 0
	}
	return l.prefix[len(l.prefix)-1]
}

func (l Line) SegmentLength(segment int) (float64, bool) {
	if segment < 0 || segment >= len(l.prefix)-1 {
		return 0, false
	}
	return l.prefix[segment+1] - l.prefix[segment], true
}

// ProjectOnSegment returns a clamped projection and its local planar offset.
// Fractions use the dataset projection, and position lengths use spherical distance.
func (l Line) ProjectOnSegment(projection Projection, point GeoPoint, segment int) (LinePosition, float64, bool) {
	if _, ok := l.SegmentLength(segment); !ok || !projection.Valid() || !point.Valid() {
		return LinePosition{}, 0, false
	}
	position, offset := l.projectOnSegment(projection, point, segment, 0, 1)
	return position, offset, true
}

func (l Line) projectOnSegment(projection Projection, point GeoPoint, segment int, from, to float64) (LinePosition, float64) {
	length := l.prefix[segment+1] - l.prefix[segment]
	a, b := l.points[segment], l.points[segment+1]
	// Use the nearest longitude representation for segments across the antimeridian.
	dx := math.Remainder(b.Lon-a.Lon, 360) * projection.metersPerLon
	dy := (b.Lat - a.Lat) * earthRadius * radians
	qx := math.Remainder(point.Lon-a.Lon, 360) * projection.metersPerLon
	qy := (point.Lat - a.Lat) * earthRadius * radians
	var fraction float64
	if squared := dx*dx + dy*dy; squared > 0 {
		fraction = max(from, min(to, (qx*dx+qy*dy)/squared))
	}
	return LinePosition{segment, fraction, l.prefix[segment] + fraction*length},
		math.Hypot(qx-fraction*dx, qy-fraction*dy)
}

func (l Line) Slice(start, end LinePosition) ([]GeoPoint, error) {
	if !l.validPosition(start) || !l.validPosition(end) ||
		start.Segment > end.Segment ||
		(start.Segment == end.Segment && start.Fraction > end.Fraction) {
		return nil, errors.New("invalid or reversed line positions")
	}
	head, tail := l.pointAt(start), l.pointAt(end)
	points := make([]GeoPoint, 1, end.Segment-start.Segment+2)
	points[0] = head
	for i := start.Segment + 1; i <= end.Segment; i++ {
		if point := l.points[i]; point != points[len(points)-1] {
			points = append(points, point)
		}
	}
	if tail != points[len(points)-1] {
		points = append(points, tail)
	}
	return points, nil
}

func (l Line) validPosition(p LinePosition) bool {
	length, ok := l.SegmentLength(p.Segment)
	return ok && p.Fraction >= 0 && p.Fraction <= 1 &&
		math.Abs(l.prefix[p.Segment]+p.Fraction*length-p.Meters) <= 1e-6
}

func (l Line) pointAt(p LinePosition) GeoPoint {
	a, b := l.points[p.Segment], l.points[p.Segment+1]
	if p.Fraction == 0 {
		return a
	}
	if p.Fraction == 1 {
		return b
	}
	return GeoPoint{
		Lat: a.Lat + p.Fraction*(b.Lat-a.Lat),
		Lon: math.Remainder(a.Lon+p.Fraction*math.Remainder(b.Lon-a.Lon, 360), 360),
	}
}

type StopLocation struct {
	Position LinePosition
	Offset   float64
}

type candidate struct {
	StopLocation
	cost     float64
	previous int
}

type LocateError struct {
	StopPosition int
}

func (e *LocateError) Error() string {
	return fmt.Sprintf("stop %d has no match in line order within the allowed offset", e.StopPosition)
}

// LocateStops finds the nondecreasing sequence of positions that minimizes total
// squared offsets. An input position is kept for every visit, including repeats.
func (l Line) LocateStops(projection Projection, stops []GeoPoint, maxOffset float64, ring bool) ([]StopLocation, error) {
	if l.Length() == 0 || !projection.Valid() || maxOffset <= 0 || !finite(maxOffset) {
		return nil, errors.New("invalid line, projection or offset limit")
	}
	if len(stops) == 0 {
		return nil, errors.New("no stops to match")
	}

	// When the same stop is near both ends of a loop, keep the two terminal
	// visits on their respective ends even if the line crosses itself there.
	anchorEnds := ring && len(stops) > 1 &&
		Distance(stops[0], l.points[0]) <= maxOffset &&
		Distance(stops[len(stops)-1], l.points[len(l.points)-1]) <= maxOffset
	endWindow := min(maxOffset, l.Length()/3)

	layers := make([][]candidate, len(stops))
	previous := []candidate{{}}
	for i, stop := range stops {
		if !stop.Valid() {
			return nil, fmt.Errorf("stop %d: invalid geographic coordinates", i)
		}
		var current []candidate
		best := -1
		cursor := 0
		lower, upper := 0.0, l.Length()
		if anchorEnds && i == 0 {
			upper = endWindow
		}
		if anchorEnds && i == len(stops)-1 {
			lower = l.Length() - endWindow
		}
		for segment := range len(l.points) - 1 {
			start, end := l.prefix[segment], l.prefix[segment+1]
			if end < lower || start > upper {
				continue
			}
			from, to := 0.0, 1.0
			if length := end - start; length > 0 {
				from, to = max(0, (lower-start)/length), min(1, (upper-start)/length)
			}
			position, offset := l.projectOnSegment(projection, stop, segment, from, to)
			if offset > maxOffset {
				continue
			}
			for cursor < len(previous) && previous[cursor].Position.Meters <= position.Meters {
				if best < 0 || previous[cursor].cost < previous[best].cost {
					best = cursor
				}
				cursor++
			}
			if best >= 0 {
				current = append(current, candidate{
					StopLocation: StopLocation{position, offset},
					cost:         previous[best].cost + offset*offset, previous: best,
				})
			}
		}
		if len(current) == 0 {
			return nil, &LocateError{StopPosition: i}
		}
		layers[i], previous = current, current
	}

	best := 0
	for i := range previous {
		if previous[i].cost < previous[best].cost {
			best = i
		}
	}
	result := make([]StopLocation, len(stops))
	for i := len(layers) - 1; i >= 0; i-- {
		match := layers[i][best]
		result[i], best = match.StopLocation, match.previous
	}
	return result, nil
}

func finite(v float64) bool {
	return !math.IsInf(v, 0) && !math.IsNaN(v)
}
