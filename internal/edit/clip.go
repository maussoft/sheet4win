package edit

import (
	"strings"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// Clip is a copied range: the cells with their formulas and styles, for
// pasting within the app, and the text as shown, for other programs.
type Clip struct {
	Sheet int
	From  sheet.Range
	Cells [][]*sheet.Cell // rows of cells, nil for empty
	Cut   bool
	Text  string // tab separated, as Excel puts on the clipboard
}

// maxClip is the largest range that can be copied.
const maxClip = 4 << 20

// Copy copies a range. With cut, pasting it moves the cells instead.
func (d *Doc) Copy(si int, r sheet.Range, cut bool) *Clip {
	if d.Sheet(si) == nil {
		return nil
	}
	r = d.clip(si, r)
	if r.Rows()*r.Cols() > maxClip {
		return nil
	}
	cl := &Clip{Sheet: si, From: r, Cut: cut}
	s := d.WB.Sheets[si]
	var b strings.Builder
	for row := r.From.Row; row <= r.To.Row; row++ {
		line := make([]*sheet.Cell, r.Cols())
		for col := r.From.Col; col <= r.To.Col; col++ {
			a := sheet.Addr{Row: row, Col: col}
			line[col-r.From.Col] = copyCell(s.Cell(a))
			if s.IsSpilled(a) {
				// Its value, unless the formula is copied too.
				if from, _ := s.SpillAt(a); !r.Contains(from.From) {
					line[col-r.From.Col] = copyCell(s.Shown(a))
				}
			}
			if col > r.From.Col {
				b.WriteByte('\t')
			}
			b.WriteString(quoteTSV(d.Display(si, a).Text))
		}
		cl.Cells = append(cl.Cells, line)
		b.WriteString("\r\n")
	}
	cl.Text = b.String()
	return cl
}

// quoteTSV quotes a field with a tab, a line break or a quote, as Excel
// does.
func quoteTSV(s string) string {
	if !strings.ContainsAny(s, "\t\r\n\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// pasteRange is where a clip of rows by cols lands at sel: a selection
// that is a multiple of the clip's size is filled with copies, anything
// else gets one copy at its top-left cell.
func pasteRange(sel sheet.Range, rows, cols int) sheet.Range {
	sel = sel.Norm()
	r := sheet.Range{From: sel.From, To: sheet.Addr{Row: sel.From.Row + rows - 1, Col: sel.From.Col + cols - 1}}
	if sel.Rows()%rows == 0 && sel.Cols()%cols == 0 {
		r.To = sel.To
	}
	r.To.Row = min(r.To.Row, sheet.MaxRows-1)
	r.To.Col = min(r.To.Col, sheet.MaxCols-1)
	return r
}

// Paste pastes a clip at a selection and returns the range pasted. A cut
// clip moves its cells: they leave their place, and formulas that refer
// to them follow them.
func (d *Doc) Paste(si int, sel sheet.Range, cl *Clip) (sheet.Range, bool) {
	if d.Sheet(si) == nil || cl == nil || len(cl.Cells) == 0 || cl.Sheet >= len(d.WB.Sheets) {
		return sheet.Range{}, false
	}
	rows, cols := len(cl.Cells), len(cl.Cells[0])
	if cl.Cut {
		return d.move(si, sel.Norm().From, cl)
	}
	dst := pasteRange(sel, rows, cols)
	d.begin("Paste", false)
	for row := dst.From.Row; row <= dst.To.Row; row++ {
		for col := dst.From.Col; col <= dst.To.Col; col++ {
			i, j := (row-dst.From.Row)%rows, (col-dst.From.Col)%cols
			c := copyCell(cl.Cells[i][j])
			if c != nil && c.Formula != "" {
				src := sheet.Addr{Row: cl.From.From.Row + i, Col: cl.From.From.Col + j}
				c.Formula = formula.Shift(c.Formula, row-src.Row, col-src.Col)
			}
			d.set(si, sheet.Addr{Row: row, Col: col}, c)
		}
	}
	d.commit()
	return dst, true
}

// move pastes a cut clip.
func (d *Doc) move(si int, at sheet.Addr, cl *Clip) (sheet.Range, bool) {
	rows, cols := len(cl.Cells), len(cl.Cells[0])
	dst := sheet.Range{From: at, To: sheet.Addr{Row: at.Row + rows - 1, Col: at.Col + cols - 1}}
	if dst.To.Row >= sheet.MaxRows || dst.To.Col >= sheet.MaxCols {
		return sheet.Range{}, false
	}
	dr, dc := at.Row-cl.From.From.Row, at.Col-cl.From.From.Col
	d.begin("Move", true)
	src := d.WB.Sheets[cl.Sheet]
	dstSheet := d.WB.Sheets[si]
	if !d.moveTables(src, dstSheet, cl.From, dr, dc) {
		d.cur = nil
		return sheet.Range{}, false
	}
	// Take the cells as they are now (the clip may be old).
	cells := make([][]*sheet.Cell, rows)
	for i := range rows {
		cells[i] = make([]*sheet.Cell, cols)
		for j := range cols {
			a := sheet.Addr{Row: cl.From.From.Row + i, Col: cl.From.From.Col + j}
			cells[i][j] = copyCell(src.Cell(a))
			src.Set(a, nil)
		}
	}
	// References to the moved block follow it; within the same sheet
	// only (a move to another sheet keeps the references as they are).
	if si == cl.Sheet && (dr != 0 || dc != 0) {
		for _, other := range d.WB.Sheets {
			other.Each(func(_ sheet.Addr, c *sheet.Cell) {
				if c.Formula != "" {
					c.Formula = formula.Move(c.Formula, other.Name, src.Name, cl.From, dr, dc)
				}
			})
		}
		for i := range rows {
			for j := range cols {
				if c := cells[i][j]; c != nil && c.Formula != "" {
					c.Formula = formula.Move(c.Formula, src.Name, src.Name, cl.From, dr, dc)
				}
			}
		}
	}
	if si == cl.Sheet {
		own := src.Name
		d.changeKept(src, keptChange{
			formula: func(on, f string) string { return formula.Move(f, on, own, cl.From, dr, dc) },
			area: func(r sheet.Range) (sheet.Range, bool) {
				if cl.From.Contains(r.From) && cl.From.Contains(r.To) {
					r.From.Row, r.From.Col, r.To.Row, r.To.Col = r.From.Row+dr, r.From.Col+dc, r.To.Row+dr, r.To.Col+dc
				}
				return r, true
			},
		})
	}
	for i := range rows {
		for j := range cols {
			dstSheet.Set(sheet.Addr{Row: at.Row + i, Col: at.Col + j}, cells[i][j])
		}
	}
	d.commit()
	return dst, true
}

// PasteText pastes text from another program: tab separated rows, each
// field read as if typed. It returns the range pasted.
func (d *Doc) PasteText(si int, sel sheet.Range, text string) (sheet.Range, bool) {
	if d.Sheet(si) == nil {
		return sheet.Range{}, false
	}
	rows := ParseTSV(text)
	if len(rows) == 0 {
		return sheet.Range{}, false
	}
	at := sel.Norm().From
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	dst := sheet.Range{From: at, To: sheet.Addr{Row: min(at.Row+len(rows)-1, sheet.MaxRows-1), Col: min(at.Col+width-1, sheet.MaxCols-1)}}
	d.begin("Paste", false)
	for i, fields := range rows {
		for j, f := range fields {
			a := sheet.Addr{Row: at.Row + i, Col: at.Col + j}
			if a.Row >= sheet.MaxRows || a.Col >= sheet.MaxCols {
				continue
			}
			p, err := d.parseAt(si, a, f)
			if err != nil {
				p = Parsed{Value: sheet.Str(f)} // a broken formula is pasted as text
			}
			d.put(si, a, p, 0, 0)
		}
	}
	d.commit()
	return dst, true
}

// ParseTSV splits clipboard text into rows of fields. Fields in double
// quotes may hold tabs, line breaks and doubled quotes; a final line
// break does not start another row.
func ParseTSV(text string) [][]string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	var rows [][]string
	var row []string
	var field strings.Builder
	i := 0
	for i <= len(text) {
		// At the start of a field.
		if i < len(text) && text[i] == '"' {
			// A quoted field, if it closes before a tab, line break or end.
			j := i + 1
			var q strings.Builder
			closed := false
			for j < len(text) {
				if text[j] == '"' {
					if j+1 < len(text) && text[j+1] == '"' {
						q.WriteByte('"')
						j += 2
						continue
					}
					closed = true
					j++
					break
				}
				q.WriteByte(text[j])
				j++
			}
			if closed && (j == len(text) || text[j] == '\t' || text[j] == '\n') {
				field.WriteString(q.String())
				i = j
			}
		}
		for i < len(text) && text[i] != '\t' && text[i] != '\n' {
			field.WriteByte(text[i])
			i++
		}
		row = append(row, field.String())
		field.Reset()
		if i >= len(text) || text[i] == '\n' {
			rows = append(rows, row)
			row = nil
		}
		i++
	}
	return rows
}
