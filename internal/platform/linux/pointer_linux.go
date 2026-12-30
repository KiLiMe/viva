package linux

import (
	"unsafe"

	"github.com/vivaui/viva/internal/platform/windowframe"
)

// contentPointer reports where the pointer is in logical content coordinates
// when it is actually over this window. ok is false when the server did not
// answer, so the caller leaves the runtime's pointer state alone.
func (win *window) contentPointer() (x, y float32, inside, ok bool) {
	if win == nil || win.api == nil || win.connection == 0 || win.api.queryPointer == nil || win.api.queryPointerReply == nil {
		return 0, 0, false, false
	}
	// Querying win.id alone still answers while another window covers it, so
	// first make sure this window is the one the pointer really reaches.
	deepest := win.deepestWindowAtPointer()
	if deepest == 0 {
		return 0, 0, false, false
	}
	if deepest != win.id {
		return 0, 0, false, true
	}
	var nativeError unsafe.Pointer
	reply := win.api.queryPointerReply(win.connection, win.api.queryPointer(win.connection, win.id), &nativeError)
	if nativeError != nil {
		win.api.free(nativeError)
	}
	if reply == nil {
		return 0, 0, false, false
	}
	defer win.api.free(unsafe.Pointer(reply))
	if reply.SameScreen == 0 {
		return 0, 0, false, true
	}
	return win.contentPointerAt(reply.WinX, reply.WinY)
}

// contentPointerAt converts a pointer query in the window's device pixels to
// logical content coordinates, removing the margin of a drawn frame.
func (win *window) contentPointerAt(winX, winY int16) (x, y float32, inside, ok bool) {
	scale := win.displayScale()
	x = float32(int32(winX)-int32(win.margin)) / scale
	y = float32(int32(winY)-int32(win.margin)) / scale
	width := float32(windowframe.ContentSize(win.width, win.margin)) / scale
	height := float32(windowframe.ContentSize(win.height, win.margin)) / scale
	return x, y, x >= 0 && y >= 0 && x < width && y < height, true
}

// notifyShown reports the pointer to the runtime once the window is mapped and
// its initial frame has been presented. The rest of the window lifecycle sees
// pointer events, but a pointer resting on a window that opens under it never
// sends one.
func (state *linuxWindowState) notifyShown() error {
	if state.shown || state.hidden || state.config.OnShown == nil || state.win == nil {
		return nil
	}
	x, y, inside, ok := state.win.contentPointer()
	if !ok {
		return nil
	}
	state.shown = true
	frame, err := state.config.OnShown(x, y, inside)
	if err != nil || frame.Empty() {
		return err
	}
	return state.router.present(frame)
}

// contentPointer is contentPointer for the GTK shell, which owns the pointer
// and knows the window under it.
func (w *gtkWindow) contentPointer() (x, y float32, inside, ok bool) {
	if w == nil || w.closed {
		return 0, 0, false, false
	}
	// On Wayland the content's input surface is Viva's own wl_pointer target,
	// which GDK does not follow; the session records the pointer focus instead.
	if w.wl != nil && w.wl.s != nil {
		if w.wl.s.focus != w.wl {
			return 0, 0, false, true
		}
		x, y = float32(w.wl.x), float32(w.wl.y)
		return x, y, x >= 0 && y >= 0 && x < w.width && y < w.height, true
	}
	if w.g == nil {
		return 0, 0, false, false
	}
	g := w.g
	display := g.gdkDisplayDefault()
	if display == 0 {
		return 0, 0, false, false
	}
	seat := g.gdkDisplaySeat(display)
	if seat == 0 {
		return 0, 0, false, false
	}
	pointer := g.gdkSeatPointer(seat)
	if pointer == 0 || g.gdkDeviceWindowAt == nil {
		return 0, 0, false, false
	}
	target := g.widgetGetWindow(w.area)
	if target == 0 {
		return 0, 0, false, false
	}
	var windowX, windowY int32
	window := g.gdkDeviceWindowAt(pointer, &windowX, &windowY)
	if window == 0 {
		// X11 owns a global pointer query; Wayland's GDK query cannot see a
		// pointer that is not over one of its own surfaces.
		return 0, 0, false, !w.app.wayland
	}
	if window != target {
		return 0, 0, false, true
	}
	lx, ly := w.logical(float64(windowX), float64(windowY))
	return lx, ly, lx >= 0 && ly >= 0 && lx < w.width && ly < w.height, true
}

// notifyShown reports the pointer to the runtime once the first frame has been
// drawn. It runs from an idle source so presenting the hover frame cannot
// reenter the draw or present that scheduled it.
func (w *gtkWindow) notifyShown() {
	if w.closed || w.shown || w.config.OnShown == nil {
		return
	}
	x, y, inside, ok := w.contentPointer()
	if !ok {
		return
	}
	w.shown = true
	if inside {
		// The cursor follows the window the pointer is over, as it does for
		// every pointer event; a window can be drawn before focus arrives.
		w.app.active = w
	}
	frame, err := w.config.OnShown(x, y, inside)
	if err != nil {
		w.app.fail(err)
		return
	}
	if frame.Empty() {
		return
	}
	w.present(frame, nil)
}
