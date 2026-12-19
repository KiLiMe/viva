//go:build !android

package linux

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/vivaui/viva/internal/raster"
	"golang.org/x/sys/unix"
)

// MIT-SHM 1.2 lets a local X server read a private file descriptor. Older
// servers and forwarded displays continue to receive ordinary PutImage strips.
type xcbShmAPI struct {
	id            uintptr
	extensionData func(uintptr, uintptr) *xcbExtensionReply
	query         func(uintptr) xcbVoidCookie
	reply         func(uintptr, xcbVoidCookie, *unsafe.Pointer) *shmVersionReply
	attach        func(uintptr, uint32, int32, uint8) xcbVoidCookie
	detach        func(uintptr, uint32) xcbVoidCookie
	put           func(uintptr, uint32, uint32, uint16, uint16, uint16, uint16, uint16, uint16, int16, int16, uint8, uint8, uint8, uint32, uint32) xcbVoidCookie
}

// Only the prefix through minor_version is read from the XCB reply.
type shmVersionReply struct {
	header       [8]byte
	major, minor uint16
}

var loadXCBShm = sync.OnceValue(func() *xcbShmAPI {
	lib, err := purego.Dlopen("libxcb-shm.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	api := &xcbShmAPI{}
	api.id, err = purego.Dlsym(lib, "xcb_shm_id")
	if err != nil || api.id == 0 {
		purego.Dlclose(lib)
		return nil
	}
	for name, target := range map[string]any{
		"xcb_get_extension_data":      &api.extensionData,
		"xcb_shm_query_version":       &api.query,
		"xcb_shm_query_version_reply": &api.reply,
		"xcb_shm_attach_fd_checked":   &api.attach,
		"xcb_shm_detach":              &api.detach,
		"xcb_shm_put_image_checked":   &api.put,
	} {
		symbol, err := purego.Dlsym(lib, name)
		if err != nil || symbol == 0 {
			purego.Dlclose(lib)
			return nil
		}
		purego.RegisterFunc(target, symbol)
	}
	return api
})

func localShm(win *window) *xcbShmAPI {
	if win.api.fileDescriptor == nil || win.api.library == 0 {
		return nil
	}
	addr, err := unix.Getpeername(int(win.api.fileDescriptor(win.connection)))
	if _, ok := addr.(*unix.SockaddrUnix); err != nil || !ok {
		return nil
	}
	api := loadXCBShm()
	if api == nil {
		return nil
	}
	if ext := api.extensionData(win.connection, api.id); ext == nil || ext.Present == 0 {
		return nil
	}
	var failure unsafe.Pointer
	reply := api.reply(win.connection, api.query(win.connection), &failure)
	freeReply(win.api, failure)
	if reply == nil {
		return nil
	}
	defer win.api.free(unsafe.Pointer(reply))
	if reply.major < 1 || (reply.major == 1 && reply.minor < 2) {
		return nil
	}
	return api
}

type shmUpload struct {
	api     *xcbShmAPI
	probed  bool
	segment uint32
	pixels  []byte
}

func (s *shmUpload) release(win *window) {
	if s.pixels == nil {
		return
	}
	s.api.detach(win.connection, s.segment)
	win.api.flush(win.connection)
	unix.Munmap(s.pixels)
	s.segment, s.pixels = 0, nil
}

func (s *shmUpload) reserve(win *window, size int) bool {
	if size <= len(s.pixels) {
		return true
	}
	s.release(win)
	size += min(size/4, 4<<20)
	fd, err := unix.MemfdCreate("viva-xcb", unix.MFD_CLOEXEC)
	if err != nil {
		return false
	}
	if unix.Ftruncate(fd, int64(size)) != nil {
		unix.Close(fd)
		return false
	}
	mem, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		unix.Close(fd)
		return false
	}
	segment := win.api.generateID(win.connection)
	// XCB owns the descriptor after attach, including on a server error.
	cookie := s.api.attach(win.connection, segment, int32(fd), 1)
	if win.checkRequest("attach shared image", cookie) != nil {
		unix.Munmap(mem)
		return false
	}
	s.segment, s.pixels = segment, mem
	return true
}

func (s *shmUpload) send(r *cpuWindowRenderer, c *raster.Canvas, x, y, w, h int) bool {
	if !s.probed {
		s.api = localShm(r.win)
		s.probed = true
	}
	if s.api == nil {
		return false
	}
	n := w * 4
	if !s.reserve(r.win, n*h) {
		s.api = nil
		return false
	}
	copyPackedRows(s.pixels, c.Pix[y*c.Stride+x*4:], c.Stride, n, h)
	width, height := uint16(w), uint16(h)
	cookie := s.api.put(r.win.connection, r.win.id, r.gc, width, height, 0, 0, width, height, int16(x), int16(y), r.depth, xcbImageFormatZPixmap, 0, s.segment, 0)
	// The server reads asynchronously. Wait before reusing this storage and
	// retry the same rectangle over the wire if the server rejected the image.
	if r.win.checkRequest("put shared image", cookie) != nil {
		s.release(r.win)
		s.api = nil
		return false
	}
	return true
}
