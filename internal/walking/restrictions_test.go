package walking

import (
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/paulmach/osm"
	"math"
	"testing"
)

func TestRestrictedNodes(t *testing.T) {
	for _, restriction := range []string{"no", "private", "destination", "customers", "use_sidepath"} {
		if !blocked(map[string]string{"foot": restriction}) {
			t.Fatalf("node foot=%s allowed", restriction)
		}
	}
	if blocked(map[string]string{"access": "no", "foot": "yes"}) {
		t.Fatal("foot permission must override general access")
	}
}
func TestPolygonMissingCoordinate(t *testing.T) {
	r := polygonRelation{members: osm.Members{{Type: osm.TypeWay, Ref: 1, Role: "outer"}}}
	ways := map[int64]way{1: {refs: []int64{1, 2, 3, 1}}}
	nodes := map[int64]Node{1: {Point: geo.GeoPoint{Lat: 43, Lon: 76}}, 2: {Point: geo.GeoPoint{Lat: math.NaN(), Lon: 76}}, 3: {Point: geo.GeoPoint{Lat: 43.1, Lon: 76.1}}}
	if _, err := assemble(r, ways, nodes); err == nil {
		t.Fatal("missing coordinate accepted")
	}
}
