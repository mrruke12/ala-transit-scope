package walking

import (
	"context"
	"encoding/binary"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/paulmach/osm"
	"google.golang.org/protobuf/encoding/protowire"
	"os"
	"path/filepath"
	"testing"
)

func TestStitchReversedAndHole(t *testing.T) {
	ways := map[int64]way{
		1: {refs: []int64{1, 2, 3}}, 2: {refs: []int64{1, 4, 3}},
		3: {refs: []int64{5, 6, 7, 5}},
	}
	nodes := map[int64]Node{}
	for i := int64(1); i <= 7; i++ {
		nodes[i] = Node{ID: i, Point: geo.GeoPoint{Lat: 43 + float64(i)*.001, Lon: 76}}
	}
	r := polygonRelation{id: 1, members: osm.Members{{Type: osm.TypeWay, Ref: 1, Role: "outer"}, {Type: osm.TypeWay, Ref: 2, Role: "outer"}, {Type: osm.TypeWay, Ref: 3, Role: "inner"}}}
	p, err := assemble(r, ways, nodes)
	if err != nil || len(p.Outer) != 1 || len(p.Inner) != 1 || len(p.Outer[0]) != 5 {
		t.Fatalf("assembly %+v %v", p, err)
	}
	delete(ways, 2)
	if _, err = assemble(r, ways, nodes); err == nil {
		t.Fatal("missing member accepted")
	}
	if _, err = stitch([][]int64{{1, 2}, {2, 3}}); err == nil {
		t.Fatal("open polygon accepted")
	}
}
func vfield(b []byte, n protowire.Number, v uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(b, n, protowire.VarintType), v)
}
func bfield(b []byte, n protowire.Number, v []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(b, n, protowire.BytesType), v)
}
func TestPBFTopology(t *testing.T) {
	strings := []string{"", "highway", "footway", "bridge", "yes", "layer", "1", "steps", "barrier", "wall"}
	var table, group []byte
	for _, s := range strings {
		table = bfield(table, 1, []byte(s))
	}
	// Ways cross geometrically at the same coordinate with distinct IDs.
	points := map[int64]geo.GeoPoint{
		1: {Lat: 43, Lon: 76}, 2: {Lat: 43, Lon: 76.01}, 3: {Lat: 43, Lon: 76.02},
		4: {Lat: 42.99, Lon: 76.01}, 5: {Lat: 43, Lon: 76.01}, 6: {Lat: 43.01, Lon: 76.01},
		7: {Lat: 43.01, Lon: 76.02}, 8: {Lat: 43.02, Lon: 76.02},
	}
	var ids, lats, lons, tags []byte
	var lastID, lastLat, lastLon int64
	for id := int64(1); id <= 8; id++ {
		p := points[id]
		lat, lon := int64(p.Lat*1e7), int64(p.Lon*1e7)
		ids = protowire.AppendVarint(ids, protowire.EncodeZigZag(id-lastID))
		lats = protowire.AppendVarint(lats, protowire.EncodeZigZag(lat-lastLat))
		lons = protowire.AppendVarint(lons, protowire.EncodeZigZag(lon-lastLon))
		if id == 7 {
			tags = append(tags, 8, 9)
		}
		tags = append(tags, 0)
		lastID, lastLat, lastLon = id, lat, lon
	}
	dense := bfield(nil, 1, ids)
	dense = bfield(dense, 8, lats)
	dense = bfield(dense, 9, lons)
	dense = bfield(dense, 10, tags)
	group = bfield(group, 2, dense)

	add := func(id uint64, refs []int64, keys, vals []byte) {
		w := vfield(nil, 1, id)
		w = bfield(w, 2, keys)
		w = bfield(w, 3, vals)
		var packed []byte
		var last int64
		for _, ref := range refs {
			packed = protowire.AppendVarint(packed, protowire.EncodeZigZag(ref-last))
			last = ref
		}
		w = bfield(w, 8, packed)
		group = bfield(group, 3, w)
	}
	add(10, []int64{1, 2, 3}, []byte{1}, []byte{2})
	add(11, []int64{4, 5, 6}, []byte{1, 3, 5}, []byte{2, 4, 6})
	add(12, []int64{3, 7, 8}, []byte{1}, []byte{7})
	block := bfield(bfield(nil, 1, table), 2, group)
	blob := bfield(nil, 1, block)
	header := bfield(nil, 1, []byte("OSMData"))
	header = vfield(header, 3, uint64(len(blob)))
	data := make([]byte, 4)
	binary.BigEndian.PutUint32(data, uint32(len(header)))
	data = append(data, header...)
	data = append(data, blob...)
	path := filepath.Join(t.TempDir(), "test.pbf")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	n, err := Preprocess(context.Background(), path, geo.Bounds{Min: geo.GeoPoint{Lat: 42, Lon: 75}, Max: geo.GeoPoint{Lat: 44, Lon: 77}})
	if err != nil {
		t.Fatal(err)
	}
	if n.Report.Components != 2 || len(n.Edges) != 8 {
		t.Fatalf("crossings or wall connected unexpectedly: %+v", n.Report)
	}
	for _, e := range n.Edges {
		if e.WayID == 12 {
			t.Fatal("closed barrier traversed")
		}
		if e.WayID == 11 && (!e.Bridge || e.Layer != "1") {
			t.Fatal("bridge metadata lost")
		}
	}
}
