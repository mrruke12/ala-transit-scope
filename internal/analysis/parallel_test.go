package analysis

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrruke12/ala-transit-scope/internal/config"
)

func TestParallelMatchesSerial(t *testing.T) {
	e := fixture(t, config.Defaults())
	req := Request{
		Targets:        []Target{{Point: start, Weight: 1}, {Point: end, Weight: 2}},
		CellSizeMeters: 50, Aggregation: config.WeightedMean, Workers: 1,
	}
	serial, err := e.Analyze(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Workers = 4
	parallel, err := e.Analyze(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if blocks(serial.Grid().Len()) < 2 || serial.Stats() != parallel.Stats() ||
		!reflect.DeepEqual(serial.Aggregate(), parallel.Aggregate()) ||
		!reflect.DeepEqual(serial.perTarget, parallel.perTarget) {
		t.Fatal("serial and parallel calculations differ, or fixture did not span multiple blocks")
	}
}

func TestWorkerPoolCancellationJoinsWorkers(t *testing.T) {
	if runtime.GOMAXPROCS(0) < 2 {
		t.Skip("parallel worker test needs two Go processors")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 12)
	finished := make(chan error, 1)
	var active atomic.Int32
	go func() {
		finished <- runTasks(ctx, 2, 12, Evaluating, nil, func(ctx context.Context, _ int) error {
			active.Add(1)
			defer active.Add(-1)
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	for range 2 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("two workers did not run concurrently")
		}
	}
	if got := active.Load(); got != 2 {
		t.Fatalf("expected exactly two active workers, got %d", got)
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) || active.Load() != 0 || len(started) != 0 {
			t.Fatalf("pool did not stop and join on cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker pool did not stop on cancellation")
	}
}

func TestProgressIsMonotoneWithinEachStage(t *testing.T) {
	e := fixture(t, config.Defaults())
	p, err := e.Prepare(Request{Targets: []Target{{Point: start}, {Point: end}}, CellSizeMeters: 50, Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	last := make(map[Stage]Progress)
	_, err = p.Run(t.Context(), nil, func(progress Progress) {
		if progress.Done < last[progress.Stage].Done || progress.Done > progress.Total {
			t.Errorf("non-monotone progress: %+v after %+v", progress, last[progress.Stage])
		}
		last[progress.Stage] = progress
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []Stage{Searching, Evaluating, Aggregating} {
		if got := last[stage]; got.Total == 0 || got.Done != got.Total {
			t.Fatalf("stage %s did not complete: %+v", stage, got)
		}
	}
}
