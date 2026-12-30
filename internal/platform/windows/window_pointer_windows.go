package windows

import "unsafe"

// contentPointer reports where the pointer is in logical content pixels when
// it is over this window. ok is false when Windows did not answer, so the
// runtime leaves its pointer state alone.
func (state *windowState) contentPointer() (x, y float32, inside, ok bool) {
	if state == nil || state.window == 0 || state.iconic() || state.hiddenByShow {
		return 0, 0, false, true
	}
	var screen point
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&screen))); ok == 0 {
		return 0, 0, false, false
	}
	// WindowFromPoint ignores hidden windows and gives child views their own
	// handle, so a native page or overlay keeps the pointer.
	if windowAtPoint(screen) != state.window {
		return 0, 0, false, true
	}
	client := screen
	if ok, _, _ := screenToClient.Call(state.window, uintptr(unsafe.Pointer(&client))); ok == 0 {
		return 0, 0, false, false
	}
	var bounds rect
	if ok, _, _ := getClientRect.Call(state.window, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return 0, 0, false, false
	}
	if client.X < bounds.Left || client.Y < bounds.Top || client.X >= bounds.Right || client.Y >= bounds.Bottom {
		return 0, 0, false, true
	}
	scale := state.scale
	if scale <= 0 {
		scale = 1
	}
	return float32(client.X-bounds.Left) / scale, float32(client.Y-bounds.Top) / scale, true, true
}

// notifyShown reports the pointer to the runtime once the window has presented
// its first visible frame. Windows sends no mouse move to a window that opens
// under a stationary pointer.
func (state *windowState) notifyShown() {
	if state.shown || state.config.OnShown == nil || !state.ready || state.window == 0 || state.hiddenByShow || state.iconic() {
		return
	}
	x, y, inside, ok := state.contentPointer()
	if !ok {
		return
	}
	state.shown = true
	frame, err := state.config.OnShown(x, y, inside)
	if err != nil {
		state.fail(err)
		return
	}
	if frame.Empty() {
		return
	}
	if err := state.frameWithText(frame, nil, false); err != nil {
		state.fail(err)
	}
}
