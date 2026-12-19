//go:build !android

package linux

import (
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/vivaui/viva/internal/platform"
	"github.com/vivaui/viva/internal/render"
	"github.com/vivaui/viva/internal/scene"
)

// Mapping/reparenting or uncovering can invalidate pixels again after the
// first Expose. Recover from the server's damage request without pointer input
// or changes to the application's retained scene.
func TestTrayWindowRepaintsLaterExposure(t *testing.T) {
	if os.Getenv("VIVA_TEST_NOTIFICATION_XVFB") != "1" {
		t.Skip("requires a private Xvfb server")
	}
	t.Setenv("VIVA_SOFTWARE_RENDERING", "1")
	a := &linuxApplication{}
	control, err := a.OpenWindow(platform.Config{
		Title: "Viva tray exposure", Width: 180, Height: 66, WindowMode: platform.WindowPanel,
		Rectangles: []render.Rectangle{{Kind: scene.KindRectangle, Bounds: scene.Rect{Width: 180, Height: 66}, Color: scene.Color{Red: 1, Alpha: 1}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.closeAll()
	s := control.(*nativeWindow).state
	drain := func() {
		deadline := time.Now().Add(100 * time.Millisecond)
		for time.Now().Before(deadline) {
			e := s.nextEvent()
			if e == nil {
				time.Sleep(time.Millisecond)
				continue
			}
			closed, err := s.handleEvent(e)
			s.win.api.free(e)
			if err != nil || closed {
				t.Fatalf("dispatch: closed=%v err=%v", closed, err)
			}
		}
	}
	drain()
	if !s.exposed {
		t.Fatal("window never mapped")
	}
	var clearArea func(uintptr, uint8, uint32, int16, int16, uint16, uint16) xcbVoidCookie
	purego.RegisterLibFunc(&clearArea, s.win.api.library, "xcb_clear_area")
	for range 2 {
		clearArea(s.win.connection, 1, s.win.id, 0, 0, 180, 66)
		s.win.api.flush(s.win.connection)
		drain()
		pixel := readWindowPixels(t, s.win, 20, 20, 1, 1)
		if pixel[0] != 0 || pixel[1] != 0 || pixel[2] != 255 {
			t.Fatalf("exposed tray remains blank without pointer input: %v", pixel[:4])
		}
	}
	presents := s.renderer.stats().presents
	drain()
	if got := s.renderer.stats().presents; got != presents {
		t.Fatalf("idle tray keeps repainting: %d -> %d", presents, got)
	}
}

func TestExposureDoesNotPaintHiddenOrForeignWindow(t *testing.T) {
	r := &fakeWindowRenderer{}
	s := &linuxWindowState{win: &window{id: 9}, renderer: r, hidden: true}
	e := xcbExposeEvent{ResponseType: xcbExpose, Window: 9}
	if _, err := s.handleEvent(unsafe.Pointer(&e)); err != nil {
		t.Fatal(err)
	}
	s.hidden = false
	e.Window = 10
	if _, err := s.handleEvent(unsafe.Pointer(&e)); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 0 {
		t.Fatal("painted a hidden or unrelated window", r.calls)
	}
}

func TestResizeCoversOnlyQueuedExposure(t *testing.T) {
	r := &fakeWindowRenderer{deviceWidth: 800, deviceHeight: 600}
	win := &window{id: 9, width: 1100, height: 760, api: &xcbAPI{free: func(unsafe.Pointer) {}}}
	state := &linuxWindowState{win: win, renderer: r}
	expose := xcbExposeEvent{ResponseType: xcbExpose, Window: 9}
	boundary := xcbGenericEvent{ResponseType: xcbButtonPress}
	state.holdEvents(unsafe.Pointer(&expose), unsafe.Pointer(&boundary))
	if err := state.resized(); err != nil {
		t.Fatal(err)
	}
	if state.takeHeld() != unsafe.Pointer(&boundary) || !state.exposed {
		t.Fatal("resize left a redundant exposure or lost the input boundary")
	}
	if _, err := state.handleEvent(unsafe.Pointer(&expose)); err != nil {
		t.Fatal(err)
	}
	if r.count("present") != 2 {
		t.Fatalf("later exposure was lost: %v", r.calls)
	}
}

func TestExposureBeforeQueuedResizePresentsOnce(t *testing.T) {
	for _, resize := range []bool{false, true} {
		r := &fakeWindowRenderer{deviceWidth: 800, deviceHeight: 600}
		expose := xcbExposeEvent{ResponseType: xcbExpose, Window: 9}
		second := expose
		sync := xcbClientEvent{ResponseType: xcbClientMessage, Window: 9, Type: 10, Format: 32}
		sync.Data[0], sync.Data[8] = 11, 42
		cfg := xcbConfigureEvent{ResponseType: xcbConfigureNotify, Window: 9, Width: 900, Height: 600}
		input := xcbGenericEvent{ResponseType: xcbButtonPress}
		queue := []unsafe.Pointer{unsafe.Pointer(&expose), unsafe.Pointer(&second), unsafe.Pointer(&sync)}
		if resize {
			queue = append(queue, unsafe.Pointer(&cfg))
		}
		queue = append(queue, unsafe.Pointer(&input))
		wantFree := len(queue)
		freed := 0
		win := &window{
			id: 9, width: 800, height: 600,
			wmProtocols: 10, syncRequestAtom: 11, syncCounter: &syncCounter{id: 1},
			api: &xcbAPI{
				free: func(unsafe.Pointer) { freed++ },
				pollForEvent: func(uintptr) unsafe.Pointer {
					if len(queue) == 0 {
						return nil
					}
					e := queue[0]
					queue = queue[1:]
					return e
				},
			},
		}
		state := &linuxWindowState{win: win, renderer: r}
		for {
			e := state.nextEvent()
			if e == nil {
				t.Fatal("lost input boundary")
			}
			if e == unsafe.Pointer(&input) {
				win.api.free(e)
				break
			}
			switch e {
			case unsafe.Pointer(&cfg):
				if !win.syncPending.pending {
					t.Fatal("missing resize sync")
				}
				win.width = 900
				if err := state.resized(); err != nil {
					t.Fatal(err)
				}
			case unsafe.Pointer(&sync):
				if !state.exposed {
					t.Fatal("unpaired sync overtook exposure")
				}
			default:
				if _, err := state.handleEvent(e); err != nil {
					t.Fatal(err)
				}
			}
			win.api.free(e)
		}
		if r.count("present") != 1 || freed != wantFree || !state.exposed {
			t.Fatalf("resize=%v calls=%v freed=%d/%d", resize, r.calls, freed, wantFree)
		}
	}
}
func TestLateQueuedResizeDamage(t *testing.T) {
	for _, width := range []uint32{640, 800} {
		r := &fakeWindowRenderer{deviceWidth: width, deviceHeight: 600}
		property := xcbGenericEvent{ResponseType: xcbPropertyNotify}
		exp := xcbExposeEvent{ResponseType: xcbExpose, Window: 9}
		boundary := xcbGenericEvent{ResponseType: xcbConfigureNotify}
		later := exp
		q := []unsafe.Pointer{unsafe.Pointer(&exp), unsafe.Pointer(&boundary), unsafe.Pointer(&later)}
		freed := 0
		w := &window{id: 9, width: 800, height: 600, api: &xcbAPI{pollForEvent: func(uintptr) unsafe.Pointer {
			if len(q) == 0 {
				return nil
			}
			e := q[0]
			q = q[1:]
			return e
		}, free: func(e unsafe.Pointer) {
			if e != unsafe.Pointer(&exp) {
				t.Fatal("wrong event")
			}
			freed++
		}}}
		s := &linuxWindowState{win: w, renderer: r}
		s.holdEvents(unsafe.Pointer(&property))
		if err := s.resized(); err != nil {
			t.Fatal(err)
		}
		if !s.exposed || freed != 1 || s.readEvent() != unsafe.Pointer(&property) || s.readEvent() != unsafe.Pointer(&boundary) || s.readEvent() != unsafe.Pointer(&later) {
			t.Fatal("lost event or wrong order")
		}
		if _, err := s.handleEvent(unsafe.Pointer(&later)); err != nil || r.count("present") != 2 {
			t.Fatal("later exposure lost")
		}
	}
}
