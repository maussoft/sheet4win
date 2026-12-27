// Package book reads and writes workbooks in the file formats sheet4win
// knows: Excel (.xlsx), CSV and TSV. It picks the format from the name
// and the content, recalculates formulas after reading, and writes CSV
// the way Excel does (values as shown).
package book

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/maussoft/sheet4win/internal/csvio"
	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

// Format is a file format.
type Format string

const (
	XLSX    Format = "xlsx"
	CSV     Format = "csv"
	TSV     Format = "tsv"
	Numbers Format = "numbers"
)

// Writable tells whether a format can be saved.
func (f Format) Writable() bool { return f == XLSX || f == CSV || f == TSV }

// Ext is the file extension of a format, without the dot.
func (f Format) Ext() string { return string(f) }

// FormatOf tells the format of a file from its content when that is
// clear (a zip package is xlsx or Numbers) and otherwise from its name.
// Data may be nil.
func FormatOf(path string, data []byte) Format {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		if ext == "numbers" || bytes.Contains(data[:min(len(data), 4096)], []byte("Index/")) {
			return Numbers
		}
		return XLSX
	}
	switch ext {
	case "xlsx", "xlsm", "xltx", "xltm":
		return XLSX
	case "tsv", "tab":
		return TSV
	case "numbers":
		return Numbers
	}
	return CSV
}

// Doc is a workbook read from a file, with what is needed to save it in
// the same form.
type Doc struct {
	WB     *sheet.Workbook
	Format Format
	CSV    csvio.Info // for CSV and TSV
}

// ErrNumbers is returned for Apple Numbers files, which are not read yet.
var ErrNumbers = errors.New("Apple Numbers files cannot be opened yet; export them from Numbers as Excel or CSV")

// Read reads a file. CSV fields are read as if typed: numbers, dates,
// percentages and currency become numbers with a format, except what would
// lose information (leading zeros, long digit strings, formulas).
// Formulas are recalculated.
func Read(path string, data []byte) (*Doc, error) {
	d := &Doc{Format: FormatOf(path, data)}
	switch d.Format {
	case XLSX:
		wb, err := xlsx.Read(data)
		if err != nil {
			return nil, err
		}
		d.WB = wb
	case CSV, TSV:
		wb := sheet.New()
		opts := csvio.Options{Workbook: wb}
		if d.Format == TSV {
			opts.Delimiter = '\t'
		}
		opts.Parse = func(field string) (sheet.Value, string) { return numfmt.ParseField(field, false) }
		s, info, err := csvio.Read(data, opts)
		if err != nil && !errors.Is(err, csvio.ErrTruncated) {
			return nil, err
		}
		s.Name = SheetNameFor(path)
		wb.Sheets[0] = s
		d.WB, d.CSV = wb, info
		if err != nil {
			Recalc(wb)
			return d, err // truncated: the part read, and the warning
		}
	case Numbers:
		return nil, ErrNumbers
	default:
		return nil, fmt.Errorf("unknown format %q", d.Format)
	}
	if len(d.WB.Sheets) == 0 {
		d.WB.Sheets = append(d.WB.Sheets, sheet.NewSheet("Sheet1"))
	}
	Recalc(d.WB)
	return d, nil
}

// SheetNameFor is the sheet name of a CSV file: its name without the
// extension, made valid (as Excel does).
func SheetNameFor(path string) string {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	return xlsx.SheetName(name, "Sheet1")
}

// Recalc recalculates the formulas of a workbook. A function that is not
// supported gives #NAME?; then the value stored in the file is kept, so
// that opening and saving a workbook does not lose what Excel computed.
func Recalc(wb *sheet.Workbook) *formula.Engine {
	e := formula.NewEngine(wb)
	e.KeepStored = true
	e.Recalc()
	return e
}

// Write saves a workbook. CSV and TSV hold one sheet, the one at index
// active; they are written with the values as shown, in the encoding
// conventions of info (zero: UTF-8 with a BOM and CRLF, as Excel writes).
func Write(wb *sheet.Workbook, f Format, active int, info csvio.Info) ([]byte, error) {
	switch f {
	case XLSX:
		return xlsx.Write(wb)
	case CSV, TSV:
		if active < 0 || active >= len(wb.Sheets) {
			active = 0
		}
		opts := csvio.WriteOptions{Delimiter: info.Delimiter, LineEnding: info.LineEnding}
		if f == TSV {
			opts.Delimiter = '\t'
		} else if opts.Delimiter == 0 || opts.Delimiter == '\t' {
			opts.Delimiter = ','
		}
		opts.BOM = info.Encoding == "" || info.Encoding == "UTF8BOM"
		opts.Format = func(c sheet.Cell) string { return Shown(wb, c) }
		return csvio.Write(wb.Sheets[active], opts), nil
	}
	return nil, fmt.Errorf("%s files cannot be saved", f)
}

// Shown is the text of a cell as its number format shows it, without the
// padding (_x) and fill (*x) that only matter on screen.
func Shown(wb *sheet.Workbook, c sheet.Cell) string {
	if c.Value.Kind == sheet.Number {
		st := wb.Style(c.Style)
		if st.NumFmt == "" {
			return sheet.FormatGeneral(c.Value.Num)
		}
		return strings.TrimSpace(numfmt.Format(c.Value, st.NumFmt, wb.Date1904).Text)
	}
	return c.Value.String()
}

// Lossy lists what saving in a format loses, for a warning; nil when
// nothing is lost.
func Lossy(wb *sheet.Workbook, f Format) []string {
	if f == XLSX {
		return wb.Keep.Lost
	}
	var out []string
	if len(wb.Sheets) > 1 {
		out = append(out, "only the current sheet is saved")
	}
	formulas, styled := false, false
	for _, s := range wb.Sheets {
		s.Each(func(_ sheet.Addr, c *sheet.Cell) {
			if c.Formula != "" {
				formulas = true
			}
			if st := wb.Style(c.Style); st != (sheet.Style{}) && st != (sheet.Style{NumFmt: st.NumFmt}) {
				styled = true
			}
		})
		if len(s.Merges) > 0 {
			styled = true
		}
	}
	if formulas {
		out = append(out, "formulas are saved as their values")
	}
	if styled {
		out = append(out, "fonts, colors, borders and merged cells are lost")
	}
	return out
}
