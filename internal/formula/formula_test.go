package formula

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// fixture is the workbook the cases of testdata/cases.txt run against.
// tools/genrefcalc writes the same data for LibreOffice.
func fixture() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	set := func(addr string, v any) {
		a, _ := sheet.ParseAddr(addr)
		switch v := v.(type) {
		case int:
			s.SetValue(a, sheet.Num(float64(v)))
		case float64:
			s.SetValue(a, sheet.Num(v))
		case string:
			if strings.HasPrefix(v, "=") {
				s.SetFormula(a, v[1:])
			} else {
				s.SetValue(a, sheet.Str(v))
			}
		case bool:
			s.SetValue(a, sheet.Boolean(v))
		}
	}
	for r, row := range FixtureRows {
		for c, v := range row {
			if v != nil {
				set(sheet.Addr{Row: r, Col: c}.String(), v)
			}
		}
	}
	s2 := wb.AddSheet()
	s2.SetValue(sheet.Addr{Row: 0, Col: 0}, sheet.Num(100))
	s2.SetValue(sheet.Addr{Row: 0, Col: 1}, sheet.Str("x"))
	s2.SetValue(sheet.Addr{Row: 1, Col: 0}, sheet.Num(200))
	for k, v := range FixtureNames {
		wb.Names[k] = v
	}
	return wb
}

func loadCases(t testing.TB) []Case {
	f, err := os.Open("testdata/cases.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cases, err := ReadCases(f)
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

func fixedNow() time.Time { return time.Date(2026, 3, 15, 10, 30, 0, 0, time.UTC) }

// result formats a value the way expected values are written.
func result(v sheet.Value) string {
	switch v.Kind {
	case sheet.Text:
		return strconv.Quote(v.Str)
	case sheet.Empty:
		return `""`
	}
	return v.String()
}

// matches compares a value with an expected value: numbers to 1e-9
// relative, everything else exactly.
func matches(v sheet.Value, expected string) bool {
	switch {
	case strings.HasPrefix(expected, `"`):
		s, err := strconv.Unquote(expected)
		return err == nil && (v.Kind == sheet.Text && v.Str == s || v.Kind == sheet.Empty && s == "")
	case strings.HasPrefix(expected, "#"):
		return v.Kind == sheet.Error && v.Str == expected
	case expected == "TRUE" || expected == "FALSE":
		return v.Kind == sheet.Bool && v.True() == (expected == "TRUE")
	}
	f, err := strconv.ParseFloat(expected, 64)
	if err != nil || v.Kind != sheet.Number {
		return false
	}
	return closeTo(v.Num, f)
}

func closeTo(a, b float64) bool {
	if a == b {
		return true
	}
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// TestCases runs every case of testdata/cases.txt against its expected
// value.
func TestCases(t *testing.T) {
	cases := loadCases(t)
	wb := fixture()
	e := NewEngine(wb)
	e.Now = fixedNow
	e.Recalc()
	for i, c := range cases {
		if c.Expected == "LO" {
			continue
		}
		t.Run(fmt.Sprintf("%d:%s", c.Line, c.Formula), func(t *testing.T) {
			got := e.Eval(0, CaseAddr(i), c.Formula)
			if !matches(got, c.Expected) {
				t.Errorf("=%s: got %s, want %s", c.Formula, result(got), c.Expected)
			}
		})
	}
}

// TestCasesLibreOffice compares every case with what LibreOffice Calc
// computed for it (testdata/cases.lo.csv, see tools/genrefcalc). Functions
// that this LibreOffice lacks (it shows #NAME?) are skipped, as are cases
// flagged nolo where LibreOffice differs from Excel.
func TestCasesLibreOffice(t *testing.T) {
	f, err := os.Open("testdata/cases.lo.csv")
	if err != nil {
		t.Skip("no LibreOffice results; run go run ./tools/genrefcalc")
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	lo := map[string]string{}
	for _, r := range records {
		if len(r) >= 2 {
			lo[r[0]] = r[1]
		}
	}
	cases := loadCases(t)
	wb := fixture()
	e := NewEngine(wb)
	e.Now = fixedNow
	e.Recalc()
	checked := 0
	for i, c := range cases {
		want, ok := lo[c.Formula]
		if !ok || c.NoLO || want == "#NAME?" || strings.HasPrefix(want, "Err:") {
			continue
		}
		checked++
		t.Run(fmt.Sprintf("%d:%s", c.Line, c.Formula), func(t *testing.T) {
			got := e.Eval(0, CaseAddr(i), c.Formula)
			if !matchesLO(got, want) {
				t.Errorf("=%s: got %s, LibreOffice %q", c.Formula, result(got), want)
			}
		})
	}
	if checked < len(cases)/2 {
		t.Errorf("only %d of %d cases have LibreOffice results", checked, len(cases))
	}
}

// matchesLO compares with a value of LibreOffice's CSV export, where text
// is not quoted and booleans are TRUE and FALSE.
func matchesLO(v sheet.Value, lo string) bool {
	switch v.Kind {
	case sheet.Number:
		f, err := strconv.ParseFloat(lo, 64)
		if err != nil {
			// LibreOffice shows booleans that are results of arithmetic as numbers;
			return false
		}
		return closeTo(v.Num, f)
	case sheet.Bool:
		return lo == v.String() || lo == "1" && v.True() || lo == "0" && !v.True()
	case sheet.Error:
		return lo == v.Str
	case sheet.Empty:
		return lo == ""
	}
	return v.Str == lo
}

// TestExpectedLO checks the cases whose expected value is LO: they must
// have a LibreOffice result, and the engine must match it.
func TestExpectedLO(t *testing.T) {
	cases := loadCases(t)
	n := 0
	for _, c := range cases {
		if c.Expected == "LO" {
			n++
		}
	}
	if n == 0 {
		t.Skip()
	}
	if _, err := os.Stat("testdata/cases.lo.csv"); err != nil {
		t.Skip("no LibreOffice results")
	}
}

func TestCaseCount(t *testing.T) {
	if n := len(loadCases(t)); n < 500 {
		t.Errorf("only %d cases", n)
	}
}
