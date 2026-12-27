package edit

import (
	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// maxCells is the most cells an operation on a range visits; whole rows
// and columns, and ranges bigger than that, are cut to the part of the
// sheet in use.
const maxCells = 1 << 22

// clip limits a range to the used part of a sheet when it is huge.
func (d *Doc) clip(si int, r sheet.Range) sheet.Range {
	r = r.Norm()
	if r.Rows() < sheet.MaxRows && r.Cols() < sheet.MaxCols && r.Rows()*r.Cols() <= maxCells {
		return r
	}
	rows, cols := d.WB.Sheets[si].Extent()
	r.To.Row = min(r.To.Row, max(rows-1, r.From.Row))
	r.To.Col = min(r.To.Col, max(cols-1, r.From.Col))
	return r
}

// each calls f for each address of a (clipped) range; with existing only
// for the cells that exist.
func (d *Doc) each(si int, r sheet.Range, existing bool, f func(a sheet.Addr)) {
	r = d.clip(si, r)
	s := d.WB.Sheets[si]
	if existing && r.Rows()*r.Cols() > s.Len() {
		for _, a := range s.ShownAddrs() {
			if r.Contains(a) {
				f(a)
			}
		}
		return
	}
	for row := r.From.Row; row <= r.To.Row; row++ {
		for col := r.From.Col; col <= r.To.Col; col++ {
			a := sheet.Addr{Row: row, Col: col}
			if !existing || s.Shown(a) != nil {
				f(a)
			}
		}
	}
}

// Clear removes the contents of a range (Delete key): values and
// formulas; formatting stays.
func (d *Doc) Clear(si int, r sheet.Range) {
	if d.Sheet(si) == nil {
		return
	}
	d.begin("Clear", false)
	d.each(si, r, true, func(a sheet.Addr) {
		c := d.cell(si, a)
		clearContent(c)
		d.set(si, a, c)
	})
	d.commit()
}

// ClearAll removes contents and formatting.
func (d *Doc) ClearAll(si int, r sheet.Range) {
	if d.Sheet(si) == nil {
		return
	}
	d.begin("Clear all", false)
	d.each(si, r, true, func(a sheet.Addr) { d.set(si, a, nil) })
	d.commit()
}

// ClearFormats removes the formatting of a range and keeps the contents.
func (d *Doc) ClearFormats(si int, r sheet.Range) {
	if d.Sheet(si) == nil {
		return
	}
	d.begin("Clear formats", false)
	d.each(si, r, true, func(a sheet.Addr) {
		c := d.cell(si, a)
		c.Style = 0
		d.set(si, a, c)
	})
	d.commit()
}

// Format changes the style of every cell in a range.
func (d *Doc) Format(si int, r sheet.Range, name string, f func(*sheet.Style)) {
	if d.Sheet(si) == nil {
		return
	}
	d.begin(name, false)
	ids := map[int]int{} // old style id to new
	d.each(si, r, false, func(a sheet.Addr) {
		c := d.cell(si, a)
		id, ok := ids[c.Style]
		if !ok {
			st := d.WB.Style(c.Style)
			f(&st)
			id = d.WB.StyleID(st)
			ids[c.Style] = id
		}
		c.Style = id
		d.set(si, a, c)
	})
	d.commit()
}

// SetColWidth sets the width of columns in points; 0 is the default.
func (d *Doc) SetColWidth(si int, cols []int, w float64) {
	s := d.Sheet(si)
	if s == nil {
		return
	}
	d.begin("Column width", true)
	for _, c := range cols {
		if w <= 0 {
			delete(s.ColWidths, c)
		} else {
			s.ColWidths[c] = w
		}
	}
	d.commit()
}

// SetRowHeight sets the height of rows in points; 0 is the default.
func (d *Doc) SetRowHeight(si int, rows []int, h float64) {
	s := d.Sheet(si)
	if s == nil {
		return
	}
	d.begin("Row height", true)
	for _, r := range rows {
		if h <= 0 {
			delete(s.RowHeights, r)
		} else {
			s.RowHeights[r] = h
		}
	}
	d.commit()
}

// Hide hides or shows rows or columns.
func (d *Doc) Hide(si int, axis formula.Axis, from, to int, hide bool) {
	s := d.Sheet(si)
	if s == nil {
		return
	}
	name := "Hide"
	if !hide {
		name = "Unhide"
	}
	d.begin(name, true)
	m := s.HiddenRows
	if axis == formula.Cols {
		m = s.HiddenCols
	}
	for i := from; i <= to; i++ {
		if hide {
			m[i] = true
		} else {
			delete(m, i)
		}
	}
	d.commit()
}

// Freeze sets the frozen rows and columns.
func (d *Doc) Freeze(si, rows, cols int) {
	s := d.Sheet(si)
	if s == nil || s.FrozenRows == rows && s.FrozenCols == cols {
		return
	}
	d.begin("Freeze panes", true)
	s.FrozenRows, s.FrozenCols = max(0, rows), max(0, cols)
	d.commit()
}

// Merge merges a range; merges it overlaps are removed first. The values
// of the cells other than the top-left one are kept in the sheet but not
// shown, as in Excel after "merge" without the warning.
func (d *Doc) Merge(si int, r sheet.Range) {
	s := d.Sheet(si)
	r = r.Norm()
	if s == nil || r.Rows()*r.Cols() < 2 {
		return
	}
	for _, t := range s.Tables {
		if t.Ref.Overlaps(r) {
			return // Excel does not merge cells of a table
		}
	}
	d.begin("Merge cells", true)
	s.Merges = withoutOverlaps(s.Merges, r)
	s.Merges = append(s.Merges, r)
	d.commit()
}

// Unmerge removes the merges that overlap a range.
func (d *Doc) Unmerge(si int, r sheet.Range) {
	s := d.Sheet(si)
	if s == nil {
		return
	}
	kept := withoutOverlaps(s.Merges, r.Norm())
	if len(kept) == len(s.Merges) {
		return
	}
	d.begin("Unmerge cells", true)
	s.Merges = kept
	d.commit()
}

func withoutOverlaps(ms []sheet.Range, r sheet.Range) []sheet.Range {
	var out []sheet.Range
	for _, m := range ms {
		if !m.Overlaps(r) {
			out = append(out, m)
		}
	}
	return out
}

// Insert inserts n rows (axis Rows) or columns before index at of sheet
// si; a negative n deletes -n of them from at. Formulas in every sheet,
// defined names, merges, sizes and hidden rows follow.
func (d *Doc) Insert(si int, axis formula.Axis, at, n int) {
	s := d.Sheet(si)
	if s == nil || n == 0 || at < 0 {
		return
	}
	name := map[bool]string{true: "Insert", false: "Delete"}[n > 0]
	if axis == formula.Rows {
		name += " rows"
	} else {
		name += " columns"
	}
	d.begin(name, true)
	limit := sheet.MaxRows
	if axis == formula.Cols {
		limit = sheet.MaxCols
	}
	// Move the cells.
	pos := func(a sheet.Addr) int {
		if axis == formula.Rows {
			return a.Row
		}
		return a.Col
	}
	moved := map[sheet.Addr]*sheet.Cell{}
	for _, a := range s.Addrs() {
		p := pos(a)
		if p < at {
			continue
		}
		c := s.Cell(a)
		s.Set(a, nil)
		if n < 0 && p < at-n {
			continue // deleted
		}
		np := p + n
		if np >= limit {
			continue // pushed off the sheet
		}
		b := a
		if axis == formula.Rows {
			b.Row = np
		} else {
			b.Col = np
		}
		moved[b] = c
	}
	// An array formula of fixed size grows or shrinks with its cells.
	for _, a := range s.Addrs() {
		resizeArray(s.Cell(a), a, axis, at, n)
	}
	for a, c := range moved {
		s.Set(a, c)
	}
	// Adjust the formulas of all sheets and the names.
	d.eachFormula(func(own, src string) string { return formula.Insert(src, own, s.Name, axis, at, n) })
	d.insertInTables(s, axis, at, n, limit)
	d.insertInKept(s, axis, at, n, limit)
	// Merges.
	var merges []sheet.Range
	for _, m := range s.Merges {
		lo, hi := &m.From.Row, &m.To.Row
		if axis == formula.Cols {
			lo, hi = &m.From.Col, &m.To.Col
		}
		if !shiftSpan(lo, hi, at, n, limit) {
			continue
		}
		if m.Rows()*m.Cols() > 1 {
			merges = append(merges, m)
		}
	}
	s.Merges = merges
	// Sizes and hidden rows or columns.
	if axis == formula.Rows {
		s.RowHeights = shiftKeys(s.RowHeights, at, n, limit)
		s.HiddenRows = shiftKeys(s.HiddenRows, at, n, limit)
		if s.FrozenRows > at {
			s.FrozenRows = max(at, s.FrozenRows+n)
		}
	} else {
		s.ColWidths = shiftKeys(s.ColWidths, at, n, limit)
		s.HiddenCols = shiftKeys(s.HiddenCols, at, n, limit)
		if s.FrozenCols > at {
			s.FrozenCols = max(at, s.FrozenCols+n)
		}
	}
	d.commit()
}

// resizeArray changes the size of the array formula c at a, entered with
// Ctrl+Shift+Enter, for n rows or columns inserted or deleted at at.
func resizeArray(c *sheet.Cell, a sheet.Addr, axis formula.Axis, at, n int) {
	if c.Array != sheet.Fixed {
		return
	}
	first, size := a.Row, c.Rows
	if axis == formula.Cols {
		first, size = a.Col, c.Cols
	}
	last := first + size - 1
	if at <= first || at > last {
		return
	}
	if n > 0 {
		size += n
	} else {
		size -= min(-n, last-at+1)
	}
	if axis == formula.Cols {
		c.Cols = size
	} else {
		c.Rows = size
	}
}

// shiftSpan moves the span lo..hi for n inserted (or -n deleted) at at;
// it returns false when the span is gone.
func shiftSpan(lo, hi *int, at, n, limit int) bool {
	if n > 0 {
		if *lo >= at {
			*lo += n
		}
		if *hi >= at {
			*hi += n
		}
		if *lo >= limit {
			return false
		}
		*hi = min(*hi, limit-1)
		return true
	}
	del := -n
	end := at + del
	switch {
	case *hi < at:
	case *lo >= end:
		*lo -= del
		*hi -= del
	case *lo >= at && *hi < end:
		return false
	default:
		if *lo > at {
			*lo = at
		}
		if *hi < end {
			*hi = at - 1
		} else {
			*hi -= del
		}
	}
	return *lo <= *hi
}

func shiftKeys[V any](m map[int]V, at, n, limit int) map[int]V {
	out := make(map[int]V, len(m))
	for k, v := range m {
		switch {
		case k < at:
			out[k] = v
		case n < 0 && k < at-n:
		case k+n < limit:
			out[k+n] = v
		}
	}
	return out
}

// Fill copies the first row (down) or column (right) of a range to the
// rest of it, adjusting formulas (Ctrl+D, Ctrl+R).
func (d *Doc) Fill(si int, r sheet.Range, down bool) {
	if d.Sheet(si) == nil {
		return
	}
	r = d.clip(si, r)
	src := r
	if down {
		src.To.Row = src.From.Row
	} else {
		src.To.Col = src.From.Col
	}
	name := "Fill down"
	if !down {
		name = "Fill right"
	}
	d.begin(name, false)
	d.each(si, r, false, func(a sheet.Addr) {
		var from sheet.Addr
		if down {
			from = sheet.Addr{Row: r.From.Row, Col: a.Col}
		} else {
			from = sheet.Addr{Row: a.Row, Col: r.From.Col}
		}
		if from == a {
			return
		}
		d.set(si, a, d.shifted(si, from, a))
	})
	d.commit()
}

// shifted is the cell at from as it would be when copied to to.
func (d *Doc) shifted(si int, from, to sheet.Addr) *sheet.Cell {
	c := copyCell(d.WB.Sheets[si].Shown(from))
	if c == nil {
		return nil
	}
	if c.Formula != "" {
		c.Formula = formula.Shift(c.Formula, to.Row-from.Row, to.Col-from.Col)
	}
	return c
}

// Stats are the figures of a selection for the status bar.
type Stats struct {
	Count   int // cells that are not empty
	Numbers int // cells with a number
	Sum     float64
	Min     float64
	Max     float64
}

// Average of the numbers.
func (s Stats) Average() float64 {
	if s.Numbers == 0 {
		return 0
	}
	return s.Sum / float64(s.Numbers)
}

// Stats counts and sums a range.
func (d *Doc) Stats(si int, r sheet.Range) Stats {
	var st Stats
	if d.Sheet(si) == nil {
		return st
	}
	s := d.WB.Sheets[si]
	d.each(si, r, true, func(a sheet.Addr) {
		v := s.Value(a)
		if v.Kind == sheet.Empty {
			return
		}
		st.Count++
		if v.Kind == sheet.Number {
			if st.Numbers == 0 || v.Num < st.Min {
				st.Min = v.Num
			}
			if st.Numbers == 0 || v.Num > st.Max {
				st.Max = v.Num
			}
			st.Numbers++
			st.Sum += v.Num
		}
	})
	return st
}
