// Package formula parses and evaluates spreadsheet formulas in the syntax
// of Excel (English function names, comma separated arguments, A1
// references), and rewrites their references when cells are copied, filled,
// inserted or deleted.
package formula

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/maussoft/sheet4win/internal/sheet"
)

type tokType uint8

const (
	tkEOF tokType = iota
	tkNumber
	tkString
	tkBool
	tkError
	tkRef  // A1, $A$1, A1:B2, A:A, 1:1, with an optional sheet
	tkName // a function name (followed by "(") or a defined name
	tkOp   // + - * / ^ & = <> < <= > >= %
	tkLParen
	tkRParen
	tkComma
	tkSemicolon // row separator in array constants
	tkLBrace
	tkRBrace
	tkSpace
	tkTable // Sales[Price], see TableRef
)

// Token is a piece of a formula. Pos and End are byte offsets in the
// formula text, so that a formula can be rewritten without changing
// anything but its references.
type Token struct {
	Type     tokType
	Text     string
	Pos, End int
	Ref      *RefToken // for tkRef
	Table    *TableRef // for tkTable
}

// RefToken is a parsed reference.
type RefToken struct {
	Sheet string // empty: the formula's own sheet
	Last  string // for Jan:Dec!A1, the last sheet
	// Kind of reference.
	Cols, Rows bool // whole columns (A:C) or whole rows (1:3)
	From, To   sheet.Addr
	AbsFrom    [2]bool // [row, col] are absolute ($)
	AbsTo      [2]bool
	Single     bool // a single cell, not a range
	Invalid    bool // #REF!
}

// String writes the reference back in A1 syntax.
func (r *RefToken) String() string {
	var b strings.Builder
	if r.Sheet != "" {
		first, last := QuoteSheet(r.Sheet), QuoteSheet(r.Last)
		switch {
		case r.Last == "":
			b.WriteString(first)
		case first[0] == '\'' || last[0] == '\'':
			// The quotes go around both: 'Q1 sales:Q4 sales'!A1.
			b.WriteString("'" + strings.ReplaceAll(r.Sheet+":"+r.Last, "'", "''") + "'")
		default:
			b.WriteString(first + ":" + last)
		}
		b.WriteByte('!')
	}
	if r.Invalid {
		b.WriteString(sheet.ErrRef)
		return b.String()
	}
	dollar := func(on bool) {
		if on {
			b.WriteByte('$')
		}
	}
	part := func(a sheet.Addr, abs [2]bool) {
		switch {
		case r.Cols:
			dollar(abs[1])
			b.WriteString(sheet.ColName(a.Col))
		case r.Rows:
			dollar(abs[0])
			fmt.Fprint(&b, a.Row+1)
		default:
			dollar(abs[1])
			b.WriteString(sheet.ColName(a.Col))
			dollar(abs[0])
			fmt.Fprint(&b, a.Row+1)
		}
	}
	part(r.From, r.AbsFrom)
	if !r.Single {
		b.WriteByte(':')
		part(r.To, r.AbsTo)
	}
	return b.String()
}

// QuoteSheet quotes a sheet name when a formula needs it: 'My Sheet'.
func QuoteSheet(name string) string {
	plain := name != ""
	for i, r := range name {
		if !(r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r) && i > 0) {
			plain = false
			break
		}
	}
	// A name that looks like a reference (A1, R1C1) or a boolean needs quotes too.
	if plain {
		if _, ok := sheet.ParseAddr(name); ok {
			plain = false
		}
		if strings.EqualFold(name, "TRUE") || strings.EqualFold(name, "FALSE") {
			plain = false
		}
		if len(name) > 1 && (name[0] == 'R' || name[0] == 'r' || name[0] == 'C' || name[0] == 'c') && unicode.IsDigit(rune(name[1])) {
			plain = false
		}
	}
	if plain {
		return name
	}
	return "'" + strings.ReplaceAll(name, "'", "''") + "'"
}

// SyntaxError is a formula that cannot be parsed.
type SyntaxError struct {
	Pos int
	Msg string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("formula: %s at %d", e.Msg, e.Pos) }

func isNameStart(r rune) bool { return r == '_' || r == '\\' || unicode.IsLetter(r) }
func isNameChar(r rune) bool {
	return r == '_' || r == '.' || r == '\\' || r == '?' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// Lex splits a formula (without the leading "=") into tokens. Spaces are
// kept as tkSpace tokens so that the text can be rebuilt.
func Lex(src string) ([]Token, error) {
	var toks []Token
	i := 0
	for i < len(src) {
		start := i
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			for i < len(src) && (src[i] == ' ' || src[i] == '\t' || src[i] == '\n' || src[i] == '\r') {
				i++
			}
			toks = append(toks, Token{Type: tkSpace, Text: src[start:i], Pos: start, End: i})
		case c == '"':
			i++
			var b strings.Builder
			for {
				if i >= len(src) {
					return nil, &SyntaxError{start, "unterminated string"}
				}
				if src[i] == '"' {
					if i+1 < len(src) && src[i+1] == '"' {
						b.WriteByte('"')
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteByte(src[i])
				i++
			}
			toks = append(toks, Token{Type: tkString, Text: b.String(), Pos: start, End: i})
		case c == '#':
			found := false
			for _, code := range sheet.ErrorCodes {
				if len(src)-i >= len(code) && strings.EqualFold(src[i:i+len(code)], code) {
					i += len(code)
					toks = append(toks, Token{Type: tkError, Text: code, Pos: start, End: i})
					found = true
					break
				}
			}
			if !found {
				// The # of A1#: the cells that A1 spills in.
				if n := len(toks); n > 0 && toks[n-1].End == i && (toks[n-1].Type == tkRef || toks[n-1].Type == tkRParen || toks[n-1].Type == tkName || toks[n-1].Type == tkError) {
					i++
					toks = append(toks, Token{Type: tkOp, Text: "#", Pos: start, End: i})
					continue
				}
				return nil, &SyntaxError{start, "unknown error code"}
			}
		case c == '\'':
			// A quoted sheet name: 'My Sheet'!A1.
			i++
			var b strings.Builder
			for {
				if i >= len(src) {
					return nil, &SyntaxError{start, "unterminated sheet name"}
				}
				if src[i] == '\'' {
					if i+1 < len(src) && src[i+1] == '\'' {
						b.WriteByte('\'')
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteByte(src[i])
				i++
			}
			if i >= len(src) || src[i] != '!' {
				return nil, &SyntaxError{start, "expected ! after sheet name"}
			}
			i++
			ref, n := lexRef(src[i:])
			if ref == nil {
				return nil, &SyntaxError{i, "expected a reference"}
			}
			ref.Sheet = b.String()
			if first, last, ok := strings.Cut(ref.Sheet, ":"); ok && first != "" && last != "" && !strings.ContainsAny(ref.Sheet, `[]\/`) {
				ref.Sheet, ref.Last = first, last
			}
			i += n
			toks = append(toks, Token{Type: tkRef, Text: src[start:i], Pos: start, End: i, Ref: ref})
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			// A row range (1:3) or a number.
			if ref, n := lexRef(src[i:]); ref != nil && ref.Rows {
				i += n
				toks = append(toks, Token{Type: tkRef, Text: src[start:i], Pos: start, End: i, Ref: ref})
				continue
			}
			for i < len(src) && (src[i] >= '0' && src[i] <= '9' || src[i] == '.') {
				i++
			}
			if i < len(src) && (src[i] == 'e' || src[i] == 'E') {
				j := i + 1
				if j < len(src) && (src[j] == '+' || src[j] == '-') {
					j++
				}
				if j < len(src) && src[j] >= '0' && src[j] <= '9' {
					for j < len(src) && src[j] >= '0' && src[j] <= '9' {
						j++
					}
					i = j
				}
			}
			toks = append(toks, Token{Type: tkNumber, Text: src[start:i], Pos: start, End: i})
		case c == '$':
			ref, n := lexRef(src[i:])
			if ref == nil {
				return nil, &SyntaxError{start, "bad reference"}
			}
			i += n
			toks = append(toks, Token{Type: tkRef, Text: src[start:i], Pos: start, End: i, Ref: ref})
		case c == '[':
			// [@Price]: a column of the table the formula is in.
			ref, n := lexTable(src[i:])
			if ref == nil {
				return nil, &SyntaxError{start, "unexpected ["}
			}
			i += n
			toks = append(toks, Token{Type: tkTable, Text: src[start:i], Pos: start, End: i, Table: ref})
		case c == '(':
			i++
			toks = append(toks, Token{Type: tkLParen, Text: "(", Pos: start, End: i})
		case c == ')':
			i++
			toks = append(toks, Token{Type: tkRParen, Text: ")", Pos: start, End: i})
		case c == '{':
			i++
			toks = append(toks, Token{Type: tkLBrace, Text: "{", Pos: start, End: i})
		case c == '}':
			i++
			toks = append(toks, Token{Type: tkRBrace, Text: "}", Pos: start, End: i})
		case c == ',':
			i++
			toks = append(toks, Token{Type: tkComma, Text: ",", Pos: start, End: i})
		case c == ';':
			i++
			toks = append(toks, Token{Type: tkSemicolon, Text: ";", Pos: start, End: i})
		case strings.ContainsRune("+-*/^&%@", rune(c)):
			i++
			toks = append(toks, Token{Type: tkOp, Text: string(c), Pos: start, End: i})
		case c == '=':
			i++
			toks = append(toks, Token{Type: tkOp, Text: "=", Pos: start, End: i})
		case c == '<':
			i++
			if i < len(src) && (src[i] == '=' || src[i] == '>') {
				i++
			}
			toks = append(toks, Token{Type: tkOp, Text: src[start:i], Pos: start, End: i})
		case c == '>':
			i++
			if i < len(src) && src[i] == '=' {
				i++
			}
			toks = append(toks, Token{Type: tkOp, Text: src[start:i], Pos: start, End: i})
		case c == ':':
			i++
			toks = append(toks, Token{Type: tkOp, Text: ":", Pos: start, End: i})
		default:
			r, _ := utf8.DecodeRuneInString(src[i:])
			if !isNameStart(r) {
				return nil, &SyntaxError{start, fmt.Sprintf("unexpected %q", r)}
			}
			// A word: a reference (A1, A:A), a sheet (Sheet1!A1), TRUE or
			// FALSE, or a name.
			j := i
			for j < len(src) {
				r, n := utf8.DecodeRuneInString(src[j:])
				if !isNameChar(r) {
					break
				}
				j += n
			}
			word := src[i:j]
			if j < len(src) && src[j] == '[' {
				ref, n := lexTable(src[j:])
				if ref == nil {
					return nil, &SyntaxError{j, "bad table reference"}
				}
				ref.Table = word
				i = j + n
				toks = append(toks, Token{Type: tkTable, Text: src[start:i], Pos: start, End: i, Table: ref})
				continue
			}
			// Jan:Dec!A1: the same cells of several sheets.
			if j < len(src) && src[j] == ':' {
				k := j + 1
				for k < len(src) {
					r, n := utf8.DecodeRuneInString(src[k:])
					if !isNameChar(r) {
						break
					}
					k += n
				}
				if _, cell := sheet.ParseAddr(word); !cell && k > j+1 && k < len(src) && src[k] == '!' {
					if ref, n := lexRef(src[k+1:]); ref != nil {
						ref.Sheet, ref.Last = word, src[j+1:k]
						i = k + 1 + n
						toks = append(toks, Token{Type: tkRef, Text: src[start:i], Pos: start, End: i, Ref: ref})
						continue
					}
				}
			}
			if j < len(src) && src[j] == '!' {
				ref, n := lexRef(src[j+1:])
				if ref == nil {
					return nil, &SyntaxError{j + 1, "expected a reference"}
				}
				ref.Sheet = word
				i = j + 1 + n
				toks = append(toks, Token{Type: tkRef, Text: src[start:i], Pos: start, End: i, Ref: ref})
				continue
			}
			// Function names come before "(": LOG10( is a function, not a cell.
			k := j
			for k < len(src) && src[k] == ' ' {
				k++
			}
			isCall := k < len(src) && src[k] == '('
			if !isCall {
				if ref, n := lexRef(src[i:]); ref != nil && n >= len(word) {
					i += n
					toks = append(toks, Token{Type: tkRef, Text: src[start:i], Pos: start, End: i, Ref: ref})
					continue
				}
				if strings.EqualFold(word, "TRUE") || strings.EqualFold(word, "FALSE") {
					i = j
					toks = append(toks, Token{Type: tkBool, Text: strings.ToUpper(word), Pos: start, End: i})
					continue
				}
			}
			i = j
			toks = append(toks, Token{Type: tkName, Text: word, Pos: start, End: i})
		}
	}
	return toks, nil
}

// lexRef reads a reference at the start of s: A1, $A$1, A1:B2, A:B, 1:2,
// and #REF!. It returns nil when there is none.
func lexRef(s string) (*RefToken, int) {
	if strings.HasPrefix(strings.ToUpper(s), sheet.ErrRef) {
		return &RefToken{Invalid: true, Single: true}, len(sheet.ErrRef)
	}
	type part struct {
		row, col       int
		absRow, absCol bool
		hasRow, hasCol bool
	}
	read := func(s string) (part, int) {
		var p part
		i := 0
		if i < len(s) && s[i] == '$' {
			p.absCol = true
			i++
		}
		j := i
		for j < len(s) && j-i < 3 && (s[j]|0x20 >= 'a' && s[j]|0x20 <= 'z') {
			j++
		}
		if j > i {
			if c := sheet.ColIndex(s[i:j]); c >= 0 {
				p.col, p.hasCol = c, true
				i = j
			} else {
				return part{}, 0
			}
		} else if p.absCol {
			// "$1" is an absolute row.
			p.absCol = false
			p.absRow = true
		}
		if p.hasCol && i < len(s) && s[i] == '$' {
			p.absRow = true
			i++
		}
		j = i
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > i {
			n := 0
			for _, d := range s[i:j] {
				n = n*10 + int(d-'0')
				if n > sheet.MaxRows {
					return part{}, 0
				}
			}
			if n == 0 {
				return part{}, 0
			}
			p.row, p.hasRow = n-1, true
			i = j
		} else if p.absRow && !p.hasCol {
			return part{}, 0
		}
		if !p.hasRow && !p.hasCol {
			return part{}, 0
		}
		if p.hasCol && !p.hasRow && p.absRow {
			return part{}, 0 // "A$" is not a reference
		}
		return p, i
	}
	ends := func(s string, i int) bool {
		if i >= len(s) {
			return true
		}
		r, _ := utf8.DecodeRuneInString(s[i:])
		return !isNameChar(r) && r != '(' && r != '!' && r != '$'
	}
	a, n := read(s)
	if n == 0 {
		return nil, 0
	}
	ref := &RefToken{From: sheet.Addr{Row: a.row, Col: a.col}, AbsFrom: [2]bool{a.absRow, a.absCol}}
	if n < len(s) && s[n] == ':' {
		if b, m := read(s[n+1:]); m > 0 && ends(s, n+1+m) {
			switch {
			case a.hasCol && a.hasRow && b.hasCol && b.hasRow:
			case a.hasCol && !a.hasRow && b.hasCol && !b.hasRow:
				ref.Cols = true
			case !a.hasCol && a.hasRow && !b.hasCol && b.hasRow:
				ref.Rows = true
			default:
				return nil, 0
			}
			ref.To = sheet.Addr{Row: b.row, Col: b.col}
			ref.AbsTo = [2]bool{b.absRow, b.absCol}
			if ref.Cols {
				ref.From.Row, ref.To.Row = 0, sheet.MaxRows-1
			}
			if ref.Rows {
				ref.From.Col, ref.To.Col = 0, sheet.MaxCols-1
			}
			norm(ref)
			return ref, n + 1 + m
		}
	}
	if !a.hasCol || !a.hasRow || !ends(s, n) {
		return nil, 0
	}
	ref.To, ref.AbsTo, ref.Single = ref.From, ref.AbsFrom, true
	return ref, n
}

// norm puts From top left and To bottom right, swapping the $ flags along.
func norm(r *RefToken) {
	if r.From.Row > r.To.Row {
		r.From.Row, r.To.Row = r.To.Row, r.From.Row
		r.AbsFrom[0], r.AbsTo[0] = r.AbsTo[0], r.AbsFrom[0]
	}
	if r.From.Col > r.To.Col {
		r.From.Col, r.To.Col = r.To.Col, r.From.Col
		r.AbsFrom[1], r.AbsTo[1] = r.AbsTo[1], r.AbsFrom[1]
	}
}
