package edit

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

func at(s string) sheet.Addr {
	a, ok := sheet.ParseAddr(s)
	if !ok {
		panic("bad address " + s)
	}
	return a
}

func rng(s string) sheet.Range {
	if a, b, ok := strings.Cut(s, ":"); ok && sheet.ColIndex(a) >= 0 && sheet.ColIndex(b) >= 0 {
		s = a + "1:" + b + "1048576" // whole columns
	}
	r, ok := sheet.ParseRange(s)
	if !ok {
		panic("bad range " + s)
	}
	return r
}

// newDoc makes a document with the cells given as "A1=text" pairs.
func newDoc(t *testing.T, cells ...string) *Doc {
	t.Helper()
	d := New(sheet.New())
	for _, c := range cells {
		k, v, _ := strings.Cut(c, "=")
		if err := d.Input(0, at(k), v); err != nil {
			t.Fatalf("Input %s: %v", c, err)
		}
	}
	return d
}

// show is a cell as shown, with "=formula" appended for formulas.
func show(d *Doc, si int, a string) string {
	c := d.WB.Sheets[si].Cell(at(a))
	if c == nil {
		return ""
	}
	s := d.Display(si, at(a)).Text
	if c.Formula != "" {
		s += " =" + c.Formula
	}
	return s
}

func expect(t *testing.T, d *Doc, si int, want map[string]string) {
	t.Helper()
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if got := show(d, si, k); got != want[k] {
			t.Errorf("%s = %q, want %q", k, got, want[k])
		}
	}
}

func TestInput(t *testing.T) {
	d := newDoc(t)
	tests := []struct {
		in, shown, edit string
		kind            sheet.Kind
	}{
		{"42", "42", "42", sheet.Number},
		{"-3.5", "-3.5", "-3.5", sheet.Number},
		{"1,234.5", "1,234.50", "1234.5", sheet.Number},
		{"12%", "12%", "12%", sheet.Number},
		{"12.5%", "12.50%", "12.5%", sheet.Number},
		{"$5", "$5 ", "5", sheet.Number},
		{"2024-01-15", "2024-01-15", "2024-01-15", sheet.Number},
		{"1/15/2024", "1/15/2024", "2024-01-15", sheet.Number},
		{"13:45", "13:45", "13:45:00", sheet.Number},
		{"2024-01-15 13:45", "2024-01-15 13:45", "2024-01-15 13:45:00", sheet.Number},
		{"TRUE", "TRUE", "TRUE", sheet.Bool},
		{"#N/A", "#N/A", "#N/A", sheet.Error},
		{"hello", "hello", "hello", sheet.Text},
		{"'42", "42", "'42", sheet.Text},
		{"'=1+1", "=1+1", "'=1+1", sheet.Text},
		{"'hello", "hello", "hello", sheet.Text},
		{"''x", "'x", "''x", sheet.Text},
		{"=", "=", "=", sheet.Text},
		{"007", "7", "7", sheet.Number},
		{"1 1/2", "1 1/2", "1.5", sheet.Number},
		{"1e3", "1.00E+03", "1000", sheet.Number},
	}
	for i, tt := range tests {
		a := sheet.Addr{Row: i}
		if err := d.Input(0, a, tt.in); err != nil {
			t.Fatalf("Input(%q): %v", tt.in, err)
		}
		c := d.WB.Sheets[0].Cell(a)
		if c == nil || c.Value.Kind != tt.kind {
			t.Errorf("Input(%q) gives %+v, want kind %v", tt.in, c, tt.kind)
			continue
		}
		if got := d.Display(0, a).Text; got != tt.shown {
			t.Errorf("Input(%q) shows %q, want %q", tt.in, got, tt.shown)
		}
		if got := d.EditText(0, a); got != tt.edit {
			t.Errorf("Input(%q) edits as %q, want %q", tt.in, got, tt.edit)
		}
		// What EditText gives types back to the same value.
		b := sheet.Addr{Row: i, Col: 5}
		d.Input(0, b, d.EditText(0, a))
		if v, w := d.WB.Sheets[0].Value(a), d.WB.Sheets[0].Value(b); !v.Equal(w) && !(v.Kind == sheet.Number && w.Kind == sheet.Number && abs(v.Num-w.Num) < 1e-9) {
			t.Errorf("Input(%q): edit text %q reads back as %v, was %v", tt.in, d.EditText(0, a), w, v)
		}
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func TestInputFormulas(t *testing.T) {
	d := newDoc(t, "A1=2", "A2=3", "A3==sum(a1:a2)")
	expect(t, d, 0, map[string]string{"A3": "5 =SUM(A1:A2)"})
	// "==a3*2" is not a valid formula: Input fails and the cell stays empty.
	d2 := newDoc(t)
	if err := d2.Input(0, at("A1"), "=1+"); err == nil {
		t.Error("bad formula accepted")
	} else if _, ok := err.(*FormulaError); !ok {
		t.Errorf("error %T", err)
	}
	if d2.WB.Sheets[0].Cell(at("A1")) != nil || d2.CanUndo() {
		t.Error("a bad formula changed the sheet")
	}
	// Changing a value recalculates.
	d3 := newDoc(t, "A1=2", "B1==A1*10")
	d3.Input(0, at("A1"), "7")
	expect(t, d3, 0, map[string]string{"B1": "70 =A1*10"})
	// Formulas keep the cell's style.
	d3.Format(0, rng("C1"), "Bold", func(s *sheet.Style) { s.Bold = true })
	d3.Input(0, at("C1"), "=1+1")
	if !d3.WB.CellStyle(d3.WB.Sheets[0], at("C1")).Bold {
		t.Error("style lost")
	}
	// Clearing with empty text keeps the style.
	d3.Input(0, at("C1"), "")
	if c := d3.WB.Sheets[0].Cell(at("C1")); c == nil || c.Formula != "" || c.Value.Kind != sheet.Empty {
		t.Errorf("cleared cell = %+v", c)
	}
}

func TestInputFormats(t *testing.T) {
	d := newDoc(t)
	// Typing a percentage in a General cell sets the format; typing a plain
	// number afterwards keeps it, as in Excel.
	d.Input(0, at("A1"), "50%")
	d.Input(0, at("A1"), "0.25")
	expect(t, d, 0, map[string]string{"A1": "25%"})
	// A date in a number-formatted cell takes the date format.
	d.Format(0, rng("B1"), "Number", func(s *sheet.Style) { s.NumFmt = "0.00" })
	d.Input(0, at("B1"), "2024-03-01")
	expect(t, d, 0, map[string]string{"B1": "2024-03-01"})
	// And a percentage in a 0.00 cell keeps 0.00.
	d.Format(0, rng("C1"), "Number", func(s *sheet.Style) { s.NumFmt = "0.00" })
	d.Input(0, at("C1"), "5%")
	expect(t, d, 0, map[string]string{"C1": "0.05"})
}

// TestInputRangeMerged leaves the hidden cells under a merge empty.
func TestInputRangeMerged(t *testing.T) {
	d := newDoc(t)
	d.Merge(0, rng("B1:C2"))
	if err := d.InputRange(0, rng("A1:C2"), "x"); err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{"A1": "x", "A2": "x", "B1": "x", "C1": "", "B2": "", "C2": ""} {
		if got := d.Display(0, rng(ref).From).Text; got != want {
			t.Errorf("%s = %q, want %q", ref, got, want)
		}
	}
}

func TestInputRange(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "A3=3")
	if err := d.InputRange(0, rng("B1:C3"), "=A1*2"); err != nil {
		t.Fatal(err)
	}
	expect(t, d, 0, map[string]string{"B1": "2 =A1*2", "B3": "6 =A3*2", "C2": "8 =B2*2"})
	if d.UndoName() != "Typing" {
		t.Errorf("undo name %q", d.UndoName())
	}
	d.Undo()
	if d.WB.Sheets[0].Cell(at("C3")) != nil {
		t.Error("one undo should undo the whole range")
	}
}

func TestUndoRedo(t *testing.T) {
	d := newDoc(t)
	if d.Modified() || d.CanUndo() {
		t.Fatal("fresh doc")
	}
	d.Input(0, at("A1"), "1")
	d.Input(0, at("A2"), "=A1+1")
	d.MarkSaved()
	d.Input(0, at("A1"), "10")
	if !d.Modified() {
		t.Error("not modified")
	}
	expect(t, d, 0, map[string]string{"A2": "11 =A1+1"})
	d.Undo()
	if d.Modified() {
		t.Error("modified after undoing to the saved state")
	}
	expect(t, d, 0, map[string]string{"A1": "1", "A2": "2 =A1+1"})
	d.Redo()
	expect(t, d, 0, map[string]string{"A1": "10", "A2": "11 =A1+1"})
	d.Undo()
	d.Undo()
	d.Undo()
	if d.CanUndo() || d.WB.Sheets[0].Len() != 0 {
		t.Error("everything undone should be empty")
	}
	if !d.Redo() || !d.Redo() || !d.Redo() || d.Redo() {
		t.Error("three redos")
	}
	// A new change clears redo.
	d.Undo()
	d.Input(0, at("B1"), "x")
	if d.CanRedo() {
		t.Error("redo after a new change")
	}
	// Changing a cell to what it is records nothing.
	n := len(d.undo)
	d.Input(0, at("B1"), "x")
	if len(d.undo) != n {
		t.Error("a change that changes nothing was recorded")
	}
	// The undo history is limited.
	for i := range maxUndo + 50 {
		d.Input(0, at("C1"), fmt.Sprint(i))
	}
	if len(d.undo) != maxUndo {
		t.Errorf("undo has %d steps", len(d.undo))
	}
}

func TestClear(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "B1==A1+A2")
	d.Format(0, rng("A1:A2"), "Bold", func(s *sheet.Style) { s.Bold = true })
	d.Clear(0, rng("A1:A1"))
	expect(t, d, 0, map[string]string{"A1": "", "B1": "2 =A1+A2"})
	if !d.WB.CellStyle(d.WB.Sheets[0], at("A1")).Bold {
		t.Error("Clear removed the formatting")
	}
	d.ClearFormats(0, rng("A1:A2"))
	if d.WB.CellStyle(d.WB.Sheets[0], at("A2")).Bold || d.WB.Sheets[0].Cell(at("A1")) != nil {
		t.Error("ClearFormats")
	}
	d.ClearAll(0, rng("A:B"))
	if d.WB.Sheets[0].Len() != 0 {
		t.Error("ClearAll of whole columns")
	}
}

func TestFormat(t *testing.T) {
	d := newDoc(t, "A1=1", "B2=2")
	d.Format(0, rng("A1:C3"), "Bold", func(s *sheet.Style) { s.Bold = true })
	d.Format(0, rng("B2:B2"), "Italic", func(s *sheet.Style) { s.Italic = true })
	s := d.WB.Sheets[0]
	if !d.WB.CellStyle(s, at("C3")).Bold || !d.WB.CellStyle(s, at("B2")).Italic || d.WB.CellStyle(s, at("A1")).Italic {
		t.Error("styles")
	}
	if s.Value(at("B2")).Num != 2 {
		t.Error("value lost")
	}
	// Styles are shared, not one per cell.
	if len(d.WB.Styles) != 3 {
		t.Errorf("%d styles", len(d.WB.Styles))
	}
	// A whole column is formatted up to the used rows only.
	d.Format(0, rng("A1:A1048576"), "Fill", func(s *sheet.Style) { s.Fill = "FFFF00" })
	if s.Len() > 20 {
		t.Errorf("formatting a column made %d cells", s.Len())
	}
}

func TestInsertDelete(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "A3=3", "A4=4", "B1==SUM(A1:A4)", "B2==A3*10", "C1==$A$4")
	d.AddSheet(0)
	d.Input(1, at("A1"), "=Sheet1!A3+1")
	d.WB.Names["Total"] = "Sheet1!$A$1:$A$4"

	d.Insert(0, formula.Rows, 2, 2) // two rows before row 3
	expect(t, d, 0, map[string]string{
		"A3": "", "A4": "", "A5": "3", "A6": "4",
		"B1": "10 =SUM(A1:A6)", "B2": "30 =A5*10", "C1": "4 =$A$6",
	})
	expect(t, d, 1, map[string]string{"A1": "4 =Sheet1!A5+1"})
	if d.WB.Names["Total"] != "Sheet1!$A$1:$A$6" {
		t.Errorf("name = %s", d.WB.Names["Total"])
	}
	d.Undo()
	expect(t, d, 0, map[string]string{"A3": "3", "B1": "10 =SUM(A1:A4)"})
	expect(t, d, 1, map[string]string{"A1": "4 =Sheet1!A3+1"})
	d.Redo()
	expect(t, d, 0, map[string]string{"A5": "3"})
	d.Undo()

	d.Insert(0, formula.Rows, 2, -1) // delete row 3
	expect(t, d, 0, map[string]string{"A3": "4", "B1": "7 =SUM(A1:A3)", "B2": "#REF! =#REF!*10", "C1": "4 =$A$3"})
	expect(t, d, 1, map[string]string{"A1": "#REF! =Sheet1!#REF!+1"})
	d.Undo()

	d.Insert(0, formula.Cols, 0, 1) // a column before A
	expect(t, d, 0, map[string]string{"B1": "1", "C1": "10 =SUM(B1:B4)", "D1": "4 =$B$4"})
	d.Undo()
	d.Insert(0, formula.Cols, 0, -1) // delete column A
	expect(t, d, 0, map[string]string{"A1": "#REF! =SUM(#REF!)", "B1": "#REF! =#REF!"})
}

func TestInsertLayout(t *testing.T) {
	d := newDoc(t, "A1=x")
	s := d.WB.Sheets[0]
	s.RowHeights[5] = 30
	s.HiddenRows[6] = true
	s.ColWidths[3] = 100
	s.Merges = []sheet.Range{rng("A5:B6"), rng("A10:A12"), rng("C2:D2")}
	s.FrozenRows = 4
	d.Insert(0, formula.Rows, 2, 3)
	if s.RowHeights[8] != 30 || !s.HiddenRows[9] || s.RowHeights[5] != 0 || s.ColWidths[3] != 100 || s.FrozenRows != 7 {
		t.Errorf("layout after insert: %v %v %d", s.RowHeights, s.HiddenRows, s.FrozenRows)
	}
	want := []string{"A8:B9", "A13:A15", "C2:D2"}
	for i, m := range s.Merges {
		if m.String() != want[i] {
			t.Errorf("merge %d = %s, want %s", i, m, want[i])
		}
	}
	d.Insert(0, formula.Rows, 7, -2) // delete rows 8 and 9: the first merge goes
	got := []string{}
	for _, m := range s.Merges {
		got = append(got, m.String())
	}
	if strings.Join(got, " ") != "A11:A13 C2:D2" {
		t.Errorf("merges after delete = %v", got)
	}
	d.Insert(0, formula.Rows, 11, -1) // delete one row of A11:A13
	if s.Merges[0].String() != "A11:A12" {
		t.Errorf("shrunk merge = %s", s.Merges[0])
	}
	// Cells pushed off the end of the sheet are gone.
	d.Input(0, sheet.Addr{Row: sheet.MaxRows - 1}, "last")
	d.Insert(0, formula.Rows, 0, 1)
	if s.Cell(sheet.Addr{Row: sheet.MaxRows - 1}) != nil {
		t.Error("cell beyond the last row")
	}
}

func TestFill(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "A3=3", "B1==A1*2", "C1=x")
	d.Fill(0, rng("B1:C3"), true)
	expect(t, d, 0, map[string]string{"B2": "4 =A2*2", "B3": "6 =A3*2", "C3": "x"})
	d.Fill(0, rng("B1:D1"), false)
	expect(t, d, 0, map[string]string{"C1": "4 =B1*2", "D1": "8 =C1*2"})
}

func TestFillSeries(t *testing.T) {
	tests := []struct {
		cells  []string
		src    string
		dst    string
		step   float64
		expect map[string]string
	}{
		{[]string{"A1=1", "A2=2"}, "A1:A2", "A1:A5", 0, map[string]string{"A3": "3", "A5": "5"}},
		{[]string{"A1=1", "A2=3"}, "A1:A2", "A1:A4", 0, map[string]string{"A3": "5", "A4": "7"}},
		{[]string{"A1=10", "A2=8"}, "A1:A2", "A1:A4", 0, map[string]string{"A3": "6", "A4": "4"}},
		{[]string{"A1=0.1", "A2=0.2"}, "A1:A2", "A1:A4", 0, map[string]string{"A3": "0.3", "A4": "0.4"}},
		{[]string{"A1=1", "A2=2", "A3=4"}, "A1:A3", "A1:A5", 0, map[string]string{"A4": "5.33333333333333", "A5": "6.83333333333333"}},
		{[]string{"A1=5"}, "A1:A1", "A1:A3", 0, map[string]string{"A2": "5", "A3": "5"}},
		{[]string{"A1=5"}, "A1:A1", "A1:A3", 1, map[string]string{"A2": "6", "A3": "7"}},
		{[]string{"A1=2024-01-31"}, "A1:A1", "A1:A3", 1, map[string]string{"A2": "2024-02-01", "A3": "2024-02-02"}},
		{[]string{"A1=Item 1"}, "A1:A1", "A1:A3", 0, map[string]string{"A2": "Item 2", "A3": "Item 3"}},
		{[]string{"A1=Q1", "A2=Q3"}, "A1:A2", "A1:A4", 0, map[string]string{"A3": "Q5", "A4": "Q7"}},
		{[]string{"A1=File007"}, "A1:A1", "A1:A2", 0, map[string]string{"A2": "File008"}},
		{[]string{"A1=Jan"}, "A1:A1", "A1:A4", 0, map[string]string{"A2": "Feb", "A4": "Apr"}},
		{[]string{"A1=Nov"}, "A1:A1", "A1:A3", 0, map[string]string{"A2": "Dec", "A3": "Jan"}},
		{[]string{"A1=January", "A2=March"}, "A1:A2", "A1:A4", 0, map[string]string{"A3": "May", "A4": "July"}},
		{[]string{"A1=MONDAY"}, "A1:A1", "A1:A3", 0, map[string]string{"A2": "TUESDAY"}},
		{[]string{"A1=sat"}, "A1:A1", "A1:A3", 0, map[string]string{"A2": "sun", "A3": "mon"}},
		{[]string{"A1=a", "A2=b"}, "A1:A2", "A1:A5", 0, map[string]string{"A3": "a", "A4": "b", "A5": "a"}},
		{[]string{"A1=1", "B1==A1+1"}, "B1:B1", "B1:B3", 0, map[string]string{"B2": "1 =A2+1", "B3": "1 =A3+1"}},
		// Right, left and up.
		{[]string{"A1=1", "B1=2"}, "A1:B1", "A1:D1", 0, map[string]string{"C1": "3", "D1": "4"}},
		{[]string{"C1=3", "D1=4"}, "C1:D1", "A1:D1", 0, map[string]string{"B1": "2", "A1": "1"}},
		{[]string{"A3=3", "A4=4"}, "A3:A4", "A1:A4", 0, map[string]string{"A2": "2", "A1": "1"}},
		{[]string{"C1=Mar"}, "C1:C1", "A1:C1", 0, map[string]string{"B1": "Feb", "A1": "Jan"}},
		// Two columns at once, each on its own.
		{[]string{"A1=1", "A2=2", "B1=x"}, "A1:B2", "A1:B4", 0, map[string]string{"A4": "4", "B3": "x", "B4": ""}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.cells, ",")+" "+tt.dst, func(t *testing.T) {
			d := newDoc(t, tt.cells...)
			d.FillSeries(0, rng(tt.src), rng(tt.dst), tt.step)
			expect(t, d, 0, tt.expect)
		})
	}
}

func TestCopyPaste(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "B1==A1*2", "B2==$A$2+A1")
	d.Format(0, rng("A1"), "Bold", func(s *sheet.Style) { s.Bold = true })
	cl := d.Copy(0, rng("A1:B2"), false)
	if cl.Text != "1\t2\r\n2\t3\r\n" {
		t.Errorf("text %q", cl.Text)
	}
	r, ok := d.Paste(0, rng("D5"), cl)
	if !ok || r.String() != "D5:E6" {
		t.Fatalf("pasted at %v", r)
	}
	expect(t, d, 0, map[string]string{"D5": "1", "E5": "2 =D5*2", "E6": "3 =$A$2+D5"})
	if !d.WB.CellStyle(d.WB.Sheets[0], at("D5")).Bold {
		t.Error("style not pasted")
	}
	// Pasting into a selection that is a multiple repeats the clip.
	cl = d.Copy(0, rng("A1:A2"), false)
	r, _ = d.Paste(0, rng("G1:H4"), cl)
	if r.String() != "G1:H4" {
		t.Errorf("tiled paste %v", r)
	}
	expect(t, d, 0, map[string]string{"G3": "1", "H4": "2"})
	// A selection that is not a multiple gets one copy.
	r, _ = d.Paste(0, rng("J1:J3"), cl)
	if r.String() != "J1:J2" {
		t.Errorf("paste in a non-multiple %v", r)
	}
	// Formulas that leave the sheet become #REF!.
	cl = d.Copy(0, rng("B1"), false)
	d.Paste(0, rng("A1"), cl)
	if c := d.WB.Sheets[0].Cell(at("A1")); c.Formula != "#REF!*2" {
		t.Errorf("formula %q", c.Formula)
	}
	// Pasting is one undo step.
	d.Undo()
	expect(t, d, 0, map[string]string{"A1": "1"})
}

func TestCutPaste(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "B1==SUM(A1:A2)", "C1==A1", "D1==Sheet1!A2")
	d.AddSheet(0)
	d.Input(1, at("A1"), "=Sheet1!A1*100")
	cl := d.Copy(0, rng("A1:A2"), true)
	r, ok := d.Paste(0, rng("F10"), cl)
	if !ok || r.String() != "F10:F11" {
		t.Fatalf("moved to %v", r)
	}
	expect(t, d, 0, map[string]string{
		"A1": "", "A2": "", "F10": "1", "F11": "2",
		"B1": "3 =SUM(F10:F11)", "C1": "1 =F10", "D1": "2 =Sheet1!F11",
	})
	expect(t, d, 1, map[string]string{"A1": "100 =Sheet1!F10*100"})
	d.Undo()
	expect(t, d, 0, map[string]string{"A1": "1", "B1": "3 =SUM(A1:A2)"})
	// A moved formula keeps pointing at what it pointed at.
	d2 := newDoc(t, "A1=5", "B1==A1*2")
	d2.Paste(0, rng("C3"), d2.Copy(0, rng("B1"), true))
	expect(t, d2, 0, map[string]string{"C3": "10 =A1*2", "B1": ""})
	// Moving a block with its own references.
	d3 := newDoc(t, "A1=5", "A2==A1*2")
	d3.Paste(0, rng("B1"), d3.Copy(0, rng("A1:A2"), true))
	expect(t, d3, 0, map[string]string{"B2": "10 =B1*2"})
	// Moving onto an overlapping place.
	d4 := newDoc(t, "A1=1", "A2=2", "A3=3")
	d4.Paste(0, rng("A2"), d4.Copy(0, rng("A1:A3"), true))
	expect(t, d4, 0, map[string]string{"A1": "", "A2": "1", "A3": "2", "A4": "3"})
}

func TestPasteText(t *testing.T) {
	d := newDoc(t)
	r, ok := d.PasteText(0, rng("B2"), "Name\tAmount\r\nApples\t1,200\r\nPears\t12%\r\n\"multi\nline\"\t=C3*2\r\n")
	if !ok || r.String() != "B2:C5" {
		t.Fatalf("pasted %v", r)
	}
	expect(t, d, 0, map[string]string{"B2": "Name", "C3": "1,200", "C4": "12%", "B5": "multi\nline", "C5": "2,400 =C3*2"})
	if d.WB.Sheets[0].Value(at("C3")).Num != 1200 {
		t.Error("number not parsed")
	}
	d.PasteText(0, rng("A1"), "=1+")
	expect(t, d, 0, map[string]string{"A1": "=1+"})
}

func TestParseTSV(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"a", "[a]"},
		{"a\tb", "[a|b]"},
		{"a\tb\r\n", "[a|b]"},
		{"a\tb\nc\td", "[a|b] [c|d]"},
		{"a\t\tb", "[a||b]"},
		{"a\t", "[a|]"},
		{"\n\na", "[] [] [a]"},
		{`"a""b"`, `[a"b]`},
		{"\"a\tb\"\tc", "[a\tb|c]"},
		{"\"line1\nline2\"\tx\ny", "[line1\nline2|x] [y]"},
		{`"open`, `["open]`},
		{`"a"b`, `["a"b]`},
		{`x"y"`, `[x"y"]`},
		{"a\rb", "[a] [b]"},
	}
	for _, tt := range tests {
		var parts []string
		for _, row := range ParseTSV(tt.in) {
			parts = append(parts, "["+strings.Join(row, "|")+"]")
		}
		if got := strings.Join(parts, " "); got != tt.want {
			t.Errorf("ParseTSV(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	// Copy then parse gives the shown texts back.
	d := newDoc(t, "A1=a\tb", `B1=say "hi"`, "A2=x\ny", "B2=12%")
	rows := ParseTSV(d.Copy(0, rng("A1:B2"), false).Text)
	if len(rows) != 2 || rows[0][0] != "a\tb" || rows[0][1] != `say "hi"` || rows[1][0] != "x\ny" || rows[1][1] != "12%" {
		t.Errorf("round trip: %q", rows)
	}
}

func TestSort(t *testing.T) {
	d := newDoc(t, "A1=Name", "B1=Score",
		"A2=carol", "B2=30",
		"A3=Alice", "B3=10",
		"A4=bob", "B4=",
		"A5=dave", "B5=20",
		"A6=eve", "B6=x",
		"A7=fay", "B7=TRUE",
		"C2==B2*2")
	d.Sort(0, rng("A1:C7"), []SortKey{{Col: 1}}, true)
	expect(t, d, 0, map[string]string{"A1": "Name", "A2": "Alice", "A3": "dave", "A4": "carol", "A5": "eve", "A6": "fay", "A7": "bob"})
	// The formula moved with its row and still points at its own row.
	expect(t, d, 0, map[string]string{"C4": "60 =B4*2"})
	d.Sort(0, rng("A1:C7"), []SortKey{{Col: 1, Descending: true}}, true)
	expect(t, d, 0, map[string]string{"A2": "fay", "A3": "eve", "A4": "carol", "A7": "bob"})
	d.Sort(0, rng("A2:C7"), []SortKey{{Col: 0}}, false)
	expect(t, d, 0, map[string]string{"A2": "Alice", "A3": "bob", "A4": "carol", "A7": "fay"})
	// Stable, with two keys.
	d2 := newDoc(t, "A1=b", "B1=2", "A2=a", "B2=2", "A3=c", "B3=1", "A4=a", "B4=1")
	d2.Sort(0, rng("A1:B4"), []SortKey{{Col: 1}, {Col: 0, Descending: true}}, false)
	expect(t, d2, 0, map[string]string{"A1": "c", "A2": "a", "A3": "b", "A4": "a", "B4": "2"})
	if d2.UndoName() != "Sort" {
		t.Error("undo name")
	}
}

func TestFindReplace(t *testing.T) {
	d := newDoc(t, "A1=apple", "B1=Banana", "A2=pineapple", "C3=APPLE", "D4==\"ap\"&\"ple\"", "A5=12%")
	var found []string
	start := sheet.Addr{Row: -1, Col: sheet.MaxCols}
	for range 6 {
		a, ok := d.Find(0, start, "apple", FindOptions{})
		if !ok {
			t.Fatal("not found")
		}
		found = append(found, a.String())
		start = a
	}
	if strings.Join(found, " ") != "A1 A2 C3 D4 A1 A2" {
		t.Errorf("found %v", found)
	}
	if a, _ := d.Find(0, at("A2"), "apple", FindOptions{Back: true}); a.String() != "A1" {
		t.Errorf("back from A2 = %v", a)
	}
	if a, _ := d.Find(0, at("A1"), "apple", FindOptions{Back: true}); a.String() != "D4" {
		t.Errorf("back from A1 wraps to %v", a)
	}
	if a, _ := d.Find(0, at("A1"), "APPLE", FindOptions{MatchCase: true}); a.String() != "C3" {
		t.Errorf("match case = %v", a)
	}
	if a, _ := d.Find(0, at("A1"), "apple", FindOptions{WholeCell: true}); a.String() != "C3" {
		t.Errorf("whole cell = %v", a)
	}
	if _, ok := d.Find(0, at("A1"), "ap\"&", FindOptions{}); ok {
		t.Error("found in a formula when looking in values")
	}
	if a, ok := d.Find(0, at("A1"), "ap\"&", FindOptions{Formulas: true}); !ok || a.String() != "D4" {
		t.Error("formulas")
	}
	if a, _ := d.Find(0, at("A1"), "12%", FindOptions{}); a.String() != "A5" {
		t.Error("find what is shown")
	}
	if _, ok := d.Find(0, at("A1"), "zzz", FindOptions{}); ok {
		t.Error("found what is not there")
	}

	if !d.Replace(0, at("A2"), "APPLE", "Pear", FindOptions{}) {
		t.Error("Replace")
	}
	expect(t, d, 0, map[string]string{"A2": "pinePear"})
	n := d.ReplaceAll(0, "apple", "kiwi", FindOptions{})
	if n != 2 { // A1 and C3; D4's formula has no "apple" in it
		t.Errorf("ReplaceAll = %d", n)
	}
	expect(t, d, 0, map[string]string{"A1": "kiwi", "C3": "kiwi", "D4": "apple =\"ap\"&\"ple\""})
	d.Undo()
	expect(t, d, 0, map[string]string{"A1": "apple", "C3": "APPLE"})
	d.ReplaceAll(0, "ple\"", "ricot\"", FindOptions{})
	expect(t, d, 0, map[string]string{"D4": "apricot =\"ap\"&\"ricot\""})
}

func TestSheets(t *testing.T) {
	d := newDoc(t, "A1=1")
	if i := d.AddSheet(0); i != 1 || d.WB.Sheets[1].Name != "Sheet2" {
		t.Fatalf("AddSheet %d %s", i, d.WB.Sheets[1].Name)
	}
	d.Input(1, at("A1"), "=Sheet1!A1+1")
	d.WB.Names["Sheet1!Local"] = "Sheet1!$A$1"
	if err := d.RenameSheet(0, "Data 2024"); err != nil {
		t.Fatal(err)
	}
	expect(t, d, 1, map[string]string{"A1": "2 ='Data 2024'!A1+1"})
	if d.WB.Names["Data 2024!Local"] != "'Data 2024'!$A$1" {
		t.Errorf("names %v", d.WB.Names)
	}
	for _, bad := range []string{"", "a:b", "x[1]", "'q", strings.Repeat("x", 32)} {
		if d.RenameSheet(0, bad) != ErrSheetName {
			t.Errorf("RenameSheet(%q) accepted", bad)
		}
	}
	if d.RenameSheet(0, "sheet2") != ErrSheetUsed {
		t.Error("duplicate name accepted")
	}
	if d.RenameSheet(0, "DATA 2024") != nil || d.WB.Sheets[0].Name != "DATA 2024" {
		t.Error("renaming to a different case")
	}
	i := d.DuplicateSheet(0)
	if i != 1 || d.WB.Sheets[1].Name != "DATA 2024 (2)" || d.WB.Sheets[1].Value(at("A1")).Num != 1 {
		t.Fatalf("duplicate: %d %s", i, d.WB.Sheets[1].Name)
	}
	if d.DuplicateSheet(1); d.WB.Sheets[2].Name != "DATA 2024 (3)" {
		t.Errorf("second copy %s", d.WB.Sheets[2].Name)
	}
	d.MoveSheet(3, 0)
	names := func() string {
		var n []string
		for _, s := range d.WB.Sheets {
			n = append(n, s.Name)
		}
		return strings.Join(n, ",")
	}
	if names() != "Sheet2,DATA 2024,DATA 2024 (2),DATA 2024 (3)" {
		t.Errorf("after move %s", names())
	}
	if err := d.DeleteSheet(1); err != nil {
		t.Fatal(err)
	}
	expect(t, d, 0, map[string]string{"A1": "#REF! =#REF!+1"})
	if len(d.WB.Names) != 0 {
		t.Errorf("local name of a deleted sheet kept: %v", d.WB.Names)
	}
	d.Undo()
	expect(t, d, 0, map[string]string{"A1": "2 ='DATA 2024'!A1+1"})
	for len(d.WB.Sheets) > 1 {
		d.DeleteSheet(0)
	}
	if d.DeleteSheet(0) != ErrLastSheet {
		t.Error("deleted the last sheet")
	}
}

func TestLayoutOps(t *testing.T) {
	d := newDoc(t, "A1=x")
	s := d.WB.Sheets[0]
	d.SetColWidth(0, []int{1, 2}, 100)
	d.SetRowHeight(0, []int{4}, 30)
	if s.ColWidth(2) != 100 || s.RowHeight(4) != 30 {
		t.Error("sizes")
	}
	d.SetColWidth(0, []int{1}, 0)
	if s.ColWidth(1) != sheet.DefaultColWidth {
		t.Error("default width")
	}
	d.Hide(0, formula.Rows, 2, 3, true)
	if !s.HiddenRows[2] || !s.HiddenRows[3] {
		t.Error("hide")
	}
	d.Hide(0, formula.Rows, 0, 10, false)
	if len(s.HiddenRows) != 0 {
		t.Error("unhide")
	}
	d.Merge(0, rng("A1:B2"))
	d.Merge(0, rng("B2:C3")) // replaces the overlapping one
	if len(s.Merges) != 1 || s.Merges[0].String() != "B2:C3" {
		t.Errorf("merges %v", s.Merges)
	}
	d.Merge(0, rng("E5"))
	if len(s.Merges) != 1 {
		t.Error("a single cell was merged")
	}
	d.Unmerge(0, rng("C3"))
	if len(s.Merges) != 0 {
		t.Error("unmerge")
	}
	d.Freeze(0, 1, 2)
	if s.FrozenRows != 1 || s.FrozenCols != 2 {
		t.Error("freeze")
	}
	// All of it undoes.
	for d.CanUndo() {
		d.Undo()
	}
	s = d.WB.Sheets[0]
	if len(s.ColWidths) != 0 || len(s.RowHeights) != 0 || s.FrozenRows != 0 || s.Len() != 0 {
		t.Error("undo of layout changes")
	}
}

func TestStats(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "A3=x", "A4=6", "B1==A1*10", "B2=TRUE")
	st := d.Stats(0, rng("A1:B4"))
	if st.Count != 6 || st.Numbers != 4 || st.Sum != 19 || st.Min != 1 || st.Max != 10 || st.Average() != 4.75 {
		t.Errorf("stats %+v", st)
	}
	if st := d.Stats(0, rng("A:A")); st.Sum != 9 {
		t.Errorf("column stats %+v", st)
	}
	if st := d.Stats(0, rng("Z1:Z9")); st.Count != 0 || st.Average() != 0 {
		t.Errorf("empty stats %+v", st)
	}
}

// snapshot is a workbook as text, to compare states.
func snapshot(wb *sheet.Workbook) string {
	var b strings.Builder
	for _, s := range wb.Sheets {
		fmt.Fprintf(&b, "[%s] frozen %d,%d merges %v widths %v heights %v hidden %v %v\n", s.Name, s.FrozenRows, s.FrozenCols, s.Merges,
			sortedMap(s.ColWidths), sortedMap(s.RowHeights), sortedMap(s.HiddenRows), sortedMap(s.HiddenCols))
		fmt.Fprintf(&b, "state %d keep %v\n", s.State, s.Keep)
		for _, t := range s.Tables {
			fmt.Fprintf(&b, "table %+v\n", *t)
		}
		for _, a := range s.ShownAddrs() {
			c := s.Shown(a)
			fmt.Fprintf(&b, "%s %d:%v %q %v\n", a, c.Value.Kind, c.Value, c.Formula, wb.Style(c.Style))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(wb.Keep.Parts)) {
		fmt.Fprintf(&b, "part %s %s %v\n", name, wb.Keep.Parts[name].Data, wb.Keep.Parts[name].Links)
	}
	fmt.Fprintf(&b, "names %v\n", sortedMap(wb.Names))
	return b.String()
}

func sortedMap[K int | string, V any](m map[K]V) string {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%v:%v ", k, m[k])
	}
	return b.String()
}

// TestRandomUndo applies random operations, then undoes them all (giving
// the start back) and redoes them all (giving the end back). Every
// intermediate state is checked too.
func TestRandomUndo(t *testing.T) {
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 99))
		d := newDoc(t)
		d.WB.Names["N"] = "Sheet1!$B$2"
		if seed%2 == 1 {
			d = tableDoc(t)
			d.WB.Names["N"] = "SUM(Sales[Price])"
		}
		if seed%4 >= 2 {
			keepSome(d)
		}
		addr := func() sheet.Addr { return sheet.Addr{Row: r.IntN(12), Col: r.IntN(6)} }
		area := func() sheet.Range {
			return sheet.Range{From: addr(), To: addr()}.Norm()
		}
		inputs := []string{"1", "2.5", "-3", "x", "Item 4", "=A1+B2", "=SUM(A1:C5)", "=N*2", "12%", "2024-01-01", "TRUE", "", "=Sheet2!A1", "=1/0",
			"=SUM(Sales[Price])", "=[@Item]", "=SUM(Sales[[#All],[Item]:[Total]])", "=ROWS(Sales)", "=Nope", "Item", "Price",
			"=SEQUENCE(3)", "=A1:B2", "=A1#", "=SUM(C1:D9)"}
		states := []string{snapshot(d.WB)}
		var clip *Clip
		for range 60 {
			switch r.IntN(18) {
			case 0, 1, 2, 3:
				d.Input(0, addr(), inputs[r.IntN(len(inputs))])
			case 4:
				d.InputRange(0, area(), inputs[r.IntN(len(inputs))])
			case 5:
				d.Clear(0, area())
			case 6:
				d.Format(0, area(), "Bold", func(s *sheet.Style) { s.Bold = !s.Bold })
			case 7:
				d.Insert(0, formula.Axis(r.IntN(2)), r.IntN(8), r.IntN(5)-2)
			case 8:
				d.Fill(0, area(), r.IntN(2) == 0)
			case 9:
				clip = d.Copy(0, area(), r.IntN(3) == 0)
			case 10:
				if clip != nil {
					d.Paste(0, area(), clip)
					if clip.Cut {
						clip = nil
					}
				}
			case 11:
				d.Sort(0, area(), []SortKey{{Col: r.IntN(6), Descending: r.IntN(2) == 0}}, r.IntN(2) == 0)
			case 12:
				src := area()
				dst := src
				dst.To.Row += r.IntN(4)
				d.FillSeries(0, src, dst, float64(r.IntN(2)))
			case 13:
				if len(d.WB.Sheets) < 3 {
					d.AddSheet(r.IntN(len(d.WB.Sheets)))
				} else {
					d.DeleteSheet(1 + r.IntN(len(d.WB.Sheets)-1))
				}
			case 14:
				d.Merge(0, area())
			case 15:
				d.ReplaceAll(0, "1", "7", FindOptions{})
			case 16:
				if len(d.WB.Sheets) < 3 {
					d.DuplicateSheet(0)
				}
			case 17:
				d.HideSheet(r.IntN(len(d.WB.Sheets)), r.IntN(2) == 0)
			}
			checkTables(t, d)
			if s := snapshot(d.WB); s != states[len(states)-1] {
				states = append(states, s)
			}
		}
		// The states recorded are the ones that changed; undo walks back
		// through them.
		for i := len(states) - 2; i >= 0; i-- {
			if !d.Undo() {
				t.Fatalf("seed %d: no undo at state %d", seed, i)
			}
			if got := snapshot(d.WB); got != states[i] {
				t.Fatalf("seed %d: undo to state %d (%s):\n%s", seed, i, d.RedoName(), diff(got, states[i]))
			}
		}
		if d.Undo() {
			t.Fatalf("seed %d: more undo steps than changes", seed)
		}
		if d.Modified() {
			t.Fatalf("seed %d: modified after undoing everything", seed)
		}
		for i := 1; i < len(states); i++ {
			d.Redo()
			if got := snapshot(d.WB); got != states[i] {
				t.Fatalf("seed %d: redo to state %d (%s):\n%s", seed, i, d.UndoName(), diff(got, states[i]))
			}
		}
	}
}

// diff lists the lines that differ between two snapshots.
func diff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	in := func(list []string, x string) bool {
		for _, y := range list {
			if x == y {
				return true
			}
		}
		return false
	}
	var b strings.Builder
	for _, x := range g {
		if !in(w, x) {
			b.WriteString("+ " + x + "\n")
		}
	}
	for _, x := range w {
		if !in(g, x) {
			b.WriteString("- " + x + "\n")
		}
	}
	return b.String()
}

// A formula with a function the engine does not know keeps the value
// Excel stored, also after other cells change; a new formula with an
// unknown function gives #NAME?.
func TestKeepStoredValue(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	s.Set(sheet.Addr{}, &sheet.Cell{Formula: "NOSUCHFN(1)", Value: sheet.Num(42)})
	d := New(wb)
	if v := s.Value(sheet.Addr{}); v.Kind != sheet.Number || v.Num != 42 {
		t.Fatalf("stored value lost on open: %v", v)
	}
	if err := d.Input(0, sheet.Addr{Row: 1}, "5"); err != nil {
		t.Fatal(err)
	}
	if v := s.Value(sheet.Addr{}); v.Num != 42 {
		t.Errorf("stored value lost after an edit: %v", v)
	}
	if err := d.Input(0, sheet.Addr{Col: 1}, "=NOSUCHFN(2)"); err != nil {
		t.Fatal(err)
	}
	if v := s.Value(sheet.Addr{Col: 1}); v.Kind != sheet.Error || v.Str != sheet.ErrName {
		t.Errorf("new unknown function = %v, want #NAME?", v)
	}
}

// A cell that refers to one with #NAME? shows it too, and not its value
// from before; only its own unknown functions keep the stored value.
func TestUnknownNameSpreads(t *testing.T) {
	d := newDoc(t, "A1=5", "B1==A1*2", "C1==SUM(A1:B1)", "D1==IFERROR(A1,-1)")
	expect(t, d, 0, map[string]string{"B1": "10 =A1*2", "C1": "15 =SUM(A1:B1)"})
	if err := d.Input(0, at("A1"), "=Foo"); err != nil {
		t.Fatal(err)
	}
	expect(t, d, 0, map[string]string{"A1": "#NAME? =Foo", "B1": "#NAME? =A1*2", "C1": "#NAME? =SUM(A1:B1)", "D1": "-1 =IFERROR(A1,-1)"})
	d.Undo()
	expect(t, d, 0, map[string]string{"B1": "10 =A1*2", "C1": "15 =SUM(A1:B1)", "D1": "5 =IFERROR(A1,-1)"})

	wb := sheet.New()
	wb.Sheets[0].Set(at("A1"), &sheet.Cell{Formula: "NOSUCHFUNC(1)", Value: sheet.Num(7)})
	wb.Sheets[0].Set(at("B1"), &sheet.Cell{Formula: "A1*2", Value: sheet.Num(0)})
	expect(t, New(wb), 0, map[string]string{"A1": "7 =NOSUCHFUNC(1)", "B1": "14 =A1*2"})
}
