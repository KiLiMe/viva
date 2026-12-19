package raster

import (
	"slices"

	"github.com/vivaui/viva/internal/render"
)

// RegionRects is how many rectangles a Region keeps. Each rectangle costs a
// pass over the scene when drawn and a request when presented.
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

// A few extra pixels cost less than another pass over all shapes. Restrict
// this allowance to touching boxes so distant changes stay separate.
const mergeSlackPixels = 128

// Add keeps the region disjoint, merging touching boxes when the extra
// coverage costs less than another scene traversal.
func (r *Region) Add(box render.Scissor) {
	if empty(box) {
		return
	}
	overlaps := false
	for i := 0; i < r.count; {
		other := r.rects[i]
		common := intersect(other, box)
		if common == box {
			return
		}
		if common == other {
			r.remove(i)
			continue
		}
		if common.Left <= common.Right && common.Top <= common.Bottom {
			joined := unionBox(other, box)
			if area(joined)-area(other)-area(box)+area(common) <= mergeSlackPixels {
				box = joined
				r.remove(i)
				// Growth can bring an earlier rectangle within the merge allowance.
				i, overlaps = 0, false
				continue
			}
			overlaps = overlaps || !empty(common)
		}
		i++
	}
	if !overlaps && r.count < RegionRects {
		r.rects[r.count] = box
		r.count++
		return
	}
	r.splitAndCompact(box)
}

func (r *Region) splitAndCompact(box render.Scissor) {
	// Cutting around box leaves at most four strips per existing rectangle.
	var scratch [4*RegionRects + 1]render.Scissor
	parts := scratch[:0]
	for _, other := range r.Rects() {
		parts = appendOutside(parts, other, box)
	}
	parts = append(parts, box)
	r.count = copy(r.rects[:], compactParts(parts, RegionRects))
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
		parts = slices.Delete(parts, bestJ, bestJ+1)
		parts = slices.Delete(parts, bestI, bestI+1)
		// A bounding box can now intersect a third part. Absorb it and
		// check again so translucent pixels are never composited twice.
		for i := 0; i < len(parts); {
			if empty(intersect(merged, parts[i])) {
				i++
				continue
			}
			merged = unionBox(merged, parts[i])
			parts[i] = parts[len(parts)-1]
			parts = parts[:len(parts)-1]
			i = 0
		}
		parts = append(parts, merged)
	}
	return parts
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
	var strips [8]render.Scissor
	parts := appendOutside(strips[:0], a, b)
	for _, part := range appendOutside(parts, b, a) {
		r.Add(part)
	}
}

func appendOutside(parts []render.Scissor, box, keep render.Scissor) []render.Scissor {
	common := intersect(box, keep)
	if empty(common) {
		return append(parts, box)
	}
	if box.Top < common.Top {
		parts = append(parts, render.Scissor{Left: box.Left, Top: box.Top, Right: box.Right, Bottom: common.Top})
	}
	if common.Bottom < box.Bottom {
		parts = append(parts, render.Scissor{Left: box.Left, Top: common.Bottom, Right: box.Right, Bottom: box.Bottom})
	}
	if box.Left < common.Left {
		parts = append(parts, render.Scissor{Left: box.Left, Top: common.Top, Right: common.Left, Bottom: common.Bottom})
	}
	if common.Right < box.Right {
		parts = append(parts, render.Scissor{Left: common.Right, Top: common.Top, Right: box.Right, Bottom: common.Bottom})
	}
	return parts
}

// Limit keeps the region inside bounds, and makes it all of bounds when it
// covers so much of them that drawing the rectangles one by one would cost more
// than drawing everything once.
func (r *Region) Limit(bounds render.Scissor) {
	kept, painted := 0, 0
	for _, box := range r.rects[:r.count] {
		if box = intersect(box, bounds); !empty(box) {
			r.rects[kept] = box
			kept++
			painted += area(box)
		}
	}
	r.count = kept
	if kept == 0 {
		return
	}

	if painted*100 >= area(bounds)*regionWholePercent {
		r.rects[0], r.count = bounds, 1
		return
	}
	// An animated popup can fragment into many thin strips even though nearly
	// its entire footprint changes. Keep sparse L-shaped resize bands separate.
	if kept >= 4 {
		box := r.Bounds()
		if painted*10 >= area(box)*9 {
			r.rects[0], r.count = box, 1
		}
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
