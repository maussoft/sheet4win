package xlsx

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// readTables reads the tables of a worksheet part. A broken table is left
// out; formulas that refer to it keep their stored values.
func (r *reader) readTables(part string, s *sheet.Sheet) {
	rels, _ := r.p.rels(part)
	for _, rl := range rels {
		if !relType(rl.typ, "table") {
			continue
		}
		root, err := r.p.xml(rl.target)
		if err != nil || root == nil || root.name != "table" {
			continue
		}
		t := &sheet.Table{Name: root.attr("displayName"), Header: root.attr("headerRowCount") != "0"}
		if t.Name == "" {
			t.Name = root.attr("name")
		}
		if n, ok := atoi(root.attr("totalsRowCount")); ok && n > 0 {
			t.Totals = true
		}
		ref, ok := sheet.ParseRange(root.attr("ref"))
		if !ok || t.Name == "" {
			continue
		}
		t.Ref = ref
		if _, ok := t.Data(); !ok {
			continue
		}
		if _, dup := r.wb.Table(t.Name); dup != nil || s.TableAt(ref.From) != nil {
			continue
		}
		t.Filter = root.child("autoFilter") != nil
		for _, c := range root.child("tableColumns").all("tableColumn") {
			col := sheet.TableColumn{
				Name:        unescapeX(c.attr("name")),
				TotalsLabel: unescapeX(c.attr("totalsRowLabel")),
				TotalsFunc:  c.attr("totalsRowFunction"),
			}
			if f := c.child("calculatedColumnFormula"); f != nil && !isTrue(f.attr("array"), false) {
				col.Formula = cleanFormula(f.text)
			}
			t.Columns = append(t.Columns, col)
		}
		if len(t.Columns) != ref.Cols() {
			continue
		}
		for _, f := range root.child("autoFilter").all("filterColumn") {
			if i, ok := atoi(f.attr("colId")); ok && i >= 0 && i < len(t.Columns) {
				var b strings.Builder
				for _, c := range f.children {
					filterXML(&b, c)
				}
				t.Columns[i].Filter = b.String()
			}
		}
		if st := root.child("tableStyleInfo"); st != nil {
			t.Style = sheet.TableStyle{
				Name:       st.attr("name"),
				FirstCol:   isTrue(st.attr("showFirstColumn"), false),
				LastCol:    isTrue(st.attr("showLastColumn"), false),
				RowStripes: isTrue(st.attr("showRowStripes"), false),
				ColStripes: isTrue(st.attr("showColumnStripes"), false),
			}
		}
		s.Tables = append(s.Tables, t)
	}
}

// filterXML writes the criteria of a filter back. Those on colors are
// left out: they refer to formats that are not kept.
func filterXML(b *strings.Builder, n *node) {
	switch n.name {
	case "filters", "filter", "dateGroupItem", "customFilters", "customFilter", "dynamicFilter", "top10", "iconFilter":
	default:
		return
	}
	b.WriteString("<" + n.name)
	for _, a := range n.attrs {
		if a.Name.Space == "" && a.Name.Local != "xmlns" {
			b.WriteString(" " + a.Name.Local + `="` + escAttr(a.Value) + `"`)
		}
	}
	b.WriteString(">")
	for _, c := range n.children {
		filterXML(b, c)
	}
	b.WriteString("</" + n.name + ">")
}

// tableXML is the part of a table. Excel repairs a file where it differs
// from the cells, so the header names and totals follow the cells.
func (w *writer) tableXML(s *sheet.Sheet, t *sheet.Table, id int) string {
	var b strings.Builder
	b.WriteString(xmlHeader)
	fmt.Fprintf(&b, `<table xmlns="%s" id="%d" name="%s" displayName="%s" ref="%s"`, nsMain, id, escAttr(t.Name), escAttr(t.Name), t.Ref.String())
	if !t.Header {
		b.WriteString(` headerRowCount="0"`)
	}
	if t.Totals {
		b.WriteString(` totalsRowCount="1">`)
	} else {
		b.WriteString(` totalsRowShown="0">`)
	}
	if t.Filter && t.Header {
		r := t.Ref
		if t.Totals {
			r.To.Row--
		}
		b.WriteString(`<autoFilter ref="` + r.String() + `">`)
		for i, c := range t.Columns {
			if c.Filter != "" {
				fmt.Fprintf(&b, `<filterColumn colId="%d">%s</filterColumn>`, i, c.Filter)
			}
		}
		b.WriteString(`</autoFilter>`)
	}
	fmt.Fprintf(&b, `<tableColumns count="%d">`, len(t.Columns))
	for i, c := range t.Columns {
		col := t.Ref.From.Col + i
		fmt.Fprintf(&b, `<tableColumn id="%d" name="%s"`, i+1, tableAttr(c.Name))
		totals := ""
		if t.Totals {
			cell := s.Cell(sheet.Addr{Row: t.Ref.To.Row, Col: col})
			switch {
			case cell == nil:
			case cell.Formula != "":
				if fn := c.TotalsFunc; fn != "" && fn != "none" && fn != "custom" && strings.HasPrefix(strings.ToUpper(cell.Formula), "SUBTOTAL(") {
					b.WriteString(` totalsRowFunction="` + escAttr(fn) + `"`)
				} else {
					b.WriteString(` totalsRowFunction="custom"`)
					totals = `<totalsRowFormula>` + escText(w.formula(cell.Formula)) + `</totalsRowFormula>`
				}
			case cell.Value.Kind == sheet.Text && cell.Value.Str != "":
				b.WriteString(` totalsRowLabel="` + tableAttr(cell.Value.Str) + `"`)
			}
		}
		calc := ""
		if c.Formula != "" {
			calc = `<calculatedColumnFormula>` + escText(w.formula(c.Formula)) + `</calculatedColumnFormula>`
		}
		if calc+totals == "" {
			b.WriteString(`/>`)
		} else {
			b.WriteString(`>` + calc + totals + `</tableColumn>`)
		}
	}
	b.WriteString(`</tableColumns>`)
	if st := t.Style; st != (sheet.TableStyle{}) {
		b.WriteString(`<tableStyleInfo`)
		if st.Name != "" {
			b.WriteString(` name="` + escAttr(st.Name) + `"`)
		}
		bit := func(on bool) string { return strconv.Itoa(map[bool]int{true: 1}[on]) }
		b.WriteString(` showFirstColumn="` + bit(st.FirstCol) + `" showLastColumn="` + bit(st.LastCol) +
			`" showRowStripes="` + bit(st.RowStripes) + `" showColumnStripes="` + bit(st.ColStripes) + `"/>`)
	}
	b.WriteString(`</table>`)
	return b.String()
}

// tableAttr is text of a cell in an attribute, with line breaks as Excel
// writes them there.
func tableAttr(s string) string {
	return escAttr(strings.NewReplacer("\n", "_x000a_", "\r", "_x000d_").Replace(escapeX(s)))
}
