package csvio

import (
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// WriteOptions tune Write.
type WriteOptions struct {
	// Delimiter separates the fields; 0 is a comma.
	Delimiter rune
	// BOM starts the file with the UTF-8 byte order mark, which Excel
	// needs to read UTF-8 rather than the ANSI code page.
	BOM bool
	// LineEnding ends every line, the last one too; "" is "\r\n" as Excel
	// writes.
	LineEnding string
	// Format turns a cell into the text of its field; nil writes
	// Value.String(): numbers in the General format, TRUE and FALSE, error
	// codes and text as it is. Formulas are written as their value, never
	// as the formula. The app passes a Format that applies number formats
	// (as Excel's "save as shown" CSV does).
	Format func(sheet.Cell) string
}

// Write writes the used range of a sheet (from A1 to the last row and
// column with a value or formula) as CSV in UTF-8.
//
// Every row has the same number of fields, the width of the used range,
// with empty fields for empty cells, and empty rows in the range are
// written as a line of delimiters. Excel and LibreOffice both write CSV
// that way (Excel 97 famously stopped padding after the first 16 rows;
// current Excel pads every row). A field is quoted when it contains the
// delimiter, a double quote, CR or LF, or starts or ends with a space or
// tab (which readers would otherwise trim); quotes inside are doubled. A
// first field that starts with "sep=" or U+FEFF is quoted, so that it is
// not read back as Excel's delimiter line or a byte order mark.
func Write(s *sheet.Sheet, opts WriteOptions) []byte {
	delim := string(opts.Delimiter)
	if opts.Delimiter == 0 {
		delim = ","
	}
	eol := opts.LineEnding
	if eol == "" {
		eol = "\r\n"
	}
	var b strings.Builder
	if opts.BOM {
		b.WriteString("\uFEFF")
	}
	rows, cols := s.Used()
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			if c > 0 {
				b.WriteString(delim)
			}
			cell := s.Shown(sheet.Addr{Row: r, Col: c})
			if cell == nil {
				continue
			}
			var text string
			if opts.Format != nil {
				text = opts.Format(*cell)
			} else {
				text = cell.Value.String()
			}
			// NUL characters, which spreadsheets do not keep in cells and
			// which would make the file look like UTF-16, are dropped.
			text = strings.ReplaceAll(text, "\x00", "")
			if needsQuotes(text, delim) || r == 0 && c == 0 && firstFieldQuoted(text) {
				b.WriteByte('"')
				b.WriteString(strings.ReplaceAll(text, `"`, `""`))
				b.WriteByte('"')
			} else {
				b.WriteString(text)
			}
		}
		b.WriteString(eol)
	}
	return []byte(b.String())
}

// firstFieldQuoted tells whether the first field of a file must be
// quoted so that it is not read as Excel's "sep=" line or as a byte order
// mark.
func firstFieldQuoted(text string) bool {
	return len(text) >= 4 && strings.EqualFold(text[:4], "sep=") || strings.HasPrefix(text, "\uFEFF")
}

// needsQuotes tells whether a field must be quoted.
func needsQuotes(text, delim string) bool {
	if text == "" {
		return false
	}
	if strings.Contains(text, delim) || strings.ContainsAny(text, "\"\r\n") {
		return true
	}
	first, last := text[0], text[len(text)-1]
	return first == ' ' || first == '\t' || last == ' ' || last == '\t'
}
