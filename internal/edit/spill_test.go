package edit

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

// part is a file of an .xlsx package.
func part(t *testing.T, data []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(z, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// shows checks the values of a range: rows separated by "|", cells by a
// space, "." for an empty cell.
func shows(t *testing.T, d *Doc, r, want string) {
	t.Helper()
	rg := rng(r)
	var rows []string
	for row := rg.From.Row; row <= rg.To.Row; row++ {
		var cells []string
		for col := rg.From.Col; col <= rg.To.Col; col++ {
			v := d.WB.Sheets[0].Value(sheet.Addr{Row: row, Col: col}).String()
			if v == "" {
				v = "."
			}
			cells = append(cells, v)
		}
		rows = append(rows, strings.Join(cells, " "))
	}
	if got := strings.Join(rows, "|"); got != want {
		t.Errorf("%s shows %s, want %s", r, got, want)
	}
}

func TestSpill(t *testing.T) {
	d := newDoc(t, "A1=3", "A2=1", "A3=2")
	input(t, d, "C1", "=A1:A3*10")
	shows(t, d, "C1:C4", "30|10|20|.")
	input(t, d, "D1", "=SORT(C1#)")
	shows(t, d, "D1:D4", "10|20|30|.")
	input(t, d, "E1", "=SUM(D1:D9)")
	shows(t, d, "E1:E1", "60")
	// The area follows the data, through formulas that follow each other.
	input(t, d, "F1", "=SEQUENCE(A1)")
	input(t, d, "G1", "=F1#*2")
	input(t, d, "H1", "=COUNT(G:G)")
	shows(t, d, "F1:H4", "1 2 3|2 4 .|3 6 .|. . .")
	input(t, d, "A1", "2")
	shows(t, d, "F1:H4", "1 2 2|2 4 .|. . .|. . .")
	d.Undo()
	shows(t, d, "F1:H4", "1 2 3|2 4 .|3 6 .|. . .")

	// Something in the way.
	input(t, d, "F3", "x")
	shows(t, d, "F1:H3", "#SPILL! #REF! 0|. . .|x . .")
	d.Clear(0, rng("F3"))
	shows(t, d, "F1:H3", "1 2 3|2 4 .|3 6 .")
	d.Merge(0, rng("F2:F3"))
	shows(t, d, "F1:F2", "#SPILL!|.")
	d.Undo()
	// What is spilled is no content: clearing it changes nothing.
	before := len(d.undo)
	d.Clear(0, rng("F2:F3"))
	input(t, d, "F2", "")
	if len(d.undo) != before {
		t.Error("clearing spilled cells made a step")
	}
	shows(t, d, "F1:F3", "1|2|3")
	// Rows inserted.
	d.Insert(0, formula.Rows, 1, 1)
	shows(t, d, "C1:D5", "30 0|0 10|10 20|20 30|. .")

	d = newDoc(t)
	input(t, d, "B1", "=SEQUENCE(3)")
	input(t, d, "A2", "=SEQUENCE(1,3)") // crosses the first
	shows(t, d, "A1:C3", ". 1 .|#SPILL! 2 .|. 3 .")
	input(t, d, "B1", "")
	shows(t, d, "A1:C3", ". . .|1 2 3|. . .")
	if err := d.Input(0, sheet.Addr{Row: sheet.MaxRows - 2}, "=SEQUENCE(3)"); err != nil {
		t.Fatal(err)
	}
	if v := d.WB.Sheets[0].Value(sheet.Addr{Row: sheet.MaxRows - 2}); v.Str != sheet.ErrSpill {
		t.Errorf("off the sheet: %v", v)
	}
}

func TestSpillCircular(t *testing.T) {
	d := newDoc(t)
	input(t, d, "A1", "=SEQUENCE(COUNT(A:A)+2)")
	if len(d.E.Circular) == 0 {
		t.Error("an array that reads its own cells is not circular")
	}
	d = newDoc(t)
	input(t, d, "A1", `=IF(A2="",{1;2},5)`)
	if len(d.E.Circular) == 0 {
		t.Error("an array that depends on its own size is not circular")
	}
}

func TestSpillCopy(t *testing.T) {
	d := newDoc(t)
	input(t, d, "A1", "=SEQUENCE(3)")
	d.Paste(0, rng("C1"), d.Copy(0, rng("A1:A3"), false)) // the formula
	d.Paste(0, rng("D1"), d.Copy(0, rng("A2:A3"), false)) // values
	expect(t, d, 0, map[string]string{"C1": "1 =SEQUENCE(3)", "D1": "2", "D2": "3"})
	shows(t, d, "C1:D4", "1 2|2 3|3 .|. .")
	if got := d.Copy(0, rng("A1:A3"), false).Text; got != "1\r\n2\r\n3\r\n" {
		t.Errorf("text = %q", got)
	}
	if a, ok := d.Find(0, at("A1"), "3", FindOptions{WholeCell: true}); !ok || a != at("D2") {
		t.Errorf("found %v", a)
	}
	if st := d.Stats(0, rng("A1:A3")); st.Sum != 6 || st.Count != 3 {
		t.Errorf("stats %+v", st)
	}
	if s, other := d.BarText(0, at("A3")); s != "=SEQUENCE(3)" || !other || d.EditText(0, at("A3")) != "" {
		t.Errorf("formula bar %q %v", s, other)
	}
}

func TestFixedArray(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "A3=3")
	if err := d.InputArray(0, rng("C1:C4"), "=A1:A3*2"); err != nil {
		t.Fatal(err)
	}
	shows(t, d, "C1:C5", "2|4|6|#N/A|.")
	if s, _ := d.BarText(0, at("C2")); s != "{=A1:A3*2}" {
		t.Errorf("formula bar %q", s)
	}
	if err := d.Input(0, at("C2"), "5"); err != ErrArrayPart {
		t.Errorf("changing a part: %v", err)
	}
	input(t, d, "C1", "=A1:A3*3") // another formula
	shows(t, d, "C1:C4", "3|6|9|#N/A")
	d.Insert(0, formula.Rows, 1, 1)
	shows(t, d, "C1:C6", "3|0|6|9|#N/A|.")
	d.Undo()
	d.Undo()
	shows(t, d, "C1:C5", "2|4|6|#N/A|.")
	d.Clear(0, rng("C1:C4"))
	shows(t, d, "C1:C4", ".|.|.|.")
}

// TestOldFormulas checks formulas from before dynamic arrays, as they are in
// files: they keep giving one value, and show where.
func TestOldFormulas(t *testing.T) {
	d := newDoc(t, "A1=1", "A2=2", "A3=3", "B1=x", "B2=y", "B3=z")
	s := d.WB.Sheets[0]
	for f, want := range map[string]string{
		"A1:A3*2":                            "4 =@A1:A3*2",
		"SUM(A1:A3)":                         "6 =SUM(A1:A3)",
		"A1:A3":                              "2 =@A1:A3",
		"ABS(A1:A3)+1":                       "3 =ABS(@A1:A3)+1",
		"VLOOKUP(A1:A3,A1:B3,2,0)":           "y =VLOOKUP(@A1:A3,A1:B3,2,0)",
		"IF(A1:A3>1,A1:A3,0)":                "2 =IF(@A1:A3>1,@A1:A3,0)",
		"SUMPRODUCT(A1:A3*(A1:A3>1))":        "5 =SUMPRODUCT(A1:A3*(A1:A3>1))",
		"SUMPRODUCT(1/COUNTIF(A1:A3,A1:A3))": "3 =SUMPRODUCT(1/COUNTIF(A1:A3,A1:A3))",
		"INDEX(A1:A3,3)":                     "3 =INDEX(A1:A3,3)",
		"INDEX(A1:B3,0,1)":                   "2 =@INDEX(A1:B3,0,1)",
		"TRANSPOSE(A1:A3)":                   "1 =@TRANSPOSE(A1:A3)",
	} {
		s.Set(at("D2"), &sheet.Cell{Formula: f})
		d.E.Recalc()
		if got := s.Value(at("D2")).String() + " " + d.EditText(0, at("D2")); got != want {
			t.Errorf("%s: %s, want %s", f, got, want)
		}
		old := s.Value(at("D2"))
		text := d.EditText(0, at("D2"))
		input(t, d, "D2", text) // not a change
		if s.Cell(at("D2")).Array != sheet.OneValue {
			t.Errorf("%s: entering it again changed it", f)
		}
		input(t, d, "E2", text) // means the same in a new cell
		if v := s.Value(at("E2")); v != old || s.IsSpilled(at("E3")) {
			t.Errorf("%s: %v in a new cell, want %v", text, v, old)
		}
	}
}

// TestSpillSaved checks that array formulas are the same after saving.
func TestSpillSaved(t *testing.T) {
	d := newDoc(t, "A1=3", "A2=1", "A3=2")
	files := map[string]string{ // the formula in the file
		"=SORT(A1:A3)":                `cm="1"><f t="array" ref="C1:C3">_xlfn._xlws.SORT(A1:A3)</f>`,
		"=A1:A3*2":                    `cm="1"><f t="array" ref="C1:C3">A1:A3*2</f>`,
		"=SUM(A1:A3*2)":               `cm="1"><f t="array" ref="C1">SUM(A1:A3*2)</f>`,
		"=SUM(A1:A3)":                 `<c r="C1"><f>SUM(A1:A3)</f>`,
		"=A1+1":                       `<c r="C1"><f>A1+1</f>`,
		"=@A1:A3*2":                   `<c r="C1"><f>A1:A3*2</f>`,
		"=SUM(@A1:A3)":                `<c r="C1"><f>SUM(_xlfn.SINGLE(A1:A3))</f>`,
		"=@A1:A3+A1:A2":               `cm="1"><f t="array" ref="C1:C2">_xlfn.SINGLE(A1:A3)+A1:A2</f>`,
		"=INDEX(A1:A3,2)":             `<c r="C1"><f>INDEX(A1:A3,2)</f>`,
		"=SUM(FILTER(A1:A3,A1:A3>1))": `cm="1"><f t="array" ref="C1">SUM(_xlfn._xlws.FILTER(A1:A3,A1:A3&gt;1))</f>`,
	}
	for f, want := range files {
		input(t, d, "C1", f)
		input(t, d, "E1", "=C1#")
		data, err := xlsx.Write(d.WB)
		if err != nil {
			t.Fatal(err)
		}
		if x := part(t, data, "xl/worksheets/sheet1.xml"); !strings.Contains(x, want) {
			t.Errorf("%s: no %s in %s", f, want, x)
		}
		wb, err := xlsx.Read(data)
		if err != nil {
			t.Fatal(err)
		}
		again := New(wb)
		if got := again.EditText(0, at("C1")); got != f {
			t.Errorf("%s became %s", f, got)
		}
		for r := range 5 {
			a := sheet.Addr{Row: r, Col: 2}
			if x, y := d.WB.Sheets[0].Value(a), wb.Sheets[0].Value(a); x != y || d.WB.Sheets[0].IsSpilled(a) != wb.Sheets[0].IsSpilled(a) {
				t.Errorf("%s: %s = %v, was %v", f, a, y, x)
			}
		}
	}
	input(t, d, "C1", "=SEQUENCE(2)")
	data, _ := xlsx.Write(d.WB)
	if x := part(t, data, "xl/worksheets/sheet1.xml"); !strings.Contains(x, `_xlfn.ANCHORARRAY(C1)`) {
		t.Errorf("C1# saved as %s", x)
	}
	// The values of an array that is not understood stay.
	wb := sheet.New()
	wb.Sheets[0].Set(at("A1"), &sheet.Cell{Formula: "NOSUCHFN(1)", Array: sheet.Dynamic, Value: sheet.Num(7),
		Spill: &sheet.Spill{Rows: 2, Cols: 1, V: []sheet.Value{sheet.Num(7), sheet.Num(8)}}})
	d = New(wb)
	input(t, d, "C1", "1")
	shows(t, d, "A1:A2", "7|8")
	input(t, d, "A1", "")
	shows(t, d, "A1:A2", ".|.")
	d.Undo()
	shows(t, d, "A1:A2", "7|8")
}

func TestSpillSpeed(t *testing.T) {
	d := newDoc(t)
	start := time.Now()
	input(t, d, "A1", "=SEQUENCE(200000)")
	input(t, d, "B1", "=A1#*2")
	input(t, d, "C1", "=SUM(B:B)")
	shows(t, d, "C1:C1", "40000200000")
	if n := time.Since(start); n > 10*time.Second {
		t.Errorf("took %v", n)
	}
	t.Log(time.Since(start))
}
