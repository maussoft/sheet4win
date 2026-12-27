//go:build windows

package ui

// Editing a cell. Typing in the grid, F2 or a double click opens an edit
// box over the cell; the formula bar shows the same text and can be
// typed in as well. Enter, Tab and their Shift forms store the text and
// move on, Esc cancels, Alt+Enter starts a new line in the cell. Typing
// started by a key is in "enter" mode, where the arrow keys store the
// text and move (or, in a formula after an operator, point at cells);
// F2 switches to "edit" mode, where they move the caret.

import (
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

type cellEditor struct {
	g         *Grid
	h         win.HWND // the edit box over the cell
	on        bool
	enterMode bool
	syncing   bool

	// A reference inserted by pointing, as UTF-16 offsets in the text;
	// ptStart < 0 when there is none.
	ptStart, ptEnd int
	ptCur, ptExt   sheet.Addr // the cells pointed at with the keyboard
}

const (
	cellEditID = 0x7201

	emGetSel     = 0x00B0
	emSetSel     = 0x00B1
	emReplaceSel = 0x00C2
	emSetMargins = 0x00D3
	enChange     = 0x0300
)

func syscallUTF16(s string) ([]uint16, error) { return syscall.UTF16FromString(s) }

// newCellEditor sets up the editor of a grid; its edit box is made by
// create, when the grid window exists.
func newCellEditor(g *Grid) *cellEditor {
	e := &cellEditor{g: g, ptStart: -1}
	on := g.ctl.On()
	on.WmCommand(cellEditID, co.CMD(enChange), func() {
		if !e.syncing {
			e.g.a.editChanged(e.text(), e.h)
		}
	})
	on.WmCtlColorEdit(func(p ui.WmCtlColor) win.HBRUSH {
		bg := e.background()
		procSetTextColor.Call(uintptr(p.Hdc()), uintptr(e.foreground()))
		procSetBkColor.Call(uintptr(p.Hdc()), uintptr(bg))
		return win.HBRUSH(solidBrush(bg))
	})
	return e
}

func (e *cellEditor) create() {
	g := e.g
	hInst, _ := g.Hwnd().HInstance()
	style := uintptr(co.WS_CHILD) | 0x0004 | 0x0080 | 0x0040 // ES_MULTILINE | ES_AUTOHSCROLL | ES_AUTOVSCROLL
	h, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(utf16Ptr("EDIT"))), 0, style,
		0, 0, 10, 10, uintptr(g.Hwnd()), cellEditID, uintptr(hInst), 0)
	e.h = win.HWND(h)
	subclassEdit(e.h, editCell, g.a)
}

func (e *cellEditor) active() bool { return e.on }

func (e *cellEditor) style() sheet.Style {
	return e.g.a.doc.WB.CellStyle(e.g.sheet(), e.g.active())
}

func (e *cellEditor) background() uint32 {
	if c, ok := rgb(e.style().Fill); ok {
		return c
	}
	return colors.cell
}

func (e *cellEditor) foreground() uint32 {
	if c, ok := rgb(e.style().Color); ok {
		return c
	}
	return colors.cellText
}

// open shows the edit box with text, the caret at the end.
func (e *cellEditor) open(text string, enterMode bool) {
	e.on = true
	e.enterMode = enterMode
	e.ptStart = -1
	e.h.SendMessage(co.WM_SETFONT, win.WPARAM(e.g.font(e.style())), 0)
	e.setText(text)
	e.place()
	e.h.ShowWindow(co.SW_SHOW)
	e.focus()
	n := len(utf16.Encode([]rune(text)))
	e.h.SendMessage(emSetSel, win.WPARAM(n), win.LPARAM(n))
}

func (e *cellEditor) focus() {
	if e.on {
		e.h.SetFocus()
	}
}

func (e *cellEditor) close() {
	e.on = false
	e.ptStart = -1
	e.h.ShowWindow(co.SW_HIDE)
	invalidate(e.g.Hwnd())
}

func (e *cellEditor) text() string { return windowText(e.h) }

// setText changes the text without telling the app.
func (e *cellEditor) setText(s string) {
	e.syncing = true
	setWindowText(e.h, toCRLF(s))
	e.syncing = false
	if e.on {
		e.place()
	}
}

// place puts the edit box over the cell, as wide as the text needs.
func (e *cellEditor) place() {
	if !e.on {
		return
	}
	g := e.g
	rows, cols := g.rows(), g.cols()
	rc, ok := g.cellRect(g.cur, rows, cols)
	if !ok {
		// Scrolled away: keep editing, out of sight.
		e.h.SetWindowPos(0, win.POINT{X: -1000, Y: -1000}, win.SIZE{Cx: 10, Cy: 10}, co.SWP_NOZORDER|co.SWP_NOACTIVATE)
		return
	}
	client := g.client()
	hdc, _, _ := procGetDC.Call(uintptr(e.h))
	old, _, _ := procSelectObject.Call(hdc, e.g.font(e.style()))
	lines := splitLines(e.text())
	w := int32(0)
	for _, l := range lines {
		w = max(w, textWidth(hdc, l+"W"))
	}
	var tm textMetric
	procGetTextMetricsW.Call(hdc, uintptr(unsafe.Pointer(&tm)))
	procSelectObject.Call(hdc, old)
	procReleaseDC.Call(uintptr(e.h), hdc)
	pad := px(3)
	width := max(rc.Right-rc.Left-1, min(w+2*pad, client.Right-rc.Left-1))
	height := max(rc.Bottom-rc.Top-1, min(tm.Height*int32(len(lines))+px(2), client.Bottom-rc.Top-1))
	e.h.SetWindowPos(0, win.POINT{X: rc.Left, Y: rc.Top}, win.SIZE{Cx: width, Cy: height}, co.SWP_NOZORDER|co.SWP_NOACTIVATE)
	e.h.SendMessage(emSetMargins, 3, win.LPARAM(uint32(pad)|uint32(pad)<<16)) // EC_LEFTMARGIN | EC_RIGHTMARGIN
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			l := s[start:i]
			if len(l) > 0 && l[len(l)-1] == '\r' {
				l = l[:len(l)-1]
			}
			out = append(out, l)
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// toCRLF gives the line breaks of an edit control.
func toCRLF(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			out = append(out, '\r')
		}
		out = append(out, s[i])
	}
	return string(out)
}

// selection of an edit control, in UTF-16 units.
func editSel(h win.HWND) (int, int) {
	var s, e uint32
	h.SendMessage(emGetSel, win.WPARAM(unsafe.Pointer(&s)), win.LPARAM(unsafe.Pointer(&e)))
	return int(s), int(e)
}

// canPoint tells whether clicking a cell now inserts its reference: in a
// formula, after an operator, a parenthesis, a comma or a reference just
// inserted by pointing.
func (e *cellEditor) canPoint() bool {
	text := utf16.Encode([]rune(e.text()))
	if len(text) == 0 || text[0] != '=' {
		return false
	}
	s, end := editSel(e.h)
	if e.ptStart >= 0 && end == e.ptEnd {
		return true
	}
	if s != end || s == 0 || s > len(text) {
		return false
	}
	switch text[s-1] {
	case '=', '(', ',', '+', '-', '*', '/', '^', '&', '<', '>', ':', ';', ' ':
		return true
	}
	return false
}

// point puts the reference to the range from a to b in the formula, in
// place of the one pointed at before.
func (e *cellEditor) point(a, b sheet.Addr) {
	text := utf16.Encode([]rune(e.text()))
	s, end := editSel(e.h)
	if e.ptStart >= 0 && end == e.ptEnd {
		s = e.ptStart
	}
	r := e.g.withMerges(sheet.Range{From: a, To: b}.Norm())
	if m, ok := e.g.sheet().MergeAt(a); ok && m == r {
		r.To = r.From // merged cells are one cell
	}
	ref := r.String()
	if sh := e.g.a.pointSheet(); sh != "" {
		ref = formula.QuoteSheet(sh) + "!" + ref
	}
	u := utf16.Encode([]rune(ref))
	out := append(append(append([]uint16{}, text[:s]...), u...), text[min(end, len(text)):]...)
	e.ptStart, e.ptEnd = s, s+len(u)
	e.ptCur, e.ptExt = a, b
	e.syncing = true
	setWindowText(e.h, string(utf16.Decode(out)))
	e.syncing = false
	e.h.SendMessage(emSetSel, win.WPARAM(e.ptEnd), win.LPARAM(e.ptEnd))
	e.place()
	e.g.a.editChanged(e.text(), e.h)
	ptStart, ptEnd := e.ptStart, e.ptEnd
	e.ptStart, e.ptEnd = ptStart, ptEnd // editChanged may reset them
	invalidate(e.g.Hwnd())
}

// refs are the ranges the formula being edited refers to on this sheet,
// for drawing them in colour.
func (e *cellEditor) refs() []sheet.Range {
	text := e.text()
	if len(text) < 2 || text[0] != '=' {
		return nil
	}
	name := e.g.sheet().Name
	var out []sheet.Range
	for _, t := range formula.Refs(text[1:]) {
		r := t.Ref
		if r == nil || r.Invalid || r.Sheet != "" && !equalFold(r.Sheet, name) {
			continue
		}
		out = append(out, sheet.Range{From: r.From, To: r.To}.Norm())
	}
	return out
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return len([]rune(a)) == len([]rune(b)) && lower(a) == lower(b)
	}
	return lower(a) == lower(b)
}

func lower(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= 'A' && r <= 'Z' {
			out[i] = r + 32
		}
	}
	return string(out)
}

// ---- the keyboard of the edit boxes ----

type editKind int

const (
	editCell editKind = iota
	editBar
	editName
)

var (
	subclassProc  uintptr
	subclassKinds = map[win.HWND]editKind{}
	subclassApp   *App
)

// subclassEdit sends the keys of an edit box to keyInEdit first.
func subclassEdit(h win.HWND, kind editKind, a *App) {
	if subclassProc == 0 {
		subclassProc = syscall.NewCallback(editProc)
	}
	subclassKinds[h] = kind
	subclassApp = a
	procSetWindowSubclass.Call(uintptr(h), subclassProc, 1, 0)
}

const (
	wmKeyDown    = 0x0100
	wmChar       = 0x0102
	wmSysKeyDown = 0x0104
	wmGetDlgCode = 0x0087
)

func editProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	h := win.HWND(hwnd)
	kind := subclassKinds[h]
	a := subclassApp
	switch msg {
	case wmGetDlgCode:
		return uintptr(co.DLGC_WANTALLKEYS | co.DLGC_WANTARROWS | co.DLGC_WANTCHARS | co.DLGC_HASSETSEL)
	case wmKeyDown:
		if a != nil && a.keyInEdit(kind, co.VK(wParam)) {
			return 0
		}
	case wmSysKeyDown:
		if co.VK(wParam) == co.VK_RETURN && kind != editName {
			// Alt+Enter: a line break in the cell.
			h.SendMessage(emReplaceSel, 1, win.LPARAM(unsafe.Pointer(utf16Ptr("\r\n"))))
			return 0
		}
	case wmChar:
		switch wParam {
		case '\r', '\t', 27, '\n':
			return 0 // handled as keys; no beep
		}
		if a != nil && kind == editCell {
			a.grid.ed.ptStart = -1
		}
	}
	r, _, _ := procDefSubclassProc.Call(hwnd, msg, wParam, lParam)
	return r
}

// keyInEdit handles the keys that end or steer editing; it reports
// whether it used the key.
func (a *App) keyInEdit(kind editKind, vk co.VK) bool {
	shift, ctrl := keyDown(co.VK_SHIFT), keyDown(co.VK_CONTROL)
	if kind == editName {
		switch vk {
		case co.VK_RETURN:
			a.goTo(windowText(a.fb.name))
			return true
		case co.VK_ESCAPE:
			a.selectionChanged()
			a.grid.Hwnd().SetFocus()
			return true
		}
		return false
	}
	e := a.grid.ed
	switch vk {
	case co.VK_RETURN:
		if !e.on {
			a.startEdit("", true, false)
		}
		if ctrl {
			a.commitRange(shift)
			return true
		}
		a.commitEdit(map[bool]int{false: 1, true: -1}[shift], 0)
		return true
	case co.VK_TAB:
		if !e.on {
			return false
		}
		a.commitEdit(0, map[bool]int{false: 1, true: -1}[shift])
		return true
	case co.VK_ESCAPE:
		a.cancelEdit()
		return true
	case co.VK_F4:
		if !e.on || keyDown(co.VK_MENU) {
			return false
		}
		h := e.h
		if kind == editBar {
			h = a.fb.edit
		}
		a.cycleRef(h)
		return true
	case co.VK_F2:
		if kind == editCell {
			e.enterMode = !e.enterMode
			a.updateStatus()
			return true
		}
	case co.VK_UP, co.VK_DOWN, co.VK_LEFT, co.VK_RIGHT:
		if kind != editCell || !e.enterMode {
			return false
		}
		dr, dc := 0, 0
		switch vk {
		case co.VK_UP:
			dr = -1
		case co.VK_DOWN:
			dr = 1
		case co.VK_LEFT:
			dc = -1
		case co.VK_RIGHT:
			dc = 1
		}
		if e.canPoint() {
			// Point at a cell with the keyboard.
			if e.ptStart < 0 {
				e.ptCur, e.ptExt = a.grid.cur, a.grid.cur
			}
			if shift {
				e.ptExt = a.grid.step(e.ptExt, dr, dc)
			} else {
				e.ptCur = a.grid.step(e.ptCur, dr, dc)
				e.ptExt = e.ptCur
			}
			a.grid.scrollTo(e.ptExt)
			e.point(e.ptCur, e.ptExt)
			return true
		}
		a.commitEdit(dr, dc)
		return true
	}
	return false
}
