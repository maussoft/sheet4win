package xlsx

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

func TestBuiltinFormats(t *testing.T) {
	// The ids 0 to 49 that every Excel knows, as Excel shows them in en-US.
	want := map[int]string{
		0: "General", 1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00", 9: "0%", 10: "0.00%", 11: "0.00E+00",
		12: "# ?/?", 13: "# ??/??", 14: "m/d/yyyy", 15: "d-mmm-yy", 16: "d-mmm", 17: "mmm-yy",
		18: "h:mm AM/PM", 19: "h:mm:ss AM/PM", 20: "h:mm", 21: "h:mm:ss", 22: "m/d/yyyy h:mm",
		37: "#,##0 ;(#,##0)", 38: "#,##0 ;[Red](#,##0)", 39: "#,##0.00;(#,##0.00)", 40: "#,##0.00;[Red](#,##0.00)",
		45: "mm:ss", 46: "[h]:mm:ss", 47: "mmss.0", 48: "##0.0E+0", 49: "@",
		5: `"$"#,##0_);\("$"#,##0\)`, 6: `"$"#,##0_);[Red]\("$"#,##0\)`,
		7: `"$"#,##0.00_);\("$"#,##0.00\)`, 8: `"$"#,##0.00_);[Red]\("$"#,##0.00\)`,
		41: `_(* #,##0_);_(* \(#,##0\);_(* "-"_);_(@_)`, 42: `_("$"* #,##0_);_("$"* \(#,##0\);_("$"* "-"_);_(@_)`,
		43: `_(* #,##0.00_);_(* \(#,##0.00\);_(* "-"??_);_(@_)`, 44: `_("$"* #,##0.00_);_("$"* \(#,##0.00\);_("$"* "-"??_);_(@_)`,
	}
	for id := 0; id <= 58; id++ {
		t.Run(fmt.Sprintf("id%d", id), func(t *testing.T) {
			got, ok := BuiltinFormats[id]
			w, known := want[id]
			switch {
			case known && got != w:
				t.Errorf("format %d is %q, want %q", id, got, w)
			case !known && id >= 23 && id <= 26 && ok:
				t.Errorf("format %d is %q, want none (reserved)", id, got)
			}
			if !ok {
				return
			}
			// Read maps the id through a styles part to the same format,
			// and Write maps the format back to a builtin id.
			styles := fmt.Sprintf(`<styleSheet><fonts><font/></fonts><cellXfs><xf numFmtId="%d" fontId="0"/></cellXfs></styleSheet>`, id)
			wb := sheet.NewEmpty()
			root, err := parseXML([]byte(styles))
			if err != nil {
				t.Fatal(err)
			}
			ids := readStyles(root, wb, &colorCtx{theme: OfficeTheme})
			fmtRead := wb.Style(ids[0]).NumFmt
			if id == 0 && fmtRead != "" || id != 0 && fmtRead != got {
				t.Errorf("read numFmtId %d as %q, want %q", id, fmtRead, got)
			}
			if id > 0 && (id < 27 || id > 36) && id < 50 {
				if back := builtinIDs[got]; back != id {
					t.Errorf("format %q writes as id %d, want %d", got, back, id)
				}
			}
		})
	}
}

func TestARGBToRGB(t *testing.T) {
	tests := map[string]string{
		"FFFF0000": "FF0000", "ff00ff00": "00FF00", "000000FF": "0000FF", "FF123abc": "123ABC",
		"123456": "123456", "#AABBCC": "AABBCC", "": "", "FFF": "", "GGGGGGGG": "", "FF12345": "",
		" FFABCDEF ": "ABCDEF", "80FFFFFF": "FFFFFF",
	}
	for in, want := range tests {
		t.Run(in, func(t *testing.T) {
			if got := ARGBToRGB(in); got != want {
				t.Errorf("ARGBToRGB(%q) = %q, want %q", in, got, want)
			}
		})
	}
}

func TestApplyTint(t *testing.T) {
	// The tinted theme colours of Excel's palette (Office 2013+ theme).
	tests := []struct {
		rgb  string
		tint float64
		want string
	}{
		{"4472C4", 0.7999816888943144, "DAE3F3"},
		{"4472C4", 0.5999938962981048, "B4C7E7"},
		{"4472C4", 0.3999755851924192, "8FAADC"},
		{"4472C4", -0.249977111117893, "2F5597"},
		{"4472C4", -0.499984740745262, "203864"},
		{"FFFFFF", -0.0499893185216834, "F2F2F2"},
		{"FFFFFF", -0.249977111117893, "BFBFBF"},
		{"000000", 0.499984740745262, "808080"},
		{"000000", 0.0499893185216834, "0D0D0D"},
		{"ED7D31", 0.7999816888943144, "FBE5D6"},
		{"70AD47", -0.249977111117893, "548235"},
		{"FF0000", 0, "FF0000"},
		{"FF0000", 1, "FFFFFF"},
		{"FF0000", -1, "000000"},
		{"bad", 0.5, "bad"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s%+.2f", tt.rgb, tt.tint), func(t *testing.T) {
			got := ApplyTint(tt.rgb, tt.tint)
			if !closeColor(got, tt.want, 1) {
				t.Errorf("ApplyTint(%s, %v) = %s, want %s", tt.rgb, tt.tint, got, tt.want)
			}
		})
	}
}

// closeColor tells whether two colours differ by at most d per channel.
func closeColor(a, b string, d int) bool {
	if a == b {
		return true
	}
	var r1, g1, b1, r2, g2, b2 int
	if _, err := fmt.Sscanf(a, "%02X%02X%02X", &r1, &g1, &b1); err != nil {
		return false
	}
	if _, err := fmt.Sscanf(b, "%02X%02X%02X", &r2, &g2, &b2); err != nil {
		return false
	}
	abs := func(x int) int { return int(math.Abs(float64(x))) }
	return abs(r1-r2) <= d && abs(g1-g2) <= d && abs(b1-b2) <= d
}

func TestColorElement(t *testing.T) {
	ctx := &colorCtx{theme: OfficeTheme}
	tests := []struct{ xml, want string }{
		{`<color rgb="FFFF0000"/>`, "FF0000"},
		{`<color theme="0"/>`, "FFFFFF"},
		{`<color theme="1"/>`, "000000"},
		{`<color theme="2"/>`, "E7E6E6"},
		{`<color theme="3"/>`, "44546A"},
		{`<color theme="4"/>`, "4472C4"},
		{`<color theme="5"/>`, "ED7D31"},
		{`<color theme="6"/>`, "A5A5A5"},
		{`<color theme="7"/>`, "FFC000"},
		{`<color theme="8"/>`, "5B9BD5"},
		{`<color theme="9"/>`, "70AD47"},
		{`<color theme="10"/>`, "0563C1"},
		{`<color theme="11"/>`, "954F72"},
		{`<color theme="12"/>`, ""},
		{`<color theme="x"/>`, ""},
		{`<color indexed="8"/>`, "000000"},
		{`<color indexed="10"/>`, "FF0000"},
		{`<color indexed="17"/>`, "008000"},
		{`<color indexed="22"/>`, "C0C0C0"},
		{`<color indexed="64"/>`, "000000"},
		{`<color indexed="65"/>`, "FFFFFF"},
		{`<color indexed="66"/>`, ""},
		{`<color indexed="-1"/>`, ""},
		{`<color auto="1"/>`, ""},
		{`<color/>`, ""},
		{`<color theme="4" tint="-0.249977111117893"/>`, "2F5597"},
		{`<color rgb="FFFFFFFF" tint="-0.5"/>`, "808080"},
	}
	for _, tt := range tests {
		t.Run(tt.xml, func(t *testing.T) {
			n, err := parseXML([]byte(tt.xml))
			if err != nil {
				t.Fatal(err)
			}
			if got := ctx.color(n); !closeColor(got, tt.want, 1) && !(got == "" && tt.want == "") {
				t.Errorf("color = %q, want %q", got, tt.want)
			}
		})
	}
	// A custom indexed palette replaces the default one.
	custom := &colorCtx{indexed: []string{"111111", "222222"}}
	n, _ := parseXML([]byte(`<color indexed="1"/>`))
	if got := custom.color(n); got != "222222" {
		t.Errorf("custom palette: %q", got)
	}
	n, _ = parseXML([]byte(`<color indexed="10"/>`))
	if got := custom.color(n); got != "FF0000" {
		t.Errorf("past the custom palette: %q", got)
	}
}

func TestReadTheme(t *testing.T) {
	theme := `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:themeElements><a:clrScheme name="X">
	<a:dk1><a:sysClr val="windowText" lastClr="111111"/></a:dk1><a:lt1><a:sysClr val="window" lastClr="FEFEFE"/></a:lt1>
	<a:dk2><a:srgbClr val="1F497D"/></a:dk2><a:lt2><a:srgbClr val="EEECE1"/></a:lt2><a:accent1><a:srgbClr val="4F81BD"/></a:accent1>
	</a:clrScheme></a:themeElements></a:theme>`
	root, err := parseXML([]byte(theme))
	if err != nil {
		t.Fatal(err)
	}
	got := readTheme(root)
	want := []string{"111111", "FEFEFE", "1F497D", "EEECE1", "4F81BD", "ED7D31"}
	for i, w := range want {
		t.Run(fmt.Sprintf("slot%d", i), func(t *testing.T) {
			if got[i] != w {
				t.Errorf("theme slot %d = %s, want %s", i, got[i], w)
			}
		})
	}
	if g := readTheme(nil); len(g) != len(OfficeTheme) {
		t.Errorf("no theme: %v", g)
	}
}

func TestWidths(t *testing.T) {
	// Widths in files and the points Excel shows for them.
	tests := []struct{ width, points float64 }{
		{9.140625, 48}, {8.43, 44.25}, {10.7109375, 56.25}, {13, 68.25}, {20, 105}, {5.5, 28.5}, {0.7109375, 3.75},
		{1, 5.25}, {2, 10.5}, {12.7109375, 66.75}, {255, 1338.75}, {0, 0}, {-1, 0}, {50, 262.5},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("width%g", tt.width), func(t *testing.T) {
			if got := WidthToPoints(tt.width); math.Abs(got-tt.points) > 1e-9 {
				t.Errorf("WidthToPoints(%v) = %v, want %v", tt.width, got, tt.points)
			}
		})
	}
	// Points round-trip through a file within half a point.
	for _, pt := range []float64{0.75, 3, 5.25, 10, 15, 20.5, 30, 47.9, 48, 48.4, 64, 64.5, 72, 99.99, 100, 144, 200.25, 333.3, 500, 1000} {
		t.Run(fmt.Sprintf("points%g", pt), func(t *testing.T) {
			w := PointsToWidth(pt)
			back := WidthToPoints(w)
			if math.Abs(back-pt) > 0.375+1e-9 {
				t.Errorf("%v points -> width %v -> %v points", pt, w, back)
			}
			if w*256 != math.Trunc(w*256) {
				t.Errorf("width %v is not a multiple of 1/256", w)
			}
			// And again: stable.
			if again := WidthToPoints(PointsToWidth(back)); again != back {
				t.Errorf("not stable: %v -> %v", back, again)
			}
		})
	}
	// Every pixel width comes back.
	for px := 1.0; px <= 1785; px++ {
		if got := WidthToPoints(PointsToWidth(px * 0.75)); got != px*0.75 {
			t.Errorf("%v pixels come back as %v points", px, got)
		}
	}
	// As Excel writes them.
	for pt, w := range map[float64]float64{48: 9.140625, 64.5: 12.28125, 72: 13.7109375, 15: 2.8515625} {
		if got := PointsToWidth(pt); got != w {
			t.Errorf("PointsToWidth(%v) = %v, want %v", pt, got, w)
		}
	}
	if got := PointsToWidth(1e6); got != 255 {
		t.Errorf("widest column = %v, want 255", got)
	}
	if got := PointsToWidth(math.NaN()); got != 0 {
		t.Errorf("NaN width = %v", got)
	}
}

func TestStyleRoundTrip(t *testing.T) {
	b := func(line uint8, color string) sheet.Border { return sheet.Border{Line: line, Color: color} }
	tests := map[string]sheet.Style{
		"bold":         {Bold: true},
		"italic":       {Italic: true},
		"underline":    {Underline: true},
		"strike":       {Strike: true},
		"font":         {Font: "Arial"},
		"font escaped": {Font: `A & "B" <C>`},
		"size":         {Size: 14},
		"half size":    {Size: 10.5},
		"color":        {Color: "FF0000"},
		"lower color":  {Color: "00ff7f"},
		"fill":         {Fill: "FFFF00"},
		"white fill":   {Fill: "FFFFFF"},
		"black fill":   {Fill: "000000"},
		"left":         {HAlign: sheet.AlignLeft},
		"center":       {HAlign: sheet.AlignCenter},
		"right":        {HAlign: sheet.AlignRight},
		"fill align":   {HAlign: sheet.AlignFill},
		"justify":      {HAlign: sheet.AlignJustify},
		"top":          {VAlign: sheet.VAlignTop},
		"middle":       {VAlign: sheet.VAlignMiddle},
		"wrap":         {Wrap: true},
		"indent":       {HAlign: sheet.AlignLeft, Indent: 3},
		"numfmt":       {NumFmt: "0.000"},
		"builtin fmt":  {NumFmt: "0.00%"},
		"date fmt":     {NumFmt: "m/d/yyyy"},
		"quoted fmt":   {NumFmt: `"<"0">"`},
		"text fmt":     {NumFmt: "@"},
		"thin box":     {Left: b(1, ""), Right: b(1, ""), Top: b(1, ""), Bottom: b(1, "")},
		"medium":       {Bottom: b(sheet.BorderMedium, "")},
		"dashed":       {Bottom: b(sheet.BorderDashed, "")},
		"dotted":       {Bottom: b(sheet.BorderDotted, "")},
		"thick":        {Bottom: b(sheet.BorderThick, "")},
		"double":       {Bottom: b(sheet.BorderDouble, "")},
		"hair":         {Bottom: b(7, "")},
		"slantDashDot": {Bottom: b(13, "")},
		"border color": {Top: b(1, "FF0000"), Left: b(2, "00FF00")},
		"diagonal up":  {Diagonal: b(1, "FF0000"), DiagonalUp: true},
		"diagonals":    {Diagonal: b(sheet.BorderDashed, ""), DiagonalUp: true, DiagonalDown: true},
		"everything": {Font: "Georgia", Size: 9, Bold: true, Italic: true, Underline: true, Strike: true, Color: "123456",
			Fill: "ABCDEF", HAlign: sheet.AlignRight, VAlign: sheet.VAlignTop, Wrap: true, Indent: 1, NumFmt: "#,##0.0",
			Left: b(1, "111111"), Right: b(2, "222222"), Top: b(5, "333333"), Bottom: b(6, "444444")},
	}
	for name, st := range tests {
		t.Run(name, func(t *testing.T) {
			wb := sheet.New()
			wb.Sheets[0].Set(sheet.Addr{}, &sheet.Cell{Value: sheet.Num(1), Style: wb.StyleID(st)})
			// The same style twice shares everything.
			wb.Sheets[0].Set(sheet.Addr{Row: 1}, &sheet.Cell{Value: sheet.Num(2), Style: wb.StyleID(st)})
			got := roundTrip(t, wb)
			want := st
			want.Color = strings.ToUpper(want.Color)
			for _, a := range []sheet.Addr{{}, {Row: 1}} {
				if g := normStyle(got.CellStyle(got.Sheets[0], a)); g != normStyle(want) {
					t.Errorf("%s: got %+v, want %+v", a, g, want)
				}
			}
		})
	}
}

func roundTrip(t *testing.T, wb *sheet.Workbook) *sheet.Workbook {
	t.Helper()
	data, err := Write(wb)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read(data)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
