package formula

import (
	"slices"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// ---- one value or an array ----
//
// A formula of before dynamic arrays (sheet.OneValue) takes one cell of a
// range where it needs one value: the one in its own row or column. Excel
// shows an @ at those places. They are found here, once for each formula.

// arrayFuncs give an array, or are made to work with arrays.
var arrayFuncs = map[string]bool{}

// oldArrayFuncs do too, and exist from before dynamic arrays.
var oldArrayFuncs = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`SORT SORTBY FILTER UNIQUE SEQUENCE RANDARRAY TEXTSPLIT TOCOL TOROW WRAPCOLS
		WRAPROWS TAKE DROP CHOOSECOLS CHOOSEROWS EXPAND HSTACK VSTACK GROUPBY PIVOTBY MAP SCAN BYROW BYCOL MAKEARRAY
		REDUCE ANCHORARRAY TRIMRANGE LET LAMBDA`) {
		arrayFuncs[n] = true
	}
	for _, n := range strings.Fields(`TRANSPOSE MMULT MINVERSE MUNIT FREQUENCY LINEST LOGEST TREND GROWTH MODE.MULT`) {
		oldArrayFuncs[n] = true
	}
	// The # operator: the cells the formula in a cell spills in.
	reg("ANCHORARRAY", 1, 1, func(c *ctx, args []val) val {
		v := args[0]
		if v.isErr() {
			return v
		}
		if v.kind != vRef || v.ref.r.From != v.ref.r.To {
			return errv(sheet.ErrRef)
		}
		c.value(v.ref.sh, v.ref.r.From)
		cell := v.ref.sh.Cell(v.ref.r.From)
		if cell == nil || cell.Array == sheet.OneValue || cell.Value.Kind == sheet.Error && cell.Value.Str == sheet.ErrSpill {
			return errv(sheet.ErrRef)
		}
		r := v.ref.r
		if cell.Spill != nil {
			r = cell.Spill.Area(r.From)
		}
		return refv(v.ref.sh, r)
	})
}

// manyValues tells whether an expression can give more than one value. It
// errs on the side of no for what only calculating can tell.
func manyValues(n Node, names map[string]string) bool {
	return many(n, names, 0)
}

func many(n Node, names map[string]string, depth int) bool {
	sub := func(n Node) bool { return many(n, names, depth) }
	switch n := n.(type) {
	case *refNode:
		return !n.ref.Invalid && n.ref.From != n.ref.To
	case *rangeNode:
		return true
	case *commonNode:
		// Often a row and a column, with one cell in common.
		a, ok := n.a.(*refNode)
		b, ok2 := n.b.(*refNode)
		if ok && ok2 {
			x, y := refRange(a.ref), refRange(b.ref)
			return x.Overlaps(y) && (min(x.To.Row, y.To.Row) > max(x.From.Row, y.From.Row) || min(x.To.Col, y.To.Col) > max(x.From.Col, y.From.Col))
		}
		return false
	case *tableNode:
		return !n.ref.ThisRow || n.ref.To != "" && n.ref.To != n.ref.From
	case *nameNode:
		if depth > 8 {
			return false
		}
		for k, def := range names {
			if strings.EqualFold(k, n.name) {
				x, err := Parse(def)
				return err == nil && many(x, names, depth+1)
			}
		}
		return false
	case *arrayNode:
		return len(n.rows) > 1 || len(n.rows[0]) > 1
	case *unaryNode:
		return sub(n.x)
	case *binNode:
		return sub(n.a) || sub(n.b)
	case *applyNode:
		return true
	case *callNode:
		present := func(i int) bool {
			if i >= len(n.args) {
				return false
			}
			_, missing := n.args[i].(*missingNode)
			return !missing
		}
		switch n.name {
		case "SINGLE", "REDUCE":
			return false
		case "INDEX":
			// One cell, unless a row or column number is left out or 0.
			whole := func(i int) bool {
				if !present(i) {
					return true
				}
				z, ok := n.args[i].(*numNode)
				return ok && z.v == 0 || sub(n.args[i])
			}
			if len(n.args) == 0 || !sub(n.args[0]) {
				return false
			}
			line := false // a single row or column
			if r, ok := n.args[0].(*refNode); ok {
				line = r.ref.From.Row == r.ref.To.Row || r.ref.From.Col == r.ref.To.Col
			}
			return whole(1) && !(line && present(2)) || whole(2) && !line
		case "OFFSET":
			size := func(i int) bool {
				if !present(i) {
					return false
				}
				one, ok := n.args[i].(*numNode)
				return !ok || one.v != 1
			}
			return size(3) || size(4) || len(n.args) > 0 && !present(3) && !present(4) && sub(n.args[0])
		case "XLOOKUP":
			if len(n.args) < 3 {
				return false
			}
			if r, ok := n.args[2].(*refNode); ok && r.ref.From.Row != r.ref.To.Row && r.ref.From.Col != r.ref.To.Col {
				return true
			}
			return sub(n.args[0])
		case "IF", "IFERROR", "IFNA", "CHOOSE":
			return slices.ContainsFunc(n.args, sub)
		case "SWITCH":
			for i, a := range n.args {
				if (i == 0 || i%2 == 0 || i == len(n.args)-1) && sub(a) {
					return true
				}
			}
			return false
		case "IFS":
			return slices.ContainsFunc(n.args, sub)
		case "ROW", "COLUMN":
			return len(n.args) > 0 && sub(n.args[0])
		case "CELL", "INDIRECT":
			return false
		}
		if arrayFuncs[n.name] || oldArrayFuncs[n.name] {
			return true
		}
		if def := funcs[n.name]; def != nil && def.single != nil {
			for i, a := range n.args {
				if def.single(i) && sub(a) {
					return true
				}
			}
		}
	}
	return false
}

// NeedsArray tells whether a formula has to be saved as an array formula:
// as an ordinary one, Excel would take one value of a range somewhere.
func NeedsArray(src string, names map[string]string) bool {
	n, err := Parse(src)
	if err != nil {
		return false
	}
	if manyValues(n, names) {
		return true
	}
	var in func(n Node) bool
	in = func(n Node) bool {
		switch n := n.(type) {
		case *unaryNode:
			return manyValues(n.x, names) || in(n.x)
		case *binNode:
			return manyValues(n.a, names) || manyValues(n.b, names) || in(n.a) || in(n.b)
		case *rangeNode:
			return in(n.a) || in(n.b)
		case *applyNode:
			return true
		case *callNode:
			switch {
			case arrayFuncs[n.name]:
				return true
			case n.name == "SUMPRODUCT" || n.name == "MMULT":
				return slices.ContainsFunc(n.args, func(a Node) bool { return usesArrays(a) })
			}
			def := funcs[n.name]
			for i, a := range n.args {
				if in(a) || def != nil && def.single != nil && def.single(i) && manyValues(a, names) ||
					i == 0 && n.name == "IF" && manyValues(a, names) {
					return true
				}
			}
		}
		return false
	}
	return in(n)
}

// usesArrays tells whether an expression has a function made for dynamic
// arrays.
func usesArrays(n Node) bool {
	switch n := n.(type) {
	case *unaryNode:
		return usesArrays(n.x)
	case *binNode:
		return usesArrays(n.a) || usesArrays(n.b)
	case *applyNode:
		return true
	case *callNode:
		return arrayFuncs[n.name] || slices.ContainsFunc(n.args, usesArrays)
	}
	return false
}

// implicit is a formula with implicit intersection made explicit: SINGLE
// around everything that must give one value. Each place where Excel shows
// an @ is given to mark, with its position in the source.
func implicit(n Node, names map[string]string, mark func(pos int)) Node {
	var one func(n Node, root bool) Node
	single := func(n Node) Node { return &callNode{name: "SINGLE", args: []Node{n}} }
	one = func(n Node, root bool) Node {
		switch x := n.(type) {
		case *refNode, *tableNode, *rangeNode, *nameNode, *commonNode:
			if !manyValues(n, names) {
				_, name := n.(*nameNode)
				_, common := n.(*commonNode)
				if !name && !common || root {
					return n // the root is intersected anyway
				}
			} else if pos, ok := position(n); ok {
				mark(pos)
			}
			return single(n)
		case *unaryNode:
			return &unaryNode{op: x.op, x: one(x.x, false)}
		case *binNode:
			return &binNode{op: x.op, a: one(x.a, false), b: one(x.b, false)}
		case *callNode:
			switch x.name {
			case "SINGLE", "T", "N": // the last two take the first cell
				return n
			case "INDEX", "OFFSET", "INDIRECT":
				if manyValues(n, names) {
					mark(x.pos)
				}
				if root {
					return n
				}
				return single(n)
			}
			if futureFuncs[x.name] != "" || oldArrayFuncs[x.name] {
				if arrayFuncs[x.name] || oldArrayFuncs[x.name] {
					mark(x.pos)
				}
				if x.name != "IFNA" && x.name != "XLOOKUP" && (arrayFuncs[x.name] || oldArrayFuncs[x.name]) {
					return n // its first value
				}
			}
			def := funcs[x.name]
			if def == nil {
				return n
			}
			out := &callNode{name: x.name, args: slices.Clone(x.args), pos: x.pos}
			for i, a := range x.args {
				switch {
				case x.name == "IF" || x.name == "IFERROR" || x.name == "IFNA" || x.name == "CHOOSE":
					out.args[i] = one(a, false)
				case def.single != nil && def.single(i):
					out.args[i] = one(a, false)
				}
			}
			return out
		}
		return n
	}
	return one(n, true)
}

// position is where the source of a reference or call starts.
func position(n Node) (int, bool) {
	switch n := n.(type) {
	case *refNode:
		return n.pos, true
	case *nameNode:
		return n.pos, true
	case *tableNode:
		return n.pos, true
	case *callNode:
		return n.pos, true
	case *rangeNode:
		return position(n.a)
	case *commonNode:
		return position(n.a)
	}
	return 0, false
}

// Explicit shows a formula of before dynamic arrays as Excel does: with an @
// where it takes one value of a range. Entered again it means the same.
func Explicit(src string, names map[string]string) string {
	n, err := Parse(src)
	if err != nil {
		return src
	}
	var at []int
	implicit(n, names, func(pos int) { at = append(at, pos) })
	slices.Sort(at)
	for i := len(at) - 1; i >= 0; i-- {
		src = src[:at[i]] + "@" + src[at[i]:]
	}
	return src
}

// ---- @ and # in files ----

// primaryEnd is the index after the reference, name, call or expression in
// parentheses that starts at token i, with a : or # after it.
func primaryEnd(toks []Token, i int) int {
	if i >= len(toks) {
		return i
	}
	closing := func(i int) int {
		depth := 0
		for ; i < len(toks); i++ {
			switch toks[i].Type {
			case tkLParen:
				depth++
			case tkRParen:
				if depth--; depth == 0 {
					return i + 1
				}
			}
		}
		return i
	}
	switch toks[i].Type {
	case tkLParen:
		i = closing(i)
	case tkName:
		if i++; i < len(toks) && toks[i].Type == tkLParen {
			i = closing(i)
		}
	default:
		i++
	}
	for i < len(toks) && toks[i].Type == tkOp {
		if toks[i].Text == "#" {
			i++
			continue
		}
		if toks[i].Text != ":" {
			break
		}
		i = primaryEnd(toks, i+1)
	}
	return i
}

// lexSolid is Lex without the spaces.
func lexSolid(src string) ([]Token, error) {
	toks, err := Lex(src)
	return slices.DeleteFunc(toks, func(t Token) bool { return t.Type == tkSpace }), err
}

// operatorsToFile writes @x as SINGLE(x) and A1# as ANCHORARRAY(A1), as they
// are in files.
func operatorsToFile(src string) string {
	for strings.ContainsAny(src, "@#") {
		toks, err := lexSolid(src)
		if err != nil {
			return src
		}
		// The last one first: what is inside another comes after it.
		done := true
		for i := len(toks) - 1; i >= 0; i-- {
			if toks[i].Type != tkOp {
				continue
			}
			if toks[i].Text == "@" {
				end := primaryEnd(toks, i+1)
				if end <= i+1 {
					return src
				}
				src = src[:toks[i].Pos] + "SINGLE(" + src[toks[i].End:toks[end-1].End] + ")" + src[toks[end-1].End:]
				done = false
				break
			}
			if toks[i].Text == "#" && i > 0 {
				from := i - 1
				if toks[from].Type == tkRParen {
					for depth := 0; from >= 0; from-- {
						if toks[from].Type == tkRParen {
							depth++
						} else if toks[from].Type == tkLParen {
							if depth--; depth == 0 {
								break
							}
						}
					}
					if from > 0 && toks[from-1].Type == tkName {
						from--
					}
				}
				if from < 0 {
					return src
				}
				src = src[:toks[from].Pos] + "ANCHORARRAY(" + src[toks[from].Pos:toks[i].Pos] + ")" + src[toks[i].End:]
				done = false
				break
			}
		}
		if done {
			return src
		}
	}
	return src
}

// Operators writes SINGLE(x) as @x and ANCHORARRAY(A1) as A1#, as Excel
// shows them.
func Operators(src string) string {
	from := 0
	for {
		up := strings.ToUpper(src)
		if !strings.Contains(up, "SINGLE") && !strings.Contains(up, "ANCHORARRAY") {
			return src
		}
		toks, err := lexSolid(src)
		if err != nil {
			return src
		}
		done := true
		for i := from; i+3 < len(toks); i++ {
			name := strings.ToUpper(toks[i].Text)
			if toks[i].Type != tkName || name != "SINGLE" && name != "ANCHORARRAY" || toks[i+1].Type != tkLParen {
				continue
			}
			end := primaryEnd(toks, i) // after the closing parenthesis
			for end > 0 && toks[end-1].Type != tkRParen {
				end--
			}
			if end <= i+2 || primaryEnd(toks, i+1) == i+1 {
				continue
			}
			inside := src[toks[i+1].End:toks[end-1].Pos]
			whole := primaryEnd(toks, i+2) == end-1
			var out string
			switch {
			case name == "SINGLE" && whole:
				out = "@" + inside
			case name == "SINGLE":
				out = "@(" + inside + ")"
			case whole && toks[i+2].Type != tkLParen:
				out = inside + "#"
			default:
				continue
			}
			src = src[:toks[i].Pos] + out + src[toks[end-1].End:]
			done = false
			from = 0
			break
		}
		if done {
			return src
		}
	}
}

// ForFile gives a formula as it is saved, and whether it must be saved as an
// array formula. An @ is left out where an ordinary formula has it anyway.
func ForFile(src string, dynamic bool, names map[string]string) (string, bool) {
	if !dynamic {
		return operatorsToFile(src), false
	}
	array := NeedsArray(src, names)
	if !array && strings.Contains(src, "@") {
		toks, err := Lex(src)
		if err == nil {
			plain := src
			for i := len(toks) - 1; i >= 0; i-- {
				if toks[i].Type == tkOp && toks[i].Text == "@" {
					plain = plain[:toks[i].Pos] + plain[toks[i].End:]
				}
			}
			if Explicit(plain, names) == src {
				return operatorsToFile(plain), false
			}
		}
	}
	return operatorsToFile(src), array
}

// multi tells whether a value is an array, or a range in an array formula.
func (c *ctx) multi(v val) bool {
	return v.kind == vArray || v.kind == vRef && c.arr && v.ref.r.From != v.ref.r.To
}

// areas computes AREAS and INDEX of several ranges together.
func (c *ctx) areas(n *callNode, u *unionNode) val {
	if n.name == "AREAS" {
		return num(float64(len(u.parts)))
	}
	i := 1
	if len(n.args) > 3 {
		k, err := c.intOf(c.eval(n.args[3]))
		if err != nil {
			return scalar(*err)
		}
		i = max(k, 1)
	}
	if i > len(u.parts) {
		return errv(sheet.ErrRef)
	}
	args := append([]Node{u.parts[i-1]}, n.args[1:min(len(n.args), 3)]...)
	return c.call(&callNode{name: "INDEX", args: args, pos: n.pos})
}

// lineNumbers are the numbers of the rows or columns of r.
func (c *ctx) lineNumbers(r sheet.Range, rows bool) val {
	a, first := newArray(1, r.Cols()), r.From.Col
	if rows {
		a, first = newArray(r.Rows(), 1), r.From.Row
	}
	for i := range a.v {
		a.v[i] = sheet.Num(float64(first + i + 1))
	}
	return arrVal(a)
}

// eachCell is f of the first cell of a reference, or in an array formula of
// every cell.
func (c *ctx) eachCell(v val, f func(cell *sheet.Cell) sheet.Value) val {
	r := v.ref.r
	if !c.arr {
		r.To = r.From
	}
	r = clip(v.ref.sh, r)
	a := newArray(r.Rows(), r.Cols())
	for i := range a.v {
		a.v[i] = f(v.ref.sh.Cell(sheet.Addr{Row: r.From.Row + i/a.cols, Col: r.From.Col + i%a.cols}))
	}
	if len(a.v) == 1 {
		return scalar(a.v[0])
	}
	return arrVal(a)
}

// ---- recalculation ----

// arrays computes the array formulas of the workbook and decides where they
// spill. What a formula reads depends on what others spill, so this is
// repeated until the areas stay the same; the areas from before are a good
// first guess.
func (e *Engine) arrays() {
	type anchor struct {
		k     cellKey
		first int // fixed arrays and those that spilled before go first
	}
	var list []anchor
	before := map[cellKey]bool{}
	for _, s := range e.WB.Sheets {
		for _, r := range s.Spills() {
			before[cellKey{s, r.From}] = true
		}
	}
	for _, s := range e.WB.Sheets {
		first := &placer{s: s}
		for _, a := range s.Addrs() {
			c := s.Cell(a)
			if c.Formula == "" || c.Array == sheet.OneValue {
				continue
			}
			k := cellKey{s, a}
			n := anchor{k: k, first: 2}
			switch {
			case c.Array == sheet.Fixed:
				n.first = 0
			case before[k]:
				n.first = 1
			}
			list = append(list, n)
			if c.Spill != nil {
				first.place(c.Spill.Area(a), true)
			}
		}
		s.SetSpills(first.areas)
	}
	if len(list) == 0 {
		return
	}
	order := slices.Clone(list)
	slices.SortStableFunc(order, func(a, b anchor) int { return a.first - b.first })
	e.stuck = map[cellKey]bool{}
	const rounds = 100
	for round := 0; ; round++ {
		e.state = map[cellKey]uint8{}
		e.kept = map[cellKey]bool{}
		e.Circular = nil
		for _, n := range list {
			e.compute(n.k)
		}
		areas := map[*sheet.Sheet]*placer{}
		for _, s := range e.WB.Sheets {
			areas[s] = &placer{s: s}
		}
		stuck := map[cellKey]bool{}
		for _, n := range order {
			c := n.k.s.Cell(n.k.a)
			p := e.result[n.k]
			if p == nil {
				continue
			}
			keep := c.Array == sheet.Fixed || e.kept[n.k]
			if !areas[n.k.s].place(p.Area(n.k.a), keep) && !keep {
				stuck[n.k] = true
			}
		}
		same := len(stuck) == len(e.stuck)
		for k := range stuck {
			same = same && e.stuck[k]
		}
		for _, s := range e.WB.Sheets {
			same = same && sameAreas(s.Spills(), areas[s].areas)
		}
		if same {
			break
		}
		if round == rounds {
			// They keep changing each other: a circular reference.
			for _, n := range list {
				was, had := n.k.s.SpillAt(n.k.a)
				i := slices.IndexFunc(areas[n.k.s].areas, func(r sheet.Range) bool { return r.From == n.k.a })
				if had = had && was.From == n.k.a; had != (i >= 0) || had && areas[n.k.s].areas[i] != was || stuck[n.k] != e.stuck[n.k] {
					e.Circular = append(e.Circular, CellRef{e.sheetIx[n.k.s], n.k.a})
				}
			}
			break
		}
		for k, p := range e.result {
			if !e.kept[k] {
				c := k.s.Cell(k.a)
				if stuck[k] {
					c.Spill, c.Value = nil, sheet.Err(sheet.ErrSpill)
				} else if c.Spill = p; p != nil {
					c.Value = p.V[0]
				}
			}
		}
		e.stuck = stuck
		for s, p := range areas {
			s.SetSpills(p.areas)
		}
	}
	e.result = nil
}

func sameAreas(a, b []sheet.Range) bool {
	if len(a) != len(b) {
		return false
	}
	in := make(map[sheet.Range]bool, len(a))
	for _, r := range a {
		in[r] = true
	}
	for _, r := range b {
		if !in[r] {
			return false
		}
	}
	return true
}

// placer finds the array formulas of a sheet that have room.
type placer struct {
	s     *sheet.Sheet
	areas []sheet.Range
	taken map[int][]sheet.Range // by column
}

// place takes an area when it is free: no other content, no merged cells, no
// table and no other array in it. With keep only another array matters.
func (p *placer) place(r sheet.Range, keep bool) bool {
	if r.To.Row >= sheet.MaxRows || r.To.Col >= sheet.MaxCols {
		return false
	}
	for col := r.From.Col; col <= r.To.Col; col++ {
		if slices.ContainsFunc(p.taken[col], r.Overlaps) {
			return false
		}
	}
	if !keep {
		if slices.ContainsFunc(p.s.Merges, r.Overlaps) ||
			slices.ContainsFunc(p.s.Tables, func(t *sheet.Table) bool { return r.Overlaps(t.Ref) }) {
			return false
		}
		if r.Rows()*r.Cols() > p.s.Len() {
			free := true
			p.s.Each(func(a sheet.Addr, c *sheet.Cell) {
				if a != r.From && r.Contains(a) && (c.Formula != "" || c.Value.Kind != sheet.Empty) {
					free = false
				}
			})
			if !free {
				return false
			}
		} else {
			for row := r.From.Row; row <= r.To.Row; row++ {
				for col := r.From.Col; col <= r.To.Col; col++ {
					a := sheet.Addr{Row: row, Col: col}
					if c := p.s.Cell(a); a != r.From && c != nil && (c.Formula != "" || c.Value.Kind != sheet.Empty) {
						return false
					}
				}
			}
		}
	}
	p.areas = append(p.areas, r)
	if p.taken == nil {
		p.taken = map[int][]sheet.Range{}
	}
	for col := r.From.Col; col <= r.To.Col; col++ {
		p.taken[col] = append(p.taken[col], r)
	}
	return true
}

// spill turns the result of the array formula in c into its values; nil when
// it is one value.
func (x *ctx) spill(c *sheet.Cell, v val) (sheet.Value, *sheet.Spill) {
	rows, cols := 1, 1
	switch v.kind {
	case vLambda:
		return x.final(v), nil
	case vRef:
		rows, cols = v.ref.r.Rows(), v.ref.r.Cols()
		if c.Array == sheet.Dynamic && (x.at.Row+rows > sheet.MaxRows || x.at.Col+cols > sheet.MaxCols) {
			return sheet.Err(sheet.ErrSpill), nil
		}
		v = arrVal(x.toArray(v))
		rows, cols = v.arr.rows, v.arr.cols
	case vArray:
		rows, cols = v.arr.rows, v.arr.cols
	}
	if v.kind == vArray && len(v.arr.v) == 0 {
		return sheet.Err(sheet.ErrCalc), nil
	}
	if c.Array == sheet.Fixed {
		rows, cols = max(c.Rows, 1), max(c.Cols, 1)
	}
	if !validSize(rows, cols) {
		return sheet.Err(sheet.ErrSpill), nil
	}
	if rows == 1 && cols == 1 {
		return x.final(v), nil
	}
	p := &sheet.Spill{Rows: rows, Cols: cols, V: make([]sheet.Value, rows*cols)}
	for i := range rows {
		for j := range cols {
			if v.kind == vArray {
				p.V[i*cols+j] = emptyToZero(v.arr.at(i, j))
			} else {
				p.V[i*cols+j] = emptyToZero(v.v)
			}
		}
	}
	return p.V[0], p
}
