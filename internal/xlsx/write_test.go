package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

func TestRoundTrip(t *testing.T) {
	a := func(ref string) sheet.Addr {
		x, _ := sheet.ParseAddr(ref)
		return x
	}
	tests := []struct {
		name  string
		build func(wb *sheet.Workbook, s *sheet.Sheet)
	}{
		{"empty", func(wb *sheet.Workbook, s *sheet.Sheet) {}},
		{"number", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(a("A1"), sheet.Num(42)) }},
		{"negative zero", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(a("A1"), sheet.Num(math.Copysign(0, -1))) }},
		{"tiny", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(a("A1"), sheet.Num(5e-324)) }},
		{"huge", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(a("A1"), sheet.Num(math.MaxFloat64)) }},
		{"precise", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(a("A1"), sheet.Num(0.1+0.2)) }},
		{"text", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(a("B2"), sheet.Str("hello")) }},
		{"empty text", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(a("B2"), sheet.Str("")) }},
		{"shared text", func(wb *sheet.Workbook, s *sheet.Sheet) {
			for i := 0; i < 10; i++ {
				s.SetValue(sheet.Addr{Row: i}, sheet.Str("same"))
			}
		}},
		{"bools", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.SetValue(a("A1"), sheet.Boolean(true))
			s.SetValue(a("A2"), sheet.Boolean(false))
		}},
		{"errors", func(wb *sheet.Workbook, s *sheet.Sheet) {
			for i, e := range sheet.ErrorCodes {
				s.SetValue(sheet.Addr{Row: i}, sheet.Err(e))
			}
		}},
		{"formula number", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: "1+1", Value: sheet.Num(2)})
		}},
		{"formula text", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: `"a"&"b"`, Value: sheet.Str("ab")})
		}},
		{"formula text spaces", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: `" x "`, Value: sheet.Str(" x ")})
		}},
		{"formula empty text", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: `""`, Value: sheet.Str("")})
		}},
		{"formula bool", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: "1>2", Value: sheet.Boolean(false)})
		}},
		{"formula error", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: "NA()", Value: sheet.Err(sheet.ErrNA)})
		}},
		{"formula no value", func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetFormula(a("A1"), "NOW()") }},
		{"formula escapes", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: `IF(A2<>"<&>",1,0)`, Value: sheet.Num(1)})
		}},
		{"formula new functions", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("A1"), &sheet.Cell{Formula: `XLOOKUP(1,B:B,C:C)+SUM(FILTER(D:D,E:E>0))`, Value: sheet.Num(1)})
		}},
		{"styled empty", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(a("C3"), &sheet.Cell{Style: wb.StyleID(sheet.Style{Fill: "FF0000"})})
		}},
		{"many styles", func(wb *sheet.Workbook, s *sheet.Sheet) {
			for i := 0; i < 50; i++ {
				st := sheet.Style{Size: float64(8 + i%10), Bold: i%2 == 0, Fill: fmt.Sprintf("%02X%02X%02X", i*5, 255-i*5, i), NumFmt: fmt.Sprintf("0.%s", strings.Repeat("0", i%6+1))}
				s.Set(sheet.Addr{Row: i}, &sheet.Cell{Value: sheet.Num(float64(i)), Style: wb.StyleID(st)})
			}
		}},
		{"widths", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.ColWidths[0], s.ColWidths[1], s.ColWidths[2], s.ColWidths[5] = 10, 10, 200, 3
		}},
		{"width last column", func(wb *sheet.Workbook, s *sheet.Sheet) { s.ColWidths[sheet.MaxCols-1] = 30 }},
		{"heights", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.RowHeights[0], s.RowHeights[9], s.RowHeights[100] = 30, 0, 409.5
		}},
		{"hidden", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.HiddenCols[2], s.HiddenCols[3], s.HiddenRows[4] = true, true, true
			s.ColWidths[3] = 30
		}},
		{"merges", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Merges = []sheet.Range{{From: a("A1"), To: a("B2")}, {From: a("D1"), To: a("D9")}}
			s.SetValue(a("A1"), sheet.Str("merged"))
		}},
		{"frozen rows", func(wb *sheet.Workbook, s *sheet.Sheet) { s.FrozenRows = 1 }},
		{"frozen cols", func(wb *sheet.Workbook, s *sheet.Sheet) { s.FrozenCols = 3 }},
		{"frozen both", func(wb *sheet.Workbook, s *sheet.Sheet) { s.FrozenRows, s.FrozenCols = 2, 2 }},
		{"names", func(wb *sheet.Workbook, s *sheet.Sheet) {
			wb.Names["Total"] = "Sheet1!$A$1"
			wb.Names["Sheet1!Local"] = "Sheet1!$B$1"
			wb.Names["Tax"] = "0.21"
			wb.Names["Joined"] = `CONCAT("a","b")`
		}},
		{"date1904", func(wb *sheet.Workbook, s *sheet.Sheet) { wb.Date1904 = true }},
		{"sheets", func(wb *sheet.Workbook, s *sheet.Sheet) {
			for _, n := range []string{"Two", "Drie & <vier>", "Ünï", "it's quoted"} {
				ns := sheet.NewSheet(n)
				ns.SetValue(a("A1"), sheet.Str(n))
				wb.Sheets = append(wb.Sheets, ns)
			}
		}},
		{"far cell", func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.SetValue(sheet.Addr{Row: sheet.MaxRows - 1, Col: sheet.MaxCols - 1}, sheet.Num(1))
		}},
		{"sparse", func(wb *sheet.Workbook, s *sheet.Sheet) {
			for i := 0; i < 100; i++ {
				s.SetValue(sheet.Addr{Row: i * 997 % 5000, Col: i * 31 % 300}, sheet.Num(float64(i)))
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wb := sheet.New()
			tt.build(wb, wb.Sheets[0])
			got := roundTrip(t, wb)
			for _, d := range compareBooks(got, wb, compareOpts{}) {
				t.Error(d)
			}
		})
	}
}

func TestTextRoundTrip(t *testing.T) {
	texts := []string{
		"", " ", "  ", "\t", "\n", "a\nb", "a\r\nb", "a\rb", "\r", " lead", "trail ", "\ttab", "nl\n",
		"<tag>", "&amp;", `"quoted"`, "'single'", "]]>", "a\x00b", "\x01\x02\x03", "\x1f", "bell\a",
		"_x0041_", "_x005F_", "__x0041__", "_x004", "_xZZZZ_", "x_x0001_x", "_X0041_",
		"é", "日本語", "🎉", "\u200b", "\uFEFF", "\uFFFE", "\uFFFF", "\u0085", "\u2028",
		"=SUM(A1)", "007", "TRUE", "#N/A", strings.Repeat("x", 1000), strings.Repeat("ab ", 5000),
	}
	for i, txt := range texts {
		t.Run(fmt.Sprintf("%d:%q", i, txt[:min(len(txt), 12)]), func(t *testing.T) {
			wb := sheet.New()
			wb.Sheets[0].SetValue(sheet.Addr{}, sheet.Str(txt))
			wb.Sheets[0].Set(sheet.Addr{Col: 1}, &sheet.Cell{Formula: `"x"`, Value: sheet.Str(txt)})
			wb.Sheets[0].Name = SheetName(txt, "Sheet1")
			got := roundTrip(t, wb)
			want := strings.ToValidUTF8(txt, "\uFFFD")
			for _, a := range []sheet.Addr{{}, {Col: 1}} {
				if v := got.Sheets[0].Value(a); v.Str != want || v.Kind != sheet.Text {
					t.Errorf("%s: got %s, want %q", a, show(v), want)
				}
			}
		})
	}
}

func TestLongText(t *testing.T) {
	long := strings.Repeat("é", maxText+10)
	wb := sheet.New()
	wb.Sheets[0].SetValue(sheet.Addr{}, sheet.Str(long))
	wb.Sheets[0].SetValue(sheet.Addr{Row: 1}, sheet.Str(strings.Repeat("a", maxText-1)+"🎉"))
	got := roundTrip(t, wb)
	if n := len([]rune(got.Sheets[0].Value(sheet.Addr{}).Str)); n != maxText {
		t.Errorf("long text has %d characters, want %d", n, maxText)
	}
	// A surrogate pair is not split.
	if s := got.Sheets[0].Value(sheet.Addr{Row: 1}).Str; s != strings.Repeat("a", maxText-1) {
		t.Errorf("text with an emoji at the limit: %d bytes", len(s))
	}
}

func TestSheetName(t *testing.T) {
	tests := map[string]string{
		"Sheet1": "Sheet1", "": "F", "a:b": "a_b", `a\b/c?d*e[f]g`: "a_b_c_d_e_f_g", "'quoted'": "quoted",
		"it's": "it's", "''": "F", strings.Repeat("x", 40): strings.Repeat("x", 31),
		strings.Repeat("é", 40): strings.Repeat("é", 31), "a\x00b": "ab", "tab\there": "tab\there",
		strings.Repeat("x", 30) + "'y": strings.Repeat("x", 30),
	}
	for in, want := range tests {
		t.Run(in, func(t *testing.T) {
			if got := SheetName(in, "F"); got != want {
				t.Errorf("SheetName(%q) = %q, want %q", in, got, want)
			}
		})
	}
	wb := sheet.New()
	for _, n := range []string{"sheet1", "SHEET1", "x:y", "x_y", strings.Repeat("z", 35), strings.Repeat("z", 31)} {
		wb.Sheets = append(wb.Sheets, sheet.NewSheet(n))
	}
	got := sheetNames(wb)
	want := []string{"Sheet1", "sheet1 (2)", "SHEET1 (3)", "x_y", "x_y (2)", strings.Repeat("z", 31), strings.Repeat("z", 27) + " (2)"}
	for i := range want {
		t.Run(fmt.Sprintf("unique%d", i), func(t *testing.T) {
			if got[i] != want[i] {
				t.Errorf("name %d = %q, want %q", i, got[i], want[i])
			}
		})
	}
}

func TestValidName(t *testing.T) {
	tests := map[string]bool{
		"Total": true, "_private": true, `\back`: true, "a.b": true, "Rate2024": true, "Ünï": true, "_xlnm.Print_Area": true,
		"": false, "1abc": false, "A1": false, "XFD1": false, "R": false, "c": false, "has space": false, "a-b": false,
		"a!b": false, strings.Repeat("n", 256): false, "AB": true, "A1B": true,
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			if got := validName(name); got != want {
				t.Errorf("validName(%q) = %v, want %v", name, got, want)
			}
		})
	}
}

func TestWriteDetails(t *testing.T) {
	part := func(t *testing.T, wb *sheet.Workbook, name string) string {
		t.Helper()
		data, err := Write(wb)
		if err != nil {
			t.Fatal(err)
		}
		p, err := openPackage(data)
		if err != nil {
			t.Fatal(err)
		}
		b, err := p.read(name)
		if err != nil || b == nil {
			t.Fatalf("no part %s: %v", name, err)
		}
		return string(b)
	}
	one := func(f func(wb *sheet.Workbook, s *sheet.Sheet)) *sheet.Workbook {
		wb := sheet.New()
		f(wb, wb.Sheets[0])
		return wb
	}
	tests := []struct {
		name, part string
		wb         *sheet.Workbook
		want       []string // substrings
		not        []string
	}{
		{"xlfn prefix", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(sheet.Addr{}, &sheet.Cell{Formula: "CONCAT(A2,B2)", Value: sheet.Str("x")})
		}), []string{`<f>_xlfn.CONCAT(A2,B2)</f>`, `t="str"`}, nil},
		{"xlws prefix", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(sheet.Addr{}, &sheet.Cell{Formula: "SORT(A2:A9)", Value: sheet.Num(1)})
		}), []string{`<f>_xlfn._xlws.SORT(A2:A9)</f>`}, nil},
		{"leading = dropped", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(sheet.Addr{}, &sheet.Cell{Formula: "=1+1", Value: sheet.Num(2)})
		}), []string{`<f>1+1</f><v>2</v>`}, nil},
		{"recalc when no value", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetFormula(sheet.Addr{}, "1+1") }),
			[]string{`fullCalcOnLoad="1"`}, nil},
		{"no recalc with values", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(sheet.Addr{}, &sheet.Cell{Formula: "1+1", Value: sheet.Num(2)})
		}), nil, []string{"calcPr"}},
		{"preserve spaces", "xl/sharedStrings.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{}, sheet.Str(" x")) }),
			[]string{`<t xml:space="preserve"> x</t>`}, nil},
		{"no preserve needed", "xl/sharedStrings.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{}, sheet.Str("a b")) }),
			[]string{`<t>a b</t>`}, []string{"preserve"}},
		{"control escaped", "xl/sharedStrings.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{}, sheet.Str("a\x01b\x00")) }),
			[]string{`a_x0001_b_x0000_`}, nil},
		{"CR as reference", "xl/sharedStrings.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{}, sheet.Str("a\r\nb")) }),
			[]string{"a&#13;\nb"}, nil},
		{"shared string counts", "xl/sharedStrings.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.SetValue(sheet.Addr{}, sheet.Str("x"))
			s.SetValue(sheet.Addr{Row: 1}, sheet.Str("x"))
			s.SetValue(sheet.Addr{Row: 2}, sheet.Str("y"))
		}), []string{`count="3" uniqueCount="2"`}, nil},
		{"sheet name escaped", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.Name = `a&"b"<c>` }),
			[]string{`name="a&amp;&quot;b&quot;&lt;c&gt;"`}, nil},
		{"date1904", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { wb.Date1904 = true }),
			[]string{`<workbookPr date1904="1"/>`}, nil},
		{"local name", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { wb.Names["Sheet1!X"] = "Sheet1!$A$1" }),
			[]string{`<definedName name="X" localSheetId="0">Sheet1!$A$1</definedName>`}, nil},
		{"name of missing sheet dropped", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { wb.Names["Nope!X"] = "1" }),
			nil, []string{"definedName"}},
		{"invalid name dropped", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { wb.Names["A1"] = "1" }),
			nil, []string{"definedName"}},
		{"global built-in name dropped", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { wb.Names["_xlnm.Print_Area"] = "Sheet1!$A$1" }),
			nil, []string{"definedName"}},
		{"empty name dropped", "xl/workbook.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { wb.Names["Empty"] = " " }),
			nil, []string{"definedName"}},
		{"font size clamped", "xl/styles.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(sheet.Addr{}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(sheet.Style{Size: 1000})})
			s.Set(sheet.Addr{Row: 1}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(sheet.Style{Size: 0.5})})
		}), []string{`<sz val="409"/>`, `<sz val="1"/>`}, nil},
		{"dimension", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{Row: 4, Col: 2}, sheet.Num(1)) }),
			[]string{`<dimension ref="A1:C5"/>`}, nil},
		{"empty dimension", "xl/worksheets/sheet1.xml", sheet.New(), []string{`<dimension ref="A1"/>`, `tabSelected="1"`}, []string{"<cols>", "<row"}},
		{"frozen pane", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.FrozenRows, s.FrozenCols = 1, 2 }),
			[]string{`<pane xSplit="2" ySplit="1" topLeftCell="C2" activePane="bottomRight" state="frozen"/>`}, nil},
		{"col runs", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.ColWidths[0], s.ColWidths[1], s.ColWidths[2], s.ColWidths[4] = 48, 48, 48, 48
		}), []string{`<col min="1" max="3" width="9.140625" customWidth="1"/><col min="5" max="5"`}, nil},
		{"row attributes", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.RowHeights[1] = 20.5
			s.HiddenRows[1] = true
		}), []string{`<row r="2" ht="20.5" customHeight="1" hidden="1"/>`}, nil},
		{"overlapping merges dropped", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Merges = []sheet.Range{
				{From: sheet.Addr{}, To: sheet.Addr{Row: 1, Col: 1}},
				{From: sheet.Addr{Row: 1, Col: 1}, To: sheet.Addr{Row: 2, Col: 2}},
				{From: sheet.Addr{Row: 5}, To: sheet.Addr{Row: 5}},
				{From: sheet.Addr{Row: 9, Col: 1}, To: sheet.Addr{Row: 8, Col: 0}},
			}
		}), []string{`<mergeCells count="2"><mergeCell ref="A1:B2"/><mergeCell ref="A9:B10"/></mergeCells>`}, nil},
		{"NaN is #NUM!", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{}, sheet.Num(math.NaN())) }),
			[]string{`t="e"><v>#NUM!</v>`}, nil},
		{"unknown error code", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{}, sheet.Err("#OOPS")) }),
			[]string{`<v>#VALUE!</v>`}, nil},
		{"bad style index", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(sheet.Addr{}, &sheet.Cell{Value: sheet.Num(1), Style: 99})
		}), []string{`<c r="A1"><v>1</v></c>`}, nil},
		{"big number exponent", "xl/worksheets/sheet1.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) { s.SetValue(sheet.Addr{}, sheet.Num(1e20)) }),
			[]string{`<v>1E+20</v>`}, nil},
		{"custom numfmt ids", "xl/styles.xml", one(func(wb *sheet.Workbook, s *sheet.Sheet) {
			s.Set(sheet.Addr{}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(sheet.Style{NumFmt: "0.000"})})
			s.Set(sheet.Addr{Row: 1}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(sheet.Style{NumFmt: `"a"0`})})
			s.Set(sheet.Addr{Row: 2}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(sheet.Style{NumFmt: "0%"})})
		}), []string{`<numFmt numFmtId="164" formatCode="0.000"/><numFmt numFmtId="165" formatCode="&quot;a&quot;0"/>`, `numFmtId="9"`}, nil},
		{"mandatory fills", "xl/styles.xml", sheet.New(),
			[]string{`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>`,
				`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>`}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := part(t, tt.wb, tt.part)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("%s lacks %s:\n%s", tt.part, w, got)
				}
			}
			for _, n := range tt.not {
				if strings.Contains(got, n) {
					t.Errorf("%s has %s:\n%s", tt.part, n, got)
				}
			}
		})
	}
	if _, err := Write(sheet.NewEmpty()); err == nil {
		t.Error("a workbook without sheets is written")
	}
	if _, err := Write(nil); err == nil {
		t.Error("a nil workbook is written")
	}
}

// worksheetOrder is the order of the children of <worksheet> in the
// schema; Excel repairs files that break it.
var worksheetOrder = []string{"sheetPr", "dimension", "sheetViews", "sheetFormatPr", "cols", "sheetData", "sheetCalcPr",
	"sheetProtection", "protectedRanges", "scenarios", "autoFilter", "sortState", "dataConsolidate", "customSheetViews",
	"mergeCells", "phoneticPr", "conditionalFormatting", "dataValidations", "hyperlinks", "printOptions", "pageMargins"}

var styleOrder = []string{"numFmts", "fonts", "fills", "borders", "cellStyleXfs", "cellXfs", "cellStyles", "dxfs", "tableStyles", "colors", "extLst"}

var workbookOrder = []string{"fileVersion", "fileSharing", "workbookPr", "workbookProtection", "bookViews", "sheets",
	"functionGroups", "externalReferences", "definedNames", "calcPr"}

// TestPackageStructure checks what Excel needs of a package: every part
// well-formed XML, in the content types and reachable by relationships,
// and the children of the main elements in schema order.
func TestPackageStructure(t *testing.T) {
	wb := sheet.New()
	s := wb.Sheets[0]
	s.Set(sheet.Addr{}, &sheet.Cell{Value: sheet.Str("x"), Style: wb.StyleID(sheet.Style{Bold: true, NumFmt: "0.0"})})
	s.SetFormula(sheet.Addr{Row: 1}, "1+1")
	s.ColWidths[0] = 100
	s.Merges = []sheet.Range{{From: sheet.Addr{Row: 3}, To: sheet.Addr{Row: 3, Col: 2}}}
	s.FrozenRows = 1
	wb.Names["N"] = "Sheet1!$A$1"
	wb.AddSheet()
	data, err := Write(wb)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if zr.File[0].Name != "[Content_Types].xml" {
		t.Errorf("first part is %s", zr.File[0].Name)
	}
	parts := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		parts[f.Name] = string(b)
		t.Run("well-formed "+f.Name, func(t *testing.T) {
			d := xml.NewDecoder(bytes.NewReader(b))
			for {
				_, err := d.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if !strings.HasPrefix(string(b), `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`) {
				t.Error("no XML declaration")
			}
		})
	}
	for name := range parts {
		if strings.HasSuffix(name, ".rels") || name == "[Content_Types].xml" {
			continue
		}
		t.Run("content type "+name, func(t *testing.T) {
			if !strings.Contains(parts["[Content_Types].xml"], `PartName="/`+name+`"`) {
				t.Errorf("%s has no content type", name)
			}
		})
	}
	targets := regexp.MustCompile(`Target="([^"]+)"`)
	for _, m := range targets.FindAllStringSubmatch(parts["xl/_rels/workbook.xml.rels"], -1) {
		t.Run("target "+m[1], func(t *testing.T) {
			if _, ok := parts["xl/"+m[1]]; !ok {
				t.Errorf("relationship to missing part %s", m[1])
			}
		})
	}
	checkOrder := func(name, part string, order []string) {
		t.Run("order "+name, func(t *testing.T) {
			d := xml.NewDecoder(strings.NewReader(part))
			depth, last := 0, -1
			for {
				tok, err := d.Token()
				if err != nil {
					break
				}
				switch e := tok.(type) {
				case xml.StartElement:
					depth++
					if depth == 2 {
						i := indexOf(order, e.Name.Local)
						if i < 0 {
							t.Errorf("unexpected element %s", e.Name.Local)
						} else if i <= last {
							t.Errorf("element %s out of order", e.Name.Local)
						}
						last = i
					}
				case xml.EndElement:
					depth--
				}
			}
		})
	}
	checkOrder("worksheet", parts["xl/worksheets/sheet1.xml"], worksheetOrder)
	checkOrder("worksheet 2", parts["xl/worksheets/sheet2.xml"], worksheetOrder)
	checkOrder("styles", parts["xl/styles.xml"], styleOrder)
	checkOrder("workbook", parts["xl/workbook.xml"], workbookOrder)
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

func TestDeterministic(t *testing.T) {
	build := func() *sheet.Workbook {
		wb := sheet.New()
		r := rand.New(rand.NewSource(1))
		for i := 0; i < 200; i++ {
			a := sheet.Addr{Row: r.Intn(50), Col: r.Intn(10)}
			st := wb.StyleID(sheet.Style{Bold: r.Intn(2) == 0, Fill: []string{"", "FF0000", "00FF00"}[r.Intn(3)]})
			wb.Sheets[0].Set(a, &sheet.Cell{Value: sheet.Str(fmt.Sprint(r.Intn(30))), Style: st})
			wb.Sheets[0].ColWidths[r.Intn(10)] = float64(r.Intn(200))
			wb.Sheets[0].HiddenRows[r.Intn(60)] = true
		}
		for i := 0; i < 20; i++ {
			wb.Names[fmt.Sprintf("N%c", 'a'+i)] = fmt.Sprint(i)
		}
		return wb
	}
	first, err := Write(build())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			again, _ := Write(build())
			if !bytes.Equal(first, again) {
				t.Error("Write is not deterministic")
			}
		})
	}
}

// TestRandomRoundTrip writes and reads random workbooks.
func TestRandomRoundTrip(t *testing.T) {
	alphabet := []rune("abc XYZ 019 ,;\"'<>&_\n\r\té中🎉\x01")
	for seed := int64(0); seed < 40; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(seed))
			wb := sheet.New()
			for n := r.Intn(3); n > 0; n-- {
				wb.AddSheet()
			}
			for _, s := range wb.Sheets {
				for i := r.Intn(80); i > 0; i-- {
					a := sheet.Addr{Row: r.Intn(40), Col: r.Intn(12)}
					c := &sheet.Cell{}
					switch r.Intn(5) {
					case 0:
						c.Value = sheet.Num(r.NormFloat64() * math.Pow(10, float64(r.Intn(30)-15)))
					case 1:
						var b strings.Builder
						for j := r.Intn(20); j > 0; j-- {
							b.WriteRune(alphabet[r.Intn(len(alphabet))])
						}
						c.Value = sheet.Str(b.String())
					case 2:
						c.Value = sheet.Boolean(r.Intn(2) == 0)
					case 3:
						c.Value = sheet.Err(sheet.ErrorCodes[r.Intn(len(sheet.ErrorCodes))])
					case 4:
						c.Formula = fmt.Sprintf("SUM(A%d:B%d)*%d", r.Intn(9)+1, r.Intn(9)+10, r.Intn(100))
						c.Value = sheet.Num(float64(r.Intn(1000)))
					}
					if r.Intn(4) == 0 {
						c.Style = wb.StyleID(sheet.Style{Bold: r.Intn(2) == 0, Size: float64(8 + r.Intn(10)), Fill: fmt.Sprintf("%06X", r.Intn(1<<24)),
							HAlign: uint8(r.Intn(6)), VAlign: uint8(r.Intn(3)), Left: sheet.Border{Line: uint8(r.Intn(14))}})
					}
					s.Set(a, c)
				}
				for i := r.Intn(5); i > 0; i-- {
					s.ColWidths[r.Intn(20)] = float64(r.Intn(400)) * 0.75
					s.RowHeights[r.Intn(50)] = float64(r.Intn(100))
				}
				s.FrozenRows, s.FrozenCols = r.Intn(3), r.Intn(3)
			}
			got := roundTrip(t, wb)
			for _, d := range compareBooks(got, wb, compareOpts{}) {
				t.Error(d)
			}
		})
	}
}

// TestLargeSheet reads a sheet of 100,000 rows: the sheet is streamed.
func TestLargeSheet(t *testing.T) {
	if testing.Short() {
		t.Skip("large sheet")
	}
	var b strings.Builder
	for r := 1; r <= 100000; r++ {
		fmt.Fprintf(&b, `<row r="%d"><c r="A%d"><v>%d</v></c><c r="B%d" t="s"><v>%d</v></c><c r="C%d"><f>A%d*2</f><v>%d</v></c></row>`, r, r, r, r, r%2, r, r, 2*r)
	}
	wb, err := Read(sheetPkg(b.String(), nil))
	if err != nil {
		t.Fatal(err)
	}
	s := wb.Sheets[0]
	if s.Len() != 300000 {
		t.Errorf("%d cells, want 300000", s.Len())
	}
	if v := s.Value(sheet.Addr{Row: 99999, Col: 1}); v.Str != "zero" {
		t.Errorf("last row text %s", show(v))
	}
	if c := s.Cell(sheet.Addr{Row: 99999, Col: 2}); c.Formula != "A100000*2" {
		t.Errorf("last formula %q", c.Formula)
	}
}
