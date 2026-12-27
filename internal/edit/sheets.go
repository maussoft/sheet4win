package edit

import (
	"errors"
	"sort"
	"strings"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// AddSheet adds an empty sheet after sheet at and returns its index.
func (d *Doc) AddSheet(at int) int {
	d.begin("Insert sheet", true)
	s := sheet.NewSheet(d.WB.FreeName("Sheet"))
	at = min(max(at+1, 0), len(d.WB.Sheets))
	d.WB.Sheets = append(d.WB.Sheets[:at], append([]*sheet.Sheet{s}, d.WB.Sheets[at:]...)...)
	d.commit()
	return at
}

// DuplicateSheet copies sheet i after it and returns the copy's index.
func (d *Doc) DuplicateSheet(i int) int {
	s := d.Sheet(i)
	if s == nil {
		return -1
	}
	d.begin("Duplicate sheet", true)
	c := s.Clone()
	base := s.Name
	if j := strings.LastIndex(base, " ("); j > 0 && strings.HasSuffix(base, ")") {
		base = base[:j]
	}
	for n := 2; ; n++ {
		name := base + " (" + itoa(n) + ")"
		if len([]rune(name)) > 31 {
			name = string([]rune(base)[:31-len(itoa(n))-3]) + " (" + itoa(n) + ")"
		}
		if d.WB.Sheet(name) == nil {
			c.Name = name
			break
		}
	}
	// Unqualified references stay on the copy; qualified ones to the
	// sheet itself point to the copy too, as in Excel.
	c.Each(func(_ sheet.Addr, cell *sheet.Cell) {
		if cell.Formula != "" {
			cell.Formula = formula.RenameSheet(cell.Formula, s.Name, c.Name)
		}
	})
	d.copyKept(c)
	// The copies of its tables get names of their own, which the formulas
	// on the copy use.
	tables := c.Tables
	c.Tables = nil
	d.WB.Sheets = append(d.WB.Sheets[:i+1], append([]*sheet.Sheet{c}, d.WB.Sheets[i+1:]...)...)
	names := map[string]string{}
	for _, t := range tables {
		old := t.Name
		t.Name = d.tableName(old)
		names[strings.ToLower(old)] = t.Name
		c.Tables = append(c.Tables, t)
		for j := range t.Columns {
			t.Columns[j].Formula = formula.RenameSheet(t.Columns[j].Formula, s.Name, c.Name)
		}
	}
	old := s.Name
	d.onlyKept(c, func(src string) string {
		return formula.RenameTables(formula.RenameSheet(src, old, c.Name), names)
	})
	if len(names) > 0 {
		c.Each(func(_ sheet.Addr, cell *sheet.Cell) {
			if cell.Formula != "" {
				cell.Formula = formula.RenameTables(cell.Formula, names)
			}
		})
		for _, t := range c.Tables {
			for j := range t.Columns {
				t.Columns[j].Formula = formula.RenameTables(t.Columns[j].Formula, names)
			}
		}
	}
	d.commit()
	return i + 1
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// Errors of the sheet operations.
var (
	ErrSheetName = errors.New("a sheet name has 1 to 31 characters, none of : \\ / ? * [ ], and does not start or end with an apostrophe")
	ErrSheetUsed = errors.New("there is already a sheet with this name")
	ErrLastSheet = errors.New("a workbook must have at least one visible sheet")
)

// RenameSheet renames sheet i; formulas and names that refer to it follow.
func (d *Doc) RenameSheet(i int, name string) error {
	s := d.Sheet(i)
	if s == nil {
		return ErrSheet
	}
	if !sheet.ValidSheetName(name) {
		return ErrSheetName
	}
	if j := d.WB.SheetIndex(name); j >= 0 && j != i {
		return ErrSheetUsed
	}
	if name == s.Name {
		return nil
	}
	d.begin("Rename sheet", true)
	old := s.Name
	d.eachFormula(func(_, src string) string { return formula.RenameSheet(src, old, name) })
	// Sheet-local names are stored as "Sheet!Name".
	for k, v := range d.WB.Names {
		if sh, n, ok := strings.Cut(k, "!"); ok && strings.EqualFold(sh, old) {
			delete(d.WB.Names, k)
			d.WB.Names[name+"!"+n] = v
		}
	}
	s.Name = name
	d.commit()
	return nil
}

// DeleteSheet deletes sheet i; references to it become #REF!.
func (d *Doc) DeleteSheet(i int) error {
	s := d.Sheet(i)
	if s == nil {
		return ErrSheet
	}
	if s.State == sheet.Visible && d.visible() == 1 {
		return ErrLastSheet
	}
	d.begin("Delete sheet", true)
	var names []string
	for _, x := range d.WB.Sheets {
		names = append(names, x.Name)
	}
	d.WB.Sheets = append(d.WB.Sheets[:i], d.WB.Sheets[i+1:]...)
	for k := range d.WB.Names {
		if sh, _, ok := strings.Cut(k, "!"); ok && strings.EqualFold(sh, s.Name) {
			delete(d.WB.Names, k)
		}
	}
	d.eachFormula(func(_, src string) string {
		src = formula.DeleteSheet(src, s.Name, names)
		for _, t := range s.Tables {
			src = formula.DeleteTable(src, t.Name)
		}
		return src
	})
	d.commit()
	return nil
}

// visible counts the sheets that are not hidden.
func (d *Doc) visible() int {
	n := 0
	for _, s := range d.WB.Sheets {
		if s.State == sheet.Visible {
			n++
		}
	}
	return n
}

// HideSheet hides sheet i, or shows it again. One sheet must stay visible.
func (d *Doc) HideSheet(i int, hide bool) error {
	s := d.Sheet(i)
	if s == nil {
		return ErrSheet
	}
	if hide == (s.State != sheet.Visible) {
		return nil
	}
	if hide && d.visible() == 1 {
		return ErrLastSheet
	}
	d.begin(map[bool]string{true: "Hide sheet", false: "Unhide sheet"}[hide], true)
	s.State = sheet.Visible
	if hide {
		s.State = sheet.Hidden
	}
	d.commit()
	return nil
}

// MoveSheet moves sheet i to position j.
func (d *Doc) MoveSheet(i, j int) {
	n := len(d.WB.Sheets)
	if i < 0 || i >= n || j < 0 || j >= n || i == j {
		return
	}
	d.begin("Move sheet", true)
	s := d.WB.Sheets[i]
	list := append(d.WB.Sheets[:i:i], d.WB.Sheets[i+1:]...)
	list = append(list[:j:j], append([]*sheet.Sheet{s}, list[j:]...)...)
	d.WB.Sheets = list
	d.commit()
}

// SortKey is a column to sort on, by its index in the sheet.
type SortKey struct {
	Col        int
	Descending bool
}

// Sort sorts the rows of a range on keys; with header the first row
// stays. Empty cells come last in either direction, as in Excel; then
// numbers, text (case-insensitive), booleans and errors. Equal rows keep
// their order. Formulas are moved as when copied.
func (d *Doc) Sort(si int, r sheet.Range, keys []SortKey, header bool) {
	if d.Sheet(si) == nil || len(keys) == 0 {
		return
	}
	r = d.clip(si, r)
	if header {
		r.From.Row++
	}
	if r.Rows() < 2 {
		return
	}
	s := d.WB.Sheets[si]
	type row struct {
		from  int
		cells []*sheet.Cell
	}
	rows := make([]row, r.Rows())
	for i := range rows {
		rows[i].from = r.From.Row + i
		rows[i].cells = make([]*sheet.Cell, r.Cols())
		for j := range rows[i].cells {
			rows[i].cells[j] = copyCell(s.Cell(sheet.Addr{Row: r.From.Row + i, Col: r.From.Col + j}))
		}
	}
	value := func(rw row, col int) sheet.Value {
		if col < r.From.Col || col > r.To.Col {
			return sheet.Value{}
		}
		return s.Value(sheet.Addr{Row: rw.from, Col: col})
	}
	sort.SliceStable(rows, func(a, b int) bool {
		for _, k := range keys {
			va, vb := value(rows[a], k.Col), value(rows[b], k.Col)
			ea, eb := va.Kind == sheet.Empty, vb.Kind == sheet.Empty
			if ea || eb {
				if ea != eb {
					return eb // empty last, in both directions
				}
				continue
			}
			c := compareValues(va, vb)
			if c == 0 {
				continue
			}
			if k.Descending {
				return c > 0
			}
			return c < 0
		}
		return false
	})
	d.begin("Sort", false)
	for i, rw := range rows {
		to := r.From.Row + i
		for j, c := range rw.cells {
			if c != nil && c.Formula != "" {
				c.Formula = formula.Shift(c.Formula, to-rw.from, 0)
			}
			d.set(si, sheet.Addr{Row: to, Col: r.From.Col + j}, c)
		}
	}
	d.commit()
}

// kindOrder is the order of kinds in an ascending sort.
func kindOrder(k sheet.Kind) int {
	switch k {
	case sheet.Number:
		return 0
	case sheet.Text:
		return 1
	case sheet.Bool:
		return 2
	case sheet.Error:
		return 3
	}
	return 4
}

func compareValues(a, b sheet.Value) int {
	if ka, kb := kindOrder(a.Kind), kindOrder(b.Kind); ka != kb {
		return ka - kb
	}
	switch a.Kind {
	case sheet.Number, sheet.Bool:
		switch {
		case a.Num < b.Num:
			return -1
		case a.Num > b.Num:
			return 1
		}
		return 0
	}
	x, y := strings.ToLower(a.Str), strings.ToLower(b.Str)
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// FindOptions tune Find.
type FindOptions struct {
	MatchCase bool
	WholeCell bool
	Formulas  bool // look in formulas rather than the values as shown
	Back      bool // search backwards
}

// Find looks for text from the cell after start, row by row, wrapping at
// the end of the sheet. It returns the cell found.
func (d *Doc) Find(si int, start sheet.Addr, text string, o FindOptions) (sheet.Addr, bool) {
	s := d.Sheet(si)
	if s == nil || text == "" {
		return sheet.Addr{}, false
	}
	addrs := s.ShownAddrs()
	if len(addrs) == 0 {
		return sheet.Addr{}, false
	}
	before := func(a, b sheet.Addr) bool { return a.Row < b.Row || a.Row == b.Row && a.Col < b.Col }
	// The first cell after start.
	first := sort.Search(len(addrs), func(i int) bool { return before(start, addrs[i]) })
	if o.Back {
		first = sort.Search(len(addrs), func(i int) bool { return !before(addrs[i], start) }) - 1
	}
	for k := range addrs {
		var i int
		if o.Back {
			i = ((first-k)%len(addrs) + len(addrs)) % len(addrs)
		} else {
			i = (first + k) % len(addrs)
		}
		a := addrs[i]
		if d.matches(si, a, text, o) {
			return a, true
		}
	}
	return sheet.Addr{}, false
}

func (d *Doc) haystack(si int, a sheet.Addr, o FindOptions) string {
	c := d.WB.Sheets[si].Shown(a)
	if c == nil {
		return ""
	}
	if o.Formulas && c.Formula != "" {
		return d.formulaText(c)
	}
	return d.Display(si, a).Text
}

func (d *Doc) matches(si int, a sheet.Addr, text string, o FindOptions) bool {
	h := d.haystack(si, a, o)
	if h == "" {
		return false
	}
	if !o.MatchCase {
		h, text = strings.ToLower(h), strings.ToLower(text)
	}
	if o.WholeCell {
		return h == text
	}
	return strings.Contains(h, text)
}

// Replace replaces text in a cell's input (the formula or the value as
// typed) and returns whether the cell changed.
func (d *Doc) Replace(si int, a sheet.Addr, text, with string, o FindOptions) bool {
	o.Formulas = true
	if s := d.Sheet(si); s == nil || s.IsSpilled(a) || !d.matches(si, a, text, o) {
		return false
	}
	in := d.EditText(si, a)
	out := replaceText(in, text, with, o)
	if out == in {
		return false
	}
	if err := d.Input(si, a, out); err != nil {
		return false
	}
	return true
}

// ReplaceAll replaces in every cell of a sheet, as one step, and returns
// the number of cells changed.
func (d *Doc) ReplaceAll(si int, text, with string, o FindOptions) int {
	s := d.Sheet(si)
	if s == nil || text == "" {
		return 0
	}
	o.Formulas = true
	n := 0
	d.begin("Replace all", false)
	for _, a := range s.Addrs() {
		if s.IsSpilled(a) || !d.matches(si, a, text, o) {
			continue
		}
		in := d.EditText(si, a)
		out := replaceText(in, text, with, o)
		if out == in {
			continue
		}
		p, err := d.parseAt(si, a, out)
		if err != nil {
			continue
		}
		d.put(si, a, p, 0, 0)
		n++
	}
	d.commit()
	return n
}

func replaceText(in, text, with string, o FindOptions) string {
	if o.WholeCell {
		if o.MatchCase && in == text || !o.MatchCase && strings.EqualFold(in, text) {
			return with
		}
		return in
	}
	if o.MatchCase {
		return strings.ReplaceAll(in, text, with)
	}
	var b strings.Builder
	lower, ltext := strings.ToLower(in), strings.ToLower(text)
	i := 0
	for {
		j := strings.Index(lower[i:], ltext)
		if j < 0 || len(lower) != len(in) {
			if j >= 0 { // case folding changed the length: fall back
				return strings.ReplaceAll(in, text, with)
			}
			break
		}
		b.WriteString(in[i : i+j])
		b.WriteString(with)
		i += j + len(text)
	}
	b.WriteString(in[i:])
	return b.String()
}
