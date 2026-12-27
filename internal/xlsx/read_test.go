package xlsx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// zipParts makes a zip of parts, in name order.
func zipParts(parts map[string]string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	names := make([]string, 0, len(parts))
	for n := range parts {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, _ := z.Create(n)
		f.Write([]byte(parts[n]))
	}
	z.Close()
	return buf.Bytes()
}

const (
	testRels = `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	testWorkbook = `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets></workbook>`
	testWorkbookRels = `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>
<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`
	testSST = `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>zero</t></si><si><t>one</t></si></sst>`
)

// sheetPkg is a package with one sheet of the given sheetData content and
// optional overrides of the parts.
func sheetPkg(sheetData string, over map[string]string) []byte {
	parts := map[string]string{
		"_rels/.rels":                testRels,
		"xl/workbook.xml":            testWorkbook,
		"xl/_rels/workbook.xml.rels": testWorkbookRels,
		"xl/sharedStrings.xml":       testSST,
		"xl/worksheets/sheet1.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
			sheetData + `</sheetData></worksheet>`,
	}
	for k, v := range over {
		if v == "" {
			delete(parts, k)
		} else {
			parts[k] = v
		}
	}
	return zipParts(parts)
}

// cellsOf describes the cells of a sheet as "A1=n:1 B1=s:x A2=f:SUM(A1)".
func cellsOf(s *sheet.Sheet) string {
	var out []string
	for _, a := range s.ShownAddrs() {
		c := s.Shown(a)
		kind := "_ntbe"[c.Value.Kind : c.Value.Kind+1]
		if c.Value.Kind == sheet.Empty {
			kind = "_"
		}
		item := a.String() + "=" + kind + ":" + c.Value.String()
		if c.Formula != "" {
			item += "|" + c.Formula
		}
		out = append(out, item)
	}
	return strings.Join(out, " ")
}

func TestReadCells(t *testing.T) {
	tests := []struct {
		name, data, want string
	}{
		{"number", `<row r="1"><c r="A1"><v>1.5</v></c></row>`, "A1=n:1.5"},
		{"explicit n", `<row r="1"><c r="A1" t="n"><v>-2</v></c></row>`, "A1=n:-2"},
		{"exponent", `<row r="1"><c r="A1"><v>1.5E-3</v></c></row>`, "A1=n:0.0015"},
		{"spaces around number", `<row r="1"><c r="A1"><v> 7 </v></c></row>`, "A1=n:7"},
		{"shared string", `<row r="1"><c r="A1" t="s"><v>1</v></c></row>`, "A1=t:one"},
		{"shared string out of range", `<row r="1"><c r="A1" t="s"><v>9</v></c></row>`, ""},
		{"shared string negative", `<row r="1"><c r="A1" t="s"><v>-1</v></c></row>`, ""},
		{"inline string", `<row r="1"><c r="A1" t="inlineStr"><is><t>hi</t></is></c></row>`, "A1=t:hi"},
		{"inline rich", `<row r="1"><c r="A1" t="inlineStr"><is><r><t>a</t></r><r><rPr><b/></rPr><t>b</t></r></is></c></row>`, "A1=t:ab"},
		{"inline phonetic", `<row r="1"><c r="A1" t="inlineStr"><is><t>漢字</t><rPh sb="0" eb="2"><t>かんじ</t></rPh></is></c></row>`, "A1=t:漢字"},
		{"inline escape", `<row r="1"><c r="A1" t="inlineStr"><is><t>a_x000D_b</t></is></c></row>`, "A1=t:a\rb"},
		{"str", `<row r="1"><c r="A1" t="str"><f>"x"&amp;"y"</f><v>xy</v></c></row>`, `A1=t:xy|"x"&"y"`},
		{"str empty", `<row r="1"><c r="A1" t="str"><f>""</f><v></v></c></row>`, `A1=t:|""`},
		{"bool true", `<row r="1"><c r="A1" t="b"><v>1</v></c></row>`, "A1=b:TRUE"},
		{"bool false", `<row r="1"><c r="A1" t="b"><v>0</v></c></row>`, "A1=b:FALSE"},
		{"bool word", `<row r="1"><c r="A1" t="b"><v>true</v></c></row>`, "A1=b:TRUE"},
		{"error", `<row r="1"><c r="A1" t="e"><v>#N/A</v></c></row>`, "A1=e:#N/A"},
		{"error formula", `<row r="1"><c r="A1" t="e"><f>1/0</f><v>#DIV/0!</v></c></row>`, "A1=e:#DIV/0!|1/0"},
		{"date", `<row r="1"><c r="A1" t="d"><v>2024-03-15</v></c></row>`, "A1=n:45366"},
		{"datetime", `<row r="1"><c r="A1" t="d"><v>2024-03-15T12:00:00</v></c></row>`, "A1=n:45366.5"},
		{"datetime zone", `<row r="1"><c r="A1" t="d"><v>2024-03-15T06:00:00Z</v></c></row>`, "A1=n:45366.25"},
		{"bad date", `<row r="1"><c r="A1" t="d"><v>yesterday</v></c></row>`, ""},
		{"formula", `<row r="1"><c r="A1"><f>SUM(B1:B3)</f><v>6</v></c></row>`, "A1=n:6|SUM(B1:B3)"},
		{"formula with =", `<row r="1"><c r="A1"><f>=1+1</f><v>2</v></c></row>`, "A1=n:2|1+1"},
		{"formula no value", `<row r="1"><c r="A1"><f>NOW()</f></c></row>`, "A1=_:|NOW()"},
		{"formula xlfn", `<row r="1"><c r="A1" t="str"><f>_xlfn.CONCAT("a","b")</f><v>ab</v></c></row>`, "A1=t:ab|CONCAT(\"a\",\"b\")"},
		{"formula escaped", `<row r="1"><c r="A1" t="b"><f>A2&lt;&gt;"&amp;"</f><v>1</v></c></row>`, `A1=b:TRUE|A2<>"&"`},
		{"LibreOffice TRUE()", `<row r="1"><c r="A1" t="b"><f>TRUE()</f><v>1</v></c></row>`, "A1=b:TRUE"},
		{"LibreOffice FALSE()", `<row r="1"><c r="A1" t="b"><f>FALSE()</f><v>0</v></c></row>`, "A1=b:FALSE"},
		{"LibreOffice error constant", `<row r="1"><c r="A1" t="e"><f>#N/A</f><v>#N/A</v></c></row>`, "A1=e:#N/A"},
		{"TRUE() with other value", `<row r="1"><c r="A1" t="b"><f>TRUE()</f><v>0</v></c></row>`, "A1=b:FALSE|TRUE()"},
		{"empty v", `<row r="1"><c r="A1"><v></v></c></row>`, ""},
		{"no v", `<row r="1"><c r="A1"/></row>`, ""},
		{"not a number", `<row r="1"><c r="A1"><v>abc</v></c></row>`, "A1=t:abc"},
		{"infinite", `<row r="1"><c r="A1"><v>1e999</v></c></row>`, "A1=t:1e999"},
		{"unknown type", `<row r="1"><c r="A1" t="zz"><v>5</v></c></row>`, "A1=n:5"},
		{"implicit cells", `<row r="1"><c><v>1</v></c><c><v>2</v></c><c><v>3</v></c></row>`, "A1=n:1 B1=n:2 C1=n:3"},
		{"implicit rows", `<row><c><v>1</v></c></row><row><c><v>2</v></c></row>`, "A1=n:1 A2=n:2"},
		{"implicit after explicit", `<row r="3"><c r="C3"><v>1</v></c><c><v>2</v></c></row><row><c><v>3</v></c></row>`, "C3=n:1 D3=n:2 A4=n:3"},
		{"cell r outside row r", `<row r="1"><c r="B5"><v>1</v></c></row>`, "B5=n:1"},
		{"lower case ref", `<row r="1"><c r="b2"><v>1</v></c></row>`, "B2=n:1"},
		{"bad ref", `<row r="2"><c r="??"><v>1</v></c></row>`, "A2=n:1"},
		{"last cell", `<row r="1048576"><c r="XFD1048576"><v>1</v></c></row>`, "XFD1048576=n:1"},
		{"row past the end", `<row r="1048577"><c><v>1</v></c></row>`, ""},
		{"unknown elements", `<row r="1"><c r="A1"><extLst><x/></extLst><v>1</v><zz>2</zz></c></row><foo/>`, "A1=n:1"},
		{"whitespace", "\n<row r=\"1\">\n  <c r=\"A1\">\n    <v>1</v>\n  </c>\n</row>\n", "A1=n:1"},
		{"CDATA", `<row r="1"><c r="A1" t="inlineStr"><is><t><![CDATA[<b>]]></t></is></c></row>`, "A1=t:<b>"},
		{"entity", `<row r="1"><c r="A1" t="inlineStr"><is><t>&#x41;&#66;&amp;</t></is></c></row>`, "A1=t:AB&"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wb, err := Read(sheetPkg(tt.data, nil))
			if err != nil {
				t.Fatal(err)
			}
			if got := cellsOf(wb.Sheets[0]); got != tt.want {
				t.Errorf("cells %q, want %q", got, tt.want)
			}
		})
	}
}

// LibreOffice writes booleans as 1 and 0 with a format of its own. Other
// numbers with that format are not booleans and keep their value.
func TestReadBoolFormat(t *testing.T) {
	styles := `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<numFmts count="1"><numFmt numFmtId="164" formatCode="&quot;TRUE&quot;;&quot;TRUE&quot;;&quot;FALSE&quot;"/></numFmts>
<cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="164" applyNumberFormat="1"/></cellXfs></styleSheet>`
	data := `<row r="1"><c r="A1" s="1"><v>1</v></c><c r="B1" s="1"><v>0</v></c><c r="C1" s="1"><v>10</v></c><c r="D1" s="1"><v>0.5</v></c></row>`
	wb, err := Read(sheetPkg(data, map[string]string{"xl/styles.xml": styles}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cellsOf(wb.Sheets[0]), "A1=b:TRUE B1=b:FALSE C1=n:10 D1=n:0.5"; got != want {
		t.Errorf("cells %q, want %q", got, want)
	}
}

func TestSharedFormulas(t *testing.T) {
	tests := []struct {
		name, data, want string
	}{
		{"column", `<row r="1"><c r="B1"><f t="shared" ref="B1:B3" si="0">A1*2</f><v>2</v></c></row>
			<row r="2"><c r="B2"><f t="shared" si="0"/><v>4</v></c></row><row r="3"><c r="B3"><f t="shared" si="0"/><v>6</v></c></row>`,
			"B1=n:2|A1*2 B2=n:4|A2*2 B3=n:6|A3*2"},
		{"row", `<row r="1"><c r="A2"><f t="shared" ref="A2:C2" si="1">A1+$A$1</f><v>0</v></c><c r="B2"><f t="shared" si="1"/><v>0</v></c><c r="C2"><f t="shared" si="1"/><v>0</v></c></row>`,
			"A2=n:0|A1+$A$1 B2=n:0|B1+$A$1 C2=n:0|C1+$A$1"},
		{"block", `<row r="1"><c r="C3"><f t="shared" ref="C3:D4" si="0">SUM(A1:B2)</f><v>0</v></c><c r="D3"><f t="shared" si="0"/><v>0</v></c></row>
			<row r="4"><c r="C4"><f t="shared" si="0"/><v>0</v></c><c r="D4"><f t="shared" si="0"/><v>0</v></c></row>`,
			"C3=n:0|SUM(A1:B2) D3=n:0|SUM(B1:C2) C4=n:0|SUM(A2:B3) D4=n:0|SUM(B2:C3)"},
		{"mixed refs", `<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">$A1*A$1</f><v>0</v></c></row><row r="2"><c r="B2"><f t="shared" si="0"/><v>0</v></c></row>`,
			"B1=n:0|$A1*A$1 B2=n:0|$A2*A$1"},
		{"two groups", `<row r="1"><c r="A1"><f t="shared" ref="A1:A2" si="0">C1</f><v>0</v></c><c r="B1"><f t="shared" ref="B1:B2" si="1">D1</f><v>0</v></c></row>
			<row r="2"><c r="A2"><f t="shared" si="0"/><v>0</v></c><c r="B2"><f t="shared" si="1"/><v>0</v></c></row>`,
			"A1=n:0|C1 B1=n:0|D1 A2=n:0|C2 B2=n:0|D2"},
		{"string literal", `<row r="1"><c r="B1" t="str"><f t="shared" ref="B1:B2" si="0">"A1"&amp;A1</f><v>x</v></c></row><row r="2"><c r="B2" t="str"><f t="shared" si="0"/><v>y</v></c></row>`,
			`B1=t:x|"A1"&A1 B2=t:y|"A1"&A2`},
		{"function name", `<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">LOG10(A1)</f><v>0</v></c></row><row r="2"><c r="B2"><f t="shared" si="0"/><v>0</v></c></row>`,
			"B1=n:0|LOG10(A1) B2=n:0|LOG10(A2)"},
		{"sheet qualified", `<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">'Other sheet'!A1+Data!B1</f><v>0</v></c></row><row r="2"><c r="B2"><f t="shared" si="0"/><v>0</v></c></row>`,
			"B1=n:0|'Other sheet'!A1+Data!B1 B2=n:0|'Other sheet'!A2+Data!B2"},
		{"master after follower", `<row r="1"><c r="B1"><f t="shared" si="0"/><v>0</v></c></row><row r="2"><c r="B2"><f t="shared" ref="B1:B2" si="0">A2</f><v>0</v></c></row>`,
			"B1=n:0|A1 B2=n:0|A2"},
		{"unknown si", `<row r="1"><c r="B1"><f t="shared" si="7"/><v>3</v></c></row>`, "B1=n:3"},
		{"xlfn master", `<row r="1"><c r="B1" t="str"><f t="shared" ref="B1:B2" si="0">_xlfn.CONCAT(A1,"x")</f><v>x</v></c></row><row r="2"><c r="B2" t="str"><f t="shared" si="0"/><v>x</v></c></row>`,
			`B1=t:x|CONCAT(A1,"x") B2=t:x|CONCAT(A2,"x")`},
		{"array", `<row r="1"><c r="A1"><f t="array" ref="A1:A3">B1:B3*2</f><v>2</v></c></row><row r="2"><c r="A2"><v>4</v></c></row><row r="3"><c r="A3"><v>6</v></c></row>`,
			"A1=n:2|B1:B3*2 A2=n:4 A3=n:6"},
		{"data table", `<row r="1"><c r="B2"><f t="dataTable" ref="B2:B3" dt2D="0" dtr="0" r1="A1"/><v>5</v></c></row>`, "B2=n:5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wb, err := Read(sheetPkg(tt.data, nil))
			if err != nil {
				t.Fatal(err)
			}
			if got := cellsOf(wb.Sheets[0]); got != tt.want {
				t.Errorf("cells\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestReadSharedStrings(t *testing.T) {
	tests := []struct{ name, si, want string }{
		{"plain", `<si><t>hello</t></si>`, "hello"},
		{"spaces", `<si><t xml:space="preserve">  two  </t></si>`, "  two  "},
		{"rich", `<si><r><t>bold</t></r><r><rPr><i/></rPr><t xml:space="preserve"> and italic</t></r></si>`, "bold and italic"},
		{"phonetic", `<si><t>東京</t><rPh sb="0" eb="2"><t>トウキョウ</t></rPh><phoneticPr fontId="1"/></si>`, "東京"},
		{"escape control", `<si><t>a_x0001_b</t></si>`, "a\x01b"},
		{"escape CR", `<si><t>a_x000D__x000A_b</t></si>`, "a\r\nb"},
		{"escape underscore", `<si><t>_x005F_x0041_</t></si>`, "_x0041_"},
		{"literal escape", `<si><t>_x0041_</t></si>`, "A"},
		{"not an escape", `<si><t>_x00G1_ and _x12</t></si>`, "_x00G1_ and _x12"},
		{"lower hex", `<si><t>_x00e9_</t></si>`, "é"},
		{"empty", `<si><t/></si>`, ""},
		{"no t", `<si></si>`, ""},
		{"newline", "<si><t>a\nb</t></si>", "a\nb"},
		{"entities", `<si><t>&lt;&amp;&gt;&quot;&apos;</t></si>`, `<&>"'`},
		{"char ref CR", `<si><t>a&#13;b</t></si>`, "a\rb"},
		{"prefixed", `<x:si xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><x:t>pre</x:t></x:si>`, "pre"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sst := `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` + tt.si + `</sst>`
			wb, err := Read(sheetPkg(`<row r="1"><c r="A1" t="s"><v>0</v></c></row>`, map[string]string{"xl/sharedStrings.xml": sst}))
			if err != nil {
				t.Fatal(err)
			}
			if got := wb.Sheets[0].Value(sheet.Addr{}); got.Kind != sheet.Text || got.Str != tt.want {
				t.Errorf("got %s, want %q", show(got), tt.want)
			}
		})
	}
}

func TestReadPackageVariants(t *testing.T) {
	strictWB := `<workbook xmlns="http://purl.oclc.org/ooxml/spreadsheetml/main" xmlns:r="http://purl.oclc.org/ooxml/officeDocument/relationships">
<sheets><sheet name="Strict" sheetId="1" r:id="rId1"/></sheets></workbook>`
	strictRels := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://purl.oclc.org/ooxml/officeDocument/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`
	strictRoot := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://purl.oclc.org/ooxml/officeDocument/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	strictSheet := `<worksheet xmlns="http://purl.oclc.org/ooxml/spreadsheetml/main"><sheetData><row r="1"><c r="A1"><v>3</v></c></row></sheetData></worksheet>`
	prefixed := `<x:worksheet xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><x:sheetData><x:row r="1"><x:c r="A1" t="inlineStr"><x:is><x:t>x</x:t></x:is></x:c></x:row></x:sheetData></x:worksheet>`
	prefixedWB := `<x:workbook xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><x:sheets><x:sheet name="P" sheetId="1" r:id="rId1"/></x:sheets></x:workbook>`
	absRels := strings.ReplaceAll(testWorkbookRels, `Target="worksheets/sheet1.xml"`, `Target="/xl/worksheets/sheet1.xml"`)
	dotRels := strings.ReplaceAll(testWorkbookRels, `Target="worksheets/sheet1.xml"`, `Target="./worksheets/../worksheets/sheet1.xml"`)
	otherPlace := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="/book/main.xml"/></Relationships>`
	otherRels := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="../data/s.xml"/></Relationships>`
	sheetOne := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData></worksheet>`
	contentTypes := `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/book/main.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`
	utf16 := func(s string) string {
		b := []byte{0xFF, 0xFE}
		for _, r := range s {
			b = append(b, byte(r), byte(r>>8))
		}
		return string(b)
	}

	tests := []struct {
		name  string
		parts map[string]string
		check func(*sheet.Workbook) string
	}{
		{"strict", map[string]string{"_rels/.rels": strictRoot, "xl/workbook.xml": strictWB, "xl/_rels/workbook.xml.rels": strictRels, "xl/worksheets/sheet1.xml": strictSheet},
			func(wb *sheet.Workbook) string { return wb.Sheets[0].Name + " " + cellsOf(wb.Sheets[0]) }},
		{"prefixed", map[string]string{"xl/workbook.xml": prefixedWB, "xl/worksheets/sheet1.xml": prefixed},
			func(wb *sheet.Workbook) string { return wb.Sheets[0].Name + " " + cellsOf(wb.Sheets[0]) }},
		{"absolute target", map[string]string{"xl/_rels/workbook.xml.rels": absRels},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"dotted target", map[string]string{"xl/_rels/workbook.xml.rels": dotRels},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"workbook elsewhere", map[string]string{"_rels/.rels": otherPlace, "xl/workbook.xml": "", "xl/_rels/workbook.xml.rels": "",
			"book/main.xml": testWorkbook, "book/_rels/main.xml.rels": otherRels, "data/s.xml": sheetOne},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"no root rels", map[string]string{"_rels/.rels": ""},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"found by content type", map[string]string{"_rels/.rels": "", "xl/workbook.xml": "", "xl/_rels/workbook.xml.rels": "",
			"[Content_Types].xml": contentTypes, "book/main.xml": testWorkbook, "book/_rels/main.xml.rels": otherRels, "data/s.xml": sheetOne},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"upper case names", map[string]string{"xl/worksheets/sheet1.xml": "", "XL/Worksheets/Sheet1.XML": sheetOne},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"missing sheet part", map[string]string{"xl/worksheets/sheet1.xml": ""},
			func(wb *sheet.Workbook) string { return wb.Sheets[0].Name + " " + cellsOf(wb.Sheets[0]) }},
		{"missing styles and strings", map[string]string{"xl/sharedStrings.xml": ""},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"utf-16 part", map[string]string{"xl/worksheets/sheet1.xml": utf16(`<?xml version="1.0" encoding="UTF-16"?>` + sheetOne)},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"utf-8 BOM", map[string]string{"xl/workbook.xml": "\uFEFF" + testWorkbook},
			func(wb *sheet.Workbook) string { return wb.Sheets[0].Name }},
		{"latin1 declared", map[string]string{"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="ISO-8859-1"?>` + sheetOne},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"chart sheet skipped", map[string]string{
			"xl/workbook.xml": strings.Replace(testWorkbook, `</sheets>`, `<sheet name="Chart" sheetId="2" r:id="rId9"/></sheets>`, 1),
			"xl/_rels/workbook.xml.rels": strings.Replace(testWorkbookRels, `</Relationships>`,
				`<Relationship Id="rId9" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/chartsheet" Target="chartsheets/sheet1.xml"/></Relationships>`, 1)},
			func(wb *sheet.Workbook) string { return fmt.Sprint(len(wb.Sheets)) }},
		{"external relationship ignored", map[string]string{"xl/_rels/workbook.xml.rels": strings.Replace(testWorkbookRels, `</Relationships>`,
			`<Relationship Id="rId8" Type="http://x/hyperlink" Target="http://example.com/" TargetMode="External"/></Relationships>`, 1)},
			func(wb *sheet.Workbook) string { return cellsOf(wb.Sheets[0]) }},
		{"sheet without name", map[string]string{"xl/workbook.xml": strings.Replace(testWorkbook, `name="S" `, "", 1)},
			func(wb *sheet.Workbook) string { return wb.Sheets[0].Name }},
		{"date1904", map[string]string{"xl/workbook.xml": strings.Replace(testWorkbook, `<sheets>`, `<workbookPr date1904="true"/><sheets>`, 1)},
			func(wb *sheet.Workbook) string { return fmt.Sprint(wb.Date1904) }},
		{"defined names", map[string]string{"xl/workbook.xml": strings.Replace(testWorkbook, `</sheets>`,
			`</sheets><definedNames><definedName name="G">S!$A$1</definedName><definedName name="L" localSheetId="0">S!$B$1</definedName>`+
				`<definedName name="Bad" localSheetId="5">1</definedName><definedName name="_xlnm.Print_Area" localSheetId="0">S!$A$1:$C$3</definedName>`+
				`<definedName name="F">_xlfn.CONCAT("a")</definedName><definedName>nameless</definedName></definedNames>`, 1)},
			func(wb *sheet.Workbook) string {
				var out []string
				for k, v := range wb.Names {
					out = append(out, k+"="+v)
				}
				sort.Strings(out)
				return strings.Join(out, " ")
			}},
	}
	want := map[string]string{
		"strict":                        "Strict A1=n:3",
		"prefixed":                      "P A1=t:x",
		"absolute target":               "A1=n:1",
		"dotted target":                 "A1=n:1",
		"workbook elsewhere":            "A1=n:1",
		"no root rels":                  "A1=n:1",
		"found by content type":         "A1=n:1",
		"upper case names":              "A1=n:1",
		"missing sheet part":            "S ",
		"missing styles and strings":    "A1=n:1",
		"utf-16 part":                   "A1=n:1",
		"utf-8 BOM":                     "S",
		"latin1 declared":               "A1=n:1",
		"chart sheet skipped":           "1",
		"external relationship ignored": "A1=n:1",
		"sheet without name":            "Sheet1",
		"date1904":                      "true",
		"defined names":                 `F=CONCAT("a") G=S!$A$1 S!L=S!$B$1 S!_xlnm.Print_Area=S!$A$1:$C$3`,
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parts := tt.parts
			if _, ok := parts["xl/worksheets/sheet1.xml"]; !ok {
				parts["xl/worksheets/sheet1.xml"] = sheetOne
			}
			wb, err := Read(sheetPkg("", parts))
			if err != nil {
				t.Fatal(err)
			}
			if got := tt.check(wb); got != want[tt.name] {
				t.Errorf("got %q, want %q", got, want[tt.name])
			}
		})
	}
}

func TestReadLayout(t *testing.T) {
	sheetXML := func(body string) map[string]string {
		return map[string]string{"xl/worksheets/sheet1.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` + body + `</worksheet>`}
	}
	tests := []struct {
		name, body string
		check      func(*sheet.Sheet) string
		want       string
	}{
		{"frozen rows", `<sheetViews><sheetView workbookViewId="0"><pane ySplit="2" topLeftCell="A3" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetData/>`,
			frozen, "2,0"},
		{"frozen both", `<sheetViews><sheetView><pane xSplit="1" ySplit="3" state="frozen"/></sheetView></sheetViews>`, frozen, "3,1"},
		{"frozen float", `<sheetViews><sheetView><pane xSplit="2.0" ySplit="1.0" state="frozen"/></sheetView></sheetViews>`, frozen, "1,2"},
		{"frozenSplit", `<sheetViews><sheetView><pane xSplit="1" state="frozenSplit"/></sheetView></sheetViews>`, frozen, "0,1"},
		{"split not frozen", `<sheetViews><sheetView><pane xSplit="1200" ySplit="800" state="split"/></sheetView></sheetViews>`, frozen, "0,0"},
		{"no state", `<sheetViews><sheetView><pane xSplit="1200"/></sheetView></sheetViews>`, frozen, "0,0"},
		{"second view ignored", `<sheetViews><sheetView/><sheetView><pane ySplit="4" state="frozen"/></sheetView></sheetViews>`, frozen, "0,0"},
		{"custom view ignored", `<customSheetViews><customSheetView><pane ySplit="4" state="frozen"/></customSheetView></customSheetViews>`, frozen, "0,0"},
		{"col width", `<cols><col min="2" max="2" width="20" customWidth="1"/></cols>`, widths, "B=105"},
		{"col span", `<cols><col min="1" max="3" width="13" customWidth="1"/></cols>`, widths, "A=68.25 B=68.25 C=68.25"},
		{"default width skipped", `<cols><col min="1" max="16384" width="9.140625" style="1"/></cols>`, widths, ""},
		{"non-custom other width kept", `<cols><col min="1" max="1" width="20"/></cols>`, widths, "A=105"},
		{"sheet default width", `<sheetFormatPr defaultColWidth="20"/><cols><col min="1" max="1" width="20"/><col min="2" max="2" width="20" customWidth="1"/></cols>`, widths, "B=105"},
		{"col max clamped", `<cols><col min="16383" max="99999" width="20" customWidth="1"/></cols>`, widths, "XFC=105 XFD=105"},
		{"bad col", `<cols><col min="3" max="1" width="20"/><col min="x" max="2" width="20"/><col min="0" max="1" width="20"/></cols>`, widths, ""},
		{"hidden col", `<cols><col min="4" max="5" width="0" hidden="1"/></cols>`, hiddenCols, "D E"},
		{"hidden col keeps width", `<cols><col min="4" max="4" width="20" hidden="true" customWidth="1"/></cols>`, func(s *sheet.Sheet) string { return widths(s) + "|" + hiddenCols(s) }, "D=105|D"},
		{"row height", `<sheetData><row r="2" ht="30" customHeight="1"/></sheetData>`, heights, "2=30"},
		{"row height auto different", `<sheetData><row r="2" ht="21"/></sheetData>`, heights, "2=21"},
		{"row height default skipped", `<sheetData><row r="2" ht="15"/></sheetData>`, heights, ""},
		{"sheet default height", `<sheetFormatPr defaultRowHeight="12.8"/><sheetData><row r="1" ht="12.8"/><row r="2" ht="12.8" customHeight="true"/></sheetData>`, heights, "2=12.8"},
		{"hidden row", `<sheetData><row r="3" hidden="1"/><row r="4" hidden="0"/></sheetData>`, hiddenRows, "3"},
		{"merges", `<mergeCells count="2"><mergeCell ref="A1:B2"/><mergeCell ref="d4:c3"/></mergeCells>`, merges, "A1:B2 C3:D4"},
		{"bad merges", `<mergeCells><mergeCell ref="A1"/><mergeCell ref="X"/><mergeCell/></mergeCells>`, merges, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wb, err := Read(sheetPkg("", sheetXML(tt.body)))
			if err != nil {
				t.Fatal(err)
			}
			if got := tt.check(wb.Sheets[0]); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func frozen(s *sheet.Sheet) string { return fmt.Sprintf("%d,%d", s.FrozenRows, s.FrozenCols) }

func widths(s *sheet.Sheet) string {
	var out []string
	for _, c := range keys(s.ColWidths, nil) {
		out = append(out, fmt.Sprintf("%s=%g", sheet.ColName(c), s.ColWidths[c]))
	}
	return strings.Join(out, " ")
}

func heights(s *sheet.Sheet) string {
	var out []string
	for _, r := range keys(s.RowHeights, nil) {
		out = append(out, fmt.Sprintf("%d=%g", r+1, s.RowHeights[r]))
	}
	return strings.Join(out, " ")
}

func hiddenCols(s *sheet.Sheet) string {
	var out []string
	for _, c := range keys(s.HiddenCols, nil) {
		out = append(out, sheet.ColName(c))
	}
	return strings.Join(out, " ")
}

func hiddenRows(s *sheet.Sheet) string {
	var out []string
	for _, r := range keys(s.HiddenRows, nil) {
		out = append(out, fmt.Sprint(r+1))
	}
	return strings.Join(out, " ")
}

func merges(s *sheet.Sheet) string { return mergeList(s.Merges) }

func TestReadStyles(t *testing.T) {
	styles := `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<numFmts count="2"><numFmt numFmtId="164" formatCode="0.000"/><numFmt numFmtId="14" formatCode="dd/mm/yyyy"/></numFmts>
<fonts count="5">
 <font><sz val="11"/><color theme="1"/><name val="Calibri"/></font>
 <font><b/><i val="0"/><u val="none"/><sz val="14"/><color rgb="FFFF0000"/><name val="Arial"/></font>
 <font><b val="false"/><i/><u val="double"/><strike/><sz val="11"/><color indexed="12"/><name val="Calibri"/></font>
 <font><sz val="10"/><color theme="4" tint="0.5"/><name val="Courier"/></font>
 <font><strike val="1"/><color auto="1"/><name val="Calibri"/><sz val="11"/></font>
</fonts>
<fills count="6">
 <fill><patternFill patternType="none"/></fill>
 <fill><patternFill patternType="gray125"/></fill>
 <fill><patternFill patternType="solid"><fgColor rgb="FFFFFF00"/><bgColor indexed="64"/></patternFill></fill>
 <fill><patternFill patternType="darkGrid"><fgColor theme="5"/></patternFill></fill>
 <fill><patternFill><fgColor rgb="FF00FF00"/></patternFill></fill>
 <fill><gradientFill degree="90"><stop position="0"><color rgb="FF0000FF"/></stop><stop position="1"><color rgb="FFFFFFFF"/></stop></gradientFill></fill>
</fills>
<borders count="3">
 <border><left/><right/><top/><bottom/><diagonal/></border>
 <border><left style="thin"><color indexed="64"/></left><right style="medium"><color rgb="FFFF0000"/></right><top style="dashDot"/><bottom style="double"><color theme="4"/></bottom></border>
 <border><start style="thick"/><end style="hair"/><top style="bogus"/></border>
</borders>
<cellXfs count="12">
 <xf numFmtId="0" fontId="0" fillId="0" borderId="0"/>
 <xf numFmtId="164" fontId="1" fillId="2" borderId="1" applyNumberFormat="1"/>
 <xf numFmtId="14" fontId="2" fillId="3" borderId="2"/>
 <xf numFmtId="10" fontId="3" fillId="4" borderId="0"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>
 <xf numFmtId="0" fontId="4" fillId="5" borderId="0"><alignment horizontal="centerContinuous" vertical="top" indent="2"/></xf>
 <xf numFmtId="999" fontId="99" fillId="99" borderId="99"><alignment horizontal="distributed" vertical="justify" wrapText="true"/></xf>
 <xf numFmtId="49" fontId="0"><alignment horizontal="right" indent="300"/></xf>
 <xf numFmtId="0" fontId="0" applyFont="0"/>
</cellXfs></styleSheet>`
	var data strings.Builder
	data.WriteString(`<row r="1">`)
	for i := 0; i < 9; i++ {
		fmt.Fprintf(&data, `<c r="%s" s="%d"><v>1</v></c>`, sheet.Addr{Col: i}, i)
	}
	data.WriteString(`<c r="J1" s="-1"><v>1</v></c><c r="K1" s="x"><v>1</v></c></row>`)
	wb, err := Read(sheetPkg(data.String(), map[string]string{"xl/styles.xml": styles}))
	if err != nil {
		t.Fatal(err)
	}
	s := wb.Sheets[0]
	want := []sheet.Style{
		{},
		{Font: "Arial", Size: 14, Bold: true, Color: "FF0000", Fill: "FFFF00", NumFmt: "0.000",
			Left: sheet.Border{Line: 1}, Right: sheet.Border{Line: 2, Color: "FF0000"}, Top: sheet.Border{Line: 9}, Bottom: sheet.Border{Line: 6, Color: "4472C4"}},
		{Italic: true, Underline: true, Strike: true, Color: "0000FF", Fill: "ED7D31", NumFmt: "dd/mm/yyyy",
			Left: sheet.Border{Line: 5}, Right: sheet.Border{Line: 7}},
		{Font: "Courier", Size: 10, Color: "A1B8E1", NumFmt: "0.00%", HAlign: sheet.AlignCenter, VAlign: sheet.VAlignMiddle, Wrap: true},
		{Strike: true, Fill: "0000FF", HAlign: sheet.AlignCenter, VAlign: sheet.VAlignTop, Indent: 2},
		{HAlign: sheet.AlignJustify, VAlign: sheet.VAlignMiddle, Wrap: true},
		{NumFmt: "@", HAlign: sheet.AlignRight, Indent: 250},
		{},
		{}, // s=8: past the cellXfs
		{}, // s=-1
		{}, // s=x
	}
	for i, w := range want {
		t.Run(fmt.Sprintf("xf%d", i), func(t *testing.T) {
			got := wb.CellStyle(s, sheet.Addr{Col: i})
			if !closeStyle(got, w) {
				t.Errorf("got %+v\nwant %+v", got, w)
			}
		})
	}
}

// closeStyle compares styles, colours within one step per channel (tints).
func closeStyle(a, b sheet.Style) bool {
	if !closeColor(a.Color, b.Color, 1) && a.Color != b.Color {
		return false
	}
	a.Color = b.Color
	return a == b
}

func TestISODates(t *testing.T) {
	tests := []struct {
		s        string
		date1904 bool
		want     float64
	}{
		{"1899-12-30", false, 0},
		{"1899-12-31", false, 0},
		{"1900-01-01", false, 1},
		{"1900-02-28", false, 59},
		{"1900-03-01", false, 61},
		{"1970-01-01", false, 25569},
		{"2000-01-01", false, 36526},
		{"2024-02-29", false, 45351},
		{"2024-03-15T18:00:00", false, 45366.75},
		{"2024-03-15T18:00:00.5", false, 45366.75 + 0.5/86400},
		{"2024-03-15T18:00:00+02:00", false, 45366.75},
		{"2024-03-15 06:00:00", false, 45366.25},
		{"2024-03-15T06:00", false, 45366.25},
		{"9999-12-31", false, 2958465},
		{"1904-01-01", true, 0},
		{"1904-01-02", true, 1},
		{"2024-03-15", true, 45366 - 1462},
		{"12:00:00", false, 0.5},
		{"06:00:00", true, 0.25},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s/%v", tt.s, tt.date1904), func(t *testing.T) {
			got, ok := parseISODate(tt.s, tt.date1904)
			if !ok || math.Abs(got-tt.want) > 1e-9 {
				t.Errorf("parseISODate(%q) = %v, %v; want %v", tt.s, got, ok, tt.want)
			}
		})
	}
	for _, bad := range []string{"", "2024", "2024-13-01", "2024-02-30", "tomorrow", "2024-03-15T25:00:00"} {
		t.Run("bad "+bad, func(t *testing.T) {
			if got, ok := parseISODate(bad, false); ok {
				t.Errorf("parseISODate(%q) = %v", bad, got)
			}
		})
	}
	if got := DateToSerial(time.Date(2024, 3, 15, 0, 0, 0, 0, time.FixedZone("x", 5*3600)), false); got != 45366 {
		t.Errorf("zone is not ignored: %v", got)
	}
}

func TestReadMalformed(t *testing.T) {
	good := sheetPkg(`<row r="1"><c r="A1"><v>1</v></c></row>`, nil)
	tests := []struct {
		name    string
		data    []byte
		wantErr bool
	}{
		{"nil", nil, true},
		{"empty", []byte{}, true},
		{"text", []byte("hello, world"), true},
		{"zip header only", []byte("PK\x03\x04"), true},
		{"truncated", good[:len(good)/2], true},
		{"empty zip", zipParts(map[string]string{}), true},
		{"no workbook", zipParts(map[string]string{"foo.txt": "x"}), true},
		{"workbook not xml", sheetPkg("", map[string]string{"xl/workbook.xml": "not xml <"}), true},
		{"workbook other root", sheetPkg("", map[string]string{"xl/workbook.xml": "<foo/>"}), true},
		{"workbook empty", sheetPkg("", map[string]string{"xl/workbook.xml": " "}), true},
		{"no sheets", sheetPkg("", map[string]string{"xl/workbook.xml": `<workbook><sheets/></workbook>`}), true},
		{"sheet broken", sheetPkg(`<row r="1"><c r="A1"><v>1</v></c></row`, nil), true},
		{"sheet bad tag", sheetPkg(`<row r="1"><c r="A1"><v>1</v></c></row><`, nil), true},
		{"sheet not xml", sheetPkg("", map[string]string{"xl/worksheets/sheet1.xml": "\x00\x01\x02"}), true},
		{"styles broken", sheetPkg("", map[string]string{"xl/styles.xml": "<styleSheet><fonts>"}), false},
		{"styles not xml", sheetPkg("", map[string]string{"xl/styles.xml": "<<<"}), false},
		{"strings broken", sheetPkg("", map[string]string{"xl/sharedStrings.xml": "<sst><si><t>x"}), true},
		{"rels broken", sheetPkg("", map[string]string{"xl/_rels/workbook.xml.rels": "<<"}), true},
		{"root rels broken", sheetPkg("", map[string]string{"_rels/.rels": "<<"}), false},
		{"theme broken", sheetPkg("", map[string]string{"xl/theme/theme1.xml": "<<"}), false},
		{"huge numbers", sheetPkg(`<row r="99999999999"><c r="A99999999999"><v>1</v></c></row>`, nil), false},
		{"negative row", sheetPkg(`<row r="-5"><c><v>1</v></c></row>`, nil), false},
		{"style index huge", sheetPkg(`<row r="1"><c r="A1" s="99999999999999999999"><v>1</v></c></row>`, nil), false},
		{"deep nesting", sheetPkg(strings.Repeat("<x>", 10000)+strings.Repeat("</x>", 10000), nil), false},
		{"many unknown attributes", sheetPkg(`<row r="1" a="1" b="2"><c r="A1" zz="1" t="s" q="?"><v>0</v></c></row>`, nil), false},
		{"good", good, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wb, err := Read(tt.data)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error %v", err, tt.wantErr)
			}
			if err == nil && (wb == nil || len(wb.Sheets) == 0) {
				t.Fatal("no workbook without an error")
			}
		})
	}
}

// FuzzRead checks that Read never panics and that what it reads can be
// written and read back the same.
func FuzzRead(f *testing.F) {
	f.Add(sheetPkg(`<row r="1"><c r="A1"><v>1</v></c><c r="B1" t="s"><v>1</v></c></row>`, nil))
	f.Add(sheetPkg(`<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">A1*2</f><v>2</v></c></row><row r="2"><c r="B2"><f t="shared" si="0"/></c></row>`, nil))
	f.Add([]byte("PK\x03\x04garbage"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		wb, err := Read(data)
		if err != nil {
			return
		}
		out, err := Write(wb)
		if err != nil {
			t.Fatalf("Write: %v", err)
		}
		again, err := Read(out)
		if err != nil {
			t.Fatalf("read back: %v", err)
		}
		if len(again.Sheets) != len(wb.Sheets) {
			t.Fatalf("%d sheets, then %d", len(wb.Sheets), len(again.Sheets))
		}
	})
}

// TestLambdaRoundTrip checks that the names of LET and LAMBDA get the
// prefixes that Excel needs, and lose them when read.
func TestLambdaRoundTrip(t *testing.T) {
	wb := sheet.New()
	formulas := []string{
		"LET(x,2,LAMBDA(a,[b],IF(ISOMITTED(b),a*x,b))(4))",
		"SUM(BYROW(A1:B2,SUM))",
		"SORTBY(A1:A2,B1:B2)",
		"NETWORKDAYS.INTL(1,20)",
		"DOUBLE(4)",
	}
	for i, f := range formulas {
		wb.Sheets[0].SetFormula(sheet.Addr{Row: i, Col: 3}, f)
	}
	wb.Names["DOUBLE"] = "LAMBDA(n,n*2)"
	data, err := Write(wb)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		all += string(b)
	}
	for _, want := range []string{
		"_xlfn.LET(_xlpm.x,2,_xlfn.LAMBDA(_xlpm.a,_xlop.b,IF(_xlfn.ISOMITTED(_xlpm.b),_xlpm.a*_xlpm.x,_xlpm.b))(4))",
		"SUM(_xlfn.BYROW(A1:B2,_xleta.SUM))",
		">_xlfn.SORTBY(A1:A2,B1:B2)<",
		">NETWORKDAYS.INTL(1,20)<",
		"_xlfn.LAMBDA(_xlpm.n,_xlpm.n*2)<",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the file lacks %s", want)
		}
	}
	back, err := Read(data)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range formulas {
		if c := back.Sheets[0].Cell(sheet.Addr{Row: i, Col: 3}); c == nil || c.Formula != f {
			t.Errorf("read back %v, want %s", c, f)
		}
	}
	if back.Names["DOUBLE"] != "LAMBDA(n,n*2)" {
		t.Errorf("name = %q", back.Names["DOUBLE"])
	}
}
