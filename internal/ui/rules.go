//go:build windows

package ui

// What an Excel file says about cells besides their contents: conditional
// formats are drawn, the values for a cell can be chosen from a list, links
// open with Ctrl+click and notes are in the status bar.

import (
	"strings"
	"unicode/utf16"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/rules"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
)

// rulesOf gives the rules of the active sheet; refresh drops them.
func (a *App) rulesOf() *rules.Rules {
	if a.rules == nil || a.rulesSheet != a.sheet() {
		a.rules, a.rulesSheet = rules.New(a.doc.E, a.si), a.sheet()
	}
	return a.rules
}

// styleOf is the style of a cell with the conditional formats applied.
func (g *Grid) styleOf(at sheet.Addr) (sheet.Style, rules.Look) {
	wb := g.a.doc.WB
	st := wb.CellStyle(g.sheet(), at)
	l, ok := g.a.rulesOf().Look(at)
	if !ok {
		return st, l
	}
	if l.Style.Fill != "" {
		st.Fill = l.Style.Fill
	}
	if l.Style.Color != "" {
		st.Color = l.Style.Color
	}
	if l.Style.NumFmt != "" {
		st.NumFmt = l.Style.NumFmt
	}
	st.Bold, st.Italic = st.Bold || l.Style.Bold, st.Italic || l.Style.Italic
	st.Strike, st.Underline = st.Strike || l.Style.Strike, st.Underline || l.Style.Underline
	return st, l
}

// fillCell draws the background of a cell and its data bar. Without a fill it
// draws the colour of an empty cell if always is set.
func (g *Grid) fillCell(hdc uintptr, at sheet.Addr, box win.RECT, always bool) {
	st, l := g.styleOf(at)
	bg, ok := rgb(st.Fill)
	if !ok {
		bg = colors.cell
	}
	if ok || always {
		fillRect(hdc, &box, bg)
	}
	if c, ok := rgb(l.BarColor); ok && l.Bar > 0 {
		bar := win.RECT{Left: box.Left + px(1), Top: box.Top + px(1), Bottom: box.Bottom - px(2)}
		bar.Right = bar.Left + int32(float64(box.Right-box.Left-px(3))*l.Bar)
		fillRect(hdc, &bar, c)
	}
}

// drawShape draws the symbol of a conditional format.
func drawShape(hdc uintptr, icon rules.Icon, x, y, size int32, c uint32) {
	if icon == rules.Dot {
		roundRect(hdc, win.RECT{Left: x, Top: y, Right: x + size, Bottom: y + size}, size, c, c)
		return
	}
	for i := range size {
		switch half := i / 2; icon { // a triangle, line by line
		case rules.Up:
			line(hdc, x+size/2-half, y+i, x+size/2+half+1, y+i, c)
		case rules.Down:
			line(hdc, x+size/2-half, y+size-1-i, x+size/2+half+1, y+size-1-i, c)
		case rules.Right:
			line(hdc, x+size-1-i, y+size/2-half, x+size-1-i, y+size/2+half+1, c)
		}
	}
}

// paintMarks draws the corner of a cell with a note, and the button of the
// list of the active cell.
func (g *Grid) paintMarks(hdc uintptr, rows, cols []span) {
	r := g.a.rulesOf()
	for _, y := range rows {
		for _, x := range cols {
			if x.size == 0 || y.size == 0 || r.Note(sheet.Addr{Row: y.i, Col: x.i}) == "" {
				continue
			}
			box, _ := g.cellRect(sheet.Addr{Row: y.i, Col: x.i}, rows, cols)
			right := box.Right - 1
			for i := range px(6) {
				line(hdc, right-px(6)+i, box.Top+i, right, box.Top+i, 0x0000FF)
			}
		}
	}
	if box, ok := g.listButton(rows, cols); ok {
		fillRect(hdc, &box, colors.bar)
		mid, top := (box.Left+box.Right)/2, (box.Top+box.Bottom)/2-px(2)
		for i := range px(4) {
			line(hdc, mid-px(4)+i, top+i, mid+px(4)-i, top+i, colors.text)
		}
	}
}

// listButton is the place of the button beside the active cell, when it has a
// list of values.
func (g *Grid) listButton(rows, cols []span) (win.RECT, bool) {
	v := g.a.rulesOf().Validation(g.active())
	if v == nil || !v.IsList() || g.ed.active() {
		return win.RECT{}, false
	}
	box, ok := g.cellRect(g.active(), rows, cols)
	if !ok {
		return win.RECT{}, false
	}
	return win.RECT{Left: box.Right, Top: max(box.Top, box.Bottom-px(20)), Right: box.Right + px(18), Bottom: box.Bottom - 1}, true
}

// chooseValue shows the list of the active cell; false when it has none.
func (g *Grid) chooseValue() bool {
	a := g.a
	list := a.rulesOf().Choices(g.active())
	if len(list) == 0 {
		return false
	}
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	for i, s := range list {
		appendMenu(m, mfString, uintptr(i+1), strings.ReplaceAll(s, "&", "&&"))
	}
	pt := win.POINT{X: px(8), Y: px(8)}
	if box, ok := g.cellRect(g.active(), g.rows(), g.cols()); ok {
		pt = win.POINT{X: box.Left, Y: box.Bottom}
	}
	g.Hwnd().ClientToScreenPt(&pt)
	i := int(a.popup(m, pt))
	if i < 1 || i > len(list) {
		return true
	}
	if err := a.doc.Input(a.si, g.active(), list[i-1]); err != nil {
		a.wnd.Hwnd().MessageBox(sentence(err), appName, co.MB_ICONEXCLAMATION)
	}
	a.afterChange()
	return true
}

// checkInput checks what was just typed in a cell against its validation. It
// is taken back when it is not allowed; false means: go on editing.
func (a *App) checkInput(at sheet.Addr, version int) bool {
	if a.doc.Version() == version {
		return true
	}
	r := rules.New(a.doc.E, a.si)
	v := r.Validation(at)
	if v == nil || !v.Check || r.Allowed(at) {
		return true
	}
	title, text := v.ErrorTitle, v.Error
	if title == "" {
		title = appName
	}
	if text == "" {
		text = "This value does not match the rules for this cell."
	}
	switch v.Style {
	case "information":
		ret, _ := a.wnd.Hwnd().MessageBox(text, title, co.MB_OKCANCEL|co.MB_ICONINFORMATION)
		if ret == co.ID_OK {
			return true
		}
	case "warning":
		ret, _ := a.wnd.Hwnd().MessageBox(text+"\n\nKeep the value?", title, co.MB_YESNO|co.MB_ICONEXCLAMATION)
		if ret == co.ID_YES {
			return true
		}
	default:
		a.wnd.Hwnd().MessageBox(text, title, co.MB_ICONERROR)
	}
	a.doc.TakeBack()
	return false
}

// openLink follows the link of a cell; false when it has none. Links of other
// kinds than web pages and mail could start programs, so they stay closed.
func (a *App) openLink(at sheet.Addr) bool {
	target, place := a.rulesOf().Link(at)
	l := strings.ToLower(target)
	switch {
	case target == "" && place == "":
		return false
	case target == "":
		a.goTo(place)
	case strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:"):
		shellOpen(a.wnd.Hwnd(), target)
	default:
		a.wnd.Hwnd().MessageBox("Only links to web pages and mail addresses open from here:\n\n"+target, appName, co.MB_ICONINFORMATION)
	}
	return true
}

// cellHint is about the active cell: its note, the message of its validation
// or its link.
func (a *App) cellHint() string {
	r := a.rulesOf()
	one := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	if n := r.Note(a.grid.active()); n != "" {
		return "Note: " + one(n)
	}
	if v := r.Validation(a.grid.active()); v != nil && v.Prompt+v.PromptTitle != "" {
		return one(v.PromptTitle + " " + v.Prompt)
	}
	if target, place := r.Link(a.grid.active()); target+place != "" {
		return "Ctrl+click opens " + target + place
	}
	return ""
}

// cycleRef changes the references at the cursor between A1, $A$1, A$1 and $A1
// (F4).
func (a *App) cycleRef(h win.HWND) {
	u, _ := syscallUTF16(windowText(h))
	if len(u) < 2 || u[0] != '=' {
		return
	}
	u = u[:len(u)-1]
	s, e := editSel(h)
	s, e = min(max(s, 1), len(u)), min(max(e, 1), len(u))
	bytes := func(u []uint16) int { return len(string(utf16.Decode(u))) }
	src, from, to := formula.CycleRef(string(utf16.Decode(u[1:])), bytes(u[1:s]), bytes(u[1:e]))
	units := func(s string) int { return 1 + len(utf16.Encode([]rune(s))) }
	setWindowText(h, "="+src)
	a.editChanged(windowText(h), h)
	h.SendMessage(emSetSel, win.WPARAM(units(src[:from])), win.LPARAM(units(src[:to])))
}

// visibleSheet finds the sheet next to i that is not hidden, in direction d,
// or -1.
func (a *App) visibleSheet(i, d int) int {
	for i += d; i >= 0 && i < len(a.doc.WB.Sheets); i += d {
		if a.doc.WB.Sheets[i].State == sheet.Visible {
			return i
		}
	}
	return -1
}

// unhideSheet shows a hidden sheet again, after asking which.
func (a *App) unhideSheet() {
	var list []int
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	for i, s := range a.doc.WB.Sheets {
		if s.State == sheet.Hidden {
			list = append(list, i)
			appendMenu(m, mfString, uintptr(len(list)), strings.ReplaceAll(s.Name, "&", "&&"))
		}
	}
	if len(list) == 0 {
		return
	}
	i := 1
	if len(list) > 1 {
		pt := win.POINT{X: px(8), Y: 0}
		a.tabs.Hwnd().ClientToScreenPt(&pt)
		i = int(a.popup(m, pt))
	}
	if i >= 1 && i <= len(list) && a.doc.HideSheet(list[i-1], false) == nil {
		a.switchSheet(list[i-1])
		a.afterChange()
	}
}

func (a *App) hasHidden() bool {
	for _, s := range a.doc.WB.Sheets {
		if s.State == sheet.Hidden {
			return true
		}
	}
	return false
}
