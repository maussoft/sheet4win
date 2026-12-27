// Package edit changes a workbook the way the user does in the grid:
// typing in cells, clearing, formatting, filling, inserting and deleting
// rows and columns, copying and pasting, sorting, finding and managing
// sheets. Every change can be undone and redone, and the formulas are
// recalculated after it. The window (package ui) only translates mouse
// and keyboard to these calls.
package edit

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// Doc is a workbook being edited.
type Doc struct {
	WB *sheet.Workbook
	E  *formula.Engine

	undo, redo []*step
	cur        *step
	version    int // counts changes; Saved compares it
	saved      int
}

// step is one undoable change: either a list of cell changes, or for
// changes to the structure of the workbook (rows, columns, sheets) the
// whole workbook before and after.
type step struct {
	name          string
	changes       []change
	before, after *sheet.Workbook
	// The areas of the array formulas on each sheet before and after: when
	// two need the same cells, the one that had them keeps them.
	spillsBefore, spillsAfter [][]sheet.Range
}

type change struct {
	sheet    int
	at       sheet.Addr
	old, new *sheet.Cell // nil: no cell
}

// New starts editing a workbook; it recalculates it.
func New(wb *sheet.Workbook) *Doc {
	if len(wb.Sheets) == 0 {
		wb.Sheets = append(wb.Sheets, sheet.NewSheet("Sheet1"))
	}
	d := &Doc{WB: wb, E: formula.NewEngine(wb)}
	d.E.KeepStored = true
	d.E.Recalc()
	return d
}

// Sheet returns sheet i, or nil.
func (d *Doc) Sheet(i int) *sheet.Sheet {
	if i < 0 || i >= len(d.WB.Sheets) {
		return nil
	}
	return d.WB.Sheets[i]
}

// Modified tells whether there are changes since MarkSaved.
func (d *Doc) Modified() bool { return d.version != d.saved }

// Version changes with every step.
func (d *Doc) Version() int { return d.version }

// TakeBack undoes the last step for good, as if it was not done.
func (d *Doc) TakeBack() {
	if d.Undo() {
		d.redo = d.redo[:len(d.redo)-1]
	}
}

// MarkSaved records that the workbook is saved as it is.
func (d *Doc) MarkSaved() { d.saved = d.version }

// CanUndo and CanRedo tell whether there is something to undo or redo;
// UndoName and RedoName name it ("Typing", "Delete rows").
func (d *Doc) CanUndo() bool { return len(d.undo) > 0 }
func (d *Doc) CanRedo() bool { return len(d.redo) > 0 }

func (d *Doc) UndoName() string {
	if len(d.undo) == 0 {
		return ""
	}
	return d.undo[len(d.undo)-1].name
}

func (d *Doc) RedoName() string {
	if len(d.redo) == 0 {
		return ""
	}
	return d.redo[len(d.redo)-1].name
}

// maxUndo is the number of steps kept.
const maxUndo = 200

// begin starts a step. A structural step keeps a copy of the workbook.
func (d *Doc) begin(name string, structural bool) {
	d.cur = &step{name: name, spillsBefore: d.spills()}
	if structural {
		d.cur.before = d.WB.Clone()
	}
}

// commit ends a step: it is kept for undo if it changed something, and
// the workbook is recalculated.
func (d *Doc) commit() {
	s := d.cur
	if s == nil {
		return
	}
	n := len(s.changes)
	d.syncTables()
	d.cur = nil
	if len(s.changes) > n && d.unchanged(s.changes) {
		// A header that was cleared and got its old name back.
		d.E.Recalc()
		return
	}
	if s.before != nil {
		if sameWorkbook(s.before, d.WB) {
			return
		}
		s.after = d.WB.Clone()
	} else if len(s.changes) == 0 {
		return
	}
	d.undo = append(d.undo, s)
	if len(d.undo) > maxUndo {
		d.undo = d.undo[len(d.undo)-maxUndo:]
	}
	d.redo = nil
	d.version++
	d.E.Recalc()
	s.spillsAfter = d.spills()
}

// spills lists the areas of the array formulas of each sheet.
func (d *Doc) spills() [][]sheet.Range {
	out := make([][]sheet.Range, len(d.WB.Sheets))
	for i, s := range d.WB.Sheets {
		out[i] = s.Spills()
	}
	return out
}

func (d *Doc) setSpills(areas [][]sheet.Range) {
	for i, s := range d.WB.Sheets {
		if i < len(areas) {
			s.SetSpills(areas[i])
		}
	}
}

func (d *Doc) revert(s *step) {
	if s.before != nil {
		d.replace(s.before)
		return
	}
	for i := len(s.changes) - 1; i >= 0; i-- {
		c := s.changes[i]
		d.WB.Sheets[c.sheet].Set(c.at, copyCell(c.old))
	}
	d.syncTables()
}

func (d *Doc) apply(s *step) {
	if s.after != nil {
		d.replace(s.after)
		return
	}
	for _, c := range s.changes {
		d.WB.Sheets[c.sheet].Set(c.at, copyCell(c.new))
	}
	d.syncTables()
}

// replace puts a copy of wb in place of the workbook; the *Workbook stays
// the same, so that the engine and the window keep working with it.
//
// Styles are only ever added, and cell steps refer to them by index, so
// the style list stays as long as it is: an older copy has a prefix of it.
func (d *Doc) replace(wb *sheet.Workbook) {
	styles := d.WB.Styles
	*d.WB = *wb.Clone()
	if len(styles) > len(d.WB.Styles) {
		d.WB.Styles = styles
	}
}

// Undo undoes the last step; it reports whether there was one.
func (d *Doc) Undo() bool {
	if len(d.undo) == 0 {
		return false
	}
	s := d.undo[len(d.undo)-1]
	d.undo = d.undo[:len(d.undo)-1]
	d.revert(s)
	d.setSpills(s.spillsBefore)
	d.redo = append(d.redo, s)
	d.version--
	d.E.Recalc()
	return true
}

// Redo does the last undone step again.
func (d *Doc) Redo() bool {
	if len(d.redo) == 0 {
		return false
	}
	s := d.redo[len(d.redo)-1]
	d.redo = d.redo[:len(d.redo)-1]
	d.apply(s)
	d.setSpills(s.spillsAfter)
	d.undo = append(d.undo, s)
	d.version++
	d.E.Recalc()
	return true
}

func copyCell(c *sheet.Cell) *sheet.Cell {
	if c == nil {
		return nil
	}
	cc := *c
	return &cc
}

// set changes a cell within a step and records the change.
func (d *Doc) set(si int, a sheet.Addr, c *sheet.Cell) {
	s := d.WB.Sheets[si]
	old := copyCell(s.Cell(a))
	if c != nil && c.Value.Kind == sheet.Empty && c.Formula == "" && c.Style == 0 {
		c = nil
	}
	if old == nil && c == nil || old != nil && c != nil && (*old == *c || sameFormula(old, c)) {
		return
	}
	s.Set(a, copyCell(c))
	if d.cur != nil && d.cur.before == nil {
		d.cur.changes = append(d.cur.changes, change{si, a, old, copyCell(c)})
	}
}

// cell returns a copy of a cell to change; an empty cell for none.
func (d *Doc) cell(si int, a sheet.Addr) *sheet.Cell {
	if c := d.WB.Sheets[si].Cell(a); c != nil {
		return copyCell(c)
	}
	return &sheet.Cell{}
}

// ErrSheet is returned for a sheet index out of range.
var ErrSheet = errors.New("no such sheet")

// FormulaError is a formula that does not parse.
type FormulaError struct {
	Formula string
	Err     error
}

func (e *FormulaError) Error() string {
	return "There is a problem with this formula: " + e.Err.Error()
}
func (e *FormulaError) Unwrap() error { return e.Err }

// Parsed is what typing text in a cell gives.
type Parsed struct {
	Value   sheet.Value
	Formula string // without "="
	NumFmt  string // a format the text implies ("12%" gives "0%")
}

// ParseInput reads text typed in a cell. A leading "=" makes a formula
// (checked and put in canonical form); a leading apostrophe makes the rest
// text; otherwise numbers, dates, times, percentages, booleans and errors
// are recognised.
func (d *Doc) ParseInput(text string) (Parsed, error) {
	if formula.IsFormula(text) {
		src := formula.Close(strings.TrimSpace(text[1:]))
		if err := formula.Valid(src); err != nil {
			return Parsed{}, &FormulaError{src, err}
		}
		return Parsed{Formula: formula.Canonical(src)}, nil
	}
	if strings.HasPrefix(text, "'") {
		if text == "'" {
			return Parsed{}, nil
		}
		return Parsed{Value: sheet.Str(text[1:])}, nil
	}
	if text == "=" {
		return Parsed{Value: sheet.Str("=")}, nil
	}
	v, f := numfmt.ParseInput(text, d.WB.Date1904)
	if src := formula.Close(strings.TrimSpace(text)); v.Kind == sheet.Text && formula.IsCalculation(src, d.WB) {
		return Parsed{Formula: formula.Canonical(src)}, nil
	}
	return Parsed{Value: v, NumFmt: f}, nil
}

// Input sets a cell to typed text (see ParseInput); empty text clears the
// cell's content and keeps its formatting.
func (d *Doc) Input(si int, a sheet.Addr, text string) error {
	if s := d.Sheet(si); s != nil {
		if c := s.Cell(a); c != nil && c.Formula != "" && text == d.EditText(si, a) {
			return nil // the same formula; one of before dynamic arrays stays so
		}
	}
	return d.InputRange(si, sheet.Range{From: a, To: a}, text)
}

// InputRange types the same text in every cell of r (Ctrl+Enter); a
// formula is adjusted for each cell as when it is filled from the first.
func (d *Doc) InputRange(si int, r sheet.Range, text string) error {
	if d.Sheet(si) == nil {
		return ErrSheet
	}
	r = r.Norm()
	p, err := d.parseAt(si, r.From, text)
	if err != nil {
		return err
	}
	if whole, err := d.fixedArray(si, r); err != nil {
		if r.From != r.To || r.From != whole.From || p.Formula == "" {
			return err
		}
		return d.InputArray(si, whole, text) // another formula for the array
	}
	d.begin("Typing", false)
	for row := r.From.Row; row <= r.To.Row; row++ {
		for col := r.From.Col; col <= r.To.Col; col++ {
			a := sheet.Addr{Row: row, Col: col}
			if m, ok := d.WB.Sheets[si].MergeAt(a); ok && m.From != a {
				continue // hidden under the merge
			}
			d.put(si, a, p, row-r.From.Row, col-r.From.Col)
		}
	}
	d.commit()
	return nil
}

// ErrArrayPart is returned for a change to some of the cells of an array
// formula entered with Ctrl+Shift+Enter.
var ErrArrayPart = errors.New("You can't change part of an array.")

// fixedArray finds an array formula entered with Ctrl+Shift+Enter that is
// partly in r.
func (d *Doc) fixedArray(si int, r sheet.Range) (sheet.Range, error) {
	s := d.WB.Sheets[si]
	for _, area := range s.Spills() {
		if c := s.Cell(area.From); c != nil && c.Array == sheet.Fixed && area.Overlaps(r) && !(r.Contains(area.From) && r.Contains(area.To)) {
			return area, ErrArrayPart
		}
	}
	return sheet.Range{}, nil
}

// InputArray enters a formula as one array formula for all cells of r
// (Ctrl+Shift+Enter).
func (d *Doc) InputArray(si int, r sheet.Range, text string) error {
	if d.Sheet(si) == nil {
		return ErrSheet
	}
	r = r.Norm()
	p, err := d.parseAt(si, r.From, text)
	if err != nil {
		return err
	}
	if p.Formula == "" || r.Rows()*r.Cols() > maxCells {
		return d.InputRange(si, r, text)
	}
	if _, err := d.fixedArray(si, r); err != nil {
		return err
	}
	d.begin("Typing", false)
	d.each(si, r, true, func(a sheet.Addr) {
		c := d.cell(si, a)
		clearContent(c)
		d.set(si, a, c)
	})
	d.put(si, r.From, p, 0, 0)
	c := d.cell(si, r.From)
	c.Array, c.Rows, c.Cols = sheet.Fixed, r.Rows(), r.Cols()
	d.set(si, r.From, c)
	d.commit()
	return nil
}

// clearContent removes the value or formula of a cell.
func clearContent(c *sheet.Cell) { *c = sheet.Cell{Style: c.Style} }

// put sets parsed input in a cell, moving a formula by dr, dc.
func (d *Doc) put(si int, a sheet.Addr, p Parsed, dr, dc int) {
	c := d.cell(si, a)
	clearContent(c)
	c.Value = p.Value
	if p.Formula != "" {
		c.Formula, c.Array = formula.Shift(p.Formula, dr, dc), sheet.Dynamic
		c.Value = sheet.Value{}
		if d.WB.Style(c.Style).NumFmt == "" {
			s := d.WB.Sheets[si]
			p.NumFmt = formula.ResultFormat(c.Formula, s, d.WB, func(s *sheet.Sheet, a sheet.Addr) string {
				return d.WB.CellStyle(s, a).NumFmt
			})
		}
	}
	if p.NumFmt != "" {
		st := d.WB.Style(c.Style)
		// The format of what was typed replaces General, and a date format
		// replaces a number format (and the other way round), as in Excel.
		if st.NumFmt == "" || numfmt.IsDate(st.NumFmt) != numfmt.IsDate(p.NumFmt) {
			st.NumFmt = p.NumFmt
			c.Style = d.WB.StyleID(st)
		}
	}
	d.set(si, a, c)
}

// EditText is the text to edit for a cell: the formula with "=", or the
// value as it would be typed (dates in the format they show, as Excel
// does for common formats, numbers in full precision).
func (d *Doc) EditText(si int, a sheet.Addr) string {
	s := d.Sheet(si)
	if s == nil {
		return ""
	}
	c := s.Cell(a)
	if c == nil {
		return ""
	}
	if c.Formula != "" {
		return d.formulaText(c)
	}
	v := c.Value
	switch v.Kind {
	case sheet.Number:
		f := d.WB.Style(c.Style).NumFmt
		switch {
		case numfmt.IsDate(f):
			return editDate(v.Num, f, d.WB.Date1904)
		case numfmt.IsPercent(f):
			return sheet.FormatGeneral(v.Num*100) + "%"
		}
		return sheet.FormatGeneral(v.Num)
	case sheet.Text:
		// Text that would read as something else gets an apostrophe.
		if p, _ := d.ParseInput(v.Str); p.Value.Kind != sheet.Text || p.Formula != "" || strings.HasPrefix(v.Str, "'") {
			return "'" + v.Str
		}
		return v.Str
	}
	return v.String()
}

// formulaText is the formula of a cell as Excel shows it, with "=".
func (d *Doc) formulaText(c *sheet.Cell) string {
	f := c.Formula
	if c.Array == sheet.OneValue {
		f = formula.Explicit(f, d.WB.Names)
	}
	return "=" + formula.Show(f)
}

// BarText is the text of the formula bar for a cell that is not being
// edited: like EditText, but an array formula entered with Ctrl+Shift+Enter
// is in braces, and a cell that an array formula fills shows that formula;
// other tells that it is the formula of another cell.
func (d *Doc) BarText(si int, a sheet.Addr) (text string, other bool) {
	s := d.Sheet(si)
	if s == nil {
		return "", false
	}
	if s.IsSpilled(a) {
		r, _ := s.SpillAt(a)
		a, other = r.From, true
	}
	text = d.EditText(si, a)
	if c := s.Cell(a); c != nil && c.Array == sheet.Fixed {
		text = "{" + text + "}"
	}
	return text, other
}

// editDate shows a date for editing: m/d/yyyy for dates, with h:mm:ss
// when it has a time; times alone as h:mm:ss.
func editDate(serial float64, f string, d1904 bool) string {
	layout := "yyyy-mm-dd"
	frac := serial - float64(int64(serial))
	switch {
	case !numfmt.HasDate(f):
		layout = "h:mm:ss"
		if serial >= 1 || serial < 0 {
			layout = "[h]:mm:ss"
		}
	case frac != 0:
		layout = "yyyy-mm-dd h:mm:ss"
	}
	return numfmt.FormatNumber(serial, layout, d1904).Text
}

// Display is a cell as it is shown: its text in its number format, and the
// colour the format asks for.
func (d *Doc) Display(si int, a sheet.Addr) numfmt.Result {
	s := d.Sheet(si)
	if s == nil {
		return numfmt.Result{}
	}
	c := s.Shown(a)
	if c == nil {
		return numfmt.Result{}
	}
	return numfmt.Format(c.Value, d.WB.Style(c.Style).NumFmt, d.WB.Date1904)
}

// sameWorkbook tells whether two workbooks have the same sheets, cells,
// layout and names (the style list is not compared: it only grows).
func sameWorkbook(a, b *sheet.Workbook) bool {
	if len(a.Sheets) != len(b.Sheets) || a.Date1904 != b.Date1904 || !maps.Equal(a.Names, b.Names) ||
		!maps.Equal(a.Keep.Parts, b.Keep.Parts) {
		return false
	}
	for i, x := range a.Sheets {
		y := b.Sheets[i]
		if x.Name != y.Name || x.FrozenRows != y.FrozenRows || x.FrozenCols != y.FrozenCols || x.State != y.State || x.NoGrid != y.NoGrid || !x.Keep.Equal(y.Keep) || x.Len() != y.Len() ||
			!slices.Equal(x.Merges, y.Merges) || !slices.EqualFunc(x.Tables, y.Tables, (*sheet.Table).Equal) || !maps.Equal(x.ColWidths, y.ColWidths) || !maps.Equal(x.RowHeights, y.RowHeights) ||
			!maps.Equal(x.HiddenRows, y.HiddenRows) || !maps.Equal(x.HiddenCols, y.HiddenCols) {
			return false
		}
		same := true
		x.Each(func(at sheet.Addr, c *sheet.Cell) {
			if d := y.Cell(at); d == nil || *d != *c {
				same = false
			}
		})
		if !same {
			return false
		}
	}
	return true
}

// sameFormula tells whether two cells have the same formula and style; their
// values are results, which recalculation sets.
func sameFormula(a, b *sheet.Cell) bool {
	return a.Formula != "" && a.Formula == b.Formula && a.Style == b.Style && a.Array == b.Array && a.Rows == b.Rows && a.Cols == b.Cols
}
