package walking

import (
	"math"
	"sort"

	"github.com/mrruke12/ala-transit-scope/internal/geo"
)

type rect struct{ min, max geo.XY }

func boundsOf(a, b geo.XY) rect {
	return rect{geo.XY{X: min(a.X, b.X), Y: min(a.Y, b.Y)}, geo.XY{X: max(a.X, b.X), Y: max(a.Y, b.Y)}}
}
func (a rect) overlaps(b rect) bool {
	return a.min.X <= b.max.X && b.min.X <= a.max.X && a.min.Y <= b.max.Y && b.min.Y <= a.max.Y
}
func (a rect) union(b rect) rect {
	return rect{geo.XY{X: min(a.min.X, b.min.X), Y: min(a.min.Y, b.min.Y)}, geo.XY{X: max(a.max.X, b.max.X), Y: max(a.max.Y, b.max.Y)}}
}

type treeNode struct {
	box                     rect
	left, right, start, end int
}
type boxTree struct {
	nodes []treeNode
	ids   []int
	boxes []rect
}

func newTree(boxes []rect) boxTree {
	t := boxTree{boxes: boxes, ids: make([]int, len(boxes))}
	for i := range t.ids {
		t.ids[i] = i
	}
	if len(boxes) > 0 {
		t.build(0, len(boxes))
	}
	return t
}
func (t *boxTree) build(start, end int) int {
	box := t.boxes[t.ids[start]]
	for _, id := range t.ids[start+1 : end] {
		box = box.union(t.boxes[id])
	}
	at := len(t.nodes)
	t.nodes = append(t.nodes, treeNode{box: box, start: start, end: end, left: -1, right: -1})
	if end-start > 12 {
		x := box.max.X-box.min.X >= box.max.Y-box.min.Y
		sort.Slice(t.ids[start:end], func(i, j int) bool {
			a, b := t.boxes[t.ids[start+i]], t.boxes[t.ids[start+j]]
			ca, cb := a.min.Y+a.max.Y, b.min.Y+b.max.Y
			if x {
				ca, cb = a.min.X+a.max.X, b.min.X+b.max.X
			}
			if ca == cb {
				return t.ids[start+i] < t.ids[start+j]
			}
			return ca < cb
		})
		mid := (start + end) / 2
		l, r := t.build(start, mid), t.build(mid, end)
		t.nodes[at].left, t.nodes[at].right = l, r
	}
	return at
}
func (t *boxTree) query(box rect, visit func(int) bool) {
	if len(t.nodes) == 0 {
		return
	}
	var walk func(int) bool
	walk = func(id int) bool {
		n := t.nodes[id]
		if !n.box.overlaps(box) {
			return true
		}
		if n.left >= 0 {
			return walk(n.left) && walk(n.right)
		}
		for _, id := range t.ids[n.start:n.end] {
			if t.boxes[id].overlaps(box) && !visit(id) {
				return false
			}
		}
		return true
	}
	walk(0)
}
func distance(a, b geo.XY) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
func projection(p, a, b geo.XY) (geo.XY, float64) {
	dx, dy := b.X-a.X, b.Y-a.Y
	f := 0.0
	if d := dx*dx + dy*dy; d > 0 {
		f = max(0, min(1, ((p.X-a.X)*dx+(p.Y-a.Y)*dy)/d))
	}
	return geo.XY{X: a.X + f*dx, Y: a.Y + f*dy}, f
}
func cross(a, b, c geo.XY) float64 { return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X) }
func onSegment(p, a, b geo.XY) bool {
	q, _ := projection(p, a, b)
	return distance(p, q) <= 1e-6
}
func intersects(a, b, c, d geo.XY) bool {
	if !boundsOf(a, b).overlaps(boundsOf(c, d)) {
		return false
	}
	x, y, z, w := cross(a, b, c), cross(a, b, d), cross(c, d, a), cross(c, d, b)
	return (x > 0 && y < 0 || x < 0 && y > 0) && (z > 0 && w < 0 || z < 0 && w > 0) || onSegment(a, c, d) || onSegment(b, c, d) || onSegment(c, a, b) || onSegment(d, a, b)
}
func inside(p geo.XY, ring []geo.XY) bool {
	in := false
	for j, a := range ring {
		b := ring[(j+1)%len(ring)]
		if onSegment(p, a, b) {
			return true
		}
		if (a.Y > p.Y) != (b.Y > p.Y) && p.X < (b.X-a.X)*(p.Y-a.Y)/(b.Y-a.Y)+a.X {
			in = !in
		}
	}
	return in
}

// buildingExit allows an endpoint inside its own building to reach the
// exterior. It never permits transit through a different building or leaving
// and re-entering a concave footprint. Interior layout/door position is unknown.
func buildingExit(a, b geo.XY, rings [][]geo.XY) bool {
	filled := false
	for _, r := range rings {
		if inside(a, r) {
			filled = !filled
		}
	}
	if !filled {
		return false
	}
	if distance(a, b) <= 1e-8 {
		return true
	}
	var hits []float64
	for _, r := range rings {
		for j := 1; j < len(r); j++ {
			c, d := r[j-1], r[j]
			if !intersects(a, b, c, d) {
				continue
			}
			dx, dy := b.X-a.X, b.Y-a.Y
			ex, ey := d.X-c.X, d.Y-c.Y
			denominator := dx*ey - dy*ex
			if math.Abs(denominator) < 1e-10 {
				return false
			}
			f := ((c.X-a.X)*ey - (c.Y-a.Y)*ex) / denominator
			duplicate := false
			for _, v := range hits {
				if math.Abs(f-v) < 1e-8 {
					duplicate = true
				}
			}
			if !duplicate {
				hits = append(hits, f)
				if len(hits) > 1 {
					return false
				}
			}
		}
	}
	return true
}
