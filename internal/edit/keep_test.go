package edit

import (
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// keepSome gives the first sheet a conditional format, a validation, links, a
// comment and a chart, as they are in a file.
func keepSome(d *Doc) {
	s := d.WB.Sheets[0]
	s.Keep.Elements = []sheet.Element{
		{Name: "conditionalFormatting", XML: `<conditionalFormatting sqref="B2:B5 D2"><cfRule type="expression" dxfId="0" priority="1"><formula>B2&gt;$C$1</formula></cfRule></conditionalFormatting>`},
		{Name: "dataValidations", XML: `<dataValidations count="2"><dataValidation type="list" sqref="A3"><formula1>Sheet1!$C$1:$C$4</formula1></dataValidation><dataValidation type="whole" sqref="A6"><formula1>1</formula1></dataValidation></dataValidations>`},
		{Name: "hyperlinks", XML: `<hyperlinks><hyperlink ref="A3" location="Sheet1!B4" display="x"/></hyperlinks>`},
		{Name: "drawing", XML: `<drawing r:id="rId1"/>`},
	}
	s.Keep.Links = []sheet.Link{{ID: "rId1", Type: "t/drawing", Target: "xl/drawings/drawing1.xml"}, {ID: "rId2", Type: "t/comments", Target: "xl/comments1.xml"}}
	d.WB.Keep.Parts = map[string]*sheet.Part{
		"xl/drawings/drawing1.xml": {Data: []byte(`<a><xdr:from><xdr:col>1</xdr:col><xdr:row>5</xdr:row></xdr:from></a>`), Links: []sheet.Link{{ID: "rId1", Target: "xl/charts/chart1.xml"}}},
		"xl/charts/chart1.xml":     {Data: []byte(`<c:val><c:f>Sheet1!$B$2:$B$5</c:f></c:val>`)},
		"xl/comments1.xml":         {Data: []byte(`<comments><comment ref="B4"><text/></comment></comments>`)},
	}
}

func kept(d *Doc, si int) string {
	var b strings.Builder
	for _, e := range d.WB.Sheets[si].Keep.Elements {
		b.WriteString(e.XML + "\n")
	}
	for _, l := range d.WB.Sheets[si].Keep.Links {
		p := d.WB.Keep.Parts[l.Target]
		b.Write(p.Data)
		for _, l := range p.Links {
			b.Write(d.WB.Keep.Parts[l.Target].Data)
		}
	}
	return b.String()
}

func TestKeptFollows(t *testing.T) {
	tests := []struct {
		name       string
		do         func(d *Doc)
		has, hasnt []string
	}{
		{"insert rows", func(d *Doc) { d.Insert(0, formula.Rows, 2, 2) },
			[]string{`sqref="B2:B7 D2"`, `<formula>B2&gt;$C$1<`, `sqref="A5"`, `$C$1:$C$6`, `ref="A5" location="Sheet1!B6"`,
				`<xdr:row>7<`, `<xdr:col>1<`, `Sheet1!$B$2:$B$7`, `comment ref="B6"`}, nil},
		{"delete columns", func(d *Doc) { d.Insert(0, formula.Cols, 0, -1) },
			[]string{`sqref="A2:A5 C2"`, `A2&gt;$B$1`, `<xdr:col>0<`, `$A$2:$A$5`, `comment ref="A4"`},
			[]string{"dataValidation", "hyperlink"}},
		{"delete one rule", func(d *Doc) { d.Insert(0, formula.Rows, 5, -1) },
			[]string{`<dataValidations count="1">`, `sqref="A3"`}, []string{`type="whole"`}},
		{"rename", func(d *Doc) { d.RenameSheet(0, "My data") },
			[]string{`<formula1>&apos;My data&apos;!$C$1:$C$4<`, `<c:f>&apos;My data&apos;!$B$2:$B$5<`}, []string{"Sheet1"}},
		{"cut and paste", func(d *Doc) { d.Paste(0, rng("F2"), d.Copy(0, rng("B2:B5"), true)) },
			[]string{`<c:f>Sheet1!$F$2:$F$5<`, `sqref="F2:F5 D2"`, `comment ref="F4"`}, nil},
	}
	for _, tt := range tests {
		d := newDoc(t, "B2=1", "B3=2", "B4=3", "B5=4")
		keepSome(d)
		before := kept(d, 0)
		tt.do(d)
		got := kept(d, 0)
		for _, x := range tt.has {
			if !strings.Contains(got, x) {
				t.Errorf("%s: no %s in\n%s", tt.name, x, got)
			}
		}
		for _, x := range tt.hasnt {
			if strings.Contains(got, x) {
				t.Errorf("%s: still %s in\n%s", tt.name, x, got)
			}
		}
		if !d.Undo() || kept(d, 0) != before {
			t.Errorf("%s: undo gives\n%s", tt.name, kept(d, 0))
		}
	}
}

// Only a chart changes; that is a step to undo too.
func TestKeptPartUndo(t *testing.T) {
	d := newDoc(t)
	keepSome(d)
	d.WB.Sheets[0].Keep.Elements = d.WB.Sheets[0].Keep.Elements[3:]
	d.Insert(0, formula.Rows, 2, 1)
	if !d.Undo() || !strings.Contains(kept(d, 0), "$B$2:$B$5") {
		t.Errorf("not undone:\n%s", kept(d, 0))
	}
}

func TestDuplicateKept(t *testing.T) {
	d := newDoc(t, "B2=1")
	keepSome(d)
	before := kept(d, 0)
	d.DuplicateSheet(0)
	if kept(d, 0) != before {
		t.Errorf("the sheet itself changed:\n%s", kept(d, 0))
	}
	got := kept(d, 1)
	if strings.Contains(got, "Sheet1!") || !strings.Contains(got, "Sheet1 (2)") {
		t.Errorf("the copy refers to the sheet:\n%s", got)
	}
	for _, l := range d.WB.Sheets[1].Keep.Links {
		if l == d.WB.Sheets[0].Keep.Links[0] || l == d.WB.Sheets[0].Keep.Links[1] {
			t.Errorf("shared part %s", l.Target)
		}
	}
}

func TestHideSheet(t *testing.T) {
	d := newDoc(t)
	d.AddSheet(0)
	if err := d.HideSheet(0, true); err != nil {
		t.Fatal(err)
	}
	if d.HideSheet(1, true) == nil || d.DeleteSheet(1) == nil {
		t.Error("the last visible sheet went away")
	}
	d.Undo()
	if d.WB.Sheets[0].State != sheet.Visible {
		t.Error("not undone")
	}
}

func TestTyping(t *testing.T) {
	d := newDoc(t, "A1=2", "B1=$3.50", "C1=2024-01-31", "D1=10%")
	for text, want := range map[string]string{
		"+A1+1":            "=+A1+1 3",
		"-A1":              "=-A1 -2",
		"- to do":          " - to do",
		"-x":               " -x",
		"-5":               " -5",
		"+31 20 1234567":   " +31 20 1234567",
		"=SUM(A1,(A1":      "=SUM(A1,(A1)) 4",
		`=IF(A1>1,"yes"`:   `=IF(A1>1,"yes") yes`,
		"=C1-C1":           "=C1-C1 0",
		"=A1*D1":           "=A1*D1 20%",
		"=B1*2":            "=B1*2 $7.00",
		"=DATE(2024,2,1)":  "=DATE(2024,2,1) 2/1/2024",
		"=TIME(13,5,0)":    "=TIME(13,5,0) 1:05 PM",
		"=PMT(0.1,2,-100)": "=PMT(0.1,2,-100) $57.62",
		"=LEN(C1)":         "=LEN(C1) 5",
	} {
		d.WB.Sheets[0].Set(at("F1"), nil)
		if err := d.Input(0, at("F1"), text); err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		got := d.Display(0, at("F1")).Text
		got = strings.TrimSpace(got)
		if f := d.WB.Sheets[0].Cell(at("F1")).Formula; f != "" {
			got = "=" + f + " " + got
		} else {
			got = " " + got
		}
		if got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
	if d.Input(0, at("F1"), "=SUM(A1))") == nil {
		t.Error("a parenthesis too many is accepted")
	}
}
