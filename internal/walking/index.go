package walking

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

// Segment is a physical OSM segment. Direction flags refer to A -> B,
// where A and B are canonical ascending node indices.
type Segment struct {
	A, B              uint32
	WayID             int64
	Meters            float64
	Forward, Backward bool
	Elevated          bool
}
type segmentKey struct {
	a, b                  uint32
	way                   int64
	layer, level          string
	bridge, tunnel, steps bool
}
type indexedSegment struct {
	Segment
	a, b geo.XY
}
type obstacle struct {
	rings            [][]geo.XY
	area             bool
	endpointBuilding bool
}
type Index struct {
	bounds     geo.Bounds
	projection geo.Projection
	segments   []indexedSegment
	edges      boxTree
	obstacles  []obstacle
	barriers   boxTree
	points     []geo.GeoPoint
}
type Snap struct {
	Segment  int
	Fraction float64
	Point    geo.GeoPoint
	Meters   float64
}

var ErrNoSnap = errors.New("no safe pedestrian edge within snapping radius")

// NewIndex snapshots geometry. It does not retain or mutate Network.
func NewIndex(ctx context.Context, n *Network) (*Index, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if n == nil || !n.Bounds.Min.Valid() || !n.Bounds.Max.Valid() || n.Bounds.Min.Lat >= n.Bounds.Max.Lat || n.Bounds.Min.Lon >= n.Bounds.Max.Lon {
		return nil, errors.New("invalid walking network")
	}
	p, err := geo.NewProjection(n.Bounds.Center())
	if err != nil {
		return nil, err
	}
	i := &Index{bounds: n.Bounds, projection: p, points: make([]geo.GeoPoint, len(n.Nodes))}
	for j, v := range n.Nodes {
		if !v.Point.Valid() {
			return nil, fmt.Errorf("invalid node %d", j)
		}
		i.points[j] = v.Point
	}
	keys := map[segmentKey]int{}
	var boxes []rect
	for j, e := range n.Edges {
		if j%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if int(e.From) >= len(n.Nodes) || int(e.To) >= len(n.Nodes) || !(e.Meters > 0) || math.IsInf(e.Meters, 0) {
			return nil, errors.New("invalid walking edge")
		}
		a, b := min(e.From, e.To), max(e.From, e.To)
		if a == b {
			continue
		}
		key := segmentKey{a, b, e.WayID, e.Layer, e.Level, e.Bridge, e.Tunnel, e.Steps}
		at, ok := keys[key]
		if !ok {
			at = len(i.segments)
			keys[key] = at
			x, y := p.Project(i.points[a]), p.Project(i.points[b])
			elevated := e.Bridge || e.Tunnel || e.Layer != "" && e.Layer != "0" || e.Level != "" && e.Level != "0"
			i.segments = append(i.segments, indexedSegment{Segment: Segment{A: a, B: b, WayID: e.WayID, Meters: e.Meters, Elevated: elevated}, a: x, b: y})
			boxes = append(boxes, boundsOf(x, y))
		} else if math.Abs(i.segments[at].Meters-e.Meters) > 1e-5 {
			return nil, errors.New("inconsistent reverse segment lengths")
		}
		if e.From == a {
			i.segments[at].Forward = true
		} else {
			i.segments[at].Backward = true
		}
	}
	i.edges = newTree(boxes)
	var obstacleBoxes []rect
	add := func(rings [][]geo.GeoPoint, area bool, endpointBuilding ...bool) error {
		o := obstacle{area: area}
		if len(endpointBuilding) > 0 {
			o.endpointBuilding = endpointBuilding[0]
		}
		var box rect
		first := true
		for _, ring := range rings {
			if len(ring) == 0 {
				continue
			}
			xy := make([]geo.XY, len(ring))
			for j, v := range ring {
				if !v.Valid() {
					return errors.New("invalid obstacle coordinate")
				}
				xy[j] = p.Project(v)
				r := boundsOf(xy[j], xy[j])
				if first {
					box = r
					first = false
				} else {
					box = box.union(r)
				}
			}
			o.rings = append(o.rings, xy)
		}
		if !first {
			i.obstacles = append(i.obstacles, o)
			obstacleBoxes = append(obstacleBoxes, box)
		}
		return nil
	}
	ground := func(tags map[string]string) bool {
		return (tags["layer"] == "" || tags["layer"] == "0") && (tags["level"] == "" || tags["level"] == "0") && (tags["bridge"] == "" || tags["bridge"] == "no") && (tags["tunnel"] == "" || tags["tunnel"] == "no")
	}
	for j, o := range n.Obstacles {
		if j%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if !obstacleTags(o.Tags) || !ground(o.Tags) {
			continue
		}
		if o.Tags["barrier"] != "" && !blocked(o.Tags) && o.Tags["building"] == "" && o.Tags["waterway"] == "" && o.Tags["railway"] == "" && o.Tags["natural"] != "water" {
			continue
		}
		area := len(o.Points) > 3 && o.Points[0] == o.Points[len(o.Points)-1] && (o.Tags["building"] != "" || o.Tags["natural"] == "water" || o.Tags["area"] == "yes")
		if err := add([][]geo.GeoPoint{o.Points}, area, area && o.Tags["building"] != "" && o.Tags["building"] != "no" && !blocked(o.Tags)); err != nil {
			return nil, err
		}
	}
	for _, o := range n.Polygons {
		if !ground(o.Tags) {
			continue
		}
		rings := append(append([][]geo.GeoPoint(nil), o.Outer...), o.Inner...)
		if err := add(rings, true, o.Tags["building"] != "" && o.Tags["building"] != "no" && !blocked(o.Tags)); err != nil {
			return nil, err
		}
	}
	for _, v := range n.Barriers {
		if err := add([][]geo.GeoPoint{{v.Point}}, false); err != nil {
			return nil, err
		}
	}
	// Incomplete relations block their known bounding areas rather than being
	// silently treated as empty space.
	for _, b := range n.UnsafeAreas {
		if err := add([][]geo.GeoPoint{{b.Min, {Lat: b.Min.Lat, Lon: b.Max.Lon}, b.Max, {Lat: b.Max.Lat, Lon: b.Min.Lon}, b.Min}}, true); err != nil {
			return nil, err
		}
	}
	i.barriers = newTree(obstacleBoxes)
	return i, ctx.Err()
}
func (i *Index) SegmentCount() int { return len(i.segments) }
func (i *Index) Segment(id int) (Segment, bool) {
	if id < 0 || id >= len(i.segments) {
		return Segment{}, false
	}
	return i.segments[id].Segment, true
}
func (i *Index) NodePoint(id uint32) (geo.GeoPoint, bool) {
	if int(id) >= len(i.points) {
		return geo.GeoPoint{}, false
	}
	return i.points[id], true
}
func (i *Index) NodeCount() int { return len(i.points) }
func (i *Index) blocked(a, b geo.XY) bool {
	bad := false
	i.barriers.query(boundsOf(a, b), func(id int) bool {
		o := i.obstacles[id]
		if o.endpointBuilding && buildingExit(a, b, o.rings) {
			return true
		}
		inA, inB := false, false
		for _, ring := range o.rings {
			if o.area {
				if inside(a, ring) {
					inA = !inA
				}
				if inside(b, ring) {
					inB = !inB
				}
			}
			if len(ring) == 1 {
				if onSegment(ring[0], a, b) {
					bad = true
					return false
				}
				continue
			}
			for j := 1; j < len(ring); j++ {
				if intersects(a, b, ring[j-1], ring[j]) {
					bad = true
					return false
				}
			}
		}
		if inA || inB {
			bad = true
			return false
		}
		return true
	})
	return bad
}

// Snap selects exactly one physical segment, never joins disconnected nearest
// candidates. Elevated segments are excluded for coordinates of unknown level.
func (i *Index) Snap(point geo.GeoPoint, radius float64) (Snap, error) {
	if !point.Valid() || radius < 0 || radius > 1000 || math.IsNaN(radius) {
		return Snap{}, errors.New("invalid point or snapping radius (0..1000m)")
	}
	if !contains(i.bounds, point) {
		return Snap{}, ErrNoSnap
	}
	p := i.projection.Project(point)
	caps := geo.RadiusBounds(point, radius)
	box := boundsOf(i.projection.Project(caps[0].Min), i.projection.Project(caps[0].Max))
	for _, cap := range caps[1:] {
		box = box.union(boundsOf(i.projection.Project(cap.Min), i.projection.Project(cap.Max)))
	}
	best := Snap{Segment: -1, Meters: math.Inf(1)}
	i.edges.query(box, func(id int) bool {
		s := i.segments[id]
		if s.Elevated {
			return true
		}
		xy, f := projection(p, s.a, s.b)
		target := i.projection.Unproject(xy)
		meters := geo.Distance(point, target)
		if meters > radius || meters > best.Meters || meters == best.Meters && id > best.Segment {
			return true
		}
		if i.blocked(p, xy) {
			return true
		}
		best = Snap{Segment: id, Fraction: f, Point: target, Meters: meters}
		return true
	})
	if best.Segment < 0 {
		return Snap{}, ErrNoSnap
	}
	return best, nil
}

// DirectMeters returns the directed subsegment cost, including both connectors.
func (i *Index) DirectMeters(from, to Snap) (float64, bool) {
	if from.Segment != to.Segment || from.Segment < 0 || from.Segment >= len(i.segments) {
		return 0, false
	}
	for _, snap := range []Snap{from, to} {
		if snap.Fraction < 0 || snap.Fraction > 1 || math.IsNaN(snap.Fraction) || snap.Meters < 0 || math.IsNaN(snap.Meters) || math.IsInf(snap.Meters, 0) {
			return 0, false
		}
	}
	s := i.segments[from.Segment]
	if from.Fraction < to.Fraction && !s.Forward || from.Fraction > to.Fraction && !s.Backward {
		return 0, false
	}
	return from.Meters + math.Abs(to.Fraction-from.Fraction)*s.Meters + to.Meters, true
}
