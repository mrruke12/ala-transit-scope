// Package dataset loads and validates the Almaty transport snapshot.
package dataset

import (
	"fmt"
	"io"
	"slices"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

type RouteType uint8

const (
	Bus RouteType = iota
	Trolleybus
	Metro
)

type Name struct {
	RU, KK, EN string
}

type Stop struct {
	ID       int64
	Name     Name
	Point    geo.GeoPoint
	RouteIDs []int64
}

type Route struct {
	ID         int64
	Type       RouteType
	Name       Name
	Directions []Direction
}

type Direction struct {
	Index int
	LadID int64
	Line  geo.Line
	Stops []Visit
}

type Visit struct {
	StopIndex    int
	LinePosition geo.LinePosition
	OffsetMeters float64
}

type Diagnostic struct {
	Code          string
	RouteID       int64
	Direction     int
	StopID        int64
	VisitPosition int // -1 for a direction-level note
	Message       string
}

type Dataset struct {
	stops       []Stop
	routes      []Route
	stopIndexes map[int64]int
	bounds      geo.Bounds
	projection  geo.Projection
}

func (d *Dataset) Stops() []Stop {
	stops := slices.Clone(d.stops)
	for i := range stops {
		stops[i].RouteIDs = slices.Clone(stops[i].RouteIDs)
	}
	return stops
}

func (d *Dataset) Routes() []Route {
	routes := slices.Clone(d.routes)
	for i := range routes {
		routes[i].Directions = slices.Clone(routes[i].Directions)
		for j := range routes[i].Directions {
			direction := &routes[i].Directions[j]
			direction.Stops = slices.Clone(direction.Stops)
		}
	}
	return routes
}

func (d *Dataset) StopPoints() []geo.GeoPoint {
	points := make([]geo.GeoPoint, len(d.stops))
	for i, stop := range d.stops {
		points[i] = stop.Point
	}
	return points
}

func (d *Dataset) StopIndex(id int64) (int, bool) {
	index, ok := d.stopIndexes[id]
	return index, ok
}

func (d *Dataset) Bounds() geo.Bounds         { return d.bounds }
func (d *Dataset) Projection() geo.Projection { return d.projection }

// Load returns a snapshot only after validation and geometry matching succeed.
func Load(routesReader, stopsReader io.Reader) (*Dataset, []Diagnostic, error) {
	rawStops, err := readArray[rawStop]("stops.json", stopsReader)
	if err != nil {
		return nil, nil, err
	}
	rawRoutes, err := readArray[rawRoute]("routes.json", routesReader)
	if err != nil {
		return nil, nil, err
	}
	d := &Dataset{stopIndexes: make(map[int64]int, len(rawStops))}
	routeIDs := make(map[int64]struct{}, len(rawRoutes))
	for _, route := range rawRoutes {
		if route.ID <= 0 {
			return nil, nil, fmt.Errorf("route has missing or invalid ID %d", route.ID)
		}
		if _, exists := routeIDs[route.ID]; exists {
			return nil, nil, fmt.Errorf("duplicate route ID %d", route.ID)
		}
		routeIDs[route.ID] = struct{}{}
	}

	listed := make(map[stopRoute]struct{})
	for _, raw := range rawStops {
		if err := d.addStop(raw, routeIDs, listed); err != nil {
			return nil, nil, fmt.Errorf("stop %d: %w", raw.ID, err)
		}
	}
	rows, err := d.prepareRoutes(rawRoutes, routeIDs, listed)
	if err != nil {
		return nil, nil, err
	}
	d.projection, err = geo.NewProjection(d.bounds.Center())
	if err != nil {
		return nil, nil, fmt.Errorf("dataset bounds: %w", err)
	}
	var notes []Diagnostic
	for _, row := range rows {
		if err := d.matchDirection(row, &notes); err != nil {
			return nil, notes, err
		}
	}
	return d, notes, nil
}

type stopRoute struct {
	stopID, routeID int64
}

func (d *Dataset) addStop(raw rawStop, routes map[int64]struct{}, listed map[stopRoute]struct{}) error {
	if raw.ID <= 0 {
		return fmt.Errorf("missing or invalid ID")
	}
	if _, exists := d.stopIndexes[raw.ID]; exists {
		return fmt.Errorf("duplicate stop ID")
	}
	point, err := raw.Point.geographic()
	if err != nil {
		return err
	}
	name, err := raw.Name.normalized()
	if err != nil {
		return err
	}
	if len(raw.Routes) == 0 {
		return fmt.Errorf("expected at least one route reference")
	}
	for _, id := range raw.Routes {
		if _, exists := routes[id]; !exists {
			return fmt.Errorf("unknown route ID %d", id)
		}
		key := stopRoute{raw.ID, id}
		if _, exists := listed[key]; exists {
			return fmt.Errorf("duplicate reference to route %d", id)
		}
		listed[key] = struct{}{}
	}
	if len(d.stops) == 0 {
		d.bounds = geo.Bounds{Min: point, Max: point}
	}
	d.include(point)
	d.stopIndexes[raw.ID] = len(d.stops)
	d.stops = append(d.stops, Stop{ID: raw.ID, Name: name, Point: point, RouteIDs: raw.Routes})
	return nil
}

func (d *Dataset) include(point geo.GeoPoint) {
	d.bounds.Min.Lat = min(d.bounds.Min.Lat, point.Lat)
	d.bounds.Min.Lon = min(d.bounds.Min.Lon, point.Lon)
	d.bounds.Max.Lat = max(d.bounds.Max.Lat, point.Lat)
	d.bounds.Max.Lon = max(d.bounds.Max.Lon, point.Lon)
}
