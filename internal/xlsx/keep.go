package xlsx

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/maussoft/sheet4win/internal/rawxml"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// Content of a file that the model does not know is kept as it is, see
// sheet.Keep.

// keptBefore and keptAfter are the children of a worksheet that are kept,
// before and after the cells, in the order in which they must be written.
var (
	keptBefore = []string{"sheetPr"}
	keptAfter1 = []string{"sheetProtection", "protectedRanges", "autoFilter"} // before the merged cells
	keptAfter2 = []string{"conditionalFormatting", "dataValidations", "hyperlinks", "printOptions", "pageMargins", "pageSetup",
		"headerFooter", "rowBreaks", "colBreaks", "ignoredErrors", "drawing", "legacyDrawing", "legacyDrawingHF", "picture"}
)

// keptViews are the attributes of a sheet view that are kept.
var keptViews = []string{"showFormulas", "showGridLines", "showRowColHeaders", "showZeros", "rightToLeft", "showOutlineSymbols",
	"zoomScale", "zoomScaleNormal"}

// defaultMargins is written when the file had none.
const defaultMargins = `<pageMargins left="0.7" right="0.7" top="0.75" bottom="0.75" header="0.3" footer="0.3"/>`

// maxKeep limits the parts kept of a file, together.
const maxKeep = 256 << 20

// lost records that saving loses something.
func (r *reader) lost(what string) {
	if !slices.Contains(r.wb.Keep.Lost, what) {
		r.wb.Keep.Lost = append(r.wb.Keep.Lost, what)
	}
}

// around gives a worksheet part without its cells: the root tag and what is
// in it.
func around(data []byte) (root, content string) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	i := bytes.Index(data, []byte("<worksheet"))
	if i < 0 {
		return "", ""
	}
	j := bytes.IndexByte(data[i:], '>')
	if j < 0 {
		return "", ""
	}
	root = string(data[i+len("<worksheet") : i+j])
	data = data[i+j+1:]
	end := bytes.LastIndex(data, []byte("</worksheet>"))
	if end < 0 {
		return "", ""
	}
	data = data[:end]
	from := bytes.Index(data, []byte("<sheetData"))
	if from < 0 {
		return root, string(data)
	}
	rest := data[from:]
	if to := bytes.LastIndex(rest, []byte("</sheetData>")); to >= 0 {
		rest = rest[to+len("</sheetData>"):]
	} else if to := bytes.IndexByte(rest, '>'); to >= 0 {
		rest = rest[to+1:]
	}
	return root, string(data[:from]) + string(rest)
}

var (
	namespaceAttr = regexp.MustCompile(`\s(xmlns:\w+|mc:Ignorable)\s*=\s*("[^"]*"|'[^']*')`)
	grouped       = regexp.MustCompile(`\soutlineLevel="[1-9]"`)
	unread        = regexp.MustCompile(`<(\w+:)?(conditionalFormatting|dataValidation|drawing|legacyDrawing|hyperlink|headerFooter|pageSetup|sheetProtection)[\s>]`)
	relAttr       = regexp.MustCompile(`\s\w+:(id|embed|link|pict|dm|lo|qs|cs)="([^"]*)"`)
)

// readKeep keeps what the model does not have of a worksheet part.
func (r *reader) readKeep(part string, s *sheet.Sheet) {
	data, err := r.p.read(part)
	if err != nil || data == nil {
		return
	}
	links := r.links(part)
	for _, l := range links {
		switch {
		case relType(l.Type, "pivotTable"):
			r.lost("pivot tables are saved as their values")
		case relType(l.Type, "slicer") || relType(l.Type, "timeline"):
			r.lost("slicers are lost")
		case relType(l.Type, "threadedComment"):
			r.lost("threads of comments become notes")
		}
	}
	if grouped.Match(data) {
		r.lost("groups of rows and columns are lost")
	}
	root, content := around(data)
	if !strings.Contains(root, `"`+nsMain+`"`) {
		// The strict form of the format, or elements with prefixes.
		if unread.Match(data) {
			r.lost("charts, pictures, rules for cells and page setup are lost")
		}
		return
	}
	nodes, err := rawxml.Parse(content)
	if err != nil {
		return
	}
	for _, m := range namespaceAttr.FindAllString(root, -1) {
		if !strings.Contains(m, "xmlns:r=") {
			s.Keep.Namespaces += m
		}
	}
	byID := map[string]sheet.Link{}
	for _, l := range links {
		byID[l.ID] = l
	}
	use := func(x string) bool {
		for _, m := range relAttr.FindAllStringSubmatch(x, -1) {
			l, ok := byID[rawxml.Unescape(m[2])]
			if !ok || !l.External && !r.keepPart(l.Target, 0) {
				return false
			}
			if !slices.Contains(s.Keep.Links, l) {
				s.Keep.Links = append(s.Keep.Links, l)
			}
		}
		return true
	}
	for _, n := range nodes {
		switch {
		case n.Name == "sheetViews":
			for _, v := range n.Kids {
				if v.Name != "sheetView" {
					continue
				}
				for _, a := range keptViews {
					if x, ok := v.Attr(a); ok {
						s.Keep.View += " " + a + `="` + rawxml.Escape(x) + `"`
						s.NoGrid = s.NoGrid || a == "showGridLines" && !isTrue(x, true)
					}
				}
				break
			}
		case n.Name == "oleObjects" || n.Name == "controls" || n.Name == "mc:AlternateContent":
			r.lost("form controls and embedded objects are lost")
		case n.Name == "extLst":
			// Extensions, such as sparklines; not those with parts.
			n.Kids = rawxml.Walk(n.Kids, func(k *rawxml.Node) bool {
				return k.Name != "ext" || !relAttr.MatchString(rawxml.String([]*rawxml.Node{k}))
			})
			if slices.ContainsFunc(n.Kids, func(k *rawxml.Node) bool { return k.Name == "ext" }) {
				s.Keep.Elements = append(s.Keep.Elements, sheet.Element{Name: n.Name, XML: rawxml.String([]*rawxml.Node{n})})
			}
		case slices.Contains(keptBefore, n.Name) || slices.Contains(keptAfter1, n.Name) || slices.Contains(keptAfter2, n.Name):
			if n.Name == "pageSetup" {
				n.DropAttr("r:id") // the settings of a printer
			}
			x := rawxml.String([]*rawxml.Node{n})
			if x == defaultMargins {
				continue
			}
			if n.Name == "hyperlinks" {
				// One link that is broken does not take the others along.
				n.Kids = rawxml.Walk(n.Kids, func(k *rawxml.Node) bool { return use(rawxml.String([]*rawxml.Node{k})) })
				x = rawxml.String([]*rawxml.Node{n})
				if !strings.Contains(x, "<hyperlink ") {
					continue
				}
			} else if !use(x) {
				r.lost("some pictures and charts are lost")
				continue
			}
			s.Keep.Elements = append(s.Keep.Elements, sheet.Element{Name: n.Name, XML: x})
		}
	}
	// Comments are linked without being named in the worksheet.
	if slices.ContainsFunc(s.Keep.Elements, func(e sheet.Element) bool { return e.Name == "legacyDrawing" }) {
		for _, l := range links {
			if relType(l.Type, "comments") && r.keepPart(l.Target, 0) {
				s.Keep.Links = append(s.Keep.Links, l)
			}
		}
	}
}

// links reads the relationships of a part, those to web pages too.
func (r *reader) links(part string) []sheet.Link {
	dir, file := path.Split(strings.TrimPrefix(part, "/"))
	root, err := r.p.xml(dir + "_rels/" + file + ".rels")
	if err != nil || root == nil {
		return nil
	}
	var out []sheet.Link
	for _, x := range root.all("Relationship") {
		l := sheet.Link{ID: x.attr("Id"), Type: x.attr("Type"), Target: x.attr("Target"), External: strings.EqualFold(x.attr("TargetMode"), "External")}
		if !l.External {
			l.Target = resolveTarget(dir, l.Target)
		}
		out = append(out, l)
	}
	return out
}

// keepPart keeps a part and those it links to.
func (r *reader) keepPart(name string, depth int) bool {
	if r.wb.Keep.Parts[name] != nil {
		return true
	}
	if depth > 8 || !strings.HasPrefix(name, "xl/") || strings.HasPrefix(name, "xl/worksheets/") || strings.HasPrefix(name, "xl/tables/") {
		return false
	}
	data, err := r.p.read(name)
	if err != nil || data == nil {
		return false
	}
	if r.kept += len(data); r.kept > maxKeep {
		r.lost("some pictures and charts are lost")
		return false
	}
	p := &sheet.Part{ContentType: r.contentType(name), Data: data}
	if p.ContentType == "" {
		return false
	}
	if r.wb.Keep.Parts == nil {
		r.wb.Keep.Parts = map[string]*sheet.Part{}
	}
	r.wb.Keep.Parts[name] = p
	for _, l := range r.links(name) {
		if l.External || r.keepPart(l.Target, depth+1) {
			p.Links = append(p.Links, l)
		}
	}
	return true
}

// contentType is the type of a part in [Content_Types].xml.
func (r *reader) contentType(name string) string {
	if r.types == nil {
		r.types = map[string]string{}
		root, err := r.p.xml("[Content_Types].xml")
		if err == nil && root != nil {
			for _, d := range root.all("Default") {
				r.types["."+strings.ToLower(d.attr("Extension"))] = d.attr("ContentType")
			}
			for _, o := range root.all("Override") {
				r.types[strings.ToLower(strings.TrimPrefix(o.attr("PartName"), "/"))] = o.attr("ContentType")
			}
		}
	}
	if t := r.types[strings.ToLower(name)]; t != "" {
		return t
	}
	if ext := strings.ToLower(path.Ext(name)); ext != ".xml" {
		return r.types[ext]
	}
	return ""
}

// readBookKeep keeps the formats of conditional formats and the theme.
func (r *reader) readBookKeep(stylesPart, themePart string) {
	if data, err := r.p.read(stylesPart); err == nil && bytes.Contains(data, []byte(`"`+nsMain+`"`)) {
		i := bytes.Index(data, []byte("<dxfs"))
		j := bytes.Index(data, []byte("</dxfs>"))
		if i >= 0 && j > i {
			x := string(data[i : j+len("</dxfs>")])
			if _, err := rawxml.Parse(x); err == nil && !strings.Contains(x, ":") {
				r.wb.Keep.Dxfs = x
			} else if err == nil {
				// Elements of extensions need namespaces that are not kept.
				n, _ := rawxml.Parse(x)
				n = rawxml.Walk(n, func(k *rawxml.Node) bool { return k.Name != "extLst" && !strings.Contains(k.Name, ":") })
				for _, k := range n {
					clean(k)
				}
				r.wb.Keep.Dxfs = rawxml.String(n)
			}
		}
	}
	if themePart != "" && len(r.links(themePart)) == 0 {
		if data, err := r.p.read(themePart); err == nil && len(data) < 1<<20 {
			r.wb.Keep.Theme = data
		}
	}
}

// clean removes attributes with a prefix.
func clean(n *rawxml.Node) {
	n.Attrs = prefixed.ReplaceAllString(n.Attrs, "")
	for _, k := range n.Kids {
		clean(k)
	}
}

var prefixed = regexp.MustCompile(`\s\w+:\w+="[^"]*"`)

// ---- writing ----

// keep writes the kept elements with these names.
func (w *writer) keep(b *strings.Builder, s *sheet.Sheet, names []string) {
	for _, name := range names {
		for _, e := range s.Keep.Elements {
			if e.Name == name {
				b.WriteString(e.XML)
			}
		}
	}
}

func hasKept(s *sheet.Sheet, name string) bool {
	return slices.ContainsFunc(s.Keep.Elements, func(e sheet.Element) bool { return e.Name == name })
}

// linksXML is a .rels part.
func linksXML(links []sheet.Link) string {
	var b strings.Builder
	b.WriteString(xmlHeader + `<Relationships xmlns="` + nsPkgRel + `">`)
	for _, l := range links {
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s" `, escAttr(l.ID), escAttr(l.Type))
		if l.External {
			fmt.Fprintf(&b, `Target="%s" TargetMode="External"/>`, escAttr(l.Target))
		} else {
			fmt.Fprintf(&b, `Target="/%s"/>`, escAttr(l.Target))
		}
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

// keptParts lists the kept parts that the sheets link to, sorted by name.
func keptParts(wb *sheet.Workbook) []string {
	seen := map[string]bool{}
	var visit func(links []sheet.Link)
	visit = func(links []sheet.Link) {
		for _, l := range links {
			if p := wb.Keep.Parts[l.Target]; !l.External && p != nil && !seen[l.Target] {
				seen[l.Target] = true
				visit(p.Links)
			}
		}
	}
	for _, s := range wb.Sheets {
		visit(s.Keep.Links)
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// relsName is the name of the part with the relationships of a part.
func relsName(name string) string {
	dir, file := path.Split(name)
	return dir + "_rels/" + file + ".rels"
}

// keptTypes gives the content types of the kept parts.
func keptTypes(wb *sheet.Workbook, names []string) string {
	var defaults, overrides strings.Builder
	done := map[string]string{"rels": "", "xml": ""}
	for _, n := range names {
		t := wb.Keep.Parts[n].ContentType
		ext := strings.TrimPrefix(strings.ToLower(path.Ext(n)), ".")
		if was, ok := done[ext]; !ok && ext != "" {
			done[ext] = t
			fmt.Fprintf(&defaults, `<Default Extension="%s" ContentType="%s"/>`, escAttr(ext), escAttr(t))
		} else if was != t {
			fmt.Fprintf(&overrides, `<Override PartName="/%s" ContentType="%s"/>`, escAttr(n), escAttr(t))
		}
	}
	if wb.Keep.Theme != nil {
		overrides.WriteString(`<Override PartName="/xl/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
	}
	return defaults.String() + overrides.String()
}
