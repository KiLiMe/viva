//go:build linux

package linux

import (
	"bytes"
	"testing"

	"github.com/vivaui/viva/internal/raster"
	"github.com/vivaui/viva/internal/scene"
)

type waylandFrameRecorder struct {
	ops []struct {
		proxy  uintptr
		opcode uint32
	}
	nextCallback uintptr
	flushes      int
	destroys     int
}

func (r *waylandFrameRecorder) count(proxy uintptr, opcode uint32) int {
	n := 0
	for _, op := range r.ops {
		if op.proxy == proxy && op.opcode == opcode {
			n++
		}
	}
	return n
}

func testWaylandCPUSurface(t *testing.T, bufferCount int) (*gtkWindow, *waylandSurface, *waylandFrameRecorder) {
	t.Helper()
	t.Setenv("VIVA_TEST_AUTOCLOSE", "")
	const (
		content     uintptr = 35
		display     uintptr = 50
		wlCallback  uintptr = 77
		firstBuffer uintptr = 80
	)
	rec := &waylandFrameRecorder{}
	c := &wlClient{
		core: map[string]uintptr{"wl_callback": wlCallback},
		version: func(proxy uintptr) uint32 {
			return 4
		},
		marshal: func(proxy uintptr, opcode uint32, iface uintptr, version uint32, flags uint32, args *wlArg) uintptr {
			rec.ops = append(rec.ops, struct {
				proxy  uintptr
				opcode uint32
			}{proxy, opcode})
			if proxy == content && opcode == 3 { // wl_surface.frame
				rec.nextCallback += 100
				return rec.nextCallback
			}
			return 0
		},
		addListener: func(proxy, listener, data uintptr) int32 { return 0 },
		flush:       func(display uintptr) int32 { rec.flushes++; return 0 },
		destroyProxy: func(proxy uintptr) {
			rec.destroys++
		},
	}
	w := &gtkWindow{
		g: &gtkLibrary{}, width: 4, height: 4, scale: 1, ratio: 1,
		scene: &softScene{
			Canvas: raster.NewCanvas(4, 4), Scale: 1,
			Clear: scene.Color{Red: 1, Green: 0.5, Blue: 0.25, Alpha: 1},
		},
	}
	w.scene.DamageAll()
	s := &waylandSurface{
		s: &wlSession{c: c, display: display}, w: w, content: content,
		viewportWidth: 4, viewportHeight: 4,
	}
	for i := range bufferCount {
		b := &wlBuffer{
			s: s, id: firstBuffer + uintptr(i), buffer: 90 + uintptr(i),
			mem: make([]byte, 4*4*4), width: 4, height: 4, stride: 16,
		}
		s.buffers = append(s.buffers, b)
	}
	return w, s, rec
}

// A CPU Wayland frame stays with the compositor through one wl_surface.frame
// callback: changes made before the callback accumulate in the scene and reach
// the screen in one later commit, not stale intermediate frames.
func TestWaylandCPUFrameCallbackThrottlesAndCoalesces(t *testing.T) {
	w, s, rec := testWaylandCPUSurface(t, 2)
	s.presentCPU(w)
	if got := rec.count(35, 6); got != 1 {
		t.Fatalf("commit count after first present = %d, want 1", got)
	}
	if s.frame == 0 {
		t.Fatal("no wl_surface.frame callback requested")
	}
	if s.deferred {
		t.Fatal("first present deferred with a free buffer")
	}
	if !bytes.Equal(s.buffers[0].mem, w.scene.Canvas.Pix[:4*4*4]) {
		t.Fatal("first buffer was not filled from the canvas")
	}
	// The frame callback request must precede the attach and commit it paces.
	frameAt, attachAt, commitAt := -1, -1, -1
	for i, op := range rec.ops {
		if op.proxy == 35 && op.opcode == 3 && frameAt < 0 {
			frameAt = i
		}
		if op.proxy == 35 && op.opcode == 1 && attachAt < 0 {
			attachAt = i
		}
		if op.proxy == 35 && op.opcode == 6 && commitAt < 0 {
			commitAt = i
		}
	}
	if frameAt < 0 || attachAt < 0 || commitAt < 0 || !(frameAt < attachAt && attachAt < commitAt) {
		t.Fatalf("frame/attach/commit order = %d/%d/%d, want frame before attach before commit", frameAt, attachAt, commitAt)
	}

	// While the callback is outstanding another present paints nothing, keeps
	// the damage in the scene and does not commit an older size.
	w.scene.Canvas.Pix[0] = 0xAB
	w.scene.DamageAll()
	before := len(rec.ops)
	s.presentCPU(w)
	if len(rec.ops) != before || rec.flushes != 1 {
		t.Fatalf("present during outstanding frame sent ops: %+v flushes=%d", rec.ops[before:], rec.flushes)
	}
	if !s.deferred || !w.scene.Pending() {
		t.Fatalf("deferred=%v pending=%v, want both true", s.deferred, w.scene.Pending())
	}

	// The callback paints the accumulated damage once into the next free buffer.
	pendingCallback := s.frame
	s.frameCallback(pendingCallback)
	if got := rec.count(35, 6); got != 2 {
		t.Fatalf("commit count after callback = %d, want 2", got)
	}
	if s.frame == 0 || s.frame == pendingCallback {
		t.Fatalf("callback did not request the next frame: %d", s.frame)
	}
	if !bytes.Equal(s.buffers[1].mem, w.scene.Canvas.Pix[:4*4*4]) {
		t.Fatal("second buffer does not contain the coalesced canvas")
	}
	if s.deferred || w.scene.Pending() {
		t.Fatalf("after callback deferred=%v pending=%v, want both false", s.deferred, w.scene.Pending())
	}

	// A callback with nothing new to show clears the gate without presenting.
	lastCallback := s.frame
	ops, flushes := len(rec.ops), rec.flushes
	s.frameCallback(lastCallback)
	if s.frame != 0 || len(rec.ops) != ops || rec.flushes != flushes {
		t.Fatalf("idle callback presented: frame=%d ops=%+v flushes=%d", s.frame, rec.ops[ops:], rec.flushes)
	}
}

// When every wl_shm buffer is with the compositor present keeps the latest
// canvas and waits for a release; a release presents it once, and not before
// an outstanding frame callback.
func TestWaylandCPUWaitsForBufferRelease(t *testing.T) {
	w, s, rec := testWaylandCPUSurface(t, maxBuffers)
	for _, b := range s.buffers {
		b.busy = true
	}
	s.presentCPU(w)
	if !s.deferred {
		t.Fatal("present with all buffers busy should defer")
	}
	if len(rec.ops) != 0 || rec.flushes != 0 || s.frame != 0 {
		t.Fatalf("present with all buffers busy sent ops=%+v flushes=%d frame=%d", rec.ops, rec.flushes, s.frame)
	}
	// Change the canvas after the deferred paint: the release still copies it.
	w.scene.Canvas.Pix[0] = 0x5A

	// A release before any frame callback is outstanding shows the canvas.
	released := s.buffers[2]
	released.busy = false
	released.released()
	if got := rec.count(35, 6); got != 1 {
		t.Fatalf("commit count after buffer release = %d, want 1", got)
	}
	if !released.busy || s.deferred || s.frame == 0 {
		t.Fatalf("after release busy=%v deferred=%v frame=%d", released.busy, s.deferred, s.frame)
	}
	if released.mem[0] != 0x5A {
		t.Fatalf("released buffer pixel = %#x, want 0x5a", released.mem[0])
	}
	if !bytes.Equal(released.mem, w.scene.Canvas.Pix[:4*4*4]) {
		t.Fatal("released buffer does not match the latest canvas")
	}

	// While the callback is outstanding a buffer release still waits.
	w.scene.Canvas.Pix[0] = 0xA5
	w.scene.DamageAll()
	s.presentCPU(w)
	if !s.deferred {
		t.Fatal("present during outstanding frame should defer")
	}
	another := s.buffers[1]
	another.busy = false
	opsBefore := len(rec.ops)
	another.released()
	if len(rec.ops) != opsBefore || !s.deferred {
		t.Fatalf("release before callback presented early: ops=%+v deferred=%v", rec.ops[opsBefore:], s.deferred)
	}
	pendingCallback := s.frame
	s.frameCallback(pendingCallback)
	if got := rec.count(35, 6); got != 2 {
		t.Fatalf("commit count after callback = %d, want 2", got)
	}
	if s.deferred || w.scene.Pending() {
		t.Fatalf("after callback deferred=%v pending=%v, want both false", s.deferred, w.scene.Pending())
	}
}

// Resizing while a frame callback is outstanding leaves the new size pending
// until the callback; only the latest canvas is copied to a buffer then.
func TestWaylandCPUResizeCoalescesDuringOutstandingFrame(t *testing.T) {
	w, s, rec := testWaylandCPUSurface(t, maxBuffers)
	s.presentCPU(w)
	firstCommit := rec.count(35, 6)
	// Change the scene size while the first frame is still with the compositor.
	if err := w.scene.Resize(6, 3); err != nil {
		t.Fatal(err)
	}
	w.width, w.height = 6, 3
	w.scene.DamageAll()
	s.presentCPU(w)
	if rec.count(35, 6) != firstCommit || !s.deferred {
		t.Fatalf("resize presented during outstanding frame: commits=%d deferred=%v", rec.count(35, 6), s.deferred)
	}
	// A new buffer slot for the new size is needed; freeBuffer allocates one via
	// sysmem when the old buffers cannot be reshaped in place. Use a fake slot
	// matching the new size so the test stays allocation-free.
	s.buffers = append(s.buffers, &wlBuffer{
		s: s, id: 1001, buffer: 1002, mem: make([]byte, 6*3*4),
		width: 6, height: 3, stride: 24,
	})
	s.frameCallback(s.frame)
	if got := rec.count(35, 6); got != firstCommit+1 {
		t.Fatalf("commit count after resize callback = %d, want %d", got, firstCommit+1)
	}
	if s.deferred || w.scene.Pending() {
		t.Fatalf("after resize callback deferred=%v pending=%v", s.deferred, w.scene.Pending())
	}
	last := s.buffers[len(s.buffers)-1]
	if !bytes.Equal(last.mem[:72], w.scene.Canvas.Pix[:72]) {
		t.Fatal("new-size buffer was not filled from the resized canvas")
	}
}
