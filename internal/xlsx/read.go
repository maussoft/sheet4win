// Package xlsx reads and writes Excel workbooks in the Office Open XML
// format (.xlsx), transitional and strict. It maps them to the model of
// package sheet: values, formulas with their cached results, styles,
// column widths, row heights, hidden rows and columns, merged cells,
// frozen panes, defined names and tables. Charts, pictures, comments,
// conditional formats, data validation, links and page setup are kept as they
// are in the file (keep.go). Pivot tables and macros are not.
package xlsx

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// Column widths in files are in characters of the maximum digit width of
// the default font, padding included; the model has points. Read and
// Write convert as Excel does at 96 dpi for its default font, Calibri 11,
// whose digits are 7 pixels wide:
//
//	pixels = trunc(((256*width + trunc(128/7)) / 256) * 7)
//	points = pixels * 0.75
//
// so Excel's default width 8.43 (9.140625 in the file) is 64 pixels, 48
// points. PointsToWidth inverts it: it rounds the points to whole pixels
// and computes the width as Excel does (64 pixels is 8.43 characters, so
// 9.140625 with the padding), falling back to pixels/7 rounded to 1/256
// where that would not give the same pixels back. Widths round-trip to
// within 0.375 points.
const maxDigitWidth = 7

// WidthToPoints converts a column width of a file to points.
func WidthToPoints(width float64) float64 {
	if width <= 0 || math.IsNaN(width) {
		return 0
	}
	px := math.Trunc((256*width + math.Trunc(128.0/maxDigitWidth)) / 256 * maxDigitWidth)
	return px * 0.75
}

// PointsToWidth converts points to a column width for a file; the widest
// column of Excel is 255 characters.
func PointsToWidth(points float64) float64 {
	if points <= 0 || math.IsNaN(points) {
		return 0
	}
	px := math.Round(points / 0.75)
	// As Excel does: the characters to two decimals, then the padding of
	// 5 pixels added and the result truncated to 1/256.
	chars := math.Round((px-5)/maxDigitWidth*100) / 100
	w := math.Trunc((chars*maxDigitWidth+5)/maxDigitWidth*256) / 256
	if WidthToPoints(w) != px*0.75 {
		w = math.Round(px/maxDigitWidth*256) / 256
	}
	return math.Min(w, 255)
}

// Read reads an .xlsx (or .xlsm, .xltx) workbook. Bad input gives an
// error, never a panic; parts that are missing or that it does not know
// are skipped.
func Read(data []byte) (wb *sheet.Workbook, err error) {
	defer func() {
		if r := recover(); r != nil {
			wb, err = nil, fmt.Errorf("xlsx: unreadable workbook: %v", r)
		}
	}()
	p, err := openPackage(data)
	if err != nil {
		return nil, fmt.Errorf("xlsx: not an Excel workbook: %w", err)
	}
	r := &reader{p: p, wb: sheet.NewEmpty()}
	if err := r.read(); err != nil {
		return nil, fmt.Errorf("xlsx: %w", err)
	}
	return r.wb, nil
}

type reader struct {
	p      *pkg
	wb     *sheet.Workbook
	sst    []string
	xfs    []int // model style of every cellXfs entry
	colors colorCtx
	types  map[string]string // content types, see contentType
	kept   int               // bytes of the kept parts
}

// workbookPart finds the main part: by the package relationship, else by
// the content types, else at its usual place.
func (r *reader) workbookPart() string {
	rels, _ := r.p.rels("")
	for _, rl := range rels {
		if relType(rl.typ, "officeDocument") {
			if _, ok := r.p.files[strings.ToLower(rl.target)]; ok {
				return rl.target
			}
		}
	}
	if ct, _ := r.p.xml("[Content_Types].xml"); ct != nil {
		for _, o := range ct.all("Override") {
			t := o.attr("ContentType")
			if strings.Contains(t, "spreadsheetml.sheet.main") || strings.Contains(t, "spreadsheetml.template.main") ||
				strings.Contains(t, "ms-excel.sheet.macroEnabled.main") || strings.Contains(t, "ms-excel.template.macroEnabled.main") {
				name := strings.TrimPrefix(o.attr("PartName"), "/")
				if _, ok := r.p.files[strings.ToLower(name)]; ok {
					return name
				}
			}
		}
	}
	return "xl/workbook.xml"
}

func (r *reader) read() error {
	part := r.workbookPart()
	root, err := r.p.xml(part)
	if err != nil {
		return err
	}
	if root == nil || root.name != "workbook" {
		return errors.New("not an Excel workbook: no workbook part")
	}
	if pr := root.child("workbookPr"); pr != nil {
		r.wb.Date1904 = isTrue(pr.attr("date1904"), false)
	}
	rels, err := r.p.rels(part)
	if err != nil {
		return err
	}
	byID := map[string]rel{}
	for _, rl := range rels {
		byID[rl.id] = rl
	}
	var stylesPart, sstPart, themePart string
	for _, rl := range rels {
		switch {
		case relType(rl.typ, "styles"):
			stylesPart = rl.target
		case relType(rl.typ, "sharedStrings"):
			sstPart = rl.target
		case relType(rl.typ, "theme"):
			themePart = rl.target
		}
	}
	dir := part[:strings.LastIndex(part, "/")+1]
	if stylesPart == "" {
		stylesPart = dir + "styles.xml"
	}
	if sstPart == "" {
		sstPart = dir + "sharedStrings.xml"
	}
	r.colors.theme = OfficeTheme
	if themePart != "" {
		if th, err := r.p.xml(themePart); err == nil && th != nil {
			r.colors.theme = readTheme(th)
		}
	}
	// Broken styles lose the formatting, not the data.
	styles, _ := r.p.xml(stylesPart)
	r.xfs = readStyles(styles, r.wb, &r.colors)
	r.readBookKeep(stylesPart, themePart)
	for _, rl := range rels {
		switch {
		case relType(rl.typ, "vbaProject"):
			r.lost("macros are lost")
		case relType(rl.typ, "externalLink"):
			r.lost("formulas that refer to other workbooks lose their links")
		case relType(rl.typ, "chartsheet"):
			r.lost("chart sheets are lost")
		}
	}
	if err := r.readSharedStrings(sstPart); err != nil {
		return err
	}

	sheetNames := []string{}
	for i, sh := range root.child("sheets").all("sheet") {
		name := sh.attr("name")
		if name == "" {
			name = "Sheet" + strconv.Itoa(i+1)
		}
		var rid string
		for _, a := range sh.attrs {
			if a.Name.Local == "id" && a.Name.Space != "" {
				rid = a.Value
			}
		}
		rl, ok := byID[rid]
		if ok && !relType(rl.typ, "worksheet") {
			continue // chart sheets, dialog and macro sheets
		}
		s := sheet.NewSheet(name)
		switch sh.attr("state") {
		case "hidden":
			s.State = sheet.Hidden
		case "veryHidden":
			s.State = sheet.VeryHidden
		}
		if ok {
			if err := r.readSheet(rl.target, s); err != nil {
				return fmt.Errorf("sheet %q: %w", name, err)
			}
			r.readTables(rl.target, s)
			r.readKeep(rl.target, s)
		}
		r.wb.Sheets = append(r.wb.Sheets, s)
		sheetNames = append(sheetNames, name)
	}
	if len(r.wb.Sheets) == 0 {
		return errors.New("the workbook has no worksheets")
	}

	for _, dn := range root.child("definedNames").all("definedName") {
		name := dn.attr("name")
		if name == "" {
			continue
		}
		if i, ok := atoi(dn.attr("localSheetId")); ok && dn.has("localSheetId") {
			if i < 0 || i >= len(sheetNames) {
				continue
			}
			name = sheetNames[i] + "!" + name
		}
		r.wb.Names[name] = cleanFormula(dn.text)
	}
	return nil
}

// cleanFormula makes a formula of a file into one of the model: without
// a leading "=" and without the _xlfn. prefixes.
func cleanFormula(f string) string {
	f = strings.TrimSpace(f)
	f = strings.TrimPrefix(f, "=")
	return formula.Operators(formula.StripParams(stripPrefixes(f)))
}

// readSharedStrings streams the shared string table; rich text runs are
// flattened and phonetic runs left out.
func (r *reader) readSharedStrings(part string) error {
	rc, err := r.p.open(part)
	if err != nil {
		return nil // no shared strings
	}
	defer rc.Close()
	d := newDecoder(skipBOM(rc))
	var b strings.Builder
	inSI, inT, rph := false, false, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("shared strings: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				b.Reset()
			case "t":
				inT = inSI
			case "rPh":
				rph++
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				inSI = false
				r.sst = append(r.sst, unescapeX(b.String()))
			case "t":
				inT = false
			case "rPh":
				rph--
			}
		case xml.CharData:
			if inT && rph == 0 {
				b.Write(t)
			}
		}
	}
}

// unescapeX decodes the _xHHHH_ escapes of ST_Xstring: control
// characters, and "_x005F_" for a literal underscore that would otherwise
// start an escape.
func unescapeX(s string) string {
	if !strings.Contains(s, "_x") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+7 <= len(s) && s[i] == '_' && s[i+1] == 'x' && s[i+6] == '_' {
			if v, err := strconv.ParseUint(s[i+2:i+6], 16, 16); err == nil {
				b.WriteRune(rune(v))
				i += 7
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// sharedFormula is the master of a shared formula.
type sharedFormula struct {
	at      sheet.Addr
	formula string
}

// cellState collects one <c> element while streaming.
type cellState struct {
	addr           sheet.Addr
	style          int
	typ            string
	v, f, is       strings.Builder
	hasF, hasV     bool
	fType, fSI     string
	fRef           string // of an array formula
	dynamic        bool   // it spills
	inV, inF, inIs bool
	inT            bool
	rph            int
}

// readSheet streams a worksheet: it never holds more than one cell of the
// XML at a time.
func (r *reader) readSheet(part string, s *sheet.Sheet) error {
	rc, err := r.p.open(part)
	if err != nil {
		return nil // a missing sheet part reads as an empty sheet
	}
	defer rc.Close()
	d := newDecoder(skipBOM(rc))

	defaultRow := sheet.DefaultRowHeight
	defaultCol := sheet.DefaultColWidth
	shared := map[string]sharedFormula{}
	type pending struct {
		at sheet.Addr
		si string
	}
	var waiting []pending

	row, col := -1, -1
	var c *cellState
	inData, inViews, views, inCols := false, false, 0, false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if c != nil {
				switch t.Name.Local {
				case "v":
					c.inV, c.hasV = true, true
				case "f":
					c.inF, c.hasF = true, true
					c.fType, c.fSI, c.fRef = attr(t, "t"), attr(t, "si"), attr(t, "ref")
				case "is":
					c.inIs = true
				case "t":
					c.inT = c.inIs
				case "rPh":
					c.rph++
				}
				continue
			}
			switch t.Name.Local {
			case "sheetData":
				inData = true
			case "sheetViews":
				inViews = true
			case "cols":
				inCols = true
			case "sheetFormatPr":
				if h, err := strconv.ParseFloat(attr(t, "defaultRowHeight"), 64); err == nil && h > 0 {
					defaultRow = h
				}
				if w, err := strconv.ParseFloat(attr(t, "defaultColWidth"), 64); err == nil && w > 0 {
					defaultCol = WidthToPoints(w)
				}
			case "pane":
				if inViews && views == 0 {
					if st := attr(t, "state"); st == "frozen" || st == "frozenSplit" {
						if n, ok := atoi(attr(t, "xSplit")); ok && n > 0 && n < sheet.MaxCols {
							s.FrozenCols = n
						}
						if n, ok := atoi(attr(t, "ySplit")); ok && n > 0 && n < sheet.MaxRows {
							s.FrozenRows = n
						}
					}
				}
			case "col":
				if inCols {
					readCol(t, s, defaultCol)
				}
			case "row":
				if !inData {
					continue
				}
				if n, ok := atoi(attr(t, "r")); ok && n >= 1 {
					row = n - 1
				} else {
					row++
				}
				col = -1
				if row >= sheet.MaxRows {
					continue
				}
				if isTrue(attr(t, "hidden"), false) {
					s.HiddenRows[row] = true
				}
				if h, err := strconv.ParseFloat(attr(t, "ht"), 64); err == nil && h >= 0 && h <= 1000 {
					if isTrue(attr(t, "customHeight"), false) || math.Abs(h-defaultRow) > 0.01 {
						s.RowHeights[row] = h
					}
				}
			case "c":
				if !inData {
					continue
				}
				c = &cellState{typ: attr(t, "t")}
				if a, ok := sheet.ParseAddr(attr(t, "r")); ok {
					if row < 0 {
						row = a.Row
					}
					c.addr = a
				} else {
					c.addr = sheet.Addr{Row: max(row, 0), Col: col + 1}
				}
				col = c.addr.Col
				if i, ok := atoi(attr(t, "s")); ok && i >= 0 && i < len(r.xfs) {
					c.style = r.xfs[i]
				}
				cm := attr(t, "cm")
				c.dynamic = cm != "" && cm != "0"
			case "mergeCell":
				if rg, ok := sheet.ParseRange(attr(t, "ref")); ok && rg.From != rg.To {
					s.Merges = append(s.Merges, rg)
				}
			}
		case xml.EndElement:
			if c != nil {
				switch t.Name.Local {
				case "v":
					c.inV = false
				case "f":
					c.inF = false
				case "is":
					c.inIs = false
				case "t":
					c.inT = false
				case "rPh":
					c.rph--
				case "c":
					if c.addr.Row < sheet.MaxRows && c.addr.Col < sheet.MaxCols {
						if si, ok := r.finishCell(c, s, shared); !ok {
							waiting = append(waiting, pending{c.addr, si})
						}
					}
					c = nil
				}
				continue
			}
			switch t.Name.Local {
			case "sheetData":
				inData = false
			case "sheetViews":
				inViews = false
			case "sheetView":
				if inViews {
					views++
				}
			case "cols":
				inCols = false
			}
		case xml.CharData:
			if c == nil {
				continue
			}
			switch {
			case c.inV:
				c.v.Write(t)
			case c.inF:
				c.f.Write(t)
			case c.inT && c.rph == 0:
				c.is.Write(t)
			}
		}
	}
	defer readSpills(s)
	// Shared formulas whose master came after them.
	for _, w := range waiting {
		m, ok := shared[w.si]
		if !ok {
			continue
		}
		cell := s.Cell(w.at)
		if cell == nil {
			cell = &sheet.Cell{}
		}
		cell.Formula = ShiftFormula(m.formula, w.at.Row-m.at.Row, w.at.Col-m.at.Col)
		s.Set(w.at, cell)
	}
	return nil
}

// attr returns an attribute of a start element by local name.
func attr(t xml.StartElement, local string) string {
	for _, a := range t.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// readCol reads a <col> element: width and hidden for a span of columns.
// A width is kept when it is custom or differs from the default.
func readCol(t xml.StartElement, s *sheet.Sheet, defaultCol float64) {
	lo, ok1 := atoi(attr(t, "min"))
	hi, ok2 := atoi(attr(t, "max"))
	if !ok1 || !ok2 || lo < 1 || hi < lo {
		return
	}
	hi = min(hi, sheet.MaxCols)
	hidden := isTrue(attr(t, "hidden"), false)
	w, err := strconv.ParseFloat(attr(t, "width"), 64)
	pts := 0.0
	if err == nil && w > 0 {
		pts = WidthToPoints(w)
	}
	keep := pts > 0 && (isTrue(attr(t, "customWidth"), false) || math.Abs(pts-defaultCol) > 0.01)
	for c := lo - 1; c < hi; c++ {
		if keep {
			s.ColWidths[c] = pts
		}
		if hidden {
			s.HiddenCols[c] = true
		}
	}
}

// finishCell stores a cell read by readSheet. It returns false, and the
// shared formula index, when the cell belongs to a shared formula whose
// master has not been read yet.
func (r *reader) finishCell(c *cellState, s *sheet.Sheet, shared map[string]sharedFormula) (string, bool) {
	cell := &sheet.Cell{Style: c.style}
	v := c.v.String()
	switch c.typ {
	case "s":
		if i, ok := atoi(v); ok && i >= 0 && i < len(r.sst) {
			cell.Value = sheet.Str(r.sst[i])
		}
	case "str":
		if c.hasV {
			cell.Value = sheet.Str(unescapeX(v))
		}
	case "inlineStr":
		if c.is.Len() > 0 || !c.hasV {
			cell.Value = sheet.Str(unescapeX(c.is.String()))
		} else {
			cell.Value = sheet.Str(unescapeX(v))
		}
	case "b":
		if c.hasV {
			v = strings.TrimSpace(v)
			cell.Value = sheet.Boolean(v == "1" || strings.EqualFold(v, "true"))
		}
	case "e":
		if v = strings.TrimSpace(v); v != "" {
			cell.Value = sheet.Err(v)
		}
	case "d":
		if f, ok := parseISODate(strings.TrimSpace(v), r.wb.Date1904); ok {
			cell.Value = sheet.Num(f)
		} else if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			cell.Value = sheet.Num(f)
		}
	default:
		if v = strings.TrimSpace(v); v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
				cell.Value = sheet.Num(f)
			} else {
				cell.Value = sheet.Str(v)
			}
		}
	}
	waitSI, ok := "", true
	if v := cell.Value; v.Kind == sheet.Number && (v.Num == 0 || v.Num == 1) && r.wb.Style(c.style).NumFmt == boolFormat {
		cell.Value = sheet.Boolean(v.Num == 1)
	}
	if c.hasF {
		text := cleanFormula(c.f.String())
		switch c.fType {
		case "shared":
			if text != "" {
				shared[c.fSI] = sharedFormula{at: c.addr, formula: text}
				cell.Formula = text
			} else if m, found := shared[c.fSI]; found {
				cell.Formula = ShiftFormula(m.formula, c.addr.Row-m.at.Row, c.addr.Col-m.at.Col)
			} else {
				waitSI, ok = c.fSI, false
			}
		case "dataTable":
			// What-if tables: only the values are kept.
		case "array":
			cell.Formula = text
			if rg, ok := sheet.ParseRange(c.fRef); ok && text != "" && rg.From == c.addr {
				cell.Array, cell.Rows, cell.Cols = sheet.Fixed, rg.Rows(), rg.Cols()
				if c.dynamic {
					cell.Array = sheet.Dynamic // readSpills clears the size
				}
			}
		default:
			cell.Formula = text
		}
		if constantFormula(cell.Formula, cell.Value) {
			cell.Formula, cell.Array, cell.Rows, cell.Cols = "", sheet.OneValue, 0, 0
		}
	}
	s.Set(c.addr, cell)
	return waitSI, ok
}

// readSpills makes the stored values of array formulas part of the formula's
// result: the other cells they fill have no content of their own.
func readSpills(s *sheet.Sheet) {
	var areas []sheet.Range
	cells := 0
	for _, a := range s.Addrs() {
		c := s.Cell(a)
		if c == nil || c.Array == sheet.OneValue {
			continue
		}
		p := &sheet.Spill{Rows: c.Rows, Cols: c.Cols}
		if c.Array == sheet.Dynamic {
			c.Rows, c.Cols = 0, 0
		}
		area := p.Area(a)
		if area.From == area.To {
			continue
		}
		if cells += p.Rows * p.Cols; cells > 1<<22 {
			c.Array, c.Rows, c.Cols = sheet.Dynamic, 0, 0
			continue
		}
		free := true
		for _, o := range areas {
			free = free && !area.Overlaps(o)
		}
		if !free {
			continue
		}
		p.V = make([]sheet.Value, p.Rows*p.Cols)
		p.V[0] = c.Value
		for row := area.From.Row; row <= area.To.Row; row++ {
			for col := area.From.Col; col <= area.To.Col; col++ {
				b := sheet.Addr{Row: row, Col: col}
				o := s.Cell(b)
				if b == a || o == nil || o.Formula != "" {
					continue
				}
				p.V[(row-a.Row)*p.Cols+col-a.Col] = o.Value
				s.Set(b, &sheet.Cell{Style: o.Style})
			}
		}
		c.Spill = p
		areas = append(areas, area)
	}
	s.SetSpills(areas)
}

// boolFormat is the number format of booleans of LibreOffice, which saves
// TRUE and FALSE results of formulas as 1 and 0 with this format. Read
// makes them booleans again; other numbers with this format stay numbers.
const boolFormat = `"TRUE";"TRUE";"FALSE"`

// constantFormula tells whether a formula is only its own value:
// LibreOffice saves the constants TRUE and FALSE as the formulas TRUE()
// and FALSE(), and error constants as formulas such as #N/A. Those are
// read as constants.
func constantFormula(f string, v sheet.Value) bool {
	switch v.Kind {
	case sheet.Bool:
		return v.True() && strings.EqualFold(f, "TRUE()") || !v.True() && strings.EqualFold(f, "FALSE()")
	case sheet.Error:
		return f == v.Str
	}
	return false
}

// parseISODate converts an ISO 8601 date and time (the cell type "d") to
// a serial date. Excel's 1900 date system counts the non-existent
// 1900-02-29, so serials before March 1900 are one less than the days
// since 1899-12-30.
func parseISODate(s string, date1904 bool) (float64, bool) {
	layouts := []string{
		time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02T15:04",
		"2006-01-02 15:04:05", "2006-01-02", "15:04:05.999999999", "15:04:05", "T15:04:05",
	}
	for _, layout := range layouts {
		t, err := time.Parse(layout, s)
		if err != nil {
			continue
		}
		if strings.HasPrefix(layout, "15") || strings.HasPrefix(layout, "T") {
			secs := float64(t.Hour()*3600+t.Minute()*60+t.Second()) + float64(t.Nanosecond())/1e9
			return secs / 86400, true
		}
		return DateToSerial(t, date1904), true
	}
	return 0, false
}

// DateToSerial converts a time (its wall clock, the zone ignored) to the
// serial date of the 1900 or 1904 date system.
func DateToSerial(t time.Time, date1904 bool) float64 {
	wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if date1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	// Unix seconds rather than Sub, whose Duration ends after 292 years.
	days := float64(wall.Unix()-epoch.Unix())/86400 + float64(wall.Nanosecond())/86400e9
	if !date1904 && days < 61 && days >= 1 {
		days--
	}
	return days
}
