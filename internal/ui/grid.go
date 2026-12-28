//go:build windows

package ui

// The grid: the cells of the active sheet with the row and column
// headers, painted here. It keeps the selection (the active cell and the
// other corner of the selected range), scrolls by whole rows and columns,
// and has frozen rows and columns at the top and left. Typing starts the
// in-cell editor (editor.go); dragging the small square at the corner of
// the selection fills (autofill); dragging a header border resizes.

import (
	"math"
	"strconv"
	"strings"
	"unsafe"

	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/rules"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// Grid is the cell area.
type Grid struct {
	ctl *ui.Control
	a   *App

	top, left              int // the first scrolled row and column (frozen ones come before)
	frozenOf               int // the index of the sheet that frozenRows and frozenCols were seen on
	frozenRows, frozenCols int
	zoom                   float64    // 1 is 100%
	cur, ext               sheet.Addr // cur may be any cell of a merge, see active
	kept                   keptSel

	drag     dragKind
	dragAt   int     // the header being resized
	dragFrom int32   // where the resize started
	dragSize float64 // the size it had, in points
	fillTo   sheet.Range
	hasFill  bool
	resizeTo int32 // the line shown while resizing

	ed    *cellEditor
	fonts map[fontKey]uintptr
	cur2  sheet.Addr // where pointing at cells started
}

type dragKind int

const (
	dragNone dragKind = iota
	dragCells
	dragRows
	dragCols
	dragResizeCol
	dragResizeRow
	dragFill
	dragPoint // pointing at cells for a formula being edited
)

// span is a visible row or column: its index, position and size in pixels.
type span struct {
	i         int
	pos, size int32
}

const gridClass = "Sheet4WinGrid"

func newGrid(a *App, parent ui.Parent) *Grid {
	g := &Grid{a: a, zoom: 1}
	g.ctl = ui.NewControl(parent, ui.OptsControl().
		ClassName(gridClass).
		ClassStyle(co.CS_DBLCLKS).
		ClassCursor(win.HCURSOR(loadCursor(idcCross))).
		Style(co.WS_CHILD|co.WS_VISIBLE|co.WS_VSCROLL|co.WS_HSCROLL|co.WS_CLIPCHILDREN|co.WS_TABSTOP).
		Size(400, 300))
	g.events()
	return g
}

func (g *Grid) Hwnd() win.HWND { return g.ctl.Hwnd() }

const idcCross = 32515 // IDC_CROSS: Excel shows a plus; the cross is the closest stock cursor

// ---- geometry ----

func (g *Grid) sheet() *sheet.Sheet { return g.a.sheet() }

// scale is pixels per point.
func (g *Grid) scale() float64 { return float64(screenDpi()) / 72 * g.zoom }

func (g *Grid) colW(c int) int32 {
	s := g.sheet()
	if s.HiddenCols[c] {
		return 0
	}
	return int32(math.Round(s.ColWidth(c) * g.scale()))
}

func (g *Grid) rowH(r int) int32 {
	s := g.sheet()
	if s.HiddenRows[r] {
		return 0
	}
	return int32(math.Round(s.RowHeight(r) * g.scale()))
}

func (g *Grid) headerH() int32 { return int32(math.Round(float64(px(20)) * math.Max(g.zoom, 0.6))) }

// headerW is the width of the row numbers, for the rows shown.
func (g *Grid) headerW() int32 {
	last := g.top + 100
	digits := max(len(strconv.Itoa(last+1)), 3)
	w := int32(float64(px(8+7*digits)) * math.Max(g.zoom, 0.6))
	return w
}

func (g *Grid) client() win.RECT {
	rc, _ := g.Hwnd().GetClientRect()
	return rc
}

// cols lists the columns shown: the frozen ones, then from left on.
func (g *Grid) cols() []span {
	rc := g.client()
	x := g.headerW()
	var out []span
	s := g.sheet()
	for c := 0; c < s.FrozenCols && c < sheet.MaxCols; c++ {
		w := g.colW(c)
		out = append(out, span{c, x, w})
		x += w
	}
	for c := g.left; c < sheet.MaxCols && x < rc.Right; c++ {
		w := g.colW(c)
		out = append(out, span{c, x, w})
		x += w
	}
	return out
}

func (g *Grid) rows() []span {
	rc := g.client()
	y := g.headerH()
	var out []span
	s := g.sheet()
	for r := 0; r < s.FrozenRows && r < sheet.MaxRows; r++ {
		h := g.rowH(r)
		out = append(out, span{r, y, h})
		y += h
	}
	for r := g.top; r < sheet.MaxRows && y < rc.Bottom; r++ {
		h := g.rowH(r)
		out = append(out, span{r, y, h})
		y += h
	}
	return out
}

func find(spans []span, i int) (span, bool) {
	for _, s := range spans {
		if s.i == i {
			return s, true
		}
	}
	return span{}, false
}

// cellRect is the rectangle of a cell (of its merge, if merged); false
// when it is not shown.
func (g *Grid) cellRect(a sheet.Addr, rows, cols []span) (win.RECT, bool) {
	r := sheet.Range{From: a, To: a}
	if m, ok := g.sheet().MergeAt(a); ok {
		r = m
	}
	return g.rangeRect(r, rows, cols)
}

// rangeRect is the visible part of a range; false when none of it shows.
func (g *Grid) rangeRect(r sheet.Range, rows, cols []span) (win.RECT, bool) {
	var rc win.RECT
	found := false
	for _, row := range rows {
		if row.i < r.From.Row || row.i > r.To.Row {
			continue
		}
		for _, col := range cols {
			if col.i < r.From.Col || col.i > r.To.Col {
				continue
			}
			cell := win.RECT{Left: col.pos, Top: row.pos, Right: col.pos + col.size, Bottom: row.pos + row.size}
			if !found {
				rc, found = cell, true
			} else {
				rc.Left, rc.Top = min(rc.Left, cell.Left), min(rc.Top, cell.Top)
				rc.Right, rc.Bottom = max(rc.Right, cell.Right), max(rc.Bottom, cell.Bottom)
			}
		}
	}
	return rc, found
}

// outside is the size of the rows or columns from..to that come before the
// first and after the last one shown. It stops counting far off the screen.
func outside(from, to int, spans []span, size func(int) int32) (before, after int32) {
	first, last := -1, -1
	for _, s := range spans {
		if s.i >= from && s.i <= to {
			if first < 0 {
				first = s.i
			}
			last = s.i
		}
	}
	if first < 0 {
		return 0, 0
	}
	const far = 5000
	for i := first - 1; i >= max(from, first-far); i-- {
		before += size(i)
	}
	for i := last + 1; i <= min(to, last+far); i++ {
		after += size(i)
	}
	return before, after
}

type hitKind int

const (
	hitNone hitKind = iota
	hitCell
	hitCorner
	hitColHeader
	hitRowHeader
	hitColBorder
	hitRowBorder
	hitFill
)

// hit finds what is at a point.
func (g *Grid) hit(pt win.POINT) (hitKind, sheet.Addr) {
	rows, cols := g.rows(), g.cols()
	hw, hh := g.headerW(), g.headerH()
	grip := px(3)
	colAt := func() (int, bool) {
		for _, c := range cols {
			if pt.X >= c.pos && pt.X < c.pos+c.size {
				return c.i, true
			}
		}
		if len(cols) > 0 {
			return cols[len(cols)-1].i, false
		}
		return 0, false
	}
	rowAt := func() (int, bool) {
		for _, r := range rows {
			if pt.Y >= r.pos && pt.Y < r.pos+r.size {
				return r.i, true
			}
		}
		if len(rows) > 0 {
			return rows[len(rows)-1].i, false
		}
		return 0, false
	}
	switch {
	case pt.X < hw && pt.Y < hh:
		return hitCorner, sheet.Addr{}
	case pt.Y < hh:
		for _, c := range cols {
			if e := c.pos + c.size; pt.X >= e-grip && pt.X < e+grip {
				return hitColBorder, sheet.Addr{Col: c.i}
			}
		}
		c, _ := colAt()
		return hitColHeader, sheet.Addr{Col: c}
	case pt.X < hw:
		for _, r := range rows {
			if e := r.pos + r.size; pt.Y >= e-grip && pt.Y < e+grip {
				return hitRowBorder, sheet.Addr{Row: r.i}
			}
		}
		r, _ := rowAt()
		return hitRowHeader, sheet.Addr{Row: r}
	}
	if rc, ok := g.rangeRect(g.sel(), rows, cols); ok {
		h := px(4)
		if pt.X >= rc.Right-h && pt.X <= rc.Right+h && pt.Y >= rc.Bottom-h && pt.Y <= rc.Bottom+h {
			return hitFill, sheet.Addr{}
		}
	}
	c, _ := colAt()
	r, _ := rowAt()
	return hitCell, sheet.Addr{Row: r, Col: c}
}

// ---- selection ----

// keptSel is a selection that stays while Enter and Tab move the active cell
// inside it. It counts as long as the grid has these corners.
type keptSel struct {
	r        sheet.Range
	s        *sheet.Sheet
	cur, ext sheet.Addr
}

// sel is the selected range, grown to cover the merges it touches. Whole
// rows and columns do not grow: a title over the columns would select all.
func (g *Grid) sel() sheet.Range {
	if k := g.kept; k.s != nil && k.s == g.sheet() && k.cur == g.cur && k.ext == g.ext {
		return k.r
	}
	r := sheet.Range{From: g.cur, To: g.ext}.Norm()
	if g.fullCols() || g.fullRows() {
		return r
	}
	return g.withMerges(r)
}

// moveInSel makes a cell of the selection the active one.
func (g *Grid) moveInSel(a sheet.Addr) {
	r := g.sel()
	g.cur = a
	g.kept = keptSel{r, g.sheet(), g.cur, g.ext}
	g.scrollTo(a)
	g.changed()
}

// active is the active cell: of merged cells the first one, which has their
// contents.
func (g *Grid) active() sheet.Addr { return g.cellAt(g.cur) }

// cellAt is the cell that shows at a: the first one of its merge, if merged.
func (g *Grid) cellAt(a sheet.Addr) sheet.Addr {
	if m, ok := g.sheet().MergeAt(a); ok {
		return m.From
	}
	return a
}

// oneCell tells whether one cell is selected; merged cells are one.
func (g *Grid) oneCell() bool {
	r := g.sel()
	if r.From == r.To {
		return true
	}
	m, ok := g.sheet().MergeAt(g.cur)
	return ok && m == r
}

func (g *Grid) withMerges(r sheet.Range) sheet.Range {
	ms := g.sheet().Merges
	for changed := true; changed; {
		changed = false
		for _, m := range ms {
			if m.From.Row <= r.To.Row && r.From.Row <= m.To.Row && m.From.Col <= r.To.Col && r.From.Col <= m.To.Col {
				n := sheet.Range{From: sheet.Addr{Row: min(r.From.Row, m.From.Row), Col: min(r.From.Col, m.From.Col)},
					To: sheet.Addr{Row: max(r.To.Row, m.To.Row), Col: max(r.To.Col, m.To.Col)}}
				if n != r {
					r, changed = n, true
				}
			}
		}
	}
	return r
}

// Select makes a the active cell and the selection.
func (g *Grid) Select(a sheet.Addr) { g.SelectRange(a, a) }

// SelectRange selects from the active cell a to b.
func (g *Grid) SelectRange(a, b sheet.Addr) {
	clamp := func(x sheet.Addr) sheet.Addr {
		x.Row = min(max(x.Row, 0), sheet.MaxRows-1)
		x.Col = min(max(x.Col, 0), sheet.MaxCols-1)
		return x
	}
	g.cur, g.ext, g.kept = clamp(a), clamp(b), keptSel{}
	g.scrollTo(g.ext)
	g.changed()
}

// changed repaints and tells the app the selection changed.
func (g *Grid) changed() {
	invalidate(g.Hwnd())
	g.a.selectionChanged()
}

// visibleRows is the number of scrolled rows that fit.
func (g *Grid) visibleRows() int {
	rc := g.client()
	y := g.headerH()
	s := g.sheet()
	for r := 0; r < s.FrozenRows; r++ {
		y += g.rowH(r)
	}
	n := 0
	for r := g.top; r < sheet.MaxRows && y+g.rowH(r) <= rc.Bottom; r++ {
		y += g.rowH(r)
		n++
	}
	return max(n, 1)
}

func (g *Grid) visibleCols() int {
	rc := g.client()
	x := g.headerW()
	s := g.sheet()
	for c := 0; c < s.FrozenCols; c++ {
		x += g.colW(c)
	}
	n := 0
	for c := g.left; c < sheet.MaxCols && x+g.colW(c) <= rc.Right; c++ {
		x += g.colW(c)
		n++
	}
	return max(n, 1)
}

// scrollTo scrolls so that a cell is shown.
func (g *Grid) scrollTo(a sheet.Addr) {
	s := g.sheet()
	if a.Row >= s.FrozenRows {
		if a.Row < g.top {
			g.top = a.Row
		} else {
			for a.Row >= g.top+g.visibleRows() && g.top < a.Row {
				g.top++
			}
		}
	}
	if a.Col >= s.FrozenCols {
		if a.Col < g.left {
			g.left = a.Col
		} else {
			for a.Col >= g.left+g.visibleCols() && g.left < a.Col {
				g.left++
			}
		}
	}
	g.updateScroll()
}

// Reset shows the top-left of a sheet (after switching sheets).
func (g *Grid) Reset() {
	s := g.sheet()
	g.top, g.left = s.FrozenRows, s.FrozenCols
	g.cur, g.ext, g.kept = sheet.Addr{}, sheet.Addr{}, keptSel{}
	g.updateScroll()
	g.changed()
}

func (g *Grid) fixScroll() {
	s := g.sheet()
	// When panes are unfrozen (also by undo), show the sheet from the
	// top-left again, as Excel does; else the rows and columns that were
	// frozen would be scrolled out of view.
	if g.a.si == g.frozenOf && (s.FrozenRows < g.frozenRows || s.FrozenCols < g.frozenCols) {
		g.top, g.left = 0, 0
	}
	g.frozenOf, g.frozenRows, g.frozenCols = g.a.si, s.FrozenRows, s.FrozenCols
	g.top = min(max(g.top, s.FrozenRows), sheet.MaxRows-1)
	g.left = min(max(g.left, s.FrozenCols), sheet.MaxCols-1)
}

// updateScroll sets the scroll bars: the range grows with the sheet and
// with where the view is, as in Excel.
func (g *Grid) updateScroll() {
	g.fixScroll()
	s := g.sheet()
	rows, cols := s.Extent()
	set := func(bar co.SBB, pos, frozen, used, page int) {
		si := win.SCROLLINFO{Mask: co.SIF_RANGE | co.SIF_PAGE | co.SIF_POS}
		si.SetCbSize()
		si.Max = int32(max(used, pos+page) + page - frozen)
		si.Page = uint32(page)
		si.Pos = int32(pos - frozen)
		g.Hwnd().SetScrollInfo(bar, &si, true)
	}
	set(co.SBB_VERT, g.top, s.FrozenRows, rows, g.visibleRows())
	set(co.SBB_HORZ, g.left, s.FrozenCols, cols, g.visibleCols())
	if g.ed != nil {
		g.ed.place()
	}
}

func (g *Grid) scroll(bar co.SBB, req co.SB_REQ) {
	si := win.SCROLLINFO{Mask: co.SIF_ALL}
	si.SetCbSize()
	g.Hwnd().GetScrollInfo(bar, &si)
	s := g.sheet()
	pos := &g.top
	frozen := s.FrozenRows
	page := g.visibleRows()
	if bar == co.SBB_HORZ {
		pos, frozen, page = &g.left, s.FrozenCols, g.visibleCols()
	}
	switch req {
	case co.SB_REQ_LINEUP:
		*pos--
	case co.SB_REQ_LINEDOWN:
		*pos++
	case co.SB_REQ_PAGEUP:
		*pos -= page
	case co.SB_REQ_PAGEDOWN:
		*pos += page
	case co.SB_REQ_THUMBTRACK, co.SB_REQ_THUMBPOSITION:
		*pos = int(si.TrackPos) + frozen
	case co.SB_REQ_TOP:
		*pos = frozen
	default:
		return
	}
	g.updateScroll()
	invalidate(g.Hwnd())
}

// ---- events ----

func (g *Grid) events() {
	on := g.ctl.On()
	g.ed = newCellEditor(g)
	on.WmCreate(func(_ ui.WmCreate) int {
		g.ed.create()
		return 0
	})
	on.WmSize(func(_ ui.WmSize) {
		g.updateScroll()
		invalidate(g.Hwnd())
	})
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmPaint(g.paint)
	on.WmVScroll(func(p ui.WmScroll) { g.scroll(co.SBB_VERT, p.Request()) })
	on.WmHScroll(func(p ui.WmScroll) { g.scroll(co.SBB_HORZ, p.Request()) })
	on.Wm(co.WM(wmMouseWheel), func(p ui.Wm) uintptr {
		delta := int(int16(p.WParam.HiWord()))
		keys := co.MK(p.WParam.LoWord())
		if keys&co.MK_CONTROL != 0 {
			g.setZoom(g.zoom + float64(delta)/120*0.1)
			return 0
		}
		lines := 3
		var n uint32
		if r, _, _ := procSystemParametersInfoW.Call(spiGetWheelLines, 0, uintptr(unsafe.Pointer(&n)), 0); r != 0 && n > 0 && n < 100 {
			lines = int(n)
		}
		if keys&co.MK_SHIFT != 0 {
			g.left -= delta / 120 * lines
		} else {
			g.top -= delta / 120 * lines
		}
		g.updateScroll()
		invalidate(g.Hwnd())
		return 0
	})
	on.Wm(co.WM(wmMouseHWheel), func(p ui.Wm) uintptr {
		g.left += int(int16(p.WParam.HiWord())) / 120 * 2
		g.updateScroll()
		invalidate(g.Hwnd())
		return 0
	})
	on.WmGetDlgCode(func(_ ui.WmGetDlgCode) co.DLGC {
		return co.DLGC_WANTALLKEYS | co.DLGC_WANTARROWS | co.DLGC_WANTCHARS | co.DLGC_WANTTAB
	})
	on.WmSetFocus(func(_ ui.WmSetFocus) { invalidate(g.Hwnd()) })
	on.WmKillFocus(func(_ ui.WmKillFocus) { invalidate(g.Hwnd()) })
	on.WmKeyDown(func(p ui.WmKey) { g.key(p.VirtualKeyCode()) })
	on.WmChar(func(p ui.WmChar) { g.char(p.CharCode()) })
	on.Wm(co.WM(wmSysKeyDown), func(p ui.Wm) uintptr {
		// Alt+Down opens the list of a cell; the rest is for Windows.
		if co.VK(p.WParam) == co.VK_DOWN && g.chooseValue() {
			return 0
		}
		r, _, _ := procDefWindowProcW.Call(uintptr(g.Hwnd()), wmSysKeyDown, uintptr(p.WParam), uintptr(p.LParam))
		return r
	})
	on.WmLButtonDown(g.mouseDown)
	on.WmMouseMove(g.mouseMove)
	on.WmLButtonUp(g.mouseUp)
	on.WmLButtonDblClk(g.doubleClick)
	on.WmRButtonDown(func(p ui.WmMouse) {
		g.Hwnd().SetFocus()
		kind, a := g.hit(p.Pos())
		// A right click outside the selection selects there first.
		switch kind {
		case hitCell:
			if !g.sel().Contains(a) {
				g.Select(a)
			}
		case hitColHeader:
			if !g.fullCols() || !g.sel().Contains(sheet.Addr{Row: 0, Col: a.Col}) {
				g.SelectRange(sheet.Addr{Row: g.top, Col: a.Col}, sheet.Addr{Row: sheet.MaxRows - 1, Col: a.Col})
				g.cur.Row = 0
			}
		case hitRowHeader:
			if !g.fullRows() || !g.sel().Contains(sheet.Addr{Row: a.Row, Col: 0}) {
				g.SelectRange(sheet.Addr{Row: a.Row, Col: 0}, sheet.Addr{Row: a.Row, Col: sheet.MaxCols - 1})
			}
		}
	})
	on.WmContextMenu(func(p ui.WmContextMenu) {
		pt := p.CursorPos()
		where := hitCell
		if pt.X == -1 && pt.Y == -1 {
			if rc, ok := g.cellRect(g.cur, g.rows(), g.cols()); ok {
				pt = win.POINT{X: rc.Left + px(8), Y: rc.Bottom}
			}
			g.Hwnd().ClientToScreenPt(&pt)
		} else {
			local := pt
			g.Hwnd().ScreenToClientPt(&local)
			where, _ = g.hit(local)
		}
		g.a.cellMenu(pt, where)
	})
	on.WmSetCursor(func(p ui.WmSetCursor) bool {
		if p.Raw.LParam.LoWord() != 1 { // HTCLIENT
			return g.Hwnd().DefWindowProc(co.WM_SETCURSOR, p.Raw.WParam, p.Raw.LParam) != 0
		}
		pt, err := win.GetCursorPos()
		if err != nil {
			return false
		}
		g.Hwnd().ScreenToClientPt(&pt)
		cur := uintptr(idcCross)
		switch kind, _ := g.hit(pt); kind {
		case hitColBorder:
			cur = idcSizeWE
		case hitRowBorder:
			cur = idcSizeNS
		case hitColHeader, hitRowHeader, hitCorner:
			cur = idcArrow
		case hitFill:
			cur = idcSizeAll
		}
		procSetCursor.Call(loadCursor(cur))
		return true
	})
	on.WmCaptureChanged(func(_ ui.WmCaptureChanged) {
		if g.drag != dragNone {
			g.endDrag(false)
		}
	})
}

const (
	idcSizeWE  = 32644
	idcSizeNS  = 32645
	idcSizeAll = 32646
)

func (g *Grid) setZoom(z float64) {
	z = math.Round(math.Min(math.Max(z, 0.25), 4)*100) / 100
	if z == g.zoom {
		return
	}
	g.zoom = z
	g.fonts = nil
	g.updateScroll()
	invalidate(g.Hwnd())
	g.a.selectionChanged()
}

func (g *Grid) fullCols() bool {
	r := sheet.Range{From: g.cur, To: g.ext}.Norm()
	return r.From.Row == 0 && r.To.Row == sheet.MaxRows-1
}

func (g *Grid) fullRows() bool {
	r := sheet.Range{From: g.cur, To: g.ext}.Norm()
	return r.From.Col == 0 && r.To.Col == sheet.MaxCols-1
}

func (g *Grid) mouseDown(p ui.WmMouse) {
	pt := p.Pos()
	kind, a := g.hit(pt)
	if g.ed.active() {
		if kind == hitCell && g.ed.canPoint() {
			g.ed.point(a, a)
			g.drag = dragPoint
			g.cur2 = a
			g.Hwnd().SetCapture()
			return
		}
		if !g.a.commitEdit(0, 0) {
			return
		}
	}
	g.Hwnd().SetFocus()
	if box, ok := g.listButton(g.rows(), g.cols()); ok && inRect(box, pt) {
		g.chooseValue()
		return
	}
	if kind == hitCell && keyDown(co.VK_CONTROL) {
		if t, l := g.a.rulesOf().Link(g.cellAt(a)); t+l != "" {
			g.Select(a)
			g.a.openLink(g.cellAt(a))
			return
		}
	}
	shift := p.HasShift()
	if kind == hitCell || kind == hitColHeader || kind == hitRowHeader {
		g.kept = keptSel{}
	}
	switch kind {
	case hitCorner:
		g.SelectRange(sheet.Addr{}, sheet.Addr{Row: sheet.MaxRows - 1, Col: sheet.MaxCols - 1})
		return
	case hitColBorder, hitRowBorder:
		if kind == hitColBorder {
			g.drag, g.dragAt, g.dragFrom = dragResizeCol, a.Col, pt.X
			g.dragSize = g.sheet().ColWidth(a.Col)
		} else {
			g.drag, g.dragAt, g.dragFrom = dragResizeRow, a.Row, pt.Y
			g.dragSize = g.sheet().RowHeight(a.Row)
		}
		g.resizeTo = -1
	case hitColHeader:
		if shift {
			g.ext = sheet.Addr{Row: sheet.MaxRows - 1, Col: a.Col}
			g.cur.Row = 0
		} else {
			g.cur, g.ext = sheet.Addr{Row: 0, Col: a.Col}, sheet.Addr{Row: sheet.MaxRows - 1, Col: a.Col}
		}
		g.drag = dragCols
		g.changed()
	case hitRowHeader:
		if shift {
			g.ext = sheet.Addr{Row: a.Row, Col: sheet.MaxCols - 1}
			g.cur.Col = 0
		} else {
			g.cur, g.ext = sheet.Addr{Row: a.Row, Col: 0}, sheet.Addr{Row: a.Row, Col: sheet.MaxCols - 1}
		}
		g.drag = dragRows
		g.changed()
	case hitFill:
		g.drag = dragFill
		g.hasFill = false
	case hitCell:
		if shift {
			g.ext = a
		} else {
			g.cur, g.ext = a, a
		}
		g.drag = dragCells
		g.changed()
	default:
		return
	}
	g.Hwnd().SetCapture()
}

func (g *Grid) mouseMove(p ui.WmMouse) {
	if g.drag == dragNone {
		return
	}
	pt := p.Pos()
	// Past the edge: scroll.
	rc := g.client()
	if pt.Y > rc.Bottom && g.drag != dragResizeRow {
		g.top++
	} else if pt.Y < g.headerH() && pt.Y < 0 && g.top > g.sheet().FrozenRows {
		g.top--
	}
	if pt.X > rc.Right && g.drag != dragResizeCol {
		g.left++
	} else if pt.X < 0 && g.left > g.sheet().FrozenCols {
		g.left--
	}
	g.fixScroll()
	pt.X = min(max(pt.X, g.headerW()), rc.Right-1)
	pt.Y = min(max(pt.Y, g.headerH()), rc.Bottom-1)
	_, a := g.hit(pt)
	switch g.drag {
	case dragResizeCol, dragResizeRow:
		g.resizeTo = p.Pos().X
		if g.drag == dragResizeRow {
			g.resizeTo = p.Pos().Y
		}
		invalidate(g.Hwnd())
		return
	case dragCells:
		g.ext = a
	case dragCols:
		g.ext = sheet.Addr{Row: sheet.MaxRows - 1, Col: a.Col}
	case dragRows:
		g.ext = sheet.Addr{Row: a.Row, Col: sheet.MaxCols - 1}
	case dragFill:
		g.fillTo, g.hasFill = fillTarget(g.sel(), a)
	case dragPoint:
		g.ed.point(g.cur2, a)
	}
	g.updateScroll()
	g.changed()
}

// fillTarget is the range a fill drag to a reaches: the selection grown
// down, up, right or left, whichever is further.
func fillTarget(sel sheet.Range, a sheet.Addr) (sheet.Range, bool) {
	r := sel
	down, up := a.Row-sel.To.Row, sel.From.Row-a.Row
	right, left := a.Col-sel.To.Col, sel.From.Col-a.Col
	best := max(down, up, right, left)
	if best <= 0 {
		return sel, false
	}
	switch best {
	case down:
		r.To.Row = a.Row
	case up:
		r.From.Row = a.Row
	case right:
		r.To.Col = a.Col
	default:
		r.From.Col = a.Col
	}
	return r, true
}

func (g *Grid) mouseUp(p ui.WmMouse) {
	if g.drag == dragNone {
		return
	}
	g.endDrag(true)
	procReleaseCapture.Call()
}

func (g *Grid) endDrag(apply bool) {
	d := g.drag
	g.drag = dragNone
	if !apply {
		invalidate(g.Hwnd())
		return
	}
	switch d {
	case dragResizeCol, dragResizeRow:
		if g.resizeTo < 0 {
			return
		}
		delta := float64(g.resizeTo-g.dragFrom) / g.scale()
		size := math.Max(0, math.Round((g.dragSize+delta)*4)/4)
		if d == dragResizeCol {
			g.a.setColWidth(g.dragAt, size)
		} else {
			g.a.setRowHeight(g.dragAt, size)
		}
	case dragFill:
		if g.hasFill {
			g.a.fill(g.sel(), g.fillTo, keyDown(co.VK_CONTROL))
			g.ext, g.kept = g.fillTo.To, keptSel{}
			g.cur = g.fillTo.From
		}
		g.hasFill = false
	case dragPoint:
		g.ed.focus()
	}
	g.changed()
}

func (g *Grid) doubleClick(p ui.WmMouse) {
	kind, a := g.hit(p.Pos())
	switch kind {
	case hitColBorder:
		g.drag = dragNone
		procReleaseCapture.Call()
		g.a.autofitCol(a.Col)
	case hitRowBorder:
		g.drag = dragNone
		procReleaseCapture.Call()
		g.a.setRowHeight(a.Row, 0)
	case hitCell:
		g.drag = dragNone
		procReleaseCapture.Call()
		g.Select(a)
		g.a.startEdit("", true, false)
	}
}

// ---- keyboard ----

func (g *Grid) key(vk co.VK) {
	ctrl, shift := keyDown(co.VK_CONTROL), keyDown(co.VK_SHIFT)
	move := func(dr, dc int) {
		from := g.cur
		if shift {
			from = g.ext
		}
		var to sheet.Addr
		if ctrl {
			to = g.jump(from, dr, dc)
		} else {
			to = g.step(from, dr, dc)
		}
		if shift {
			g.ext, g.kept = to, keptSel{}
			g.scrollTo(to)
			g.changed()
		} else {
			g.Select(to)
		}
	}
	switch vk {
	case co.VK_LEFT:
		move(0, -1)
	case co.VK_RIGHT:
		move(0, 1)
	case co.VK_UP:
		move(-1, 0)
	case co.VK_DOWN:
		move(1, 0)
	case co.VK_PRIOR, co.VK_NEXT:
		if ctrl {
			d := 1
			if vk == co.VK_PRIOR {
				d = -1
			}
			g.a.switchSheet(g.a.visibleSheet(g.a.si, d))
			return
		}
		n := g.visibleRows()
		if vk == co.VK_PRIOR {
			n = -n
		}
		g.top += n
		to := g.cur
		if shift {
			to = g.ext
		}
		to.Row = min(max(to.Row+n, 0), sheet.MaxRows-1)
		g.fixScroll()
		if shift {
			g.ext, g.kept = to, keptSel{}
			g.scrollTo(to)
			g.changed()
		} else {
			g.Select(to)
		}
	case co.VK_HOME:
		to := sheet.Addr{Row: g.cur.Row}
		if ctrl {
			to = sheet.Addr{}
		}
		if shift {
			g.ext, g.kept = to, keptSel{}
			g.scrollTo(to)
			g.changed()
		} else {
			g.Select(to)
		}
	case co.VK_END:
		if ctrl {
			rows, cols := g.sheet().Used()
			to := sheet.Addr{Row: max(rows-1, 0), Col: max(cols-1, 0)}
			if shift {
				g.ext, g.kept = to, keptSel{}
				g.scrollTo(to)
				g.changed()
			} else {
				g.Select(to)
			}
		}
	case co.VK_TAB:
		g.a.advance(0, map[bool]int{false: 1, true: -1}[shift])
	case co.VK_RETURN:
		if ctrl {
			return
		}
		g.a.advance(map[bool]int{false: 1, true: -1}[shift], 0)
	case co.VK_DELETE:
		g.a.command(cmdClear)
	case co.VK_BACK:
		g.a.startEdit("", false, true)
		g.ed.setText("")
	case co.VK_F2:
		g.a.startEdit("", true, false)
	case co.VK_SPACE:
		if ctrl && shift {
			g.SelectRange(sheet.Addr{}, sheet.Addr{Row: sheet.MaxRows - 1, Col: sheet.MaxCols - 1})
		} else if ctrl {
			r := g.sel()
			g.SelectRange(sheet.Addr{Row: 0, Col: r.From.Col}, sheet.Addr{Row: sheet.MaxRows - 1, Col: r.To.Col})
		} else if shift {
			r := g.sel()
			g.SelectRange(sheet.Addr{Row: r.From.Row, Col: 0}, sheet.Addr{Row: r.To.Row, Col: sheet.MaxCols - 1})
		}
	case co.VK_APPS:
	}
}

// char starts typing in the active cell.
func (g *Grid) char(r rune) {
	if r < ' ' || keyDown(co.VK_CONTROL) && !keyDown(co.VK_MENU) {
		return
	}
	if r == ' ' && (keyDown(co.VK_CONTROL) || keyDown(co.VK_SHIFT)) {
		return
	}
	g.a.startEdit(string(r), false, true)
}

// step moves one cell, over hidden rows and columns and merges. It may end
// on any cell of a merge.
func (g *Grid) step(a sheet.Addr, dr, dc int) sheet.Addr {
	s := g.sheet()
	a = g.mergeEdge(a, dr, dc)
	for {
		n := sheet.Addr{Row: a.Row + dr, Col: a.Col + dc}
		if n.Row < 0 || n.Col < 0 || n.Row >= sheet.MaxRows || n.Col >= sheet.MaxCols {
			return a
		}
		a = n
		if !s.HiddenRows[a.Row] && !s.HiddenCols[a.Col] {
			break
		}
	}
	return a
}

// mergeEdge is the last cell of the merge at a in a direction. The other
// coordinate stays, so that moving on goes back to the same row or column.
func (g *Grid) mergeEdge(a sheet.Addr, dr, dc int) sheet.Addr {
	m, ok := g.sheet().MergeAt(a)
	switch {
	case !ok:
	case dr > 0:
		a.Row = m.To.Row
	case dr < 0:
		a.Row = m.From.Row
	case dc > 0:
		a.Col = m.To.Col
	case dc < 0:
		a.Col = m.From.Col
	}
	return a
}

// jump moves to the edge of the data (Ctrl+arrow): from a filled cell
// to the last filled one before a gap, else to the next filled one, else
// to the edge of the sheet.
func (g *Grid) jump(a sheet.Addr, dr, dc int) sheet.Addr {
	s := g.sheet()
	rows, cols := s.Extent()
	a = g.mergeEdge(a, dr, dc)
	filled := func(x sheet.Addr) bool {
		x = g.cellAt(x)
		return s.Value(x).Kind != sheet.Empty || s.Cell(x) != nil && s.Cell(x).Formula != ""
	}
	inside := func(x sheet.Addr) bool {
		return x.Row >= 0 && x.Col >= 0 && x.Row < sheet.MaxRows && x.Col < sheet.MaxCols
	}
	next := func(x sheet.Addr) sheet.Addr { return sheet.Addr{Row: x.Row + dr, Col: x.Col + dc} }
	edge := func() sheet.Addr {
		switch {
		case dr > 0:
			return sheet.Addr{Row: sheet.MaxRows - 1, Col: a.Col}
		case dr < 0:
			return sheet.Addr{Row: 0, Col: a.Col}
		case dc > 0:
			return sheet.Addr{Row: a.Row, Col: sheet.MaxCols - 1}
		}
		return sheet.Addr{Row: a.Row, Col: 0}
	}
	n := next(a)
	if !inside(n) {
		return a
	}
	if filled(a) && filled(n) {
		for inside(next(n)) && filled(next(n)) {
			n = next(n)
		}
		return n
	}
	for inside(n) && !filled(n) {
		if dr > 0 && n.Row >= rows || dc > 0 && n.Col >= cols {
			return edge()
		}
		n = next(n)
	}
	if !inside(n) {
		return edge()
	}
	return n
}

// ---- painting ----

type fontKey struct {
	name                   string
	size                   float64
	bold, ital, und, strik bool
}

func (g *Grid) font(st sheet.Style) uintptr {
	k := fontKey{st.FontName(), st.FontSize() * g.zoom, st.Bold, st.Italic, st.Underline, st.Strike}
	if f, ok := g.fonts[k]; ok {
		return f
	}
	if g.fonts == nil {
		g.fonts = map[fontKey]uintptr{}
	}
	var lf logFont
	lf.Height = -int32(math.Round(k.size * float64(screenDpi()) / 72))
	lf.Weight = 400
	if k.bold {
		lf.Weight = 700
	}
	if k.ital {
		lf.Italic = 1
	}
	if k.und {
		lf.Underline = 1
	}
	if k.strik {
		lf.StrikeOut = 1
	}
	lf.CharSet = 1
	lf.Quality = 5 // CLEARTYPE_QUALITY
	face := installedFont(k.name)
	if face == "" {
		face = installedFont(sheet.DefaultFont)
	}
	if face == "" {
		face = "Segoe UI"
	}
	lf.setFace(face)
	f := createFont(&lf)
	g.fonts[k] = f
	return f
}

// rgb converts RRGGBB to a COLORREF; ok is false for empty or bad text.
func rgb(s string) (uint32, bool) {
	if len(s) != 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v>>16) | uint32(v&0xFF00) | uint32(v&0xFF)<<16, true
}

func (g *Grid) paint() {
	h := g.Hwnd()
	var ps win.PAINTSTRUCT
	hdcW, err := h.BeginPaint(&ps)
	if err != nil {
		return
	}
	defer h.EndPaint(&ps)
	rc := g.client()
	buf := newBuffer(uintptr(hdcW), rc.Right, rc.Bottom)
	hdc := buf.hdc
	fillRect(hdc, &rc, colors.cell)
	rows, cols := g.rows(), g.cols()
	s := g.sheet()
	wb := g.a.doc.WB
	si := g.a.si

	// Fills.
	for _, r := range rows {
		for _, c := range cols {
			box := win.RECT{Left: c.pos, Top: r.pos, Right: c.pos + c.size, Bottom: r.pos + r.size}
			g.fillCell(hdc, sheet.Addr{Row: r.i, Col: c.i}, box, false)
		}
	}
	// Grid lines.
	right, bottom := rc.Right, rc.Bottom
	if len(cols) > 0 {
		right = min(right, cols[len(cols)-1].pos+cols[len(cols)-1].size)
	}
	if len(rows) > 0 {
		bottom = min(bottom, rows[len(rows)-1].pos+rows[len(rows)-1].size)
	}
	for _, r := range rows {
		if r.size > 0 && !s.NoGrid {
			line(hdc, g.headerW(), r.pos+r.size-1, right, r.pos+r.size-1, colors.grid)
		}
	}
	for _, c := range cols {
		if c.size > 0 && !s.NoGrid {
			line(hdc, c.pos+c.size-1, g.headerH(), c.pos+c.size-1, bottom, colors.grid)
		}
	}
	// Merged cells cover the grid lines inside them.
	var merges []sheet.Range // the ones that show
	for _, m := range s.Merges {
		box, ok := g.rangeRect(m, rows, cols)
		if !ok {
			continue
		}
		merges = append(merges, m)
		box.Right--
		box.Bottom--
		g.fillCell(hdc, m.From, box, true)
	}
	mergeAt := func(a sheet.Addr) (sheet.Range, bool) {
		for _, m := range merges {
			if m.Contains(a) {
				return m, true
			}
		}
		return sheet.Range{From: a, To: a}, false
	}
	g.tintSelection(hdc, rows, cols)
	// Text.
	procSetBkMode.Call(hdc, 1)
	for _, r := range rows {
		if r.size == 0 {
			continue
		}
		for ci, c := range cols {
			if c.size == 0 {
				continue
			}
			a := sheet.Addr{Row: r.i, Col: c.i}
			cell := s.Shown(a)
			if cell == nil || cell.Value.Kind == sheet.Empty {
				continue
			}
			if _, ok := mergeAt(a); ok {
				continue
			}
			box := win.RECT{Left: c.pos, Top: r.pos, Right: c.pos + c.size - 1, Bottom: r.pos + r.size - 1}
			g.paintText(hdc, si, a, cell, box, cols[ci:], cols[:ci], false)
		}
	}
	// The text of merged cells, also when their first cell is hidden or
	// scrolled away.
	for _, m := range merges {
		cell := s.Shown(m.From)
		shown, _ := g.rangeRect(m, rows, cols)
		if cell == nil || cell.Value.Kind == sheet.Empty || shown.Right <= shown.Left || shown.Bottom <= shown.Top {
			continue
		}
		box := shown
		before, after := outside(m.From.Col, m.To.Col, cols, g.colW)
		box.Left, box.Right = box.Left-before, box.Right+after-1
		before, after = outside(m.From.Row, m.To.Row, rows, g.rowH)
		box.Top, box.Bottom = box.Top-before, box.Bottom+after-1
		procSaveDC.Call(hdc)
		procIntersectClipRect.Call(hdc, uintptr(shown.Left), uintptr(shown.Top), uintptr(shown.Right-1), uintptr(shown.Bottom-1))
		g.paintText(hdc, si, m.From, cell, box, nil, nil, true)
		procRestoreDC.Call(hdc, ^uintptr(0))
	}
	// Borders. Two cells side by side share an edge; both draw the stronger
	// of their two lines on it, as Excel shows one line there.
	styleAt := func(a sheet.Addr) sheet.Style {
		if a.Row < 0 || a.Col < 0 {
			return sheet.Style{}
		}
		if cell := s.Cell(a); cell != nil && cell.Style != 0 {
			return wb.Style(cell.Style)
		}
		return sheet.Style{}
	}
	for _, r := range rows {
		for _, c := range cols {
			a := sheet.Addr{Row: r.i, Col: c.i}
			cell := s.Cell(a)
			if cell == nil || cell.Style == 0 {
				continue
			}
			st := wb.Style(cell.Style)
			diagonal := st.Diagonal.Line != sheet.BorderNone && (st.DiagonalUp || st.DiagonalDown)
			if st.Left.Line|st.Right.Line|st.Top.Line|st.Bottom.Line == 0 && !diagonal {
				continue
			}
			x0, y0, x1, y1 := c.pos-1, r.pos-1, c.pos+c.size-1, r.pos+r.size-1
			// Merged cells only have borders around them, not inside.
			m, merged := mergeAt(a)
			if a.Row == m.From.Row && st.Top.Line != sheet.BorderNone {
				drawBorder(hdc, strongerBorder(st.Top, styleAt(sheet.Addr{Row: a.Row - 1, Col: a.Col}).Bottom), x0, y0, x1, y0, true)
			}
			if a.Row == m.To.Row && st.Bottom.Line != sheet.BorderNone {
				drawBorder(hdc, strongerBorder(st.Bottom, styleAt(sheet.Addr{Row: a.Row + 1, Col: a.Col}).Top), x0, y1, x1, y1, true)
			}
			if a.Col == m.From.Col && st.Left.Line != sheet.BorderNone {
				drawBorder(hdc, strongerBorder(st.Left, styleAt(sheet.Addr{Row: a.Row, Col: a.Col - 1}).Right), x0, y0, x0, y1, false)
			}
			if a.Col == m.To.Col && st.Right.Line != sheet.BorderNone {
				drawBorder(hdc, strongerBorder(st.Right, styleAt(sheet.Addr{Row: a.Row, Col: a.Col + 1}).Left), x1, y0, x1, y1, false)
			}
			// The diagonals go from corner to corner of the cell, or of the
			// merge, whose first cell has them.
			if diagonal && a == m.From {
				box := win.RECT{Left: x0, Top: y0, Right: x1, Bottom: y1}
				if merged {
					if mb, ok := g.rangeRect(m, rows, cols); ok {
						box = win.RECT{Left: mb.Left - 1, Top: mb.Top - 1, Right: mb.Right - 1, Bottom: mb.Bottom - 1}
					}
				}
				if st.DiagonalDown {
					drawDiagonal(hdc, st.Diagonal, box.Left, box.Top, box.Right, box.Bottom)
				}
				if st.DiagonalUp {
					drawDiagonal(hdc, st.Diagonal, box.Left, box.Bottom, box.Right, box.Top)
				}
			}
		}
	}
	g.paintSelection(hdc, rows, cols)
	g.paintMarks(hdc, rows, cols)
	g.paintHeaders(hdc, rows, cols, rc)
	// The lines of the frozen panes.
	if s.FrozenRows > 0 {
		if sp, ok := find(rows, s.FrozenRows-1); ok {
			line(hdc, 0, sp.pos+sp.size-1, rc.Right, sp.pos+sp.size-1, colors.frozen)
		}
	}
	if s.FrozenCols > 0 {
		if sp, ok := find(cols, s.FrozenCols-1); ok {
			line(hdc, sp.pos+sp.size-1, 0, sp.pos+sp.size-1, rc.Bottom, colors.frozen)
		}
	}
	// The line of a resize.
	if (g.drag == dragResizeCol || g.drag == dragResizeRow) && g.resizeTo >= 0 {
		if g.drag == dragResizeCol {
			line(hdc, g.resizeTo, 0, g.resizeTo, rc.Bottom, colors.selLine)
		} else {
			line(hdc, 0, g.resizeTo, rc.Right, g.resizeTo, colors.selLine)
		}
	}
	buf.blit(uintptr(hdcW), 0, 0)
}

// paintText draws the text of a cell. Text that is too wide flows into the
// empty cells next to it (right for left-aligned text, left for
// right-aligned, both ways when centered); numbers that do not fit show
// as ####, or with fewer decimals in the General format.
func (g *Grid) paintText(hdc uintptr, si int, a sheet.Addr, cell *sheet.Cell, box win.RECT, after, before []span, merged bool) {
	s := g.sheet()
	wb := g.a.doc.WB
	st, look := g.styleOf(a)
	res := numfmt.Format(cell.Value, st.NumFmt, wb.Date1904)
	text := res.Text
	if look.HideValue && look.Icon == rules.NoIcon {
		return
	}
	color := colors.cellText
	if c, ok := rgb(st.Color); ok {
		color = c
	}
	if c, ok := rgb(res.Color); ok {
		color = c
	}
	font := g.font(st)
	old, _, _ := procSelectObject.Call(hdc, font)
	defer procSelectObject.Call(hdc, old)

	pad := max(int32(float64(px(3))*g.zoom), 1)
	inner := win.RECT{Left: box.Left + pad, Top: box.Top, Right: box.Right - pad, Bottom: box.Bottom}
	if st.Indent > 0 {
		inner.Left += int32(float64(st.Indent) * 9 * g.scale())
	}
	if look.Icon != rules.NoIcon {
		c, _ := rgb(look.IconColor)
		size := max(int32(10*g.scale()), 6)
		drawShape(hdc, look.Icon, inner.Left, (inner.Top+inner.Bottom-size)/2, size, c)
		if look.HideValue {
			return
		}
		inner.Left += size + pad
	}
	width := inner.Right - inner.Left
	align := st.HAlign
	if align == sheet.AlignGeneral {
		switch cell.Value.Kind {
		case sheet.Number:
			align = sheet.AlignRight
		case sheet.Bool, sheet.Error:
			align = sheet.AlignCenter
		default:
			align = sheet.AlignLeft
		}
	}
	// Numbers that do not fit.
	if cell.Value.Kind == sheet.Number && !st.Wrap {
		if textWidth(hdc, text) > width {
			if st.NumFmt == "" {
				text = fitGeneral(cell.Value.Num, func(s string) bool { return textWidth(hdc, s) <= width })
			}
			if textWidth(hdc, text) > width {
				n := max(int(width/max(textWidth(hdc, "#"), 1)), 1)
				text = strings.Repeat("#", n)
			}
		}
	}
	// A fill character ("* " in accounting formats) repeats to the width.
	if res.Fill != 0 && res.FillAt <= len(text) {
		fw := max(textWidth(hdc, string(res.Fill)), 1)
		n := int((width - textWidth(hdc, text)) / fw)
		if n > 0 {
			text = text[:res.FillAt] + strings.Repeat(string(res.Fill), n) + text[res.FillAt:]
		}
	}
	if align == sheet.AlignFill && text != "" {
		n := int(width / max(textWidth(hdc, text), 1))
		text = strings.Repeat(text, max(n, 1))
		align = sheet.AlignLeft
	}
	flags := uintptr(dtSingleLine | dtNoClip)
	if st.Wrap || strings.ContainsAny(text, "\n") && st.Wrap {
		flags = dtWordBreak
	}
	switch align {
	case sheet.AlignCenter:
		flags |= dtCenter
	case sheet.AlignRight:
		flags |= dtRight
	}
	// Vertical position.
	textH := g.textHeight(hdc, text, inner, flags)
	switch st.VAlign {
	case sheet.VAlignTop:
		inner.Bottom = inner.Top + textH
	case sheet.VAlignMiddle:
		inner.Top += (inner.Bottom - inner.Top - textH) / 2
		inner.Bottom = inner.Top + textH
	default:
		inner.Top = inner.Bottom - textH
	}
	clip := box
	if !st.Wrap && !merged && cell.Value.Kind == sheet.Text {
		// Flow into empty neighbours.
		tw := textWidth(hdc, text)
		if tw > width {
			empty := func(sp span) bool {
				c := s.Shown(sheet.Addr{Row: a.Row, Col: sp.i})
				if c != nil && (c.Value.Kind != sheet.Empty || c.Formula != "") {
					return false
				}
				_, m := s.MergeAt(sheet.Addr{Row: a.Row, Col: sp.i})
				return !m
			}
			need := tw - width
			grow := func(spans []span, right bool) {
				for k := range spans {
					sp := spans[k]
					if !right {
						sp = spans[len(spans)-1-k]
					}
					if need <= 0 || !empty(sp) {
						return
					}
					if right {
						clip.Right = sp.pos + sp.size - 1
					} else {
						clip.Left = sp.pos
					}
					need -= sp.size
				}
			}
			switch align {
			case sheet.AlignLeft:
				grow(after[1:], true)
			case sheet.AlignRight:
				grow(before, false)
			case sheet.AlignCenter:
				need /= 2
				grow(after[1:], true)
				need = (tw - width) / 2
				grow(before, false)
			}
			// Hide the grid lines under the text that flows over.
			cover := clip
			cover.Bottom = box.Bottom
			if clip.Right > box.Right {
				r := win.RECT{Left: box.Right, Top: box.Top, Right: clip.Right, Bottom: box.Bottom}
				fillRect(hdc, &r, colors.cell)
			}
			if clip.Left < box.Left {
				r := win.RECT{Left: clip.Left, Top: box.Top, Right: box.Left, Bottom: box.Bottom}
				fillRect(hdc, &r, colors.cell)
			}
			_ = cover
		}
	}
	procSaveDC.Call(hdc)
	procIntersectClipRect.Call(hdc, uintptr(clip.Left), uintptr(clip.Top), uintptr(clip.Right), uintptr(clip.Bottom))
	if !st.Wrap {
		// Single line text keeps its line breaks as spaces.
		text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text)
	}
	drawText(hdc, text, inner, flags, color)
	procRestoreDC.Call(hdc, ^uintptr(0))
}

const dtNoClip = 0x0100

func (g *Grid) textHeight(hdc uintptr, text string, rc win.RECT, flags uintptr) int32 {
	if flags&dtWordBreak == 0 {
		var tm textMetric
		procGetTextMetricsW.Call(hdc, uintptr(unsafe.Pointer(&tm)))
		return tm.Height
	}
	u, _ := syscallUTF16(text)
	r := rc
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|dtCalcRect|0x0800)
	return min(r.Bottom-r.Top, rc.Bottom-rc.Top)
}

// fitGeneral shows a number in fewer digits so that it fits, as Excel's
// General format does in a narrow column.
func fitGeneral(f float64, fits func(string) bool) string {
	for digits := 14; digits >= 1; digits-- {
		g, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'g', digits, 64), 64)
		s := sheet.FormatGeneral(g)
		if fits(s) {
			return s
		}
		e := strconv.FormatFloat(f, 'E', max(digits-1, 0), 64)
		mant, exp, _ := strings.Cut(e, "E")
		if strings.Contains(mant, ".") {
			mant = strings.TrimRight(strings.TrimRight(mant, "0"), ".")
		}
		sign := exp[:1]
		n := strings.TrimLeft(exp[1:], "0")
		for len(n) < 2 {
			n = "0" + n
		}
		if s := mant + "E" + sign + n; fits(s) {
			return s
		}
	}
	return sheet.FormatGeneral(f)
}

// borderWeight ranks the line styles for strongerBorder: heavier lines and
// solid lines before dashed ones.
var borderWeight = map[uint8]int{
	sheet.BorderHair: 1, sheet.BorderDashDotDot: 2, sheet.BorderDashDot: 3, sheet.BorderDotted: 4,
	sheet.BorderDashed: 5, sheet.BorderThin: 6, sheet.BorderMediumDashDotDot: 7, sheet.BorderSlantDashDot: 8,
	sheet.BorderMediumDashDot: 9, sheet.BorderMediumDashed: 10, sheet.BorderMedium: 11, sheet.BorderDouble: 12,
	sheet.BorderThick: 13,
}

// strongerBorder is the line that shows on an edge that two cells share: the
// heavier one; a when they weigh the same.
func strongerBorder(a, b sheet.Border) sheet.Border {
	if borderWeight[b.Line] > borderWeight[a.Line] {
		return b
	}
	return a
}

// drawDiagonal draws a diagonal line of a cell from (x0, y0) to (x1, y1).
// GDI draws the dashes of thin lines only; thicker dashed lines are solid.
func drawDiagonal(hdc uintptr, b sheet.Border, x0, y0, x1, y1 int32) {
	c := uint32(0)
	if v, ok := rgb(b.Color); ok {
		c = v
	} else if darkMode {
		c = colors.cellText
	}
	if b.Line == sheet.BorderDouble {
		diagonalLine(hdc, x0-1, y0, x1-1, y1, 1, 0, c)
		diagonalLine(hdc, x0+1, y0, x1+1, y1, 1, 0, c)
		return
	}
	width, dashes := linePattern(b.Line)
	style := uintptr(0) // PS_SOLID
	if width == 1 && dashes != nil {
		switch len(dashes) {
		case 2:
			style = 1 // PS_DASH
			if dashes[0] <= 2 {
				style = 2 // PS_DOT
			}
		case 4:
			style = 3 // PS_DASHDOT
		default:
			style = 4 // PS_DASHDOTDOT
		}
	}
	diagonalLine(hdc, x0, y0, x1, y1, width, style, c)
}

func diagonalLine(hdc uintptr, x0, y0, x1, y1, width int32, style uintptr, c uint32) {
	pen, _, _ := procCreatePen.Call(style, uintptr(width), uintptr(c))
	old, _, _ := procSelectObject.Call(hdc, pen)
	procMoveToEx.Call(hdc, uintptr(x0), uintptr(y0), 0)
	procLineTo.Call(hdc, uintptr(x1), uintptr(y1))
	procSelectObject.Call(hdc, old)
	procDeleteObject.Call(pen)
}

func drawBorder(hdc uintptr, b sheet.Border, x0, y0, x1, y1 int32, horizontal bool) {
	if b.Line == sheet.BorderNone {
		return
	}
	c := uint32(0)
	if v, ok := rgb(b.Color); ok {
		c = v
	} else if darkMode {
		c = colors.cellText
	}
	if b.Line == sheet.BorderDouble {
		if horizontal {
			line(hdc, x0, y0-1, x1, y1-1, c)
			line(hdc, x0, y0+1, x1, y1+1, c)
		} else {
			line(hdc, x0-1, y0, x1-1, y1, c)
			line(hdc, x0+1, y0, x1+1, y1, c)
		}
		return
	}
	width, dashes := linePattern(b.Line)
	// The line is width pixels thick around y0 (or x0) and runs from x0 to x1
	// (or y0 to y1), both included. The dashes keep their place on the
	// sheet, so that they go on from one cell to the next.
	from, to, across := x0, x1+1, y0
	if !horizontal {
		from, to, across = y0, y1+1, x0
	}
	dash := func(a, b int32) {
		rc := win.RECT{Left: a, Right: b, Top: across - width/2, Bottom: across - width/2 + width}
		if !horizontal {
			rc = win.RECT{Top: a, Bottom: b, Left: across - width/2, Right: across - width/2 + width}
		}
		fillRect(hdc, &rc, c)
	}
	if dashes == nil {
		dash(from, to)
		return
	}
	period := int32(0)
	for _, d := range dashes {
		period += d
	}
	pos := from - (from%period+period)%period // the start of the period of from
	for pos < to {
		for i, d := range dashes {
			if i%2 == 0 && pos+d > from && pos < to {
				dash(max(pos, from), min(pos+d, to))
			}
			pos += d
		}
	}
}

func (g *Grid) paintSelection(hdc uintptr, rows, cols []span) {
	sel := g.sel()
	box, ok := g.rangeRect(sel, rows, cols)
	if ok {
		// The border: 2 pixels around, and the fill handle.
		w := px(2)
		outer := win.RECT{Left: box.Left - 1, Top: box.Top - 1, Right: box.Right, Bottom: box.Bottom}
		for i := int32(0); i < w; i++ {
			frame(hdc, win.RECT{Left: outer.Left - i + 1, Top: outer.Top - i + 1, Right: outer.Right + i, Bottom: outer.Bottom + i}, colors.selLine)
		}
		hs := px(6)
		if g.ed.active() {
			hs = 0 // no fill handle while editing
		}
		handle := win.RECT{Left: box.Right - hs/2 - 1, Top: box.Bottom - hs/2 - 1, Right: box.Right + hs/2, Bottom: box.Bottom + hs/2}
		if hs > 0 {
			fillRect(hdc, &win.RECT{Left: handle.Left - 1, Top: handle.Top - 1, Right: handle.Right + 1, Bottom: handle.Bottom + 1}, colors.cell)
			fillRect(hdc, &handle, colors.selLine)
		}
	}
	// The cells that the array formula of the active cell fills.
	if area, ok := g.sheet().SpillAt(g.active()); ok && !g.ed.active() {
		if ab, ok := g.rangeRect(area, rows, cols); ok {
			frame(hdc, win.RECT{Left: ab.Left - 1, Top: ab.Top - 1, Right: ab.Right, Bottom: ab.Bottom}, colors.spill)
		}
	}
	// The range a fill drag reaches.
	if g.drag == dragFill && g.hasFill {
		if fb, ok := g.rangeRect(g.fillTo, rows, cols); ok {
			dashedFrame(hdc, fb, colors.selLine)
		}
	}
	// The cells a copy or cut came from.
	if cl := g.a.clip; cl != nil && cl.Sheet == g.a.si {
		if cb, ok := g.rangeRect(cl.From, rows, cols); ok {
			dashedFrame(hdc, win.RECT{Left: cb.Left - 1, Top: cb.Top - 1, Right: cb.Right, Bottom: cb.Bottom}, colors.selLine)
		}
	}
	// The references of a formula being edited.
	if g.ed.active() {
		for i, r := range g.ed.refs() {
			if r.From == r.To {
				r = g.withMerges(r)
			}
			if rb, ok := g.rangeRect(r, rows, cols); ok {
				c := refColors[i%len(refColors)]
				frame(hdc, win.RECT{Left: rb.Left - 1, Top: rb.Top - 1, Right: rb.Right, Bottom: rb.Bottom}, c)
				frame(hdc, win.RECT{Left: rb.Left, Top: rb.Top, Right: rb.Right - 1, Bottom: rb.Bottom - 1}, c)
			}
		}
	}
}

// refColors are the colours of the references of a formula being edited.
var refColors = []uint32{0x00D47800, 0x002020E0, 0x00A040A0, 0x00008000, 0x000080FF, 0x00808000}

// tintSelection tints the background of the selected cells, except the
// active one, as Excel does. It runs before the text is drawn, so the
// text keeps its colour.
func (g *Grid) tintSelection(hdc uintptr, rows, cols []span) {
	sel := g.sel()
	if g.oneCell() {
		return
	}
	box, ok := g.rangeRect(sel, rows, cols)
	if !ok {
		return
	}
	tint(hdc, box, colors.selFill, 0x60)
	if active, ok := g.cellRect(g.cur, rows, cols); ok {
		active.Right--
		active.Bottom--
		g.fillCell(hdc, g.active(), active, true)
	}
}

// tint blends a colour over a rectangle.
func tint(hdc uintptr, rc win.RECT, c uint32, alpha byte) {
	w, h := rc.Right-rc.Left, rc.Bottom-rc.Top
	if w <= 0 || h <= 0 {
		return
	}
	bmp, pix := newDIB(1, 1)
	if bmp == 0 {
		return
	}
	pix[0], pix[1], pix[2], pix[3] = byte(c>>16), byte(c>>8), byte(c), 0xFF
	mem, _, _ := procCreateCompatibleDC.Call(hdc)
	old, _, _ := procSelectObject.Call(mem, bmp)
	blend := uintptr(alpha) << 16 // AC_SRC_OVER, constant alpha
	procGdiAlphaBlend.Call(hdc, uintptr(rc.Left), uintptr(rc.Top), uintptr(w), uintptr(h), mem, 0, 0, 1, 1, blend)
	procSelectObject.Call(mem, old)
	procDeleteDC.Call(mem)
	procDeleteObject.Call(bmp)
}

func frame(hdc uintptr, rc win.RECT, c uint32) {
	line(hdc, rc.Left, rc.Top, rc.Right, rc.Top, c)
	line(hdc, rc.Left, rc.Bottom, rc.Right+1, rc.Bottom, c)
	line(hdc, rc.Left, rc.Top, rc.Left, rc.Bottom, c)
	line(hdc, rc.Right, rc.Top, rc.Right, rc.Bottom, c)
}

func dashedFrame(hdc uintptr, rc win.RECT, c uint32) {
	pen, _, _ := procCreatePen.Call(1, 1, uintptr(c)) // PS_DASH
	old, _, _ := procSelectObject.Call(hdc, pen)
	brush, _, _ := procGetStockObject.Call(5) // NULL_BRUSH
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	procRectangle.Call(hdc, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right+1), uintptr(rc.Bottom+1))
	procRectangle.Call(hdc, uintptr(rc.Left+1), uintptr(rc.Top+1), uintptr(rc.Right), uintptr(rc.Bottom))
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, old)
	procDeleteObject.Call(pen)
}

func (g *Grid) paintHeaders(hdc uintptr, rows, cols []span, rc win.RECT) {
	hw, hh := g.headerW(), g.headerH()
	sel := g.sel()
	full := win.RECT{Left: 0, Top: 0, Right: rc.Right, Bottom: hh}
	fillRect(hdc, &full, colors.header)
	full = win.RECT{Left: 0, Top: 0, Right: hw, Bottom: rc.Bottom}
	fillRect(hdc, &full, colors.header)
	var f logFont
	msg, _, _ := systemFonts()
	f = msg
	f.Height = int32(float64(f.Height) * math.Min(math.Max(g.zoom, 0.6), 2))
	font := createFont(&f)
	defer deleteObject(font)
	old, _, _ := procSelectObject.Call(hdc, font)
	defer procSelectObject.Call(hdc, old)
	allRows, allCols := g.fullRows(), g.fullCols()
	for _, c := range cols {
		if c.size == 0 {
			continue
		}
		box := win.RECT{Left: c.pos, Top: 0, Right: c.pos + c.size, Bottom: hh}
		textColor := colors.headerText
		if c.i >= sel.From.Col && c.i <= sel.To.Col {
			fillRect(hdc, &box, colors.headerSel)
			textColor = colors.selLine
			if allCols {
				fillRect(hdc, &box, colors.selLine)
				textColor = colors.cell
			}
			line(hdc, box.Left, hh-2, box.Right, hh-2, colors.selLine)
			line(hdc, box.Left, hh-1, box.Right, hh-1, colors.selLine)
		}
		line(hdc, box.Right-1, 0, box.Right-1, hh, colors.grid)
		drawText(hdc, sheet.ColName(c.i), box, dtCenter|dtVCenter|dtSingleLine, textColor)
	}
	for _, r := range rows {
		if r.size == 0 {
			continue
		}
		box := win.RECT{Left: 0, Top: r.pos, Right: hw, Bottom: r.pos + r.size}
		textColor := colors.headerText
		if r.i >= sel.From.Row && r.i <= sel.To.Row {
			fillRect(hdc, &box, colors.headerSel)
			textColor = colors.selLine
			if allRows {
				fillRect(hdc, &box, colors.selLine)
				textColor = colors.cell
			}
			line(hdc, hw-2, box.Top, hw-2, box.Bottom, colors.selLine)
			line(hdc, hw-1, box.Top, hw-1, box.Bottom, colors.selLine)
		}
		line(hdc, 0, box.Bottom-1, hw, box.Bottom-1, colors.grid)
		box.Right -= px(4)
		drawText(hdc, strconv.Itoa(r.i+1), box, dtRight|dtVCenter|dtSingleLine, textColor)
	}
	line(hdc, 0, hh-1, hw, hh-1, colors.grid)
	line(hdc, hw-1, 0, hw-1, rc.Bottom, colors.grid)
	// The select-all triangle in the corner.
	tri := px(9)
	pts := [3]win.POINT{{X: hw - px(3), Y: hh - px(3) - tri}, {X: hw - px(3), Y: hh - px(3)}, {X: hw - px(3) - tri, Y: hh - px(3)}}
	brush := solidBrush(colors.grid)
	pen, _, _ := procCreatePen.Call(0, 1, uintptr(colors.grid))
	op, _, _ := procSelectObject.Call(hdc, pen)
	ob, _, _ := procSelectObject.Call(hdc, brush)
	procPolygon.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 3)
	procSelectObject.Call(hdc, op)
	procSelectObject.Call(hdc, ob)
	procDeleteObject.Call(pen)
}
