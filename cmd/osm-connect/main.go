// Command osm-connect validates offline stop attachments and the combined graph.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"time"

	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
	"github.com/mrruke12/ala-transit-scope/internal/walking"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	network := flag.String("network", "almaty.walk.bin", "preprocessed walking graph")
	routes := flag.String("routes", "routes.json", "transit routes")
	stops := flag.String("stops", "stops.json", "transit stops")
	radius := flag.Float64("snap-radius", 50, "maximum connector length in meters (0..1000)")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	start := time.Now()
	n, err := walking.Load(*network)
	if err != nil {
		return err
	}
	index, err := walking.NewIndex(ctx, n)
	if err != nil {
		return err
	}
	indexReady := time.Since(start)
	rf, err := os.Open(*routes)
	if err != nil {
		return err
	}
	defer rf.Close()
	sf, err := os.Open(*stops)
	if err != nil {
		return err
	}
	defer sf.Close()
	d, _, err := dataset.Load(rf, sf)
	if err != nil {
		return err
	}
	si, err := spatial.Build(d.Projection(), d.StopPoints())
	if err != nil {
		return err
	}
	base, err := graph.BuildContext(ctx, d, si, 0, 0)
	if err != nil {
		return err
	}
	combined, err := base.WithWalkingNetwork(ctx, index, *radius)
	if err != nil {
		return err
	}
	type missed struct {
		StopID int64
		Reason string
	}
	report := struct {
		SourceSHA                                                                                  string
		EdgesByKind                                                                                [4]int
		Radius                                                                                     float64
		Segments, Nodes, Edges, Stops, Attached, Unattached, IncompleteObstacleAreas, BlockedNodes int
		LoadAndIndex, Total                                                                        string
		Missing                                                                                    []missed
	}{SourceSHA: fmt.Sprintf("%x", n.SourceSHA), Radius: *radius, Segments: index.SegmentCount(), Nodes: combined.NodeCount(), Edges: combined.EdgeCount(), Stops: combined.StopCount(), IncompleteObstacleAreas: len(n.UnsafeAreas), BlockedNodes: len(n.Barriers), LoadAndIndex: indexReady.String(), Total: time.Since(start).String()}
	for j := 0; j < combined.EdgeCount(); j++ {
		e, _ := combined.Edge(graph.EdgeID(j))
		if int(e.From) >= combined.NodeCount() || int(e.To) >= combined.NodeCount() || e.Meters < 0 || math.IsNaN(e.Meters) || math.IsInf(e.Meters, 0) {
			return fmt.Errorf("invalid combined edge %d", j)
		}
		report.EdgesByKind[e.Kind]++
	}
	for _, v := range combined.StopAttachments() {
		if v.Attached {
			report.Attached++
		} else {
			report.Unattached++
			s, _ := combined.StopNode(v.Stop)
			report.Missing = append(report.Missing, missed{s.StopID, v.Reason})
		}
	}
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	return e.Encode(report)
}
