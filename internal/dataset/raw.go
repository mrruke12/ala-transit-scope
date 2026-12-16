package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

type rawPoint []*float64

func (p rawPoint) geographic() (geo.GeoPoint, error) {
	if len(p) != 2 || p[0] == nil || p[1] == nil {
		return geo.GeoPoint{}, errors.New("expected exactly two numeric coordinates [latitude, longitude]")
	}
	point := geo.GeoPoint{Lat: *p[0], Lon: *p[1]}
	if !point.Valid() {
		return geo.GeoPoint{}, errors.New("coordinates outside geographic limits")
	}
	return point, nil
}

type rawName struct {
	RU *string `json:"ru"`
	KK *string `json:"kk"`
	EN *string `json:"en"`
}

func (n rawName) normalized() (Name, error) {
	if n.RU == nil || n.KK == nil || n.EN == nil {
		return Name{}, errors.New("name requires ru, kk and en strings")
	}
	return Name{RU: *n.RU, KK: *n.KK, EN: *n.EN}, nil
}

type rawStop struct {
	ID     int64    `json:"id"`
	Name   rawName  `json:"name"`
	Point  rawPoint `json:"point"`
	Routes []int64  `json:"routes"`
}

type rawRoute struct {
	ID          int64          `json:"id"`
	TypeID      *RouteType     `json:"typeId"`
	Name        rawName        `json:"name"`
	MainRouteID *int64         `json:"mainRouteId"`
	Directions  []rawDirection `json:"directions"`
}

type rawDirection struct {
	Index    *int       `json:"index"`
	LadID    int64      `json:"ladId"`
	Line     []rawPoint `json:"line"`
	Distance *float64   `json:"distance"`
	Stops    []rawVisit `json:"stops"`
}

type rawVisit struct {
	StopID         int64    `json:"stopId"`
	LineIndex      *int     `json:"lineIndex"`
	OffsetDistance *float64 `json:"offsetDistance"`
	Distance       *float64 `json:"distance"`
	Latitude       *float64 `json:"latitude"`
	Longitude      *float64 `json:"longitude"`
}

func readArray[T any](source string, reader io.Reader) ([]T, error) {
	if reader == nil {
		return nil, fmt.Errorf("%s: missing reader", source)
	}
	decoder := json.NewDecoder(reader)
	start, err := decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	if start != json.Delim('[') {
		return nil, fmt.Errorf("%s: expected a JSON array", source)
	}
	var values []T
	for decoder.More() {
		var value *T
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", source, len(values), err)
		}
		if value == nil {
			return nil, fmt.Errorf("%s[%d]: expected an object", source, len(values))
		}
		values = append(values, *value)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("%s: closing array: %w", source, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("%s: %w", source, err)
		}
		return nil, fmt.Errorf("%s: unexpected data after array", source)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("%s: expected at least one record", source)
	}
	return values, nil
}
