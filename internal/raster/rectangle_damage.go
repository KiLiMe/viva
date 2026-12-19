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

// AddChanged adds the pixels old and next may paint at one slot. A shape that
// only changed bounds keeps the pixels both versions cover: a window stretching
// a panel damages the edge strip that moved instead of the whole panel. Rounded
// corners and shadows fade past the edge by their radius, so their edge damage
// carries that reach.
func (damage *RectangleDamage) AddChanged(region *Region, old, next *render.Rectangle, scale float32) {
	if boundsOnlyChange(old, next) {
		oldBox, nextBox := Box(old, scale), Box(next, scale)
		switch old.Kind {
		case scene.KindRectangle:
			region.AddDifference(oldBox, nextBox)
			if old.Radius > 0 {
				addCornerDamage(region, rectangleBox(old.Bounds, scale), rectangleBox(next.Bounds, scale), int(math.Ceil(float64(old.Radius*scale)))+1)
			}
			return
		case scene.KindShadow:
			region.AddDifference(oldBox, nextBox)
			// Along a straight edge only the blur reach changes; the rounded
			// corners reach further, so they get their own boxes.
			edgeReach := int(math.Ceil(float64(old.Shadow.Extent()*max(scale, 1)))) + 1
			cornerReach := int(math.Ceil(float64((old.Shadow.Extent()+old.Radius)*max(scale, 1)))) + 1
			addEdgeDamage(region, rectangleBox(old.Bounds, scale), rectangleBox(next.Bounds, scale), edgeReach)
			addCornerDamage(region, rectangleBox(old.Bounds, scale), rectangleBox(next.Bounds, scale), cornerReach)
			return
		}
	}
	region.Add(Box(old, scale))
	region.Add(Box(next, scale))
}

// boundsOnlyChange reports whether two rectangles paint the same thing except
// for their bounds.
func boundsOnlyChange(old, next *render.Rectangle) bool {
	if old.Kind != next.Kind {
		return false
	}
	a, b := *old, *next
	a.Bounds, b.Bounds = scene.Rect{}, scene.Rect{}
	return a == b
}

// addCornerDamage adds the pixels near corners that moved between old and
// next. A rounded rectangle keeps its straight edges between the corners, so
// inside the area both versions cover only the corners change.
func addCornerDamage(region *Region, old, next render.Scissor, reach int) {
	topLeft := old.Top != next.Top || old.Left != next.Left
	topRight := old.Top != next.Top || old.Right != next.Right
	bottomLeft := old.Bottom != next.Bottom || old.Left != next.Left
	bottomRight := old.Bottom != next.Bottom || old.Right != next.Right
	if topLeft {
		region.Add(render.Scissor{
			Left: min(old.Left, next.Left) - reach, Top: min(old.Top, next.Top) - reach,
			Right: max(old.Left, next.Left) + reach, Bottom: max(old.Top, next.Top) + reach,
		})
	}
	if topRight {
		region.Add(render.Scissor{
			Left: min(old.Right, next.Right) - reach, Top: min(old.Top, next.Top) - reach,
			Right: max(old.Right, next.Right) + reach, Bottom: max(old.Top, next.Top) + reach,
		})
	}
	if bottomLeft {
		region.Add(render.Scissor{
			Left: min(old.Left, next.Left) - reach, Top: min(old.Bottom, next.Bottom) - reach,
			Right: max(old.Left, next.Left) + reach, Bottom: max(old.Bottom, next.Bottom) + reach,
		})
	}
	if bottomRight {
		region.Add(render.Scissor{
			Left: min(old.Right, next.Right) - reach, Top: min(old.Bottom, next.Bottom) - reach,
			Right: max(old.Right, next.Right) + reach, Bottom: max(old.Bottom, next.Bottom) + reach,
		})
	}
}

// addEdgeDamage adds a band of reach pixels around each edge that moved between
// old and next, as the rounded corner or shadow of that edge changed inside the
// overlapping fill.
func addEdgeDamage(region *Region, old, next render.Scissor, reach int) {
	if old.Left != next.Left {
		region.Add(render.Scissor{Left: min(old.Left, next.Left) - reach, Top: min(old.Top, next.Top) - reach, Right: max(old.Left, next.Left) + reach, Bottom: max(old.Bottom, next.Bottom) + reach})
	}
	if old.Right != next.Right {
		region.Add(render.Scissor{Left: min(old.Right, next.Right) - reach, Top: min(old.Top, next.Top) - reach, Right: max(old.Right, next.Right) + reach, Bottom: max(old.Bottom, next.Bottom) + reach})
	}
	if old.Top != next.Top {
		region.Add(render.Scissor{Left: min(old.Left, next.Left) - reach, Top: min(old.Top, next.Top) - reach, Right: max(old.Right, next.Right) + reach, Bottom: max(old.Top, next.Top) + reach})
	}
	if old.Bottom != next.Bottom {
		region.Add(render.Scissor{Left: min(old.Left, next.Left) - reach, Top: min(old.Bottom, next.Bottom) - reach, Right: max(old.Right, next.Right) + reach, Bottom: max(old.Bottom, next.Bottom) + reach})
	}
}

// AddSuffix adds the pixels that differ between an old and a new rectangle
// suffix. Rectangles that draw nothing take no part. When a rectangle without
// an ID, a repeated ID, or a reordering of existing shapes cannot be matched
// across slots, the whole suffixes damage.
func (damage *RectangleDamage) AddSuffix(region *Region, old, next []render.Rectangle, scale float32) {
	addAll := func() {
		for index := range old {
			region.Add(Box(&old[index], scale))
		}
		for index := range next {
			region.Add(Box(&next[index], scale))
		}
	}
	empty := func(rectangle *render.Rectangle) bool {
		box := Box(rectangle, scale)
		return box.Right <= box.Left || box.Bottom <= box.Top
	}
	for index := range old {
		if !empty(&old[index]) && old[index].ID == 0 {
			addAll()
			return
		}
	}
	for index := range next {
		if !empty(&next[index]) && next[index].ID == 0 {
			addAll()
			return
		}
	}
	if damage.byID == nil {
		damage.byID = make(map[scene.ID]int, len(old))
	}
	clear(damage.byID)
	for index := range old {
		if empty(&old[index]) {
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
		rectangle := next[index]
		if empty(&rectangle) {
			continue
		}
		at, found := damage.byID[rectangle.ID]
		if !found {
			region.Add(Box(&rectangle, scale))
			continue
		}
		if at < previousAt {
			reordered = true
		}
		previousAt = max(previousAt, at)
		if previous := old[at]; previous != rectangle {
			damage.AddChanged(region, &previous, &rectangle, scale)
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
