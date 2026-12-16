package application

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mrruke12/ala-transit-scope/internal/analysis"
	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

const testRoutes = `[{"id":1,"typeId":0,"name":{"ru":"1","kk":"1","en":"1"},"directions":[
	{"index":0,"ladId":1,"distance":3250,"line":[[43.25,76.9],[43.25,76.94]],"stops":[
		{"stopId":1,"latitude":43.25,"longitude":76.9,"distance":0,"offsetDistance":0},
		{"stopId":2,"latitude":43.25,"longitude":76.94,"distance":3250,"offsetDistance":0}]}]}]`
const testStops = `[
	{"id":1,"name":{"ru":"A","kk":"A","en":"A"},"point":[43.25,76.9],"routes":[1]},
	{"id":2,"name":{"ru":"B","kk":"B","en":"B"},"point":[43.25,76.94],"routes":[1]}]`

var testStart = geo.GeoPoint{Lat: 43.25, Lon: 76.9}
var testEnd = geo.GeoPoint{Lat: 43.25, Lon: 76.94}

func testService(t *testing.T, settings config.UserConfig, limits Limits) *Service {
	t.Helper()
	d, _, err := dataset.Load(strings.NewReader(testRoutes), strings.NewReader(testStops))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(d, settings, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Close(ctx); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	return s
}

func await(t *testing.T, s *Service, id ID) Status {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	status, err := s.Wait(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func completed(t *testing.T, s *Service, request analysis.Request) (ID, *analysis.Result) {
	t.Helper()
	id, err := s.Start(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	status := await(t, s, id)
	if status.State != Completed || status.Stale || status.Fraction != 1 || status.FinishedAt.IsZero() {
		t.Fatalf("bad terminal status: %+v", status)
	}
	result, err := s.Result(id)
	if err != nil {
		t.Fatal(err)
	}
	return id, result
}

func TestServiceCacheInvalidation(t *testing.T) {
	s := testService(t, config.Defaults(), DefaultLimits())
	req := analysis.Request{Targets: []analysis.Target{{Point: testStart, Weight: 1}, {Point: testEnd, Weight: 2}}}

	check := func(want analysis.RunStats) {
		t.Helper()
		id, r := completed(t, s, req)
		if r.Stats() != want {
			t.Fatalf("cache stats: %+v, want %+v", r.Stats(), want)
		}
		trips, err := s.Routes(t.Context(), id, testStart)
		if err != nil || len(trips) != len(req.Targets) || !trips[0].Optimistic.Reachable {
			t.Fatalf("saved cached routes are unusable: %+v, %v", trips, err)
		}
	}
	check(analysis.RunStats{Searches: 4})
	network := s.topology
	check(analysis.RunStats{ReusedTables: 4, ReusedGrid: true, ReusedAggregate: true})
	req.Aggregation = config.WeightedMean
	check(analysis.RunStats{ReusedTables: 4, ReusedGrid: true})
	req.Targets[0].Weight = 3
	check(analysis.RunStats{ReusedTables: 4, ReusedGrid: true})
	req.CellSizeMeters = 120
	check(analysis.RunStats{ReusedTables: 4})
	area := geo.Bounds{Min: geo.GeoPoint{Lat: 43.249, Lon: 76.899}, Max: geo.GeoPoint{Lat: 43.251, Lon: 76.920}}
	req.Area = &area
	check(analysis.RunStats{ReusedTables: 4})
	req.Targets[0].Point.Lat += 0.0001
	check(analysis.RunStats{Searches: 2, ReusedTables: 2})
	settings, _ := s.Config()
	settings.Workers = 1
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	check(analysis.RunStats{ReusedTables: 4, ReusedGrid: true, ReusedAggregate: true})
	settings.MaxWaitMinutes++
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	check(analysis.RunStats{Searches: 2, ReusedTables: 2})
	settings.BusKMH++
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	check(analysis.RunStats{Searches: 4})
	if s.topology != network {
		t.Fatal("weight/config changes rebuilt topology")
	}
	settings.TransferRadiusMeters++
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	check(analysis.RunStats{Searches: 4})
	if s.topology == network {
		t.Fatal("changed transfer radius must rebuild topology")
	}
}

func TestNoCacheAndEviction(t *testing.T) {
	limits := DefaultLimits()
	limits.CacheBytes = 0
	limits.MaxResults = 1
	s := testService(t, config.Defaults(), limits)
	req := analysis.Request{Targets: []analysis.Target{{Point: testEnd}}}
	first, result := completed(t, s, req)
	second, newer := completed(t, s, req)
	if result.Stats().Searches != 2 || newer.Stats().Searches != 2 || !reflect.DeepEqual(result.Aggregate(), newer.Aggregate()) {
		t.Fatal("disabled cache changed repeat results or retained tables")
	}
	if _, err := s.Result(first); !errors.Is(err, ErrUnknown) {
		t.Fatalf("old job should be evicted: %v", err)
	}
	if err := s.Release(second); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Status(second); !errors.Is(err, ErrUnknown) {
		t.Fatalf("released job still listed: %v", err)
	}
}

func TestCancellationSnapshotAndRevision(t *testing.T) {
	settings := config.Defaults()
	settings.Workers = 1
	s := testService(t, settings, DefaultLimits())
	req := analysis.Request{Targets: []analysis.Target{{Point: testEnd}}, CellSizeMeters: 10}
	id, err := s.Start(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(t.Context(), req); !errors.Is(err, ErrBusy) {
		t.Fatalf("second active request: %v", err)
	}
	if err := s.Cancel(id); err != nil {
		t.Fatal(err)
	}
	if status := await(t, s, id); status.State != Cancelled {
		t.Fatalf("unexpected canceled job status: %+v", status)
	}
	if _, err := s.Result(id); !errors.Is(err, ErrNoResult) {
		t.Fatalf("canceled job exposed result: %v", err)
	}

	req.CellSizeMeters = 150
	second, result := completed(t, s, req)
	req.Targets[0].Point = testStart
	if result.Targets()[0].Point != testEnd {
		t.Fatal("result targets unexpectedly changed")
	}
	settings.MinWaitMinutes++
	if _, err := s.UpdateConfig(settings); err != nil {
		t.Fatal(err)
	}
	if status, err := s.Status(second); err != nil || !status.Stale {
		t.Fatalf("old result must disclose stale revision: %+v %v", status, err)
	}
	req.CellSizeMeters = 10
	if _, err := s.Start(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	drained := s.active == nil && s.routeReaders == 0 && s.snapshot == nil && s.topology == nil && len(s.jobs) == 0
	s.mu.Unlock()
	if !drained {
		t.Fatal("close did not drain work and release owned results")
	}
	if _, err := s.Routes(t.Context(), second, testStart); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed service accepted route restoration: %v", err)
	}
	if _, err := s.Start(t.Context(), req); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed service accepted a new request: %v", err)
	}
}

func TestResourceLimits(t *testing.T) {
	cases := []struct {
		name    string
		change  func(*Limits)
		request analysis.Request
	}{
		{"area", func(l *Limits) { l.MaxAreaSquareMeters = 100 }, analysis.Request{}},
		{"edges", func(l *Limits) { l.MaxGraphEdges = 1 }, analysis.Request{}},
		{"memory", func(l *Limits) { l.MemoryBytes = 1 << 20; l.CacheBytes = 0 },
			analysis.Request{CellSizeMeters: 10}},
		{"cells", func(l *Limits) {}, analysis.Request{MaxCells: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			limits := DefaultLimits()
			tc.change(&limits)
			s := testService(t, config.Defaults(), limits)
			req := tc.request
			req.Targets = []analysis.Target{{Point: testEnd}}
			id, err := s.Start(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if status := await(t, s, id); status.State != Failed || status.Error == "" {
				t.Fatalf("limit violation did not fail: %+v", status)
			}
			if _, err := s.Result(id); !errors.Is(err, ErrNoResult) {
				t.Fatalf("resource failure exposed result: %v", err)
			}
		})
	}
}
