//go:build windows

package ui

// The formula bar (the name box, "fx" and the contents of the active
// cell) and the sheet tabs at the bottom.

import (
	"unsafe"

	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// FormulaBar holds the name box and the formula edit box.
type FormulaBar struct {
	ctl     *ui.Control
	a       *App
	name    win.HWND
	edit    win.HWND
	syncing bool
	grey    bool // the formula of another cell, see edit.Doc.BarText
}

const (
	nameBoxID = 0x7301
	barEditID = 0x7302
)

func newFormulaBar(a *App, parent ui.Parent) *FormulaBar {
	fb := &FormulaBar{a: a}
	fb.ctl = ui.NewControl(parent, ui.OptsControl().
		ClassName("Sheet4WinFormulaBar").
		ClassCursor(win.HCURSOR(loadCursor(idcArrow))).
		Style(co.WS_CHILD|co.WS_VISIBLE|co.WS_CLIPCHILDREN).
		Size(400, 30))
	on := fb.ctl.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		hInst, _ := fb.ctl.Hwnd().HInstance()
		mk := func(id uintptr, style uintptr) win.HWND {
			h, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(utf16Ptr("EDIT"))), 0,
				uintptr(co.WS_CHILD|co.WS_VISIBLE|co.WS_TABSTOP)|style, 0, 0, 10, 10, uintptr(fb.ctl.Hwnd()), id, uintptr(hInst), 0)
			hw := win.HWND(h)
			hw.SendMessage(co.WM_SETFONT, win.WPARAM(uiFont(0, 0)), 0)
			return hw
		}
		fb.name = mk(nameBoxID, 0x0080)        // ES_AUTOHSCROLL
		fb.edit = mk(barEditID, 0x0080|0x0004) // ES_AUTOHSCROLL | ES_MULTILINE (for Alt+Enter)
		subclassEdit(fb.name, editName, a)
		subclassEdit(fb.edit, editBar, a)
		return 0
	})
	on.WmSize(func(_ ui.WmSize) { fb.layout() })
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmPaint(fb.paint)
	// A click beside the text in a frame goes to its edit box.
	on.WmLButtonDown(func(p ui.WmMouse) {
		name, edit := fb.frames()
		for _, f := range []struct {
			box win.RECT
			h   win.HWND
		}{{name, fb.name}, {edit, fb.edit}} {
			if inRect(f.box, p.Pos()) {
				at := p.Pos()
				fb.Hwnd().ClientToScreenPt(&at)
				f.h.ScreenToClientPt(&at)
				rc, _ := f.h.GetClientRect()
				x := min(max(at.X, 0), max(rc.Right-1, 0))
				y := max(rc.Bottom/2, 0)
				f.h.SendMessage(co.WM_LBUTTONDOWN, 1, win.LPARAM(uint32(x)|uint32(y)<<16))
				f.h.SendMessage(co.WM_LBUTTONUP, 0, win.LPARAM(uint32(x)|uint32(y)<<16))
			}
		}
	})
	on.WmCommand(barEditID, co.EN_CHANGE, func() {
		if !fb.syncing {
			a.editChanged(windowText(fb.edit), fb.edit)
		}
	})
	on.WmCtlColorEdit(func(p ui.WmCtlColor) win.HBRUSH {
		fg := colors.text
		if fb.grey && !a.grid.ed.active() && p.HwndControl() == fb.edit {
			fg = colors.textDim
		}
		procSetTextColor.Call(uintptr(p.Hdc()), uintptr(fg))
		procSetBkColor.Call(uintptr(p.Hdc()), uintptr(colors.field))
		return win.HBRUSH(solidBrush(colors.field))
	})
	return fb
}

func (fb *FormulaBar) Hwnd() win.HWND { return fb.ctl.Hwnd() }
func (fb *FormulaBar) Height() int32  { return px(30) }

// frames are the boxes drawn around the name box and the formula.
func (fb *FormulaBar) frames() (name, edit win.RECT) {
	rc, _ := fb.Hwnd().GetClientRect()
	h := px(26)
	y := (rc.Bottom - h) / 2
	name = win.RECT{Left: px(3), Top: y, Right: px(104), Bottom: y + h}
	left := px(139)
	edit = win.RECT{Left: left, Top: y, Right: max(rc.Right-px(4), left+px(20)), Bottom: y + h}
	return name, edit
}

// layout places the edit boxes in their frames. An edit box draws its text
// at the top, so it is as high as one line and in the middle of the frame.
func (fb *FormulaBar) layout() {
	hdc, _, _ := procGetDC.Call(uintptr(fb.Hwnd()))
	_, h := textSize(hdc, uiFont(0, 0), "Ag")
	procReleaseDC.Call(uintptr(fb.Hwnd()), hdc)
	place := func(e win.HWND, f win.RECT) {
		pad := px(6)
		e.SetWindowPos(0, win.POINT{X: f.Left + pad, Y: f.Top + (f.Bottom-f.Top-h)/2},
			win.SIZE{Cx: f.Right - f.Left - 2*pad, Cy: h}, co.SWP_NOZORDER|co.SWP_NOACTIVATE)
	}
	name, edit := fb.frames()
	place(fb.name, name)
	place(fb.edit, edit)
	invalidate(fb.Hwnd())
}

// SetText shows the contents of the active cell.
func (fb *FormulaBar) SetText(s string) {
	if windowText(fb.edit) == toCRLF(s) {
		return
	}
	fb.syncing = true
	setWindowText(fb.edit, toCRLF(s))
	fb.syncing = false
}

// setGrey tells whether the text shown is the formula of another cell.
func (fb *FormulaBar) setGrey(grey bool) {
	if fb.grey != grey {
		fb.grey = grey
		invalidate(fb.edit)
	}
}

// SetName shows the address of the active cell.
func (fb *FormulaBar) SetName(s string) {
	if procGetFocusHwnd() == fb.name {
		return // being typed in
	}
	if windowText(fb.name) != s {
		setWindowText(fb.name, s)
	}
}

func procGetFocusHwnd() win.HWND {
	h, _, _ := procGetFocus.Call()
	return win.HWND(h)
}

func (fb *FormulaBar) paint() {
	h := fb.Hwnd()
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
	line(hdc, 0, rc.Bottom-1, rc.Right, rc.Bottom-1, colors.barLine)
	// Frames around the edit boxes, and "fx" between them.
	name, edit := fb.frames()
	roundRect(hdc, name, px(4), colors.field, colors.barLine)
	roundRect(hdc, edit, px(4), colors.field, colors.barLine)
	old, _, _ := procSelectObject.Call(hdc, uiFont(10, 0))
	fx := win.RECT{Left: px(6 + 96 + 6), Top: 0, Right: px(6 + 96 + 36), Bottom: rc.Bottom}
	drawText(hdc, "fx", fx, dtCenter|dtVCenter|dtSingleLine, colors.textDim)
	procSelectObject.Call(hdc, old)
	buf.blit(uintptr(hdcW), 0, 0)
}

// ---- sheet tabs ----

// SheetTabs shows a tab for each sheet and a button to add one.
type SheetTabs struct {
	ctl   *ui.Control
	a     *App
	first int // the first tab shown
	rects []win.RECT
	add   win.RECT
	prev  win.RECT
	next  win.RECT
	hot   int // -1 none, -2 add, -3 prev, -4 next
}

func newSheetTabs(a *App, parent ui.Parent) *SheetTabs {
	t := &SheetTabs{a: a, hot: -1}
	t.ctl = ui.NewControl(parent, ui.OptsControl().
		ClassName("Sheet4WinTabs").
		ClassStyle(co.CS_DBLCLKS).
		ClassCursor(win.HCURSOR(loadCursor(idcArrow))).
		Style(co.WS_CHILD|co.WS_VISIBLE).
		Size(400, 28))
	on := t.ctl.On()
	on.WmSize(func(_ ui.WmSize) { invalidate(t.Hwnd()) })
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmPaint(t.paint)
	on.WmMouseMove(func(p ui.WmMouse) {
		if h := t.hit(p.Pos()); h != t.hot {
			t.hot = h
			invalidate(t.Hwnd())
		}
		trackLeave(t.Hwnd())
	})
	on.Wm(co.WM_MOUSELEAVE, func(_ ui.Wm) uintptr {
		t.hot = -1
		invalidate(t.Hwnd())
		return 0
	})
	on.WmLButtonDown(func(p ui.WmMouse) {
		switch h := t.hit(p.Pos()); {
		case h >= 0:
			a.switchSheet(h)
		case h == -2:
			a.command(cmdInsertSheet)
		case h == -3:
			t.first = max(t.first-1, 0)
			invalidate(t.Hwnd())
		case h == -4:
			t.first = min(t.first+1, len(a.doc.WB.Sheets)-1)
			invalidate(t.Hwnd())
		}
	})
	on.WmLButtonDblClk(func(p ui.WmMouse) {
		if h := t.hit(p.Pos()); h >= 0 {
			a.switchSheet(h)
			a.command(cmdRenameSheet)
		}
	})
	on.WmRButtonUp(func(p ui.WmMouse) {
		if h := t.hit(p.Pos()); h >= 0 {
			a.switchSheet(h)
		}
		at := p.Pos()
		t.Hwnd().ClientToScreenPt(&at)
		a.sheetMenu(at)
	})
	return t
}

func (t *SheetTabs) Hwnd() win.HWND { return t.ctl.Hwnd() }
func (t *SheetTabs) Height() int32  { return px(30) }

// Show makes sure the active tab is shown.
func (t *SheetTabs) Show() {
	if t.a.si < t.first {
		t.first = t.a.si
	}
	t.layout()
	for t.a.si > t.first && len(t.rects) > t.a.si-t.first && t.rects[t.a.si-t.first].Right > t.prev.Left {
		t.first++
		t.layout()
	}
	invalidate(t.Hwnd())
}

func (t *SheetTabs) layout() {
	rc, _ := t.Hwnd().GetClientRect()
	hdc, _, _ := procGetDC.Call(uintptr(t.Hwnd()))
	defer procReleaseDC.Call(uintptr(t.Hwnd()), hdc)
	t.add = win.RECT{Left: px(6), Top: px(3), Right: px(34), Bottom: rc.Bottom - px(3)}
	t.next = win.RECT{Left: rc.Right - px(30), Top: px(3), Right: rc.Right - px(4), Bottom: rc.Bottom - px(3)}
	t.prev = win.RECT{Left: t.next.Left - px(28), Top: px(3), Right: t.next.Left - px(2), Bottom: rc.Bottom - px(3)}
	t.rects = t.rects[:0]
	x := t.add.Right + px(6)
	sheets := t.a.doc.WB.Sheets
	t.first = min(t.first, max(len(sheets)-1, 0))
	for i := t.first; i < len(sheets); i++ {
		font := uiFont(0, 0)
		if i == t.a.si {
			font = uiFont(0, 600)
		}
		w, _ := textSize(hdc, font, sheets[i].Name)
		w += px(28)
		if sheets[i].State != sheet.Visible {
			// A hidden sheet has a tab without a width.
			t.rects = append(t.rects, win.RECT{Left: x, Right: x})
			continue
		}
		t.rects = append(t.rects, win.RECT{Left: x, Top: 0, Right: x + w, Bottom: rc.Bottom - px(3)})
		x += w + px(2)
	}
}

func (t *SheetTabs) hit(pt win.POINT) int {
	t.layout()
	switch {
	case inRect(t.add, pt):
		return -2
	case inRect(t.prev, pt) && t.first > 0:
		return -3
	case inRect(t.next, pt) && t.overflow():
		return -4
	}
	for i, r := range t.rects {
		if inRect(r, pt) && r.Right <= t.prev.Left {
			return t.first + i
		}
	}
	return -1
}

func (t *SheetTabs) overflow() bool {
	return len(t.rects) > 0 && t.rects[len(t.rects)-1].Right > t.prev.Left
}

func (t *SheetTabs) paint() {
	h := t.Hwnd()
	var ps win.PAINTSTRUCT
	hdcW, err := h.BeginPaint(&ps)
	if err != nil {
		return
	}
	defer h.EndPaint(&ps)
	t.layout()
	rc, _ := h.GetClientRect()
	buf := newBuffer(uintptr(hdcW), rc.Right, rc.Bottom)
	hdc := buf.hdc
	fillRect(hdc, &rc, colors.bar)
	line(hdc, 0, 0, rc.Right, 0, colors.barLine)
	if t.hot == -2 {
		roundRect(hdc, t.add, px(6), colors.hot, 0xFFFFFFFF)
	}
	isize := int(px(16))
	drawIcon(hdc, "add", (t.add.Left+t.add.Right-int32(isize))/2, (t.add.Top+t.add.Bottom-int32(isize))/2, isize, colors.text)
	// Clip the tabs before the scroll buttons.
	procSaveDC.Call(hdc)
	procIntersectClipRect.Call(hdc, 0, 0, uintptr(t.prev.Left-px(4)), uintptr(rc.Bottom))
	for i, r := range t.rects {
		idx := t.first + i
		if r.Right == r.Left {
			continue
		}
		name := t.a.doc.WB.Sheets[idx].Name
		font := uiFont(0, 0)
		fg := colors.text
		if idx == t.a.si {
			font = uiFont(0, 600)
			box := r
			box.Top -= px(6) // square top edge against the grid
			roundRect(hdc, box, px(6), colors.cell, colors.barLine)
			line(hdc, r.Left+px(8), r.Bottom-px(3), r.Right-px(8), r.Bottom-px(3), colors.selLine)
			line(hdc, r.Left+px(8), r.Bottom-px(2), r.Right-px(8), r.Bottom-px(2), colors.selLine)
		} else if idx == t.hot {
			roundRect(hdc, r, px(6), colors.hot, 0xFFFFFFFF)
		}
		old, _, _ := procSelectObject.Call(hdc, font)
		drawText(hdc, name, r, dtCenter|dtVCenter|dtSingleLine, fg)
		procSelectObject.Call(hdc, old)
	}
	procRestoreDC.Call(hdc, ^uintptr(0))
	if t.first > 0 || t.overflow() {
		for j, b := range []win.RECT{t.prev, t.next} {
			enabled := j == 0 && t.first > 0 || j == 1 && t.overflow()
			fg := colors.textDim
			if enabled {
				fg = colors.text
				if t.hot == -3-j {
					roundRect(hdc, b, px(6), colors.hot, 0xFFFFFFFF)
				}
			}
			icon := []string{"chevron_left", "chevron_right"}[j]
			drawIcon(hdc, icon, (b.Left+b.Right-int32(isize))/2, (b.Top+b.Bottom-int32(isize))/2, isize, fg)
		}
	}
	buf.blit(uintptr(hdcW), 0, 0)
}
