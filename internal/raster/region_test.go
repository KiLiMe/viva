package raster

import (
	"math/rand"
	"testing"

	"github.com/vivaui/viva/internal/render"
)

func covers(r *Region, x, y int) int {
	count := 0
	for _, box := range r.Rects() {
		if x >= box.Left && x < box.Right && y >= box.Top && y < box.Bottom {
			count++
		}
	}
	return count
}

// Two small changes far apart, a caret and a clock, repaint only their own pixels.
func TestRegionKeepsDistantChangesApart(t *testing.T) {
	caret := render.Scissor{Left: 300, Top: 500, Right: 302, Bottom: 518}
	clock := render.Scissor{Left: 1180, Top: 4, Right: 1270, Bottom: 22}
	var region Region
	region.Add(caret)
	region.Add(clock)
	region.Limit(render.Scissor{Right: 1280, Bottom: 800})
	if got, want := region.Area(), area(caret)+area(clock); got != want {
		t.Fatalf("region of a caret and a clock covers %d pixels (%+v), want %d", got, region.Rects(), want)
	}
}

// Whatever is added, every added pixel is covered exactly once and the region
// never holds more than RegionRects rectangles: a change beyond them merges
// instead of being dropped.
func TestRegionCoversEveryAddedPixelOnce(t *testing.T) {
	const width, height = 64, 48
	random := rand.New(rand.NewSource(3))
	for round := 0; round < 300; round++ {
		var region Region
		var added []render.Scissor
		for range 1 + random.Intn(12) {
			left, top := random.Intn(width), random.Intn(height)
			box := render.Scissor{Left: left, Top: top, Right: left + 1 + random.Intn(12), Bottom: top + 1 + random.Intn(12)}
			added = append(added, box)
			region.Add(box)
		}
		if len(region.Rects()) > RegionRects {
			t.Fatalf("round %d: %d rectangles, want at most %d", round, len(region.Rects()), RegionRects)
		}
		for y := 0; y < height+12; y++ {
			for x := 0; x < width+12; x++ {
				n := covers(&region, x, y)
				if n > 1 {
					t.Fatalf("round %d: pixel %d,%d is in %d rectangles of %+v", round, x, y, n, region.Rects())
				}
				for _, box := range added {
					if x >= box.Left && x < box.Right && y >= box.Top && y < box.Bottom && n == 0 {
						t.Fatalf("round %d: pixel %d,%d of %+v is not in %+v", round, x, y, box, region.Rects())
					}
				}
			}
		}
	}
}

// Damage that covers most of the canvas is drawn whole, as one rectangle; a
// small part stays as it is, clipped to the canvas.
func TestRegionLimitFallsBackToTheWholeCanvas(t *testing.T) {
	bounds := render.Scissor{Right: 100, Bottom: 100}
	var large Region
	large.Add(render.Scissor{Right: 100, Bottom: 40})
	large.Add(render.Scissor{Top: 70, Right: 100, Bottom: 100})
	large.Limit(bounds)
	if rects := large.Rects(); len(rects) != 1 || rects[0] != bounds {
		t.Fatalf("70%% of the canvas became %+v, want the whole canvas", rects)
	}
	var small Region
	small.Add(render.Scissor{Left: -10, Top: -10, Right: 10, Bottom: 10})
	small.Add(render.Scissor{Left: 90, Top: 90, Right: 120, Bottom: 120})
	small.Limit(bounds)
	if got := small.Area(); got != 200 {
		t.Fatalf("two corners clipped to the canvas cover %d pixels (%+v), want 200", got, small.Rects())
	}
}

func TestRegionKeepsFragmentedDamageDisjoint(t *testing.T) {
	var region Region
	for i := range 96 {
		x, y := (i%12)*30, (i/12)*30
		region.Add(render.Scissor{Left: x, Top: y, Right: x + 4, Bottom: y + 4})
	}
	region.Add(render.Scissor{Left: 1, Top: 1, Right: 335, Bottom: 3})
	for i, box := range region.Rects() {
		for _, other := range region.Rects()[:i] {
			if !empty(intersect(box, other)) {
				t.Fatalf("overlapping damage %v and %v", box, other)
			}
		}
	}
	for i := range 96 {
		if covers(&region, (i%12)*30, (i/12)*30) != 1 {
			t.Fatalf("lost tile %d", i)
		}
	}
}

func TestRegionLimitsDensePopupButKeepsResizeBands(t *testing.T) {
	var region Region
	for i := range 5 {
		region.Add(render.Scissor{Left: 20, Right: 240, Top: i * 25, Bottom: i*25 + 24})
	}
	bounds := render.Scissor{Right: 1920, Bottom: 1080}
	region.Limit(bounds)
	if len(region.Rects()) != 1 || region.Area() != 220*124 {
		t.Fatalf("dense popup: %v", region.Rects())
	}
	region.Reset()
	region.AddDifference(bounds, render.Scissor{Right: 1918, Bottom: 1078})
	region.Limit(bounds)
	if region.Area() != 1920*1080-1918*1078 {
		t.Fatalf("resize repainted unchanged interior: %v", region.Rects())
	}
}

func TestRegionCrossingStripsKeepExactArea(t *testing.T) {
	horizontal := render.Scissor{Top: 50, Right: 110, Bottom: 60}
	vertical := render.Scissor{Left: 50, Right: 60, Bottom: 110}
	var region Region
	for _, pair := range [][2]render.Scissor{{horizontal, vertical}, {vertical, horizontal}} {
		region.Set(pair[0])
		region.Add(pair[1])
		if region.Area() != 2100 || covers(&region, 55, 55) != 1 {
			t.Fatalf("crossing strips: %v", region.Rects())
		}
		region.Reset()
		region.AddDifference(pair[0], pair[1])
		if region.Area() != 2000 || covers(&region, 55, 55) != 0 {
			t.Fatalf("strip difference: %v", region.Rects())
		}
	}
}
