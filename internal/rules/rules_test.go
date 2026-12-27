package rules

import (
	"slices"
	"testing"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

func addr(s string) sheet.Addr {
	a, _ := sheet.ParseAddr(s)
	return a
}

// book has 1, 2, 3, 4, 4 in A1:A5, texts in B1:B3 and rules.
func book(elements ...sheet.Element) *formula.Engine {
	wb := sheet.New()
	s := wb.Sheets[0]
	for i, n := range []float64{1, 2, 3, 4, 4} {
		s.SetValue(sheet.Addr{Row: i}, sheet.Num(n))
	}
	for i, t := range []string{"Pen", "ink", "pad"} {
		s.SetValue(sheet.Addr{Row: i, Col: 1}, sheet.Str(t))
	}
	s.Keep.Elements = elements
	wb.Keep.Dxfs = `<dxfs count="2"><dxf><font><b/><color rgb="FF9C0006"/></font><fill><patternFill><bgColor rgb="FFFFC7CE"/></patternFill></fill></dxf><dxf><font><i val="0"/></font><fill><patternFill patternType="solid"><fgColor rgb="FF000000"/><bgColor theme="4"/></patternFill></fill></dxf></dxfs>`
	e := formula.NewEngine(wb)
	e.Recalc()
	return e
}

func cf(sqref, rules string) sheet.Element {
	return sheet.Element{Name: "conditionalFormatting", XML: `<conditionalFormatting sqref="` + sqref + `">` + rules + `</conditionalFormatting>`}
}

func TestLooks(t *testing.T) {
	const red, blue = "FFC7CE", "4472C4"
	for _, tt := range []struct {
		name, rules string
		want        []string // the fills of A1:A5
	}{
		{"cellIs", `<cfRule type="cellIs" dxfId="0" priority="1" operator="greaterThan"><formula>2</formula></cfRule>`, []string{"", "", red, red, red}},
		{"between", `<cfRule type="cellIs" dxfId="0" priority="1" operator="between"><formula>2</formula><formula>3</formula></cfRule>`, []string{"", red, red, "", ""}},
		{"relative formula", `<cfRule type="expression" dxfId="0" priority="1"><formula>LEN($B1)*(A1&lt;3)</formula></cfRule>`, []string{red, red, "", "", ""}},
		{"priority", `<cfRule type="expression" dxfId="0" priority="2"><formula>TRUE</formula></cfRule><cfRule type="cellIs" dxfId="1" priority="1" operator="equal"><formula>1</formula></cfRule>`, []string{blue, red, red, red, red}},
		{"top", `<cfRule type="top10" dxfId="0" priority="1" rank="1"/>`, []string{"", "", "", red, red}},
		{"bottom percent", `<cfRule type="top10" dxfId="0" priority="1" rank="40" percent="1" bottom="1"/>`, []string{red, red, "", "", ""}},
		{"below average", `<cfRule type="aboveAverage" dxfId="0" priority="1" aboveAverage="0"/>`, []string{red, red, "", "", ""}},
		{"duplicates", `<cfRule type="duplicateValues" dxfId="0" priority="1"/>`, []string{"", "", "", red, red}},
		{"scale", `<cfRule type="colorScale" priority="1"><colorScale><cfvo type="min"/><cfvo type="percentile" val="50"/><cfvo type="max"/><color rgb="FF000000"/><color rgb="FF808080"/><color rgb="FFFFFFFF"/></colorScale></cfRule>`,
			[]string{"000000", "404040", "808080", "FFFFFF", "FFFFFF"}},
	} {
		r := New(book(cf("A1:A5", tt.rules)), 0)
		var got []string
		for i := range 5 {
			l, _ := r.Look(sheet.Addr{Row: i})
			got = append(got, l.Style.Fill)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
	r := New(book(cf("A1:A5", `<cfRule type="cellIs" dxfId="0" priority="1" operator="equal"><formula>1</formula></cfRule><cfRule type="dataBar" priority="2"><dataBar showValue="0"><cfvo type="num" val="0"/><cfvo type="max"/><color rgb="FF638EC6"/></dataBar></cfRule><cfRule type="iconSet" priority="3"><iconSet iconSet="3Arrows"><cfvo type="percent" val="0"/><cfvo type="percent" val="33"/><cfvo type="percent" val="67"/></iconSet></cfRule>`)), 0)
	l, _ := r.Look(addr("A1"))
	if !l.Style.Bold || l.Style.Color != "9C0006" || l.Bar != 0.3 || l.BarColor != "638EC6" || !l.HideValue || l.Icon != Down {
		t.Errorf("A1: %+v", l)
	}
	if l, _ := r.Look(addr("A3")); l.Icon != Right {
		t.Errorf("A3: %+v", l)
	}
	if _, ok := r.Look(addr("C1")); ok {
		t.Error("C1 has a look")
	}
}

func TestValidation(t *testing.T) {
	e := book(sheet.Element{Name: "dataValidations", XML: `<dataValidations count="5">` +
		`<dataValidation type="list" allowBlank="1" showErrorMessage="1" showInputMessage="1" prompt="Choose" error="No" sqref="C1"><formula1>"x, Y,z"</formula1></dataValidation>` +
		`<dataValidation type="list" sqref="C2:C3"><formula1>$B$1:$B$3</formula1></dataValidation>` +
		`<dataValidation type="whole" operator="greaterThan" sqref="C4"><formula1>A4</formula1></dataValidation>` +
		`<dataValidation type="textLength" operator="lessThanOrEqual" sqref="C5"><formula1>3</formula1></dataValidation>` +
		`<dataValidation type="custom" sqref="C6"><formula1>COUNTIF(A1:A5,C6)=0</formula1></dataValidation></dataValidations>`})
	r := New(e, 0)
	if got := r.Choices(addr("C1")); !slices.Equal(got, []string{"x", "Y", "z"}) {
		t.Errorf("C1: %q", got)
	}
	if got := r.Choices(addr("C3")); !slices.Equal(got, []string{"Pen", "ink", "pad"}) {
		t.Errorf("C3: %q", got)
	}
	if v := r.Validation(addr("C1")); !v.Check || v.Prompt != "Choose" || v.Error != "No" || v.Style != "stop" {
		t.Errorf("C1: %+v", v)
	}
	for _, tt := range []struct {
		cell string
		v    sheet.Value
		ok   bool
	}{
		{"C1", sheet.Str("Y"), true}, {"C1", sheet.Str("y"), false}, {"C1", sheet.Value{}, true},
		{"C2", sheet.Str("PEN"), true}, {"C2", sheet.Str("cup"), false},
		{"C4", sheet.Num(5), true}, {"C4", sheet.Num(5.5), false}, {"C4", sheet.Num(4), false}, {"C4", sheet.Str("x"), false},
		{"C5", sheet.Str("abc"), true}, {"C5", sheet.Num(1234), false},
		{"C6", sheet.Num(9), true}, {"C6", sheet.Num(4), false}, {"D1", sheet.Num(4), true},
	} {
		e.WB.Sheets[0].SetValue(addr(tt.cell), tt.v)
		if got := New(e, 0).Allowed(addr(tt.cell)); got != tt.ok {
			t.Errorf("%s = %v: allowed %v", tt.cell, tt.v, got)
		}
	}
}

func TestLinksAndNotes(t *testing.T) {
	e := book(sheet.Element{Name: "hyperlinks", XML: `<hyperlinks><hyperlink ref="A1" r:id="rId1"/><hyperlink ref="A2:B2" location="Sheet1!B3"/></hyperlinks>`})
	s := e.WB.Sheets[0]
	s.Keep.Links = []sheet.Link{{ID: "rId1", Type: "x/hyperlink", Target: "https://example.com", External: true}, {ID: "c", Type: "x/comments", Target: "xl/comments1.xml"}}
	e.WB.Keep.Parts = map[string]*sheet.Part{"xl/comments1.xml": {Data: []byte(`<?xml version="1.0"?><comments><commentList><comment ref="B2"><text><r><t>One </t></r><r><t>&amp; two</t></r></text></comment></commentList></comments>`)}}
	s.SetFormula(addr("D1"), `HYPERLINK("https://example.org/"&B1,"go")`)
	s.SetFormula(addr("D2"), `HYPERLINK("#Sheet1!A3")`)
	r := New(e, 0)
	for a, want := range map[string][2]string{"A1": {"https://example.com", ""}, "B2": {"", "Sheet1!B3"}, "C1": {}, "D1": {"https://example.org/Pen", ""}, "D2": {"", "Sheet1!A3"}} {
		if x, y := r.Link(addr(a)); x != want[0] || y != want[1] {
			t.Errorf("%s: %q %q", a, x, y)
		}
	}
	if n := r.Note(addr("B2")); n != "One & two" {
		t.Errorf("note %q", n)
	}
}
