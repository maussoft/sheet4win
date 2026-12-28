package xlsx

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

type fontKey struct {
	name                            string
	size                            float64
	bold, italic, underline, strike bool
	color                           string
}

// borderKey is a border of styles.xml: the left, right, top, bottom and
// diagonal lines, and which diagonals there are.
type borderKey struct {
	sides    [5]sheet.Border
	up, down bool
}

var hAlignNames = []string{"general", "left", "center", "right", "fill", "justify"}
var vAlignNames = []string{"bottom", "top", "center"}

// stylesXML writes styles.xml. Every style of the workbook becomes the
// cellXfs entry with the same index, so cells refer to their model style
// directly; fonts, fills, borders and number formats are shared.
func (w *writer) stylesXML() string {
	styles := w.wb.Styles
	if len(styles) == 0 {
		styles = []sheet.Style{{}}
	}
	fontIDs := map[fontKey]int{}
	var fonts []fontKey
	fontID := func(k fontKey) int {
		if id, ok := fontIDs[k]; ok {
			return id
		}
		fonts = append(fonts, k)
		fontIDs[k] = len(fonts) - 1
		return len(fonts) - 1
	}
	fontID(fontKey{name: sheet.DefaultFont, size: sheet.DefaultSize})
	fillIDs := map[string]int{"": 0}
	fills := []string{""}
	borderIDs := map[borderKey]int{{}: 0}
	borders := []borderKey{{}}
	fmtIDs := map[string]int{}
	var customFmts []string

	type xf struct{ numFmt, font, fill, border int }
	xfs := make([]xf, len(styles))
	for i, st := range styles {
		var x xf
		// Excel's font sizes go from 1 to 409 points.
		x.font = fontID(fontKey{st.FontName(), math.Min(math.Max(st.FontSize(), 1), 409), st.Bold, st.Italic, st.Underline, st.Strike, colorOrEmpty(st.Color)})
		if c := colorOrEmpty(st.Fill); c != "" {
			id, ok := fillIDs[c]
			if !ok {
				fills = append(fills, c)
				id = len(fills) // +1 for gray125 at index 1
				fillIDs[c] = id
			}
			x.fill = id
		}
		bk := borderKey{sides: [5]sheet.Border{st.Left, st.Right, st.Top, st.Bottom, st.Diagonal}, up: st.DiagonalUp, down: st.DiagonalDown}
		if !bk.up && !bk.down {
			bk.sides[4] = sheet.Border{}
		}
		for j := range bk.sides {
			if bk.sides[j].Line == sheet.BorderNone || int(bk.sides[j].Line) >= len(borderNames) {
				bk.sides[j] = sheet.Border{}
			} else {
				bk.sides[j].Color = colorOrEmpty(bk.sides[j].Color)
			}
		}
		if bk.sides[4].Line == sheet.BorderNone {
			bk.up, bk.down = false, false
		}
		if id, ok := borderIDs[bk]; ok {
			x.border = id
		} else {
			borders = append(borders, bk)
			x.border = len(borders) - 1
			borderIDs[bk] = x.border
		}
		if f := st.NumFmt; f != "" && !strings.EqualFold(f, "General") {
			if id, ok := builtinIDs[f]; ok {
				x.numFmt = id
			} else if id, ok := fmtIDs[f]; ok {
				x.numFmt = id
			} else {
				customFmts = append(customFmts, f)
				x.numFmt = 163 + len(customFmts)
				fmtIDs[f] = x.numFmt
			}
		}
		xfs[i] = x
	}

	var b strings.Builder
	b.WriteString(xmlHeader)
	b.WriteString(`<styleSheet xmlns="` + nsMain + `">`)
	if len(customFmts) > 0 {
		fmt.Fprintf(&b, `<numFmts count="%d">`, len(customFmts))
		for i, f := range customFmts {
			fmt.Fprintf(&b, `<numFmt numFmtId="%d" formatCode="%s"/>`, 164+i, escAttr(f))
		}
		b.WriteString(`</numFmts>`)
	}
	fmt.Fprintf(&b, `<fonts count="%d">`, len(fonts))
	for _, f := range fonts {
		b.WriteString(`<font>`)
		if f.bold {
			b.WriteString(`<b/>`)
		}
		if f.italic {
			b.WriteString(`<i/>`)
		}
		if f.strike {
			b.WriteString(`<strike/>`)
		}
		if f.underline {
			b.WriteString(`<u/>`)
		}
		fmt.Fprintf(&b, `<sz val="%s"/>`, strconv.FormatFloat(f.size, 'f', -1, 64))
		if f.color != "" {
			b.WriteString(`<color rgb="FF` + f.color + `"/>`)
		} else {
			b.WriteString(`<color theme="1"/>`)
		}
		b.WriteString(`<name val="` + escAttr(f.name) + `"/><family val="2"/>`)
		if f.name == sheet.DefaultFont {
			b.WriteString(`<scheme val="minor"/>`)
		}
		b.WriteString(`</font>`)
	}
	b.WriteString(`</fonts>`)
	fmt.Fprintf(&b, `<fills count="%d">`, len(fills)+1)
	b.WriteString(`<fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>`)
	for _, c := range fills[1:] {
		b.WriteString(`<fill><patternFill patternType="solid"><fgColor rgb="FF` + c + `"/><bgColor indexed="64"/></patternFill></fill>`)
	}
	b.WriteString(`</fills>`)
	fmt.Fprintf(&b, `<borders count="%d">`, len(borders))
	for _, bk := range borders {
		b.WriteString(`<border`)
		if bk.up {
			b.WriteString(` diagonalUp="1"`)
		}
		if bk.down {
			b.WriteString(` diagonalDown="1"`)
		}
		b.WriteString(`>`)
		for j, side := range []string{"left", "right", "top", "bottom", "diagonal"} {
			line := bk.sides[j]
			if line.Line == sheet.BorderNone {
				b.WriteString(`<` + side + `/>`)
				continue
			}
			b.WriteString(`<` + side + ` style="` + borderNames[line.Line] + `">`)
			if line.Color != "" {
				b.WriteString(`<color rgb="FF` + line.Color + `"/>`)
			} else {
				b.WriteString(`<color indexed="64"/>`)
			}
			b.WriteString(`</` + side + `>`)
		}
		b.WriteString(`</border>`)
	}
	b.WriteString(`</borders>`)
	b.WriteString(`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>`)
	fmt.Fprintf(&b, `<cellXfs count="%d">`, len(xfs))
	for i, x := range xfs {
		st := styles[i]
		fmt.Fprintf(&b, `<xf numFmtId="%d" fontId="%d" fillId="%d" borderId="%d" xfId="0"`, x.numFmt, x.font, x.fill, x.border)
		if x.numFmt != 0 {
			b.WriteString(` applyNumberFormat="1"`)
		}
		if x.font != 0 {
			b.WriteString(` applyFont="1"`)
		}
		if x.fill != 0 {
			b.WriteString(` applyFill="1"`)
		}
		if x.border != 0 {
			b.WriteString(` applyBorder="1"`)
		}
		align := alignmentXML(st)
		if align == "" {
			b.WriteString(`/>`)
			continue
		}
		b.WriteString(` applyAlignment="1">` + align + `</xf>`)
	}
	b.WriteString(`</cellXfs>`)
	b.WriteString(`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>`)
	if w.wb.Keep.Dxfs != "" {
		b.WriteString(w.wb.Keep.Dxfs)
	} else {
		b.WriteString(`<dxfs count="0"/>`)
	}
	b.WriteString(`<tableStyles count="0" defaultTableStyle="TableStyleMedium2" defaultPivotStyle="PivotStyleLight16"/>`)
	b.WriteString(`</styleSheet>`)
	return b.String()
}

// alignmentXML is the <alignment> of a style, "" when it has the default
// alignment.
func alignmentXML(st sheet.Style) string {
	var attrs []string
	if st.HAlign != sheet.AlignGeneral && int(st.HAlign) < len(hAlignNames) {
		attrs = append(attrs, `horizontal="`+hAlignNames[st.HAlign]+`"`)
	}
	if st.VAlign != sheet.VAlignBottom && int(st.VAlign) < len(vAlignNames) {
		attrs = append(attrs, `vertical="`+vAlignNames[st.VAlign]+`"`)
	}
	if st.Wrap {
		attrs = append(attrs, `wrapText="1"`)
	}
	if st.Indent > 0 {
		attrs = append(attrs, `indent="`+strconv.Itoa(int(min(st.Indent, 250)))+`"`)
	}
	if len(attrs) == 0 {
		return ""
	}
	return `<alignment ` + strings.Join(attrs, " ") + `/>`
}

// colorOrEmpty returns an RRGGBB colour in upper case, "" when it is
// empty or not a colour.
func colorOrEmpty(c string) string {
	return ARGBToRGB(c)
}
