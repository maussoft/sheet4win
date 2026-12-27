package edit

import (
	"path"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/rawxml"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// The content of an Excel file that is kept as it is (sheet.Keep) has
// ranges, positions and formulas, which follow the cells like everything
// else.

// keptChange tells what happens to the kept content of a sheet. Each function
// may be nil; the ones with a bool give false for what is gone.
type keptChange struct {
	formula func(own, src string) string
	area    func(r sheet.Range) (sheet.Range, bool)
	// edge moves the row or column where a picture or a page starts or ends.
	edge func(rows bool, i int) int
}

// changeKept applies a change to the kept content. formulas are changed on
// all sheets, the rest on sheet s.
func (d *Doc) changeKept(s *sheet.Sheet, ch keptChange) {
	parts := map[string]bool{}
	for _, x := range d.WB.Sheets {
		c := ch
		if x != s {
			if ch.formula == nil {
				continue
			}
			c = keptChange{formula: ch.formula}
		}
		out := x.Keep.Elements[:0:0]
		for _, e := range x.Keep.Elements {
			if xml, ok := rewriteKept(e.XML, x.Name, c); ok {
				out = append(out, sheet.Element{Name: e.Name, XML: xml})
			}
		}
		x.Keep.Elements = out
		var visit func(links []sheet.Link)
		visit = func(links []sheet.Link) {
			for _, l := range links {
				p := d.WB.Keep.Parts[l.Target]
				if l.External || p == nil || parts[l.Target] {
					continue
				}
				parts[l.Target] = true
				if strings.HasSuffix(l.Target, ".xml") || strings.HasSuffix(l.Target, ".vml") {
					if xml, ok := rewriteKept(string(p.Data), x.Name, c); ok && xml != string(p.Data) {
						d.WB.Keep.Parts[l.Target] = &sheet.Part{ContentType: p.ContentType, Data: []byte(xml), Links: p.Links}
					}
				}
				visit(p.Links)
			}
		}
		visit(x.Keep.Links)
	}
}

// rewriteKept changes a piece of XML; false when nothing of it is left. What
// does not parse stays as it is.
func rewriteKept(xml, own string, ch keptChange) (string, bool) {
	nodes, err := rawxml.Parse(xml)
	if err != nil {
		return xml, true
	}
	changed := false
	areas := func(list string) (string, bool) {
		var out []string
		for _, f := range strings.Fields(list) {
			r, ok := sheet.ParseRange(f)
			if !ok {
				return list, true
			}
			if r, ok = ch.area(r); ok {
				out = append(out, r.String())
			}
		}
		return strings.Join(out, " "), len(out) > 0
	}
	number := func(n *rawxml.Node, rows bool) {
		if s, ok := n.Content(); ok {
			if i, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				if j := ch.edge(rows, i); j != i {
					n.SetContent(strconv.Itoa(j))
					changed = true
				}
			}
		}
	}
	var visit func(n *rawxml.Node) bool
	visit = func(n *rawxml.Node) bool {
		if ch.formula != nil {
			switch n.Local() {
			case "formula", "formula1", "formula2", "f":
				if s, ok := n.Content(); ok && s != "" {
					if t := ch.formula(own, s); t != s {
						n.SetContent(t)
						changed = true
					}
				}
			case "hyperlink":
				if s, ok := n.Attr("location"); ok {
					if t := ch.formula(own, s); t != s {
						n.SetAttr("location", t)
						changed = true
					}
				}
			}
		}
		if ch.area != nil {
			for _, a := range []string{"sqref", "ref"} {
				if s, ok := n.Attr(a); ok {
					t, left := areas(s)
					if !left {
						changed = true
						return false
					}
					if t != s {
						n.SetAttr(a, t)
						changed = true
					}
				}
			}
			if n.Local() == "sqref" {
				if s, ok := n.Content(); ok {
					t, left := areas(s)
					if left && t != s {
						n.SetContent(t)
						changed = true
					}
				}
			}
			// A rule of an extension has its range in an element.
			if l := n.Local(); l == "conditionalFormatting" || l == "dataValidation" || l == "sparkline" {
				for _, k := range n.Kids {
					if k.Name != "" && k.Local() == "sqref" {
						if s, ok := k.Content(); ok {
							if _, left := areas(s); !left {
								changed = true
								return false
							}
						}
					}
				}
			}
			// The box of a comment, with the cell it belongs to.
			if n.Name == "v:shape" {
				at, gone := sheet.Addr{Row: -1, Col: -1}, false
				rawxml.Walk(n.Kids, func(k *rawxml.Node) bool {
					if s, ok := k.Content(); ok && (k.Name == "x:Row" || k.Name == "x:Column") {
						i, err := strconv.Atoi(strings.TrimSpace(s))
						if err == nil && k.Name == "x:Row" {
							at.Row = i
						} else if err == nil {
							at.Col = i
						}
					}
					return true
				})
				if at.Row >= 0 && at.Col >= 0 {
					r, ok := ch.area(sheet.Range{From: at, To: at})
					gone = !ok
					rawxml.Walk(n.Kids, func(k *rawxml.Node) bool {
						if k.Name == "x:Row" && r.From.Row != at.Row {
							k.SetContent(strconv.Itoa(r.From.Row))
							changed = true
						}
						if k.Name == "x:Column" && r.From.Col != at.Col {
							k.SetContent(strconv.Itoa(r.From.Col))
							changed = true
						}
						return true
					})
				}
				if gone {
					changed = true
					return false
				}
			}
		}
		if ch.edge != nil {
			switch n.Name {
			case "xdr:row":
				number(n, true)
			case "xdr:col":
				number(n, false)
			case "x:Anchor": // column, offset, row, offset, twice
				if s, ok := n.Content(); ok {
					f := strings.Split(s, ",")
					for i := 0; len(f) == 8 && i < 8; i += 2 {
						if v, err := strconv.Atoi(strings.TrimSpace(f[i])); err == nil {
							f[i] = " " + strconv.Itoa(ch.edge(i%4 == 2, v))
						}
					}
					if t := strings.TrimPrefix(strings.Join(f, ","), " "); t != strings.TrimSpace(s) {
						n.SetContent(t)
						changed = true
					}
				}
			case "rowBreaks", "colBreaks":
				for _, k := range n.Kids {
					if s, ok := k.Attr("id"); ok {
						if i, err := strconv.Atoi(s); err == nil {
							k.SetAttr("id", strconv.Itoa(ch.edge(n.Name == "rowBreaks", i)))
							changed = true
						}
					}
				}
			}
		}
		return true
	}
	out := rawxml.Walk(nodes, visit)
	if !changed {
		return xml, true
	}
	// Lists that became empty go too.
	left := false
	for _, n := range out {
		if n.Name == "" {
			left = left || strings.TrimSpace(n.Text) != ""
			continue
		}
		empty := (n.Name == "hyperlinks" || n.Name == "dataValidations" || n.Name == "protectedRanges" || n.Name == "ignoredErrors") &&
			!hasElement(n.Kids)
		left = left || !empty
		if n.Name == "dataValidations" {
			c := 0
			for _, k := range n.Kids {
				if k.Name != "" {
					c++
				}
			}
			n.SetAttr("count", strconv.Itoa(c))
		}
	}
	return rawxml.String(out), left
}

func hasElement(nodes []*rawxml.Node) bool {
	for _, n := range nodes {
		if n.Name != "" {
			return true
		}
	}
	return false
}

// insertInKept adjusts the kept content for n rows or columns inserted at at
// of sheet s (deleted for n < 0). The formulas are done by eachFormula.
func (d *Doc) insertInKept(s *sheet.Sheet, axis formula.Axis, at, n, limit int) {
	d.changeKept(s, keptChange{
		area: func(r sheet.Range) (sheet.Range, bool) {
			lo, hi := &r.From.Row, &r.To.Row
			if axis == formula.Cols {
				lo, hi = &r.From.Col, &r.To.Col
			}
			if *lo == 0 && *hi == limit-1 {
				return r, true // a whole column or row
			}
			ok := shiftSpan(lo, hi, at, n, limit)
			return r, ok
		},
		edge: func(rows bool, i int) int {
			if rows != (axis == formula.Rows) || i < at {
				return i
			}
			return min(max(i+n, at), limit-1)
		},
	})
}

// copyKept gives a copy of a sheet drawings and comments of its own: two
// sheets may not share them.
func (d *Doc) copyKept(s *sheet.Sheet) {
	names := map[string]string{}
	var copyLinks func(links []sheet.Link) []sheet.Link
	copyLinks = func(links []sheet.Link) []sheet.Link {
		out := append([]sheet.Link(nil), links...)
		for i, l := range out {
			p := d.WB.Keep.Parts[l.Target]
			if l.External || p == nil || strings.HasPrefix(l.Target, "xl/media/") {
				continue
			}
			name := names[l.Target]
			if name == "" {
				ext := path.Ext(l.Target)
				base := strings.TrimRight(strings.TrimSuffix(l.Target, ext), "0123456789")
				for n := 1; ; n++ {
					name = base + strconv.Itoa(n) + ext
					if d.WB.Keep.Parts[name] == nil {
						break
					}
				}
				names[l.Target] = name
				d.WB.Keep.Parts[name] = p // reserved
				d.WB.Keep.Parts[name] = &sheet.Part{ContentType: p.ContentType, Data: p.Data, Links: copyLinks(p.Links)}
			}
			out[i].Target = name
		}
		return out
	}
	s.Keep.Links = copyLinks(s.Keep.Links)
}

// onlyKept changes the formulas in the kept content of one sheet.
func (d *Doc) onlyKept(s *sheet.Sheet, f func(src string) string) {
	d.changeKept(nil, keptChange{formula: func(own, src string) string {
		if own != s.Name {
			return src
		}
		return f(src)
	}})
}
