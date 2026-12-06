// Command genrefxlsx writes the reference files of the tests of
// internal/xlsx and internal/csvio, using LibreOffice (and openpyxl when
// it is available) as independent producers and readers:
//
//   - internal/xlsx/testdata/lo: the workbooks of package xlsxtest as
//     xlsx.Write writes them (<name>.xlsx), what LibreOffice Calc reads in
//     them saved as CSV, one file per sheet (<name>.<sheet index>.csv, UTF-8,
//     comma, raw values rather than as shown), and the workbook re-saved by
//     Calc as xlsx (<name>.lo.xlsx). TestLibreOffice checks that Calc saw
//     the values we wrote and that Read reads Calc's xlsx back to the same
//     cells, styles and layout.
//   - internal/xlsx/testdata/fods: flat ODS spreadsheets written here
//     (<name>.fods) with what they contain (<name>.json), converted by Calc
//     to xlsx (<name>.xlsx): workbooks the way LibreOffice makes them.
//   - internal/xlsx/testdata/openpyxl: workbooks written by openpyxl with
//     the expected content (openpyxl_fixtures.py), only when the
//     environment variable OPENPYXL_PYTHON names a Python that has
//     openpyxl; otherwise the committed files are kept.
//   - internal/csvio/testdata/lo: CSV and TSV files with the quirks of real
//     files (<name>.csv) and what Calc reads in them, saved as xlsx
//     (<name>.lo.xlsx), with the import options in manifest.json.
//
// Run from the repository root; it needs soffice (LibreOffice) on the
// PATH. It uses its own LibreOffice user profile in the system temporary
// folder, so a running LibreOffice is not disturbed:
//
//	go run ./tools/genrefxlsx
//	OPENPYXL_PYTHON=/path/to/venv/bin/python go run ./tools/genrefxlsx
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"github.com/maussoft/sheet4win/internal/xlsx"
	"github.com/maussoft/sheet4win/internal/xlsx/xlsxtest"
)

const (
	loDir       = "internal/xlsx/testdata/lo"
	fodsDir     = "internal/xlsx/testdata/fods"
	openpyxlDir = "internal/xlsx/testdata/openpyxl"
	csvDir      = "internal/csvio/testdata/lo"
)

// csvExport are the options of Calc's CSV export: comma, double quote,
// UTF-8, from line 1, no column formats, language 0, text not always
// quoted, detect special numbers, values rather than as shown, no
// formulas, no space removal, every sheet to its own file (-1).
const csvExport = "44,34,76,1,,0,false,true,false,false,false,-1"

var profile string

func main() {
	tmp, err := os.MkdirTemp("", "genrefxlsx")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	profile = "file://" + filepath.Join(tmp, "profile")

	genLibreOffice(tmp)
	genFods(tmp)
	genOpenpyxl()
	genCSV(tmp)
}

// soffice runs LibreOffice headless on files, converting them to format
// in outDir.
func soffice(outDir, format string, extra []string, files ...string) {
	args := append([]string{"-env:UserInstallation=" + profile, "--headless"}, extra...)
	args = append(args, "--convert-to", format, "--outdir", outDir)
	args = append(args, files...)
	cmd := exec.Command("soffice", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Fatalf("soffice %v: %v\n%s", args, err, out)
	}
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func genLibreOffice(tmp string) {
	must(os.MkdirAll(loDir, 0o755))
	old, _ := filepath.Glob(filepath.Join(loDir, "*"))
	for _, f := range old {
		os.Remove(f)
	}
	work := filepath.Join(tmp, "lo")
	must(os.MkdirAll(work, 0o755))
	var files []string
	for _, b := range xlsxtest.Books {
		data, err := xlsx.Write(b.Build())
		must(err)
		must(os.WriteFile(filepath.Join(loDir, b.Name+".xlsx"), data, 0o644))
		f := filepath.Join(work, b.Name+".xlsx")
		must(os.WriteFile(f, data, 0o644))
		files = append(files, f)
	}
	csvOut := filepath.Join(tmp, "lo-csv")
	soffice(csvOut, "csv:Text - txt - csv (StarCalc):"+csvExport, nil, files...)
	xlsxOut := filepath.Join(tmp, "lo-xlsx")
	soffice(xlsxOut, "xlsx:Calc MS Excel 2007 XML", nil, files...)
	for _, b := range xlsxtest.Books {
		wb := b.Build()
		for i, s := range wb.Sheets {
			src := filepath.Join(csvOut, b.Name+"-"+s.Name+".csv")
			data, err := os.ReadFile(src)
			must(err)
			must(os.WriteFile(filepath.Join(loDir, fmt.Sprintf("%s.%d.csv", b.Name, i)), data, 0o644))
		}
		data, err := os.ReadFile(filepath.Join(xlsxOut, b.Name+".xlsx"))
		must(err)
		must(os.WriteFile(filepath.Join(loDir, b.Name+".lo.xlsx"), data, 0o644))
	}
	log.Printf("wrote %d LibreOffice references to %s", len(xlsxtest.Books), loDir)
}

func genOpenpyxl() {
	py := os.Getenv("OPENPYXL_PYTHON")
	if py == "" {
		log.Printf("OPENPYXL_PYTHON is not set: keeping the files in %s", openpyxlDir)
		return
	}
	must(os.MkdirAll(openpyxlDir, 0o755))
	cmd := exec.Command(py, "-I", "tools/genrefxlsx/openpyxl_fixtures.py", openpyxlDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Fatalf("openpyxl: %v\n%s", err, out)
	}
	log.Printf("wrote the openpyxl fixtures to %s", openpyxlDir)
}

// writeJSON writes v as indented JSON.
func writeJSON(path string, v any) {
	data, err := json.MarshalIndent(v, "", " ")
	must(err)
	must(os.WriteFile(path, append(data, '\n'), 0o644))
}

// csvCase is a CSV file and how Calc is told to import it.
type csvCase struct {
	Name      string `json:"name"`
	File      string `json:"file"`
	Delimiter string `json:"delimiter"` // as Read should detect it
	Charset   string `json:"charset"`   // LibreOffice's charset token
	data      []byte
}

func genCSV(tmp string) {
	must(os.MkdirAll(csvDir, 0o755))
	old, _ := filepath.Glob(filepath.Join(csvDir, "*"))
	for _, f := range old {
		os.Remove(f)
	}
	cases := csvCases()
	// Calc gets one run per set of import options.
	groups := map[string][]string{}
	work := filepath.Join(tmp, "csv")
	must(os.MkdirAll(work, 0o755))
	for _, c := range cases {
		must(os.WriteFile(filepath.Join(csvDir, c.File), c.data, 0o644))
		// Calc picks its filter by extension: everything goes in as .csv.
		f := filepath.Join(work, c.Name+".csv")
		must(os.WriteFile(f, c.data, 0o644))
		sep := map[string]string{",": "44", ";": "59", "\t": "9", "|": "124"}[c.Delimiter]
		// Import options: separator, quote, charset, first line, no
		// column formats, en-US, quoted fields not forced to text, no
		// special number detection, (export only), (export only), no
		// space trimming, (export only), formulas not evaluated.
		opts := fmt.Sprintf("%s,34,%s,1,,1033,false,false,false,false,false,0,false", sep, c.Charset)
		groups[opts] = append(groups[opts], f)
	}
	out := filepath.Join(tmp, "csv-out")
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, opts := range keys {
		soffice(out, "xlsx:Calc MS Excel 2007 XML", []string{"--infilter=Text - txt - csv (StarCalc):" + opts}, groups[opts]...)
	}
	for _, c := range cases {
		data, err := os.ReadFile(filepath.Join(out, c.Name+".xlsx"))
		must(err)
		must(os.WriteFile(filepath.Join(csvDir, c.Name+".lo.xlsx"), data, 0o644))
	}
	writeJSON(filepath.Join(csvDir, "manifest.json"), cases)
	log.Printf("wrote %d CSV references to %s", len(cases), csvDir)
}

func utf16le(s string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, r := range s {
		if r >= 0x10000 {
			r -= 0x10000
			hi, lo := 0xD800+(r>>10), 0xDC00+(r&0x3FF)
			out = append(out, byte(hi), byte(hi>>8), byte(lo), byte(lo>>8))
			continue
		}
		out = append(out, byte(r), byte(r>>8))
	}
	return out
}

// csvCases are the CSV quirks that TestLibreOffice of csvio compares.
func csvCases() []csvCase {
	utf8 := "76"
	c := func(name, delim, charset string, data []byte) csvCase {
		ext := ".csv"
		if delim == "\t" {
			ext = ".tsv"
		}
		return csvCase{Name: name, File: name + ext, Delimiter: delim, Charset: charset, data: data}
	}
	s := func(name, delim, text string) csvCase { return c(name, delim, utf8, []byte(text)) }
	return []csvCase{
		s("basic", ",", "a,b,c\r\n1,2,3\r\n"),
		s("quoted", ",", "\"a,b\",\"say \"\"hi\"\"\",\"x\r\ny\",\"p\nq\"\r\nplain,\"\",end\r\n"),
		s("bare-quotes", ",", "ab\"c,d\"e\"f,5\" screen\r\n"),
		s("after-quote", ",", "\"abc\"def,x\r\n\"q\" r,y\r\n"),
		s("unterminated", ",", "a,\"bc\r\nd,e\r\n"),
		s("trailing-delimiter", ",", "a,b,\r\n1,2,\r\n"),
		s("ragged", ",", "a\r\nb,c,d\r\ne,f\r\n"),
		s("no-final-newline", ",", "a,b\r\nc,d"),
		s("blank-lines", ",", "a,b\r\n\r\n\r\nc,d\r\n"),
		s("lf-only", ",", "a,b\nc,d\n"),
		s("cr-only", ",", "a,b\rc,d\r"),
		c("bom", ",", utf8, []byte("\xEF\xBB\xBFname,city\r\nZoë,Zürich\r\n")),
		c("utf16le", "\t", "65535", utf16le("name\tcity\tamount\r\nZoë\t東京\t12.5\r\n😀\tx\t-3\r\n")),
		c("cp1252", ",", "1", []byte("caf\xe9,\x80 5,\x93quoted\x94\r\nna\xefve,\x8a,\x9f\r\n")),
		s("semicolon", ";", "a;b;c\r\n\"1,5\";\"x;y\";3\r\n4;5;6\r\n"),
		s("pipe", "|", "a|b|c\r\n1|2|3\r\n"),
		s("tab", "\t", "a\tb\tc\r\n1\t\"x\ty\"\t3\r\n"),
		s("sep-line", ";", "sep=;\r\na;b\r\n1;2\r\n"),
		s("formula", ",", "=SUM(A1:A3),=1+1,@cmd,-1+1,+1\r\n"),
		s("numbers", ",", "1,-2,3.5,1e3,.5,5.,1.50,-0,1.2.3,1 000\r\n"),
		s("text-numbers", ",", "007,+31612345678,1234567890123456,00.5,0,0.5\r\n"),
		s("spaces", ",", " a , b ,\" c \",  1  \r\n"),
		s("unicode", ",", "Ελληνικά,中文,עברית,🎉\r\n"),
		s("empty-fields", ",", ",,\r\n,a,\r\n,,b\r\n"),
		s("quoted-newline-last", ",", "a,\"multi\r\nline\"\r\n"),
		s("comma-in-quotes-detect", ",", "\"a;b\",c\r\n\"d;e\",f\r\n\"g;h\",i\r\n"),
	}
}
