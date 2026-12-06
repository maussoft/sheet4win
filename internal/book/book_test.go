package book

import (
	"errors"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/csvio"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

func TestFormatOf(t *testing.T) {
	tests := []struct {
		path string
		data string
		want Format
	}{
		{"a.xlsx", "", XLSX},
		{"a.XLSX", "", XLSX},
		{"a.xlsm", "", XLSX},
		{"a.csv", "a,b", CSV},
		{"a.txt", "a,b", CSV},
		{"a", "", CSV},
		{"a.tsv", "", TSV},
		{"a.tab", "", TSV},
		{"a.numbers", "", Numbers},
		{"a.numbers", "PK\x03\x04Index/Document.iwa", Numbers},
		{"renamed.csv", "PK\x03\x04[Content_Types].xml", XLSX},
		{"renamed.xlsx", "PK\x03\x04Index/Document.iwa", Numbers},
	}
	for _, tt := range tests {
		if got := FormatOf(tt.path, []byte(tt.data)); got != tt.want {
			t.Errorf("FormatOf(%q) = %s, want %s", tt.path, got, tt.want)
		}
	}
	if !XLSX.Writable() || !CSV.Writable() || Numbers.Writable() {
		t.Error("Writable")
	}
}

func TestReadCSV(t *testing.T) {
	data := "Name,Amount,Date,Share,Code,Formula\r\nApples,\"1,200.50\",2024-01-15,12%,007,=SUM(B2:B3)\r\nPears,-3,1/2/2024,1.25%,+31,x\r\n"
	d, err := Read("/tmp/my fruit:list.csv", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	s := d.WB.Sheets[0]
	if s.Name != "my fruit_list" {
		t.Errorf("sheet name %q", s.Name)
	}
	at := func(a string) sheet.Addr { x, _ := sheet.ParseAddr(a); return x }
	tests := map[string]string{
		"A1": "Name", "B2": "1,200.50", "C2": "2024-01-15", "D2": "12%", "E2": "007", "F2": "=SUM(B2:B3)",
		"B3": "-3", "C3": "1/2/2024", "D3": "1.25%", "E3": "+31",
	}
	for a, want := range tests {
		if got := Shown(d.WB, *s.Cell(at(a))); got != want {
			t.Errorf("%s shows %q, want %q", a, got, want)
		}
	}
	if v := s.Value(at("B2")); v.Kind != sheet.Number || v.Num != 1200.5 {
		t.Errorf("B2 = %v", v)
	}
	if v := s.Value(at("C2")); v.Num != 45306 {
		t.Errorf("C2 = %v", v)
	}
	if c := s.Cell(at("F2")); c.Formula != "" || c.Value.Kind != sheet.Text {
		t.Errorf("a formula in CSV is text: %+v", c)
	}
	if d.CSV.Delimiter != ',' || d.CSV.LineEnding != "\r\n" {
		t.Errorf("info %+v", d.CSV)
	}
	// Saving gives the same text back (with a BOM, as Excel writes).
	out, err := Write(d.WB, CSV, 0, d.CSV)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimPrefix(string(out), "\ufeff"); got != data {
		t.Errorf("round trip:\n%q\nwant\n%q", got, data)
	}
}

func TestCSVConventions(t *testing.T) {
	// A semicolon file without a BOM and with LF is saved the same way.
	d, err := Read("x.csv", []byte("a;b\n1;2\n"))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := Write(d.WB, CSV, 0, d.CSV)
	if string(out) != "a;b\n1;2\n" {
		t.Errorf("got %q", out)
	}
	// TSV.
	d, _ = Read("x.tsv", []byte("a,b\tc\n"))
	if v := d.WB.Sheets[0].Value(sheet.Addr{}); v.Str != "a,b" {
		t.Errorf("TSV split on a comma: %v", v)
	}
	out, _ = Write(d.WB, TSV, 0, d.CSV)
	if string(out) != "\ufeffa,b\tc\r\n" && string(out) != "a,b\tc\n" {
		t.Errorf("TSV out %q", out)
	}
	// A new workbook saved as CSV: UTF-8 with BOM and CRLF.
	wb := sheet.New()
	wb.Sheets[0].SetValue(sheet.Addr{}, sheet.Str("é"))
	out, _ = Write(wb, CSV, 0, csvio.Info{})
	if string(out) != "\ufeffé\r\n" {
		t.Errorf("new CSV %q", out)
	}
}

func TestWriteCSVShown(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	s.SetValue(sheet.Addr{}, sheet.Num(1234.5678))
	s.Set(sheet.Addr{Col: 1}, &sheet.Cell{Value: sheet.Num(1234.5678), Style: wb.StyleID(sheet.Style{NumFmt: "#,##0.00"})})
	s.Set(sheet.Addr{Col: 2}, &sheet.Cell{Value: sheet.Num(45306), Style: wb.StyleID(sheet.Style{NumFmt: "yyyy-mm-dd"})})
	s.Set(sheet.Addr{Col: 3}, &sheet.Cell{Value: sheet.Num(5), Style: wb.StyleID(sheet.Style{NumFmt: "$#,##0_);($#,##0)"})})
	s.Set(sheet.Addr{Col: 4}, &sheet.Cell{Formula: "A1*2", Value: sheet.Num(2469.1356)})
	s.SetValue(sheet.Addr{Col: 5}, sheet.Boolean(true))
	s.SetValue(sheet.Addr{Col: 6}, sheet.Err(sheet.ErrDiv0))
	s.SetValue(sheet.Addr{Col: 7}, sheet.Num(1e20))
	out, _ := Write(wb, CSV, 0, csvio.Info{Encoding: "UTF8", LineEnding: "\n"})
	want := "1234.5678,\"1,234.57\",2024-01-15,$5,2469.1356,TRUE,#DIV/0!,1E+20\n"
	if string(out) != want {
		t.Errorf("got  %q\nwant %q", out, want)
	}
	// The other sheets are not written.
	wb.AddSheet().SetValue(sheet.Addr{}, sheet.Str("second"))
	out, _ = Write(wb, CSV, 1, csvio.Info{Encoding: "UTF8"})
	if string(out) != "second\r\n" {
		t.Errorf("sheet 2: %q", out)
	}
	if _, err := Write(wb, Numbers, 0, csvio.Info{}); err == nil {
		t.Error("wrote Numbers")
	}
}

func TestXLSXRoundTrip(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	s.SetValue(sheet.Addr{}, sheet.Num(2))
	s.SetFormula(sheet.Addr{Col: 1}, "A1*21")
	s.SetFormula(sheet.Addr{Col: 2}, "XLOOKUP(2,A1:A1,B1:B1)")
	wb.AddSheet().SetFormula(sheet.Addr{}, "Sheet1!B1+1")
	Recalc(wb)
	data, err := Write(wb, XLSX, 0, csvio.Info{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Read("x.xlsx", data)
	if err != nil {
		t.Fatal(err)
	}
	if d.Format != XLSX || len(d.WB.Sheets) != 2 {
		t.Fatalf("read back %s with %d sheets", d.Format, len(d.WB.Sheets))
	}
	if v := d.WB.Sheets[0].Value(sheet.Addr{Col: 1}); v.Num != 42 {
		t.Errorf("B1 = %v", v)
	}
	if v := d.WB.Sheets[0].Value(sheet.Addr{Col: 2}); v.Num != 42 {
		t.Errorf("C1 = %v", v)
	}
	if v := d.WB.Sheets[1].Value(sheet.Addr{}); v.Num != 43 {
		t.Errorf("Sheet2!A1 = %v", v)
	}
}

func TestRecalcKeepsUnknown(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	s.Set(sheet.Addr{}, &sheet.Cell{Formula: "NOSUCHFUNC(1)", Value: sheet.Num(7)})
	s.Set(sheet.Addr{Col: 1}, &sheet.Cell{Formula: "A1*2", Value: sheet.Num(0)})
	s.Set(sheet.Addr{Col: 2}, &sheet.Cell{Formula: "NOSUCHFUNC(2)"})
	Recalc(wb)
	if v := s.Value(sheet.Addr{}); v.Num != 7 {
		t.Errorf("unknown function lost the stored value: %v", v)
	}
	if v := s.Value(sheet.Addr{Col: 1}); v.Num != 0 && v.Num != 14 {
		t.Errorf("B1 = %v", v)
	}
	if v := s.Value(sheet.Addr{Col: 2}); v.Str != sheet.ErrName {
		t.Errorf("no stored value: %v", v)
	}
}

func TestReadErrors(t *testing.T) {
	if _, err := Read("x.numbers", []byte("PK\x03\x04Index/x")); !errors.Is(err, ErrNumbers) {
		t.Errorf("numbers: %v", err)
	}
	if _, err := Read("x.xlsx", []byte("not a zip")); err == nil {
		t.Error("bad xlsx read")
	}
	d, err := Read("empty.csv", nil)
	if err != nil || len(d.WB.Sheets) != 1 || d.WB.Sheets[0].Len() != 0 {
		t.Errorf("empty CSV: %v", err)
	}
}

func TestLossy(t *testing.T) {
	wb := sheet.New()
	if Lossy(wb, CSV) != nil {
		t.Error("an empty workbook loses nothing")
	}
	wb.Sheets[0].Set(sheet.Addr{}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(sheet.Style{NumFmt: "0.00"})})
	if Lossy(wb, CSV) != nil {
		t.Error("a number format is kept in CSV (as shown)")
	}
	wb.Sheets[0].ColWidths[0] = 90
	if Lossy(wb, CSV) != nil {
		t.Error("column widths do not warrant a warning (sheet4win widens CSV columns itself)")
	}
	wb.Sheets[0].Merges = append(wb.Sheets[0].Merges, sheet.Range{To: sheet.Addr{Col: 1}})
	if got := Lossy(wb, TSV); len(got) != 1 {
		t.Errorf("merged cells: Lossy = %v", got)
	}
	wb.Sheets[0].Merges = nil
	wb.Sheets[0].SetFormula(sheet.Addr{Row: 1}, "1+1")
	wb.Sheets[0].Set(sheet.Addr{Row: 2}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(sheet.Style{Bold: true})})
	wb.AddSheet()
	if got := Lossy(wb, CSV); len(got) != 3 {
		t.Errorf("Lossy = %v", got)
	}
	if Lossy(wb, XLSX) != nil {
		t.Error("xlsx loses nothing")
	}
}

func TestSheetNameFor(t *testing.T) {
	tests := map[string]string{
		"data.csv": "data", "/a/b/Q1 [draft].csv": "Q1 _draft_", ".csv": "Sheet1",
		"a-very-long-file-name-that-goes-on-and-on.csv": "a-very-long-file-name-that-goes",
	}
	for p, want := range tests {
		if got := SheetNameFor(p); got != want {
			t.Errorf("SheetNameFor(%q) = %q, want %q", p, got, want)
		}
	}
	_ = xlsx.SheetName
}
