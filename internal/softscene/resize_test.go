package softscene

import (
	"bytes"
	"testing"

	"github.com/vivaui/viva/internal/platform"
	"github.com/vivaui/viva/internal/render"
	"github.com/vivaui/viva/internal/scene"
)

func TestResizeRetainedPixelsMatchFullPaint(t *testing.T) {
	panel := render.Rectangle{ID: 1, Kind: scene.KindRectangle, Bounds: scene.Rect{X: 13, Y: 19, Width: 420, Height: 330}, Color: scene.Color{Green: 1, Alpha: 1}}
	s := damageTestScene(t, []render.Rectangle{panel})
	for _, size := range [][2]int{{410, 300}, {403, 302}, {398, 248}, {420, 306}, {74, 61}, {448, 357}} {
		w, h := size[0], size[1]
		if err := s.Resize(w, h); err != nil {
			t.Fatal(err)
		}
		panel.Bounds.Width = float32(w - 20)
		if _, err := s.Apply(platform.Frame{Rectangles: []render.Rectangle{panel}, Update: render.Update{Rebuild: true}}); err != nil {
			t.Fatal(err)
		}
		s.Paint()
		full, err := New(noText{}, w, h, 1, s.Clear, []render.Rectangle{panel}, nil)
		if err != nil {
			t.Fatal(err)
		}
		full.Paint()
		for y := range h {
			start := y * s.Canvas.Stride
			if !bytes.Equal(s.Canvas.Pix[start:start+w*4], full.Canvas.Pix[y*w*4:(y+1)*w*4]) {
				t.Fatalf("%dx%d row %d differs from full paint", w, h, y)
			}
		}
	}
}

func BenchmarkLiveResize(b *testing.B) {
	for _, axis := range []string{"width", "both", "height", "wide"} {
		b.Run(axis, func(b *testing.B) {
			initialWidth := 1920
			if axis == "wide" {
				initialWidth = 1280
			}
			s, err := New(noText{}, initialWidth, 1080, 1, scene.Color{Alpha: 1}, nil, nil)
			if err != nil {
				b.Fatal(err)
			}
			s.Paint()
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				delta := min(i%128, 128-i%128)
				i++
				w, h := initialWidth, 1080
				if axis == "wide" {
					w += 10 * delta
				} else if axis != "height" {
					w += delta
				}
				if axis == "both" || axis == "height" {
					h += delta
				}
				if err := s.Resize(w, h); err != nil {
					b.Fatal(err)
				}
				s.Paint()
			}
		})
	}
}
