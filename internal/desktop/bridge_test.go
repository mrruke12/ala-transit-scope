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
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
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
		timeout := time.NewTimer(10 * time.Second)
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
