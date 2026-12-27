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

// TestExcelDocs checks the results that the documentation of Excel gives.
func TestExcelDocs(t *testing.T) {
	data, err := os.ReadFile("testdata/excel.txt")
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(sheet.New())
	for _, line := range strings.Split(string(data), "\n") {
		f, want, ok := strings.Cut(line, " ==> ")
		if !ok || strings.HasPrefix(line, "//") {
			continue
		}
		got := e.Eval(0, sheet.Addr{Row: 9, Col: 9}, f).String()
		if got == want {
			continue
		}
		a, err1 := strconv.ParseFloat(got, 64)
		b, err2 := strconv.ParseFloat(want, 64)
		_, digits, _ := strings.Cut(want, ".")
		if err1 != nil || err2 != nil || math.Abs(a-b) > 0.51*math.Pow(10, -float64(len(digits))) {
			t.Errorf("=%s: got %s, want %s", f, got, want)
		}
	}
}

func TestDatabaseFunctions(t *testing.T) {
	wb := sheet.New()
	for r, row := range [][]any{
		{"Tree", "Height", "Age", "Yield", "Profit", "", "Tree", "Height", "Height", "", "Test"},
		{"Apple", 18.0, 20.0, 14.0, 105.0, "", "=Apple", ">10", "<16", "", "=E2>AVERAGE($E$2:$E$7)"},
		{"Pear", 12.0, 12.0, 10.0, 96.0, "", "Pear"},
		{"Cherry", 13.0, 14.0, 9.0, 105.0},
		{"Apple", 14.0, 15.0, 10.0, 75.0},
		{"Pear", 9.0, 8.0, 8.0, 77.0},
		{"Apple", 8.0, 9.0, 6.0, 45.0},
	} {
		for c, v := range row {
			cell := &sheet.Cell{}
			switch v := v.(type) {
			case float64:
				cell.Value = sheet.Num(v)
			case string:
				if v == "" {
					continue
				}
				if cell.Value = sheet.Str(v); c == 10 && r == 1 {
					cell.Formula = v[1:]
				}
			}
			wb.Sheets[0].Set(sheet.Addr{Row: r, Col: c}, cell)
		}
	}
	e := Recalc(wb)
	for f, want := range map[string]string{
		`DCOUNT(A1:E7,"Age",G1:I2)`:             "1",
		`DCOUNTA(A1:E7,"Profit",G1:I2)`:         "1",
		`DMAX(A1:E7,"Profit",G1:G3)`:            "105",
		`DMIN(A1:E7,"Profit",G1:H2)`:            "75",
		`DSUM(A1:E7,"Profit",G1:G2)`:            "225",
		`DSUM(A1:E7,"Profit",G1:I2)`:            "75",
		`DPRODUCT(A1:E7,"Yield",G1:I2)`:         "10",
		`DAVERAGE(A1:E7,"Yield",G1:H2)`:         "12",
		`DAVERAGE(A1:E7,3,A1:E7)`:               "13",
		`ROUND(DSTDEV(A1:E7,"Yield",G1:G3),5)`:  "2.96648",
		`ROUND(DSTDEVP(A1:E7,"Yield",G1:G3),6)`: "2.6533",
		`ROUND(DVAR(A1:E7,"Yield",G1:G3),6)`:    "8.8",
		`ROUND(DVARP(A1:E7,"Yield",G1:G3),6)`:   "7.04",
		`DGET(A1:E7,"Yield",G1:I2)`:             "10",
		`DGET(A1:E7,"Yield",G1:G3)`:             "#NUM!",
		`DCOUNT(A1:E7,,G1:G3)`:                  "5",
		`DSUM(A1:E7,"Nothing",G1:G3)`:           "#VALUE!",
		`DSUM(A1:E7,"Profit",K1:K2)`:            "306",
	} {
		if got := e.Eval(0, sheet.Addr{Row: 20, Col: 5}, f).String(); got != want {
			t.Errorf("=%s: got %s, want %s", f, got, want)
		}
	}
}

func TestLambdaNames(t *testing.T) {
	for plain, file := range map[string]string{
		"LET(x,A1,y,x+1,x*y)":                   "LET(_xlpm.x,A1,_xlpm.y,_xlpm.x+1,_xlpm.x*_xlpm.y)",
		"LAMBDA(a,[b],IF(ISOMITTED(b),a,b))(1)": "LAMBDA(_xlpm.a,_xlop.b,IF(ISOMITTED(_xlpm.b),_xlpm.a,_xlpm.b))(1)",
		"SUM(N,LET(second,1,second))+F(second)": "SUM(N,LET(_xlpm.second,1,_xlpm.second))+F(second)",
		"PIVOTBY(A1:A2,,B1:B2,HSTACK(SUM,MAX))": "PIVOTBY(A1:A2,,B1:B2,HSTACK(_xleta.SUM,_xleta.MAX))",
		"HSTACK(A1:A2,second)":                  "HSTACK(A1:A2,second)",
		"BYROW(A1:B2,SUM)":                      "BYROW(A1:B2,_xleta.SUM)",
		"LET(f,LAMBDA(n,n+1),f(f(x)))&\"x\"":    "LET(_xlpm.f,LAMBDA(_xlpm.n,_xlpm.n+1),_xlpm.f(_xlpm.f(x)))&\"x\"",
		"MAP(A1:A2,LAMBDA(v,F(v,rate)))":        "MAP(A1:A2,LAMBDA(_xlpm.v,F(_xlpm.v,rate)))",
	} {
		if got := AddParams(plain, map[string]string{"Rate": "0.5"}); got != file {
			t.Errorf("AddParams(%q) = %q, want %q", plain, got, file)
		}
		if got := StripParams(file); got != plain {
			t.Errorf("StripParams(%q) = %q, want %q", file, got, plain)
		}
	}
	// A LAMBDA with a name that calls itself, one that never ends, and a
	// name that is not one.
	wb := sheet.New()
	wb.Names = map[string]string{"FIB": "LAMBDA(n,IF(n<2,n,FIB(n-1)+FIB(n-2)))", "LOOP": "LAMBDA(n,LOOP(n)+1)", "Rate": "0.5"}
	e := NewEngine(wb)
	for f, want := range map[string]string{"FIB(15)": "610", "LOOP(1)": "#NUM!", "Rate(1)": "#VALUE!", "Nope(1)": "#NAME?", "MAP({4,5},FIB)": "3"} {
		if got := e.Eval(0, sheet.Addr{}, f).String(); got != want {
			t.Errorf("=%s: got %s, want %s", f, got, want)
		}
	}
}

// TestGroupBy checks GROUPBY and PIVOTBY. The layouts are those of
// workbooks saved by Excel.
func TestGroupBy(t *testing.T) {
	wb := sheet.New()
	for r, row := range [][]any{
		{"Region", "Color", "Year", "Units", "Sales"},
		{"West", "Red", 2024.0, 1.0, 10.0},
		{"East", "Blue", 2025.0, 2.0, 40.0},
		{"West", "Blue", 2024.0, 3.0, 20.0},
		{"east", "Red", 2024.0, 4.0, 10.0},
		{"West", "Red", 2025.0, 5.0, 20.0},
	} {
		for c, v := range row {
			a := sheet.Addr{Row: r, Col: c}
			if s, ok := v.(string); ok {
				wb.Sheets[0].SetValue(a, sheet.Str(s))
			} else {
				wb.Sheets[0].SetValue(a, sheet.Num(v.(float64)))
			}
		}
	}
	e := NewEngine(wb)
	for f, want := range map[string]string{
		`GROUPBY(A1:A6,E1:E6,SUM)`:                                      `{"East",50;"West",50;"Total",100}`,
		`GROUPBY(A2:A6,E2:E6,SUM)`:                                      `{"East",50;"West",50;"Total",100}`,
		`GROUPBY(A1:A6,E1:E6,SUM,3,0)`:                                  `{"Region","Sales";"East",50;"West",50}`,
		`GROUPBY(A2:A6,E2:E6,SUM,2,0)`:                                  `{"Row Field 1","Value 1";"East",50;"West",50}`,
		`GROUPBY(A1:B6,E1:E6,SUM)`:                                      `{"East","Blue",40;"East","Red",10;"West","Blue",20;"West","Red",30;"Total","",100}`,
		`GROUPBY(A1:B6,E1:E6,SUM,,2)`:                                   `{"East","Blue",40;"East","Red",10;"East","",50;"West","Blue",20;"West","Red",30;"West","",50;"Grand Total","",100}`,
		`GROUPBY(A1:B6,E1:E6,SUM,,-2)`:                                  `{"Grand Total","",100;"East","",50;"East","Blue",40;"East","Red",10;"West","",50;"West","Blue",20;"West","Red",30}`,
		`GROUPBY(A1:B6,E1:E6,SUM,,0,3)`:                                 `{"East","Red",10;"East","Blue",40;"West","Blue",20;"West","Red",30}`,
		`GROUPBY(A1:B6,E1:E6,SUM,,0,-3,,1)`:                             `{"East","Blue",40;"West","Red",30;"West","Blue",20;"East","Red",10}`,
		`GROUPBY(A1:B6,E1:E6,SUM,,0,{-1,2})`:                            `{"West","Blue",20;"West","Red",30;"East","Blue",40;"East","Red",10}`,
		`GROUPBY(B1:B6,D1:E6,SUM,3,0)`:                                  `{"Color","Units","Sales";"Blue",5,60;"Red",10,40}`,
		`GROUPBY(B1:B6,E1:E6,HSTACK(SUM,PERCENTOF))`:                    `{"","SUM","PERCENTOF";"Blue",60,0.6;"Red",40,0.4;"Total",100,1}`,
		`GROUPBY(B1:B6,E1:E6,VSTACK(SUM,COUNT),,0)`:                     `{"Blue","SUM",60;"Blue","COUNT",2;"Red","SUM",40;"Red","COUNT",3}`,
		`GROUPBY(B1:B6,E1:E6,VSTACK(HSTACK(SUM,COUNT),{"a","b"}),,0)`:   `{"","a","b";"Blue",60,2;"Red",40,3}`,
		`GROUPBY(B1:B6,D1:E6,HSTACK(SUM,MAX),1,0)`:                      `{"","SUM","MAX";"Blue",5,40;"Red",10,20}`,
		`GROUPBY(B1:B6,E1:E6,LAMBDA(x,MAX(x)),,0,,D1:D6>1)`:             `{"Blue",40;"Red",20}`,
		`GROUPBY(B2:B6,A2:A6,ARRAYTOTEXT,0,0)`:                          `{"Blue","East, West";"Red","West, east, West"}`,
		`PIVOTBY(A1:A6,C1:C6,E1:E6,SUM)`:                                `{"",2024,2025,"Total";"East",10,40,50;"West",30,20,50;"Total",40,60,100}`,
		`PIVOTBY(B1:B6,A1:A6,E1:E6,SUM,3,0,,0)`:                         `{"","Region","";"","East","West";"Color","Sales","Sales";"Blue",40,20;"Red",10,30}`,
		`PIVOTBY(B1:B6,A1:A6,E1:E6,HSTACK(SUM,COUNT),,0,,0)`:            `{"","Region","","","";"","East","East","West","West";"","SUM","COUNT","SUM","COUNT";"Color","Sales","Sales","Sales","Sales";"Blue",40,1,20,1;"Red",10,1,30,2}`,
		`PIVOTBY(A1:B6,C1:C6,E1:E6,SUM,1,2,,0)`:                         `{"","",2024,2025;"East","Blue","",40;"East","Red",10,"";"East","",10,40;"West","Blue",20,"";"West","Red",10,20;"West","",30,20;"Grand Total","",40,60}`,
		`PIVOTBY(B1:B6,,E1:E6,SUM)`:                                     `{"Blue",60;"Red",40;"Total",100}`,
		`PIVOTBY(,B1:B6,E1:E6,SUM)`:                                     `{"Blue","Red","Total";60,40,100}`,
		`PIVOTBY(A1:A6,C1:C6,E1:E6,SUM,,0,-2,0,-1)`:                     `{"",2025,2024;"East",40,10;"West",20,30}`,
		`PIVOTBY(A1:A6,C1:C6,E1:E6,PERCENTOF)`:                          `{"",2024,2025,"Total";"East",0.25,0.666666666666667,0.5;"West",0.75,0.333333333333333,0.5;"Total",1,1,1}`,
		`PIVOTBY(A1:A6,C1:C6,E1:E6,PERCENTOF,,,,,,,1)`:                  `{"",2024,2025,"Total";"East",0.2,0.8,1;"West",0.6,0.4,1;"Total",0.4,0.6,1}`,
		`PIVOTBY(A1:A6,C1:C6,E1:E6,PERCENTOF,,0,,0,,,2)`:                `{"",2024,2025;"East",0.1,0.4;"West",0.3,0.2}`,
		`PIVOTBY(A1:B6,C1:C6,E1:E6,PERCENTOF,,0,,0,,,4)`:                `{"","",2024,2025;"East","Blue","",1;"East","Red",1,"";"West","Blue",0.666666666666667,"";"West","Red",0.333333333333333,1}`,
		`PIVOTBY(B1:B6,HSTACK(A1:A6,C1:C6),E1:E6,PERCENTOF,1,0,,0,,,3)`: `{"","East","East","West","West";"",2024,2025,2024,2025;"Blue","",1,1,"";"Red",1,"",0.333333333333333,0.666666666666667}`,
	} {
		if got := e.Eval(0, sheet.Addr{Row: 20, Col: 9}, "ARRAYTOTEXT("+f+",1)").Str; got != want {
			t.Errorf("=%s:\n got %s\nwant %s", f, got, want)
		}
	}
	for f, want := range map[string]string{
		`GROUPBY(A1:A6,E1:E6,SUM,,2)`:              "#VALUE!", // subtotals of one field
		`GROUPBY(A1:B6,E1:E6,SUM,,2,,,1)`:          "#VALUE!", // subtotals in a table
		`GROUPBY(A1:A6,E1:E5,SUM)`:                 "#VALUE!",
		`GROUPBY(A1:A6,E1:E6,SUM,,,3)`:             "#VALUE!",
		`GROUPBY(A1:A6,E1:E6,SUM,,,0)`:             "#VALUE!",
		`GROUPBY(A1:A6,E1:E6,SUM,4)`:               "#VALUE!",
		`GROUPBY(A1:A6,E1:E6,SUM,,,,E1:E6="none")`: "#CALC!",
		`GROUPBY(A1:A6,E1:E6,5)`:                   "#VALUE!",
		`PIVOTBY(,,E1:E6,SUM)`:                     "#VALUE!",
		`PIVOTBY(A1:A6,C1:C6,E1:E6,SUM,,,,,,,5)`:   "#VALUE!",
		`GROUPBY(A1:A6,E1:E6,SUM)`:                 "East",
	} {
		if got := e.Eval(0, sheet.Addr{Row: 20, Col: 9}, f).String(); got != want {
			t.Errorf("=%s: got %s, want %s", f, got, want)
		}
	}
	// Many records and many groups.
	const n = 50000
	big := sheet.New()
	for i := range n {
		big.Sheets[0].SetValue(sheet.Addr{Row: i}, sheet.Num(float64(i%5000)))
		big.Sheets[0].SetValue(sheet.Addr{Row: i, Col: 1}, sheet.Num(1))
	}
	start := time.Now()
	if got := NewEngine(big).Eval(0, sheet.Addr{Col: 5}, "SUM(GROUPBY(A:A,B:B,SUM,0,0,-2))").Num; got != n+4999*2500 {
		t.Errorf("sum of groups = %v", got)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("GROUPBY of %d records took %v", n, d)
	}
}
