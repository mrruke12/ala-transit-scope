package dataset

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
)

const validStops = `[
	{"id":11,"name":{"ru":"A","kk":"A","en":"A"},"point":[43,76],"routes":[7]},
	{"id":12,"name":{"ru":"B","kk":"B","en":"B"},"point":[43,76.01],"routes":[7]}
]`

const validRoutes = `[{
	"id":7,"name":{"ru":"7","kk":"7","en":"7"},"typeId":0,
	"directions":[{"ladId":5,"index":0,"line":[[43,76],[43,76.01]],"distance":813,
	"stops":[
		{"stopId":11,"latitude":43,"longitude":76,"distance":0,"offsetDistance":0},
		{"stopId":12,"latitude":43,"longitude":76.01,"distance":813,"lineIndex":1,"offsetDistance":0}
	]}]
}]`

func TestLoad(t *testing.T) {
	d, notes, err := Load(strings.NewReader(validRoutes), strings.NewReader(validStops))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].Code != "missing_line_index" || notes[0].VisitPosition != 0 || notes[0].StopID != 11 {
		t.Fatalf("unexpected diagnostic: %+v", notes)
	}
	routes, stops := d.Routes(), d.Stops()
	dir := routes[0].Directions[0]
	if dir.Stops[0].LinePosition.Meters != 0 || dir.Stops[1].LinePosition.Meters != dir.Line.Length() {
		t.Fatalf("wrong terminal positions: %+v", dir.Stops)
	}
	if index, ok := d.StopIndex(12); !ok || index != 1 {
		t.Fatalf("stop lookup = %d, %v", index, ok)
	}
	stops[0].RouteIDs[0] = -1
	routes[0].Directions[0].Stops[0].StopIndex = -1
	if d.Stops()[0].RouteIDs[0] != 7 || d.Routes()[0].Directions[0].Stops[0].StopIndex != 0 {
		t.Fatal("accessor allowed changes to the dataset")
	}
}

func TestLoadRejectsInvalidData(t *testing.T) {
	cases := []struct {
		name, routes, stops, want string
	}{
		{"malformed JSON", "[{}", validStops, "routes.json"},
		{"trailing JSON", validRoutes + " []", validStops, "unexpected data"},
		{"empty array", validRoutes, "[]", "at least one record"},
		{"null record", validRoutes, "[null]", "stops.json[0]"},
		{"duplicate stop", validRoutes, strings.Replace(validStops, `"id":12`, `"id":11`, 1), "stop 11: duplicate stop ID"},
		{"unknown route", validRoutes, strings.Replace(validStops, `"routes":[7]`, `"routes":[8]`, 1), "stop 11: unknown route ID 8"},
		{"unknown stop", strings.Replace(validRoutes, `"stopId":12`, `"stopId":13`, 1), validStops, "route 7 direction 0: visit 1: unknown stop 13"},
		{"unvisited stop", strings.Replace(validRoutes, `"stopId":12`, `"stopId":11`, 1), validStops, "stop 12: no visit in listed route 7"},
		{"bad coordinate pair", validRoutes, strings.Replace(validStops, "[43,76]", "[null,76]", 1), "stop 11: expected exactly two"},
		{"out of range latitude", validRoutes, strings.Replace(validStops, "[43,76]", "[91,76]", 1), "stop 11: coordinates outside"},
		{"missing type", strings.Replace(validRoutes, `"typeId":0,`, "", 1), validStops, "route 7: missing or unknown typeId"},
		{"missing index", strings.Replace(validRoutes, `"index":0,`, "", 1), validStops, "route 7 directions[0]"},
		{"missing distance", strings.Replace(validRoutes, `"distance":0,`, "", 1), validStops, "direction 0 visit 0 stop 11"},
		{"no match", strings.Replace(validRoutes, `"latitude":43,`, `"latitude":44,`, 1), validStops, "direction 0 stop 11: stop 0 has no match"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, _, err := Load(strings.NewReader(tc.routes), strings.NewReader(tc.stops))
			if d != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("dataset = %v, error = %v, want %q", d, err, tc.want)
			}
		})
	}
}

func TestRealSnapshot(t *testing.T) {
	routes, routesErr := os.Open("../../routes.json")
	stops, stopsErr := os.Open("../../stops.json")
	if routes != nil {
		defer routes.Close()
	}
	if stops != nil {
		defer stops.Close()
	}
	if errors.Is(routesErr, os.ErrNotExist) && errors.Is(stopsErr, os.ErrNotExist) {
		t.Skip("local transport JSON files are absent")
	}
	if routesErr != nil || stopsErr != nil {
		t.Fatalf("open local snapshot: %v, %v", routesErr, stopsErr)
	}
	d, notes, err := Load(routes, stops)
	if err != nil {
		t.Fatal(err)
	}
	// The checksums identify the audited version. Updated snapshots still
	// exercise validation, geometry ordering and the index comparison.
	audited := hasHash(t, "../../routes.json", "4d0023dee0f994c2003200607d8a9dde6a684e5556de215ccc8f9f0c9add2b72") &&
		hasHash(t, "../../stops.json", "2d47ecea7ab74596e13547fb2b383ce4891496c57d03d2d5eaad4c9ecfa34a6c")
	points := d.StopPoints()
	network := d.Routes()
	var directions, visits, rings int
	for _, route := range network {
		for _, dir := range route.Directions {
			directions++
			visits += len(dir.Stops)
			start, end := dir.Stops[0], dir.Stops[len(dir.Stops)-1]
			if start.StopIndex == end.StopIndex {
				rings++
				if audited && (start.LinePosition.Meters > 50 || dir.Line.Length()-end.LinePosition.Meters > 50) {
					t.Fatalf("route %d direction %d has misplaced loop visits", route.ID, dir.Index)
				}
			}
			for i, visit := range dir.Stops {
				if visit.OffsetMeters > matchLimitMeters || i > 0 && visit.LinePosition.Meters < dir.Stops[i-1].LinePosition.Meters {
					t.Fatalf("route %d direction %d visit %d: %+v", route.ID, dir.Index, i, visit)
				}
				if audited && route.ID == 50275 && dir.Index == 0 && visit.OffsetMeters > 16 {
					t.Fatalf("route 120 visit %d: %+v", i, visit)
				}
			}
		}
	}
	t.Logf("loaded %d routes, %d directions, %d stops, %d visits and %d loop directions (%d diagnostics)",
		len(network), directions, len(points), visits, rings, len(notes))
	if audited {
		if len(network) != 225 || directions != 440 || len(points) != 4075 || visits != 18449 || rings != 10 {
			t.Fatal("audited snapshot counts changed")
		}
		var missing, excessOffset, largeGap int
		for _, note := range notes {
			switch note.Code {
			case "missing_line_index":
				missing++
			case "offset_exceeds_segment":
				excessOffset++
			case "line_index_gap":
				largeGap++
			}
		}
		if missing != 7 || excessOffset != 18 || largeGap != 40 {
			t.Fatalf("diagnostics: missing index %d, excess offset %d, gap over 25 m %d", missing, excessOffset, largeGap)
		}
	}
	verifySearch(t, d, points, audited)
}

func verifySearch(t *testing.T, d *Dataset, points []geo.GeoPoint, audited bool) {
	t.Helper()
	index, err := spatial.Build(d.Projection(), points)
	if err != nil {
		t.Fatal(err)
	}
	directed := 0
	for i, center := range points {
		radii := []float64{500}
		if i%101 == 0 {
			radii = append(radii, 0, 1000)
		}
		for _, radius := range radii {
			got, err := index.WithinRadius(center, radius)
			if err != nil {
				t.Fatal(err)
			}
			var want []spatial.StopDistance
			for j, point := range points {
				if meters := geo.Distance(center, point); meters <= radius {
					want = append(want, spatial.StopDistance{StopIndex: j, Meters: meters})
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("stop %d, radius %g m: index found %v, brute force found %v", i, radius, got, want)
			}
			if radius == 500 {
				directed += len(got) - 1
			}
		}
	}
	if audited && directed != 2*12493 {
		t.Fatalf("audited transfer pairs: %d directed, want %d", directed, 2*12493)
	}
	if directed%2 != 0 {
		t.Fatalf("radius search yielded asymmetric pairs: %d directed", directed)
	}
}

func hasHash(t *testing.T, path, want string) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == want
}
