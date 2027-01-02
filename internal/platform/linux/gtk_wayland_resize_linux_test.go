//go:build linux && vivagtk

package linux

import "testing"

func TestWaylandResizeBufferSelection(t *testing.T) {
	s := waylandSurface{buffers: []*wlBuffer{
		{width: 10, height: 10, busy: true},
		{width: 10, height: 10, dead: true},
		{mem: make([]byte, 128)},
		{mem: make([]byte, 512)},
	}}
	if i := s.bufferSlot(10, 10); i != 3 {
		t.Fatalf("expected reusable pool, got %d", i)
	}
	s.buffers[0].busy = false
	if i := s.bufferSlot(10, 10); i != 0 {
		t.Fatalf("expected released exact view, got %d", i)
	}
	s.buffers[0].busy = true
	s.buffers[3].busy = true
	if i := s.bufferSlot(10, 10); i != 2 {
		t.Fatalf("expected replaceable slot, got %d", i)
	}
	s.buffers[2].busy = true
	if b := s.freeBuffer(10, 10); b != nil {
		t.Fatal("reused a buffer before compositor release")
	}
}
