package analysis

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
)

type Stage string

const (
	Searching   Stage = "searching"
	Evaluating  Stage = "evaluating"
	Aggregating Stage = "aggregating"
)

type Progress struct {
	Stage       Stage
	Done, Total int
}

func workerCount(requested, tasks int) int {
	cpus := runtime.GOMAXPROCS(0)
	if requested == 0 {
		requested = cpus
	}
	return min(requested, cpus, tasks)
}

// runTasks reports completed blocks in monotone order. Workers read immutable
// input and write disjoint slots. Any failure cancels the pool before it joins.
func runTasks(ctx context.Context, workers, tasks int, stage Stage, report func(Progress), run func(context.Context, int) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if report != nil {
		report(Progress{Stage: stage, Total: tasks})
	}
	workers = workerCount(workers, tasks)
	if workers <= 1 {
		for i := range tasks {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := run(ctx, i); err != nil {
				return err
			}
			if report != nil {
				report(Progress{stage, i + 1, tasks})
			}
		}
		return ctx.Err()
	}
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var next atomic.Int64
	var group sync.WaitGroup
	var once sync.Once
	var failure error
	var progressMu sync.Mutex
	done := 0
	for range workers {
		group.Go(func() {
			for workCtx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= tasks {
					return
				}
				if err := run(workCtx, i); err != nil {
					once.Do(func() {
						failure = err
						cancel()
					})
					return
				}
				if report != nil {
					progressMu.Lock()
					done++
					report(Progress{stage, done, tasks})
					progressMu.Unlock()
				}
			}
		})
	}
	group.Wait()
	if failure != nil {
		return failure
	}
	return ctx.Err()
}

const cellBlockSize = 1024

func blocks(cells int) int {
	return (cells + cellBlockSize - 1) / cellBlockSize
}
