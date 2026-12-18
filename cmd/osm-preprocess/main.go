package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
	"os"
	"os/signal"
	"runtime"
	"time"
)

func main() {
	input := flag.String("input", "kazakhstan.osm.pbf", "source PBF")
	output := flag.String("output", "almaty.walk.bin", "output graph")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	start := time.Now()
	// Audited transit coverage plus ten kilometers, rounded outwards.
	bounds := geo.Bounds{Min: geo.GeoPoint{Lat: 42.99, Lon: 76.15}, Max: geo.GeoPoint{Lat: 43.96, Lon: 77.65}}
	n, err := walking.Preprocess(ctx, *input, bounds)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err = walking.Save(*output, n); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	report := n.Report
	edges := len(n.Edges)
	n = nil
	runtime.GC()
	loaded, err := walking.Load(*output)
	if err != nil || len(loaded.Edges) != edges {
		fmt.Fprintln(os.Stderr, "roundtrip validation failed", err)
		os.Exit(1)
	}
	runtime.GC()
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	runtime.KeepAlive(loaded)
	json.NewEncoder(os.Stdout).Encode(struct {
		Report               walking.Report
		Elapsed              string
		TotalAllocated, Heap uint64
	}{report, time.Since(start).String(), memory.TotalAlloc, memory.HeapAlloc})
}
