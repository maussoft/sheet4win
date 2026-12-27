package sheet

import (
	"slices"
	"strings"
)

// Table is a table of a sheet (Insert > Table in Excel): a range with
// named columns, that formulas refer to as Name[Column].
type Table struct {
	Name string
	// Ref is the whole table, with the header and totals rows.
	Ref Range
	// Header and Totals tell whether it has a header row and a totals row.
	Header, Totals bool
	// Filter tells whether the header has filter buttons.
	Filter  bool
	Columns []TableColumn
	Style   TableStyle
}

// TableColumn is a column of a table. With a header row its name is the
// text of its header cell.
type TableColumn struct {
	Name string
	// Formula is what Excel fills new rows with, if any.
	Formula string
	// The totals row: a label, or a function such as "sum".
	TotalsLabel, TotalsFunc string
	// Filter holds the criteria of the filter on this column, the XML of
	// the file; empty for none. The rows it hides are hidden rows.
	Filter string
}

// TableStyle is the look of a table in Excel; it is kept, not drawn.
type TableStyle struct {
	Name                                      string
	FirstCol, LastCol, RowStripes, ColStripes bool
}

// Data is the range between the header and the totals row; false when
// there are no rows.
func (t *Table) Data() (Range, bool) {
	r := t.Ref
	if t.Header {
		r.From.Row++
	}
	if t.Totals {
		r.To.Row--
	}
	return r, r.From.Row <= r.To.Row
}

// Filtered tells whether a filter is on: its hidden rows do not count in
// SUBTOTAL.
func (t *Table) Filtered() bool {
	return slices.ContainsFunc(t.Columns, func(c TableColumn) bool { return c.Filter != "" })
}

// Column is the index of a column by name, case-insensitively, or -1.
func (t *Table) Column(name string) int {
	for i := range t.Columns {
		if strings.EqualFold(t.Columns[i].Name, name) {
			return i
		}
	}
	// Spaces at the ends do not matter in Name[ Column ].
	for i := range t.Columns {
		if strings.EqualFold(strings.TrimSpace(t.Columns[i].Name), strings.TrimSpace(name)) {
			return i
		}
	}
	return -1
}

// Clone makes a deep copy.
func (t *Table) Clone() *Table {
	n := *t
	n.Columns = slices.Clone(t.Columns)
	return &n
}

// Equal tells whether two tables are the same.
func (t *Table) Equal(o *Table) bool {
	return t.Name == o.Name && t.Ref == o.Ref && t.Header == o.Header && t.Totals == o.Totals &&
		t.Filter == o.Filter && t.Style == o.Style && slices.Equal(t.Columns, o.Columns)
}

// TableAt returns the table that contains a, or nil.
func (s *Sheet) TableAt(a Addr) *Table {
	for _, t := range s.Tables {
		if t.Ref.Contains(a) {
			return t
		}
	}
	return nil
}

// Table finds a table by name, case-insensitively, and its sheet; nil
// when there is none. Table names are unique in a workbook.
func (wb *Workbook) Table(name string) (*Sheet, *Table) {
	for _, s := range wb.Sheets {
		for _, t := range s.Tables {
			if strings.EqualFold(t.Name, name) {
				return s, t
			}
		}
	}
	return nil, nil
}

// Overlaps tells whether two ranges have cells in common.
func (r Range) Overlaps(o Range) bool {
	return r.From.Row <= o.To.Row && o.From.Row <= r.To.Row && r.From.Col <= o.To.Col && o.From.Col <= r.To.Col
}
