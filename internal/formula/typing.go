package formula

import (
	"strings"

	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// Close adds the closing parentheses that are missing at the end of a typed
// formula, as Excel does. It returns the formula as it was when that is not
// what is wrong with it.
func Close(src string) string {
	if Valid(src) == nil {
		return src
	}
	toks, err := Lex(src)
	if err != nil {
		return src
	}
	open := 0
	for _, t := range toks {
		switch t.Type {
		case tkLParen:
			open++
		case tkRParen:
			open--
		}
	}
	if open > 0 {
		if s := src + strings.Repeat(")", open); Valid(s) == nil {
			return s
		}
	}
	return src
}

// IsCalculation tells whether text that starts with + or - is a formula, such
// as +B1*2, and not a text like "- to do": it parses, and the names in it
// exist.
func IsCalculation(src string, wb *sheet.Workbook) bool {
	if src == "" || src[0] != '+' && src[0] != '-' || Valid(src) != nil {
		return false
	}
	toks, _ := lexSolid(src)
	for i, t := range toks {
		if t.Type != tkName {
			continue
		}
		if i+1 < len(toks) && toks[i+1].Type == tkLParen {
			if funcs[strings.ToUpper(t.Text)] == nil && !hasName(wb.Names, t.Text) {
				return false
			}
		} else if _, table := wb.Table(t.Text); table == nil && !hasName(wb.Names, t.Text) {
			return false
		}
	}
	return true
}

// Formats of the results of functions.
const (
	formatDate     = "m/d/yyyy"
	formatDateTime = "m/d/yyyy h:mm"
	formatTime     = "h:mm AM/PM"
	formatMoney    = `"$"#,##0.00_);[Red]\("$"#,##0.00\)`
)

// ResultFormat is the number format a cell gets when a formula is typed in
// it: that of the cells it calculates with, or one that suits the function.
// Empty is General. format gives the format of a cell.
func ResultFormat(src string, s *sheet.Sheet, wb *sheet.Workbook, format func(s *sheet.Sheet, a sheet.Addr) string) string {
	n, err := Parse(src)
	if err != nil {
		return ""
	}
	var of func(n Node) string
	first := func(list []Node) string {
		for _, n := range list {
			if f := of(n); f != "" {
				return f
			}
		}
		return ""
	}
	of = func(n Node) string {
		switch n := n.(type) {
		case *refNode:
			on := s
			if n.ref.Sheet != "" {
				on = wb.Sheet(n.ref.Sheet)
			}
			if on == nil || n.ref.Invalid {
				return ""
			}
			if f := format(on, n.ref.From); !numfmt.IsText(f) {
				return f
			}
		case *unaryNode:
			return of(n.x)
		case *binNode:
			a, b := of(n.a), of(n.b)
			dates := func(f string) bool { return f != "" && numfmt.IsDate(f) }
			switch n.op {
			case "+", "-":
				if dates(a) && dates(b) {
					if n.op == "-" && numfmt.HasDate(a) && numfmt.HasDate(b) {
						return "" // the days between two dates
					}
					return a
				}
				if a == "" || dates(b) && n.op == "+" {
					return b
				}
				return a
			case "*", "/":
				if dates(a) || dates(b) {
					return ""
				}
				if a == "" || numfmt.IsPercent(a) && b != "" {
					return b
				}
				return a
			}
		case *callNode:
			switch n.name {
			case "TODAY", "DATE":
				return formatDate
			case "NOW":
				return formatDateTime
			case "TIME":
				return formatTime
			case "PMT", "PV", "FV", "NPV", "IPMT", "PPMT", "SLN", "SYD", "DDB", "DB", "XNPV":
				return formatMoney
			case "IRR", "RATE", "XIRR", "MIRR":
				return "0%"
			case "SUM", "AVERAGE", "MIN", "MAX", "MEDIAN", "ABS", "SUBTOTAL", "SINGLE", "SORT", "UNIQUE", "LARGE", "SMALL":
				if n.name == "SUBTOTAL" && len(n.args) > 1 {
					return first(n.args[1:])
				}
				return first(n.args[:min(len(n.args), 1)])
			case "ROUND", "ROUNDUP", "ROUNDDOWN":
				return first(n.args[:min(len(n.args), 1)])
			case "IF":
				if len(n.args) > 1 {
					return first(n.args[1:])
				}
			case "IFERROR", "IFNA":
				return first(n.args)
			}
		}
		return ""
	}
	return of(n)
}

// CycleRef makes the reference at a position of a formula absolute, then only
// its row, then only its column, and then relative again (F4). from and to are
// byte offsets of the selection; all references in it change. It returns the
// new formula and selection.
func CycleRef(src string, from, to int) (string, int, int) {
	toks, err := Lex(src)
	if err != nil {
		// A formula being typed is often not finished: the part before the
		// cursor will do.
		if toks, err = Lex(src[:to]); err != nil {
			return src, from, to
		}
	}
	var next *[2]bool // the same for all of them
	var b strings.Builder
	last, start, end := 0, -1, to
	for _, t := range toks {
		if t.Type != tkRef || t.Ref.Invalid || t.End < from || t.Pos > to || from != to && (t.End == from || t.Pos == to) {
			continue
		}
		r := *t.Ref
		if next == nil {
			// $A$1, A$1, $A1, A1; for whole columns and rows on and off.
			a := r.AbsFrom
			var n [2]bool
			switch {
			case a[0] && a[1]:
				n = [2]bool{true, false}
			case a[0]:
				n = [2]bool{false, true}
			case a[1]:
				n = [2]bool{false, false}
			default:
				n = [2]bool{true, true}
			}
			if r.Cols {
				n = [2]bool{!a[1], !a[1]}
			}
			if r.Rows {
				n = [2]bool{!a[0], !a[0]}
			}
			next = &n
		}
		r.AbsFrom, r.AbsTo = *next, *next
		b.WriteString(src[last:t.Pos])
		if start < 0 {
			start = b.Len()
		}
		b.WriteString(r.String())
		end = b.Len()
		last = t.End
	}
	if next == nil {
		return src, from, to
	}
	b.WriteString(src[last:])
	if from == to {
		return b.String(), end, end
	}
	return b.String(), start, end
}

// LinkArg is the first argument of a formula that is a call of HYPERLINK, as
// it is written; "" for other formulas.
func LinkArg(src string) string {
	toks, err := lexSolid(src)
	if err != nil || len(toks) < 4 || !strings.EqualFold(toks[0].Text, "HYPERLINK") || toks[1].Type != tkLParen {
		return ""
	}
	depth := 0
	for _, t := range toks[1:] {
		switch {
		case t.Type == tkLParen:
			depth++
		case t.Type == tkRParen:
			depth--
		}
		if depth == 0 || depth == 1 && t.Type == tkComma {
			return src[toks[1].End:t.Pos]
		}
	}
	return ""
}
