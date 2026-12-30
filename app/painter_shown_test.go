package app

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/internal/platform"
)

// A window opened under a resting pointer has no pointer event to resolve its
// hover and cursor from. The platform reports where the pointer already is
// once the first frame is on screen, and the runtime must resolve it against
// the hits that frame declared.
func TestWindowShownResolvesPointerOverFirstFrame(t *testing.T) {
	var canvas gfx.Canvas
	button, editor := gfx.Item(1), gfx.Item(2)
	config := Config{Title: "shown", Width: 240, Height: 120}
	config.Paint = func(canvas *gfx.Canvas, _ gfx.Size) {
		canvas.HitWithOptions(button, gfx.Rect{Width: 40, Height: 40}, "Button", gfx.HitOptions{
			Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand,
		})
		canvas.HitWithOptions(editor, gfx.Rect{X: 60, Y: 20, Width: 160, Height: 80}, "Editor", gfx.HitOptions{
			Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText,
		})
		background := gfx.Color{Red: 1, Alpha: 1}
		if canvas.Hovered() == editor {
			background = gfx.Color{Green: 1, Alpha: 1}
		}
		canvas.Fill(gfx.Rect{X: 60, Y: 20, Width: 160, Height: 80}, background)
	}
	painter, native, cursor := openShownFixture(t, &canvas, config)
	if cursor.value != CursorArrow {
		t.Fatalf("initial cursor = %v, want the arrow before the pointer is known", cursor.value)
	}
	frame, err := native.OnShown(120, 60, true)
	if err != nil {
		t.Fatal(err)
	}
	if painter.pointer.Hovered() != editor || painter.pointer.HoveredRole() != gfx.RoleTextField || canvas.Hovered() != editor {
		t.Fatalf("hover = %v role = %v painted = %v, want the text editor", painter.pointer.Hovered(), painter.pointer.HoveredRole(), canvas.Hovered())
	}
	if cursor.value != CursorText {
		t.Fatalf("cursor = %v, want the text cursor", cursor.value)
	}
	if frame.Update.Empty() {
		t.Fatal("the hover highlight was resolved without presenting a frame that draws it")
	}
}

// An input event can arrive before the first frame has declared its hits, and
// the pointer may have moved since. The position the platform reports when the
// window is shown is the current one and replaces the early event.
func TestWindowShownReplacesAPointerEventThatArrivedTooEarly(t *testing.T) {
	var canvas gfx.Canvas
	button, editor := gfx.Item(1), gfx.Item(2)
	config := Config{Title: "race", Width: 240, Height: 120}
	config.Paint = func(canvas *gfx.Canvas, _ gfx.Size) {
		canvas.HitWithOptions(button, gfx.Rect{Width: 40, Height: 40}, "Button", gfx.HitOptions{
			Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand,
		})
		canvas.HitWithOptions(editor, gfx.Rect{X: 60, Y: 20, Width: 160, Height: 80}, "Editor", gfx.HitOptions{
			Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText,
		})
	}
	painter, native, cursor := openShownFixture(t, &canvas, config)
	if _, err := painter.pointerEvent(platform.PointerEvent{Kind: platform.PointerMove, X: 10, Y: 10}); err != nil {
		t.Fatal(err)
	}
	if painter.pointer.Hovered() != button || cursor.value != CursorHand {
		t.Fatalf("early event hover = %v cursor = %v, want the button and its hand", painter.pointer.Hovered(), cursor.value)
	}
	if _, err := native.OnShown(120, 60, true); err != nil {
		t.Fatal(err)
	}
	if painter.pointer.Hovered() != editor || canvas.Hovered() != editor || cursor.value != CursorText {
		t.Fatalf("after show hover = %v painted = %v cursor = %v, want the editor and its text cursor", painter.pointer.Hovered(), canvas.Hovered(), cursor.value)
	}
}

// A press keeps the pointer until its release: a late show report must not
// move the press, hover or captured cursor out from under the drag.
func TestWindowShownLeavesAPressAlone(t *testing.T) {
	var canvas gfx.Canvas
	button, editor := gfx.Item(1), gfx.Item(2)
	config := Config{Title: "press", Width: 240, Height: 120}
	config.Paint = func(canvas *gfx.Canvas, _ gfx.Size) {
		canvas.HitWithOptions(button, gfx.Rect{Width: 40, Height: 40}, "Button", gfx.HitOptions{
			Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand,
		})
		canvas.HitWithOptions(editor, gfx.Rect{X: 60, Y: 20, Width: 160, Height: 80}, "Editor", gfx.HitOptions{
			Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText,
		})
	}
	painter, native, cursor := openShownFixture(t, &canvas, config)
	for _, event := range []platform.PointerEvent{
		{Kind: platform.PointerMove, X: 10, Y: 10},
		{Kind: platform.PointerDown, Button: gfx.PointerButtonPrimary, X: 10, Y: 10},
	} {
		if _, err := painter.pointerEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	if painter.pointer.Pressed() != button || cursor.value != CursorHand {
		t.Fatalf("press target = %v cursor = %v, want the button and its hand", painter.pointer.Pressed(), cursor.value)
	}
	if _, err := native.OnShown(120, 60, true); err != nil {
		t.Fatal(err)
	}
	if painter.pointer.Pressed() != button || painter.pointer.Hovered() != button || painter.pointerAt != (gfx.Point{X: 10, Y: 10}) || cursor.value != CursorHand {
		t.Fatalf("show disturbed the press: pressed=%v hovered=%v at=%+v cursor=%v", painter.pointer.Pressed(), painter.pointer.Hovered(), painter.pointerAt, cursor.value)
	}
}

// A pointer outside the content clears a hover an early event left behind.
func TestWindowShownOutsideClearsHover(t *testing.T) {
	var canvas gfx.Canvas
	editor := gfx.Item(2)
	config := Config{Title: "outside", Width: 240, Height: 120}
	config.Paint = func(canvas *gfx.Canvas, _ gfx.Size) {
		canvas.HitWithOptions(editor, gfx.Rect{X: 60, Y: 20, Width: 160, Height: 80}, "Editor", gfx.HitOptions{
			Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText,
		})
	}
	painter, native, cursor := openShownFixture(t, &canvas, config)
	if _, err := painter.pointerEvent(platform.PointerEvent{Kind: platform.PointerMove, X: 120, Y: 60}); err != nil {
		t.Fatal(err)
	}
	if painter.pointer.Hovered() != editor || cursor.value != CursorText {
		t.Fatalf("early hover = %v cursor = %v", painter.pointer.Hovered(), cursor.value)
	}
	if _, err := native.OnShown(0, 0, false); err != nil {
		t.Fatal(err)
	}
	if !painter.pointer.Hovered().IsZero() || !canvas.Hovered().IsZero() || cursor.value != CursorArrow {
		t.Fatalf("after leaving hover = %v painted = %v cursor = %v, want cleared", painter.pointer.Hovered(), canvas.Hovered(), cursor.value)
	}
}

type cursorRecorder struct {
	value Cursor
	sets  int
}

func (recorder *cursorRecorder) set(cursor Cursor) error {
	recorder.value = cursor
	recorder.sets++
	return nil
}

func openShownFixture(t *testing.T, canvas *gfx.Canvas, config Config) (*painter, platform.Config, *cursorRecorder) {
	t.Helper()
	normalized, err := config.normalize()
	if err != nil {
		t.Fatal(err)
	}
	painter, err := newPainter(canvas, &normalized)
	if err != nil {
		t.Fatal(err)
	}
	recorder := &cursorRecorder{value: CursorArrow}
	painter.setCursor = recorder.set
	native, frames := nativeWindowConfig(&normalized, painter)
	if frames != nil {
		t.Cleanup(frames.stop)
	}
	if native.OnShown == nil {
		t.Fatal("the window has no way to report the pointer resting over its first frame")
	}
	return painter, native, recorder
}
