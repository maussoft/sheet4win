package xlsx

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// BuiltinFormats are the number formats that a file refers to by id
// without defining them, as Excel shows them in the en-US locale (Excel
// localises 5 to 8, 14 and 22 to the system settings; these are the US
// forms). Ids 27 to 36 and 50 to 58 are East Asian date formats; they are
// mapped to the closest western format so that their values still read as
// dates and times.
var BuiltinFormats = map[int]string{
	0:  "General",
	1:  "0",
	2:  "0.00",
	3:  "#,##0",
	4:  "#,##0.00",
	5:  `"$"#,##0_);\("$"#,##0\)`,
	6:  `"$"#,##0_);[Red]\("$"#,##0\)`,
	7:  `"$"#,##0.00_);\("$"#,##0.00\)`,
	8:  `"$"#,##0.00_);[Red]\("$"#,##0.00\)`,
	9:  "0%",
	10: "0.00%",
	11: "0.00E+00",
	12: "# ?/?",
	13: "# ??/??",
	14: "m/d/yyyy",
	15: "d-mmm-yy",
	16: "d-mmm",
	17: "mmm-yy",
	18: "h:mm AM/PM",
	19: "h:mm:ss AM/PM",
	20: "h:mm",
	21: "h:mm:ss",
	22: "m/d/yyyy h:mm",
	27: "m/d/yyyy",
	28: "m/d/yyyy",
	29: "m/d/yyyy",
	30: "m/d/yy",
	31: "m/d/yyyy",
	32: "h:mm:ss",
	33: "h:mm:ss",
	34: "h:mm:ss",
	35: "h:mm:ss",
	36: "m/d/yyyy",
	37: "#,##0 ;(#,##0)",
	38: "#,##0 ;[Red](#,##0)",
	39: "#,##0.00;(#,##0.00)",
	40: "#,##0.00;[Red](#,##0.00)",
	41: `_(* #,##0_);_(* \(#,##0\);_(* "-"_);_(@_)`,
	42: `_("$"* #,##0_);_("$"* \(#,##0\);_("$"* "-"_);_(@_)`,
	43: `_(* #,##0.00_);_(* \(#,##0.00\);_(* "-"??_);_(@_)`,
	44: `_("$"* #,##0.00_);_("$"* \(#,##0.00\);_("$"* "-"??_);_(@_)`,
	45: "mm:ss",
	46: "[h]:mm:ss",
	47: "mmss.0",
	48: "##0.0E+0",
	49: "@",
	50: "m/d/yyyy",
	51: "m/d/yyyy",
	52: "m/d/yyyy",
	53: "m/d/yyyy",
	54: "m/d/yyyy",
	55: "m/d/yyyy",
	56: "m/d/yyyy",
	57: "m/d/yyyy",
	58: "m/d/yyyy",
}

// builtinIDs maps the formats of BuiltinFormats back to their ids, for
// Write; only the ids below 50 that are not East Asian are used.
var builtinIDs = func() map[string]int {
	m := map[string]int{}
	for id := 49; id >= 0; id-- {
		if f, ok := BuiltinFormats[id]; ok && (id < 27 || id > 36) {
			m[f] = id
		}
	}
	return m
}()

// IndexedColors is the legacy palette of indexed colours (index 64 is the
// system foreground, 65 the system background).
var IndexedColors = [...]string{
	"000000", "FFFFFF", "FF0000", "00FF00", "0000FF", "FFFF00", "FF00FF", "00FFFF",
	"000000", "FFFFFF", "FF0000", "00FF00", "0000FF", "FFFF00", "FF00FF", "00FFFF",
	"800000", "008000", "000080", "808000", "800080", "008080", "C0C0C0", "808080",
	"9999FF", "993366", "FFFFCC", "CCFFFF", "660066", "FF8080", "0066CC", "CCCCFF",
	"000080", "FF00FF", "FFFF00", "00FFFF", "800080", "800000", "008080", "0000FF",
	"00CCFF", "CCFFFF", "CCFFCC", "FFFF99", "99CCFF", "FF99CC", "CC99FF", "FFCC99",
	"3366FF", "33CCCC", "99CC00", "FFCC00", "FF9900", "FF6600", "666699", "969696",
	"003366", "339966", "003300", "333300", "993300", "993366", "333399", "333333",
	"000000", "FFFFFF",
}

// OfficeTheme is the colour scheme of the default Office theme (2013 to
// 2022), in the order of a theme file: dk1, lt1, dk2, lt2, accent1 to
// accent6, hlink, folHlink. It is used when a file has no theme part.
var OfficeTheme = []string{
	"000000", "FFFFFF", "44546A", "E7E6E6",
	"4472C4", "ED7D31", "A5A5A5", "FFC000", "5B9BD5", "70AD47",
	"0563C1", "954F72",
}

// colorCtx resolves colour elements of a file.
type colorCtx struct {
	indexed []string
	theme   []string // in theme file order
}

// themeColor returns the colour of a theme attribute index. SpreadsheetML
// swaps the first two pairs: 0 is lt1, 1 dk1, 2 lt2, 3 dk2.
func (c *colorCtx) themeColor(i int) (string, bool) {
	switch i {
	case 0, 2:
		i++
	case 1, 3:
		i--
	}
	if i < 0 || i >= len(c.theme) {
		return "", false
	}
	return c.theme[i], true
}

// color resolves a CT_Color element (rgb, theme, indexed, with tint) to
// RRGGBB; "" for automatic or unknown.
func (c *colorCtx) color(n *node) string {
	if n == nil || n.attr("auto") == "1" || n.attr("auto") == "true" {
		return ""
	}
	var rgb string
	switch {
	case n.has("rgb"):
		rgb = ARGBToRGB(n.attr("rgb"))
	case n.has("theme"):
		i, err := strconv.Atoi(n.attr("theme"))
		if err != nil {
			return ""
		}
		rgb, _ = c.themeColor(i)
	case n.has("indexed"):
		i, err := strconv.Atoi(n.attr("indexed"))
		if err != nil || i < 0 {
			return ""
		}
		if i < len(c.indexed) {
			rgb = c.indexed[i]
		} else if i < len(IndexedColors) {
			rgb = IndexedColors[i]
		}
	}
	if rgb == "" {
		return ""
	}
	if t, err := strconv.ParseFloat(n.attr("tint"), 64); err == nil && t != 0 {
		rgb = ApplyTint(rgb, t)
	}
	return rgb
}

// ARGBToRGB converts the AARRGGBB of SpreadsheetML (or RRGGBB, which some
// producers write) to upper case RRGGBB; "" when it is not hex. The alpha
// is ignored, as Excel does.
func ARGBToRGB(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(s) {
	case 8:
		s = s[2:]
	case 6:
	default:
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ""
		}
	}
	return strings.ToUpper(s)
}

// ApplyTint lightens (tint > 0) or darkens (tint < 0) an RRGGBB colour as
// SpreadsheetML defines it: in HLS space, L' = L*(1+tint) for a negative
// tint and L' = L*(1-tint) + tint for a positive one.
func ApplyTint(rgb string, tint float64) string {
	v, err := strconv.ParseUint(rgb, 16, 32)
	if err != nil || len(rgb) != 6 {
		return rgb
	}
	r := float64(v>>16&0xFF) / 255
	g := float64(v>>8&0xFF) / 255
	b := float64(v&0xFF) / 255
	h, l, s := rgbToHLS(r, g, b)
	tint = math.Max(-1, math.Min(1, tint))
	if tint < 0 {
		l *= 1 + tint
	} else {
		l = l*(1-tint) + tint
	}
	r, g, b = hlsToRGB(h, l, s)
	return fmt.Sprintf("%02X%02X%02X", int(math.Round(r*255)), int(math.Round(g*255)), int(math.Round(b*255)))
}

func rgbToHLS(r, g, b float64) (h, l, s float64) {
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, l, 0
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, l, s
}

func hlsToRGB(h, l, s float64) (r, g, b float64) {
	if s == 0 {
		return l, l, l
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		if t < 0 {
			t++
		}
		if t > 1 {
			t--
		}
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return hue(h + 1.0/3), hue(h), hue(h - 1.0/3)
}

// readTheme reads the colour scheme of a theme part; the Office theme
// when there is none.
func readTheme(root *node) []string {
	scheme := findNode(root, "clrScheme")
	if scheme == nil {
		return OfficeTheme
	}
	names := []string{"dk1", "lt1", "dk2", "lt2", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6", "hlink", "folHlink"}
	out := append([]string(nil), OfficeTheme...)
	for i, name := range names {
		n := scheme.child(name)
		if n == nil {
			continue
		}
		if c := n.child("srgbClr"); c != nil {
			if rgb := ARGBToRGB(c.attr("val")); rgb != "" {
				out[i] = rgb
			}
		} else if c := n.child("sysClr"); c != nil {
			if rgb := ARGBToRGB(c.attr("lastClr")); rgb != "" {
				out[i] = rgb
			}
		}
	}
	return out
}

// findNode returns the first descendant with a local name.
func findNode(n *node, local string) *node {
	if n == nil {
		return nil
	}
	for _, c := range n.children {
		if c.name == local {
			return c
		}
		if f := findNode(c, local); f != nil {
			return f
		}
	}
	return nil
}

// borderNames are the line styles of SpreadsheetML by sheet border index:
// the index is Excel's, which sheet.Border.Line uses.
var borderNames = []string{"none", "thin", "medium", "dashed", "dotted", "thick", "double", "hair",
	"mediumDashed", "dashDot", "mediumDashDot", "dashDotDot", "mediumDashDotDot", "slantDashDot"}

func borderLine(name string) uint8 {
	for i, n := range borderNames {
		if n == name {
			return uint8(i)
		}
	}
	return sheet.BorderNone
}

var hAligns = map[string]uint8{
	"general": sheet.AlignGeneral, "left": sheet.AlignLeft, "center": sheet.AlignCenter,
	"right": sheet.AlignRight, "fill": sheet.AlignFill, "justify": sheet.AlignJustify,
	"centerContinuous": sheet.AlignCenter, "distributed": sheet.AlignJustify,
}

var vAligns = map[string]uint8{
	"bottom": sheet.VAlignBottom, "top": sheet.VAlignTop, "center": sheet.VAlignMiddle,
	"justify": sheet.VAlignMiddle, "distributed": sheet.VAlignMiddle,
}

// isTrue reads an xsd:boolean attribute value; absent is def.
func isTrue(v string, def bool) bool {
	switch v {
	case "1", "true", "on":
		return true
	case "0", "false", "off":
		return false
	}
	return def
}

// atoi reads an integer attribute, also written as a float ("1.0").
func atoi(s string) (int, bool) {
	if i, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return i, true
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.Abs(f) > 1<<31 {
		return 0, false
	}
	return int(f), true
}

// readStyles reads styles.xml and returns the model style index of every
// cellXfs entry.
func readStyles(root *node, wb *sheet.Workbook, colors *colorCtx) []int {
	if root == nil {
		return nil
	}
	if ic := root.child("colors").child("indexedColors"); ic != nil {
		for _, c := range ic.all("rgbColor") {
			colors.indexed = append(colors.indexed, ARGBToRGB(c.attr("rgb")))
		}
	}
	formats := map[int]string{}
	for _, f := range root.child("numFmts").all("numFmt") {
		if id, ok := atoi(f.attr("numFmtId")); ok {
			formats[id] = f.attr("formatCode")
		}
	}
	type font struct {
		name                            string
		size                            float64
		bold, italic, underline, strike bool
		color                           string
	}
	var fonts []font
	for _, f := range root.child("fonts").all("font") {
		var ft font
		if n := f.child("name"); n != nil {
			ft.name = n.attr("val")
		} else if n := f.child("rFont"); n != nil {
			ft.name = n.attr("val")
		}
		if n := f.child("sz"); n != nil {
			ft.size, _ = strconv.ParseFloat(n.attr("val"), 64)
		}
		if n := f.child("b"); n != nil {
			ft.bold = isTrue(n.attr("val"), true)
		}
		if n := f.child("i"); n != nil {
			ft.italic = isTrue(n.attr("val"), true)
		}
		if n := f.child("strike"); n != nil {
			ft.strike = isTrue(n.attr("val"), true)
		}
		if n := f.child("u"); n != nil {
			ft.underline = n.attr("val") != "none"
		}
		ft.color = normBlack(colors.color(f.child("color")))
		fonts = append(fonts, ft)
	}
	var fills []string
	for _, f := range root.child("fills").all("fill") {
		fills = append(fills, fillColor(f, colors))
	}
	var borders []borderKey
	for _, b := range root.child("borders").all("border") {
		var out borderKey
		for i, side := range [][2]string{{"left", "start"}, {"right", "end"}, {"top", ""}, {"bottom", ""}, {"diagonal", ""}} {
			n := b.child(side[0])
			if n == nil && side[1] != "" {
				n = b.child(side[1])
			}
			if n == nil {
				continue
			}
			line := borderLine(n.attr("style"))
			if line == sheet.BorderNone {
				continue
			}
			out.sides[i] = sheet.Border{Line: line, Color: normBlack(colors.color(n.child("color")))}
		}
		out.up, out.down = isTrue(b.attr("diagonalUp"), false), isTrue(b.attr("diagonalDown"), false)
		if out.sides[4].Line == sheet.BorderNone || !out.up && !out.down {
			out.sides[4], out.up, out.down = sheet.Border{}, false, false
		}
		borders = append(borders, out)
	}

	var ids []int
	for _, xf := range root.child("cellXfs").all("xf") {
		var st sheet.Style
		if id, ok := atoi(xf.attr("numFmtId")); ok {
			code, found := formats[id]
			if !found {
				code = BuiltinFormats[id]
			}
			if code != "General" && !strings.EqualFold(code, "general") {
				st.NumFmt = code
			}
		}
		if id, ok := atoi(xf.attr("fontId")); ok && id >= 0 && id < len(fonts) {
			ft := fonts[id]
			if ft.name != sheet.DefaultFont {
				st.Font = ft.name
			}
			if ft.size != sheet.DefaultSize && ft.size > 0 {
				st.Size = ft.size
			}
			st.Bold, st.Italic, st.Underline, st.Strike, st.Color = ft.bold, ft.italic, ft.underline, ft.strike, ft.color
		}
		if id, ok := atoi(xf.attr("fillId")); ok && id >= 0 && id < len(fills) {
			st.Fill = fills[id]
		}
		if id, ok := atoi(xf.attr("borderId")); ok && id >= 0 && id < len(borders) {
			b := borders[id]
			st.Left, st.Right, st.Top, st.Bottom, st.Diagonal = b.sides[0], b.sides[1], b.sides[2], b.sides[3], b.sides[4]
			st.DiagonalUp, st.DiagonalDown = b.up, b.down
		}
		if a := xf.child("alignment"); a != nil {
			st.HAlign = hAligns[a.attr("horizontal")]
			st.VAlign = vAligns[a.attr("vertical")]
			st.Wrap = isTrue(a.attr("wrapText"), false)
			if n, ok := atoi(a.attr("indent")); ok && n > 0 {
				st.Indent = uint8(min(n, 250))
			}
		}
		ids = append(ids, wb.StyleID(st))
	}
	return ids
}

// normBlack makes black "" (automatic), the colour of text and borders
// that have none.
func normBlack(c string) string {
	if c == "000000" {
		return ""
	}
	return c
}

// fillColor is the colour of a fill: the foreground of a pattern (any
// pattern but none and the gray125 that every file has as fill 1), or the
// first stop of a gradient.
func fillColor(f *node, colors *colorCtx) string {
	if p := f.child("patternFill"); p != nil {
		switch p.attr("patternType") {
		case "", "none", "gray125", "gray0625":
			// patternType defaults to none; gray125 is the mandatory
			// second fill of every file, not a look.
			return ""
		}
		if fg := p.child("fgColor"); fg != nil {
			return colors.color(fg)
		}
		return colors.color(p.child("bgColor"))
	}
	if g := f.child("gradientFill"); g != nil {
		if s := g.child("stop"); s != nil {
			return colors.color(s.child("color"))
		}
	}
	return ""
}
