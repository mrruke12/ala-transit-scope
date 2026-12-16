package dataset

import (
	"errors"
	"fmt"
	"math"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

const matchLimitMeters = 50

type directionRow struct {
	routeIndex     int
	directionIndex int
	source         rawDirection
}

func (d *Dataset) prepareRoutes(rawRoutes []rawRoute, routeIDs map[int64]struct{}, listed map[stopRoute]struct{}) ([]directionRow, error) {
	observed := make(map[stopRoute]struct{}, len(listed))
	var rows []directionRow
	for i, raw := range rawRoutes {
		route, err := normalizeRoute(raw, routeIDs)
		if err != nil {
			return nil, fmt.Errorf("route %d: %w", raw.ID, err)
		}
		used := make(map[int]struct{}, len(raw.Directions))
		for j, input := range raw.Directions {
			if input.Index == nil || *input.Index < 0 {
				return nil, fmt.Errorf("route %d directions[%d]: missing or invalid index", raw.ID, j)
			}
			index := *input.Index
			if _, exists := used[index]; exists {
				return nil, fmt.Errorf("route %d: duplicate direction index %d", raw.ID, index)
			}
			used[index] = struct{}{}
			direction, err := d.prepareDirection(raw.ID, input, listed, observed)
			if err != nil {
				return nil, fmt.Errorf("route %d direction %d: %w", raw.ID, index, err)
			}
			route.Directions = append(route.Directions, direction)
			rows = append(rows, directionRow{routeIndex: i, directionIndex: j, source: input})
		}
		d.routes = append(d.routes, route)
	}
	for _, stop := range d.stops {
		for _, route := range stop.RouteIDs {
			if _, exists := observed[stopRoute{stop.ID, route}]; !exists {
				return nil, fmt.Errorf("stop %d: no visit in listed route %d", stop.ID, route)
			}
		}
	}
	return rows, nil
}

func normalizeRoute(raw rawRoute, routeIDs map[int64]struct{}) (Route, error) {
	if raw.TypeID == nil || *raw.TypeID > Metro {
		return Route{}, errors.New("missing or unknown typeId")
	}
	if raw.MainRouteID != nil {
		if _, exists := routeIDs[*raw.MainRouteID]; !exists {
			return Route{}, fmt.Errorf("unknown mainRouteId %d", *raw.MainRouteID)
		}
	}
	name, err := raw.Name.normalized()
	if err != nil {
		return Route{}, err
	}
	if len(raw.Directions) == 0 {
		return Route{}, errors.New("expected at least one direction")
	}
	return Route{ID: raw.ID, Type: *raw.TypeID, Name: name, Directions: make([]Direction, 0, len(raw.Directions))}, nil
}

func (d *Dataset) prepareDirection(routeID int64, raw rawDirection, listed, observed map[stopRoute]struct{}) (Direction, error) {
	if raw.LadID <= 0 || raw.Distance == nil || *raw.Distance < 0 {
		return Direction{}, errors.New("missing or invalid ladId or distance")
	}
	linePoints := make([]geo.GeoPoint, len(raw.Line))
	for i, source := range raw.Line {
		point, err := source.geographic()
		if err != nil {
			return Direction{}, fmt.Errorf("line[%d]: %w", i, err)
		}
		linePoints[i] = point
		d.include(point)
	}
	line, err := geo.NewLine(linePoints)
	if err != nil {
		return Direction{}, err
	}
	if len(raw.Stops) < 2 {
		return Direction{}, errors.New("expected at least two visits")
	}
	direction := Direction{Index: *raw.Index, LadID: raw.LadID, Line: line, Stops: make([]Visit, len(raw.Stops))}
	for i, source := range raw.Stops {
		stopIndex, exists := d.stopIndexes[source.StopID]
		if !exists {
			return Direction{}, fmt.Errorf("visit %d: unknown stop %d", i, source.StopID)
		}
		key := stopRoute{source.StopID, routeID}
		if _, exists := listed[key]; !exists {
			return Direction{}, fmt.Errorf("visit %d: stop %d does not list route %d", i, source.StopID, routeID)
		}
		observed[key] = struct{}{}
		direction.Stops[i].StopIndex = stopIndex
	}
	return direction, nil
}

func (d *Dataset) matchDirection(row directionRow, notes *[]Diagnostic) error {
	route := &d.routes[row.routeIndex]
	direction := &route.Directions[row.directionIndex]
	raw := row.source
	points := make([]geo.GeoPoint, len(raw.Stops))
	note := func(code string, position int, message string) {
		var stopID int64
		if position >= 0 {
			stopID = raw.Stops[position].StopID
		}
		*notes = append(*notes, Diagnostic{code, route.ID, direction.Index, stopID, position, message})
	}
	if math.Abs(*raw.Distance-direction.Line.Length()) > 0.01*direction.Line.Length() {
		note("direction_distance_mismatch", -1, fmt.Sprintf("reported %.1f m, geometry %.1f m", *raw.Distance, direction.Line.Length()))
	}
	for i, visit := range raw.Stops {
		point, err := (rawPoint{visit.Latitude, visit.Longitude}).geographic()
		if err != nil {
			return fmt.Errorf("route %d direction %d visit %d stop %d: %w", route.ID, direction.Index, i, visit.StopID, err)
		}
		if visit.Distance == nil || visit.OffsetDistance == nil || *visit.Distance < 0 || *visit.OffsetDistance < 0 {
			return fmt.Errorf("route %d direction %d visit %d stop %d: missing or negative distance or offsetDistance", route.ID, direction.Index, i, visit.StopID)
		}
		if i > 0 && *visit.Distance < *raw.Stops[i-1].Distance {
			note("decreasing_reported_distance", i, "reported cumulative distance decreased")
		}
		if *visit.Distance > *raw.Distance {
			note("visit_distance_exceeds_direction", i, "reported visit distance exceeds reported direction length")
		}
		if point != d.stops[direction.Stops[i].StopIndex].Point {
			note("visit_coordinates_differ", i, "visit coordinates differ from physical stop coordinates")
		}
		points[i] = point
		checkHint(direction.Line, d.projection, point, visit, i, note)
	}

	ring := raw.Stops[0].StopID == raw.Stops[len(raw.Stops)-1].StopID
	matches, err := direction.Line.LocateStops(d.projection, points, matchLimitMeters, ring)
	if err != nil {
		var failure *geo.LocateError
		if errors.As(err, &failure) {
			return fmt.Errorf("route %d direction %d stop %d: %w", route.ID, direction.Index, raw.Stops[failure.StopPosition].StopID, err)
		}
		return fmt.Errorf("route %d direction %d: %w", route.ID, direction.Index, err)
	}
	for i, match := range matches {
		direction.Stops[i].LinePosition = match.Position
		direction.Stops[i].OffsetMeters = match.Offset
	}
	return nil
}

func checkHint(line geo.Line, projection geo.Projection, point geo.GeoPoint, visit rawVisit, i int, note func(string, int, string)) {
	if visit.LineIndex == nil {
		note("missing_line_index", i, "stop position derived from geometry without lineIndex")
		return
	}
	segment := *visit.LineIndex
	length, validSegment := line.SegmentLength(segment)
	if !validSegment {
		// The provider can use the last vertex as an index with no next segment.
		if _, previousValid := line.SegmentLength(segment - 1); segment < 1 || !previousValid {
			note("invalid_line_index", i, fmt.Sprintf("lineIndex %d outside the line", segment))
			return
		}
	}
	if *visit.OffsetDistance > length+1 {
		note("offset_exceeds_segment", i, fmt.Sprintf("reported offset %.1f m exceeds segment length %.1f m", *visit.OffsetDistance, length))
	}
	if _, gap, ok := line.ProjectOnSegment(projection, point, segment); ok && gap > 25 {
		note("line_index_gap", i, fmt.Sprintf("stop is %.1f m from the reported segment", gap))
	}
}
