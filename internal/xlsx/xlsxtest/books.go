// Package xlsxtest builds the reference workbooks of the xlsx tests. The
// generator tools/genrefxlsx writes them with xlsx.Write and has
// LibreOffice convert them; the tests of package xlsx build them again and
// compare with what LibreOffice saw.
package xlsxtest

import (
	"fmt"
	"math"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// Book is a named reference workbook.
type Book struct {
	Name  string
	Build func() *sheet.Workbook
}

// Books are the reference workbooks, one per feature area.
var Books = []Book{
	{"values", Values},
	{"formulas", Formulas},
	{"styles", Styles},
	{"layout", Layout},
	{"sheets", Sheets},
	{"date1904", Date1904},
	{"large", Large},
	{"empty", Empty},
}

func at(ref string) sheet.Addr {
	a, ok := sheet.ParseAddr(ref)
	if !ok {
		panic("bad reference " + ref)
	}
	return a
}

// Values has numbers, texts, booleans and errors of every kind that a
// writer has to escape or format with care.
func Values() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	nums := []float64{0, 1, -1, 42, 1.5, -2.25, 0.1 + 0.2, 1.0 / 3, math.Pi, 1e20, -1e-10, 123456789012345,
		1e15, 9.99e-7, 2.5e-5, 0.000123, 1234567.891, 45678, 45678.75, 1e308}
	for i, f := range nums {
		s.SetValue(sheet.Addr{Row: i, Col: 0}, sheet.Num(f))
	}
	texts := []string{"plain", "é ü ß Ω", "中文 日本語 한국어", "emoji 🎉👍🏽", "  leading", "trailing  ", " both ",
		"line\nbreak", "tab\there", `quote " inside`, "comma, inside", "semi; colon", "&<>\"'", "_x0041_ literal",
		"007", "=SUM(A1:A3)", "+31 6 1234", "TRUE", "#N/A as text", "back\\slash", "x\r\ny", strings.Repeat("long ", 200)}
	for i, t := range texts {
		s.SetValue(sheet.Addr{Row: i, Col: 1}, sheet.Str(t))
	}
	s.SetValue(at("C1"), sheet.Boolean(true))
	s.SetValue(at("C2"), sheet.Boolean(false))
	for i, e := range []string{sheet.ErrNA, sheet.ErrDiv0, sheet.ErrValue, sheet.ErrRef, sheet.ErrName, sheet.ErrNum, sheet.ErrNull} {
		s.SetValue(sheet.Addr{Row: i, Col: 3}, sheet.Err(e))
	}
	// A sparse far cell.
	s.SetValue(at("Z100"), sheet.Str("far away"))
	return wb
}

// Formulas has formulas with cached results of every type.
func Formulas() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	o := wb.AddSheet()
	o.Name = "Other Sheet"
	for i := 0; i < 5; i++ {
		s.SetValue(sheet.Addr{Row: i, Col: 0}, sheet.Num(float64(i+1)))
		s.SetValue(sheet.Addr{Row: i, Col: 1}, sheet.Num(float64(10*(i+1))))
	}
	o.SetValue(at("A1"), sheet.Num(100))
	f := func(ref, formula string, v sheet.Value) {
		s.Set(at(ref), &sheet.Cell{Formula: formula, Value: v})
	}
	f("C1", "A1+B1", sheet.Num(11))
	f("C2", "SUM(A1:A5)", sheet.Num(15))
	f("C3", "AVERAGE(B1:B5)", sheet.Num(30))
	f("C4", `IF(A1>0,"yes, positive","no")`, sheet.Str("yes, positive"))
	f("C5", "A1>A2", sheet.Boolean(false))
	f("C6", "1/0", sheet.Err(sheet.ErrDiv0))
	f("C7", "'Other Sheet'!A1*2", sheet.Num(200))
	f("C8", `CONCAT("a","b")`, sheet.Str("ab"))
	f("C9", `TEXTJOIN("-",TRUE,A1:A3)`, sheet.Str("1-2-3"))
	f("C10", "$A$1+A$2+$A3", sheet.Num(6))
	f("C11", "SUM(A:A)", sheet.Num(15))
	f("C12", `LEN("<&>")`, sheet.Num(3))
	f("C13", "ROUND(PI(),4)", sheet.Num(3.1416))
	f("C14", `""`, sheet.Str(""))
	f("C15", "Total*2", sheet.Num(30))
	wb.Names["Total"] = "SUM(Sheet1!$A$1:$A$5)"
	return wb
}

// Styles has one styled cell per style feature, with its name next to
// it.
func Styles() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	row := 0
	add := func(name string, st sheet.Style, v sheet.Value) {
		s.SetValue(sheet.Addr{Row: row, Col: 0}, sheet.Str(name))
		s.Set(sheet.Addr{Row: row, Col: 1}, &sheet.Cell{Value: v, Style: wb.StyleID(st)})
		row++
	}
	txt := sheet.Str("Text")
	num := sheet.Num(1234.5678)
	add("bold", sheet.Style{Bold: true}, txt)
	add("italic", sheet.Style{Italic: true}, txt)
	add("underline", sheet.Style{Underline: true}, txt)
	add("strike", sheet.Style{Strike: true}, txt)
	add("all", sheet.Style{Bold: true, Italic: true, Underline: true, Strike: true}, txt)
	add("arial", sheet.Style{Font: "Arial"}, txt)
	add("size14", sheet.Style{Size: 14}, txt)
	add("size8.5", sheet.Style{Size: 8.5}, txt)
	add("red", sheet.Style{Color: "FF0000"}, txt)
	add("blue fill", sheet.Style{Fill: "0000FF", Color: "FFFFFF"}, txt)
	add("yellow fill", sheet.Style{Fill: "FFFF00"}, txt)
	for i, h := range []string{"general", "left", "center", "right", "fill", "justify"} {
		add("h "+h, sheet.Style{HAlign: uint8(i)}, txt)
	}
	for i, v := range []string{"bottom", "top", "middle"} {
		add("v "+v, sheet.Style{VAlign: uint8(i)}, txt)
	}
	add("wrap", sheet.Style{Wrap: true}, sheet.Str("a long text that wraps over lines"))
	add("indent", sheet.Style{HAlign: sheet.AlignLeft, Indent: 2}, txt)
	for _, line := range []uint8{sheet.BorderThin, sheet.BorderMedium, sheet.BorderDashed, sheet.BorderDotted, sheet.BorderThick, sheet.BorderDouble} {
		b := sheet.Border{Line: line}
		add(fmt.Sprintf("border %d", line), sheet.Style{Left: b, Right: b, Top: b, Bottom: b}, txt)
	}
	add("border colors", sheet.Style{Left: sheet.Border{Line: 1, Color: "FF0000"}, Bottom: sheet.Border{Line: 2, Color: "00B050"}}, txt)
	for _, f := range []string{"0.00", "#,##0", "#,##0.00", "0%", "0.00%", "0.00E+00", "m/d/yyyy", "d-mmm-yy", "h:mm",
		"h:mm:ss", "[h]:mm:ss", "@", "#,##0.000", "yyyy-mm-dd hh:mm", "0.0;[Red]-0.0", `"€"#,##0.00`} {
		add("fmt "+f, sheet.Style{NumFmt: f}, num)
	}
	add("everything", sheet.Style{Font: "Times New Roman", Size: 12, Bold: true, Color: "C00000", Fill: "DDEBF7",
		HAlign: sheet.AlignCenter, VAlign: sheet.VAlignMiddle, Wrap: true, NumFmt: "0.0",
		Top: sheet.Border{Line: sheet.BorderThin}, Bottom: sheet.Border{Line: sheet.BorderDouble, Color: "0070C0"}}, num)
	// A styled empty cell.
	s.Set(at("D1"), &sheet.Cell{Style: wb.StyleID(sheet.Style{Fill: "FFC000"})})
	return wb
}

// Layout has column widths, row heights, hidden rows and columns, merged
// cells and frozen panes.
func Layout() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	for c := 0; c < 8; c++ {
		for r := 0; r < 12; r++ {
			s.SetValue(sheet.Addr{Row: r, Col: c}, sheet.Str(sheet.Addr{Row: r, Col: c}.String()))
		}
	}
	s.ColWidths[0] = 15
	s.ColWidths[1] = 48
	s.ColWidths[2] = 64.5
	s.ColWidths[3] = 100.5
	s.ColWidths[4] = 200.25
	s.RowHeights[0] = 30
	s.RowHeights[1] = 8.25
	s.RowHeights[2] = 50.25
	s.RowHeights[20] = 24
	s.HiddenCols[5] = true
	s.HiddenRows[6] = true
	s.HiddenRows[7] = true
	s.Merges = []sheet.Range{
		{From: at("A10"), To: at("C11")},
		{From: at("E2"), To: at("E5")},
		{From: at("G1"), To: at("H1")},
	}
	s.FrozenRows, s.FrozenCols = 1, 2
	return wb
}

// Sheets has several sheets with names that need escaping, defined
// names global and local, and frozen panes of each kind.
func Sheets() *sheet.Workbook {
	wb := sheet.New()
	wb.Sheets[0].Name = "Data"
	for i, name := range []string{"My Sheet", "Ünïcödé", "a&b<c>", "it's", "1234", "Thirty one characters long name"} {
		s := sheet.NewSheet(name)
		s.SetValue(at("A1"), sheet.Str("sheet "+name))
		s.SetValue(at("B2"), sheet.Num(float64(i)))
		wb.Sheets = append(wb.Sheets, s)
	}
	wb.Sheets[0].SetValue(at("A1"), sheet.Str("first"))
	wb.Sheets[1].FrozenRows = 2
	wb.Sheets[2].FrozenCols = 1
	wb.Sheets[3].FrozenRows, wb.Sheets[3].FrozenCols = 3, 3
	wb.Names["Region"] = "Data!$A$1:$A$10"
	wb.Names["Rate"] = "0.21"
	wb.Names["Data!Local"] = "Data!$B$2"
	wb.Names["Other"] = "'My Sheet'!$B$2"
	return wb
}

// Date1904 uses the date system of old Mac Excel.
func Date1904() *sheet.Workbook {
	wb := sheet.New()
	wb.Date1904 = true
	s := wb.Sheets[0]
	st := wb.StyleID(sheet.Style{NumFmt: "yyyy-mm-dd"})
	for i, v := range []float64{0, 1, 366, 43000, 45000.5} {
		s.Set(sheet.Addr{Row: i}, &sheet.Cell{Value: sheet.Num(v), Style: st})
	}
	return wb
}

// Large is a bigger sheet of mixed values.
func Large() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	bold := wb.StyleID(sheet.Style{Bold: true})
	for c := 0; c < 8; c++ {
		s.Set(sheet.Addr{Col: c}, &sheet.Cell{Value: sheet.Str("Column " + sheet.ColName(c)), Style: bold})
	}
	x := uint32(12345)
	next := func() uint32 { x = x*1664525 + 1013904223; return x >> 8 }
	for r := 1; r < 1000; r++ {
		for c := 0; c < 8; c++ {
			a := sheet.Addr{Row: r, Col: c}
			switch c % 4 {
			case 0:
				s.SetValue(a, sheet.Num(float64(r)))
			case 1:
				s.SetValue(a, sheet.Num(float64(next()%100000)/100))
			case 2:
				s.SetValue(a, sheet.Str(fmt.Sprintf("item %d-%d", r, next()%1000)))
			case 3:
				s.Set(a, &sheet.Cell{Formula: fmt.Sprintf("A%d*2", r+1), Value: sheet.Num(float64(2 * r))})
			}
		}
	}
	s.FrozenRows = 1
	return wb
}

// Empty is a workbook with one empty sheet.
func Empty() *sheet.Workbook { return sheet.New() }
