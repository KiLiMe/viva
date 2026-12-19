//go:build linux && vivagtk

package linux

import "testing"

func TestGTKClientOrigin(t *testing.T) {
	w := gtkWindow{app: &gtkApplication{}, g: &gtkLibrary{}, ratio: 1.5}
	w.config.HasOrigin = true
	w.config.Origin.X, w.config.Origin.Y = 40, 30
	var gravity int32
	moves := 0
	w.g.windowSetGravity = func(_ uintptr, g int32) { gravity = g }
	w.g.windowMove = func(_ uintptr, x, y int32) {
		moves++
		if gravity != 10 || x != 60 || y != 45 {
			t.Errorf("gravity %d, origin (%d,%d)", gravity, x, y)
		}
	}
	w.placeAtOrigin()
	if moves != 1 {
		t.Fatal("missing initial X11 placement")
	}
	w.app.wayland = true
	w.placeAtOrigin()
	if moves != 1 {
		t.Fatal("Wayland placement belongs to the compositor")
	}
}
