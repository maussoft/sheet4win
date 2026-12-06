package main

import (
	"log"
	"os"
	"path/filepath"
)

// expectBook is the expected content of a fixture, in the JSON format of
// the fixture tests of package xlsx: only what is listed is checked.
type expectBook struct {
	Date1904 bool              `json:"date1904,omitempty"`
	Names    map[string]string `json:"names,omitempty"`
	Sheets   []expectSheet     `json:"sheets"`
}

type expectSheet struct {
	Name       string                `json:"name"`
	Cells      map[string]expectCell `json:"cells"`
	ColWidths  map[string]float64    `json:"colWidths,omitempty"`
	RowHeights map[string]float64    `json:"rowHeights,omitempty"`
	HiddenCols []string              `json:"hiddenCols,omitempty"`
	HiddenRows []int                 `json:"hiddenRows,omitempty"`
	Merges     []string              `json:"merges,omitempty"`
	Frozen     []int                 `json:"frozen,omitempty"`
}

// expectCell is a cell: t is "n", "s", "b", "e" or "" (empty), v the
// value, f the formula, style the style properties to check.
type expectCell struct {
	T     string         `json:"t"`
	V     any            `json:"v,omitempty"`
	F     string         `json:"f,omitempty"`
	Style map[string]any `json:"style,omitempty"`
}

const fodsHead = `<?xml version="1.0" encoding="UTF-8"?>
<office:document xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"
 xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0"
 xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0"
 xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0"
 xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0"
 xmlns:number="urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0"
 xmlns:of="urn:oasis:names:tc:opendocument:xmlns:of:1.2"
 office:version="1.2" office:mimetype="application/vnd.oasis.opendocument.spreadsheet">
`

// calcFods is a spreadsheet as LibreOffice users make them: values,
// formulas, styles, widths, heights, merges and hidden rows and columns.
const calcFods = fodsHead + `<office:automatic-styles>
 <number:date-style style:name="N1"><number:year number:style="long"/><number:text>-</number:text><number:month number:style="long"/><number:text>-</number:text><number:day number:style="long"/></number:date-style>
 <number:percentage-style style:name="N2"><number:number number:decimal-places="0" number:min-integer-digits="1"/><number:text>%</number:text></number:percentage-style>
 <number:number-style style:name="N3"><number:number number:decimal-places="2" number:min-integer-digits="1" number:grouping="true"/></number:number-style>
 <style:style style:name="co1" style:family="table-column"><style:table-column-properties style:column-width="1in"/></style:style>
 <style:style style:name="co2" style:family="table-column"><style:table-column-properties style:column-width="2in"/></style:style>
 <style:style style:name="co3" style:family="table-column"><style:table-column-properties style:column-width="0.8925in"/></style:style>
 <style:style style:name="ro1" style:family="table-row"><style:table-row-properties style:row-height="0.1783in" style:use-optimal-row-height="true"/></style:style>
 <style:style style:name="ro2" style:family="table-row"><style:table-row-properties style:row-height="0.5in" style:use-optimal-row-height="false"/></style:style>
 <style:style style:name="ce1" style:family="table-cell"><style:text-properties fo:font-weight="bold"/></style:style>
 <style:style style:name="ce2" style:family="table-cell"><style:text-properties fo:font-style="italic" fo:color="#ff0000"/></style:style>
 <style:style style:name="ce3" style:family="table-cell"><style:table-cell-properties fo:background-color="#ffff00"/></style:style>
 <style:style style:name="ce4" style:family="table-cell"><style:paragraph-properties fo:text-align="center"/><style:table-cell-properties style:vertical-align="top" fo:wrap-option="wrap"/></style:style>
 <style:style style:name="ce5" style:family="table-cell"><style:table-cell-properties fo:border="0.74pt solid #000000"/></style:style>
 <style:style style:name="ce6" style:family="table-cell" style:data-style-name="N1"/>
 <style:style style:name="ce7" style:family="table-cell" style:data-style-name="N2"/>
 <style:style style:name="ce8" style:family="table-cell" style:data-style-name="N3"/>
 <style:style style:name="ce9" style:family="table-cell"><style:text-properties style:font-name="Courier New" fo:font-family="'Courier New'" fo:font-size="14pt" style:text-underline-style="solid" style:text-line-through-style="solid"/></style:style>
</office:automatic-styles>
<office:body><office:spreadsheet>
<table:table table:name="Values">
 <table:table-column table:style-name="co1"/>
 <table:table-column table:style-name="co2"/>
 <table:table-column table:style-name="co3" table:number-columns-repeated="3"/>
 <table:table-row table:style-name="ro1">
  <table:table-cell office:value-type="float" office:value="1.5"><text:p>1.5</text:p></table:table-cell>
  <table:table-cell table:formula="of:=[.A1]*2" office:value-type="float" office:value="3"><text:p>3</text:p></table:table-cell>
  <table:table-cell table:style-name="ce1" office:value-type="string"><text:p>bold</text:p></table:table-cell>
  <table:table-cell table:number-columns-spanned="2" table:number-rows-spanned="2" office:value-type="string"><text:p>merged</text:p></table:table-cell>
  <table:covered-table-cell/>
 </table:table-row>
 <table:table-row table:style-name="ro1">
  <table:table-cell office:value-type="float" office:value="-42"><text:p>-42</text:p></table:table-cell>
  <table:table-cell table:formula="of:=SUM([.A1:.A2])" office:value-type="float" office:value="-40.5"><text:p>-40.5</text:p></table:table-cell>
  <table:table-cell table:style-name="ce2" office:value-type="string"><text:p>italic red</text:p></table:table-cell>
  <table:covered-table-cell table:number-columns-repeated="2"/>
 </table:table-row>
 <table:table-row table:style-name="ro2">
  <table:table-cell office:value-type="string"><text:p>a<text:s text:c="2"/>b</text:p></table:table-cell>
  <table:table-cell table:formula="of:=CONCATENATE(&quot;x&quot;;&quot;y&quot;)" office:value-type="string" office:string-value="xy"><text:p>xy</text:p></table:table-cell>
  <table:table-cell table:style-name="ce3" office:value-type="string"><text:p>yellow</text:p></table:table-cell>
 </table:table-row>
 <table:table-row table:style-name="ro1">
  <table:table-cell office:value-type="string"><text:p>line1</text:p><text:p>line2</text:p></table:table-cell>
  <table:table-cell table:formula="of:=[.A1]&gt;1" office:value-type="boolean" office:boolean-value="true"><text:p>TRUE</text:p></table:table-cell>
  <table:table-cell table:style-name="ce4" office:value-type="string"><text:p>center top wrap</text:p></table:table-cell>
 </table:table-row>
 <table:table-row table:style-name="ro1">
  <table:table-cell office:value-type="boolean" office:boolean-value="false"><text:p>FALSE</text:p></table:table-cell>
  <table:table-cell table:formula="of:=1/0" office:value-type="string" office:string-value=""><text:p>#DIV/0!</text:p></table:table-cell>
  <table:table-cell table:style-name="ce5" office:value-type="string"><text:p>boxed</text:p></table:table-cell>
 </table:table-row>
 <table:table-row table:style-name="ro1">
  <table:table-cell table:style-name="ce6" office:value-type="date" office:date-value="2024-03-15"><text:p>2024-03-15</text:p></table:table-cell>
  <table:table-cell table:style-name="ce7" office:value-type="percentage" office:value="0.25"><text:p>25%</text:p></table:table-cell>
  <table:table-cell table:style-name="ce8" office:value-type="float" office:value="1234.5"><text:p>1,234.50</text:p></table:table-cell>
  <table:table-cell table:style-name="ce9" office:value-type="string"><text:p>courier</text:p></table:table-cell>
 </table:table-row>
 <table:table-row table:style-name="ro1">
  <table:table-cell office:value-type="string"><text:p>Ünïcödé &amp; &lt;tags&gt; 中文</text:p></table:table-cell>
 </table:table-row>
</table:table>
<table:table table:name="Second Sheet">
 <table:table-column table:style-name="co3" table:number-columns-repeated="2"/>
 <table:table-column table:style-name="co3" table:visibility="collapse"/>
 <table:table-column table:style-name="co3"/>
 <table:table-row table:style-name="ro1">
  <table:table-cell office:value-type="string"><text:p>x</text:p></table:table-cell>
  <table:table-cell table:formula="of:=['Values'.A1]+1" office:value-type="float" office:value="2.5"><text:p>2.5</text:p></table:table-cell>
  <table:table-cell office:value-type="string"><text:p>hidden col</text:p></table:table-cell>
 </table:table-row>
 <table:table-row table:style-name="ro1" table:visibility="collapse">
  <table:table-cell office:value-type="string"><text:p>hidden row</text:p></table:table-cell>
 </table:table-row>
 <table:table-row table:style-name="ro1">
  <table:table-cell office:value-type="float" office:value="3"><text:p>3</text:p></table:table-cell>
 </table:table-row>
</table:table>
</office:spreadsheet></office:body></office:document>
`

func calcExpect() expectBook {
	n := func(v float64) expectCell { return expectCell{T: "n", V: v} }
	str := func(v string) expectCell { return expectCell{T: "s", V: v} }
	return expectBook{Sheets: []expectSheet{{
		Name: "Values",
		Cells: map[string]expectCell{
			"A1": n(1.5),
			"B1": {T: "n", V: 3.0, F: "A1*2"},
			"C1": {T: "s", V: "bold", Style: map[string]any{"bold": true}},
			"D1": str("merged"),
			"A2": n(-42),
			"B2": {T: "n", V: -40.5, F: "SUM(A1:A2)"},
			"C2": {T: "s", V: "italic red", Style: map[string]any{"italic": true, "color": "FF0000"}},
			"A3": str("a  b"),
			"B3": {T: "s", V: "xy", F: `CONCATENATE("x","y")`},
			"C3": {T: "s", V: "yellow", Style: map[string]any{"fill": "FFFF00"}},
			"A4": str("line1\nline2"),
			// Calc saves a boolean formula result as the number 1 with the
			// format "TRUE";"TRUE";"FALSE"; Read makes it a boolean.
			"B4": {T: "b", V: true, F: "A1>1"},
			"C4": {T: "s", V: "center top wrap", Style: map[string]any{"hAlign": 2.0, "vAlign": 1.0, "wrap": true}},
			"A5": {T: "b", V: false},
			"B5": {T: "e", V: "#DIV/0!", F: "1/0"},
			"C5": {T: "s", V: "boxed", Style: map[string]any{"left": []any{1.0, ""}, "right": []any{1.0, ""}, "top": []any{1.0, ""}, "bottom": []any{1.0, ""}}},
			"A6": n(45366),
			"B6": {T: "n", V: 0.25, Style: map[string]any{"numFmt": "0%"}},
			"C6": {T: "n", V: 1234.5, Style: map[string]any{"numFmt": "#,##0.00"}},
			"D6": {T: "s", V: "courier", Style: map[string]any{"font": "Courier New", "size": 14.0, "underline": true, "strike": true}},
			"A7": str("Ünïcödé & <tags> 中文"),
		},
		// 1in (96 pixels) and 2in: LibreOffice converts them to Excel
		// character widths of its default font (12.97 and 25.95), which
		// Excel, with 7 pixel digits, shows as 91 and 182 pixels.
		ColWidths:  map[string]float64{"A": 68.25, "B": 136.5},
		RowHeights: map[string]float64{"3": 36},
		Merges:     []string{"D1:E2"},
	}, {
		Name: "Second Sheet",
		Cells: map[string]expectCell{
			"A1": str("x"),
			"B1": {T: "n", V: 2.5, F: "Values!A1+1"},
			"C1": str("hidden col"),
			"A2": str("hidden row"),
			"A3": n(3),
		},
		HiddenCols: []string{"C"},
		HiddenRows: []int{2},
	}}}
}

func genFods(tmp string) {
	must(os.MkdirAll(fodsDir, 0o755))
	docs := []struct {
		name   string
		fods   string
		expect expectBook
	}{
		{"calc", calcFods, calcExpect()},
	}
	work := filepath.Join(tmp, "fods")
	must(os.MkdirAll(work, 0o755))
	var files []string
	for _, d := range docs {
		must(os.WriteFile(filepath.Join(fodsDir, d.name+".fods"), []byte(d.fods), 0o644))
		writeJSON(filepath.Join(fodsDir, d.name+".json"), d.expect)
		f := filepath.Join(work, d.name+".fods")
		must(os.WriteFile(f, []byte(d.fods), 0o644))
		files = append(files, f)
	}
	out := filepath.Join(tmp, "fods-out")
	soffice(out, "xlsx:Calc MS Excel 2007 XML", nil, files...)
	for _, d := range docs {
		data, err := os.ReadFile(filepath.Join(out, d.name+".xlsx"))
		must(err)
		must(os.WriteFile(filepath.Join(fodsDir, d.name+".xlsx"), data, 0o644))
	}
	log.Printf("wrote %d LibreOffice fods conversions to %s", len(docs), fodsDir)
}
