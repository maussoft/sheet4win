package formula

import (
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// Node is a parsed formula.
type Node interface{ node() }

type (
	numNode  struct{ v float64 }
	strNode  struct{ v string }
	boolNode struct{ v bool }
	errNode  struct{ code string }
	refNode  struct {
		ref *RefToken
		pos int
	}
	nameNode struct {
		name string
		pos  int
	}
	tableNode struct {
		ref *TableRef
		pos int
	}
	// rangeNode is the ":" operator between two references or functions
	// that return references (A1:INDEX(B:B, 3)).
	rangeNode struct{ a, b Node }
	callNode  struct {
		name string // upper case, without the _xlfn. prefix
		args []Node
		pos  int
	}
	unaryNode struct {
		op string // "-", "+", "%"
		x  Node
	}
	binNode struct {
		op   string
		a, b Node
	}
	arrayNode struct{ rows [][]Node }
	// applyNode calls the result of an expression: LAMBDA(x,x+1)(2).
	applyNode struct {
		f    Node
		args []Node
	}
	// commonNode is the cells that two references have in common.
	commonNode struct{ a, b Node }
	// unionNode is several references together.
	unionNode struct{ parts []Node }
	// missingNode is an omitted argument: IF(A1,,2).
	missingNode struct{}
)

func (numNode) node()     {}
func (strNode) node()     {}
func (boolNode) node()    {}
func (errNode) node()     {}
func (refNode) node()     {}
func (nameNode) node()    {}
func (tableNode) node()   {}
func (rangeNode) node()   {}
func (callNode) node()    {}
func (unaryNode) node()   {}
func (binNode) node()     {}
func (arrayNode) node()   {}
func (applyNode) node()   {}
func (missingNode) node() {}
func (commonNode) node()  {}
func (unionNode) node()   {}

type parser struct {
	toks []Token
	pos  int
}

// Parse parses a formula without the leading "=".
func Parse(src string) (Node, error) {
	toks, err := Lex(src)
	if err != nil {
		return nil, err
	}
	// Spaces do not matter to the parser, except one between two references:
	// the operator for the cells they have in common.
	clean := toks[:0:0]
	for i, t := range toks {
		if t.Type != tkSpace {
			clean = append(clean, t)
		} else if len(clean) > 0 && i+1 < len(toks) && endsRef(clean[len(clean)-1]) && startsRef(toks[i+1]) {
			t.Type, t.Text = tkOp, " "
			clean = append(clean, t)
		}
	}
	p := &parser{toks: clean}
	if len(clean) == 0 {
		return nil, &SyntaxError{0, "empty formula"}
	}
	n, err := p.expr(0)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.toks) {
		return nil, &SyntaxError{p.toks[p.pos].Pos, "unexpected " + p.toks[p.pos].Text}
	}
	return n, nil
}

func endsRef(t Token) bool {
	return t.Type == tkRef || t.Type == tkTable || t.Type == tkName || t.Type == tkRParen || t.Type == tkOp && t.Text == "#"
}

// maybeRef tells whether an expression can give a reference.
func maybeRef(n Node) bool {
	switch n.(type) {
	case *refNode, *tableNode, *rangeNode, *nameNode, *commonNode, *unionNode, *callNode:
		return true
	}
	return false
}

func startsRef(t Token) bool { return t.Type == tkRef || t.Type == tkTable || t.Type == tkName }

func (p *parser) peek() Token {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	end := 0
	if len(p.toks) > 0 {
		end = p.toks[len(p.toks)-1].End
	}
	return Token{Type: tkEOF, Pos: end}
}

func (p *parser) next() Token {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

// Binary operator precedence, low to high. Negation binds tighter than ^
// in Excel: -2^2 is 4.
func binPrec(op string) int {
	switch op {
	case "=", "<>", "<", "<=", ">", ">=":
		return 1
	case "&":
		return 2
	case "+", "-":
		return 3
	case "*", "/":
		return 4
	case "^":
		return 5
	}
	return -1
}

func (p *parser) expr(minPrec int) (Node, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t.Type != tkOp {
			return left, nil
		}
		prec := binPrec(t.Text)
		if prec < 0 || prec <= minPrec-1 || prec < minPrec {
			return left, nil
		}
		p.next()
		// All binary operators are left-associative in Excel, ^ too:
		// 2^3^2 is 64.
		right, err := p.expr(prec + 1)
		if err != nil {
			return nil, err
		}
		left = &binNode{op: t.Text, a: left, b: right}
	}
}

func (p *parser) unary() (Node, error) {
	t := p.peek()
	if t.Type == tkOp && (t.Text == "-" || t.Text == "+") {
		p.next()
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &unaryNode{op: t.Text, x: x}, nil
	}
	return p.postfix()
}

func (p *parser) postfix() (Node, error) {
	x, err := p.rangeExpr()
	if err != nil {
		return nil, err
	}
	for p.peek().Type == tkOp && p.peek().Text == "%" {
		p.next()
		x = &unaryNode{op: "%", x: x}
	}
	return x, nil
}

// rangeExpr handles the operators on references: the space between A1:C3 and
// B:B, and ":", which binds tightest.
func (p *parser) rangeExpr() (Node, error) {
	x, err := p.colonExpr()
	for err == nil && p.peek().Type == tkOp && p.peek().Text == " " {
		p.next()
		var y Node
		y, err = p.colonExpr()
		x = &commonNode{a: x, b: y}
	}
	return x, err
}

func (p *parser) colonExpr() (Node, error) {
	if t := p.peek(); t.Type == tkOp && t.Text == "@" {
		p.next()
		x, err := p.colonExpr()
		return &callNode{name: "SINGLE", args: []Node{x}, pos: t.Pos}, err
	}
	x, err := p.primary()
	if err != nil {
		return nil, err
	}
	for p.peek().Type == tkLParen && canCall(x) {
		p.next()
		args, err := p.call(Token{})
		if err != nil {
			return nil, err
		}
		x = &applyNode{f: x, args: args.(*callNode).args}
	}
	for p.peek().Type == tkOp && p.peek().Text == "#" {
		x = &callNode{name: "ANCHORARRAY", args: []Node{x}, pos: p.next().Pos}
	}
	for p.peek().Type == tkOp && p.peek().Text == ":" {
		p.next()
		y, err := p.primary()
		if err != nil {
			return nil, err
		}
		x = &rangeNode{a: x, b: y}
	}
	return x, nil
}

// canCall tells whether an expression can give a LAMBDA to call.
func canCall(n Node) bool {
	switch n := n.(type) {
	case *applyNode:
		return true
	case *callNode:
		return n.name == "LAMBDA" || n.name == "LET" || funcs[n.name] == nil || n.name == "IF" || n.name == "CHOOSE" || n.name == "INDEX"
	}
	return false
}

func (p *parser) primary() (Node, error) {
	t := p.next()
	switch t.Type {
	case tkNumber:
		f, err := strconv.ParseFloat(t.Text, 64)
		if err != nil {
			return nil, &SyntaxError{t.Pos, "bad number " + t.Text}
		}
		return &numNode{f}, nil
	case tkString:
		return &strNode{t.Text}, nil
	case tkBool:
		return &boolNode{t.Text == "TRUE"}, nil
	case tkError:
		return &errNode{t.Text}, nil
	case tkRef:
		return &refNode{t.Ref, t.Pos}, nil
	case tkTable:
		return &tableNode{t.Table, t.Pos}, nil
	case tkLParen:
		x, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		if p.peek().Type == tkComma {
			// (A1:A3,C1:C3): several ranges together.
			u := &unionNode{parts: []Node{x}}
			for p.peek().Type == tkComma {
				p.next()
				y, err := p.expr(0)
				if err != nil {
					return nil, err
				}
				u.parts = append(u.parts, y)
			}
			for _, x := range u.parts {
				if !maybeRef(x) {
					return nil, &SyntaxError{t.Pos, "only references go together with a comma"}
				}
			}
			x = u
		}
		if c := p.next(); c.Type != tkRParen {
			return nil, &SyntaxError{c.Pos, "expected )"}
		}
		return x, nil
	case tkLBrace:
		return p.array(t)
	case tkName:
		if p.peek().Type == tkLParen {
			p.next()
			return p.call(t)
		}
		return &nameNode{t.Text, t.Pos}, nil
	case tkEOF:
		return nil, &SyntaxError{t.Pos, "unexpected end of formula"}
	}
	return nil, &SyntaxError{t.Pos, "unexpected " + t.Text}
}

func (p *parser) call(name Token) (Node, error) {
	fn := strings.ToUpper(name.Text)
	fn = strings.TrimPrefix(fn, "_XLFN.")
	fn = strings.TrimPrefix(fn, "_XLWS.")
	fn = strings.TrimPrefix(fn, "_XLPM.")
	c := &callNode{name: fn, pos: name.Pos}
	if p.peek().Type == tkRParen {
		p.next()
		return c, nil
	}
	for {
		if t := p.peek(); t.Type == tkComma || t.Type == tkRParen {
			c.args = append(c.args, &missingNode{})
		} else {
			arg, err := p.expr(0)
			if err != nil {
				return nil, err
			}
			c.args = append(c.args, arg)
		}
		switch t := p.next(); t.Type {
		case tkComma:
			if p.peek().Type == tkRParen {
				// A trailing comma: f(a,) has a missing last argument.
				c.args = append(c.args, &missingNode{})
				p.next()
				return c, nil
			}
			continue
		case tkRParen:
			return c, nil
		default:
			return nil, &SyntaxError{t.Pos, "expected , or )"}
		}
	}
}

func (p *parser) array(open Token) (Node, error) {
	a := &arrayNode{rows: [][]Node{{}}}
	for {
		var n Node
		t := p.next()
		neg := false
		if t.Type == tkOp && (t.Text == "-" || t.Text == "+") {
			neg = t.Text == "-"
			t = p.next()
			if t.Type != tkNumber {
				return nil, &SyntaxError{t.Pos, "expected a number"}
			}
		}
		switch t.Type {
		case tkNumber:
			f, err := strconv.ParseFloat(t.Text, 64)
			if err != nil {
				return nil, &SyntaxError{t.Pos, "bad number"}
			}
			if neg {
				f = -f
			}
			n = &numNode{f}
		case tkString:
			n = &strNode{t.Text}
		case tkBool:
			n = &boolNode{t.Text == "TRUE"}
		case tkError:
			n = &errNode{t.Text}
		default:
			return nil, &SyntaxError{t.Pos, "array constants hold numbers, text, booleans and errors"}
		}
		row := &a.rows[len(a.rows)-1]
		*row = append(*row, n)
		switch t := p.next(); t.Type {
		case tkComma:
		case tkSemicolon:
			a.rows = append(a.rows, nil)
		case tkRBrace:
			w := len(a.rows[0])
			for _, r := range a.rows {
				if len(r) != w {
					return nil, &SyntaxError{open.Pos, "array rows differ in length"}
				}
			}
			return a, nil
		default:
			return nil, &SyntaxError{t.Pos, "expected , ; or }"}
		}
	}
}

// IsFormula tells whether typed text is a formula: it starts with "=" and
// has more after it. A leading "+" or "-" followed by a reference or
// function also makes a formula in Excel, but here only "=" does.
func IsFormula(s string) bool { return len(s) > 1 && s[0] == '=' }

// Valid tells whether a formula parses.
func Valid(src string) error {
	_, err := Parse(src)
	return err
}

// Refs returns the references of a formula, for highlighting them in the
// editor.
func Refs(src string) []Token {
	toks, err := Lex(src)
	if err != nil {
		return nil
	}
	var out []Token
	for _, t := range toks {
		if t.Type == tkRef {
			out = append(out, t)
		}
	}
	return out
}

// Functions lists the names of the supported functions, sorted.
func Functions() []string {
	names := make([]string, 0, len(funcs))
	for n := range funcs {
		names = append(names, n)
	}
	sortStrings(names)
	return names
}

func refRange(r *RefToken) sheet.Range { return sheet.Range{From: r.From, To: r.To}.Norm() }
