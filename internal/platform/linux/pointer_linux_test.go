package linux

import (
	"math"
	"testing"
)

// A pointer query is in the window's device pixels and includes the margin of
// a drawn frame; the runtime receives logical content pixels.
func TestContentPointerAtUsesLogicalContentCoordinates(t *testing.T) {
	win := &window{width: 448, height: 348, margin: 24}
	win.scaleBits.Store(math.Float32bits(2))
	for _, test := range []struct {
		name       string
		x, y       int16
		wantX      float32
		wantY      float32
		wantInside bool
	}{
		{"inside", 124, 224, 50, 100, true},
		{"content origin", 24, 24, 0, 0, true},
		{"margin grip", 23, 24, -0.5, 0, false},
		{"content far edge", 424, 224, 200, 100, false},
	} {
		x, y, inside, ok := win.contentPointerAt(test.x, test.y)
		if !ok || x != test.wantX || y != test.wantY || inside != test.wantInside {
			t.Errorf("%s: (%v,%v) inside=%v ok=%v, want (%v,%v) inside=%v",
				test.name, x, y, inside, ok, test.wantX, test.wantY, test.wantInside)
		}
	}
}

// The Wayland content input surface is driven by Viva's wl_pointer, so its
// focus and logical subsurface coordinates decide where the pointer is.
func TestGTKWaylandContentPointerFollowsTheSubsurfaceFocus(t *testing.T) {
	w := &gtkWindow{width: 200, height: 150}
	s := &waylandSurface{w: w, s: &wlSession{}}
	w.wl = s
	if _, _, inside, ok := w.contentPointer(); !ok || inside {
		t.Fatalf("without focus: inside=%v ok=%v, want outside", inside, ok)
	}
	s.s.focus = s
	s.x, s.y = 40, 60
	x, y, inside, ok := w.contentPointer()
	if !ok || !inside || x != 40 || y != 60 {
		t.Fatalf("with focus at 40,60: (%v,%v) inside=%v ok=%v", x, y, inside, ok)
	}
	s.x, s.y = 200, 60
	if _, _, inside, ok := w.contentPointer(); !ok || inside {
		t.Fatalf("past the right edge: inside=%v ok=%v, want outside", inside, ok)
	}
}
