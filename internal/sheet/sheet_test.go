package sheet

import (
	"math"
	"math/rand/v2"
	"strconv"
	"testing"
)

func TestColName(t *testing.T) {
	tests := map[int]string{0: "A", 1: "B", 25: "Z", 26: "AA", 27: "AB", 51: "AZ", 52: "BA", 701: "ZZ", 702: "AAA", 16383: "XFD"}
	for c, want := range tests {
		if got := ColName(c); got != want {
			t.Errorf("ColName(%d) = %q, want %q", c, got, want)
		}
		if got := ColIndex(want); got != c {
			t.Errorf("ColIndex(%q) = %d, want %d", want, got, c)
		}
	}
	for c := range MaxCols {
		if got := ColIndex(ColName(c)); got != c {
			t.Fatalf("ColIndex(ColName(%d)) = %d", c, got)
		}
	}
	if ColIndex("xfd") != 16383 {
		t.Error("lower case")
	}
	for _, bad := range []string{"", "1", "A1", "XFE", "AAAA", "-"} {
		if ColIndex(bad) >= 0 {
			t.Errorf("ColIndex(%q) = %d, want -1", bad, ColIndex(bad))
		}
	}
}

func TestParseAddr(t *testing.T) {
	good := map[string]Addr{
		"A1": {0, 0}, "B2": {1, 1}, "a1": {0, 0}, "$A$1": {0, 0}, "Z100": {99, 25}, "AA1": {0, 26},
		"XFD1048576": {1048575, 16383}, "$C5": {4, 2}, "C$5": {4, 2},
	}
	for s, want := range good {
		a, ok := ParseAddr(s)
		if !ok || a != want {
			t.Errorf("ParseAddr(%q) = %v %v, want %v", s, a, ok, want)
		}
	}
	for _, s := range []string{"", "A", "1", "A0", "1A", "XFE1", "A1048577", "A1B", "A-1", "$$A1", "A$$1", "A 1", " A1", "A1.5"} {
		if a, ok := ParseAddr(s); ok {
			t.Errorf("ParseAddr(%q) = %v, want failure", s, a)
		}
	}
	r := rand.New(rand.NewPCG(3, 4))
	for range 10000 {
		a := Addr{Row: r.IntN(MaxRows), Col: r.IntN(MaxCols)}
		b, ok := ParseAddr(a.String())
		if !ok || a != b {
			t.Fatalf("round trip %v -> %q -> %v", a, a.String(), b)
		}
	}
}

func TestParseRange(t *testing.T) {
	tests := map[string]string{
		"A1:B2": "A1:B2", "B2:A1": "A1:B2", "A1": "A1", "a1:a1": "A1", "$A$1:$C$3": "A1:C3", "C1:A3": "A1:C3",
	}
	for s, want := range tests {
		r, ok := ParseRange(s)
		if !ok || r.String() != want {
			t.Errorf("ParseRange(%q) = %v %v, want %s", s, r, ok, want)
		}
	}
	for _, s := range []string{"", ":", "A1:", ":B2", "A1:B2:C3", "A1-B2"} {
		if _, ok := ParseRange(s); ok {
			t.Errorf("ParseRange(%q) succeeded", s)
		}
	}
	r, _ := ParseRange("B2:D5")
	if r.Rows() != 4 || r.Cols() != 3 {
		t.Errorf("size %dx%d", r.Rows(), r.Cols())
	}
	for _, c := range []struct {
		a  string
		in bool
	}{{"B2", true}, {"D5", true}, {"C3", true}, {"A1", false}, {"E5", false}, {"B6", false}, {"A3", false}} {
		a, _ := ParseAddr(c.a)
		if r.Contains(a) != c.in {
			t.Errorf("Contains(%s) = %v", c.a, !c.in)
		}
	}
}

func TestSheetCells(t *testing.T) {
	s := NewSheet("Test")
	if s.Len() != 0 {
		t.Fatal("not empty")
	}
	a := Addr{Row: 2, Col: 3}
	s.SetValue(a, Num(5))
	if v := s.Value(a); v.Kind != Number || v.Num != 5 {
		t.Errorf("Value = %v", v)
	}
	if v := s.Value(Addr{}); v.Kind != Empty {
		t.Errorf("empty cell = %v", v)
	}
	s.SetFormula(Addr{Row: 9, Col: 0}, "A1+1")
	if c := s.Cell(Addr{Row: 9}); c == nil || c.Formula != "A1+1" {
		t.Errorf("formula cell = %+v", c)
	}
	if r, c := s.Used(); r != 10 || c != 4 {
		t.Errorf("Used = %d, %d", r, c)
	}
	// A styled empty cell counts for Extent but not for Used.
	s.Set(Addr{Row: 20, Col: 20}, &Cell{Style: 3})
	if r, c := s.Used(); r != 10 || c != 4 {
		t.Errorf("Used with style = %d, %d", r, c)
	}
	if r, c := s.Extent(); r != 21 || c != 21 {
		t.Errorf("Extent = %d, %d", r, c)
	}
	// Setting an empty value on an unstyled cell removes it.
	s.SetValue(a, Value{})
	if s.Cell(a) != nil {
		t.Error("empty cell kept")
	}
	if s.Len() != 2 {
		t.Errorf("Len = %d", s.Len())
	}
	// Clearing the formula keeps the style.
	s.Set(Addr{Row: 20, Col: 20}, &Cell{Style: 3})
	s.SetValue(Addr{Row: 20, Col: 20}, Value{})
	if c := s.Cell(Addr{Row: 20, Col: 20}); c == nil || c.Style != 3 {
		t.Error("styled empty cell lost")
	}
	// Addrs are in row order.
	s2 := NewSheet("x")
	r := rand.New(rand.NewPCG(5, 6))
	for range 1000 {
		s2.SetValue(Addr{Row: r.IntN(100), Col: r.IntN(30)}, Num(1))
	}
	as := s2.Addrs()
	if len(as) != s2.Len() {
		t.Fatalf("Addrs has %d, Len %d", len(as), s2.Len())
	}
	for i := 1; i < len(as); i++ {
		p, q := as[i-1], as[i]
		if p.Row > q.Row || p.Row == q.Row && p.Col >= q.Col {
			t.Fatalf("Addrs out of order: %v before %v", p, q)
		}
	}
}

func TestClone(t *testing.T) {
	wb := New()
	s := wb.Sheets[0]
	s.SetValue(Addr{}, Num(1))
	s.ColWidths[2] = 100
	s.Merges = append(s.Merges, Range{To: Addr{Row: 1, Col: 1}})
	wb.Names["x"] = "Sheet1!A1"
	wb.StyleID(Style{Bold: true})
	c := wb.Clone()
	c.Sheets[0].SetValue(Addr{}, Num(2))
	c.Sheets[0].ColWidths[2] = 50
	c.Sheets[0].Merges[0].To.Row = 9
	c.Names["x"] = "changed"
	c.Styles[1].Bold = false
	if s.Value(Addr{}).Num != 1 || s.ColWidth(2) != 100 || s.Merges[0].To.Row != 1 || wb.Names["x"] != "Sheet1!A1" || !wb.Styles[1].Bold {
		t.Error("clone shares state with the original")
	}
}

func TestWorkbook(t *testing.T) {
	wb := New()
	if len(wb.Sheets) != 1 || wb.Sheets[0].Name != "Sheet1" {
		t.Fatalf("New: %v", wb.Sheets)
	}
	s2 := wb.AddSheet()
	if s2.Name != "Sheet2" {
		t.Errorf("AddSheet = %s", s2.Name)
	}
	wb.Sheets[0].Name = "Data"
	if s3 := wb.AddSheet(); s3.Name != "Sheet1" {
		t.Errorf("free name = %s", s3.Name)
	}
	if wb.Sheet("data") == nil || wb.SheetIndex("SHEET2") != 1 || wb.SheetIndex("nope") != -1 {
		t.Error("lookup by name is not case-insensitive")
	}
	// Styles are deduplicated; 0 is the default.
	bold := Style{Bold: true}
	i := wb.StyleID(bold)
	if i == 0 || wb.StyleID(bold) != i || wb.StyleID(Style{}) != 0 {
		t.Errorf("StyleID: %d %d", i, wb.StyleID(bold))
	}
	j := wb.StyleID(Style{Bold: true, Italic: true})
	if j == i {
		t.Error("different styles share an id")
	}
	if wb.Style(i) != bold || wb.Style(99) != (Style{}) || wb.Style(-1) != (Style{}) {
		t.Error("Style lookup")
	}
	// Styles appended directly (as file readers do) are found too.
	wb.Styles = append(wb.Styles, Style{Size: 20})
	if wb.StyleID(Style{Size: 20}) != len(wb.Styles)-1 {
		t.Error("style added by append not found")
	}
	empty := NewEmpty()
	if len(empty.Sheets) != 0 || empty.StyleID(Style{}) != 0 {
		t.Error("NewEmpty")
	}
}

func TestValidSheetName(t *testing.T) {
	for _, n := range []string{"Sheet1", "My data", "Ümlaut", "a", "1", "x'y", "Q1 (2024)", "1234567890123456789012345678901"} {
		if !ValidSheetName(n) {
			t.Errorf("%q should be valid", n)
		}
	}
	for _, n := range []string{"", "a:b", "a/b", `a\b`, "a?", "a*", "[x]", "'x", "x'", "12345678901234567890123456789012"} {
		if ValidSheetName(n) {
			t.Errorf("%q should be invalid", n)
		}
	}
}

func TestFormatGeneral(t *testing.T) {
	tests := map[float64]string{
		0: "0", 1: "1", -1: "-1", 0.5: "0.5", 1.0 / 3: "0.333333333333333", 2.0 / 3: "0.666666666666667",
		0.1 + 0.2: "0.3", 100: "100", 1e14: "100000000000000", 1e15: "1E+15", 1.5e15: "1.5E+15",
		123456789012345: "123456789012345", 1e-9: "0.000000001", 1e-10: "1E-10", 1.23e-10: "1.23E-10",
		-1e20: "-1E+20", 1e100: "1E+100", 1e-100: "1E-100", math.MaxFloat64: "1.79769313486232E+308",
		1234.5678: "1234.5678", 3.14159265358979: "3.14159265358979", 0.000123: "0.000123",
		45306.5729166667: "45306.5729166667",
	}
	for f, want := range tests {
		if got := FormatGeneral(f); got != want {
			t.Errorf("FormatGeneral(%v) = %q, want %q", f, got, want)
		}
	}
	// What General shows reads back to the value rounded to 15 digits.
	r := rand.New(rand.NewPCG(7, 8))
	for range 20000 {
		f := (r.Float64() - 0.5) * math.Pow(10, float64(r.IntN(40)-20))
		s := FormatGeneral(f)
		back, ok := ParseNumber(s)
		if !ok {
			t.Fatalf("FormatGeneral(%v) = %q does not parse", f, s)
		}
		want, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 15, 64), 64)
		if back != want {
			t.Fatalf("FormatGeneral(%v) = %q reads back as %v, want %v", f, s, back, want)
		}
	}
}

func TestParseNumber(t *testing.T) {
	good := map[string]float64{"0": 0, "1": 1, "-1": -1, "+1": 1, "1.5": 1.5, ".5": 0.5, "1e3": 1000, "1E-3": 0.001, " 7 ": 7, "1.": 1}
	for s, want := range good {
		if f, ok := ParseNumber(s); !ok || f != want {
			t.Errorf("ParseNumber(%q) = %v %v", s, f, ok)
		}
	}
	for _, s := range []string{"", "abc", "1,000", "$1", "1%", "Inf", "NaN", "0x10", "1e999", "1_000", "--1", "1e", "."} {
		if f, ok := ParseNumber(s); ok {
			t.Errorf("ParseNumber(%q) = %v", s, f)
		}
	}
}

func TestValue(t *testing.T) {
	if !Num(1).Equal(Num(1)) || Num(1).Equal(Str("1")) || !Str("a").Equal(Str("a")) || Boolean(true).Equal(Num(1)) {
		t.Error("Equal")
	}
	if !Err(ErrNA).IsError() || Num(0).IsError() || !(Value{}).IsEmpty() {
		t.Error("predicates")
	}
	tests := map[string]Value{"1.5": Num(1.5), "abc": Str("abc"), "TRUE": Boolean(true), "FALSE": Boolean(false), "#N/A": Err(ErrNA), "": {}}
	for want, v := range tests {
		if v.String() != want {
			t.Errorf("String() = %q, want %q", v.String(), want)
		}
	}
	if len(ErrorCodes) < 8 {
		t.Error("error codes")
	}
}

func TestStyle(t *testing.T) {
	var s Style
	if !s.IsDefault() || s.FontName() != DefaultFont || s.FontSize() != DefaultSize {
		t.Error("default style")
	}
	s.Font, s.Size = "Arial", 14
	if s.IsDefault() || s.FontName() != "Arial" || s.FontSize() != 14 {
		t.Error("custom font")
	}
}

func BenchmarkSetValue(b *testing.B) {
	for b.Loop() {
		s := NewSheet("x")
		for i := range 10000 {
			s.SetValue(Addr{Row: i / 10, Col: i % 10}, Num(float64(i)))
		}
	}
}
