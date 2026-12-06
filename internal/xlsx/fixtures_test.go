package xlsx

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// expectBook is the expected content of a fixture made by another
// program (see tools/genrefxlsx): only what is listed is checked.
type expectBook struct {
	Date1904 bool              `json:"date1904"`
	Names    map[string]string `json:"names"`
	Sheets   []expectSheet     `json:"sheets"`
}

type expectSheet struct {
	Name       string                `json:"name"`
	Cells      map[string]expectCell `json:"cells"`
	ColWidths  map[string]float64    `json:"colWidths"`
	RowHeights map[string]float64    `json:"rowHeights"`
	HiddenCols []string              `json:"hiddenCols"`
	HiddenRows []int                 `json:"hiddenRows"`
	Merges     []string              `json:"merges"`
	Frozen     []int                 `json:"frozen"`
}

// expectCell is a cell: T is "n", "s", "b", "e" or "" for empty, V the
// value, F the formula, and Style the properties of the style to check,
// named as styleProps names them.
type expectCell struct {
	T     string         `json:"t"`
	V     any            `json:"v"`
	F     string         `json:"f"`
	Style map[string]any `json:"style"`
}

// styleProps describes a style as the JSON of the fixtures does.
func styleProps(s sheet.Style) map[string]any {
	border := func(b sheet.Border) []any { return []any{float64(b.Line), b.Color} }
	return map[string]any{
		"font": s.Font, "size": s.Size, "bold": s.Bold, "italic": s.Italic, "underline": s.Underline,
		"strike": s.Strike, "color": s.Color, "fill": s.Fill, "hAlign": float64(s.HAlign),
		"vAlign": float64(s.VAlign), "wrap": s.Wrap, "indent": float64(s.Indent), "numFmt": s.NumFmt,
		"left": border(s.Left), "right": border(s.Right), "top": border(s.Top), "bottom": border(s.Bottom),
	}
}

// fixtureWidthTol is the tolerance of column widths in points: openpyxl
// writes what it is given, LibreOffice converts from its own units.
var fixtureWidthTol = map[string]float64{"openpyxl": 0.5, "fods": 2}

// TestFixtures reads the workbooks that openpyxl and LibreOffice made
// (testdata/openpyxl, testdata/fods) and checks them against the JSON
// written with them.
func TestFixtures(t *testing.T) {
	for _, dir := range []string{"openpyxl", "fods"} {
		files, _ := filepath.Glob(filepath.Join("testdata", dir, "*.json"))
		if len(files) == 0 {
			t.Fatalf("no fixtures in testdata/%s: %s", dir, regenerate)
		}
		for _, jf := range files {
			name := strings.TrimSuffix(filepath.Base(jf), ".json")
			t.Run(dir+"/"+name, func(t *testing.T) {
				var want expectBook
				data, err := os.ReadFile(jf)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(data, &want); err != nil {
					t.Fatal(err)
				}
				data, err = os.ReadFile(strings.TrimSuffix(jf, ".json") + ".xlsx")
				if err != nil {
					t.Fatal(err)
				}
				wb, err := Read(data)
				if err != nil {
					t.Fatal(err)
				}
				for _, d := range checkExpect(wb, want, fixtureWidthTol[dir]) {
					t.Error(d)
				}
				// And what we read we write and read back the same.
				out, err := Write(wb)
				if err != nil {
					t.Fatal(err)
				}
				again, err := Read(out)
				if err != nil {
					t.Fatal(err)
				}
				for _, d := range compareBooks(again, wb, compareOpts{}) {
					t.Errorf("round trip: %s", d)
				}
			})
		}
	}
}

// checkExpect compares a workbook with the expectations of a fixture.
func checkExpect(wb *sheet.Workbook, want expectBook, widthTol float64) []string {
	var diffs []string
	add := func(format string, args ...any) { diffs = append(diffs, fmt.Sprintf(format, args...)) }
	if wb.Date1904 != want.Date1904 {
		add("Date1904 %v, want %v", wb.Date1904, want.Date1904)
	}
	for k, v := range want.Names {
		if wb.Names[k] != v {
			add("name %q = %q, want %q (names %v)", k, wb.Names[k], v, wb.Names)
		}
	}
	if len(wb.Sheets) != len(want.Sheets) {
		add("%d sheets, want %d", len(wb.Sheets), len(want.Sheets))
		return diffs
	}
	for i, ws := range want.Sheets {
		s := wb.Sheets[i]
		if s.Name != ws.Name {
			add("sheet %d is %q, want %q", i, s.Name, ws.Name)
		}
		refs := make([]string, 0, len(ws.Cells))
		for ref := range ws.Cells {
			refs = append(refs, ref)
		}
		sort.Strings(refs)
		for _, ref := range refs {
			wc := ws.Cells[ref]
			a, ok := sheet.ParseAddr(ref)
			if !ok {
				add("bad reference %q in the fixture", ref)
				continue
			}
			c := s.Cell(a)
			if c == nil {
				c = &sheet.Cell{}
			}
			if d := checkValue(c.Value, wc); d != "" {
				add("%s!%s: %s", s.Name, ref, d)
			}
			if c.Formula != wc.F {
				add("%s!%s: formula %q, want %q", s.Name, ref, c.Formula, wc.F)
			}
			props := styleProps(wb.Style(c.Style))
			for k, v := range wc.Style {
				got, ok := props[k]
				if !ok {
					add("unknown style property %q in the fixture", k)
					continue
				}
				if fmt.Sprint(got) != fmt.Sprint(v) {
					add("%s!%s: style %s %v, want %v", s.Name, ref, k, got, v)
				}
			}
		}
		for col, w := range ws.ColWidths {
			c := sheet.ColIndex(col)
			if math.Abs(s.ColWidth(c)-w) > widthTol {
				add("%s: column %s width %g, want %g", s.Name, col, s.ColWidth(c), w)
			}
		}
		for row, h := range ws.RowHeights {
			var r int
			fmt.Sscan(row, &r)
			if math.Abs(s.RowHeight(r-1)-h) > 0.01 {
				add("%s: row %s height %g, want %g", s.Name, row, s.RowHeight(r-1), h)
			}
		}
		for _, col := range ws.HiddenCols {
			if !s.HiddenCols[sheet.ColIndex(col)] {
				add("%s: column %s not hidden", s.Name, col)
			}
		}
		for _, r := range ws.HiddenRows {
			if !s.HiddenRows[r-1] {
				add("%s: row %d not hidden", s.Name, r)
			}
		}
		if ws.Merges != nil {
			var ms []sheet.Range
			for _, m := range ws.Merges {
				r, _ := sheet.ParseRange(m)
				ms = append(ms, r)
			}
			if g, w := mergeList(s.Merges), mergeList(ms); g != w {
				add("%s: merges %s, want %s", s.Name, g, w)
			}
		}
		if ws.Frozen != nil && (s.FrozenRows != ws.Frozen[0] || s.FrozenCols != ws.Frozen[1]) {
			add("%s: frozen %d,%d, want %v", s.Name, s.FrozenRows, s.FrozenCols, ws.Frozen)
		}
	}
	return diffs
}

func checkValue(v sheet.Value, want expectCell) string {
	switch want.T {
	case "":
		if v.Kind != sheet.Empty {
			return fmt.Sprintf("value %s, want empty", show(v))
		}
	case "n":
		f, _ := want.V.(float64)
		if v.Kind != sheet.Number || math.Abs(v.Num-f) > 1e-9*math.Max(1, math.Abs(f)) {
			return fmt.Sprintf("value %s, want number %v", show(v), want.V)
		}
	case "s":
		if v.Kind != sheet.Text || v.Str != want.V {
			return fmt.Sprintf("value %s, want text %q", show(v), want.V)
		}
	case "b":
		if v.Kind != sheet.Bool || v.True() != want.V {
			return fmt.Sprintf("value %s, want bool %v", show(v), want.V)
		}
	case "e":
		if v.Kind != sheet.Error || v.Str != want.V {
			return fmt.Sprintf("value %s, want error %v", show(v), want.V)
		}
	}
	return ""
}
