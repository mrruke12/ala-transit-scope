package walking

import (
	"errors"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/paulmach/osm"
	"slices"
)

type Polygon struct {
	RelationID int64
	Tags       map[string]string
	Outer      [][]geo.GeoPoint
	Inner      [][]geo.GeoPoint
}
type polygonRelation struct {
	id      int64
	tags    map[string]string
	members osm.Members
}

func obstacleTags(t map[string]string) bool {
	return t["highway"] == "motorway" || t["highway"] == "motorway_link" || t["highway"] == "trunk" || t["highway"] == "trunk_link" || t["barrier"] != "" || t["building"] != "" || t["waterway"] != "" || t["natural"] == "water" || t["railway"] != ""
}

// stitch joins only shared node IDs, allowing member reversal. Ambiguous
// junctions and open rings are errors; coordinates never establish topology.
func stitch(parts [][]int64) ([][]int64, error) {
	var rings [][]int64
	for len(parts) > 0 {
		chain := slices.Clone(parts[0])
		parts = parts[1:]
		if len(chain) < 2 {
			return nil, errors.New("short polygon member")
		}
		for chain[0] != chain[len(chain)-1] {
			index := -1
			reverse := false
			tail := chain[len(chain)-1]
			for i, p := range parts {
				if len(p) < 2 {
					return nil, errors.New("short polygon member")
				}
				if p[0] == tail || p[len(p)-1] == tail {
					if index >= 0 {
						return nil, errors.New("ambiguous polygon junction")
					}
					index = i
					reverse = p[len(p)-1] == tail
				}
			}
			if index < 0 {
				return nil, errors.New("unclosed polygon ring")
			}
			p := slices.Clone(parts[index])
			if reverse {
				slices.Reverse(p)
			}
			chain = append(chain, p[1:]...)
			parts = append(parts[:index], parts[index+1:]...)
		}
		if len(chain) < 4 {
			return nil, errors.New("degenerate polygon ring")
		}
		rings = append(rings, chain)
	}
	return rings, nil
}
func assemble(r polygonRelation, ways map[int64]way, nodes map[int64]Node) (Polygon, error) {
	p := Polygon{RelationID: r.id, Tags: r.tags}
	var outer, inner [][]int64
	for _, m := range r.members {
		if m.Type != osm.TypeWay {
			return p, errors.New("nested polygon member unsupported")
		}
		w, ok := ways[m.Ref]
		if !ok {
			return p, errors.New("missing polygon member")
		}
		switch m.Role {
		case "", "outer":
			outer = append(outer, w.refs)
		case "inner":
			inner = append(inner, w.refs)
		default:
			return p, errors.New("unsupported polygon role")
		}
	}
	if len(outer) == 0 {
		return p, errors.New("polygon without outer ring")
	}
	for i, parts := range [][][]int64{outer, inner} {
		rings, err := stitch(parts)
		if err != nil {
			return p, err
		}
		points := make([][]geo.GeoPoint, 0, len(rings))
		for _, ring := range rings {
			coords := make([]geo.GeoPoint, len(ring))
			for j, id := range ring {
				node, ok := nodes[id]
				if !ok || !node.Point.Valid() {
					return p, errors.New("missing polygon coordinate")
				}
				coords[j] = node.Point
			}
			points = append(points, coords)
		}
		if i == 0 {
			p.Outer = points
		} else {
			p.Inner = points
		}
	}
	return p, nil
}
func intersectsBounds(points []geo.GeoPoint, b geo.Bounds) bool {
	if len(points) == 0 {
		return false
	}
	minLat, maxLat, minLon, maxLon := points[0].Lat, points[0].Lat, points[0].Lon, points[0].Lon
	for _, p := range points {
		minLat = min(minLat, p.Lat)
		maxLat = max(maxLat, p.Lat)
		minLon = min(minLon, p.Lon)
		maxLon = max(maxLon, p.Lon)
	}
	return maxLat >= b.Min.Lat && minLat <= b.Max.Lat && maxLon >= b.Min.Lon && minLon <= b.Max.Lon
}
