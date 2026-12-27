package rules

import (
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/rawxml"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

// Validation says what may be typed in cells.
type Validation struct {
	area     []sheet.Range
	typ, op  string
	formulas []string
	blank    bool
	arrow    bool

	Check bool   // refuse, or warn about, other values
	Style string // "stop", "warning" or "information"
	// The message for a wrong value, and the one when the cell is selected.
	ErrorTitle, Error, PromptTitle, Prompt string
}

func (r *Rules) readValidation(n *rawxml.Node) {
	v := &Validation{area: areaOf(n), typ: attr(n, "type", "none"), op: attr(n, "operator", "between"), blank: yes(n, "allowBlank", false),
		// The attribute says the opposite of its name.
		arrow: !yes(n, "showDropDown", false),
		Check: yes(n, "showErrorMessage", false), Style: attr(n, "errorStyle", "stop"),
		ErrorTitle: attr(n, "errorTitle", ""), Error: attr(n, "error", "")}
	if yes(n, "showInputMessage", false) {
		v.PromptTitle, v.Prompt = attr(n, "promptTitle", ""), attr(n, "prompt", "")
	}
	for _, name := range []string{"formula1", "formula2"} {
		for _, k := range named(n, name) {
			if s, ok := k.Content(); ok {
				v.formulas = append(v.formulas, xlsx.CleanFormula(s))
			}
		}
	}
	if len(v.area) > 0 {
		r.valid = append(r.valid, v)
	}
}

// Validation is the rule for what may be typed in a cell, or nil.
func (r *Rules) Validation(a sheet.Addr) *Validation {
	for _, v := range r.valid {
		if contains(v.area, a) {
			return v
		}
	}
	return nil
}

// maxChoices limits the list of a cell.
const maxChoices = 1000

// Choices are the values to choose from in a cell, nil when it has no list.
func (r *Rules) Choices(a sheet.Addr) []string {
	v := r.Validation(a)
	if v == nil || v.typ != "list" || !v.arrow {
		return nil
	}
	return r.choices(v, a)
}

func (r *Rules) choices(v *Validation, a sheet.Addr) []string {
	src := at(v.formulas, 0, v.area, a)
	if src == "" {
		return nil
	}
	var out []string
	if len(src) > 1 && src[0] == '"' && src[len(src)-1] == '"' {
		for _, s := range strings.Split(strings.ReplaceAll(src[1:len(src)-1], `""`, `"`), ",") {
			out = append(out, strings.TrimSpace(s))
		}
		return out
	}
	size := func(f string) int { return int(r.e.Eval(r.si, a, f+"("+src+")").Num) }
	rows, cols := size("ROWS"), size("COLUMNS")
	// Of a whole column only the part with values.
	if used, ok := r.used(); ok {
		rows = min(rows, used.To.Row+1)
	}
	for i := 1; i <= rows; i++ {
		for j := 1; j <= cols && len(out) < maxChoices; j++ {
			x := r.e.Eval(r.si, a, "INDEX("+src+","+strconv.Itoa(i)+","+strconv.Itoa(j)+")&\"\"")
			if x.Kind == sheet.Text && x.Str != "" {
				out = append(out, x.Str)
			}
		}
	}
	return out
}

func (r *Rules) used() (sheet.Range, bool) {
	var out sheet.Range
	found := false
	for _, s := range r.e.WB.Sheets {
		for _, a := range s.ShownAddrs() {
			out.To.Row = max(out.To.Row, a.Row)
			found = true
		}
	}
	return out, found
}

// Allowed tells whether the value a cell has now is one that its rule allows.
func (r *Rules) Allowed(a sheet.Addr) bool {
	v := r.Validation(a)
	if v == nil || v.typ == "none" {
		return true
	}
	x := r.s.Value(a)
	if x.Kind == sheet.Empty {
		return true // clearing a cell is always possible
	}
	f1, f2 := at(v.formulas, 0, v.area, a), at(v.formulas, 1, v.area, a)
	if f1 == "" {
		return true
	}
	switch v.typ {
	case "list":
		// Excel looks at capitals only when the list is in the rule itself.
		return slices.ContainsFunc(r.choices(v, a), func(s string) bool {
			if f1[0] == '"' {
				return s == x.String()
			}
			return strings.EqualFold(s, x.String())
		})
	case "custom":
		return r.isTrue(a, f1)
	case "textLength":
		return r.compared(a, "LEN("+a.String()+")", v.op, f1, f2)
	case "whole":
		if x.Kind != sheet.Number || x.Num != float64(int64(x.Num)) {
			return false
		}
	case "decimal", "date", "time":
		if x.Kind != sheet.Number {
			return false
		}
	default:
		return true
	}
	return r.compared(a, a.String(), v.op, f1, f2)
}

// IsList tells whether the rule has a list to choose from.
func (v *Validation) IsList() bool { return v.typ == "list" && v.arrow }
