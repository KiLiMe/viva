package raster

import (
	"testing"

	"github.com/vivaui/viva/internal/render"
	"github.com/vivaui/viva/internal/scene"
)

func rectangleDamageArea(region *Region) int { return region.Area() }

// Inserting a shape in the middle shifts later slots, but shapes matched by ID
// and unchanged do not damage; the inserted shape does.
func TestRectangleDamageSuffixSkipsShiftedShapes(t *testing.T) {
	rect := func(id scene.ID, x, y float32) render.Rectangle {
		return render.Rectangle{ID: id, Bounds: scene.Rect{X: x, Y: y, Width: 20, Height: 10}, Color: scene.Color{Alpha: 1}}
	}
	left, right := rect(1, 0, 0), rect(2, 100, 0)
	caret := rect(3, 40, 20)
	old := []render.Rectangle{left, right}
	next := []render.Rectangle{left, caret, right}
	var damage Region
	var scratch RectangleDamage
	scratch.AddSuffix(&damage, old, next, 1)
	if got, want := rectangleDamageArea(&damage), 20*10; got != want {
		t.Fatalf("inserting a shape damaged %d px, want the shape's %d px", got, want)
	}
}

// Swapping the painting order of overlapping shapes that kept their IDs can
// composite them differently, so the suffix is damaged rather than skipped.
func TestRectangleDamageSuffixDamagesReorderedShapes(t *testing.T) {
	first := render.Rectangle{ID: 1, Bounds: scene.Rect{X: 0, Y: 0, Width: 20, Height: 20}, Color: scene.Color{Red: 1, Alpha: 1}}
	second := render.Rectangle{ID: 2, Bounds: scene.Rect{X: 10, Y: 0, Width: 20, Height: 20}, Color: scene.Color{Blue: 1, Alpha: 1}}
	var damage Region
	var scratch RectangleDamage
	scratch.AddSuffix(&damage, []render.Rectangle{first, second}, []render.Rectangle{second, first}, 1)
	if damage.Area() == 0 {
		t.Fatal("reordered shapes damaged nothing")
	}
}

func TestBoundsDamageMatchesFullRepaint(t *testing.T) {
	for _, scale := range []float32{0, 1.25} {
		for _, kind := range []scene.Kind{scene.KindRectangle, scene.KindShadow} {
			old := render.Rectangle{Kind: kind, Bounds: scene.Rect{X: 15, Y: 20, Width: 160, Height: 90}, Radius: 18, Color: red, Shadow: scene.Shadow{Blur: 4, Spread: 1, OffsetY: 2}}
			for _, width := range []float32{160.25, 173, 25} {
				next := old
				next.Bounds.Width = width
				var damage Region
				var scratch RectangleDamage
				scratch.AddChanged(&damage, &old, &next, scale)
				if damage.Empty() {
					t.Fatalf("missing damage for scale %g, kind %v, width %g", scale, kind, width)
				}
				got, want := NewCanvas(260, 160), NewCanvas(260, 160)
				var r Rasterizer
				r.Draw(got, Params{Scale: scale}, []render.Rectangle{old}, nil)
				r.Draw(got, Params{Scale: scale, Damage: damage.Rects()}, []render.Rectangle{next}, nil)
				r.Draw(want, Params{Scale: scale}, []render.Rectangle{next}, nil)
				for i, v := range want.Pix {
					if got.Pix[i] != v {
						t.Fatalf("scale %g kind %v width %g: mismatch at (%d,%d), damage %v", scale, kind, width, i%got.Stride/4, i/got.Stride, damage.Rects())
					}
				}
			}
		}
	}
}
