package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// repack changes the parts of a package: nil data removes a part.
func repack(t *testing.T, data []byte, change func(name, content string) string, extra map[string]string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	put := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, content)
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		put(f.Name, change(f.Name, string(b)))
	}
	for n, c := range extra {
		put(n, c)
	}
	zw.Close()
	return out.Bytes()
}

func parts(t *testing.T, data []byte) map[string]string {
	out := map[string]string{}
	repack(t, data, func(n, c string) string { out[n] = c; return c }, nil)
	return out
}

const (
	keptXML = `<conditionalFormatting sqref="A1:A3"><cfRule type="cellIs" dxfId="0" priority="1" operator="greaterThan"><formula>1</formula></cfRule></conditionalFormatting>` +
		`<dataValidations count="1"><dataValidation type="list" allowBlank="1" sqref="B1"><formula1>"a,b"</formula1></dataValidation></dataValidations>`
	linksXMLText = `<hyperlinks><hyperlink ref="A1" r:id="rId1"/><hyperlink ref="A2" r:id="gone"/></hyperlinks>`
	pageXML      = `<pageMargins left="1" right="1" top="1" bottom="1" header="0.5" footer="0.5"/><pageSetup orientation="landscape" r:id="rId9"/><headerFooter><oddFooter>&amp;P</oddFooter></headerFooter>`
)

// keptFile is a workbook with content the model does not know.
func keptFile(t *testing.T) []byte {
	t.Helper()
	wb := sheet.New()
	wb.Sheets[0].SetValue(sheet.Addr{}, sheet.Num(5))
	h := wb.AddSheet()
	h.State = sheet.Hidden
	data, err := Write(wb)
	if err != nil {
		t.Fatal(err)
	}
	const rel = `http://schemas.openxmlformats.org/officeDocument/2006/relationships`
	return repack(t, data, func(name, c string) string {
		switch name {
		case "xl/worksheets/sheet1.xml":
			c = strings.Replace(c, "<sheetViews>", `<sheetPr><tabColor rgb="FFFF0000"/></sheetPr><sheetViews>`, 1)
			c = strings.Replace(c, "<sheetView", `<sheetView showGridLines="0"`, 2)
			c = strings.Replace(c, `<sheetView showGridLines="0"s>`, "<sheetViews>", 1)
			c = strings.Replace(c, defaultMargins, keptXML+linksXMLText+pageXML+`<drawing r:id="rId2"/>`, 1)
		case "[Content_Types].xml":
			c = strings.Replace(c, "<Override", `<Default Extension="png" ContentType="image/png"/><Override PartName="/xl/drawings/drawing1.xml" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/><Override`, 1)
		case "xl/styles.xml":
			c = strings.Replace(c, `<dxfs count="0"/>`, `<dxfs count="1"><dxf><font><color rgb="FF9C0006"/></font></dxf></dxfs>`, 1)
		}
		return c
	}, map[string]string{
		"xl/worksheets/_rels/sheet1.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/hyperlink" Target="https://example.com/?a=1&amp;b=2" TargetMode="External"/><Relationship Id="rId2" Type="` + rel + `/drawing" Target="../drawings/drawing1.xml"/></Relationships>`,
		"xl/drawings/drawing1.xml":            `<xdr:wsDr xmlns:xdr="x" xmlns:r="r"><a r:embed="rId1"/></xdr:wsDr>`,
		"xl/drawings/_rels/drawing1.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/image" Target="../media/image1.png"/></Relationships>`,
		"xl/media/image1.png":                 "\x89PNG picture",
	})
}

func TestKeep(t *testing.T) {
	wb, err := Read(keptFile(t))
	if err != nil {
		t.Fatal(err)
	}
	wb.Sheets[0].Tables = []*sheet.Table{{Name: "T", Ref: sheet.Range{From: sheet.Addr{Row: 5}, To: sheet.Addr{Row: 6}}, Header: true, Columns: []sheet.TableColumn{{Name: "x"}}}}
	wb.Sheets[0].SetValue(sheet.Addr{Row: 5}, sheet.Str("x"))
	for round := range 2 {
		data, err := Write(wb)
		if err != nil {
			t.Fatal(err)
		}
		p := parts(t, data)
		s := p["xl/worksheets/sheet1.xml"]
		at := 0
		for _, x := range []string{`<sheetPr><tabColor rgb="FFFF0000"/></sheetPr>`, `showGridLines="0"`, "<sheetData>", keptXML, `<hyperlinks><hyperlink ref="A1" r:id="rId1"/></hyperlinks>`,
			`<pageMargins left="1"`, `<pageSetup orientation="landscape"/>`, `<headerFooter>`, `<drawing r:id="rId2"/>`, `<tablePart r:id="table1"/>`} {
			i := strings.Index(s, x)
			if i < at {
				t.Fatalf("round %d: %s missing or in the wrong place:\n%s", round, x, s)
			}
			at = i
		}
		if strings.Count(s, "<pageMargins") != 1 {
			t.Error("page margins twice")
		}
		for name, want := range map[string]string{
			"xl/worksheets/_rels/sheet1.xml.rels": `Target="https://example.com/?a=1&amp;b=2" TargetMode="External"`,
			"xl/drawings/_rels/drawing1.xml.rels": `Target="/xl/media/image1.png"`,
			"xl/media/image1.png":                 "\x89PNG picture",
			"xl/styles.xml":                       `<dxf><font><color rgb="FF9C0006"/></font></dxf>`,
			"xl/workbook.xml":                     `state="hidden"`,
			"[Content_Types].xml":                 `<Default Extension="png" ContentType="image/png"/>`,
		} {
			if !strings.Contains(p[name], want) {
				t.Errorf("round %d: %s has no %s:\n%s", round, name, want, p[name])
			}
		}
		if wb, err = Read(data); err != nil {
			t.Fatal(err)
		}
	}
	if len(wb.Keep.Lost) > 0 {
		t.Errorf("lost: %v", wb.Keep.Lost)
	}
}

func TestLost(t *testing.T) {
	data := repack(t, keptFile(t), func(name, c string) string {
		if name == "xl/_rels/workbook.xml.rels" {
			c = strings.Replace(c, "</Relationships>", `<Relationship Id="rIdM" Type="http://schemas.microsoft.com/office/2006/relationships/vbaProject" Target="vbaProject.bin"/></Relationships>`, 1)
		}
		return c
	}, nil)
	wb, err := Read(data)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(wb.Keep.Lost, "macros are lost") {
		t.Errorf("lost: %v", wb.Keep.Lost)
	}
}
