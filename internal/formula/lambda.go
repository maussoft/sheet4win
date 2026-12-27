package formula

import (
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// lambda is a function made with LAMBDA, or a function of Excel given by
// name: BYROW(A1:C3,SUM).
type lambda struct {
	params []param
	body   Node
	vars   *scope
	def    *fnDef
}

type param struct {
	name     string
	optional bool
}

// scope is a list of the names of LET and LAMBDA, the innermost first.
type scope struct {
	name    string
	v       val
	omitted bool
	up      *scope
}

func (s *scope) find(name string) *scope {
	for ; s != nil; s = s.up {
		if strings.EqualFold(s.name, name) {
			return s
		}
	}
	return nil
}

// maxCalls limits the recursion of LAMBDA functions.
const maxCalls = 1000

// maxApplied limits the nested calls of LAMBDA functions in one formula,
// for a function that calls itself more than once and never ends.
const maxApplied = 1 << 19

func lambdaVal(l *lambda) val {
	// In a cell or a calculation it is #CALC!.
	return val{kind: vLambda, v: sheet.Err(sheet.ErrCalc), fn: l}
}

// apply calls a lambda. An omitted argument is a missing one.
func (c *ctx) apply(l *lambda, args []val, omitted func(i int) bool) val {
	if l.def != nil {
		if len(args) < l.def.min || l.def.max >= 0 && len(args) > l.def.max || l.def.f == nil {
			return errv(sheet.ErrValue)
		}
		return l.def.f(c, args)
	}
	if len(args) > len(l.params) {
		return errv(sheet.ErrValue)
	}
	vars := l.vars
	for i, p := range l.params {
		s := &scope{name: p.name, up: vars}
		if i < len(args) {
			s.v = args[i]
			s.omitted = omitted != nil && omitted(i)
		} else if p.optional {
			s.omitted = true
		} else {
			return errv(sheet.ErrValue)
		}
		vars = s
	}
	if c.calls > 4 {
		c.applied++
	}
	if c.calls >= maxCalls || c.applied > maxApplied {
		return errv(sheet.ErrNum)
	}
	old := c.vars
	c.vars = vars
	c.calls++
	v := c.eval(l.body)
	c.calls--
	c.vars = old
	return v
}

// applyNodes calls a lambda with the arguments of a formula.
func (c *ctx) applyNodes(l *lambda, nodes []Node) val {
	args := make([]val, len(nodes))
	for i, n := range nodes {
		args[i] = c.evalArg(n)
	}
	return c.apply(l, args, func(i int) bool { _, missing := nodes[i].(*missingNode); return missing })
}

// evalArg evaluates an argument that may be a function given by name.
func (c *ctx) evalArg(n Node) val {
	if name, ok := n.(*nameNode); ok && c.vars.find(name.name) == nil {
		if def := funcs[strings.ToUpper(name.name)]; def != nil && !hasName(c.e.WB.Names, name.name) {
			return lambdaVal(&lambda{def: def})
		}
	}
	return c.eval(n)
}

func hasName(names map[string]string, name string) bool {
	for k := range names {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

// fnArg evaluates an argument that must be a function.
func (c *ctx) fnArg(n Node) (*lambda, val) {
	v := c.evalArg(n)
	if v.kind == vLambda {
		return v.fn, v
	}
	if v.isErr() {
		return nil, v
	}
	return nil, errv(sheet.ErrValue)
}

// one is the single value a lambda must give for an element.
func (c *ctx) one(v val) sheet.Value {
	switch v.kind {
	case vArray:
		if len(v.arr.v) != 1 {
			return sheet.Err(sheet.ErrCalc)
		}
		return v.arr.v[0]
	case vRef:
		if v.ref.r.From != v.ref.r.To {
			return sheet.Err(sheet.ErrCalc)
		}
	}
	return emptyToZero(c.intersect(v).v)
}

// part is a row or column of a value; of a reference it is a reference.
func (c *ctx) part(v val, row, col int) val {
	if v.kind == vRef {
		r := clip(v.ref.sh, v.ref.r)
		if row >= 0 {
			r.From.Row += row
			r.To.Row = r.From.Row
		} else {
			r.From.Col += col
			r.To.Col = r.From.Col
		}
		return refv(v.ref.sh, r)
	}
	a := c.toArray(v)
	if row >= 0 {
		out := newArray(1, a.cols)
		for j := range out.v {
			out.v[j] = a.at(row, j)
		}
		return arrVal(out)
	}
	out := newArray(a.rows, 1)
	for i := range out.v {
		out.v[i] = a.at(i, col)
	}
	return arrVal(out)
}

func init() {
	regLazy("LET", 3, -1, func(c *ctx, args []Node) val {
		if len(args)%2 == 0 {
			return errv(sheet.ErrValue)
		}
		old := c.vars
		defer func() { c.vars = old }()
		for i := 0; i+1 < len(args); i += 2 {
			name, ok := args[i].(*nameNode)
			if !ok {
				return errv(sheet.ErrValue)
			}
			v := c.eval(args[i+1])
			c.vars = &scope{name: name.name, v: v, up: c.vars}
		}
		return c.eval(args[len(args)-1])
	})
	regLazy("LAMBDA", 1, 254, func(c *ctx, args []Node) val {
		l := &lambda{body: args[len(args)-1], vars: c.vars}
		for _, a := range args[:len(args)-1] {
			switch a := a.(type) {
			case *nameNode:
				l.params = append(l.params, param{name: a.name})
				continue
			case *tableNode: // [x] is optional
				if a.ref.Table == "" && a.ref.From != "" {
					l.params = append(l.params, param{name: a.ref.From, optional: true})
					continue
				}
			}
			return errv(sheet.ErrValue)
		}
		return lambdaVal(l)
	})
	regLazy("ISOMITTED", 1, 1, func(c *ctx, args []Node) val {
		if n, ok := args[0].(*nameNode); ok {
			if s := c.vars.find(n.name); s != nil {
				return boolean(s.omitted)
			}
		}
		return boolean(false)
	})
	regLazy("MAP", 2, -1, func(c *ctx, args []Node) val {
		l, bad := c.fnArg(args[len(args)-1])
		if l == nil {
			return bad
		}
		var arrs []*array
		rows, cols := 0, 0
		for _, n := range args[:len(args)-1] {
			v := c.eval(n)
			if v.isErr() {
				return v
			}
			a := c.toArray(v)
			arrs = append(arrs, a)
			rows, cols = max(rows, a.rows), max(cols, a.cols)
		}
		out := newArray(rows, cols)
		for r := range rows {
			for col := range cols {
				xs := make([]val, len(arrs))
				for i, a := range arrs {
					xs[i] = errv(sheet.ErrNA)
					if r < a.rows && col < a.cols {
						xs[i] = scalar(a.at(r, col))
					}
				}
				out.set(r, col, c.one(c.apply(l, xs, nil)))
			}
		}
		return arrVal(out)
	})
	fold := func(scan bool) func(c *ctx, args []Node) val {
		return func(c *ctx, args []Node) val {
			// The initial value may be left out: REDUCE(,array,f).
			acc, list := scalar(sheet.Value{}), args[0]
			first := false
			if len(args) == 3 {
				list = args[1]
				if _, first = args[0].(*missingNode); !first {
					acc = c.eval(args[0])
				}
			} else {
				first = true
			}
			l, bad := c.fnArg(args[len(args)-1])
			if l == nil {
				return bad
			}
			v := c.eval(list)
			if v.isErr() {
				return v
			}
			a := c.toArray(v)
			out := newArray(a.rows, a.cols)
			for i, x := range a.v {
				if first && i == 0 {
					acc = scalar(x)
				} else {
					acc = c.apply(l, []val{acc, scalar(x)}, nil)
				}
				if scan {
					out.v[i] = c.one(acc)
				}
			}
			if scan {
				return arrVal(out)
			}
			return acc
		}
	}
	regLazy("REDUCE", 2, 3, fold(false))
	regLazy("SCAN", 2, 3, fold(true))
	regLazy("MAKEARRAY", 3, 3, func(c *ctx, args []Node) val {
		rows, err := c.intOf(c.eval(args[0]))
		if err != nil {
			return scalar(*err)
		}
		cols, err := c.intOf(c.eval(args[1]))
		if err != nil {
			return scalar(*err)
		}
		l, bad := c.fnArg(args[2])
		if l == nil {
			return bad
		}
		if !validSize(rows, cols) {
			return errv(sheet.ErrValue)
		}
		out := newArray(rows, cols)
		for r := range rows {
			for col := range cols {
				out.set(r, col, c.one(c.apply(l, []val{num(float64(r + 1)), num(float64(col + 1))}, nil)))
			}
		}
		return arrVal(out)
	})
	by := func(rows bool) func(c *ctx, args []Node) val {
		return func(c *ctx, args []Node) val {
			v := c.eval(args[0])
			if v.isErr() {
				return v
			}
			l, bad := c.fnArg(args[1])
			if l == nil {
				return bad
			}
			if v.kind == vRef {
				v.ref.r = clip(v.ref.sh, v.ref.r)
			}
			nr, nc := c.shape(v)
			if rows {
				out := newArray(nr, 1)
				for i := range nr {
					out.v[i] = c.one(c.apply(l, []val{c.part(v, i, -1)}, nil))
				}
				return arrVal(out)
			}
			out := newArray(1, nc)
			for i := range nc {
				out.v[i] = c.one(c.apply(l, []val{c.part(v, -1, i)}, nil))
			}
			return arrVal(out)
		}
	}
	regLazy("BYROW", 2, 2, by(true))
	regLazy("BYCOL", 2, 2, by(false))
}

func validSize(rows, cols int) bool {
	return rows >= 1 && cols >= 1 && rows <= sheet.MaxRows && cols <= sheet.MaxCols && rows*cols <= 1<<22
}

// ---- the names of LET and LAMBDA in files ----

// binding is a call of LET or LAMBDA: the tokens it spans, the names it
// defines, and the tokens that are optional parameters.
type binding struct {
	from, to int
	names    map[string]bool
	optional map[int]bool
}

func bindings(toks []Token) []binding {
	var out []binding
	for i, t := range toks {
		up := strings.ToUpper(t.Text)
		if t.Type != tkName || up != "LET" && up != "LAMBDA" || !isCall(toks, i) {
			continue
		}
		// The arguments, as lists of the tokens that are not spaces.
		var args [][]int
		var cur []int
		depth, j := 0, i+1
	scan:
		for ; j < len(toks); j++ {
			switch toks[j].Type {
			case tkSpace:
				continue
			case tkLParen, tkLBrace:
				if depth++; depth == 1 {
					continue
				}
			case tkRParen, tkRBrace:
				if depth--; depth == 0 {
					break scan
				}
			case tkComma:
				if depth == 1 {
					args = append(args, cur)
					cur = nil
					continue
				}
			}
			cur = append(cur, j)
		}
		b := binding{from: i, to: j, names: map[string]bool{}, optional: map[int]bool{}}
		for k, a := range args { // without the last, the calculation
			if len(a) != 1 || up == "LET" && k%2 == 1 {
				continue
			}
			switch t := toks[a[0]]; {
			case t.Type == tkName:
				b.names[strings.ToLower(t.Text)] = true
			case t.Type == tkTable && up == "LAMBDA" && t.Table.Table == "" && t.Table.From != "":
				b.names[strings.ToLower(t.Table.From)] = true
				b.optional[a[0]] = true
			}
		}
		out = append(out, b)
	}
	return out
}

// boundName tells whether token i is a name of LET or LAMBDA.
func boundName(binds []binding, i int, t Token) bool {
	for _, b := range binds {
		if i > b.from && i < b.to && (b.optional[i] || t.Type == tkName && b.names[strings.ToLower(t.Text)]) {
			return true
		}
	}
	return false
}

// AddParams writes the names of LET and LAMBDA as files have them:
// _xlpm.x, and _xlop.x for an optional parameter [x]. A function given by
// name gets _xleta. The names are those of the workbook.
func AddParams(src string, names map[string]string) string {
	up := strings.ToUpper(src)
	if !strings.Contains(up, "LET") && !strings.Contains(up, "LAMBDA") && !strings.Contains(up, "BY") &&
		!strings.Contains(up, "MAP") && !strings.Contains(up, "REDUCE") && !strings.Contains(up, "SCAN") {
		return src
	}
	toks, err := Lex(src)
	if err != nil {
		return src
	}
	binds := bindings(toks)
	var b strings.Builder
	last := 0
	for i, t := range toks {
		repl := ""
		for _, bd := range binds {
			if i <= bd.from || i >= bd.to {
				continue
			}
			if bd.optional[i] {
				repl = "_xlop." + t.Table.From
			} else if t.Type == tkName && bd.names[strings.ToLower(t.Text)] {
				repl = "_xlpm." + t.Text
			}
		}
		if repl == "" && t.Type == tkName && wholeArg(toks, i) && takesFunc(toks, i) && funcs[strings.ToUpper(t.Text)] != nil && !hasName(names, t.Text) {
			repl = "_xleta." + strings.ToUpper(t.Text)
		}
		if repl != "" {
			b.WriteString(src[last:t.Pos] + repl)
			last = t.End
		}
	}
	return b.String() + src[last:]
}

// wholeArg tells whether token i is an argument by itself.
func wholeArg(toks []Token, i int) bool {
	a, b := i-1, i+1
	for a >= 0 && toks[a].Type == tkSpace {
		a--
	}
	for b < len(toks) && toks[b].Type == tkSpace {
		b++
	}
	return a >= 0 && b < len(toks) && (toks[a].Type == tkComma || toks[a].Type == tkLParen) && (toks[b].Type == tkComma || toks[b].Type == tkRParen)
}

// takesFunc tells whether the call around token i can have a function as
// an argument: BYROW and the like, or the call of a LAMBDA.
func takesFunc(toks []Token, i int) bool {
	depth := 0
	for i--; i >= 0; i-- {
		switch toks[i].Type {
		case tkRParen, tkRBrace:
			depth++
		case tkLBrace:
			depth--
		case tkLParen:
			if depth--; depth < 0 {
				if i == 0 {
					return false
				}
				switch strings.ToUpper(toks[i-1].Text) {
				case "BYROW", "BYCOL", "MAP", "REDUCE", "SCAN", "MAKEARRAY", "GROUPBY", "PIVOTBY":
					return true
				case "HSTACK", "VSTACK": // several functions for GROUPBY
					depth = 0
					continue
				}
				return toks[i-1].Type == tkRParen
			}
		}
	}
	return false
}

// StripParams undoes AddParams.
func StripParams(src string) string {
	low := strings.ToLower(src)
	if !strings.Contains(low, "_xlpm.") && !strings.Contains(low, "_xlop.") && !strings.Contains(low, "_xleta.") {
		return src
	}
	toks, err := Lex(src)
	if err != nil {
		return src
	}
	var b strings.Builder
	last := 0
	for _, t := range toks {
		if t.Type != tkName {
			continue
		}
		repl := ""
		switch low := strings.ToLower(t.Text); {
		case strings.HasPrefix(low, "_xlpm."):
			repl = t.Text[6:]
		case strings.HasPrefix(low, "_xleta."):
			repl = t.Text[7:]
		case strings.HasPrefix(low, "_xlop."):
			repl = "[" + t.Text[6:] + "]"
		default:
			continue
		}
		b.WriteString(src[last:t.Pos] + repl)
		last = t.End
	}
	return b.String() + src[last:]
}
