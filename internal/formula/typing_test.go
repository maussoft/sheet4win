package formula

import (
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

func TestReferenceOperators(t *testing.T) {
	wb := sheet.New()
	wb.Sheets[0].Name = "Jan"
	for _, n := range []string{"Feb", "Q 3"} {
		wb.Sheets = append(wb.Sheets, sheet.NewSheet(n))
	}
	for i, s := range wb.Sheets {
		for r := range 3 {
			for c := range 3 {
				s.SetValue(sheet.Addr{Row: r, Col: c}, sheet.Num(float64((i+1)*100+r*10+c)))
			}
		}
	}
	wb.Names["RowTwo"] = "Jan!$A$2:$C$2"
	wb.Names["ColB"] = "Jan!$B$1:$B$3"
	e := NewEngine(wb)
	for f, want := range map[string]string{
		"A2:C2 B1:B3":                "111",
		"RowTwo ColB":                "111",
		"SUM(A1:B2 B1:C3)":           "212",
		"A1:A2 C1:C2":                "#NULL!",
		"SUM((A1:A2,C3))":            "332",
		"SUM((A1,B1),C1)":            "303",
		"LARGE((A1:A3,C3),1)":        "122",
		"AREAS((A1:A2,C3))":          "2",
		"INDEX((A1:A2,C1:C3),3,1,2)": "122",
		"SUM(Jan:Feb!A1)":            "300",
		"SUM('Jan:Q 3'!A1:A2)":       "1230",
		"COUNT(Feb:Jan!A1:C3)":       "18",
		"SUM(Jan:Nope!A1)":           "#REF!",
		"A1-(-4,3)":                  "",
	} {
		if Valid(f) != nil {
			if want != "" {
				t.Errorf("%s: %v", f, Valid(f))
			}
			continue
		}
		if want == "" {
			t.Errorf("%s: no error", f)
			continue
		}
		if got := e.Eval(0, sheet.Addr{Row: 9, Col: 9}, f).String(); got != want {
			t.Errorf("%s = %s, want %s", f, got, want)
		}
		if c := Canonical(f); c != f {
			t.Errorf("%s written as %s", f, c)
		}
	}
	names := []string{"Jan", "Feb", "Q 3"}
	for _, x := range [][2]string{
		{RenameSheet("SUM(Jan:Feb!A1)", "Feb", "My x"), "SUM('Jan:My x'!A1)"},
		{DeleteSheet("SUM('Jan:Q 3'!A1)", "Q 3", names), "SUM(Jan:Feb!A1)"},
		{DeleteSheet("SUM('Jan:Q 3'!A1)", "Feb", names), "SUM('Jan:Q 3'!A1)"},
		{DeleteSheet("SUM(Jan:Feb!A1)", "Jan", names), "SUM(Feb!A1)"},
		{DeleteSheet("SUM(Jan:Jan!A1)", "Jan", names), "SUM(#REF!)"},
	} {
		if x[0] != x[1] {
			t.Errorf("got %s, want %s", x[0], x[1])
		}
	}
}

func TestCycleRef(t *testing.T) {
	src := "=SUM(A1:B2)+C3"
	for _, want := range []string{"=SUM($A$1:$B$2)+C3", "=SUM(A$1:B$2)+C3", "=SUM($A1:$B2)+C3", "=SUM(A1:B2)+C3"} {
		got, _, _ := CycleRef(src[1:], 5, 5)
		if src = "=" + got; src != want {
			t.Fatalf("got %s, want %s", src, want)
		}
	}
	for _, x := range []struct {
		src      string
		from, to int
		want     string
	}{
		{"A1+B1", 0, 5, "$A$1+$B$1"}, {"A1+B1", 5, 5, "A1+$B$1"}, {"A:A*2", 1, 1, "$A:$A*2"}, {"SUM(A1", 6, 6, "SUM($A$1"}, {"1+2", 1, 1, "1+2"}, {"Sheet2!A1", 9, 9, "Sheet2!$A$1"},
	} {
		if got, _, _ := CycleRef(x.src, x.from, x.to); got != x.want {
			t.Errorf("%s: got %s, want %s", x.src, got, x.want)
		}
	}
}
