package desktop

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDatasetSidecarsMustBeTogether(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "routes.json"), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadDataset(dir); err == nil {
		t.Fatal("accepted a dataset with a missing stops.json")
	}
}

func TestBridgeRealAnalysis(t *testing.T) {
	if os.Getenv("ALMATY_OSM_INTEGRATION") != "1" {
		t.Skip("set ALMATY_OSM_INTEGRATION=1 for the real OSM desktop bridge test")
	}
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if external := os.Getenv("ALMATY_OSM_DATA_DIR"); external != "" {
		dir = external
	}
	_, routesErr := os.Stat(filepath.Join(dir, "routes.json"))
	_, stopsErr := os.Stat(filepath.Join(dir, "stops.json"))
	if os.IsNotExist(routesErr) && os.IsNotExist(stopsErr) {
		t.Skip("local transport JSON files are absent")
	}
	if routesErr != nil || stopsErr != nil {
		t.Fatalf("stat real snapshot: %v, %v", routesErr, stopsErr)
	}

	type event struct {
		name  string
		value any
	}
	events := make(chan event, 64)
	session := NewSession(dir, func(_ context.Context, name string, value any) {
		events <- event{name, value}
	})
	session.Startup(t.Context())
	session.DOMReady(t.Context())
	defer session.Shutdown(context.Background())
	api := session.API

	waitEvent := func(name, id string) any {
		t.Helper()
		timeout := time.NewTimer(90 * time.Second)
		defer timeout.Stop()
		for {
			select {
			case e := <-events:
				if e.name == name && (id == "" || e.value.(JobStatus).ID == id) {
					return e.value
				}
			case <-timeout.C:
				t.Fatalf("missing %s event for %s; metadata %+v", name, id, api.GetMetadata())
			}
		}
	}
	waitEvent("engine.ready", "")
	meta := api.GetMetadata()
	if meta.State != "ready" || meta.Stops == 0 || meta.Routes == 0 || meta.Coverage == nil {
		t.Fatalf("incomplete metadata: %+v", meta)
	}
	cfg, err := api.GetConfig()
	if err != nil || cfg.Revision == "" || cfg.Settings.WalkKMH <= 0 {
		t.Fatalf("configuration: %+v, %v", cfg, err)
	}
	goal := Point{Lat: 43.251, Lon: 76.945}
	id, err := api.StartAnalysis(AnalysisRequest{
		Targets:      []Target{{ID: "office", Name: "Office", Point: goal, Weight: 1}},
		Area:         &Bounds{Min: Point{43.245, 76.938}, Max: Point{43.256, 76.951}},
		ViewRevision: "view-5", Workers: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitEvent("analysis.completed", id)
	result, err := api.GetAnalysisResult(id)
	if err != nil || result.Status.State != "completed" || result.Grid == nil ||
		result.Request.Targets[0].ID != "office" || result.Request.ViewRevision != "view-5" ||
		result.Settings != cfg.Settings {
		t.Fatalf("result: %+v, %v", result, err)
	}
	all := result.Grid.Width * result.Grid.Height
	page, err := api.GetAnalysisLayer(LayerRequest{
		AnalysisID: id, TargetIndex: -1, Scenario: "optimistic", Offset: all - 1, Count: 512,
	})
	if err != nil || page.Offset != all-1 || page.Total != all || len(page.Seconds) != 1 || len(page.Reachable) != 1 {
		t.Fatalf("last page: %+v, %v", page, err)
	}
	if math.IsNaN(page.Seconds[0]) || math.IsInf(page.Seconds[0], 0) {
		t.Fatal("non-finite page value")
	}
	if _, err := json.Marshal(page); err != nil {
		t.Fatal(err)
	}
	if _, err := api.GetAnalysisLayer(LayerRequest{AnalysisID: id, TargetIndex: 10, Scenario: "optimistic"}); err == nil {
		t.Fatal("accepted an unknown target")
	}
	trips, err := api.GetRoutes(RoutesRequest{AnalysisID: id, Origin: Point{43.232, 76.855}})
	if err != nil || len(trips) != 1 || !trips[0].Optimistic.Reachable || !trips[0].Pessimistic.Reachable {
		t.Fatalf("routes: %+v, %v", trips, err)
	}
	if _, err := json.Marshal(trips); err != nil {
		t.Fatal(err)
	}
	if err := api.ReleaseAnalysis(id); err != nil {
		t.Fatal(err)
	}
	if _, err := api.GetAnalysisStatus(id); err == nil {
		t.Fatal("released job still accessible")
	}

	cancelled, err := api.StartAnalysis(AnalysisRequest{
		Targets: []Target{{Point: goal, Weight: 1}}, CellSizeMeters: 100, Workers: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := api.CancelAnalysis(cancelled); err != nil {
		t.Fatal(err)
	}
	waitEvent("analysis.cancelled", cancelled)
	session.Shutdown(context.Background())
	if _, err := api.StartAnalysis(AnalysisRequest{Targets: []Target{{Point: goal}}}); err == nil {
		t.Fatal("accepted requests after shutdown")
	}
}

func TestMissingWalkingArtifactFailsExplicitly(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"routes.json", "stops.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("[]"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := loadWalking(t.Context(), dir); err == nil {
		t.Fatal("missing walking artifact silently accepted")
	}
}

func TestBridgeBuildingGoalAccessibility(t *testing.T) {
	if os.Getenv("ALMATY_OSM_INTEGRATION") != "1" {
		t.Skip("set ALMATY_OSM_INTEGRATION=1")
	}
	dir := os.Getenv("ALMATY_OSM_DATA_DIR")
	if dir == "" {
		var err error
		dir, err = filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
	}
	session := NewSession(dir, nil)
	session.Startup(t.Context())
	defer session.Shutdown(context.Background())
	api := session.API
	timeout := time.NewTimer(time.Minute)
	defer timeout.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for api.GetMetadata().State != "ready" {
		if m := api.GetMetadata(); m.State == "failed" {
			t.Fatal(m.Error)
		}
		select {
		case <-timeout.C:
			t.Fatal("desktop startup timeout")
		case <-ticker.C:
		}
	}
	goal := Point{Lat: 43.22, Lon: 76.87}
	id, err := api.StartAnalysis(AnalysisRequest{Targets: []Target{{ID: "building", Point: goal, Weight: 1}}, Area: &Bounds{Min: Point{Lat: 43.219, Lon: 76.866}, Max: Point{Lat: 43.225, Lon: 76.877}}, Workers: 2, CellSizeMeters: 150})
	if err != nil {
		t.Fatal(err)
	}
	for {
		status, err := api.GetAnalysisStatus(id)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == "failed" {
			t.Fatal(status.Error)
		}
		if status.State == "completed" {
			break
		}
		select {
		case <-timeout.C:
			t.Fatal("analysis timeout")
		case <-ticker.C:
		}
	}
	result, err := api.GetAnalysisResult(id)
	if err != nil {
		t.Fatal(err)
	}
	page, err := api.GetAnalysisLayer(LayerRequest{AnalysisID: id, TargetIndex: -1, Scenario: "optimistic", Count: 32768})
	if err != nil {
		t.Fatal(err)
	}
	reachable, first := 0, -1
	for j, ok := range page.Reachable {
		if ok {
			reachable++
			if first < 0 {
				first = j
			}
		}
	}
	if reachable == 0 || !result.AggregateScale.Available {
		t.Fatal("building target produced a completely unreachable heatmap")
	}
	g := result.Grid
	origin := Point{Lat: g.ProjectionOrigin.Lat + (g.OriginY+(float64(first/g.Width)+.5)*g.StepMeters)/g.MetersPerLatDegree, Lon: g.ProjectionOrigin.Lon + (g.OriginX+(float64(first%g.Width)+.5)*g.StepMeters)/g.MetersPerLonDegree}
	routes, err := api.GetRoutes(RoutesRequest{AnalysisID: id, Origin: origin})
	if err != nil || len(routes) != 1 || !routes[0].Optimistic.Reachable || !routes[0].Pessimistic.Reachable {
		t.Fatalf("reachable cell has no restored route: %+v %v", routes, err)
	}
	if math.Abs(routes[0].Optimistic.TotalSeconds-page.Seconds[first]) > 1e-4 {
		t.Fatal("map and restored route costs diverged")
	}
	t.Logf("building goal %+v: %d/%d reachable cells; first cell trip %.3fs", goal, reachable, page.Total, page.Seconds[first])
	if output := os.Getenv("ALMATY_REGRESSION_REPORT"); output != "" {
		report, _ := json.MarshalIndent(struct {
			Goal             Point
			Reachable, Cells int
			FirstCellSeconds float64
		}{goal, reachable, page.Total, page.Seconds[first]}, "", "  ")
		if err := os.WriteFile(output, append(report, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
