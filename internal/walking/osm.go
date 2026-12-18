// Package walking preprocesses a local OSM snapshot into a pedestrian network.
package walking

import (
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"
)

type Node struct {
	ID      int64
	Point   geo.GeoPoint
	Blocked bool
}
type Edge struct {
	From, To              uint32
	Meters                float64
	WayID                 int64
	Layer                 string
	Level                 string
	Bridge, Tunnel, Steps bool
}
type Obstacle struct {
	WayID  int64
	Tags   map[string]string
	Points []geo.GeoPoint
}
type Network struct {
	Bounds      geo.Bounds
	SourceSHA   [32]byte
	Nodes       []Node
	Edges       []Edge
	Obstacles   []Obstacle
	Polygons    []Polygon
	Barriers    []Node
	UnsafeAreas []geo.Bounds
	Report      Report
}
type Report struct {
	PolygonErrors                                                             []string
	Ways, Rejected, MissingSegments, BoundarySegments, Conditional, Relations int
	Nodes, Edges, Components                                                  int
	Polygons, InvalidPolygons                                                 int
}
type way struct {
	id         int64
	refs       []int64
	tags       map[string]string
	pedestrian bool
}

func value(tags map[string]string, key string) string { return strings.ToLower(tags[key]) }
func allowed(tags map[string]string) bool {
	access := value(tags, "foot")
	if access == "" {
		access = value(tags, "access")
	}
	switch access {
	case "no", "private", "use_sidepath", "destination", "customers":
		return false
	}
	if tags["foot:conditional"] != "" || tags["access:conditional"] != "" {
		return false
	}
	h := value(tags, "highway")
	switch h {
	case "construction", "proposed", "motorway", "motorway_link", "raceway", "":
		return false
	}
	if value(tags, "area") == "yes" {
		return false
	}
	if value(tags, "sidewalk") == "separate" && h != "footway" && h != "path" {
		return false
	}
	switch h {
	case "footway", "pedestrian", "path", "steps", "living_street", "residential", "service", "unclassified", "tertiary", "tertiary_link", "secondary", "secondary_link", "primary", "primary_link", "track", "road":
		return true
	case "cycleway", "trunk", "trunk_link":
		return access == "yes" || access == "designated" || access == "permissive"
	}
	return false
}
func blocked(tags map[string]string) bool {
	access := value(tags, "foot")
	if access == "" {
		access = value(tags, "access")
	}
	if access == "no" || access == "private" || access == "destination" || access == "customers" || access == "use_sidepath" || tags["foot:conditional"] != "" || tags["access:conditional"] != "" {
		return true
	}
	if access == "yes" || access == "designated" || access == "permissive" {
		return false
	}
	switch value(tags, "barrier") {
	case "", "no", "bollard", "cycle_barrier", "entrance":
		return false
	}
	return true
}
func tagsOf(tags osm.Tags) map[string]string {
	m := make(map[string]string, len(tags))
	for _, t := range tags {
		m[t.Key] = t.Value
	}
	return m
}
func contains(b geo.Bounds, p geo.GeoPoint) bool {
	return p.Lat >= b.Min.Lat && p.Lat <= b.Max.Lat && p.Lon >= b.Min.Lon && p.Lon <= b.Max.Lon
}
func scan(ctx context.Context, path string, nodes, ways, relations bool, visit func(osm.Object), filters ...func(*osm.Node) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	s := osmpbf.New(ctx, f, min(runtime.GOMAXPROCS(0), 4))
	defer s.Close()
	if len(filters) > 0 {
		s.FilterNode = filters[0]
	}
	s.SkipNodes = !nodes
	s.SkipWays = !ways
	s.SkipRelations = !relations
	for s.Scan() {
		visit(s.Object())
	}
	if err := s.Err(); err != nil {
		return err
	}
	return ctx.Err()
}

// Preprocess uses four streaming passes. Only ways touching retained nodes
// enter the graph; segments with missing coordinates are never bridged.
func Preprocess(ctx context.Context, path string, bounds geo.Bounds) (*Network, error) {
	if !bounds.Min.Valid() || !bounds.Max.Valid() || bounds.Min.Lat >= bounds.Max.Lat || bounds.Min.Lon >= bounds.Max.Lon {
		return nil, errors.New("invalid extraction bounds")
	}
	n := &Network{Bounds: bounds}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	_, err = io.Copy(hash, f)
	f.Close()
	if err != nil {
		return nil, err
	}
	copy(n.SourceSHA[:], hash.Sum(nil))
	inside := make([]int64, 0)
	err = scan(ctx, path, true, false, false, func(obj osm.Object) {
		v := obj.(*osm.Node)
		p := geo.GeoPoint{Lat: v.Lat, Lon: v.Lon}
		if contains(bounds, p) {
			inside = append(inside, int64(v.ID))
			if blocked(tagsOf(v.Tags)) {
				n.Barriers = append(n.Barriers, Node{ID: int64(v.ID), Point: p, Blocked: true})
			}
		}
	}, func(v *osm.Node) bool { return contains(bounds, geo.GeoPoint{Lat: v.Lat, Lon: v.Lon}) })
	if err != nil {
		return nil, err
	}
	sort.Slice(inside, func(i, j int) bool { return inside[i] < inside[j] })
	var relations []polygonRelation
	members := map[int64]bool{}
	err = scan(ctx, path, false, false, true, func(obj osm.Object) {
		r := obj.(*osm.Relation)
		tags := tagsOf(r.Tags)
		n.Report.Relations++
		if tags["type"] == "multipolygon" && obstacleTags(tags) {
			relations = append(relations, polygonRelation{int64(r.ID), tags, append(osm.Members(nil), r.Members...)})
			for _, m := range r.Members {
				if m.Type == osm.TypeWay {
					members[m.Ref] = true
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	var ways []way
	needed := map[int64]Node{}
	err = scan(ctx, path, false, true, false, func(obj osm.Object) {
		if _, ok := obj.(*osm.Relation); ok {
			n.Report.Relations++
			return
		}
		w := obj.(*osm.Way)
		t := tagsOf(w.Tags)
		walk := allowed(t)
		obstacle := obstacleTags(t)
		if t["foot:conditional"] != "" || t["access:conditional"] != "" {
			n.Report.Conditional++
		}
		if !walk && !obstacle && !members[int64(w.ID)] {
			n.Report.Rejected++
			return
		}
		touches := false
		for _, r := range w.Nodes {
			id := int64(r.ID)
			pos := sort.Search(len(inside), func(i int) bool { return inside[i] >= id })
			if pos < len(inside) && inside[pos] == id {
				touches = true
				break
			}
		}
		if !touches && !members[int64(w.ID)] {
			return
		}
		refs := make([]int64, len(w.Nodes))
		for i, r := range w.Nodes {
			id := int64(r.ID)
			refs[i] = id
			needed[id] = Node{ID: id, Point: geo.GeoPoint{Lat: math.NaN(), Lon: math.NaN()}}
		}
		ways = append(ways, way{int64(w.ID), refs, t, walk})
	})
	if err != nil {
		return nil, err
	}
	inside = nil
	filterIDs := make([]int64, 0, len(needed))
	for id := range needed {
		filterIDs = append(filterIDs, id)
	}
	sort.Slice(filterIDs, func(i, j int) bool { return filterIDs[i] < filterIDs[j] })

	err = scan(ctx, path, true, false, false, func(obj osm.Object) {
		v := obj.(*osm.Node)
		id := int64(v.ID)
		if _, ok := needed[id]; ok {
			needed[id] = Node{ID: id, Point: geo.GeoPoint{Lat: v.Lat, Lon: v.Lon}, Blocked: blocked(tagsOf(v.Tags))}

		}
	}, func(v *osm.Node) bool {
		id := int64(v.ID)
		i := sort.Search(len(filterIDs), func(i int) bool { return filterIDs[i] >= id })
		return i < len(filterIDs) && filterIDs[i] == id
	})
	if err != nil {
		return nil, err
	}
	walkIDs := map[int64]bool{}
	for _, w := range ways {
		if w.pedestrian {
			for _, id := range w.refs {
				walkIDs[id] = true
			}
		}
	}
	ids := make([]int64, 0, len(walkIDs))
	for id := range walkIDs {
		if needed[id].Point.Valid() {
			ids = append(ids, id)
		}
	}
	walkIDs = nil
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if uint64(len(ids)) > uint64(^uint32(0)) {
		return nil, errors.New("node ID capacity exceeded")
	}
	compact := make(map[int64]uint32, len(ids))
	for _, id := range ids {
		compact[id] = uint32(len(n.Nodes))
		n.Nodes = append(n.Nodes, needed[id])
	}
	for _, w := range ways {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !w.pedestrian || obstacleTags(w.tags) {
			points := make([]geo.GeoPoint, 0, len(w.refs))
			complete := true
			for _, id := range w.refs {
				if !needed[id].Point.Valid() {
					complete = false
					break
				}
				points = append(points, needed[id].Point)
			}
			if complete && intersectsBounds(points, bounds) {
				n.Obstacles = append(n.Obstacles, Obstacle{w.id, w.tags, points})
			}
		}
		if !w.pedestrian {
			continue
		}
		n.Report.Ways++
		for i := 1; i < len(w.refs); i++ {
			a, b := w.refs[i-1], w.refs[i]
			if !needed[a].Point.Valid() || !needed[b].Point.Valid() {
				n.Report.MissingSegments++
				continue
			}
			if needed[a].Blocked || needed[b].Blocked {
				continue
			}
			if !contains(bounds, needed[a].Point) || !contains(bounds, needed[b].Point) {
				n.Report.BoundarySegments++
				continue
			}
			meters := geo.Distance(needed[a].Point, needed[b].Point)
			if meters == 0 {
				continue
			}
			e := Edge{compact[a], compact[b], meters, w.id, w.tags["layer"], w.tags["level"], w.tags["bridge"] != "" && w.tags["bridge"] != "no", w.tags["tunnel"] != "" && w.tags["tunnel"] != "no", w.tags["highway"] == "steps"}
			one := value(w.tags, "oneway:foot")
			if one != "-1" && value(w.tags, "foot:forward") != "no" {
				n.Edges = append(n.Edges, e)
			}
			e.From, e.To = e.To, e.From
			if one != "yes" && one != "1" && one != "true" && value(w.tags, "foot:backward") != "no" {
				n.Edges = append(n.Edges, e)
			}
		}
	}
	memberWays := make(map[int64]way, len(members))
	for _, w := range ways {
		if members[w.id] {
			memberWays[w.id] = w
		}
	}
	for _, r := range relations {
		polygon, err := assemble(r, memberWays, needed)
		if err != nil {
			n.Report.InvalidPolygons++
			var points []geo.GeoPoint
			for _, m := range r.members {
				for _, id := range memberWays[m.Ref].refs {
					if v := needed[id]; v.Point.Valid() {
						points = append(points, v.Point)
					}
				}
			}
			if len(points) > 0 {
				b := geo.Bounds{Min: points[0], Max: points[0]}
				for _, p := range points {
					b.Min.Lat = min(b.Min.Lat, p.Lat)
					b.Min.Lon = min(b.Min.Lon, p.Lon)
					b.Max.Lat = max(b.Max.Lat, p.Lat)
					b.Max.Lon = max(b.Max.Lon, p.Lon)
				}
				if intersectsBounds(points, bounds) {
					n.UnsafeAreas = append(n.UnsafeAreas, b)
				}
			}
			n.Report.PolygonErrors = append(n.Report.PolygonErrors, fmt.Sprintf("relation %d: %v", r.id, err))
			continue
		}
		relevant := false
		for _, ring := range polygon.Outer {
			if intersectsBounds(ring, bounds) {
				relevant = true
			}
		}
		if relevant {
			n.Polygons = append(n.Polygons, polygon)
		}
	}
	n.Report.Polygons = len(n.Polygons)
	used := make([]bool, len(n.Nodes))
	for _, e := range n.Edges {
		used[e.From] = true
		used[e.To] = true
	}
	remap := make([]uint32, len(n.Nodes))
	compactNodes := make([]Node, 0)
	for i, node := range n.Nodes {
		if used[i] {
			remap[i] = uint32(len(compactNodes))
			compactNodes = append(compactNodes, node)
		}
	}
	for i := range n.Edges {
		n.Edges[i].From = remap[n.Edges[i].From]
		n.Edges[i].To = remap[n.Edges[i].To]
	}
	n.Nodes = compactNodes
	n.Report.Nodes = len(n.Nodes)
	n.Report.Edges = len(n.Edges)
	n.Report.Components = components(n)
	return n, nil
}
func components(n *Network) int {
	parent := make([]uint32, len(n.Nodes))
	used := make([]bool, len(parent))
	for i := range parent {
		parent[i] = uint32(i)
	}
	var root func(uint32) uint32
	root = func(x uint32) uint32 {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for _, e := range n.Edges {
		a, b := root(e.From), root(e.To)
		parent[a] = b
		used[e.From] = true
		used[e.To] = true
	}
	seen := map[uint32]bool{}
	for i := range parent {
		if used[i] {
			seen[root(uint32(i))] = true
		}
	}
	return len(seen)
}

const magic = "ALMWALK3"

func Save(path string, n *Network) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".walking-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if _, err = temp.WriteString(magic); err != nil {
		temp.Close()
		return err
	}
	if _, err = temp.Write(make([]byte, 32)); err != nil {
		temp.Close()
		return err
	}
	hash := sha256.New()
	z := zlib.NewWriter(io.MultiWriter(temp, hash))
	err = gob.NewEncoder(z).Encode(n)
	if closeErr := z.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		_, err = temp.WriteAt(hash.Sum(nil), int64(len(magic)))
	}
	if err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}
func Load(path string) (*Network, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var header [40]byte
	if _, err = io.ReadFull(f, header[:]); err != nil {
		return nil, err
	}
	if string(header[:8]) != magic {
		return nil, errors.New("unsupported walking graph format")
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return nil, err
	}
	if string(hash.Sum(nil)) != string(header[8:]) {
		return nil, errors.New("walking graph checksum mismatch")
	}
	if _, err = f.Seek(40, 0); err != nil {
		return nil, err
	}
	z, err := zlib.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	var n Network
	if err = gob.NewDecoder(io.LimitReader(z, 512<<20)).Decode(&n); err != nil {
		return nil, err
	}
	for _, e := range n.Edges {
		if int(e.From) >= len(n.Nodes) || int(e.To) >= len(n.Nodes) || !(e.Meters > 0) || e.Meters > 1e7 {
			return nil, errors.New("invalid walking edge")
		}
	}
	for _, v := range n.Nodes {
		if !v.Point.Valid() {
			return nil, errors.New("invalid walking coordinate")
		}
	}
	return &n, nil
}
