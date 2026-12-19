package raster

import "github.com/vivaui/viva/internal/render"

// RegionRects is how many rectangles a Region keeps. Each rectangle costs a
// pass over the scene when it is drawn and a request when it is presented; a
// change beyond them joins the rectangle whose bounding box grows least.
const RegionRects = 64

// regionWholePercent is how much of the canvas, in percent, a region may cover
// before it is drawn whole: beyond it the pixels left out save less than the
// passes and the presents of several rectangles cost.
const regionWholePercent = 60

// Region is a set of at most RegionRects disjoint rectangles of device pixels:
// the parts of a canvas that changed. Two small changes far apart, a caret and
// a clock, stay two small rectangles instead of the box around both. Adding a
// rectangle never loses pixels; the region may cover more than was added when
// it merges. The zero value is empty, and a Region allocates nothing.
type Region struct {
	rects [RegionRects]render.Scissor
	count int
}

// Empty reports whether the region covers no pixel.
func (r *Region) Empty() bool { return r.count == 0 }

// Rects are the region's rectangles, disjoint and not empty. The slice is the
// region's own: it is valid until the region next changes.
func (r *Region) Rects() []render.Scissor { return r.rects[:r.count] }

// Reset empties the region.
func (r *Region) Reset() { r.count = 0 }

// Set makes the region the one rectangle box.
func (r *Region) Set(box render.Scissor) {
	r.count = 0
	r.Add(box)
}

// Area is the number of pixels the region covers.
func (r *Region) Area() int {
	total := 0
	for _, box := range r.rects[:r.count] {
		total += area(box)
	}
	return total
}

// Bounds is the smallest rectangle around the region, empty for an empty one.
func (r *Region) Bounds() render.Scissor {
	if r.count == 0 {
		return render.Scissor{}
	}
	bounds := r.rects[0]
	for _, box := range r.rects[1:r.count] {
		bounds = unionBox(bounds, box)
	}
	return bounds
}

// Add adds the pixels of box. The rectangles stay disjoint and no pixel is
// drawn twice. A rectangle inside the region is dropped; when the region is
// full, the closest pair of rectangles is coalesced instead of stretching one
// rectangle around an L-shaped change.
func (r *Region) Add(box render.Scissor) {
	if empty(box) {
		return
	}
	for {
		merged := false
		for index := 0; index < r.count; index++ {
			other := r.rects[index]
			if containsBox(other, box) {
				return
			}
			if containsBox(box, other) {
				r.remove(index)
				merged = true
				break
			}
			if empty(intersect(other, box)) && area(unionBox(other, box)) == area(other)+area(box) {
				box = unionBox(other, box)
				r.remove(index)
				merged = true
				break
			}
		}
		if !merged {
			break
		}
	}
	// Split overlapping rectangles around box so the union keeps its shape.
	var scratch [RegionRects*4 + 2]render.Scissor
	count := 0
	addPart := func(part render.Scissor) {
		if !empty(part) {
			scratch[count] = part
			count++
		}
	}
	for index := 0; index < r.count; index++ {
		other := r.rects[index]
		common := intersect(other, box)
		if empty(common) {
			addPart(other)
			continue
		}
		addPart(render.Scissor{Left: other.Left, Top: other.Top, Right: other.Right, Bottom: common.Top})
		addPart(render.Scissor{Left: other.Left, Top: common.Bottom, Right: other.Right, Bottom: other.Bottom})
		addPart(render.Scissor{Left: other.Left, Top: common.Top, Right: common.Left, Bottom: common.Bottom})
		addPart(render.Scissor{Left: common.Right, Top: common.Top, Right: other.Right, Bottom: common.Bottom})
	}
	parts := scratch[:count]
	// Keep room for box.
	if len(parts) >= len(scratch)-1 {
		// Extremely fragmented input: fall back to the bounding box before the
		// fixed scratch can overflow.
		box = unionBox(r.Bounds(), box)
		parts = parts[:0]
	}
	parts = append(parts, box)
	parts = compactParts(parts, RegionRects)
	r.count = copy(r.rects[:], parts)
}

// compactParts merges parts until at most limit remain, each time joining the
// pair whose bounding box adds the fewest pixels and absorbing the parts that
// box now covers.
func compactParts(parts []render.Scissor, limit int) []render.Scissor {
	for len(parts) > limit {
		bestI, bestJ, bestGrowth := 0, 1, -1
		for i := range parts {
			for j := i + 1; j < len(parts); j++ {
				grown := area(unionBox(parts[i], parts[j])) - area(parts[i]) - area(parts[j])
				if bestGrowth < 0 || grown < bestGrowth {
					bestI, bestJ, bestGrowth = i, j, grown
				}
			}
		}
		merged := unionBox(parts[bestI], parts[bestJ])
		first, second := min(bestI, bestJ), max(bestI, bestJ)
		copy(parts[second:], parts[second+1:])
		parts = parts[:len(parts)-1]
		copy(parts[first:], parts[first+1:])
		parts = parts[:len(parts)-1]
		parts = append(parts, merged)
	}
	return parts
}

func containsBox(outer, inner render.Scissor) bool {
	return inner.Left >= outer.Left && inner.Top >= outer.Top && inner.Right <= outer.Right && inner.Bottom <= outer.Bottom
}

// AddRegion adds the pixels of another region.
func (r *Region) AddRegion(other *Region) {
	for _, box := range other.rects[:other.count] {
		r.Add(box)
	}
}

// AddDifference adds the pixels of a and b that are not in both. The part two
// rectangles share is not damaged: where the same paint covered both versions
// of a shape, the retained pixels already show it.
func (r *Region) AddDifference(a, b render.Scissor) {
	addOutside(r, a, b)
	addOutside(r, b, a)
}

func addOutside(r *Region, box, keep render.Scissor) {
	common := intersect(box, keep)
	if empty(common) {
		r.Add(box)
		return
	}
	r.Add(render.Scissor{Left: box.Left, Top: box.Top, Right: box.Right, Bottom: common.Top})
	r.Add(render.Scissor{Left: box.Left, Top: common.Bottom, Right: box.Right, Bottom: box.Bottom})
	r.Add(render.Scissor{Left: box.Left, Top: common.Top, Right: common.Left, Bottom: common.Bottom})
	r.Add(render.Scissor{Left: common.Right, Top: common.Top, Right: box.Right, Bottom: common.Bottom})
}

// Limit keeps the region inside bounds, and makes it all of bounds when it
// covers so much of them that drawing the rectangles one by one would cost more
// than drawing everything once.
func (r *Region) Limit(bounds render.Scissor) {
	kept := 0
	for _, box := range r.rects[:r.count] {
		if box = intersect(box, bounds); !empty(box) {
			r.rects[kept] = box
			kept++
		}
	}
	r.count = kept
	if kept > 0 && !empty(bounds) && r.Area()*100 >= area(bounds)*regionWholePercent {
		r.rects[0], r.count = bounds, 1
		return
	}
}

func (r *Region) remove(index int) {
	copy(r.rects[index:r.count], r.rects[index+1:r.count])
	r.count--
}

func area(box render.Scissor) int {
	if empty(box) {
		return 0
	}
	return (box.Right - box.Left) * (box.Bottom - box.Top)
}

func unionBox(a, b render.Scissor) render.Scissor {
	return render.Scissor{Left: min(a.Left, b.Left), Top: min(a.Top, b.Top), Right: max(a.Right, b.Right), Bottom: max(a.Bottom, b.Bottom)}
}
