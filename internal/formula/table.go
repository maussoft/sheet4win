package formula

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// TableRef is a structured reference: Sales[Price], Sales[[#Totals],[Price]],
// Sales[@Price].
type TableRef struct {
	Table string // empty: the table the formula is in ([@Price])
	// The rows; none of them is the data rows.
	All, Headers, Data, Totals, ThisRow bool
	// The first and last column, both empty for all columns.
	From, To string

	bare    bool // only the name of the table, without brackets
	short   bool // write [#This Row] as @, as Excel shows it
	invalid bool // #REF!
}

// tableItems are the keywords for the rows.
func (r *TableRef) item(s string) bool {
	switch strings.ToLower(s) {
	case "#all":
		r.All = true
	case "#headers":
		r.Headers = true
	case "#data":
		r.Data = true
	case "#totals":
		r.Totals = true
	case "#this row":
		r.ThisRow = true
	default:
		return false
	}
	return true
}

// String writes the reference as files have it: Sales[[#This Row],[Price]].
func (r *TableRef) String() string {
	if r.invalid {
		return sheet.ErrRef
	}
	if r.bare {
		return r.Table
	}
	cols := ""
	if r.From != "" {
		cols = "[" + escapeColumn(r.From) + "]"
		if r.To != r.From {
			cols += ":[" + escapeColumn(r.To) + "]"
		}
	}
	if r.ThisRow && r.short {
		if r.From != "" && r.From == r.To && plainColumn(r.From, false) {
			cols = r.From
		}
		return r.Table + "[@" + cols + "]"
	}
	var parts []string
	for _, it := range []struct {
		on   bool
		name string
	}{{r.All, "#All"}, {r.Headers, "#Headers"}, {r.Data, "#Data"}, {r.Totals, "#Totals"}, {r.ThisRow, "#This Row"}} {
		if it.on {
			parts = append(parts, it.name)
		}
	}
	switch {
	case len(parts) == 0 && r.From == r.To && (r.From == "" || plainColumn(r.From, true)):
		return r.Table + "[" + r.From + "]"
	case len(parts) == 1 && r.From == "":
		return r.Table + "[" + parts[0] + "]"
	}
	for i, p := range parts {
		parts[i] = "[" + p + "]"
	}
	if cols != "" {
		parts = append(parts, cols)
	}
	return r.Table + "[" + strings.Join(parts, ",") + "]"
}

// plainColumn tells whether a column name needs no brackets of its own.
func plainColumn(s string, spaces bool) bool {
	for _, c := range s {
		if !(c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c) || spaces && c == ' ') {
			return false
		}
	}
	return s != "" && s == strings.TrimSpace(s)
}

// escapeColumn puts an apostrophe before the characters that mean
// something in a structured reference.
func escapeColumn(s string) string {
	if !strings.ContainsAny(s, "[]#'@") {
		return s
	}
	var b strings.Builder
	for _, c := range s {
		if strings.ContainsRune("[]#'@", c) {
			b.WriteByte('\'')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func unescapeColumn(s string) string {
	if !strings.Contains(s, "'") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// closeBracket is the index of the ] that closes the [ at the start of s,
// or -1.
func closeBracket(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			i++
		case '[':
			depth++
		case ']':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// lexTable reads the brackets of a structured reference at the start of s
// and returns the length; 0 when they are not one, such as the [1] of a
// reference to another workbook.
func lexTable(s string) (*TableRef, int) {
	end := closeBracket(s)
	if end < 0 {
		return nil, 0
	}
	n := end + 1
	if n < len(s) {
		if c, _ := utf8.DecodeRuneInString(s[n:]); isNameChar(c) || strings.ContainsRune("!'[$", c) {
			return nil, 0
		}
	}
	r := &TableRef{}
	in := s[1:end]
	trimmed := strings.TrimSpace(in)
	switch {
	case trimmed == "":
		return r, n
	case trimmed[0] == '@':
		r.ThisRow = true
		trimmed = strings.TrimSpace(trimmed[1:])
		if trimmed == "" {
			return r, n
		}
		if trimmed[0] != '[' {
			r.From = unescapeColumn(trimmed)
			r.To = r.From
			return r, n
		}
	case trimmed[0] == '#':
		if !r.item(trimmed) {
			return nil, 0
		}
		return r, n
	case trimmed[0] != '[':
		if strayBracket(in) {
			return nil, 0
		}
		r.From = unescapeColumn(in)
		r.To = r.From
		return r, n
	}
	// A list: [#Headers],[#Data],[First]:[Last].
	for rest := trimmed; ; {
		e := closeBracket(rest)
		if rest == "" || rest[0] != '[' || e < 0 {
			return nil, 0
		}
		part := rest[1:e]
		rest = strings.TrimSpace(rest[e+1:])
		if strings.HasPrefix(strings.TrimSpace(part), "#") {
			if r.From != "" || !r.item(strings.TrimSpace(part)) {
				return nil, 0
			}
		} else {
			if r.From != "" || part == "" || strayBracket(part) {
				return nil, 0
			}
			r.From = unescapeColumn(part)
			r.To = r.From
			if strings.HasPrefix(rest, ":") {
				rest = strings.TrimSpace(rest[1:])
				e := closeBracket(rest)
				if rest == "" || rest[0] != '[' || e < 2 || strayBracket(rest[1:e]) {
					return nil, 0
				}
				r.To = unescapeColumn(rest[1:e])
				rest = strings.TrimSpace(rest[e+1:])
			}
		}
		if rest == "" {
			return r, n
		}
		if rest[0] != ',' {
			return nil, 0
		}
		rest = strings.TrimSpace(rest[1:])
	}
}

// strayBracket tells whether a column name has brackets that are not
// escaped, which is an error.
func strayBracket(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			i++
		case '[', ']':
			return true
		}
	}
	return false
}

// find looks up the table of a reference for a formula at a on sheet s.
func (r *TableRef) find(wb *sheet.Workbook, s *sheet.Sheet, a sheet.Addr) (*sheet.Sheet, *sheet.Table) {
	if r.Table == "" {
		return s, s.TableAt(a)
	}
	return wb.Table(r.Table)
}

// table evaluates a structured reference: it is the reference to its cells.
func (c *ctx) table(r *TableRef) val {
	s, t := r.find(c.e.WB, c.sh, c.at)
	if t == nil {
		return c.noName()
	}
	out := t.Ref
	if r.From != "" {
		i, j := t.Column(r.From), t.Column(r.To)
		if i < 0 || j < 0 {
			return errv(sheet.ErrRef)
		}
		out.From.Col, out.To.Col = t.Ref.From.Col+min(i, j), t.Ref.From.Col+max(i, j)
	}
	data, ok := t.Data()
	switch {
	case r.All:
		return refv(s, out)
	case r.ThisRow:
		// The row of the formula, also from beside the table.
		if !ok || c.at.Row < data.From.Row || c.at.Row > data.To.Row {
			return errv(sheet.ErrValue)
		}
		out.From.Row, out.To.Row = c.at.Row, c.at.Row
		return refv(s, out)
	case r.Headers && !t.Header && !r.Data && !r.Totals, r.Totals && !t.Totals && !r.Data && !r.Headers:
		return errv(sheet.ErrRef)
	case r.Headers && !r.Data && !r.Totals:
		out.To.Row = out.From.Row
		return refv(s, out)
	case r.Totals && !r.Data && !r.Headers:
		out.From.Row = out.To.Row
		return refv(s, out)
	}
	if !r.Headers {
		out.From.Row = data.From.Row
	}
	if !r.Totals {
		out.To.Row = data.To.Row
	}
	if out.From.Row > out.To.Row {
		return errv(sheet.ErrRef)
	}
	return refv(s, out)
}

// rewriteTables rebuilds a formula with the references to tables changed
// by f, which returns false to leave one as it is. The name of a table
// alone is a reference too.
func rewriteTables(src string, f func(r *TableRef) bool) string {
	toks, err := Lex(src)
	if err != nil {
		return src
	}
	binds := bindings(toks)
	var b strings.Builder
	last := 0
	for i, t := range toks {
		if boundName(binds, i, t) {
			continue
		}
		var r TableRef
		switch t.Type {
		case tkTable:
			r = *t.Table
		case tkName:
			if isCall(toks, i) {
				continue
			}
			r = TableRef{Table: t.Text, bare: true}
		default:
			continue
		}
		if !f(&r) {
			continue
		}
		b.WriteString(src[last:t.Pos])
		b.WriteString(r.String())
		last = t.End
	}
	if last == 0 {
		return src
	}
	b.WriteString(src[last:])
	return b.String()
}

// isCall tells whether the name at i is the name of a function.
func isCall(toks []Token, i int) bool {
	for i++; i < len(toks) && toks[i].Type == tkSpace; i++ {
	}
	return i < len(toks) && toks[i].Type == tkLParen
}

// Show is a formula as Excel shows it: Sales[@Price] for what files have
// as Sales[[#This Row],[Price]].
func Show(src string) string {
	if !strings.Contains(src, "[") {
		return src
	}
	return rewriteTables(src, func(r *TableRef) bool {
		r.short = r.ThisRow
		return r.short
	})
}

// ResolveTables completes the references to tables of a formula typed at a
// on sheet s: [@Price] gets the name of its table, and names are written as
// the table has them. A table or column that does not exist is an error, as
// it is in Excel.
func ResolveTables(src string, wb *sheet.Workbook, s *sheet.Sheet, a sheet.Addr) (string, error) {
	var err error
	out := rewriteTables(src, func(r *TableRef) bool {
		_, t := r.find(wb, s, a)
		if t == nil {
			switch {
			case r.bare: // a defined name
			case r.Table == "":
				err = errors.New("the cell is not in a table")
			default:
				err = fmt.Errorf("there is no table %q", r.Table)
			}
			return false
		}
		r.Table = t.Name
		for _, name := range []*string{&r.From, &r.To} {
			if *name == "" {
				continue
			}
			i := t.Column(*name)
			if i < 0 {
				err = fmt.Errorf("table %s has no column %q", t.Name, *name)
				return false
			}
			*name = t.Columns[i].Name
		}
		return true
	})
	return out, err
}

// RenameTables changes the names of tables in a formula; names maps the
// old names in lower case to the new ones.
func RenameTables(src string, names map[string]string) string {
	return rewriteTables(src, func(r *TableRef) bool {
		name, ok := names[strings.ToLower(r.Table)]
		if ok {
			r.Table = name
		}
		return ok
	})
}

// DeleteTable makes the references to a table #REF!.
func DeleteTable(src, name string) string {
	return rewriteTables(src, func(r *TableRef) bool {
		r.invalid = strings.EqualFold(r.Table, name)
		return r.invalid
	})
}

// RenameColumns changes names of columns of a table in a formula; names
// maps the old names in lower case to the new ones.
func RenameColumns(src, table string, names map[string]string) string {
	return rewriteTables(src, func(r *TableRef) bool {
		if r.From == "" || !strings.EqualFold(r.Table, table) {
			return false
		}
		changed := false
		for _, name := range []*string{&r.From, &r.To} {
			if n, ok := names[strings.ToLower(*name)]; ok {
				*name, changed = n, true
			}
		}
		return changed
	})
}

// DeleteColumns adjusts a formula for columns from to to-1 (indexes) that
// are deleted from table t, which still has them: a reference to one of
// them becomes #REF!, a range of columns shrinks.
func DeleteColumns(src string, t *sheet.Table, from, to int) string {
	return rewriteTables(src, func(r *TableRef) bool {
		if r.From == "" || !strings.EqualFold(r.Table, t.Name) {
			return false
		}
		i, j := t.Column(r.From), t.Column(r.To)
		if i < 0 || j < 0 {
			return false
		}
		i, j = min(i, j), max(i, j)
		lo, hi := i, j
		if lo >= from && lo < to {
			lo = to
		}
		if hi >= from && hi < to {
			hi = from - 1
		}
		if lo == i && hi == j {
			return false
		}
		if lo > hi {
			r.invalid = true
			return true
		}
		r.From, r.To = t.Columns[lo].Name, t.Columns[hi].Name
		return true
	})
}

// filteredOut tells whether the hidden row of a is hidden by the filter of
// a table.
func filteredOut(s *sheet.Sheet, a sheet.Addr) bool {
	t := s.TableAt(a)
	if t == nil || !t.Filtered() {
		return false
	}
	data, _ := t.Data()
	return data.Contains(a)
}
