package xlsx

import (
	"encoding/xml"
	"strings"

	"github.com/maussoft/sheet4win/internal/rawxml"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// CleanFormula makes a formula in kept content one of the model.
func CleanFormula(s string) string { return cleanFormula(s) }

func keptColors(wb *sheet.Workbook) *colorCtx {
	c := &colorCtx{theme: OfficeTheme}
	if wb.Keep.Theme != nil {
		if n, err := parseXML(wb.Keep.Theme); err == nil {
			c.theme = readTheme(n)
		}
	}
	return c
}

// Color gives the colour of a kept element such as <color theme="4"/>, as
// RRGGBB, or "" when it has none.
func Color(wb *sheet.Workbook, n *rawxml.Node) string {
	x := &node{name: "color"}
	for _, a := range []string{"rgb", "theme", "indexed", "tint", "auto"} {
		if v, ok := n.Attr(a); ok {
			x.attrs = append(x.attrs, xml.Attr{Name: xml.Name{Local: a}, Value: v})
		}
	}
	return keptColors(wb).color(x)
}

// Looks are the formats that conditional formats give to cells, by dxfId.
// What they do not set is empty.
func Looks(wb *sheet.Workbook) []sheet.Style {
	if wb.Keep.Dxfs == "" {
		return nil
	}
	root, err := parseXML([]byte(wb.Keep.Dxfs))
	if err != nil {
		return nil
	}
	colors := keptColors(wb)
	var out []sheet.Style
	for _, d := range root.all("dxf") {
		var st sheet.Style
		if f := d.child("font"); f != nil {
			on := func(name string) bool {
				n := f.child(name)
				return n != nil && n.attr("val") != "none" && isTrue(n.attr("val"), true)
			}
			st.Bold, st.Italic, st.Strike, st.Underline = on("b"), on("i"), on("strike"), on("u")
			st.Color = colors.color(f.child("color"))
		}
		// Unlike in the fills of cells the background is the colour of a solid
		// fill, and the pattern is often left out.
		if p := d.child("fill").child("patternFill"); p != nil && p.attr("patternType") != "none" {
			if st.Fill = colors.color(p.child("bgColor")); st.Fill == "" {
				st.Fill = colors.color(p.child("fgColor"))
			}
		}
		if n := d.child("numFmt"); n != nil && !strings.EqualFold(n.attr("formatCode"), "General") {
			st.NumFmt = n.attr("formatCode")
		}
		out = append(out, st)
	}
	return out
}
