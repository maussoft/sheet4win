//go:build windows

package ui

import (
	"fmt"

	"github.com/maussoft/sheet4win/internal/book"
	"github.com/maussoft/sheet4win/internal/csvio"
	"github.com/maussoft/sheet4win/internal/edit"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// With --demo sheet4win opens with a workbook that is made up, to make a
// screenshot of it. The settings are the defaults and are not saved.

// openDemo makes the workbook of the demo the workbook of the window.
func (a *App) openDemo() {
	wb := demoWorkbook()
	book.Recalc(wb)
	a.setDoc(edit.New(wb), "", book.XLSX, csvio.Info{})
	a.grid.Select(sheet.Addr{Row: 3, Col: 3})
}

const (
	demoEuro    = "#,##0.00 [$\u20ac-x-euro2]"
	demoEuroRed = demoEuro + ";[Red]-" + demoEuro
)

// demoWorkbook is a household budget with a sheet for the year and one for
// the months.
func demoWorkbook() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	s.Name = "Budget"
	at := func(name string) sheet.Addr {
		addr, _ := sheet.ParseAddr(name)
		return addr
	}
	// put sets a formula (with "="), a text or a number.
	put := func(s *sheet.Sheet, name string, v any, st sheet.Style) {
		c := &sheet.Cell{Style: wb.StyleID(st)}
		switch v := v.(type) {
		case string:
			if len(v) > 1 && v[0] == '=' {
				c.Formula = v[1:]
			} else {
				c.Value = sheet.Str(v)
			}
		case float64:
			c.Value = sheet.Num(v)
		}
		s.Set(at(name), c)
	}
	head := sheet.Style{Bold: true, Color: "FFFFFF", Fill: "217346", HAlign: sheet.AlignCenter}
	total := sheet.Style{Bold: true, Top: sheet.Border{Line: sheet.BorderThin}, Bottom: sheet.Border{Line: sheet.BorderDouble}}
	with := func(st sheet.Style, format string) sheet.Style {
		st.NumFmt = format
		return st
	}

	title := sheet.Style{Bold: true, Size: 16, HAlign: sheet.AlignCenter, VAlign: sheet.VAlignMiddle}
	put(s, "A1", "Household budget 2026", title)
	s.Merges = append(s.Merges, sheet.Range{From: at("A1"), To: at("E1")})
	s.RowHeights[0] = 30
	s.ColWidths[0] = 80
	for c := 1; c <= 4; c++ {
		s.ColWidths[c] = 62
	}
	for i, t := range []string{"Category", "Planned", "Actual", "Diff", "Share"} {
		put(s, sheet.ColName(i)+"3", t, head)
	}
	s.FrozenRows = 3
	for i, r := range []struct {
		name            string
		planned, actual float64
	}{
		{"Rent", 1250, 1250},
		{"Groceries", 600, 684.35},
		{"Energy", 180, 152.90},
		{"Transport", 220, 245.10},
		{"Savings", 500, 400},
	} {
		n := i + 4
		put(s, fmt.Sprintf("A%d", n), r.name, sheet.Style{})
		put(s, fmt.Sprintf("B%d", n), r.planned, sheet.Style{NumFmt: demoEuro})
		put(s, fmt.Sprintf("C%d", n), r.actual, sheet.Style{NumFmt: demoEuro})
		put(s, fmt.Sprintf("D%d", n), fmt.Sprintf("=C%d-B%d", n, n), sheet.Style{NumFmt: demoEuroRed})
		put(s, fmt.Sprintf("E%d", n), fmt.Sprintf("=C%d/C$9", n), sheet.Style{Italic: true, NumFmt: "0.0%"})
	}
	put(s, "A9", "Total", sheet.Style{Bold: true})
	put(s, "B9", "=SUM(B4:B8)", with(total, demoEuro))
	put(s, "C9", "=SUM(C4:C8)", with(total, demoEuro))
	put(s, "D9", "=C9-B9", with(total, demoEuroRed))
	put(s, "A11", "Result", sheet.Style{})
	put(s, "B11", `=IF(C9<=B9,"Within budget","Over budget")`, sheet.Style{})
	put(s, "A13", "Notes: energy was lower than planned because of the mild winter; transport includes a train ticket.",
		sheet.Style{Fill: "FFF2CC", Wrap: true, VAlign: sheet.VAlignTop})
	s.Merges = append(s.Merges, sheet.Range{From: at("A13"), To: at("E15")})

	m := sheet.NewSheet("Months")
	wb.Sheets = append(wb.Sheets, m)
	put(m, "A1", "Month", head)
	put(m, "B1", "Spent", head)
	m.ColWidths[1] = 62
	spent := []float64{231.40, 224.85, 229.10, 226.95, 221.30, 219.75, 238.60, 235.20, 224.15, 227.45, 225.90, 227.70}
	for i, t := range []string{"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December"} {
		put(m, fmt.Sprintf("A%d", i+2), t, sheet.Style{})
		put(m, fmt.Sprintf("B%d", i+2), spent[i], sheet.Style{NumFmt: demoEuro})
	}
	put(m, "A14", "Total", sheet.Style{Bold: true})
	put(m, "B14", "=SUM(B2:B13)", with(total, demoEuro))
	return wb
}
