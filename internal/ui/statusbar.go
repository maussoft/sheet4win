//go:build windows

package ui

// The status bar: the mode (Ready, Enter, Edit, Point) at the left; the
// count, average and sum of the selection and the zoom at the right.

import (
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

type StatusBar struct {
	ctl         *ui.Control
	left, right string
}

func newStatusBar(parent ui.Parent) *StatusBar {
	sb := &StatusBar{}
	sb.ctl = ui.NewControl(parent, ui.OptsControl().
		ClassName("Sheet4WinStatus").
		ClassCursor(win.HCURSOR(loadCursor(idcArrow))).
		Style(co.WS_CHILD|co.WS_VISIBLE).
		Size(400, 24))
	on := sb.ctl.On()
	on.WmSize(func(_ ui.WmSize) { invalidate(sb.ctl.Hwnd()) })
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmPaint(sb.paint)
	return sb
}

func (sb *StatusBar) Hwnd() win.HWND { return sb.ctl.Hwnd() }
func (sb *StatusBar) Height() int32  { return px(26) }

// SetText sets the left and right texts.
func (sb *StatusBar) SetText(left, right string) {
	if left != sb.left || right != sb.right {
		sb.left, sb.right = left, right
		invalidate(sb.ctl.Hwnd())
	}
}

func (sb *StatusBar) paint() {
	h := sb.ctl.Hwnd()
	var ps win.PAINTSTRUCT
	hdcW, err := h.BeginPaint(&ps)
	if err != nil {
		return
	}
	defer h.EndPaint(&ps)
	rc, _ := h.GetClientRect()
	buf := newBuffer(uintptr(hdcW), rc.Right, rc.Bottom)
	hdc := buf.hdc
	fillRect(hdc, &rc, colors.bar)
	line(hdc, 0, 0, rc.Right, 0, colors.barLine)
	old, _, _ := procSelectObject.Call(hdc, uiFont(0, 0))
	box := win.RECT{Left: px(12), Top: 0, Right: rc.Right - px(12), Bottom: rc.Bottom}
	drawText(hdc, sb.left, box, dtVCenter|dtSingleLine|dtEndEllipsis, colors.text)
	drawText(hdc, sb.right, box, dtRight|dtVCenter|dtSingleLine, colors.text)
	procSelectObject.Call(hdc, old)
	buf.blit(uintptr(hdcW), 0, 0)
}
