package geo

import (
	"errors"
	"math"
	"slices"
	"testing"
)

func TestDistance(t *testing.T) {
	cases := []struct {
		name string
		a, b GeoPoint
		want float64
	}{
		{"identical", GeoPoint{43.25, 76.95}, GeoPoint{43.25, 76.95}, 0},
		{"one degree at equator", GeoPoint{0, 0}, GeoPoint{0, 1}, 111195.0802335},
		{"one degree across antimeridian", GeoPoint{0, 179.5}, GeoPoint{0, -179.5}, 111195.0802335},
		{"antipodal", GeoPoint{0, 0}, GeoPoint{0, 180}, math.Pi * earthRadius},
		{"same pole", GeoPoint{90, 0}, GeoPoint{90, 123}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Distance(tc.a, tc.b); math.Abs(got-tc.want) > 1e-6 {
				t.Fatalf("distance = %.9f m, want %.9f m", got, tc.want)
			}
			if Distance(tc.a, tc.b) != Distance(tc.b, tc.a) {
				t.Fatal("distance is asymmetric")
			}
		})
	}
}

func TestProjectionRoundTrip(t *testing.T) {
	origin := GeoPoint{43.25, 76.95}
	p := testProjection(t, origin)
	point := GeoPoint{43.2, 76.8}
	xy := p.Project(point)
	if xy.X >= 0 || xy.Y >= 0 || p.Project(origin) != (XY{}) {
		t.Fatalf("wrong local coordinates: %+v", xy)
	}
	if got := p.Unproject(xy); Distance(got, point) > 1e-6 {
		t.Fatalf("inverse = %+v, want %+v", got, point)
	}
	for _, invalid := range []GeoPoint{{90, 0}, {0, 181}, {math.NaN(), 0}} {
		if _, err := NewProjection(invalid); err == nil {
			t.Fatalf("accepted origin %+v", invalid)
		}
	}
}

func TestLineSlice(t *testing.T) {
	points := []GeoPoint{{0, 0}, {0, .01}, {0, .01}, {.01, .01}}
	line := testLine(t, points)
	projection := testProjection(t, points[0])
	start, _, _ := line.ProjectOnSegment(projection, GeoPoint{0, .005}, 0)
	end, _, _ := line.ProjectOnSegment(projection, GeoPoint{.005, .01}, 2)
	if length := end.Meters - start.Meters; math.Abs(length-1111.950802335) > 1e-6 {
		t.Fatalf("sliced length = %.9f", length)
	}
	got, err := line.Slice(start, end)
	want := []GeoPoint{{0, .005}, {0, .01}, {.005, .01}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("slice = %v, %v, want %v", got, err, want)
	}
	stationary, err := line.Slice(start, start)
	if err != nil || !slices.Equal(stationary, want[:1]) {
		t.Fatalf("stationary slice = %v, %v", stationary, err)
	}
	if _, err := line.Slice(end, start); err == nil {
		t.Fatal("accepted reversed slice")
	}
	end.Meters = math.NaN()
	if _, err := line.Slice(start, end); err == nil {
		t.Fatal("accepted inconsistent position")
	}
	if _, err := NewLine([]GeoPoint{{0, 0}, {0, 0}}); err == nil {
		t.Fatal("accepted zero-length line")
	}
}

func TestLocateStopsUsesRouteOrder(t *testing.T) {
	line := testLine(t, []GeoPoint{{0, 0}, {0, .02}, {.0002, .02}, {.0002, 0}})
	p := testProjection(t, GeoPoint{})
	stops := []GeoPoint{{0, 0}, {.0002, .01}, {0, .015}, {.0002, 0}}
	got, err := line.LocateStops(p, stops, 50, false)
	if err != nil {
		t.Fatal(err)
	}
	// The second stop is on the last segment, but reaching the third stop
	// first on that segment is impossible. One of them must snap elsewhere.
	if got[1].Position.Segment != 0 || got[2].Position.Segment != 0 || got[1].Offset < 20 {
		t.Fatalf("bad ordered match: %+v", got)
	}
	if _, err := line.LocateStops(p, stops, 10, false); err == nil {
		t.Fatal("accepted an impossible ordered match")
	} else {
		var failed *LocateError
		if !errors.As(err, &failed) || failed.StopPosition != 2 {
			t.Fatalf("expected error on stop 2, got %v", err)
		}
	}
}

func TestLocateStopsKeepsLoopEnds(t *testing.T) {
	start := GeoPoint{0, 0}
	pivot := GeoPoint{0, .0001}
	line := testLine(t, []GeoPoint{start, pivot, {.0001, .0001}, start})
	got, err := line.LocateStops(testProjection(t, start), []GeoPoint{start, pivot, start}, 50, true)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Position.Meters != 0 || got[2].Position.Meters != line.Length() {
		t.Fatalf("loop terminals collapsed: %+v", got)
	}
}

func testProjection(t *testing.T, origin GeoPoint) Projection {
	t.Helper()
	projection, err := NewProjection(origin)
	if err != nil {
		t.Fatal(err)
	}
	return projection
}

func testLine(t *testing.T, points []GeoPoint) Line {
	t.Helper()
	line, err := NewLine(points)
	if err != nil {
		t.Fatal(err)
	}
	return line
}
