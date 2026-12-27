package edit

import (
	"slices"
	"strings"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// eachFormula replaces every formula of the workbook within a structural
// step: of the cells, the defined names and the columns of tables. own is
// the sheet a formula is on, empty for names.
func (d *Doc) eachFormula(f func(own, src string) string) {
	for _, s := range d.WB.Sheets {
		s.Each(func(_ sheet.Addr, c *sheet.Cell) {
			if c.Formula != "" {
				c.Formula = f(s.Name, c.Formula)
			}
		})
	}
	d.eachHiddenFormula(f)
	d.changeKept(nil, keptChange{formula: f})
}

// eachHiddenFormula does the names and the columns of tables only.
func (d *Doc) eachHiddenFormula(f func(own, src string) string) {
	for k, v := range d.WB.Names {
		d.WB.Names[k] = f("", v)
	}
	for _, s := range d.WB.Sheets {
		for _, t := range s.Tables {
			for i := range t.Columns {
				if c := &t.Columns[i]; c.Formula != "" {
					c.Formula = f(s.Name, c.Formula)
				}
			}
		}
	}
}

// parseAt is ParseInput for a cell: references to tables are checked and
// completed, as [@Price] depends on where it is.
func (d *Doc) parseAt(si int, a sheet.Addr, text string) (Parsed, error) {
	p, err := d.ParseInput(text)
	if err != nil || p.Formula == "" {
		return p, err
	}
	f, err := formula.ResolveTables(p.Formula, d.WB, d.WB.Sheets[si], a)
	if err != nil {
		return Parsed{}, &FormulaError{p.Formula, err}
	}
	p.Formula = f
	return p, nil
}

// insertInTables adjusts the tables of sheet s for n rows or columns
// inserted at at (deleted for n < 0). It runs after the cells have moved.
func (d *Doc) insertInTables(s *sheet.Sheet, axis formula.Axis, at, n, limit int) {
	var kept []*sheet.Table
	for _, t := range s.Tables {
		if axis == formula.Rows {
			if d.insertTableRows(s, t, at, n, limit) {
				kept = append(kept, t)
				continue
			}
		} else if d.insertTableCols(t, at, n, limit) {
			kept = append(kept, t)
			continue
		}
		d.eachFormula(func(_, src string) string { return formula.DeleteTable(src, t.Name) })
	}
	s.Tables = kept
}

// insertTableRows returns false when the table is gone.
func (d *Doc) insertTableRows(s *sheet.Sheet, t *sheet.Table, at, n, limit int) bool {
	deleted := func(row int) bool { return n < 0 && row >= at && row < at-n }
	noHeader, noTotals := t.Header && deleted(t.Ref.From.Row), t.Totals && deleted(t.Ref.To.Row)
	if !shiftSpan(&t.Ref.From.Row, &t.Ref.To.Row, at, n, limit) {
		return false
	}
	t.Header = t.Header && !noHeader
	t.Totals = t.Totals && !noTotals
	if _, ok := t.Data(); ok {
		return true
	}
	// All data rows are deleted. As in Excel an empty one stays, when
	// there is room for it under the header.
	if !t.Header || t.Totals || t.Ref.To.Row+1 >= limit {
		return false
	}
	r := t.Ref
	r.From.Row, r.To.Row = r.To.Row+1, r.To.Row+1
	for col := r.From.Col; col <= r.To.Col; col++ {
		if c := s.Cell(sheet.Addr{Row: r.From.Row, Col: col}); c != nil && (c.Value.Kind != sheet.Empty || c.Formula != "") {
			return false
		}
	}
	for _, o := range s.Tables {
		if o != t && o.Ref.Overlaps(r) {
			return false
		}
	}
	t.Ref.To.Row++
	return true
}

func (d *Doc) insertTableCols(t *sheet.Table, at, n, limit int) bool {
	first, last := t.Ref.From.Col, t.Ref.To.Col
	if n < 0 {
		from, to := max(at, first)-first, min(at-n, last+1)-first
		if from < to {
			if to-from == len(t.Columns) {
				return false
			}
			d.eachFormula(func(_, src string) string { return formula.DeleteColumns(src, t, from, to) })
			t.Columns = slices.Delete(t.Columns, from, to)
		}
	}
	if !shiftSpan(&t.Ref.From.Col, &t.Ref.To.Col, at, n, limit) {
		return false
	}
	if n > 0 && at > first && at <= last {
		// New columns; syncTables names them.
		t.Columns = slices.Insert(t.Columns, at-first, make([]sheet.TableColumn, n)...)
	}
	t.Columns = t.Columns[:min(len(t.Columns), t.Ref.Cols())] // pushed off the sheet
	return true
}

// syncTables keeps the names of the columns the same as the header cells.
// Within a step (d.cur) an empty or repeated header gets a name, as Excel
// does, and the formulas follow the new names. After undoing or redoing
// cell changes the cells and their formulas are right already, and only
// the names are taken from them.
func (d *Doc) syncTables() {
	for si, s := range d.WB.Sheets {
		for _, t := range s.Tables {
			renamed := map[string]string{}
			for i, name := range d.columnNames(si, t) {
				col := &t.Columns[i]
				a := sheet.Addr{Row: t.Ref.From.Row, Col: t.Ref.From.Col + i}
				if t.Header && d.cur != nil {
					if c := d.cell(si, a); c.Formula != "" || c.Value != sheet.Str(name) {
						clearContent(c)
						c.Value = sheet.Str(name)
						d.set(si, a, c)
					}
				}
				if name != col.Name {
					if col.Name != "" {
						renamed[strings.ToLower(col.Name)] = name
					}
					col.Name = name
				}
			}
			if len(renamed) == 0 {
				continue
			}
			rename := func(_, src string) string { return formula.RenameColumns(src, t.Name, renamed) }
			d.eachHiddenFormula(rename)
			if d.cur == nil {
				continue
			}
			for i, o := range d.WB.Sheets {
				for _, a := range o.Addrs() {
					c := o.Cell(a)
					if c.Formula == "" {
						continue
					}
					if f := rename("", c.Formula); f != c.Formula {
						n := copyCell(c)
						n.Formula = f
						d.set(i, a, n)
					}
				}
			}
		}
	}
}

// headerText is the text a header cell has as the name of a column.
func (d *Doc) headerText(si int, a sheet.Addr) string {
	c := d.WB.Sheets[si].Cell(a)
	switch {
	case c == nil:
		return ""
	case c.Formula != "" && c.Value.Kind == sheet.Empty:
		// Just typed: Excel keeps the result only.
		return d.E.Eval(si, a, c.Formula).String()
	case c.Value.Kind == sheet.Text:
		return c.Value.Str
	}
	return d.Display(si, a).Text
}

// columnNames are the names the columns of a table should have: the texts
// of the header, made unique. Of two equal ones the column that had the
// name keeps it.
func (d *Doc) columnNames(si int, t *sheet.Table) []string {
	names := make([]string, len(t.Columns))
	taken := map[string]bool{} // by a column, or in a header cell
	owner := map[string]int{}
	for i, col := range t.Columns {
		names[i] = col.Name
		if t.Header {
			names[i] = d.headerText(si, sheet.Addr{Row: t.Ref.From.Row, Col: t.Ref.From.Col + i})
		}
		key := strings.ToLower(names[i])
		if _, ok := owner[key]; !ok || strings.EqualFold(col.Name, names[i]) {
			owner[key] = i
		}
		taken[key] = true
	}
	for i, name := range names {
		if name != "" && owner[strings.ToLower(name)] == i {
			continue
		}
		base, n := name, 2
		if base == "" {
			base, n = "Column", 1
		}
		for ; ; n++ {
			if name = base + itoa(n); !taken[strings.ToLower(name)] {
				break
			}
		}
		taken[strings.ToLower(name)] = true
		names[i] = name
	}
	return names
}

// tableName is a free name for a copy of a table: Sales gives Sales2.
func (d *Doc) tableName(base string) string {
	for n := 2; ; n++ {
		name := base + itoa(n)
		if _, t := d.WB.Table(name); t != nil {
			continue
		}
		if _, ok := sheet.ParseAddr(name); ok {
			continue
		}
		taken := false
		for k := range d.WB.Names {
			taken = taken || strings.EqualFold(k, name)
		}
		if !taken {
			return name
		}
	}
}

// moveTables moves the tables that are wholly in from along with their
// cells. It returns false, and moves nothing, when one would land on
// another table.
func (d *Doc) moveTables(src, dst *sheet.Sheet, from sheet.Range, dr, dc int) bool {
	inside := func(t *sheet.Table) bool { return from.Contains(t.Ref.From) && from.Contains(t.Ref.To) }
	moved := func(r sheet.Range) sheet.Range {
		r.From.Row, r.To.Row = r.From.Row+dr, r.To.Row+dr
		r.From.Col, r.To.Col = r.From.Col+dc, r.To.Col+dc
		return r
	}
	var move, stay []*sheet.Table
	for _, t := range src.Tables {
		if inside(t) {
			move = append(move, t)
		} else {
			stay = append(stay, t)
		}
	}
	others := stay
	if src != dst {
		others = dst.Tables
	}
	for _, t := range move {
		for _, o := range others {
			if moved(t.Ref).Overlaps(o.Ref) {
				return false
			}
		}
	}
	src.Tables = stay
	for _, t := range move {
		t.Ref = moved(t.Ref)
		dst.Tables = append(dst.Tables, t)
	}
	return true
}

// unchanged tells whether changes leave every cell as it was.
func (d *Doc) unchanged(changes []change) bool {
	type key struct {
		sheet int
		at    sheet.Addr
	}
	seen := map[key]bool{}
	for _, c := range changes {
		k := key{c.sheet, c.at}
		if seen[k] {
			continue
		}
		seen[k] = true
		now := d.WB.Sheets[c.sheet].Cell(c.at)
		if (now == nil) != (c.old == nil) || now != nil && *now != *c.old && !sameFormula(now, c.old) {
			return false
		}
	}
	return true
}
