package raster

import (
	"math"

	"github.com/vivaui/viva/internal/render"
	"github.com/vivaui/viva/internal/scene"
)

// RectangleDamage tracks the device pixels two versions of a rectangle list may
// paint between them, matching a shifted suffix by scene ID so shapes that only
// moved to another slot do not damage their pixels. The zero value is ready to
// use, keeps its index map between calls and allocates nothing once warm.
type RectangleDamage struct {
	byID map[scene.ID]int
}

// AddChanged preserves the common interior when only the bounds change.
// Rounded corners and shadows also need the band around each moving edge.
func (damage *RectangleDamage) AddChanged(region *Region, old, next *render.Rectangle, scale float32) {
	if !(scale > 0) {
		scale = 1
	}
	a, b := Box(old, scale), Box(next, scale)
	if (old.Kind != scene.KindRectangle && old.Kind != scene.KindShadow) || !boundsOnlyChange(old, next) {
		region.Add(a)
		region.Add(b)
		return
	}
	region.AddDifference(a, b)
	if old.Kind == scene.KindShadow {
		reach := int(math.Ceil(float64(old.Shadow.Extent()*max(scale, 1)))) + 1
		addOutlineDamage(region, old, next, scale, reach)
	} else if old.Radius > 0 {
		addOutlineDamage(region, old, next, scale, 1)
	}
}

func boundsOnlyChange(old, next *render.Rectangle) bool {
	a := *old
	a.Bounds = next.Bounds
	return a == *next
}

// Compare logical edges before rounding: a subpixel move can change coverage
// even if both outlines touch exactly the same device pixels.
func addOutlineDamage(region *Region, before, after *render.Rectangle, scale float32, edgeReach int) {
	a, b := before.Bounds, after.Bounds
	old, next := rectangleBox(a, scale), rectangleBox(b, scale)
	left, right := a.X != b.X, a.X+a.Width != b.X+b.Width
	top, bottom := a.Y != b.Y, a.Y+a.Height != b.Y+b.Height
	// Small controls clamp their radius to half their shortest side. Resizing
	// them can change even the corners whose centers would otherwise stay put.
	clamped := min(before.Radius, a.Width/2, a.Height/2) != min(after.Radius, b.Width/2, b.Height/2)
	reach := edgeReach + int(math.Ceil(float64(before.Radius*scale)))
	corner := func(x, y, nx, ny int) {
		region.Add(render.Scissor{Left: min(x, nx) - reach, Top: min(y, ny) - reach, Right: max(x, nx) + reach, Bottom: max(y, ny) + reach})
	}
	if clamped || top || left {
		corner(old.Left, old.Top, next.Left, next.Top)
	}
	if clamped || top || right {
		corner(old.Right, old.Top, next.Right, next.Top)
	}
	if clamped || bottom || left {
		corner(old.Left, old.Bottom, next.Left, next.Bottom)
	}
	if clamped || bottom || right {
		corner(old.Right, old.Bottom, next.Right, next.Bottom)
	}
	bounds := unionBox(old, next)
	bounds.Left -= edgeReach
	bounds.Top -= edgeReach
	bounds.Right += edgeReach
	bounds.Bottom += edgeReach
	if left {
		strip := bounds
		strip.Right = max(old.Left, next.Left) + edgeReach
		region.Add(strip)
	}
	if right {
		strip := bounds
		strip.Left = min(old.Right, next.Right) - edgeReach
		region.Add(strip)
	}
	if top {
		strip := bounds
		strip.Bottom = max(old.Top, next.Top) + edgeReach
		region.Add(strip)
	}
	if bottom {
		strip := bounds
		strip.Top = min(old.Bottom, next.Bottom) - edgeReach
		region.Add(strip)
	}
}

// AddSuffix adds the pixels that differ between an old and a new rectangle
// suffix. Rectangles that draw nothing take no part. When a rectangle without
// an ID, a repeated ID, or a reordering of existing shapes cannot be matched
// across slots, the whole suffixes damage.
func (damage *RectangleDamage) AddSuffix(region *Region, old, next []render.Rectangle, scale float32) {
	damage.AddSuffixWithOrder(region, old, next, scale, nil)
}

// AddSuffixWithOrder also reports the old and new slots of unchanged shapes.
// The caller can compare their positions relative to interleaved text. If the
// suffix is repainted in full, any matches already reported are redundant.
func (damage *RectangleDamage) AddSuffixWithOrder(region *Region, old, next []render.Rectangle, scale float32, match func(int, int)) {
	addAll := func() {
		for index := range old {
			region.Add(Box(&old[index], scale))
		}
		for index := range next {
			region.Add(Box(&next[index], scale))
		}
	}
	invisible := func(rectangle *render.Rectangle) bool { return empty(Box(rectangle, scale)) }
	for index := range old {
		if old[index].ID == 0 && !invisible(&old[index]) {
			addAll()
			return
		}
	}
	for index := range next {
		if next[index].ID == 0 && !invisible(&next[index]) {
			addAll()
			return
		}
	}
	if damage.byID == nil {
		damage.byID = make(map[scene.ID]int, len(old))
	}
	clear(damage.byID)
	for index := range old {
		if invisible(&old[index]) {
			continue
		}
		if _, duplicate := damage.byID[old[index].ID]; duplicate {
			addAll()
			return
		}
		damage.byID[old[index].ID] = index
	}
	previousAt, reordered := -1, false
	for index := range next {
		rectangle := &next[index]
		if invisible(rectangle) {
			continue
		}
		at, found := damage.byID[rectangle.ID]
		if !found {
			region.Add(Box(rectangle, scale))
			continue
		}
		if at < previousAt {
			reordered = true
		}
		previousAt = max(previousAt, at)
		if previous := &old[at]; *previous != *rectangle {
			damage.AddChanged(region, previous, rectangle, scale)
		} else if match != nil && !reordered {
			match(at, index)
		}
		delete(damage.byID, rectangle.ID)
	}
	if reordered {
		// Existing shapes changed their painting order, which can composite
		// them differently wherever they overlap: repaint the suffix.
		addAll()
		return
	}
	for _, at := range damage.byID {
		region.Add(Box(&old[at], scale))
	}
}
