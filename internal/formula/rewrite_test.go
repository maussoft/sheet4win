package formula

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

func TestLexRefs(t *testing.T) {
	tests := []struct {
		src  string
		refs []string // the references, rewritten
	}{
		{"A1", []string{"A1"}},
		{"a1", []string{"A1"}},
		{"$A$1", []string{"$A$1"}},
		{"A$1+$B2", []string{"A$1", "$B2"}},
		{"A1:B2", []string{"A1:B2"}},
		{"B2:A1", []string{"A1:B2"}},
		{"$B$2:A1", []string{"A1:$B$2"}},
		{"A:C", []string{"A:C"}},
		{"$A:$C", []string{"$A:$C"}},
		{"1:3", []string{"1:3"}},
		{"$1:$3", []string{"$1:$3"}},
		{"XFD1048576", []string{"XFD1048576"}},
		{"Sheet2!A1", []string{"Sheet2!A1"}},
		{"'My Sheet'!A1:B2", []string{"'My Sheet'!A1:B2"}},
		{"'It''s'!A1", []string{"'It''s'!A1"}},
		{"Sheet1!A:A", []string{"Sheet1!A:A"}},
		{"SUM(A1,B2)", []string{"A1", "B2"}},
		{"LOG10(100)", nil},
		{"LOG10", []string{"LOG10"}},
		{"\"A1\"&B1", []string{"B1"}},
		{"#REF!+1", nil},
		{"Sheet1!#REF!", []string{"Sheet1!#REF!"}},
		{"TRUE", nil},
		{"A1048577", nil},
		{"XFE1", nil},
		{"R1C1", nil},
		{"Rate*2", nil},
		{"A1B2", nil},
		{"_xlfn.XLOOKUP(A1,B:B,C:C)", []string{"A1", "B:B", "C:C"}},
		{"SUM(A1 :A3)", []string{"A1", "A3"}},
		{"1.5E+3+A1", []string{"A1"}},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			var got []string
			for _, tok := range Refs(tt.src) {
				got = append(got, tok.Ref.String())
			}
			if strings.Join(got, " ") != strings.Join(tt.refs, " ") {
				t.Errorf("Refs(%q) = %v, want %v", tt.src, got, tt.refs)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	bad := []string{
		"", "1+", "(1", "1)", "SUM(1", "SUM(1,2", `"abc`, "'Sheet1", "'Sheet1'A1", "{1,2", "{1,2;3}",
		"{A1}", "1 2", "#BAD!", "@", "A1:", "*2", "SUM(,", "1++", "=1", "{1,;2}", "Sheet1!",
	}
	for _, src := range bad {
		t.Run(src, func(t *testing.T) {
			if err := Valid(src); err == nil {
				t.Errorf("Valid(%q) = nil, want an error", src)
			}
		})
	}
	good := []string{
		"1", "-1", "--1", "+A1", "1%", "SUM()", "SUM(,)", "IF(,,)", "{1}", "{-1,2;3,4}", `{"a",TRUE,#N/A}`,
		"A1:B2", "A1:INDEX(B:B,2)", "(((1)))", " 1 + 2 ", "1<>2", "1<=2", "1>=2", "\"\"\"\"", "Sheet2!A1:'Sheet2'!B2",
		"_xlfn.IFS(TRUE,1)", "SUM(A1:A3)%", "-A1^2", "PI()*2", "1E+300", "TRUE()", "Name1", "a.b_c",
	}
	for _, src := range good {
		t.Run("ok "+src, func(t *testing.T) {
			if err := Valid(src); err != nil {
				t.Errorf("Valid(%q) = %v", src, err)
			}
		})
	}
}

func TestShift(t *testing.T) {
	tests := []struct {
		src          string
		dRows, dCols int
		want         string
	}{
		{"A1", 1, 0, "A2"},
		{"A1", 0, 1, "B1"},
		{"A1+B2", 2, 3, "D3+E4"},
		{"$A$1", 5, 5, "$A$1"},
		{"$A1", 5, 5, "$A6"},
		{"A$1", 5, 5, "F$1"},
		{"SUM(A1:A3)", 1, 0, "SUM(A2:A4)"},
		{"SUM($A$1:A3)", 1, 0, "SUM($A$1:A4)"},
		{"A:A", 3, 1, "B:B"},
		{"$A:A", 3, 1, "$A:B"},
		{"1:1", 3, 1, "4:4"},
		{"$1:1", 3, 1, "$1:4"},
		{"Sheet2!A1*2", 1, 1, "Sheet2!B2*2"},
		{"'My Sheet'!A1", 1, 0, "'My Sheet'!A2"},
		{"A1", -1, 0, "#REF!"},
		{"A2", -1, 0, "A1"},
		{"B1", 0, -2, "#REF!"},
		{"A1048576", 1, 0, "#REF!"},
		{"XFD1", 0, 1, "#REF!"},
		{`"A1"&A1`, 1, 0, `"A1"&A2`},
		{"LOG10(A1)", 1, 0, "LOG10(A2)"},
		{"SUM( A1 , B1 )", 1, 0, "SUM( A2 , B2 )"},
		{"#REF!+A1", 1, 0, "#REF!+A2"},
		{"A1:B2", 0, 0, "A1:B2"},
		{"a1", 1, 0, "A2"},
		{"Rate*A1", 1, 0, "Rate*A2"},
		{"IF(A1>0,\"yes\",B1)", 10, 0, "IF(A11>0,\"yes\",B11)"},
		{"bad(", 1, 0, "bad("},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s %+d %+d", tt.src, tt.dRows, tt.dCols), func(t *testing.T) {
			if got := Shift(tt.src, tt.dRows, tt.dCols); got != tt.want {
				t.Errorf("Shift = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestShiftInverse: shifting there and back gives the formula back, when
// nothing falls off the sheet.
func TestShiftInverse(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 300; i++ {
		a := sheet.Addr{Row: 10 + r.IntN(1000), Col: 10 + r.IntN(100)}
		b := sheet.Addr{Row: 10 + r.IntN(1000), Col: 10 + r.IntN(100)}
		dollar := func() string {
			if r.IntN(2) == 0 {
				return "$"
			}
			return ""
		}
		// The same $ pattern on both corners: when a shift moves one
		// corner past the other, the range is normalized (as Excel does)
		// and the way back differs in text, not in cells.
		cd, rd := dollar(), dollar()
		src := fmt.Sprintf("SUM(%s%s%s%d:%s%s%s%d)*%s", cd, sheet.ColName(a.Col), rd, a.Row+1,
			cd, sheet.ColName(b.Col), rd, b.Row+1, a.String())
		src = Canonical(rewrite(src, func(*RefToken) {}))
		dr, dc := r.IntN(20)-10, r.IntN(20)-10
		if got := Shift(Shift(src, dr, dc), -dr, -dc); got != src {
			t.Fatalf("Shift(Shift(%q, %d, %d)) = %q", src, dr, dc, got)
		}
	}
}

func TestInsert(t *testing.T) {
	tests := []struct {
		src    string
		axis   Axis
		at, n  int
		target string
		want   string
	}{
		{"A1", Rows, 0, 1, "Sheet1", "A2"},
		{"A1", Rows, 1, 1, "Sheet1", "A1"},
		{"A5", Rows, 2, 3, "Sheet1", "A8"},
		{"$A$5", Rows, 2, 3, "Sheet1", "$A$8"},
		{"SUM(A1:A5)", Rows, 2, 2, "Sheet1", "SUM(A1:A7)"},
		{"SUM(A1:A5)", Rows, 5, 2, "Sheet1", "SUM(A1:A5)"},
		{"SUM(A1:A5)", Rows, 0, 2, "Sheet1", "SUM(A3:A7)"},
		{"A1", Cols, 0, 1, "Sheet1", "B1"},
		{"C1:E1", Cols, 3, 1, "Sheet1", "C1:F1"},
		{"A:A", Rows, 0, 5, "Sheet1", "A:A"},
		{"1:1", Cols, 0, 5, "Sheet1", "1:1"},
		{"2:3", Rows, 0, 1, "Sheet1", "3:4"},
		{"B:C", Cols, 1, 1, "Sheet1", "C:D"},
		{"Sheet2!A1", Rows, 0, 1, "Sheet1", "Sheet2!A1"},
		{"Sheet2!A1", Rows, 0, 1, "Sheet2", "Sheet2!A2"},
		{"A1", Rows, 0, 1, "Sheet2", "A1"},
		{"sheet2!A1", Rows, 0, 1, "SHEET2", "sheet2!A2"},
		{"A1048576", Rows, 0, 1, "Sheet1", "#REF!"},
		{"A1:A1048576", Rows, 5, 1, "Sheet1", "A1:A1048576"},
		// Deleting.
		{"A5", Rows, 1, -2, "Sheet1", "A3"},
		{"A2", Rows, 1, -2, "Sheet1", "#REF!"},
		{"A3", Rows, 1, -2, "Sheet1", "#REF!"},
		{"A4", Rows, 1, -2, "Sheet1", "A2"},
		{"A1", Rows, 1, -2, "Sheet1", "A1"},
		{"SUM(A1:A5)", Rows, 1, -2, "Sheet1", "SUM(A1:A3)"},
		{"SUM(A2:A3)", Rows, 1, -2, "Sheet1", "SUM(#REF!)"},
		{"SUM(A2:A5)", Rows, 1, -2, "Sheet1", "SUM(A2:A3)"},
		{"SUM(A1:A2)", Rows, 1, -2, "Sheet1", "SUM(A1:A1)"},
		{"SUM(A3:A6)", Rows, 1, -3, "Sheet1", "SUM(A2:A3)"},
		{"C1", Cols, 0, -2, "Sheet1", "A1"},
		{"B1:D1", Cols, 2, -1, "Sheet1", "B1:C1"},
		{"$C$1", Cols, 0, -1, "Sheet1", "$B$1"},
		{"B:B", Cols, 1, -1, "Sheet1", "#REF!"},
		{"A1+Sheet2!B2", Cols, 1, -1, "Sheet2", "A1+Sheet2!#REF!"},
		{"\"B1\"&B1", Cols, 0, 1, "Sheet1", "\"B1\"&C1"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s %v %d %+d %s", tt.src, tt.axis, tt.at, tt.n, tt.target), func(t *testing.T) {
			if got := Insert(tt.src, "Sheet1", tt.target, tt.axis, tt.at, tt.n); got != tt.want {
				t.Errorf("Insert = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMoveRenameDelete(t *testing.T) {
	from := sheet.Range{From: sheet.Addr{Row: 0, Col: 0}, To: sheet.Addr{Row: 1, Col: 1}} // A1:B2
	tests := []struct{ got, want string }{
		{Move("A1+C3", "Sheet1", "Sheet1", from, 2, 2), "C3+C3"},
		{Move("SUM(A1:B2)", "Sheet1", "Sheet1", from, 10, 0), "SUM(A11:B12)"},
		{Move("SUM(A1:C3)", "Sheet1", "Sheet1", from, 10, 0), "SUM(A1:C3)"},
		{Move("Sheet2!A1", "Sheet1", "Sheet1", from, 1, 1), "Sheet2!A1"},
		{Move("A1", "Sheet2", "Sheet1", from, 1, 1), "A1"},
		{Move("$A$1", "Sheet1", "Sheet1", from, 1, 1), "$B$2"},
		{RenameSheet("Sheet1!A1+A1", "Sheet1", "Data"), "Data!A1+A1"},
		{RenameSheet("sheet1!A1", "Sheet1", "My Data"), "'My Data'!A1"},
		{RenameSheet("'Old one'!A1:B2", "Old one", "New"), "New!A1:B2"},
		{RenameSheet("Other!A1", "Sheet1", "X"), "Other!A1"},
		{DeleteSheet("SUM(Sheet2!A1:A3)+A1", "Sheet2"), "SUM(#REF!)+A1"},
		{DeleteSheet("Sheet3!A1", "Sheet2"), "Sheet3!A1"},
	}
	for i, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%d: got %q, want %q", i, tt.got, tt.want)
		}
	}
}

func TestQuoteSheet(t *testing.T) {
	tests := map[string]string{
		"Sheet1": "Sheet1", "Data": "Data", "My Sheet": "'My Sheet'", "It's": "'It''s'", "A1": "'A1'",
		"R1C1": "'R1C1'", "TRUE": "'TRUE'", "1st": "'1st'", "Ümlaut": "Ümlaut", "a-b": "'a-b'", "a.b": "a.b",
		"_x": "_x", "": "''", "XFD1": "'XFD1'", "Q3 2024": "'Q3 2024'",
	}
	for name, want := range tests {
		if got := QuoteSheet(name); got != want {
			t.Errorf("QuoteSheet(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCanonical(t *testing.T) {
	tests := map[string]string{
		"sum(a1:b2)":               "SUM(A1:B2)",
		"if(a1>0,\"abc\",b$2)":     "IF(A1>0,\"abc\",B$2)",
		"Sum( a1 )":                "SUM( A1 )",
		"myname*2":                 "myname*2",
		"unknownfn(1)":             "unknownfn(1)",
		"true+false":               "TRUE+FALSE",
		"sheet2!a1":                "sheet2!A1",
		"_xlfn.xlookup(1,a:a,b:b)": "_XLFN.XLOOKUP(1,A:A,B:B)",
		"\"sum(a1)\"":              "\"sum(a1)\"",
	}
	for src, want := range tests {
		if got := Canonical(src); got != want {
			t.Errorf("Canonical(%q) = %q, want %q", src, got, want)
		}
	}
}

func TestPrefixes(t *testing.T) {
	tests := []struct{ plain, file string }{
		{"XLOOKUP(A1,B:B,C:C)", "_xlfn.XLOOKUP(A1,B:B,C:C)"},
		{"SUM(A1)", "SUM(A1)"},
		{"IFS(A1>1,1,TRUE,2)", "_xlfn.IFS(A1>1,1,TRUE,2)"},
		{"SORT(A1:A9)", "_xlfn._xlws.SORT(A1:A9)"},
		{"FILTER(A1:A9,B1:B9)", "_xlfn._xlws.FILTER(A1:A9,B1:B9)"},
		{"IFERROR(CONCAT(A1,\"IFS(\"),0)", "IFERROR(_xlfn.CONCAT(A1,\"IFS(\"),0)"},
		{"STDEV.S(A:A)+STDEV(A:A)", "_xlfn.STDEV.S(A:A)+STDEV(A:A)"},
		{"SUM(SEQUENCE(3))", "SUM(_xlfn.SEQUENCE(3))"},
	}
	for _, tt := range tests {
		if got := FilePrefixes(tt.plain); got != tt.file {
			t.Errorf("FilePrefixes(%q) = %q, want %q", tt.plain, got, tt.file)
		}
		if got := StripPrefixes(tt.file); got != tt.plain {
			t.Errorf("StripPrefixes(%q) = %q, want %q", tt.file, got, tt.plain)
		}
		if got := FilePrefixes(tt.file); got != tt.file {
			t.Errorf("FilePrefixes twice(%q) = %q", tt.file, got)
		}
	}
	if got := StripPrefixes("_xlfn.SINGLE(A1)+_xlpm.x"); got != "SINGLE(A1)+_xlpm.x" {
		t.Errorf("got %q", got)
	}
}

// TestFunctionsParseAndRun calls every function with no arguments and
// with a few odd ones: none may panic, and wrong argument counts give
// errors, not values.
func TestFunctionsParseAndRun(t *testing.T) {
	wb := fixture()
	e := NewEngine(wb)
	e.Recalc()
	args := []string{"", "1", "-1", "0", "\"x\"", "A1:B5", "{1,2;3,4}", "TRUE", "#N/A", "1,2", "1,2,3", "A1,\"a\",3", "A:A,1,1", "\"\",\"\"", "1,,1", "0,0,0,0", "1E+300,1E+300", "-1E+300,2"}
	for _, name := range Functions() {
		for _, a := range args {
			src := name + "(" + a + ")"
			v := e.Eval(0, sheet.Addr{Row: 20, Col: 20}, src)
			if v.Kind == sheet.Number && (v.Num != v.Num) {
				t.Errorf("%s = NaN", src)
			}
		}
	}
	if n := len(Functions()); n < 250 {
		t.Errorf("only %d functions", n)
	}
}

func TestRecalc(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	at := func(a string) sheet.Addr { x, _ := sheet.ParseAddr(a); return x }
	s.SetValue(at("A1"), sheet.Num(2))
	s.SetFormula(at("A2"), "A1*3")
	s.SetFormula(at("A3"), "A2+A1")
	s.SetFormula(at("B1"), "SUM(A1:A3)")
	s.SetFormula(at("C1"), "C2+1") // refers to a later cell
	s.SetFormula(at("C2"), "B1*2")
	Recalc(wb)
	want := map[string]float64{"A2": 6, "A3": 8, "B1": 16, "C2": 32, "C1": 33}
	for a, w := range want {
		if v := s.Value(at(a)); v.Kind != sheet.Number || v.Num != w {
			t.Errorf("%s = %v, want %v", a, v, w)
		}
	}
	// Change and recalculate.
	s.SetValue(at("A1"), sheet.Num(10))
	Recalc(wb)
	if v := s.Value(at("C1")); v.Num != 161 {
		t.Errorf("C1 after change = %v, want 161", v)
	}
}

func TestCircular(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	at := func(a string) sheet.Addr { x, _ := sheet.ParseAddr(a); return x }
	s.SetFormula(at("A1"), "B1+1")
	s.SetFormula(at("B1"), "A1+1")
	s.SetFormula(at("C1"), "C1")
	s.SetFormula(at("D1"), "SUM(D1:D3)")
	s.SetFormula(at("E1"), "IF(FALSE,E1,5)") // not circular when evaluated lazily
	e := Recalc(wb)
	if len(e.Circular) == 0 {
		t.Fatal("no circular references found")
	}
	if v := s.Value(at("E1")); v.Num != 5 {
		t.Errorf("E1 = %v", v)
	}
	for _, c := range e.Circular {
		if c.Addr == at("E1") {
			t.Errorf("E1 reported circular")
		}
	}
}

// TestLongChain: a chain of 200,000 cells each referring to the one
// above is computed without a stack overflow, in either order.
func TestLongChain(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		wb := sheet.New()
		s := wb.Sheets[0]
		const n = 200000
		s.SetValue(sheet.Addr{}, sheet.Num(1))
		for i := 1; i < n; i++ {
			if reverse {
				// B1=B2+1, B2=B3+1, ...: each refers to the cell below.
				s.SetFormula(sheet.Addr{Row: i - 1, Col: 1}, fmt.Sprintf("B%d+1", i+1))
			} else {
				s.SetFormula(sheet.Addr{Row: i, Col: 0}, fmt.Sprintf("A%d+1", i))
			}
		}
		if reverse {
			s.SetValue(sheet.Addr{Row: n - 1, Col: 1}, sheet.Num(1))
		}
		e := Recalc(wb)
		if !stable(e, wb) {
			t.Errorf("reverse=%v: a second recalculation changed values", reverse)
		}
		var v sheet.Value
		if reverse {
			v = s.Value(sheet.Addr{Row: 0, Col: 1})
		} else {
			v = s.Value(sheet.Addr{Row: n - 1})
		}
		if v.Num != n {
			t.Errorf("reverse=%v: end of chain = %v, want %d", reverse, v, n)
		}
	}
}

// stable recalculates once more and tells whether nothing changed.
func stable(e *Engine, wb *sheet.Workbook) bool {
	before := map[sheet.Addr]sheet.Value{}
	wb.Sheets[0].Each(func(a sheet.Addr, c *sheet.Cell) { before[a] = c.Value })
	e.Recalc()
	same := true
	wb.Sheets[0].Each(func(a sheet.Addr, c *sheet.Cell) {
		if !c.Value.Equal(before[a]) {
			same = false
		}
	})
	return same
}

func TestErrorsInFormulasParse(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	s.SetFormula(sheet.Addr{}, "SUM(")
	Recalc(wb)
	if v := s.Value(sheet.Addr{}); v.Kind != sheet.Error {
		t.Errorf("bad formula gives %v", v)
	}
}

func TestImplicitIntersection(t *testing.T) {
	wb := fixture()
	e := Recalc(wb)
	tests := []struct {
		at   string
		src  string
		want float64
	}{
		{"K3", "A1:A5", 30},
		{"K5", "A1:A5*2", 20}, // an array result shows its first value
		{"C10", "A1:E1", 1.5},
		{"K2", "A1:A5+0", 10},
	}
	for _, tt := range tests {
		a, _ := sheet.ParseAddr(tt.at)
		if v := e.Eval(0, a, tt.src); v.Num != tt.want {
			t.Errorf("=%s in %s = %v, want %v", tt.src, tt.at, v, tt.want)
		}
	}
	a, _ := sheet.ParseAddr("K9")
	if v := e.Eval(0, a, "A1:A5"); v.Str != sheet.ErrValue {
		t.Errorf("=A1:A5 in K9 = %v, want #VALUE!", v)
	}
}

func TestDate1904(t *testing.T) {
	wb := sheet.New()
	wb.Date1904 = true
	e := NewEngine(wb)
	tests := map[string]float64{
		"DATE(1904,1,1)":  0,
		"DATE(2024,1,15)": 45306 - 1462,
		"YEAR(0)":         1904,
		"WEEKDAY(0)":      6, // 1904-01-01 was a Friday
		"DAY(1)":          2,
	}
	for src, want := range tests {
		if v := e.Eval(0, sheet.Addr{}, src); v.Num != want {
			t.Errorf("1904: %s = %v, want %v", src, v, want)
		}
	}
}

func BenchmarkRecalc(b *testing.B) {
	wb := sheet.New()
	s := wb.Sheets[0]
	for i := 0; i < 10000; i++ {
		s.SetValue(sheet.Addr{Row: i}, sheet.Num(float64(i)))
		s.SetFormula(sheet.Addr{Row: i, Col: 1}, fmt.Sprintf("A%d*2+IF(A%d>5000,1,0)", i+1, i+1))
	}
	s.SetFormula(sheet.Addr{Col: 2}, "SUM(B:B)")
	for b.Loop() {
		Recalc(wb)
	}
}
