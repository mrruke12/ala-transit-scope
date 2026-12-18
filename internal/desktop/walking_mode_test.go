package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSimpleModeStartsAndAnalyzesWithoutWalkingArtifact(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"stops.json":  `[{"id":1,"name":{"ru":"A","kk":"A","en":"A"},"point":[43.25,76.9],"routes":[1]},{"id":2,"name":{"ru":"B","kk":"B","en":"B"},"point":[43.25,76.94],"routes":[1]}]`,
		"routes.json": `[{"id":1,"typeId":0,"name":{"ru":"1","kk":"1","en":"1"},"directions":[{"index":0,"ladId":1,"distance":3250,"line":[[43.25,76.9],[43.25,76.94]],"stops":[{"stopId":1,"latitude":43.25,"longitude":76.9,"distance":0,"offsetDistance":0},{"stopId":2,"latitude":43.25,"longitude":76.94,"distance":3250,"offsetDistance":0}]}]}]`,
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	session := NewSession(dir, nil)
	session.Startup(t.Context())
	defer session.Shutdown(context.Background())
	api := session.API
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for api.GetMetadata().State != "ready" {
		if meta := api.GetMetadata(); meta.State == "failed" {
			t.Fatal("startup loaded missing OSM", meta.Error)
		}
		select {
		case <-timeout.C:
			t.Fatal("startup timeout")
		case <-tick.C:
		}
	}
	cfg, err := api.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.SimplifiedWalking {
		t.Fatal("default must remain detailed")
	}
	cfg.Settings.SimplifiedWalking = true
	if _, err := api.UpdateConfig(cfg.Settings); err != nil {
		t.Fatal(err)
	}
	request := AnalysisRequest{Targets: []Target{{Point: Point{Lat: 43.25, Lon: 76.94}, Weight: 1}}, CellSizeMeters: 500, Workers: 1}
	wait := func(id string) JobStatus {
		for {
			status, err := api.GetAnalysisStatus(id)
			if err != nil {
				t.Fatal(err)
			}
			if status.State == "completed" || status.State == "failed" || status.State == "cancelled" {
				return status
			}
			select {
			case <-timeout.C:
				t.Fatal("analysis timeout")
			case <-tick.C:
			}
		}
	}
	id, err := api.StartAnalysis(request)
	if err != nil {
		t.Fatal(err)
	}
	if status := wait(id); status.State != "completed" {
		t.Fatal(status.Error)
	}
	result, err := api.GetAnalysisResult(id)
	if err != nil || !result.Settings.SimplifiedWalking {
		t.Fatal("mode not included in results", err)
	}
	trips, err := api.GetRoutes(RoutesRequest{AnalysisID: id, Origin: Point{Lat: 43.25, Lon: 76.9}})
	if err != nil || len(trips) != 1 || !trips[0].Optimistic.Reachable {
		t.Fatal("simple transit route failed", err)
	}
	cfg.Settings.SimplifiedWalking = false
	if _, err := api.UpdateConfig(cfg.Settings); err != nil {
		t.Fatal(err)
	}
	id, err = api.StartAnalysis(request)
	if err != nil {
		t.Fatal(err)
	}
	if status := wait(id); status.State != "failed" || !strings.Contains(status.Error, "almaty.walk.bin") {
		t.Fatalf("detailed mode silently fell back: %+v", status)
	}
}
