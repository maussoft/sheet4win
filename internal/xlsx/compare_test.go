package xlsx

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// compareOpts relax compareBooks for workbooks that went through another
// program.
type compareOpts struct {
	widthTol, heightTol float64 // points
	// ignoreStyle leaves styles out; ignoreLayout widths and heights.
	ignoreStyle, ignoreLayout bool
	// valueTol is the relative tolerance of numbers.
	valueTol float64
	// styleNorm, when set, is applied to both styles before comparing.
	styleNorm func(sheet.Style) sheet.Style
	// skipNames leaves out defined names.
	skipNames bool
}

// compareBooks lists the differences between two workbooks: sheets,
// cells (value, formula, style), widths, heights, hidden rows and
// columns, merges, frozen panes, names and the date system.
func compareBooks(got, want *sheet.Workbook, o compareOpts) []string {
	var diffs []string
	add := func(format string, args ...any) { diffs = append(diffs, fmt.Sprintf(format, args...)) }
	if got.Date1904 != want.Date1904 {
		add("Date1904 %v, want %v", got.Date1904, want.Date1904)
	}
	if len(got.Sheets) != len(want.Sheets) {
		add("%d sheets, want %d", len(got.Sheets), len(want.Sheets))
		return diffs
	}
	if !o.skipNames {
		for k, v := range want.Names {
			if got.Names[k] != v {
				add("name %q = %q, want %q", k, got.Names[k], v)
			}
		}
		for k, v := range got.Names {
			if _, ok := want.Names[k]; !ok {
				add("extra name %q = %q", k, v)
			}
		}
	}
	for i, ws := range want.Sheets {
		gs := got.Sheets[i]
		p := ws.Name + "!"
		if gs.Name != ws.Name {
			add("sheet %d named %q, want %q", i, gs.Name, ws.Name)
		}
		seen := map[sheet.Addr]bool{}
		for _, a := range append(gs.Addrs(), ws.Addrs()...) {
			if seen[a] {
				continue
			}
			seen[a] = true
			gc, wc := gs.Cell(a), ws.Cell(a)
			if gc == nil {
				gc = &sheet.Cell{}
			}
			if wc == nil {
				wc = &sheet.Cell{}
			}
			if !sameValue(gc.Value, wc.Value, o.valueTol) {
				add("%s%s value %s, want %s", p, a, show(gc.Value), show(wc.Value))
			}
			if gc.Formula != wc.Formula {
				add("%s%s formula %q, want %q", p, a, gc.Formula, wc.Formula)
			}
			if !o.ignoreStyle {
				gst, wst := got.Style(gc.Style), want.Style(wc.Style)
				gst, wst = normStyle(gst), normStyle(wst)
				if o.styleNorm != nil {
					gst, wst = o.styleNorm(gst), o.styleNorm(wst)
				}
				if gst != wst {
					add("%s%s style %+v, want %+v", p, a, gst, wst)
				}
			}
		}
		if !o.ignoreLayout {
			for _, c := range keys(gs.ColWidths, ws.ColWidths) {
				if d := math.Abs(gs.ColWidth(c) - ws.ColWidth(c)); d > o.widthTol+0.5 {
					add("%scolumn %s width %g, want %g", p, sheet.ColName(c), gs.ColWidth(c), ws.ColWidth(c))
				}
			}
			for _, r := range keys(gs.RowHeights, ws.RowHeights) {
				if d := math.Abs(gs.RowHeight(r) - ws.RowHeight(r)); d > o.heightTol+0.001 {
					add("%srow %d height %g, want %g", p, r+1, gs.RowHeight(r), ws.RowHeight(r))
				}
			}
		}
		for _, c := range keys(gs.HiddenCols, ws.HiddenCols) {
			if gs.HiddenCols[c] != ws.HiddenCols[c] {
				add("%scolumn %s hidden %v, want %v", p, sheet.ColName(c), gs.HiddenCols[c], ws.HiddenCols[c])
			}
		}
		for _, r := range keys(gs.HiddenRows, ws.HiddenRows) {
			if gs.HiddenRows[r] != ws.HiddenRows[r] {
				add("%srow %d hidden %v, want %v", p, r+1, gs.HiddenRows[r], ws.HiddenRows[r])
			}
		}
		if g, w := mergeList(gs.Merges), mergeList(ws.Merges); g != w {
			add("%smerges %s, want %s", p, g, w)
		}
		if gs.FrozenRows != ws.FrozenRows || gs.FrozenCols != ws.FrozenCols {
			add("%sfrozen %d rows %d cols, want %d rows %d cols", p, gs.FrozenRows, gs.FrozenCols, ws.FrozenRows, ws.FrozenCols)
		}
	}
	return diffs
}

// normStyle makes styles that look the same equal: the default font and
// size spelled out, black text and borders.
func normStyle(s sheet.Style) sheet.Style {
	if s.Font == sheet.DefaultFont {
		s.Font = ""
	}
	if s.Size == sheet.DefaultSize {
		s.Size = 0
	}
	if s.Color == "000000" {
		s.Color = ""
	}
	for _, b := range []*sheet.Border{&s.Left, &s.Right, &s.Top, &s.Bottom, &s.Diagonal} {
		if b.Color == "000000" {
			b.Color = ""
		}
		if b.Line == sheet.BorderNone {
			b.Color = ""
		}
	}
	if strings.EqualFold(s.NumFmt, "General") {
		s.NumFmt = ""
	}
	return s
}

func sameValue(a, b sheet.Value, tol float64) bool {
	if a.Kind == sheet.Number && b.Kind == sheet.Number && tol > 0 {
		return a.Num == b.Num || math.Abs(a.Num-b.Num) <= tol*math.Max(math.Abs(a.Num), math.Abs(b.Num))
	}
	return a.Equal(b)
}

func show(v sheet.Value) string {
	kinds := []string{"empty", "number", "text", "bool", "error"}
	return fmt.Sprintf("%s(%q)", kinds[v.Kind], v.String())
}

func keys[V any](a, b map[int]V) []int {
	set := map[int]bool{}
	for k := range a {
		set[k] = true
	}
	for k := range b {
		set[k] = true
	}
	out := make([]int, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func mergeList(ms []sheet.Range) string {
	var s []string
	for _, m := range ms {
		s = append(s, m.Norm().String())
	}
	sort.Strings(s)
	return strings.Join(s, " ")
}
