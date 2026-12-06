package csvio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

// loCase is an entry of testdata/lo/manifest.json, written by
// tools/genrefxlsx.
type loCase struct {
	Name      string `json:"name"`
	File      string `json:"file"`
	Delimiter string `json:"delimiter"`
	Charset   string `json:"charset"`
}

// loDifferences are the cells where LibreOffice Calc reads a file
// differently from Read, by file and cell, with what Calc reads. Calc
// was told the delimiter and the encoding, not to detect special numbers
// and not to evaluate formulas (see tools/genrefxlsx).
var loDifferences = map[string]map[string]string{
	// Calc keeps the quotes of a quoted field that has text after its
	// closing quote; Read drops them and keeps the text, as Excel does.
	"after-quote": {"A1": `t:"abc"def`, "A2": `t:"q" r`},
	// Calc does not know Excel's "sep=" line: it is a row of its own.
	"sep-line": {"A1": "t:sep=", "B1": "", "A2": "t:a", "B2": "t:b", "A3": "n:1", "B3": "n:2"},
	// Calc reads "+1" as a number; Read keeps it text: the plus sign
	// would be lost.
	"formula": {"E1": "n:1"},
	// Calc reads numbers with leading zeros, a leading plus sign or more
	// than 15 digits as numbers, losing the zeros, the sign and the last
	// digits; Read keeps them text.
	"text-numbers": {"A1": "n:7", "B1": "n:31612345678", "C1": "n:1.23456789012346E+15", "D1": "n:0.5"},
}

// TestLibreOffice compares Read with what LibreOffice Calc makes of the
// CSV files in testdata/lo (saved by Calc as xlsx), cell by cell, except
// for the documented differences in loDifferences.
func TestLibreOffice(t *testing.T) {
	data, err := os.ReadFile("testdata/lo/manifest.json")
	if err != nil {
		t.Fatalf("%v: run go run ./tools/genrefxlsx", err)
	}
	var cases []loCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join("testdata/lo", c.File))
			if err != nil {
				t.Fatal(err)
			}
			ours, info, err := Read(in, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if string(info.Delimiter) != c.Delimiter {
				t.Errorf("detected delimiter %q, want %q", info.Delimiter, c.Delimiter)
			}
			lo, err := os.ReadFile(filepath.Join("testdata/lo", c.Name+".lo.xlsx"))
			if err != nil {
				t.Fatal(err)
			}
			wb, err := xlsx.Read(lo)
			if err != nil {
				t.Fatal(err)
			}
			calc := wb.Sheets[0]
			known := loDifferences[c.Name]
			seen := map[sheet.Addr]bool{}
			for _, a := range append(ours.Addrs(), calc.Addrs()...) {
				if seen[a] {
					continue
				}
				seen[a] = true
				got, want := describe(ours.Value(a)), describe(calc.Value(a))
				if want == got {
					continue
				}
				if k, ok := known[a.String()]; ok && k == want {
					continue
				}
				t.Errorf("%s: Read %q, Calc %q", a, got, want)
			}
		})
	}
}

// describe is a value as "kind:text", "" for empty.
func describe(v sheet.Value) string {
	if v.Kind == sheet.Empty || v.Kind == sheet.Text && v.Str == "" {
		return ""
	}
	return "_ntbe"[v.Kind:v.Kind+1] + ":" + v.String()
}
