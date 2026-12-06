package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// Namespaces and relationship types of the parts Write makes.
const (
	nsMain    = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	nsRel     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsPkgRel  = "http://schemas.openxmlformats.org/package/2006/relationships"
	relOffice = nsRel + "/officeDocument"
	xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
)

// maxText is the longest text a cell of Excel holds, in UTF-16 units.
const maxText = 32767

// zipTime is the fixed modification time of the parts, so that the same
// workbook always gives the same bytes.
var zipTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// Write writes a workbook as .xlsx: the smallest package that Excel opens
// without repairs. Its output depends only on the workbook (fixed
// timestamps, no creation date, stable order), so equal workbooks give
// equal bytes.
//
// Values are written with their formulas, the formula text in <f> and the
// value as the cached result. Texts longer than Excel's 32767 characters
// are cut, control characters are escaped as _xHHHH_, sheet names that
// Excel would refuse are made valid and unique, and overlapping merges
// after the first are left out. Every model style becomes the cellXfs
// entry of the same index.
func Write(wb *sheet.Workbook) ([]byte, error) {
	if wb == nil || len(wb.Sheets) == 0 {
		return nil, errors.New("xlsx: a workbook needs at least one sheet")
	}
	w := &writer{wb: wb, sstIndex: map[string]int{}}
	names := sheetNames(wb)

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name, content string) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: zipTime})
		if err != nil {
			return err
		}
		_, err = f.Write([]byte(content))
		return err
	}
	n := len(wb.Sheets)
	sheetsXML := make([]string, n)
	for i, s := range wb.Sheets {
		sheetsXML[i] = w.sheetXML(s, i == 0)
	}
	parts := []struct{ name, content string }{
		{"[Content_Types].xml", contentTypes(n)},
		{"_rels/.rels", rootRels},
		{"docProps/app.xml", appXML},
		{"docProps/core.xml", coreXML},
		{"xl/workbook.xml", w.workbookXML(names)},
		{"xl/_rels/workbook.xml.rels", workbookRels(n)},
		{"xl/styles.xml", w.stylesXML()},
		{"xl/sharedStrings.xml", w.sharedStringsXML()},
	}
	for i := range wb.Sheets {
		parts = append(parts, struct{ name, content string }{fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), sheetsXML[i]})
	}
	for _, p := range parts {
		if err := add(p.name, p.content); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type writer struct {
	wb       *sheet.Workbook
	sst      []string
	sstIndex map[string]int
	sstCount int
	recalc   bool // a formula has no cached value
}

const rootRels = xmlHeader + `<Relationships xmlns="` + nsPkgRel + `">` +
	`<Relationship Id="rId1" Type="` + relOffice + `" Target="xl/workbook.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
	`<Relationship Id="rId3" Type="` + nsRel + `/extended-properties" Target="docProps/app.xml"/>` +
	`</Relationships>`

const appXML = xmlHeader + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties" ` +
	`xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes"><Application>sheet4win</Application></Properties>`

const coreXML = xmlHeader + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
	`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" ` +
	`xmlns:dcmitype="http://purl.org/dc/dcmitype/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"></cp:coreProperties>`

func contentTypes(sheets int) string {
	var b strings.Builder
	b.WriteString(xmlHeader)
	b.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	b.WriteString(`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	for i := 1; i <= sheets; i++ {
		fmt.Fprintf(&b, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
	}
	b.WriteString(`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	b.WriteString(`<Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>`)
	b.WriteString(`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>`)
	b.WriteString(`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>`)
	b.WriteString(`</Types>`)
	return b.String()
}

func workbookRels(sheets int) string {
	var b strings.Builder
	b.WriteString(xmlHeader)
	b.WriteString(`<Relationships xmlns="` + nsPkgRel + `">`)
	for i := 1; i <= sheets; i++ {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, i, nsRel, i)
	}
	fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="%s/styles" Target="styles.xml"/>`, sheets+1, nsRel)
	fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="%s/sharedStrings" Target="sharedStrings.xml"/>`, sheets+2, nsRel)
	b.WriteString(`</Relationships>`)
	return b.String()
}

// SheetName makes a name that Excel accepts: the characters : \ / ? * [ ]
// become "_", apostrophes at the ends and characters XML cannot hold are
// dropped, and it is cut to 31 characters; empty becomes fallback.
func SheetName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`:\/?*[]`, r):
			return '_'
		case !validXMLChar(r):
			return -1
		}
		return r
	}, name)
	name = strings.Trim(name, "'")
	if r := []rune(name); len(r) > 31 {
		name = strings.TrimRight(string(r[:31]), "'")
	}
	if name == "" {
		return fallback
	}
	return name
}

// sheetNames returns valid, case-insensitively unique names for the
// sheets.
func sheetNames(wb *sheet.Workbook) []string {
	used := map[string]bool{}
	out := make([]string, len(wb.Sheets))
	for i, s := range wb.Sheets {
		name := SheetName(s.Name, "Sheet"+strconv.Itoa(i+1))
		base := name
		for k := 2; used[strings.ToLower(name)]; k++ {
			suffix := " (" + strconv.Itoa(k) + ")"
			r := []rune(base)
			if len(r)+len(suffix) > 31 {
				r = r[:31-len(suffix)]
			}
			name = string(r) + suffix
		}
		used[strings.ToLower(name)] = true
		out[i] = name
	}
	return out
}

func (w *writer) workbookXML(names []string) string {
	var b strings.Builder
	b.WriteString(xmlHeader)
	b.WriteString(`<workbook xmlns="` + nsMain + `" xmlns:r="` + nsRel + `">`)
	if w.wb.Date1904 {
		b.WriteString(`<workbookPr date1904="1"/>`)
	} else {
		b.WriteString(`<workbookPr/>`)
	}
	b.WriteString(`<bookViews><workbookView activeTab="0"/></bookViews><sheets>`)
	for i, name := range names {
		fmt.Fprintf(&b, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escAttr(name), i+1, i+1)
	}
	b.WriteString(`</sheets>`)
	keys := make([]string, 0, len(w.wb.Names))
	for k := range w.wb.Names {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var defs strings.Builder
	for _, k := range keys {
		name, local := k, -1
		if i := strings.LastIndex(k, "!"); i >= 0 {
			local = w.wb.SheetIndex(k[:i])
			if local < 0 {
				continue
			}
			name = k[i+1:]
		}
		value := formulaText(w.wb.Names[k])
		// Excel repairs names without a value and built-in names (such
		// as _xlnm.Print_Area) that belong to no sheet.
		if !validName(name) || value == "" || local < 0 && strings.HasPrefix(strings.ToLower(name), "_xlnm.") {
			continue
		}
		defs.WriteString(`<definedName name="` + escAttr(name) + `"`)
		if local >= 0 {
			fmt.Fprintf(&defs, ` localSheetId="%d"`, local)
		}
		defs.WriteString(`>` + escText(value) + `</definedName>`)
	}
	if defs.Len() > 0 {
		b.WriteString(`<definedNames>` + defs.String() + `</definedNames>`)
	}
	if w.recalc {
		// Formulas without a cached value: have Excel calculate them.
		b.WriteString(`<calcPr calcId="124519" fullCalcOnLoad="1"/>`)
	}
	b.WriteString(`</workbook>`)
	return b.String()
}

// validName tells whether Excel accepts a defined name: a letter,
// underscore or backslash first, then letters, digits, underscores, dots
// and backslashes, at most 255 characters, and not a cell reference.
func validName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 255 {
		return false
	}
	for i, r := range name {
		letter := r == '_' || r == '\\' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= 0x80
		if i == 0 && !letter || i > 0 && !letter && !(r >= '0' && r <= '9' || r == '.' || r == '?') {
			return false
		}
	}
	if _, ok := sheet.ParseAddr(name); ok {
		return false
	}
	if strings.EqualFold(name, "R") || strings.EqualFold(name, "C") {
		return false
	}
	return true
}

// formulaText prepares a formula for a file: without "=", with the
// _xlfn. prefixes, without characters XML cannot hold.
func formulaText(f string) string {
	f = strings.TrimPrefix(strings.TrimSpace(f), "=")
	f = strings.Map(func(r rune) rune {
		if !validXMLChar(r) {
			return -1
		}
		return r
	}, f)
	return addPrefixes(f)
}

// validXMLChar tells whether XML 1.0 allows a character.
func validXMLChar(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF
}

// escText escapes character data. CR is written as a character reference,
// which XML parsers keep, rather than normalise to LF.
func escText(s string) string {
	if !strings.ContainsAny(s, "&<>\r") {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '\r':
			b.WriteString("&#13;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// escAttr escapes an attribute value.
func escAttr(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\r':
			b.WriteString("&#13;")
		case '\n':
			b.WriteString("&#10;")
		case '\t':
			b.WriteString("&#9;")
		default:
			if validXMLChar(r) {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// escapeX prepares cell text for a file: cut to Excel's maximum length,
// characters that XML cannot hold as _xHHHH_, and an underscore that
// would start such an escape as _x005F_. The result still needs escText.
func escapeX(s string) string {
	if n := utf16Len(s); n > maxText {
		s = cutUTF16(s, maxText)
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '_' && i+7 <= len(s) && s[i+1] == 'x' && s[i+6] == '_' && isHex4(s[i+2:i+6]):
			b.WriteString("_x005F_")
		case r == utf8.RuneError && size == 1:
			b.WriteString("�")
		case r != '\t' && r != '\n' && r != '\r' && !validXMLChar(r):
			fmt.Fprintf(&b, "_x%04X_", r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func isHex4(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return len(s) == 4
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
		if utf16.RuneLen(r) < 0 {
			n++
		}
	}
	return n
}

// cutUTF16 cuts s to at most n UTF-16 units, not inside a character.
func cutUTF16(s string, n int) string {
	units := 0
	for i, r := range s {
		k := max(utf16.RuneLen(r), 1)
		if units+k > n {
			return s[:i]
		}
		units += k
	}
	return s
}

// textElement is a <t> with xml:space="preserve" when the text has
// whitespace at its ends that a reader would otherwise strip.
func textElement(s string) string {
	s = escapeX(s)
	if s != "" && (strings.ContainsAny(s[:1], " \t\n\r") || strings.ContainsAny(s[len(s)-1:], " \t\n\r")) {
		return `<t xml:space="preserve">` + escText(s) + `</t>`
	}
	return `<t>` + escText(s) + `</t>`
}

// formatNumber writes a number as xsd:double, as short as it reads back.
func formatNumber(f float64) string {
	if a := math.Abs(f); a == 0 || a >= 1e-6 && a < 1e15 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'E', -1, 64)
}

func (w *writer) sharedString(s string) int {
	w.sstCount++
	if i, ok := w.sstIndex[s]; ok {
		return i
	}
	w.sst = append(w.sst, s)
	w.sstIndex[s] = len(w.sst) - 1
	return len(w.sst) - 1
}

func (w *writer) sharedStringsXML() string {
	var b strings.Builder
	b.WriteString(xmlHeader)
	fmt.Fprintf(&b, `<sst xmlns="%s" count="%d" uniqueCount="%d">`, nsMain, w.sstCount, len(w.sst))
	for _, s := range w.sst {
		b.WriteString("<si>" + textElement(s) + "</si>")
	}
	b.WriteString(`</sst>`)
	return b.String()
}

// errorCode returns an error code Excel knows, #VALUE! for others.
func errorCode(s string) string {
	for _, c := range sheet.ErrorCodes {
		if s == c {
			return s
		}
	}
	return sheet.ErrValue
}

func (w *writer) sheetXML(s *sheet.Sheet, selected bool) string {
	var b strings.Builder
	b.WriteString(xmlHeader)
	b.WriteString(`<worksheet xmlns="` + nsMain + `" xmlns:r="` + nsRel + `">`)

	rows, cols := s.Extent()
	rows, cols = min(rows, sheet.MaxRows), min(cols, sheet.MaxCols)
	if rows == 0 || cols == 0 {
		b.WriteString(`<dimension ref="A1"/>`)
	} else {
		b.WriteString(`<dimension ref="` + sheet.Range{To: sheet.Addr{Row: rows - 1, Col: cols - 1}}.String() + `"/>`)
	}

	b.WriteString(`<sheetViews><sheetView`)
	if selected {
		b.WriteString(` tabSelected="1"`)
	}
	b.WriteString(` workbookViewId="0"`)
	fr, fc := max(0, min(s.FrozenRows, sheet.MaxRows-1)), max(0, min(s.FrozenCols, sheet.MaxCols-1))
	if fr > 0 || fc > 0 {
		pane := "bottomRight"
		switch {
		case fc == 0:
			pane = "bottomLeft"
		case fr == 0:
			pane = "topRight"
		}
		b.WriteString(`><pane`)
		if fc > 0 {
			fmt.Fprintf(&b, ` xSplit="%d"`, fc)
		}
		if fr > 0 {
			fmt.Fprintf(&b, ` ySplit="%d"`, fr)
		}
		fmt.Fprintf(&b, ` topLeftCell="%s" activePane="%s" state="frozen"/><selection pane="%s"/></sheetView>`,
			sheet.Addr{Row: fr, Col: fc}, pane, pane)
	} else {
		b.WriteString(`/>`)
	}
	b.WriteString(`</sheetViews>`)
	b.WriteString(`<sheetFormatPr defaultRowHeight="15"/>`)

	w.writeCols(&b, s)
	w.writeRows(&b, s)

	merges := validMerges(s.Merges)
	if len(merges) > 0 {
		fmt.Fprintf(&b, `<mergeCells count="%d">`, len(merges))
		for _, m := range merges {
			b.WriteString(`<mergeCell ref="` + m.String() + `"/>`)
		}
		b.WriteString(`</mergeCells>`)
	}
	b.WriteString(`<pageMargins left="0.7" right="0.7" top="0.75" bottom="0.75" header="0.3" footer="0.3"/>`)
	b.WriteString(`</worksheet>`)
	return b.String()
}

// writeCols writes <cols>: runs of neighbouring columns with the same
// width and visibility share one <col>.
func (w *writer) writeCols(b *strings.Builder, s *sheet.Sheet) {
	set := map[int]bool{}
	for c := range s.ColWidths {
		set[c] = true
	}
	for c, h := range s.HiddenCols {
		if h {
			set[c] = true
		}
	}
	var list []int
	for c := range set {
		if c >= 0 && c < sheet.MaxCols {
			list = append(list, c)
		}
	}
	if len(list) == 0 {
		return
	}
	sort.Ints(list)
	type colSpec struct {
		width  float64
		custom bool
		hidden bool
	}
	spec := func(c int) colSpec {
		_, custom := s.ColWidths[c]
		return colSpec{PointsToWidth(s.ColWidth(c)), custom, s.HiddenCols[c]}
	}
	b.WriteString(`<cols>`)
	for i := 0; i < len(list); {
		first, sp := list[i], spec(list[i])
		j := i + 1
		for j < len(list) && list[j] == list[j-1]+1 && spec(list[j]) == sp {
			j++
		}
		last := list[j-1]
		width := sp.width
		if width <= 0 {
			width = PointsToWidth(sheet.DefaultColWidth)
			if sp.hidden {
				width = 0
			}
		}
		fmt.Fprintf(b, `<col min="%d" max="%d" width="%s"`, first+1, last+1, strconv.FormatFloat(width, 'f', -1, 64))
		if sp.hidden {
			b.WriteString(` hidden="1"`)
		}
		if sp.custom {
			b.WriteString(` customWidth="1"`)
		}
		b.WriteString(`/>`)
		i = j
	}
	b.WriteString(`</cols>`)
}

func (w *writer) writeRows(b *strings.Builder, s *sheet.Sheet) {
	addrs := s.Addrs()
	rowSet := map[int]bool{}
	for r := range s.RowHeights {
		rowSet[r] = true
	}
	for r, h := range s.HiddenRows {
		if h {
			rowSet[r] = true
		}
	}
	for _, a := range addrs {
		rowSet[a.Row] = true
	}
	var rows []int
	for r := range rowSet {
		if r >= 0 && r < sheet.MaxRows {
			rows = append(rows, r)
		}
	}
	sort.Ints(rows)
	nStyles := max(len(w.wb.Styles), 1)
	b.WriteString(`<sheetData>`)
	k := 0
	for _, r := range rows {
		fmt.Fprintf(b, `<row r="%d"`, r+1)
		if h, ok := s.RowHeights[r]; ok && h >= 0 && !math.IsNaN(h) {
			fmt.Fprintf(b, ` ht="%s" customHeight="1"`, strconv.FormatFloat(math.Min(h, 409.5), 'f', -1, 64))
		}
		if s.HiddenRows[r] {
			b.WriteString(` hidden="1"`)
		}
		for k < len(addrs) && addrs[k].Row < r {
			k++
		}
		if k >= len(addrs) || addrs[k].Row != r {
			b.WriteString(`/>`)
			continue
		}
		b.WriteString(`>`)
		for ; k < len(addrs) && addrs[k].Row == r; k++ {
			a := addrs[k]
			if a.Col < 0 || a.Col >= sheet.MaxCols {
				continue
			}
			c := s.Cell(a)
			style := c.Style
			if style < 0 || style >= nStyles {
				style = 0
			}
			w.writeCell(b, a, c, style)
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData>`)
}

func (w *writer) writeCell(b *strings.Builder, a sheet.Addr, c *sheet.Cell, style int) {
	b.WriteString(`<c r="` + a.String() + `"`)
	if style != 0 {
		fmt.Fprintf(b, ` s="%d"`, style)
	}
	v := c.Value
	if v.Kind == sheet.Number && (math.IsNaN(v.Num) || math.IsInf(v.Num, 0)) {
		v = sheet.Err(sheet.ErrNum)
	}
	formula := formulaText(c.Formula)
	var t, val string
	switch v.Kind {
	case sheet.Number:
		val = formatNumber(v.Num)
	case sheet.Text:
		if formula != "" {
			t, val = "str", escText(escapeX(v.Str))
		} else {
			t, val = "s", strconv.Itoa(w.sharedString(v.Str))
		}
	case sheet.Bool:
		t, val = "b", "0"
		if v.True() {
			val = "1"
		}
	case sheet.Error:
		t, val = "e", escText(errorCode(v.Str))
	}
	if t != "" {
		b.WriteString(` t="` + t + `"`)
	}
	if formula == "" && v.Kind == sheet.Empty {
		b.WriteString(`/>`)
		return
	}
	b.WriteString(`>`)
	if formula != "" {
		b.WriteString(`<f>` + escText(formula) + `</f>`)
		if v.Kind == sheet.Empty {
			w.recalc = true
		}
	}
	if v.Kind != sheet.Empty {
		if t == "str" && val != "" && (strings.ContainsAny(val[:1], " \t\n") || strings.ContainsAny(val[len(val)-1:], " \t\n")) {
			b.WriteString(`<v xml:space="preserve">` + val + `</v>`)
		} else {
			b.WriteString(`<v>` + val + `</v>`)
		}
	}
	b.WriteString(`</c>`)
}

// validMerges drops merges of one cell, merges off the sheet and merges
// that overlap an earlier one, which Excel would repair.
func validMerges(ms []sheet.Range) []sheet.Range {
	var out []sheet.Range
	for _, m := range ms {
		m = m.Norm()
		if m.From == m.To || m.From.Row < 0 || m.From.Col < 0 || m.To.Row >= sheet.MaxRows || m.To.Col >= sheet.MaxCols {
			continue
		}
		overlap := false
		for _, o := range out {
			if m.From.Row <= o.To.Row && o.From.Row <= m.To.Row && m.From.Col <= o.To.Col && o.From.Col <= m.To.Col {
				overlap = true
				break
			}
		}
		if !overlap {
			out = append(out, m)
		}
	}
	return out
}
