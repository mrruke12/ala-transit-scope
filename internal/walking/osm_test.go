package walking

import (
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"os"
	"path/filepath"
	"testing"
)

func TestAccess(t *testing.T) {
	for _, tc := range []struct {
		tags map[string]string
		want bool
	}{
		{map[string]string{"highway": "footway"}, true},
		{map[string]string{"highway": "steps"}, true},
		{map[string]string{"highway": "residential", "access": "private"}, false},
		{map[string]string{"highway": "footway", "foot": "no"}, false},
		{map[string]string{"highway": "residential", "access": "no", "foot": "yes"}, true},
		{map[string]string{"highway": "residential", "sidewalk": "separate"}, false},
		{map[string]string{"highway": "footway", "foot:conditional": "yes @ (sunrise-sunset)"}, false},
	} {
		if allowed(tc.tags) != tc.want {
			t.Fatalf("access %v", tc.tags)
		}
	}
	if !blocked(map[string]string{"barrier": "wall"}) || blocked(map[string]string{"barrier": "bollard"}) {
		t.Fatal("barrier policy")
	}
}
func TestBinaryRoundtripAndChecksum(t *testing.T) {
	n := &Network{Nodes: []Node{{ID: 1, Point: geo.GeoPoint{Lat: 43, Lon: 76}}, {ID: 2, Point: geo.GeoPoint{Lat: 43.1, Lon: 76}}},
		Edges: []Edge{{From: 0, To: 1, Meters: 100}}}
	file := filepath.Join(t.TempDir(), "walk.bin")
	if err := Save(file, n); err != nil {
		t.Fatal(err)
	}
	got, err := Load(file)
	if err != nil || len(got.Edges) != 1 || got.Nodes[1].ID != 2 {
		t.Fatalf("roundtrip %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(file); err == nil {
		t.Fatal("accepted corrupted file")
	}
}
func TestComponentsPreserveDisconnection(t *testing.T) {
	n := &Network{Nodes: make([]Node, 4), Edges: []Edge{{From: 0, To: 1}, {From: 2, To: 3}}}
	if components(n) != 2 {
		t.Fatal("isolated ways joined")
	}
}

func TestBinarySnappingMetadata(t *testing.T) {
	// Exercise the current binary schema independently from graph topology.
	n := sampleNetwork()
	n.Edges[0].Level = "2"
	n.Barriers = []Node{{ID: 99, Point: geo.GeoPoint{Lat: 43, Lon: 76.005}, Blocked: true}}
	n.UnsafeAreas = []geo.Bounds{{Min: geo.GeoPoint{Lat: 43, Lon: 76}, Max: geo.GeoPoint{Lat: 43.1, Lon: 76.1}}}
	file := filepath.Join(t.TempDir(), "walk.bin")
	if e := Save(file, n); e != nil {
		t.Fatal(e)
	}
	got, e := Load(file)
	if e != nil {
		t.Fatal(e)
	}
	if got.Edges[0].Level != "2" || len(got.Barriers) != 1 || len(got.UnsafeAreas) != 1 {
		t.Fatal("snapping metadata lost")
	}
}
