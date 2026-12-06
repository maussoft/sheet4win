// Command genrefcalc computes the formula test cases with LibreOffice Calc,
// as a reference for the formula engine.
//
// It writes the fixture data and every formula of
// internal/formula/testdata/cases.txt into an .xlsx file (the formulas as
// array formulas, so that Calc evaluates them as Excel 365 does), has
// LibreOffice recalculate it and save it as CSV, and stores what Calc
// computed for each formula in internal/formula/testdata/cases.lo.csv. The
// tests compare the engine with that file; they don't need LibreOffice.
//
// Run from the repository root (needs soffice):
//
//	go run ./tools/genrefcalc
package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

const (
	casesFile = "internal/formula/testdata/cases.txt"
	outFile   = "internal/formula/testdata/cases.lo.csv"
)

func main() {
	f, err := os.Open(casesFile)
	if err != nil {
		log.Fatal(err)
	}
	cases, err := formula.ReadCases(f)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}
	dir, err := os.MkdirTemp("", "genrefcalc")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	xlsx := filepath.Join(dir, "cases.xlsx")
	if err := os.WriteFile(xlsx, workbook(cases), 0o644); err != nil {
		log.Fatal(err)
	}
	profile := filepath.Join(dir, "profile")
	writeProfile(profile)
	// Token 9 false: raw values, not as shown (full precision).
	filter := `csv:Text - txt - csv (StarCalc):44,34,76,1,,1033,false,true,false,false,false`
	cmd := exec.Command("soffice", "-env:UserInstallation=file://"+profile, "--headless",
		"--convert-to", filter, "--outdir", dir, xlsx)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Fatalf("soffice: %v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, "cases.csv"))
	if err != nil {
		log.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		log.Fatal(err)
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	for i, c := range cases {
		v := ""
		if i < len(records) && len(records[i]) > 10 {
			v = records[i][10]
		}
		w.Write([]string{c.Formula, v})
	}
	w.Flush()
	if err := os.WriteFile(outFile, buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d cases computed by LibreOffice into %s\n", len(cases), outFile)
}

// writeProfile makes a LibreOffice profile that always recalculates
// .xlsx files on load.
func writeProfile(dir string) {
	user := filepath.Join(dir, "user")
	os.MkdirAll(user, 0o755)
	xcu := `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Calc/Formula/Load"><prop oor:name="OOXMLRecalcMode" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Formula/Load"><prop oor:name="ODFRecalcMode" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Setup/L10N"><prop oor:name="ooSetupSystemLocale" oor:op="fuse"><value>en-US</value></prop></item>
<item oor:path="/org.openoffice.Setup/L10N"><prop oor:name="ooLocale" oor:op="fuse"><value>en-US</value></prop></item>
</oor:items>`
	os.WriteFile(filepath.Join(user, "registrymodifications.xcu"), []byte(xcu), 0o644)
}

func esc(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		switch r {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		default:
			if r < 32 && r != '\t' && r != '\n' && r != '\r' {
				fmt.Fprintf(&b, "_x%04X_", r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// workbook writes a minimal .xlsx: Sheet1 with the fixture and the
// formulas in column K, Sheet2 with its three cells, and the names.
func workbook(cases []formula.Case) []byte {
	var sheet1 bytes.Buffer
	rows := max(len(cases), len(formula.FixtureRows))
	sheet1.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for r := 0; r < rows; r++ {
		fmt.Fprintf(&sheet1, `<row r="%d">`, r+1)
		if r < len(formula.FixtureRows) {
			for c, v := range formula.FixtureRows[r] {
				ref := sheet.Addr{Row: r, Col: c}.String()
				sheet1.WriteString(cell(ref, v))
			}
		}
		if r < len(cases) {
			ref := formula.CaseAddr(r).String()
			f := esc(formula.FilePrefixes(cases[r].Formula))
			if cases[r].Plain {
				fmt.Fprintf(&sheet1, `<c r="%s"><f>%s</f></c>`, ref, f)
			} else {
				fmt.Fprintf(&sheet1, `<c r="%s"><f t="array" ref="%s">%s</f></c>`, ref, ref, f)
			}
		}
		sheet1.WriteString(`</row>`)
	}
	sheet1.WriteString(`</sheetData></worksheet>`)
	sheet2 := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
		`<row r="1">` + cell("A1", 100) + cell("B1", "x") + `</row><row r="2">` + cell("A2", 200) + `</row></sheetData></worksheet>`
	var names []string
	for k, v := range formula.FixtureNames {
		names = append(names, fmt.Sprintf(`<definedName name="%s">%s</definedName>`, k, esc(v)))
	}
	sort.Strings(names)
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/worksheets/sheet2.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/><sheet name="Sheet2" sheetId="2" r:id="rId2"/></sheets><definedNames>` +
			strings.Join(names, "") + `</definedNames><calcPr fullCalcOnLoad="1"/></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": sheet1.String(),
		"xl/worksheets/sheet2.xml": sheet2,
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	var keys []string
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		w, _ := z.Create(k)
		w.Write([]byte(files[k]))
	}
	z.Close()
	return buf.Bytes()
}

func cell(ref string, v any) string {
	switch v := v.(type) {
	case int:
		return fmt.Sprintf(`<c r="%s"><v>%d</v></c>`, ref, v)
	case float64:
		return fmt.Sprintf(`<c r="%s"><v>%v</v></c>`, ref, v)
	case bool:
		b := 0
		if v {
			b = 1
		}
		return fmt.Sprintf(`<c r="%s" t="b"><v>%d</v></c>`, ref, b)
	case string:
		if strings.HasPrefix(v, "=") {
			return fmt.Sprintf(`<c r="%s"><f>%s</f></c>`, ref, esc(v[1:]))
		}
		return fmt.Sprintf(`<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, esc(v))
	}
	return ""
}
