package xlsx

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx/xlsxtest"
)

const regenerate = "run go run ./tools/genrefxlsx to regenerate the references"

// TestLibreOffice checks the workbooks of xlsxtest against what
// LibreOffice Calc made of them (see tools/genrefxlsx): our own file reads
// back to the workbook, Calc saw the same values (its CSV export), and
// Read reads the xlsx that Calc saved to the same cells, styles and
// layout, except for the known differences listed in loKnown.
func TestLibreOffice(t *testing.T) {
	for _, b := range xlsxtest.Books {
		t.Run(b.Name, func(t *testing.T) {
			want := b.Build()
			ours, err := os.ReadFile(filepath.Join("testdata/lo", b.Name+".xlsx"))
			if err != nil {
				t.Fatalf("%v: %s", err, regenerate)
			}
			t.Run("write-matches-reference", func(t *testing.T) {
				data, err := Write(b.Build())
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(data, ours) {
					t.Errorf("Write differs from testdata/lo/%s.xlsx: %s", b.Name, regenerate)
				}
			})
			t.Run("read-own", func(t *testing.T) {
				got, err := Read(ours)
				if err != nil {
					t.Fatal(err)
				}
				for _, d := range compareBooks(got, want, compareOpts{}) {
					t.Error(d)
				}
			})
			for i, s := range want.Sheets {
				t.Run(fmt.Sprintf("calc-csv-sheet%d", i), func(t *testing.T) {
					checkCalcCSV(t, want, s, filepath.Join("testdata/lo", fmt.Sprintf("%s.%d.csv", b.Name, i)))
				})
			}
			t.Run("read-calc-xlsx", func(t *testing.T) {
				data, err := os.ReadFile(filepath.Join("testdata/lo", b.Name+".lo.xlsx"))
				if err != nil {
					t.Fatalf("%v: %s", err, regenerate)
				}
				got, err := Read(data)
				if err != nil {
					t.Fatal(err)
				}
				known := loKnown[b.Name]
				for _, d := range compareBooks(got, want, loCompare) {
					if !isKnown(d, known) {
						t.Error(d)
					}
				}
			})
		})
	}
}

// loCompare are the tolerances for workbooks re-saved by Calc: Calc
// stores column widths in its own units (1/100 mm) and converts back to
// Excel characters with its own rounding, within a pixel or so; it saves
// numbers with 15 significant digits (1/3 comes back as
// 0.333333333333333); and it spells number formats its own way ("\-"
// for "-", "[RED]" for "[Red]", "\€" for "\"€\""), which normFormat makes
// equal.
var loCompare = compareOpts{widthTol: 1.5, heightTol: 0.05, valueTol: 1e-14, styleNorm: func(s sheet.Style) sheet.Style {
	s.NumFmt = normFormat(s.NumFmt)
	return s
}}

// loKnown are the differences between our workbooks and what Calc saves
// of them, by book: substrings of the differences of compareBooks.
var loKnown = map[string][]string{
	"values": {
		// Calc gives CJK text its CJK font.
		"Sheet1!B3 style {Font:Noto Sans CJK",
		// Calc turns on wrapping for text with line breaks, and saves
		// the optimal heights of those rows.
		"Sheet1!B8 style", "Sheet1!B21 style", "row 8 height", "row 21 height",
		// Calc drops CR from cell text.
		`Sheet1!B21 value text("x\ny"), want text("x\r\ny")`,
	},
	"formulas": {
		// Calc writes the constant TRUE in formulas as the function TRUE().
		`TEXTJOIN(\"-\",TRUE(),A1:A3)`,
	},
	"styles": {
		// Optimal heights for 14pt text, justified and wrapped text.
		"row 7 height", "row 17 height", "row 21 height",
	},
}

// normFormat makes number formats that mean the same equal: escaped and
// quoted literals as plain characters, in lower case.
func normFormat(f string) string {
	var b strings.Builder
	for i := 0; i < len(f); i++ {
		switch f[i] {
		case '\\':
			if i+1 < len(f) {
				i++
				b.WriteByte(f[i])
			}
		case '"':
			j := strings.IndexByte(f[i+1:], '"')
			if j < 0 {
				b.WriteString(f[i+1:])
				i = len(f)
			} else {
				b.WriteString(f[i+1 : i+1+j])
				i += j + 1
			}
		default:
			b.WriteByte(f[i])
		}
	}
	return strings.ToLower(b.String())
}

func isKnown(d string, known []string) bool {
	for _, k := range known {
		if strings.Contains(d, k) {
			return true
		}
	}
	return false
}

// checkCalcCSV compares the CSV that Calc exported of a sheet with the
// sheet. Calc writes numbers with 15 significant digits, but dates,
// times and percentages as shown (its "raw" export still formats those),
// and line breaks in text as LF.
func checkCalcCSV(t *testing.T, wb *sheet.Workbook, s *sheet.Sheet, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v: %s", err, regenerate)
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	rows, cols := s.Used()
	if len(records) != rows {
		t.Errorf("Calc wrote %d rows, want %d", len(records), rows)
	}
	for ri, rec := range records {
		if len(rec) != cols {
			t.Errorf("row %d: Calc wrote %d fields, want %d", ri+1, len(rec), cols)
		}
		for ci, field := range rec {
			a := sheet.Addr{Row: ri, Col: ci}
			v := s.Value(a)
			switch v.Kind {
			case sheet.Number:
				got, ok := parseCalcNumber(field, wb.Date1904)
				if !ok {
					t.Errorf("%s: Calc wrote %q, want %v", a, field, v.Num)
					continue
				}
				tol := 5e-15 * math.Abs(v.Num)
				if strings.Contains(field, ":") || strings.Contains(field, "-") && !strings.HasPrefix(field, "-") || strings.Contains(field, "/") {
					tol = 1.0 / 86400 // dates and times to the second
				}
				if math.Abs(got-v.Num) > tol {
					t.Errorf("%s: Calc wrote %q (%v), want %v", a, field, got, v.Num)
				}
			default:
				want := strings.ReplaceAll(v.String(), "\r\n", "\n")
				if field != want {
					t.Errorf("%s: Calc wrote %q, want %q", a, field, want)
				}
			}
		}
	}
}

// parseCalcNumber reads a number as Calc's CSV export writes it: plain,
// as a percentage, a date, a date and time, or a duration.
func parseCalcNumber(s string, date1904 bool) (float64, bool) {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f, true
	}
	if p, ok := strings.CutSuffix(s, "%"); ok {
		f, err := strconv.ParseFloat(p, 64)
		return f / 100, err == nil
	}
	for _, layout := range []string{"01/02/2006 15:04:05", "01/02/2006", "2006-01-02 15:04:05", "2006-01-02"} {
		if tm, err := time.Parse(layout, s); err == nil {
			return DateToSerial(tm, date1904), true
		}
	}
	// [h]:mm:ss.00
	parts := strings.Split(s, ":")
	if len(parts) == 3 {
		h, e1 := strconv.ParseFloat(parts[0], 64)
		m, e2 := strconv.ParseFloat(parts[1], 64)
		sec, e3 := strconv.ParseFloat(parts[2], 64)
		if e1 == nil && e2 == nil && e3 == nil {
			return (h*3600 + m*60 + sec) / 86400, true
		}
	}
	return 0, false
}
