// Package rules applies what an Excel file says about cells besides their
// contents: conditional formats, data validation, links and notes. It reads
// them from the content that is kept of the file (sheet.Keep).
package rules

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/rawxml"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

// Rules are the rules of one sheet. They remember results: make new ones when
// the workbook has changed.
type Rules struct {
	e     *formula.Engine
	si    int
	s     *sheet.Sheet
	conds []*cond
	valid []*Validation
	links []link
	notes map[sheet.Addr]string
	looks map[sheet.Addr]Look
}

// Look is what conditional formats change about a cell.
type Look struct {
	Style     sheet.Style // only what is set counts
	Bar       float64     // the part of the cell that a data bar fills
	BarColor  string
	Icon      Icon // a symbol before the value
	IconColor string
	HideValue bool
}

// Icon is the shape of a symbol.
type Icon int

const (
	NoIcon Icon = iota
	Dot
	Up
	Right
	Down
)

type cond struct {
	area     []sheet.Range
	node     *rawxml.Node
	typ      string
	formulas []string
	style    sheet.Style
	priority int
	stop     bool
	scale    *rawxml.Node // colorScale, dataBar or iconSet
	stops    []float64
	colors   []string

	ready bool
	nums  []float64 // sorted
	count map[string]int
}

type link struct {
	area   sheet.Range
	target string // a web page
	place  string // a place in the workbook
}

// New reads the rules of sheet si.
func New(e *formula.Engine, si int) *Rules {
	r := &Rules{e: e, si: si, s: e.WB.Sheets[si], notes: map[sheet.Addr]string{}, looks: map[sheet.Addr]Look{}}
	var styles []sheet.Style
	for _, el := range r.s.Keep.Elements {
		switch el.Name {
		case "conditionalFormatting", "dataValidations", "hyperlinks":
		default:
			continue
		}
		nodes, err := rawxml.Parse(el.XML)
		if err != nil || len(nodes) == 0 {
			continue
		}
		root := nodes[0]
		switch el.Name {
		case "conditionalFormatting":
			if styles == nil {
				styles = xlsx.Looks(e.WB)
			}
			for _, k := range named(root, "cfRule") {
				r.readCond(areaOf(root), k, styles)
			}
		case "dataValidations":
			for _, k := range named(root, "dataValidation") {
				r.readValidation(k)
			}
		case "hyperlinks":
			for _, k := range named(root, "hyperlink") {
				ref, _ := k.Attr("ref")
				l := link{}
				var ok bool
				if l.area, ok = sheet.ParseRange(ref); !ok {
					continue
				}
				l.place, _ = k.Attr("location")
				if id, ok := k.Attr("r:id"); ok {
					for _, x := range r.s.Keep.Links {
						if x.ID == id {
							l.target = x.Target
						}
					}
				}
				r.links = append(r.links, l)
			}
		}
	}
	sort.SliceStable(r.conds, func(i, j int) bool { return r.conds[i].priority < r.conds[j].priority })
	for _, l := range r.s.Keep.Links {
		if p := e.WB.Keep.Parts[l.Target]; p != nil && strings.HasSuffix(l.Type, "/comments") {
			r.readNotes(string(p.Data))
		}
	}
	return r
}

func named(n *rawxml.Node, name string) []*rawxml.Node {
	var out []*rawxml.Node
	for _, k := range n.Kids {
		if k.Name != "" && k.Local() == name {
			out = append(out, k)
		}
	}
	return out
}

func areaOf(n *rawxml.Node) []sheet.Range {
	s, _ := n.Attr("sqref")
	var out []sheet.Range
	for _, f := range strings.Fields(s) {
		if a, ok := sheet.ParseRange(f); ok {
			out = append(out, a)
		}
	}
	return out
}

func contains(area []sheet.Range, a sheet.Addr) bool {
	return slices.ContainsFunc(area, func(r sheet.Range) bool { return r.Contains(a) })
}

func attr(n *rawxml.Node, name, def string) string {
	if v, ok := n.Attr(name); ok {
		return v
	}
	return def
}

func yes(n *rawxml.Node, name string, def bool) bool {
	v, ok := n.Attr(name)
	if !ok {
		return def
	}
	return v == "1" || v == "true"
}

func (r *Rules) readNotes(xml string) {
	nodes, err := rawxml.Parse(xml)
	if err != nil {
		return
	}
	rawxml.Walk(nodes, func(n *rawxml.Node) bool {
		if n.Local() == "comment" {
			ref, _ := n.Attr("ref")
			if a, ok := sheet.ParseAddr(ref); ok {
				var b strings.Builder
				rawxml.Walk(n.Kids, func(k *rawxml.Node) bool {
					if s, ok := k.Content(); ok && k.Local() == "t" {
						b.WriteString(s)
					}
					return k.Local() != "rPh"
				})
				r.notes[a] = b.String()
			}
		}
		return true
	})
}

// Note is the note (comment) at a cell, "" when there is none.
func (r *Rules) Note(a sheet.Addr) string { return r.notes[a] }

// Link gives what a click on a cell opens: a web page, or a place in the
// workbook such as "Sheet2!A1".
func (r *Rules) Link(a sheet.Addr) (target, place string) {
	if c := r.s.Cell(a); c != nil && c.Formula != "" {
		if arg := formula.LinkArg(c.Formula); arg != "" {
			t := r.e.Eval(r.si, a, arg).String()
			if strings.HasPrefix(t, "#") {
				return "", t[1:]
			}
			return t, ""
		}
	}
	for _, l := range r.links {
		if l.area.Contains(a) {
			return l.target, l.place
		}
	}
	return "", ""
}

// ---- conditional formats ----

func (r *Rules) readCond(area []sheet.Range, n *rawxml.Node, styles []sheet.Style) {
	if len(area) == 0 {
		return
	}
	c := &cond{area: area, node: n, typ: attr(n, "type", ""), stop: yes(n, "stopIfTrue", false)}
	c.priority, _ = strconv.Atoi(attr(n, "priority", "0"))
	if i, err := strconv.Atoi(attr(n, "dxfId", "")); err == nil && i >= 0 && i < len(styles) {
		c.style = styles[i]
	}
	for _, f := range named(n, "formula") {
		if s, ok := f.Content(); ok {
			c.formulas = append(c.formulas, xlsx.CleanFormula(s))
		}
	}
	for _, k := range n.Kids {
		if k.Name == "colorScale" || k.Name == "dataBar" || k.Name == "iconSet" {
			c.scale = k
			for _, x := range named(k, "color") {
				c.colors = append(c.colors, xlsx.Color(r.e.WB, x))
			}
		}
	}
	r.conds = append(r.conds, c)
}

// Look is how conditional formats show a cell; false when they do nothing.
func (r *Rules) Look(a sheet.Addr) (Look, bool) {
	if len(r.conds) == 0 {
		return Look{}, false
	}
	l, ok := r.looks[a]
	if !ok {
		l = r.look(a)
		r.looks[a] = l
	}
	return l, l != Look{}
}

func (r *Rules) look(a sheet.Addr) Look {
	var l Look
	v := r.s.Value(a)
	for _, c := range r.conds {
		if !contains(c.area, a) {
			continue
		}
		if c.scale != nil {
			r.scaled(c, v, &l)
			continue
		}
		if !r.holds(c, a, v) {
			continue
		}
		// The first rule that sets something wins.
		s, t := &l.Style, c.style
		if s.Fill == "" {
			s.Fill = t.Fill
		}
		if s.Color == "" {
			s.Color = t.Color
		}
		if s.NumFmt == "" {
			s.NumFmt = t.NumFmt
		}
		s.Bold, s.Italic = s.Bold || t.Bold, s.Italic || t.Italic
		s.Strike, s.Underline = s.Strike || t.Strike, s.Underline || t.Underline
		if c.stop {
			break
		}
	}
	return l
}

// at gives formula i of a rule for a cell: it is written for the first cell
// of the area.
func at(formulas []string, i int, area []sheet.Range, a sheet.Addr) string {
	if i >= len(formulas) {
		return ""
	}
	from := area[0].From
	return formula.Shift(formulas[i], a.Row-from.Row, a.Col-from.Col)
}

func (r *Rules) isTrue(a sheet.Addr, src string) bool {
	if src == "" {
		return false
	}
	v := r.e.EvalAs(r.si, a, src, sheet.Fixed)
	return (v.Kind == sheet.Bool || v.Kind == sheet.Number) && v.Num != 0
}

// compared tells whether left compares to one or two formulas as op says.
func (r *Rules) compared(a sheet.Addr, left, op, f1, f2 string) bool {
	f1, f2 = "("+f1+")", "("+f2+")"
	switch op {
	case "between":
		return r.isTrue(a, "AND("+left+">="+f1+","+left+"<="+f2+")")
	case "notBetween":
		return r.isTrue(a, "OR("+left+"<"+f1+","+left+">"+f2+")")
	}
	sign := map[string]string{"equal": "=", "notEqual": "<>", "greaterThan": ">", "lessThan": "<", "greaterThanOrEqual": ">=", "lessThanOrEqual": "<="}[op]
	return sign != "" && r.isTrue(a, left+sign+f1)
}

func (r *Rules) holds(c *cond, a sheet.Addr, v sheet.Value) bool {
	switch c.typ {
	case "cellIs":
		return r.compared(a, a.String(), attr(c.node, "operator", ""), at(c.formulas, 0, c.area, a), at(c.formulas, 1, c.area, a))
	case "top10", "aboveAverage":
		r.collect(c)
		if v.Kind != sheet.Number || len(c.nums) == 0 {
			return false
		}
		if c.typ == "top10" {
			n, _ := strconv.Atoi(attr(c.node, "rank", "10"))
			if yes(c.node, "percent", false) {
				n = len(c.nums) * n / 100
			}
			n = min(max(n, 1), len(c.nums))
			if yes(c.node, "bottom", false) {
				return v.Num <= c.nums[n-1]
			}
			return v.Num >= c.nums[len(c.nums)-n]
		}
		mean, dev := 0.0, 0.0
		for _, x := range c.nums {
			mean += x / float64(len(c.nums))
		}
		above := yes(c.node, "aboveAverage", true)
		if k, _ := strconv.Atoi(attr(c.node, "stdDev", "0")); k > 0 && len(c.nums) > 1 {
			for _, x := range c.nums {
				dev += (x - mean) * (x - mean)
			}
			dev = math.Sqrt(dev/float64(len(c.nums)-1)) * float64(k)
			if !above {
				dev = -dev
			}
		}
		limit := mean + dev
		if v.Num == limit {
			return yes(c.node, "equalAverage", false)
		}
		return above == (v.Num > limit)
	case "duplicateValues", "uniqueValues":
		if v.Kind == sheet.Empty {
			return false
		}
		r.collect(c)
		return (c.count[key(v)] > 1) == (c.typ == "duplicateValues")
	}
	// The other types, such as containsText, have a formula too.
	return r.isTrue(a, at(c.formulas, 0, c.area, a))
}

func key(v sheet.Value) string { return strconv.Itoa(int(v.Kind)) + strings.ToLower(v.String()) }

// collect gathers the values in the area of a rule.
func (r *Rules) collect(c *cond) {
	if c.ready {
		return
	}
	c.ready, c.count = true, map[string]int{}
	for _, a := range r.s.ShownAddrs() {
		if !contains(c.area, a) {
			continue
		}
		v := r.s.Value(a)
		if v.Kind == sheet.Number {
			c.nums = append(c.nums, v.Num)
		}
		if v.Kind != sheet.Empty {
			c.count[key(v)]++
		}
	}
	sort.Float64s(c.nums)
	if c.scale == nil || len(c.nums) == 0 {
		return
	}
	lo, hi := c.nums[0], c.nums[len(c.nums)-1]
	for _, p := range named(c.scale, "cfvo") {
		val := attr(p, "val", "0")
		x := r.e.Eval(r.si, c.area[0].From, xlsx.CleanFormula(val)).Num
		switch attr(p, "type", "") {
		case "min":
			x = lo
		case "max":
			x = hi
		case "percent":
			x = lo + (hi-lo)*x/100
		case "percentile":
			f := float64(len(c.nums)-1) * min(max(x, 0), 100) / 100
			i := int(f)
			x = c.nums[i]
			if i+1 < len(c.nums) {
				x += (c.nums[i+1] - x) * (f - float64(i))
			}
		}
		c.stops = append(c.stops, x)
	}
}

// scaled does colour scales, data bars and icons.
func (r *Rules) scaled(c *cond, v sheet.Value, l *Look) {
	r.collect(c)
	if v.Kind != sheet.Number || len(c.stops) < 2 {
		return
	}
	last := len(c.stops) - 1
	switch c.scale.Name {
	case "colorScale":
		if l.Style.Fill != "" || len(c.colors) != len(c.stops) {
			return
		}
		i := 0
		for i < last-1 && v.Num > c.stops[i+1] {
			i++
		}
		f := 0.0
		if d := c.stops[i+1] - c.stops[i]; d > 0 {
			f = min(max((v.Num-c.stops[i])/d, 0), 1)
		}
		l.Style.Fill = blend(c.colors[i], c.colors[i+1], f)
	case "dataBar":
		if l.BarColor != "" || len(c.colors) == 0 {
			return
		}
		f := 1.0
		if d := c.stops[1] - c.stops[0]; d > 0 {
			f = min(max((v.Num-c.stops[0])/d, 0), 1)
		}
		lo, _ := strconv.ParseFloat(attr(c.scale, "minLength", "10"), 64)
		hi, _ := strconv.ParseFloat(attr(c.scale, "maxLength", "90"), 64)
		l.Bar, l.BarColor = (lo+(hi-lo)*f)/100, c.colors[0]
		l.HideValue = l.HideValue || !yes(c.scale, "showValue", true)
	case "iconSet":
		i := 0
		for j, p := range named(c.scale, "cfvo") {
			if v.Num > c.stops[j] || v.Num == c.stops[j] && yes(p, "gte", true) {
				i = j
			}
		}
		if yes(c.scale, "reverse", false) {
			i = last - i
		}
		part := float64(i) / float64(last)
		set := attr(c.scale, "iconSet", "3TrafficLights1")
		l.Icon = Dot
		if strings.Contains(set, "Arrows") {
			l.Icon = Right
			if part < 0.5 {
				l.Icon = Down
			} else if part > 0.5 {
				l.Icon = Up
			}
		}
		l.IconColor = "FFC000"
		if part < 0.5 {
			l.IconColor = "D65532"
		} else if part > 0.5 {
			l.IconColor = "68A490"
		}
		if strings.HasSuffix(set, "Gray") {
			l.IconColor = "808080"
		}
		l.HideValue = l.HideValue || !yes(c.scale, "showValue", true)
	}
}

func blend(a, b string, f float64) string {
	x, err := strconv.ParseUint(a, 16, 32)
	y, err2 := strconv.ParseUint(b, 16, 32)
	if err != nil || err2 != nil {
		return a
	}
	var out uint64
	for s := 16; s >= 0; s -= 8 {
		p, q := float64(x>>s&255), float64(y>>s&255)
		out |= uint64(math.Round(p+(q-p)*f)) << s
	}
	t := strings.ToUpper(strconv.FormatUint(out, 16))
	return strings.Repeat("0", 6-len(t)) + t
}
