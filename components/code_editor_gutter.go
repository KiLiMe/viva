package components

import (
	"sort"

	"github.com/vivaui/viva/gfx"
)

// paintFoldGutter is a function rather than a method so componentgen sees the
// code-editor recipe's dependency on this file and installs it together.
func paintFoldGutter(paint *codePaint, snapshot CodeEditorSnapshot, content gfx.Rect, firstRow int, foldX, foldLane, decorationWidth float32, bounds gfx.Rect) {
	canvas, editor := paint.canvas, paint.editor
	lineHeight := paint.lineHeight
	if foldLane <= 0 || len(snapshot.FoldMarkers) == 0 {
		return
	}
	foldClip := gfx.Rect{X: foldX, Y: content.Y, Width: foldLane, Height: content.Height}
	if decorationWidth > 0 {
		foldClip.Width = min(foldClip.Width, max(0, bounds.X+bounds.Width-foldX))
	}
	canvas.Clip(foldClip)
	// Draw each fold range as a guide in the gutter. Keeping the end line
	// on the marker makes this work while the range is expanded as well as
	// after it is collapsed.
	guide := gfx.RGB(0, 96, 220)
	for _, marker := range snapshot.FoldMarkers {
		start, end := -1, -1
		for index := firstRow; index < len(editor.rows); index++ {
			row := editor.rows[index]
			if !editor.firstOfLine(index) {
				continue
			}
			line := int(row.line)
			if line == marker.Line {
				start = index
			}
			if line > marker.Line && line <= marker.LastLine {
				end = index
			}
		}
		if start >= 0 {
			y := content.Y + float32(start)*lineHeight - editor.scrollY
			bottom := y + lineHeight
			if end >= 0 {
				bottom = content.Y + float32(end+1)*lineHeight - editor.scrollY
			}
			x := foldX + foldLane/2
			canvas.Fill(gfx.Rect{X: x, Y: y + lineHeight/2, Width: 1, Height: max(0, bottom-y-lineHeight/2)}, guide)
		}
	}
	markerIndex := 0
	if firstRow < len(editor.rows) {
		firstLine := int(editor.rows[firstRow].line)
		markerIndex = sort.Search(len(snapshot.FoldMarkers), func(i int) bool { return snapshot.FoldMarkers[i].Line >= firstLine })
	}
	for index := firstRow; index < len(editor.rows); index++ {
		y := content.Y + float32(index)*lineHeight - editor.scrollY
		if y >= content.Y+content.Height {
			break
		}
		row := editor.rows[index]
		if !editor.firstOfLine(index) {
			continue
		}
		for markerIndex < len(snapshot.FoldMarkers) && snapshot.FoldMarkers[markerIndex].Line < int(row.line) {
			markerIndex++
		}
		if markerIndex >= len(snapshot.FoldMarkers) || snapshot.FoldMarkers[markerIndex].Line != int(row.line) {
			continue
		}
		marker := snapshot.FoldMarkers[markerIndex]
		markerIndex++
		label := "Collapse fold"
		if marker.Collapsed {
			label = "Expand fold"
		}
		if marker.Label != "" {
			label = marker.Label
		}
		size := min(float32(16), foldLane)
		button := gfx.Rect{X: foldX + (foldLane-size)/2, Y: y + (lineHeight-size)/2, Width: size, Height: size}
		stroke := gfx.RGB(0, 96, 220)
		canvas.Fill(gfx.Rect{X: button.X, Y: button.Y, Width: button.Width, Height: 1}, stroke)
		canvas.Fill(gfx.Rect{X: button.X, Y: button.Y + button.Height - 1, Width: button.Width, Height: 1}, stroke)
		canvas.Fill(gfx.Rect{X: button.X, Y: button.Y, Width: 1, Height: button.Height}, stroke)
		canvas.Fill(gfx.Rect{X: button.X + button.Width - 1, Y: button.Y, Width: 1, Height: button.Height}, stroke)
		canvas.Fill(gfx.Rect{X: button.X + 3, Y: button.Y + button.Height/2, Width: button.Width - 6, Height: 1}, stroke)
		if marker.Collapsed {
			canvas.Fill(gfx.Rect{X: button.X + button.Width/2, Y: button.Y + 3, Width: 1, Height: button.Height - 6}, stroke)
		}
		if !marker.ID.IsZero() {
			canvas.HitWithOptions(marker.ID, button, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Disabled: snapshot.Disabled})
		}
	}
	canvas.Unclip()
}
