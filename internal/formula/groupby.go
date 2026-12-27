package formula

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// groupAxis is the rows or the columns of GROUPBY and PIVOTBY: the fields
// to group by and the lines of the result.
type groupAxis struct {
	fields *array // nil when left out
	depth  int    // of the totals: 1 grand, 2 and more also subtotals, negative at the top
	order  []int
	table  bool // sort by the fields apart, not within the fields before
	lines  []groupLine
}

// groupLine is a row or column of the result: a group, or the total of
// the groups that start with key.
type groupLine struct {
	key   []sheet.Value
	total bool
	recs  []int // the records in it
}

// groupFn is a function to aggregate with, and its label.
type groupFn struct {
	fn    *lambda
	label sheet.Value
}

func (x *groupAxis) width() int {
	if x.fields == nil {
		return 0
	}
	return x.fields.cols
}

func groupKey(v sheet.Value) string {
	return strconv.Itoa(int(v.Kind)) + foldCase(v.String()) + "\x00"
}

// build makes the lines from the records that count. measure gives value i
// (from 0) of a set of records, to sort by.
func (x *groupAxis) build(recs []int, measures int, measure func(recs []int, i int) sheet.Value) *sheet.Value {
	n := x.width()
	if n == 0 {
		x.lines = []groupLine{{recs: recs}}
		return nil
	}
	bad := sheet.Err(sheet.ErrValue)
	levels := max(x.depth, -x.depth)
	if levels > 1 && (levels > n || x.table) {
		return &bad
	}
	for _, o := range x.order {
		if o == 0 || max(o, -o) > n+measures {
			return &bad
		}
	}
	type node struct {
		groupLine
		subs   []*node
		sortBy map[int]sheet.Value
	}
	newNode := func(key []sheet.Value) *node {
		return &node{groupLine: groupLine{key: key}, sortBy: map[int]sheet.Value{}}
	}
	value := func(g *node, i int) sheet.Value {
		v, ok := g.sortBy[i]
		if !ok {
			v = measure(g.recs, i)
			g.sortBy[i] = v
		}
		return v
	}
	root := newNode(nil)
	at := map[string]*node{}
	for _, r := range recs {
		g, k := root, ""
		g.recs = append(g.recs, r)
		for j := range n {
			v := x.fields.at(r, j)
			k += groupKey(v)
			sub := at[k]
			if sub == nil {
				sub = newNode(append(g.key[:j:j], v))
				at[k] = sub
				g.subs = append(g.subs, sub)
			}
			sub.recs = append(sub.recs, r)
			g = sub
		}
	}
	// less compares two groups by the fields from..to and the values.
	less := func(a, b *node, from, to int) bool {
		by := func(o int) int {
			i := max(o, -o) - 1
			r := 0
			if i >= n {
				r = sortCompare(value(a, i-n), value(b, i-n))
			} else if i >= from && i < to {
				r = sortCompare(a.key[i], b.key[i])
			}
			if o < 0 {
				return -r
			}
			return r
		}
		for _, o := range x.order {
			if r := by(o); r != 0 {
				return r < 0
			}
		}
		for i := from; i < to; i++ {
			if r := by(i + 1); r != 0 {
				return r < 0
			}
		}
		return false
	}
	add := func(g *node, total bool) {
		g.total = total
		x.lines = append(x.lines, g.groupLine)
	}
	if x.depth < 0 {
		add(root, true)
	}
	var walk func(g *node, level int)
	walk = func(g *node, level int) {
		if level == n {
			add(g, false)
			return
		}
		sort.SliceStable(g.subs, func(i, j int) bool { return less(g.subs[i], g.subs[j], level, level+1) })
		for _, s := range g.subs {
			sum := level+1 < n && level+1 < levels
			if sum && x.depth < 0 {
				add(s, true)
			}
			walk(s, level+1)
			if sum && x.depth > 0 {
				add(s, true)
			}
		}
	}
	if x.table {
		var leaves []*node
		var find func(g *node)
		find = func(g *node) {
			if len(g.key) == n {
				leaves = append(leaves, g)
			}
			for _, s := range g.subs {
				find(s)
			}
		}
		find(root)
		sort.SliceStable(leaves, func(i, j int) bool { return less(leaves[i], leaves[j], 0, n) })
		for _, g := range leaves {
			add(g, false)
		}
	} else {
		walk(root, 0)
	}
	if x.depth > 0 {
		add(root, true)
	}
	return nil
}

// label is what line l shows for field i: totals have empty text for the
// fields they add up.
func (x *groupAxis) label(l groupLine, i int) sheet.Value {
	switch {
	case i < len(l.key):
		return emptyToZero(l.key[i])
	case i > 0:
		return sheet.Str("")
	case x.depth > 1 || x.depth < -1:
		return sheet.Str("Grand Total")
	}
	return sheet.Str("Total")
}

// groupFns reads the function argument: a function, or several of them in
// HSTACK (side by side) or VSTACK (below each other), perhaps with a row or
// column of labels.
func (c *ctx) groupFns(n Node) (fns []groupFn, down bool, bad val) {
	stack := func(n Node) (*callNode, bool) {
		call, ok := n.(*callNode)
		return call, ok && (call.name == "HSTACK" || call.name == "VSTACK") && len(call.args) > 0
	}
	one := func(n Node) bool {
		fn, err := c.fnArg(n)
		if fn == nil {
			bad = err
			return false
		}
		label := "CUSTOM"
		if name, ok := n.(*nameNode); ok {
			label = strings.ToUpper(name.name)
		}
		fns = append(fns, groupFn{fn, sheet.Str(label)})
		return true
	}
	outer, ok := stack(n)
	if !ok {
		one(n)
		return fns, false, bad
	}
	list := outer
	var labels []sheet.Value
	if inner, ok := stack(outer.args[0]); ok && inner.name != outer.name && len(outer.args) == 2 {
		list = inner
		v := c.eval(outer.args[1])
		if v.isErr() {
			return nil, false, v
		}
		labels = c.values(v)
	}
	for _, a := range list.args {
		if !one(a) {
			return nil, false, bad
		}
	}
	if labels != nil {
		if len(labels) != len(fns) {
			return nil, false, errv(sheet.ErrValue)
		}
		for i := range fns {
			fns[i].label = emptyToZero(labels[i])
		}
	}
	return fns, list.name == "VSTACK", bad
}

// groupArgs are the arguments of GROUPBY and PIVOTBY.
type groupArgs struct {
	rows, cols groupAxis
	values     val
	fn         Node
	headers    val
	filter     val
	relative   int
}

func (c *ctx) group(g groupArgs) val {
	fail := errv(sheet.ErrValue)
	if g.values.isErr() {
		return g.values
	}
	values := c.toArray(g.values)
	n := values.rows
	for _, x := range []*groupAxis{&g.rows, &g.cols} {
		if x.fields != nil && x.fields.rows != n {
			return fail
		}
	}
	if g.rows.fields == nil && g.cols.fields == nil {
		return fail
	}
	fns, down, bad := c.groupFns(g.fn)
	if len(fns) == 0 {
		return bad
	}

	// The headers of the fields: 1 there are but not shown, 2 made up, 3
	// there are and shown. By default text above a number is a header.
	mode, err := c.optInt([]val{g.headers}, 0, -1)
	if err != nil {
		return scalar(*err)
	}
	if mode < -1 || mode > 3 {
		return fail
	}
	has, show := mode == 1 || mode == 3, mode >= 2
	if mode == -1 && n > 1 && values.at(0, 0).Kind == sheet.Text && values.at(1, 0).Kind == sheet.Number {
		has = true
		// Shown when the columns have more than one level.
		levels := g.cols.width()
		if len(fns) > 1 && !down {
			levels++
		}
		show = levels > 1
	}
	title := func(a *array, j int, name string) sheet.Value {
		if has {
			return emptyToZero(a.at(0, j))
		}
		return sheet.Str(name + " " + strconv.Itoa(j+1))
	}

	var recs []int
	var filter *array
	if !isMissing(g.filter) {
		if g.filter.isErr() {
			return g.filter
		}
		if filter = c.toArray(g.filter); len(filter.v) != n {
			return fail
		}
	}
	for r := range n {
		if r == 0 && has {
			continue
		}
		if filter != nil {
			ok, err := toBool(filter.v[r])
			if err != nil {
				return scalar(*err)
			}
			if !ok {
				continue
			}
		}
		recs = append(recs, r)
	}
	if len(recs) == 0 {
		return errv(sheet.ErrCalc)
	}

	// The measures: every value column for a function, or when there are as
	// many functions as columns a function for each column.
	type measure struct{ fn, col int }
	var across []measure // side by side
	lines := 1           // rows for each group
	switch {
	case down && len(fns) > 1:
		lines = len(fns)
		for j := range values.cols {
			across = append(across, measure{0, j})
		}
	case len(fns) == 1:
		for j := range values.cols {
			across = append(across, measure{0, j})
		}
	case values.cols == 1:
		for i := range fns {
			across = append(across, measure{i, 0})
		}
	case values.cols == len(fns):
		for i := range fns {
			across = append(across, measure{i, i})
		}
	default:
		return c.noName() // it is not known what Excel does
	}
	column := func(recs []int, col int) val {
		a := newArray(len(recs), 1)
		for i, r := range recs {
			a.v[i] = values.at(r, col)
		}
		return arrVal(a)
	}
	// calc aggregates part. Functions with two parameters, like PERCENTOF,
	// also get what it is a part of; the last of those is kept, as it is
	// often the same.
	var last val
	var lastOf *int
	lastCol := -1
	calc := func(m measure, part, all []int) sheet.Value {
		fn := fns[m.fn].fn
		args := []val{column(part, m.col)}
		if fn.def != nil && fn.def.min == 2 || fn.def == nil && len(fn.params) == 2 {
			if lastOf != &all[0] || len(last.arr.v) != len(all) || lastCol != m.col {
				last, lastOf, lastCol = column(all, m.col), &all[0], m.col
			}
			args = append(args, last)
		}
		return c.one(c.apply(fn, args, nil))
	}
	for _, x := range []*groupAxis{&g.rows, &g.cols} {
		if err := x.build(recs, len(across), func(part []int, i int) sheet.Value { return calc(across[i], part, recs) }); err != nil {
			return scalar(*err)
		}
	}

	// parent is the group a line is part of, one level up.
	parent := func(x *groupAxis, l groupLine) []int {
		if len(l.key) < 2 {
			return recs
		}
		var out []int
	next:
		for _, r := range recs {
			for j, v := range l.key[:len(l.key)-1] {
				if groupKey(x.fields.at(r, j)) != groupKey(v) {
					continue next
				}
			}
			out = append(out, r)
		}
		return out
	}
	both := func(a, b []int) []int { // they are in order
		var out []int
		for i, j := 0, 0; i < len(a) && j < len(b); {
			switch {
			case a[i] < b[j]:
				i++
			case a[i] > b[j]:
				j++
			default:
				out = append(out, a[i])
				i++
				j++
			}
		}
		return out
	}

	// The lines of the columns that each record is in.
	in := make([][]int32, n)
	colParent := make([][]int, len(g.cols.lines))
	for k, l := range g.cols.lines {
		for _, r := range l.recs {
			in[r] = append(in[r], int32(k))
		}
		if g.relative == 3 {
			colParent[k] = parent(&g.cols, l)
		}
	}

	left, top := g.rows.width(), g.cols.width()
	names := left // the columns of row fields; the names of functions follow
	if lines > 1 {
		left++
	}
	fnRow, nameRow, titleRow := -1, -1, -1
	if show && top > 0 {
		titleRow = 0
		top++
	}
	head := top
	if len(fns) > 1 && lines == 1 {
		fnRow = head
		head++
	}
	if show {
		nameRow = head
		head++
	}
	rows, cols := head+len(g.rows.lines)*lines, left+len(g.cols.lines)*len(across)
	if !validSize(rows, cols) {
		return errv(sheet.ErrNum)
	}
	out := newArray(rows, cols)
	for i := range out.v {
		out.v[i] = sheet.Str("")
	}
	if titleRow >= 0 {
		for j := 0; j < g.cols.width() && left+j < cols; j++ {
			out.set(titleRow, left+j, title(g.cols.fields, j, "Col Field"))
		}
	}
	if nameRow >= 0 {
		for j := range names {
			out.set(nameRow, j, title(g.rows.fields, j, "Row Field"))
		}
	}
	for k, l := range g.cols.lines {
		for m, ms := range across {
			at := left + k*len(across) + m
			for i := range g.cols.width() {
				out.set(top-g.cols.width()+i, at, g.cols.label(l, i))
			}
			if fnRow >= 0 {
				out.set(fnRow, at, fns[ms.fn].label)
			}
			if nameRow >= 0 {
				out.set(nameRow, at, title(values, ms.col, "Value"))
			}
		}
	}
	for r, row := range g.rows.lines {
		for f := range lines {
			at := head + r*lines + f
			for j := range names {
				out.set(at, j, g.rows.label(row, j))
			}
			if lines > 1 {
				out.set(at, names, fns[f].label)
			}
		}
		parts := make([][]int, len(g.cols.lines))
		for _, r := range row.recs {
			for _, k := range in[r] {
				parts[k] = append(parts[k], r)
			}
		}
		var rowParent []int
		if g.relative == 4 {
			rowParent = parent(&g.rows, row)
		}
		for k, col := range g.cols.lines {
			part := parts[k]
			if len(part) == 0 {
				continue // stays empty text
			}
			var all []int
			switch g.relative {
			case 0:
				all = col.recs
			case 1:
				all = row.recs
			case 2:
				all = recs
			case 3:
				all = both(row.recs, colParent[k])
			case 4:
				all = both(col.recs, rowParent)
			}
			for m, ms := range across {
				for f := range lines {
					if lines > 1 {
						ms.fn = f
					}
					out.set(head+r*lines+f, left+k*len(across)+m, calc(ms, part, all))
				}
			}
		}
	}
	return arrVal(out)
}

func init() {
	// eval gives argument i, or a missing one.
	eval := func(c *ctx, args []Node, i int) val {
		if i >= len(args) {
			return val{}
		}
		return c.eval(args[i])
	}
	axis := func(c *ctx, args []Node, fields, depth, order int) (groupAxis, val) {
		x := groupAxis{depth: 1}
		if v := eval(c, args, fields); v.isErr() {
			return x, v
		} else if !isMissing(v) {
			x.fields = c.toArray(v)
		}
		if v := eval(c, args, depth); !isMissing(v) {
			d, err := c.intOf(v)
			if err != nil {
				return x, scalar(*err)
			}
			x.depth = d
		}
		if v := eval(c, args, order); !isMissing(v) {
			for _, o := range c.values(v) {
				f, err := toNum(o)
				if err != nil {
					return x, scalar(*err)
				}
				if math.Abs(f) > sheet.MaxCols {
					return x, errv(sheet.ErrValue)
				}
				x.order = append(x.order, int(f))
			}
		}
		return x, val{}
	}
	related := func(c *ctx, args []Node, i int, axes ...*groupAxis) val {
		if v := eval(c, args, i); !isMissing(v) {
			n, err := c.intOf(v)
			if err != nil {
				return scalar(*err)
			}
			if n != 0 && n != 1 {
				return errv(sheet.ErrValue)
			}
			for _, x := range axes {
				x.table = n == 1
			}
		}
		return val{}
	}
	regLazy("GROUPBY", 3, 8, func(c *ctx, args []Node) val {
		rows, bad := axis(c, args, 0, 4, 5)
		if bad.isErr() {
			return bad
		}
		if bad := related(c, args, 7, &rows); bad.isErr() {
			return bad
		}
		return c.group(groupArgs{rows: rows, values: eval(c, args, 1), fn: args[2], headers: eval(c, args, 3), filter: eval(c, args, 6)})
	})
	regLazy("PIVOTBY", 4, 12, func(c *ctx, args []Node) val {
		rows, bad := axis(c, args, 0, 5, 6)
		if bad.isErr() {
			return bad
		}
		cols, bad := axis(c, args, 1, 7, 8)
		if bad.isErr() {
			return bad
		}
		rel := 0
		if v := eval(c, args, 10); !isMissing(v) {
			n, err := c.intOf(v)
			if err != nil {
				return scalar(*err)
			}
			if n < 0 || n > 4 {
				return errv(sheet.ErrValue)
			}
			rel = n
		}
		if bad := related(c, args, 11, &rows, &cols); bad.isErr() {
			return bad
		}
		return c.group(groupArgs{rows: rows, cols: cols, values: eval(c, args, 2), fn: args[3], headers: eval(c, args, 4), filter: eval(c, args, 9), relative: rel})
	})
}
