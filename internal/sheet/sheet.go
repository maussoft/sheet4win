package sheet

import (
	"sort"
	"strconv"
	"strings"
)

// Limits of a sheet, those of Excel.
const (
	MaxRows = 1048576
	MaxCols = 16384
)

// Addr is a cell address, zero-based: A1 is {0, 0}.
type Addr struct{ Row, Col int }

// Range is a rectangle of cells, inclusive.
type Range struct{ From, To Addr }

// Rows is the number of rows of r; Cols the number of columns.
func (r Range) Rows() int { return r.To.Row - r.From.Row + 1 }
func (r Range) Cols() int { return r.To.Col - r.From.Col + 1 }

// Contains tells whether a is in r.
func (r Range) Contains(a Addr) bool {
	return a.Row >= r.From.Row && a.Row <= r.To.Row && a.Col >= r.From.Col && a.Col <= r.To.Col
}

// Norm returns r with From top left and To bottom right.
func (r Range) Norm() Range {
	if r.From.Row > r.To.Row {
		r.From.Row, r.To.Row = r.To.Row, r.From.Row
	}
	if r.From.Col > r.To.Col {
		r.From.Col, r.To.Col = r.To.Col, r.From.Col
	}
	return r
}

// String is A1 or A1:B2.
func (r Range) String() string {
	if r.From == r.To {
		return r.From.String()
	}
	return r.From.String() + ":" + r.To.String()
}

// ColName is the letters of a zero-based column: 0 is A, 26 is AA.
func ColName(c int) string {
	var b []byte
	for c++; c > 0; c = (c - 1) / 26 {
		b = append(b, byte('A'+(c-1)%26))
	}
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

// ColIndex reads column letters (any case); it returns -1 when they are
// not a column of a sheet.
func ColIndex(s string) int {
	if s == "" || len(s) > 3 {
		return -1
	}
	c := 0
	for i := 0; i < len(s); i++ {
		ch := s[i] | 0x20
		if ch < 'a' || ch > 'z' {
			return -1
		}
		c = c*26 + int(ch-'a') + 1
	}
	if c > MaxCols {
		return -1
	}
	return c - 1
}

// String is the A1 name of a.
func (a Addr) String() string { return ColName(a.Col) + strconv.Itoa(a.Row+1) }

// ParseAddr reads A1 (also with $ signs, any case).
func ParseAddr(s string) (Addr, bool) {
	s = strings.TrimPrefix(s, "$")
	if j := strings.IndexByte(s, '$'); j > 0 {
		s = s[:j] + s[j+1:] // the $ before the row
	}
	i := 0
	for i < len(s) && (s[i]|0x20 >= 'a' && s[i]|0x20 <= 'z') {
		i++
	}
	if i == 0 || i == len(s) {
		return Addr{}, false
	}
	col := ColIndex(s[:i])
	row, err := strconv.Atoi(s[i:])
	if col < 0 || err != nil || row < 1 || row > MaxRows || s[i] == '+' || s[i] == '-' {
		return Addr{}, false
	}
	return Addr{Row: row - 1, Col: col}, true
}

// ParseRange reads A1:B2 or A1.
func ParseRange(s string) (Range, bool) {
	from, to, found := strings.Cut(s, ":")
	a, ok := ParseAddr(from)
	if !ok {
		return Range{}, false
	}
	if !found {
		return Range{a, a}, true
	}
	b, ok := ParseAddr(to)
	if !ok {
		return Range{}, false
	}
	return Range{a, b}.Norm(), true
}

// Cell is a cell of a sheet.
type Cell struct {
	// Value is the constant, or the last computed result of the formula.
	Value Value
	// Formula is the formula without the leading "=", in the syntax of
	// Excel with English function names; empty for a constant.
	Formula string
	// Style is an index in Workbook.Styles; 0 is the default style.
	Style int
	// Array tells how a formula with more than one value is shown; Rows and
	// Cols are the size of a Fixed one.
	Array      ArrayKind
	Rows, Cols int
	// Spill is the whole result of an array formula that has more than one
	// value; Value is its first.
	Spill *Spill
}

// Sheet is a table of cells.
type Sheet struct {
	Name  string
	cells map[Addr]*Cell

	// Column widths and row heights in points; missing ones are the default.
	ColWidths  map[int]float64
	RowHeights map[int]float64
	// Hidden columns and rows.
	HiddenCols map[int]bool
	HiddenRows map[int]bool

	Merges []Range
	Tables []*Table
	// Frozen rows at the top and columns at the left.
	FrozenRows, FrozenCols int
	State                  int  // Visible, Hidden or VeryHidden
	NoGrid                 bool // no grid lines
	Keep                   Keep

	spills    []Range         // of array formulas, see SetSpills
	spillCols map[int][]Range // the same by column, sorted
}

// Default sizes, in points: Excel's 8.43 characters of Calibri 11, and 15pt
// rows.
const (
	DefaultColWidth  = 48.0
	DefaultRowHeight = 15.0
)

// NewSheet makes an empty sheet.
func NewSheet(name string) *Sheet {
	return &Sheet{Name: name, cells: map[Addr]*Cell{}, ColWidths: map[int]float64{}, RowHeights: map[int]float64{},
		HiddenCols: map[int]bool{}, HiddenRows: map[int]bool{}}
}

// Cell returns the cell at a, or nil.
func (s *Sheet) Cell(a Addr) *Cell { return s.cells[a] }

// Value returns the value at a, also when an array formula spills it there;
// empty when there is none.
func (s *Sheet) Value(a Addr) Value {
	if c := s.cells[a]; c.filled() {
		return c.Value
	}
	v, _ := s.spilled(a)
	return v
}

// Set puts a cell at a; a nil cell, or one without a value, formula or
// style, removes it.
func (s *Sheet) Set(a Addr, c *Cell) {
	if c == nil || c.Value.Kind == Empty && c.Formula == "" && c.Style == 0 {
		delete(s.cells, a)
		return
	}
	s.cells[a] = c
}

// SetValue sets a constant, keeping the style of the cell.
func (s *Sheet) SetValue(a Addr, v Value) {
	c := &Cell{Value: v}
	if old := s.cells[a]; old != nil {
		c.Style = old.Style
	}
	s.Set(a, c)
}

// SetFormula sets a formula (without "="), keeping the style of the cell.
// The value is left empty until the workbook is recalculated.
func (s *Sheet) SetFormula(a Addr, f string) {
	c := &Cell{Formula: f}
	if old := s.cells[a]; old != nil {
		c.Style = old.Style
		c.Value = old.Value
	}
	s.Set(a, c)
}

// Len is the number of cells.
func (s *Sheet) Len() int { return len(s.cells) }

// Each calls f for every cell, in no order.
func (s *Sheet) Each(f func(Addr, *Cell)) {
	for a, c := range s.cells {
		f(a, c)
	}
}

// Addrs returns the addresses of all cells, row by row.
func (s *Sheet) Addrs() []Addr {
	list := make([]Addr, 0, len(s.cells))
	for a := range s.cells {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Row != list[j].Row {
			return list[i].Row < list[j].Row
		}
		return list[i].Col < list[j].Col
	})
	return list
}

// Used returns the number of rows and columns up to the last cell with
// content (a value or a formula); styled empty cells do not count.
func (s *Sheet) Used() (rows, cols int) {
	for a, c := range s.cells {
		if c.Value.Kind == Empty && c.Formula == "" {
			continue
		}
		rows = max(rows, a.Row+1)
		cols = max(cols, a.Col+1)
	}
	for _, r := range s.spills {
		rows, cols = max(rows, r.To.Row+1), max(cols, r.To.Col+1)
	}
	return
}

// Extent is like Used, but also counts styled cells and merges.
func (s *Sheet) Extent() (rows, cols int) {
	for a := range s.cells {
		rows = max(rows, a.Row+1)
		cols = max(cols, a.Col+1)
	}
	for _, r := range s.spills {
		rows, cols = max(rows, r.To.Row+1), max(cols, r.To.Col+1)
	}
	for _, m := range s.Merges {
		rows = max(rows, m.To.Row+1)
		cols = max(cols, m.To.Col+1)
	}
	return
}

// ColWidth is the width of a column in points.
func (s *Sheet) ColWidth(c int) float64 {
	if w, ok := s.ColWidths[c]; ok {
		return w
	}
	return DefaultColWidth
}

// RowHeight is the height of a row in points.
func (s *Sheet) RowHeight(r int) float64 {
	if h, ok := s.RowHeights[r]; ok {
		return h
	}
	return DefaultRowHeight
}

// MergeAt returns the merged range that contains a.
func (s *Sheet) MergeAt(a Addr) (Range, bool) {
	for _, m := range s.Merges {
		if m.Contains(a) {
			return m, true
		}
	}
	return Range{}, false
}

// Clone makes a deep copy of the sheet.
func (s *Sheet) Clone() *Sheet {
	n := NewSheet(s.Name)
	for a, c := range s.cells {
		cc := *c
		n.cells[a] = &cc
	}
	for k, v := range s.ColWidths {
		n.ColWidths[k] = v
	}
	for k, v := range s.RowHeights {
		n.RowHeights[k] = v
	}
	for k, v := range s.HiddenCols {
		n.HiddenCols[k] = v
	}
	for k, v := range s.HiddenRows {
		n.HiddenRows[k] = v
	}
	n.Merges = append([]Range(nil), s.Merges...)
	for _, t := range s.Tables {
		n.Tables = append(n.Tables, t.Clone())
	}
	n.FrozenRows, n.FrozenCols = s.FrozenRows, s.FrozenCols
	n.State, n.NoGrid, n.Keep = s.State, s.NoGrid, s.Keep.Clone()
	n.SetSpills(s.spills)
	return n
}

// Workbook is a spreadsheet document: sheets and the styles they use.
type Workbook struct {
	Sheets []*Sheet
	Styles []Style // Styles[0] is the default style
	// Date1904 is the date system of old Mac Excel files: serial 0 is
	// 1904-01-01 instead of 1899-12-30.
	Date1904 bool
	// Names are the defined names: a name and its formula (without "="),
	// such as "Sheet1!$A$1:$B$4".
	Names map[string]string
	Keep  KeepBook

	styleIndex map[Style]int
}

// New makes a workbook with one empty sheet.
func New() *Workbook {
	wb := &Workbook{Styles: []Style{{}}, Names: map[string]string{}}
	wb.Sheets = []*Sheet{NewSheet("Sheet1")}
	return wb
}

// NewEmpty makes a workbook without sheets, for readers.
func NewEmpty() *Workbook {
	return &Workbook{Styles: []Style{{}}, Names: map[string]string{}}
}

// Sheet finds a sheet by name, case-insensitively as Excel does.
func (wb *Workbook) Sheet(name string) *Sheet {
	for _, s := range wb.Sheets {
		if strings.EqualFold(s.Name, name) {
			return s
		}
	}
	return nil
}

// SheetIndex is the index of a sheet by name, or -1.
func (wb *Workbook) SheetIndex(name string) int {
	for i, s := range wb.Sheets {
		if strings.EqualFold(s.Name, name) {
			return i
		}
	}
	return -1
}

// AddSheet adds an empty sheet with a free name like "Sheet2".
func (wb *Workbook) AddSheet() *Sheet {
	s := NewSheet(wb.FreeName("Sheet"))
	wb.Sheets = append(wb.Sheets, s)
	return s
}

// FreeName returns base followed by the lowest number that no sheet uses.
func (wb *Workbook) FreeName(base string) string {
	for i := 1; ; i++ {
		name := base + strconv.Itoa(i)
		if wb.Sheet(name) == nil {
			return name
		}
	}
}

// StyleID returns the index of a style, adding it when it is new.
func (wb *Workbook) StyleID(st Style) int {
	if wb.styleIndex == nil || len(wb.styleIndex) != len(wb.Styles) {
		wb.styleIndex = make(map[Style]int, len(wb.Styles))
		for i := len(wb.Styles) - 1; i >= 0; i-- {
			wb.styleIndex[wb.Styles[i]] = i
		}
	}
	if len(wb.Styles) == 0 {
		wb.Styles = []Style{{}}
		wb.styleIndex = map[Style]int{{}: 0}
	}
	if i, ok := wb.styleIndex[st]; ok {
		return i
	}
	wb.Styles = append(wb.Styles, st)
	wb.styleIndex[st] = len(wb.Styles) - 1
	return len(wb.Styles) - 1
}

// Style returns a style by index; out of range is the default.
func (wb *Workbook) Style(i int) Style {
	if i <= 0 || i >= len(wb.Styles) {
		if len(wb.Styles) > 0 {
			return wb.Styles[0]
		}
		return Style{}
	}
	return wb.Styles[i]
}

// CellStyle is the style of the cell at a in s.
func (wb *Workbook) CellStyle(s *Sheet, a Addr) Style {
	if c := s.Cell(a); c != nil {
		return wb.Style(c.Style)
	}
	return wb.Style(0)
}

// Clone makes a deep copy.
func (wb *Workbook) Clone() *Workbook {
	n := &Workbook{Styles: append([]Style(nil), wb.Styles...), Date1904: wb.Date1904, Names: map[string]string{}, Keep: wb.Keep.Clone()}
	for k, v := range wb.Names {
		n.Names[k] = v
	}
	for _, s := range wb.Sheets {
		n.Sheets = append(n.Sheets, s.Clone())
	}
	return n
}

// ValidSheetName tells whether Excel accepts a sheet name: 1 to 31
// characters, none of : \ / ? * [ ], not starting or ending with '.
func ValidSheetName(name string) bool {
	if name == "" || len([]rune(name)) > 31 || strings.ContainsAny(name, `:\/?*[]`) {
		return false
	}
	return name[0] != '\'' && name[len(name)-1] != '\''
}
