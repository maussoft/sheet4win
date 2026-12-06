// Package csvio reads and writes CSV and TSV files (comma, semicolon, tab
// or pipe separated values) as they come from Excel, Numbers, LibreOffice
// and Google Sheets. It follows RFC 4180 and is lenient where real files
// are not: see Read for the details. It has no user interface; the app
// decides how fields become values through the Parse and Format hooks.
package csvio

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// Options tune Read.
type Options struct {
	// Delimiter separates the fields; 0 detects it from the first records
	// among comma, semicolon, tab and pipe. A "sep=" first line always
	// wins over detection.
	Delimiter rune
	// Parse turns a field into a value and a number format; nil is
	// DefaultParse. It is called for every non-empty field, with the field
	// as it is in the file (quotes removed, spaces kept). A returned value
	// of kind Empty leaves the cell out.
	Parse func(field string) (sheet.Value, string)
	// Workbook, when not nil, receives the number formats that Parse
	// returns: a cell with a format gets the style of Workbook.StyleID with
	// that NumFmt. With a nil Workbook the formats are dropped.
	Workbook *sheet.Workbook
}

// Info describes a file that Read has read, so that saving it can keep its
// conventions.
type Info struct {
	// Delimiter is the one used, given, detected or from a "sep=" line.
	Delimiter rune
	// Encoding is UTF8, UTF8BOM, UTF16LE, UTF16BE or Windows1252.
	Encoding string
	// LineEnding is the first line break outside quotes: "\r\n", "\n" or
	// (old Mac files) "\r"; "\r\n" when there is none.
	LineEnding string
	// SepLine tells whether the file started with a "sep=" line (an Excel
	// convention), which Read removed.
	SepLine bool
	// Rows and Cols are the number of records and the largest number of
	// fields of a record.
	Rows, Cols int
}

// ErrTruncated is returned, with the part that fits, when a file has more
// rows or columns than a sheet can hold.
var ErrTruncated = errors.New("csvio: the file has more rows or columns than a sheet holds; the rest was left out")

// Delimiters are the candidates of detection, in order of preference when
// they score the same: a semicolon that splits every line as well as the
// comma does is the delimiter of a European file whose numbers have
// decimal commas ("1,5;2,5").
var Delimiters = []rune{'\t', ';', '|', ','}

// detectRecords is the number of records delimiter detection looks at.
const detectRecords = 50

// Read reads a CSV or TSV file into a sheet named "Sheet1".
//
// The encoding comes from a byte order mark (UTF-8, UTF-16 LE or BE), else
// UTF-16 is recognised by its zero bytes, else valid UTF-8 is UTF-8 and
// anything else is Windows-1252. A first line "sep=;" (any delimiter, as
// Excel writes and reads it) sets the delimiter and is removed.
//
// Fields follow RFC 4180: a field that starts with a double quote runs to
// the next lone quote and may contain delimiters, doubled quotes and line
// breaks (CRLF and CR become LF, the line break of cells).
// Real files bend the rules, and Read takes them as Excel does: quotes in
// the middle of an unquoted field are kept literally, and text after the
// closing quote of a quoted field is appended to it. An opening quote
// that is never closed is kept as a character, as LibreOffice does, so
// that one stray quote does not swallow the rest of the file. A delimiter at the end of a line makes an empty last field,
// rows may have different numbers of fields, blank lines are empty rows,
// and the last line may lack its line break.
//
// NUL characters are dropped. Empty fields make no cells. Every other
// field goes through opts.Parse.
func Read(data []byte, opts Options) (*sheet.Sheet, Info, error) {
	text, enc := decode(data)
	// NUL characters are padding or damage, never cell content.
	text = strings.ReplaceAll(text, "\x00", "")
	// A second byte order mark, as in files glued together.
	for strings.HasPrefix(text, "\uFEFF") {
		text = text[len("\uFEFF"):]
	}
	info := Info{Encoding: enc}

	delim := opts.Delimiter
	if d, rest, ok := sepLine(text); ok {
		delim, text, info.SepLine = d, rest, true
	}
	if delim == 0 {
		delim = Detect(text)
		if delim == 0 {
			delim = ','
			if enc == UTF16LE || enc == UTF16BE {
				// Excel's "Unicode Text" is UTF-16 and tab separated.
				delim = '\t'
			}
		}
	}
	info.Delimiter = delim

	parse := opts.Parse
	if parse == nil {
		parse = DefaultParse
	}
	s := sheet.NewSheet("Sheet1")
	p := newParser(text, delim)
	var err error
	for row := 0; ; row++ {
		fields, end, ok := p.record()
		if !ok {
			break
		}
		if info.LineEnding == "" && end != "" {
			info.LineEnding = end
		}
		info.Rows = row + 1
		info.Cols = max(info.Cols, len(fields))
		if row >= sheet.MaxRows {
			err = ErrTruncated
			continue
		}
		for col, f := range fields {
			if f == "" {
				continue
			}
			if col >= sheet.MaxCols {
				err = ErrTruncated
				break
			}
			v, format := parse(f)
			if v.Kind == sheet.Empty {
				continue
			}
			c := &sheet.Cell{Value: v}
			if format != "" && opts.Workbook != nil {
				c.Style = opts.Workbook.StyleID(sheet.Style{NumFmt: format})
			}
			s.Set(sheet.Addr{Row: row, Col: col}, c)
		}
	}
	if info.LineEnding == "" {
		info.LineEnding = "\r\n"
	}
	return s, info, err
}

// sepLine recognises Excel's "sep=X" first line (in any case) and returns
// the delimiter and the text after the line. A quoted "sep=;" is a field
// like any other: that is how Write protects such text.
func sepLine(text string) (rune, string, bool) {
	if len(text) < 5 || !strings.EqualFold(text[:4], "sep=") {
		return 0, text, false
	}
	d, n := utf8.DecodeRuneInString(text[4:])
	if d == '\r' || d == '\n' || d == '"' {
		return 0, text, false
	}
	rest := text[4+n:]
	switch {
	case rest == "":
	case strings.HasPrefix(rest, "\r\n"):
		rest = rest[2:]
	case rest[0] == '\n' || rest[0] == '\r':
		rest = rest[1:]
	default:
		return 0, text, false
	}
	return d, rest, true
}

// Detect guesses the delimiter of CSV text among Delimiters, or returns 0
// when no candidate splits the records. For every candidate it splits the
// first records (respecting quotes, so a quoted "1,5" does not count for
// the comma) and counts the non-blank records that have the most common
// number of fields, which must be more than one. The highest count wins,
// then the order of Delimiters.
func Detect(text string) rune {
	best, bestScore := rune(0), 0
	for _, d := range Delimiters {
		p := newParser(text, d)
		counts := map[int]int{}
		for i := 0; i < detectRecords; i++ {
			fields, _, ok := p.record()
			if !ok {
				break
			}
			if len(fields) == 1 && fields[0] == "" {
				continue
			}
			counts[len(fields)]++
		}
		mode, freq := 0, 0
		for n, c := range counts {
			if c > freq || c == freq && n > mode {
				mode, freq = n, c
			}
		}
		if mode <= 1 {
			continue
		}
		if freq > bestScore {
			best, bestScore = d, freq
		}
	}
	return best
}

// lineBreaks makes CRLF and CR in quoted fields LF.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// parser splits text into records.
type parser struct {
	s     string
	pos   int
	delim string
}

func newParser(s string, delim rune) *parser {
	return &parser{s: s, delim: string(delim)}
}

// record reads the next record and the line break after it ("" at the end
// of the text); ok is false when there are no more records.
func (p *parser) record() (fields []string, end string, ok bool) {
	if p.pos >= len(p.s) {
		return nil, "", false
	}
	for {
		f, sep := p.field()
		fields = append(fields, f)
		if sep != p.delim {
			return fields, sep, true
		}
	}
}

// field reads one field and what ended it: the delimiter, a line break or
// "" at the end of the text.
func (p *parser) field() (string, string) {
	var b strings.Builder
	if p.pos < len(p.s) && p.s[p.pos] == '"' {
		start := p.pos
		p.pos++
		closed := false
		for !closed {
			i := strings.IndexByte(p.s[p.pos:], '"')
			if i < 0 {
				break
			}
			b.WriteString(p.s[p.pos : p.pos+i])
			p.pos += i + 1
			if p.pos < len(p.s) && p.s[p.pos] == '"' {
				b.WriteByte('"')
				p.pos++
				continue
			}
			closed = true
		}
		if closed {
			// Line breaks in cells are LF.
			if quoted := b.String(); strings.Contains(quoted, "\r") {
				b.Reset()
				b.WriteString(lineBreaks.Replace(quoted))
			}
			// Text after the closing quote is kept, as Excel does.
		} else {
			// A quote that is never closed is an ordinary character, as
			// in LibreOffice: the field ends at the next delimiter or
			// line break rather than swallowing the rest of the file.
			b.Reset()
			p.pos = start
		}
	}
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		switch {
		case c == '\r':
			if p.pos+1 < len(p.s) && p.s[p.pos+1] == '\n' {
				p.pos += 2
				return b.String(), "\r\n"
			}
			p.pos++
			return b.String(), "\r"
		case c == '\n':
			p.pos++
			return b.String(), "\n"
		case c == p.delim[0] && strings.HasPrefix(p.s[p.pos:], p.delim):
			p.pos += len(p.delim)
			return b.String(), p.delim
		}
		b.WriteByte(c)
		p.pos++
	}
	return b.String(), ""
}

// DefaultParse is the Parse of Read when Options.Parse is nil: a field
// that sheet.ParseNumber reads becomes a number, unless the number would
// lose what the text says (KeepsText); everything else stays text,
// including formulas such as "=SUM(A1:A3)" (opening a CSV file must not
// run formulas from it). It returns no number formats.
func DefaultParse(field string) (sheet.Value, string) {
	if !KeepsText(field) {
		if f, ok := sheet.ParseNumber(field); ok {
			return sheet.Num(f), ""
		}
	}
	return sheet.Str(field), ""
}

// KeepsText tells whether a numeric looking field must stay text because
// a number would not show it back as it is written: leading zeros ("007",
// "00.5"), a leading plus sign ("+31612345678") and more than 15
// significant digits (credit card numbers, long IDs), which Excel would
// round. Trailing zeros of decimals ("1.50") and exponents are fine.
func KeepsText(field string) bool {
	s := strings.TrimSpace(field)
	if strings.HasPrefix(s, "+") {
		return true
	}
	s = strings.TrimPrefix(s, "-")
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		s = s[:i]
	}
	intPart, frac, _ := strings.Cut(s, ".")
	if len(intPart) > 1 && intPart[0] == '0' {
		return true
	}
	digits := strings.TrimLeft(intPart+strings.TrimRight(frac, "0"), "0")
	return len(digits) > 15
}
