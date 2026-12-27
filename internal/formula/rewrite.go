package formula

import (
	"slices"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// rewrite rebuilds a formula with each reference replaced by what f
// makes of it; everything else stays as typed. A formula that does not
// lex is returned unchanged.
func rewrite(src string, f func(r *RefToken)) string {
	toks, err := Lex(src)
	if err != nil {
		return src
	}
	var b strings.Builder
	last := 0
	for _, t := range toks {
		if t.Type != tkRef {
			continue
		}
		b.WriteString(src[last:t.Pos])
		r := *t.Ref
		f(&r)
		b.WriteString(r.String())
		last = t.End
	}
	b.WriteString(src[last:])
	return b.String()
}

// Shift moves the relative references of a formula by dRows and dCols,
// as copying or filling a cell does. References pushed off the sheet
// become #REF!.
func Shift(src string, dRows, dCols int) string {
	if dRows == 0 && dCols == 0 {
		return src
	}
	return rewrite(src, func(r *RefToken) {
		if r.Invalid {
			return
		}
		move := func(a *sheet.Addr, abs [2]bool) {
			if !abs[0] && !r.Cols {
				a.Row += dRows
			}
			if !abs[1] && !r.Rows {
				a.Col += dCols
			}
		}
		move(&r.From, r.AbsFrom)
		move(&r.To, r.AbsTo)
		if r.From.Row < 0 || r.From.Col < 0 || r.To.Row >= sheet.MaxRows || r.To.Col >= sheet.MaxCols ||
			r.To.Row < 0 || r.To.Col < 0 || r.From.Row >= sheet.MaxRows || r.From.Col >= sheet.MaxCols {
			r.Invalid = true
		}
	})
}

// Axis is rows or columns.
type Axis int

const (
	Rows Axis = iota
	Cols
)

// Insert adjusts a formula for n rows or columns inserted at index at of
// the sheet named target (n < 0 deletes -n of them). own is the name of
// the sheet the formula is on: its unqualified references point there.
// References into deleted cells become #REF!; ranges shrink or grow.
func Insert(src, own, target string, axis Axis, at, n int) string {
	if n == 0 {
		return src
	}
	return rewrite(src, func(r *RefToken) {
		if r.Invalid {
			return
		}
		if r.Last != "" {
			return // the rows of several sheets do not move together
		}
		name := r.Sheet
		if name == "" {
			name = own
		}
		if !strings.EqualFold(name, target) {
			return
		}
		if axis == Rows && r.Cols || axis == Cols && r.Rows {
			return // whole columns don't change when rows are inserted
		}
		get := func(a *sheet.Addr) *int {
			if axis == Rows {
				return &a.Row
			}
			return &a.Col
		}
		lo, hi := get(&r.From), get(&r.To)
		if n > 0 {
			if *lo >= at {
				*lo += n
			}
			if *hi >= at {
				*hi += n
			}
			limit := sheet.MaxRows
			if axis == Cols {
				limit = sheet.MaxCols
			}
			if *lo >= limit {
				r.Invalid = true
			} else if *hi >= limit {
				*hi = limit - 1
			}
			return
		}
		del := -n
		end := at + del // first index after the deleted block
		switch {
		case *hi < at:
			// Before the deleted block.
		case *lo >= end:
			*lo -= del
			*hi -= del
		case *lo >= at && *hi < end:
			r.Invalid = true // entirely deleted
		default:
			// Partly deleted: the range shrinks.
			newLo := *lo
			if newLo >= at {
				newLo = at
			}
			newHi := *hi - del
			if *hi < end {
				newHi = at - 1
			}
			*lo, *hi = newLo, newHi
			if *hi < *lo {
				r.Invalid = true
			}
		}
	})
}

// Move adjusts a formula for cells moved (cut and pasted) from src to
// dst on sheet target: references into the moved block follow it.
func Move(formula, own, target string, from sheet.Range, dRows, dCols int) string {
	return rewrite(formula, func(r *RefToken) {
		if r.Invalid || r.Rows || r.Cols {
			return
		}
		if r.Last != "" {
			return // the rows of several sheets do not move together
		}
		name := r.Sheet
		if name == "" {
			name = own
		}
		if !strings.EqualFold(name, target) {
			return
		}
		if from.Contains(r.From) && from.Contains(r.To) {
			r.From.Row += dRows
			r.From.Col += dCols
			r.To.Row += dRows
			r.To.Col += dCols
			if r.From.Row < 0 || r.From.Col < 0 || r.To.Row >= sheet.MaxRows || r.To.Col >= sheet.MaxCols {
				r.Invalid = true
			}
		}
	})
}

// RenameSheet changes the sheet name in the references of a formula.
func RenameSheet(src, old, new string) string {
	return rewrite(src, func(r *RefToken) {
		if r.Sheet != "" && strings.EqualFold(r.Sheet, old) {
			r.Sheet = new
		}
		if r.Last != "" && strings.EqualFold(r.Last, old) {
			r.Last = new
		}
	})
}

// DeleteSheet makes the references to a deleted sheet #REF!. sheets are the
// names of the sheets before it was deleted, in order: a reference such as
// Jan:Dec!A1 goes on with the sheet next to it.
func DeleteSheet(src, name string, sheets []string) string {
	index := func(s string) int {
		return slices.IndexFunc(sheets, func(x string) bool { return strings.EqualFold(x, s) })
	}
	return rewrite(src, func(r *RefToken) {
		if r.Last != "" {
			first, last := index(r.Sheet), index(r.Last)
			gone := index(name)
			if first < 0 || last < 0 || gone != first && gone != last {
				return
			}
			if first != last {
				step := 1
				if first > last {
					step = -1
				}
				if gone == first {
					first += step
				} else {
					last -= step
				}
				r.Sheet, r.Last = sheets[first], sheets[last]
				if first == last {
					r.Last = ""
				}
				return
			}
			r.Last = ""
		}
		if r.Sheet != "" && strings.EqualFold(r.Sheet, name) {
			r.Invalid = true
			r.Sheet = "" // the sheet is gone: #REF!, as in Excel
		}
	})
}

// Canonical rewrites a formula in its normal form: function names in
// upper case, references in upper case. It is what is stored after the
// user types a formula.
func Canonical(src string) string {
	toks, err := Lex(src)
	if err != nil {
		return src
	}
	var b strings.Builder
	last := 0
	for i, t := range toks {
		var repl string
		switch t.Type {
		case tkRef:
			repl = t.Ref.String()
		case tkTable:
			repl = t.Table.String()
		case tkName:
			next := i + 1
			for next < len(toks) && toks[next].Type == tkSpace {
				next++
			}
			if next < len(toks) && toks[next].Type == tkLParen {
				up := strings.ToUpper(t.Text)
				if funcs[strings.TrimPrefix(up, "_XLFN.")] != nil {
					repl = up
				} else {
					repl = t.Text
				}
			} else {
				repl = t.Text
			}
		case tkBool:
			repl = t.Text
		default:
			continue
		}
		b.WriteString(src[last:t.Pos])
		b.WriteString(repl)
		last = t.End
	}
	b.WriteString(src[last:])
	return b.String()
}
