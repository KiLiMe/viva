//go:build !android

package linux

import (
	"bytes"
	"os"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"

	"github.com/vivaui/viva/internal/raster"
	"github.com/vivaui/viva/internal/render"
)

// A pixmap exercises the real X transport without opening a desktop window.
func uploadPixmap(t testing.TB, w, h uint16) *cpuWindowRenderer {
	t.Helper()
	if os.Getenv("VIVA_LINUX_XCB_SMOKE") == "" {
		t.Skip("set VIVA_LINUX_XCB_SMOKE=1 with an X11 display")
	}
	api, conn, screen, err := openSystemConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { api.disconnect(conn) })
	win := &window{api: api, connection: conn, id: api.generateID(conn), depth: screen.RootDepth}
	if err := win.checkRequest("create test pixmap", api.createPixmap(conn, win.depth, win.id, screen.Root, w, h)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { api.freePixmap(conn, win.id) })
	r := &cpuWindowRenderer{win: win, gc: api.generateID(conn), depth: win.depth}
	if err := win.checkRequest("create test GC", api.createGC(conn, r.gc, win.id, 0, nil)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	return r
}

func TestXCBUploadPixels(t *testing.T) {
	r := uploadPixmap(t, 1024, 768)
	c := patternedCanvas(1100, 768)
	c.ResizeKeep(1024, 768)
	for _, box := range []render.Scissor{{Left: 7, Top: 11, Right: 900, Bottom: 600}, c.Bounds(), {Left: 4, Top: 3, Right: 65, Bottom: 24}, c.Bounds()} {
		c.Pix[box.Top*c.Stride+box.Left*4]++
		if err := r.push(c, box); err != nil {
			t.Fatal(err)
		}
		if r.shm != nil && r.shm.pixels != nil && r.scratch != nil {
			t.Fatal("wire upload retained a second packing buffer")
		}
		w, h := box.Right-box.Left, box.Bottom-box.Top
		got := readWindowPixels(t, r.win, int16(box.Left), int16(box.Top), uint16(w), uint16(h))
		for y := range h {
			for x := range w {
				offset := (box.Top+y)*c.Stride + (box.Left+x)*4
				for i := range 3 {
					if got[(y*w+x)*4+i] != c.Pix[offset+i] {
						t.Fatalf("wrong pixel at %d,%d", x, y)
					}
				}
			}
		}
	}
	if r.shm == nil || r.shm.pixels == nil {
		t.Fatal("local MIT-SHM upload did not succeed")
	}
	t.Logf("shared bytes: %d", len(r.shm.pixels))
	r.trimIdle()
	r.trimIdle()
	if r.shm.pixels != nil || r.scratch != nil {
		t.Fatal("idle mapping retained")
	}
}

func BenchmarkXCBCPUUpload(b *testing.B) {
	for _, tc := range []struct {
		name string
		w, h int
	}{{"2MiB", 1024, 512}, {"1080p", 1920, 1080}, {"4K", 3840, 2160}} {
		for _, shm := range []bool{false, true} {
			path := "/wire"
			if shm {
				path = "/shm"
			}
			b.Run(tc.name+path, func(b *testing.B) {
				r := uploadPixmap(b, uint16(tc.w), uint16(tc.h))
				r.noSHM = !shm
				c := raster.NewCanvas(tc.w, tc.h)
				for i := range c.Pix {
					c.Pix[i] = byte(i)
				}
				if err := r.push(c, c.Bounds()); err != nil {
					b.Fatal(err)
				}
				if shm && (r.shm == nil || r.shm.pixels == nil) {
					b.Skip("MIT-SHM unavailable")
				}
				b.ReportAllocs()
				for b.Loop() {
					if err := r.push(c, c.Bounds()); err != nil {
						b.Fatal(err)
					}
					r.win.api.flush(r.win.connection)
				}
			})
		}
	}
}

func TestRejectedShmImageRetriesOverWire(t *testing.T) {
	t.Run("attach", func(t *testing.T) { checkRejectedShm(t, 1, 0) })
	t.Run("put", func(t *testing.T) { checkRejectedShm(t, 2, 1) })
}

func checkRejectedShm(t *testing.T, rejected uint32, wantDetaches int) {
	c := patternedCanvas(1024, 512)
	var calls []putCall
	r := testCPUWindow(c, &calls, true)
	library, err := purego.Dlopen("libxcb-shm.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Skip("libxcb-shm is unavailable")
	}
	detaches := 0
	r.shm = &xImageSegment{
		library: library,
		attach: func(_ uintptr, _ uint32, fd int32, _ uint8) xcbVoidCookie {
			unix.Close(int(fd))
			return xcbVoidCookie{Sequence: 1}
		},
		put: func(uintptr, uint32, uint32, uint16, uint16, uint16, uint16, uint16, uint16, int16, int16, uint8, uint8, uint8, uint32, uint32) xcbVoidCookie {
			return xcbVoidCookie{Sequence: 2}
		},
		detach: func(uintptr, uint32) xcbVoidCookie { detaches++; return xcbVoidCookie{} },
	}
	r.win.api.requestCheck = func(_ uintptr, cookie xcbVoidCookie) *xcbGenericError {
		if cookie.Sequence == rejected {
			return &xcbGenericError{ErrorCode: 1}
		}
		return nil
	}
	r.win.api.free = func(unsafe.Pointer) {}
	if err := r.push(c, c.Bounds()); err != nil {
		t.Fatal(err)
	}
	if detaches != wantDetaches || r.shm != nil || !r.noSHM || r.scratch != nil {
		t.Fatal("failed shared transport still active")
	}
	r.trimIdle()
	if detaches != wantDetaches {
		t.Fatal("idle trim detached a rejected segment again")
	}
	var got []byte
	for _, call := range calls {
		got = append(got, call.data...)
	}
	if !bytes.Equal(got, c.Pix) {
		t.Fatal("wire fallback did not resend the rejected pixels")
	}
}
