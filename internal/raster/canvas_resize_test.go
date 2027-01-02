package raster

import "testing"

func TestResizeKeepReusesRowsAndClearsExposedPixels(t *testing.T) {
	c := NewCanvas(810, 600)
	for i := range c.Pix {
		c.Pix[i] = byte(1 + i%255)
	}
	first, stride := &c.Pix[0], c.Stride
	c.ResizeKeep(790, 580)
	c.ResizeKeep(805, 600)
	if first != &c.Pix[0] || stride != c.Stride {
		t.Fatal("small resizes moved retained rows")
	}
	for _, size := range [][2]int{{805, 600}, {820, 620}, {825, 624}, {60, 50}} {
		c.ResizeKeep(size[0], size[1])
		for y := range c.Height {
			for x := range c.Width * 4 {
				var want byte
				if y < 580 && x < 790*4 {
					want = byte(1 + (y*stride+x)%255)
				}
				if got := c.Pix[y*c.Stride+x]; got != want {
					t.Fatalf("%dx%d byte %d row %d: got %d, want %d", c.Width, c.Height, x, y, got, want)
				}
			}
		}
	}
	if cap(c.Pix) > 60*50*5 {
		t.Fatalf("retained %d bytes after shrinking", cap(c.Pix))
	}
}
