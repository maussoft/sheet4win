package formula

import (
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// array is a rectangle of values, row by row.
type array struct {
	rows, cols int
	v          []sheet.Value
}

func newArray(rows, cols int) *array {
	return &array{rows: rows, cols: cols, v: make([]sheet.Value, rows*cols)}
}

func (a *array) at(r, c int) sheet.Value {
	// A single row or column is repeated along the other axis, as Excel
	// does when it combines arrays of different shapes.
	if a.rows == 1 {
		r = 0
	}
	if a.cols == 1 {
		c = 0
	}
	if r >= a.rows || c >= a.cols {
		return sheet.Err(sheet.ErrNA)
	}
	return a.v[r*a.cols+c]
}

func (a *array) set(r, c int, v sheet.Value) { a.v[r*a.cols+c] = v }

// refVal is a reference to a range of a sheet.
type refVal struct {
	sh *sheet.Sheet
	r  sheet.Range
}

type vkind uint8

const (
	vScalar vkind = iota
	vArray
	vRef
	vLambda
)

// val is the result of evaluating part of a formula: a value, an array or
// a reference.
type val struct {
	kind vkind
	v    sheet.Value
	arr  *array
	ref  refVal
	fn   *lambda
}

func scalar(v sheet.Value) val { return val{v: v} }
func num(f float64) val        { return scalar(sheet.Num(f)) }
func str(s string) val         { return scalar(sheet.Str(s)) }
func boolean(b bool) val       { return scalar(sheet.Boolean(b)) }
func errv(code string) val     { return scalar(sheet.Err(code)) }
func arrVal(a *array) val      { return val{kind: vArray, arr: a} }
func refv(s *sheet.Sheet, r sheet.Range) val {
	return val{kind: vRef, ref: refVal{s, r}}
}

func (v val) isErr() bool { return v.kind == vScalar && v.v.Kind == sheet.Error }

// numOK makes a number value, or #NUM! for infinities and NaN.
func numOK(f float64) val {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return errv(sheet.ErrNum)
	}
	return num(f)
}

// Engine evaluates the formulas of a workbook.
type Engine struct {
	WB *sheet.Workbook
	// Now is the clock of NOW() and TODAY(); Rand the source of RAND().
	Now  func() time.Time
	Rand func() float64

	parsed   map[string]Node
	parseErr map[string]error
	oneValue map[string]Node // see implicit
	state    map[cellKey]uint8
	// Circular lists the cells found in a circular reference in the last
	// recalculation.
	Circular []CellRef
	depth    int
	sheetIx  map[*sheet.Sheet]int
	blocked  *cellKey // the cell where evaluation got too deep

	// While the array formulas are computed, see arrays: their results, the
	// ones without room to spill, and those that keep a stored value.
	result map[cellKey]*sheet.Spill
	stuck  map[cellKey]bool
	kept   map[cellKey]bool

	// KeepStored keeps the value a cell has when its formula gives #NAME?
	// because of a function or name in it that this engine does not know,
	// and the value is something else: the result Excel stored in the file.
	// A #NAME? that comes from another cell is shown as such.
	KeepStored bool
}

// CellRef names a cell of a workbook.
type CellRef struct {
	Sheet int
	Addr  sheet.Addr
}

type cellKey struct {
	s *sheet.Sheet
	a sheet.Addr
}

const (
	stDirty = 0
	stBusy  = 1
	stDone  = 2
)

// maxDepth limits the nesting of formulas that refer to formulas on the Go
// stack; deeper chains are computed bottom up (see compute).
const maxDepth = 400

// NewEngine makes an engine for a workbook.
func NewEngine(wb *sheet.Workbook) *Engine {
	return &Engine{WB: wb, Now: time.Now, Rand: rand.Float64,
		parsed: map[string]Node{}, oneValue: map[string]Node{}, parseErr: map[string]error{}, state: map[cellKey]uint8{}}
}

// Recalc computes every formula of the workbook and stores the results in
// the cells' values.
func Recalc(wb *sheet.Workbook) *Engine {
	e := NewEngine(wb)
	e.Recalc()
	return e
}

// Recalc computes every formula and stores the results.
func (e *Engine) Recalc() {
	e.state = map[cellKey]uint8{}
	e.Circular = nil
	e.sheetIx = map[*sheet.Sheet]int{}
	for i, s := range e.WB.Sheets {
		e.sheetIx[s] = i
	}
	e.oneValue = map[string]Node{} // the names may have changed
	e.result = map[cellKey]*sheet.Spill{}
	e.arrays()
	for _, s := range e.WB.Sheets {
		for _, a := range s.Addrs() {
			if c := s.Cell(a); c != nil && c.Formula != "" {
				e.compute(cellKey{s, a})
			}
		}
	}
}

// compute evaluates a formula cell. A chain of formulas deeper than
// maxDepth is not followed on the Go stack: evaluation backs off at the
// cell where it got too deep, computes that cell first (with a fresh
// stack) and tries again, so chains of any length work.
func (e *Engine) compute(k cellKey) {
	stack := []cellKey{k}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		c := top.s.Cell(top.a)
		if c == nil || c.Formula == "" || e.state[top] == stDone {
			stack = stack[:len(stack)-1]
			continue
		}
		e.blocked = nil
		e.cell(top.s, top.a, c)
		if b := e.blocked; b != nil && e.state[top] != stDone {
			e.blocked = nil
			stack = append(stack, *b)
			continue
		}
		stack = stack[:len(stack)-1]
	}
}

// cell evaluates a formula cell once.
func (e *Engine) cell(s *sheet.Sheet, a sheet.Addr, c *sheet.Cell) sheet.Value {
	k := cellKey{s, a}
	switch e.state[k] {
	case stDone:
		return c.Value
	case stBusy:
		e.Circular = append(e.Circular, CellRef{e.sheetIx[s], a})
		return sheet.Num(0)
	}
	if e.depth > maxDepth {
		if e.blocked == nil {
			e.blocked = &k
		}
		return c.Value
	}
	e.state[k] = stBusy
	e.depth++
	v, spill, unknown := e.evalCell(s, a, c)
	e.depth--
	if e.blocked != nil {
		// Incomplete: a deeper cell is computed first, then this again.
		e.state[k] = stDirty
		return v
	}
	if e.KeepStored && unknown && v.Kind == sheet.Error && v.Str == sheet.ErrName &&
		c.Value.Kind != sheet.Empty && !(c.Value.Kind == sheet.Error && c.Value.Str == sheet.ErrName) {
		v, spill = c.Value, c.Spill
		if spill != nil && e.kept != nil {
			e.kept[k] = true
		}
	}
	if c.Array != sheet.OneValue {
		if e.result != nil {
			e.result[k] = spill
		}
		if spill != nil && e.stuck[k] {
			v, spill = sheet.Err(sheet.ErrSpill), nil
		}
		if spill.Equal(c.Spill) {
			spill = c.Spill
		}
	}
	c.Value, c.Spill = v, spill
	e.state[k] = stDone
	return v
}

func (e *Engine) parse(src string) (Node, error) {
	if n, ok := e.parsed[src]; ok {
		return n, nil
	}
	if err, ok := e.parseErr[src]; ok {
		return nil, err
	}
	n, err := Parse(src)
	if err != nil {
		e.parseErr[src] = err
		return nil, err
	}
	e.parsed[src] = n
	return n, nil
}

// spills tells whether the result of a formula is that of a function newer
// than implicit intersection: the cell shows the first value of a range.
func spills(n Node) bool {
	switch n := n.(type) {
	case *applyNode:
		return true
	case *callNode:
		return futureFuncs[n.name] != "" && n.name != "SINGLE" && n.name != "SWITCH" && n.name != "IFS"
	}
	return false
}

// evalCell evaluates the formula of the cell c at a: its value, all values
// when it is an array formula with more than one, and whether it uses a
// function or name that is not known.
func (e *Engine) evalCell(s *sheet.Sheet, a sheet.Addr, cell *sheet.Cell) (result sheet.Value, spill *sheet.Spill, unknown bool) {
	// A bug in a function must not take the application down.
	defer func() {
		if r := recover(); r != nil {
			result, spill, unknown = sheet.Err(sheet.ErrValue), nil, false
		}
	}()
	n, err := e.parse(cell.Formula)
	if err != nil {
		return sheet.Err(sheet.ErrName), nil, true
	}
	c := &ctx{e: e, sh: s, at: a, arr: cell.Array != sheet.OneValue || spills(n)}
	if cell.Array != sheet.OneValue {
		if cell.Array == sheet.Fixed {
			c.fixed = cell
		}
		result, spill = c.spill(cell, c.eval(n))
		return result, spill, c.unknown
	}
	one := e.oneValue[cell.Formula]
	if one == nil {
		one = implicit(n, e.WB.Names, func(int) {})
		e.oneValue[cell.Formula] = one
	}
	v := c.eval(one)
	if v.kind == vRef && spills(n) {
		v.ref.r.To = v.ref.r.From
	}
	return c.final(v), nil, c.unknown
}

// Eval evaluates a formula (without "=") as if it were in cell a of sheet
// index si, without storing anything. Formula cells it refers to are
// computed if needed.
//
// Of an array it is the first value; a range alone gives the value in the
// row or column of a.
func (e *Engine) Eval(si int, a sheet.Addr, src string) sheet.Value {
	return e.EvalAs(si, a, src, sheet.OneValue)
}

// EvalAs is Eval for a kind of formula.
func (e *Engine) EvalAs(si int, a sheet.Addr, src string, kind sheet.ArrayKind) sheet.Value {
	if e.sheetIx == nil {
		e.sheetIx = map[*sheet.Sheet]int{}
		for i, s := range e.WB.Sheets {
			e.sheetIx[s] = i
		}
	}
	if si < 0 || si >= len(e.WB.Sheets) {
		return sheet.Err(sheet.ErrRef)
	}
	for {
		e.blocked = nil
		v, _, _ := e.evalCell(e.WB.Sheets[si], a, &sheet.Cell{Formula: src, Array: kind})
		b := e.blocked
		if b == nil {
			return v
		}
		e.compute(*b)
	}
}

// ctx is the cell a formula is evaluated in.
type ctx struct {
	e  *Engine
	sh *sheet.Sheet
	at sheet.Addr
	// unknown is set when a function or name is not known.
	unknown bool
	fixed   *sheet.Cell // the cell, for an array formula of fixed size
	arr     bool        // an array formula: a range is an array where one value is needed
	vars    *scope      // the names of LET and LAMBDA
	calls   int         // nesting of LAMBDA calls
	applied int         // LAMBDA calls made
}

// noName is #NAME? for something in the formula itself.
func (c *ctx) noName() val {
	c.unknown = true
	return errv(sheet.ErrName)
}

// final turns the result of a formula into the value of its cell: a
// reference gives its value by implicit intersection, an array its top
// left value.
func (c *ctx) final(v val) sheet.Value {
	switch v.kind {
	case vRef, vLambda:
		v = c.intersect(v)
	case vArray:
		if len(v.arr.v) == 0 {
			return sheet.Err(sheet.ErrCalc)
		}
		v = scalar(v.arr.v[0])
	}
	if v.v.Kind == sheet.Empty {
		return sheet.Num(0) // =A1 with A1 empty shows 0
	}
	return v.v
}

// value reads a cell, computing its formula first if needed.
func (c *ctx) value(s *sheet.Sheet, a sheet.Addr) sheet.Value {
	cell := s.Cell(a)
	if cell != nil && cell.Formula != "" {
		return c.e.cell(s, a, cell)
	}
	if cell != nil && cell.Value.Kind != sheet.Empty {
		return cell.Value
	}
	if r, ok := s.SpillAt(a); ok {
		if from := s.Cell(r.From); from != nil && from.Formula != "" {
			if v := c.e.cell(s, r.From, from); c.e.state[cellKey{s, r.From}] == stBusy {
				return v // circular
			}
			return s.Value(a)
		}
	}
	return sheet.Value{}
}

// intersect reduces a reference to one value: a single cell is its value;
// a column range gives the cell in the formula's row, a row range the cell
// in its column (Excel's implicit intersection).
func (c *ctx) intersect(v val) val {
	switch v.kind {
	case vScalar:
		return v
	case vLambda:
		return scalar(v.v)
	case vArray:
		if len(v.arr.v) == 0 {
			return errv(sheet.ErrValue)
		}
		return scalar(v.arr.v[0])
	}
	r := v.ref.r
	switch {
	case r.From == r.To:
		return scalar(c.value(v.ref.sh, r.From))
	case r.From.Col == r.To.Col && c.at.Row >= r.From.Row && c.at.Row <= r.To.Row:
		return scalar(c.value(v.ref.sh, sheet.Addr{Row: c.at.Row, Col: r.From.Col}))
	case r.From.Row == r.To.Row && c.at.Col >= r.From.Col && c.at.Col <= r.To.Col:
		return scalar(c.value(v.ref.sh, sheet.Addr{Row: r.From.Row, Col: c.at.Col}))
	}
	return errv(sheet.ErrValue)
}

// clip limits a range to the part of the sheet that has cells: whole
// columns stop at the last used row.
func clip(s *sheet.Sheet, r sheet.Range) sheet.Range {
	if r.Rows()*r.Cols() <= 65536 {
		return r
	}
	rows, cols := s.Extent()
	if r.To.Row >= rows {
		r.To.Row = max(r.From.Row, rows-1)
	}
	if r.To.Col >= cols {
		r.To.Col = max(r.From.Col, cols-1)
	}
	return r
}

// toArray turns a value into an array: a reference gives the values of its
// cells (clipped to the used part of the sheet), a scalar a 1x1 array.
func (c *ctx) toArray(v val) *array {
	switch v.kind {
	case vArray:
		return v.arr
	case vRef:
		r := clip(v.ref.sh, v.ref.r)
		a := newArray(r.Rows(), r.Cols())
		for row := 0; row < a.rows; row++ {
			for col := 0; col < a.cols; col++ {
				a.v[row*a.cols+col] = c.value(v.ref.sh, sheet.Addr{Row: r.From.Row + row, Col: r.From.Col + col})
			}
		}
		return a
	}
	a := newArray(1, 1)
	a.v[0] = v.v
	return a
}

// each calls f for every value of a reference or array, row by row, and
// for a scalar once. For references only the cells that exist are
// visited when the range is large, in row order.
func (c *ctx) each(v val, f func(sheet.Value) bool) {
	switch v.kind {
	case vScalar, vLambda:
		f(v.v)
	case vArray:
		for _, x := range v.arr.v {
			if !f(x) {
				return
			}
		}
	case vRef:
		r := v.ref.r
		s := v.ref.sh
		if r.Rows()*r.Cols() > 4*s.Len()+64 {
			for _, a := range s.ShownAddrs() {
				if r.Contains(a) && !f(c.value(s, a)) {
					return
				}
			}
			return
		}
		for row := r.From.Row; row <= r.To.Row; row++ {
			for col := r.From.Col; col <= r.To.Col; col++ {
				if !f(c.value(s, sheet.Addr{Row: row, Col: col})) {
					return
				}
			}
		}
	}
}

// ---- evaluation ----

func (c *ctx) eval(n Node) val {
	if c.e.blocked != nil {
		return errv(sheet.ErrCalc) // backing off, see compute
	}
	switch n := n.(type) {
	case *numNode:
		return num(n.v)
	case *strNode:
		return str(n.v)
	case *boolNode:
		return boolean(n.v)
	case *errNode:
		return errv(n.code)
	case *missingNode:
		return scalar(sheet.Value{})
	case *refNode:
		return c.ref(n.ref)
	case *rangeNode:
		a, b := c.eval(n.a), c.eval(n.b)
		if a.isErr() {
			return a
		}
		if b.isErr() {
			return b
		}
		if a.kind != vRef || b.kind != vRef || a.ref.sh != b.ref.sh {
			return errv(sheet.ErrValue)
		}
		r := sheet.Range{From: a.ref.r.From, To: b.ref.r.To}
		r = sheet.Range{
			From: sheet.Addr{Row: min(a.ref.r.From.Row, b.ref.r.From.Row), Col: min(a.ref.r.From.Col, b.ref.r.From.Col)},
			To:   sheet.Addr{Row: max(a.ref.r.To.Row, b.ref.r.To.Row), Col: max(a.ref.r.To.Col, b.ref.r.To.Col)},
		}
		return refv(a.ref.sh, r)
	case *nameNode:
		return c.name(n.name)
	case *tableNode:
		return c.table(n.ref)
	case *arrayNode:
		a := newArray(len(n.rows), len(n.rows[0]))
		for i, row := range n.rows {
			for j, x := range row {
				a.set(i, j, c.eval(x).v)
			}
		}
		return arrVal(a)
	case *unaryNode:
		return c.unary(n)
	case *commonNode:
		a, b := c.eval(n.a), c.eval(n.b)
		if a.isErr() {
			return a
		}
		if b.isErr() {
			return b
		}
		if a.kind != vRef || b.kind != vRef {
			return errv(sheet.ErrValue)
		}
		x, y := a.ref.r, b.ref.r
		if a.ref.sh != b.ref.sh || !x.Overlaps(y) {
			return errv(sheet.ErrNull)
		}
		return refv(a.ref.sh, sheet.Range{
			From: sheet.Addr{Row: max(x.From.Row, y.From.Row), Col: max(x.From.Col, y.From.Col)},
			To:   sheet.Addr{Row: min(x.To.Row, y.To.Row), Col: min(x.To.Col, y.To.Col)},
		})
	case *unionNode:
		var refs []val
		for _, p := range n.parts {
			v := c.eval(p)
			if v.isErr() {
				return v
			}
			if v.kind != vRef {
				return errv(sheet.ErrValue)
			}
			refs = append(refs, v)
		}
		return c.together(refs)
	case *binNode:
		return c.binary(n)
	case *callNode:
		return c.call(n)
	case *applyNode:
		v := c.eval(n.f)
		if v.kind == vLambda {
			return c.applyNodes(v.fn, n.args)
		}
		if v.isErr() {
			return v
		}
		return errv(sheet.ErrValue)
	}
	return errv(sheet.ErrValue)
}

// together is the values of several references, below each other.
func (c *ctx) together(refs []val) val {
	a := newArray(0, 1)
	for _, v := range refs {
		a.v = append(a.v, c.toArray(v).v...)
	}
	a.rows = len(a.v)
	return arrVal(a)
}

func (c *ctx) ref(r *RefToken) val {
	if r.Invalid {
		return errv(sheet.ErrRef)
	}
	if r.Last != "" {
		// The same cells of all sheets from one to another.
		first, last := c.e.WB.SheetIndex(r.Sheet), c.e.WB.SheetIndex(r.Last)
		if first < 0 || last < 0 {
			return errv(sheet.ErrRef)
		}
		var refs []val
		for i := min(first, last); i <= max(first, last); i++ {
			refs = append(refs, refv(c.e.WB.Sheets[i], refRange(r)))
		}
		return c.together(refs)
	}
	s := c.sh
	if r.Sheet != "" {
		s = c.e.WB.Sheet(r.Sheet)
		if s == nil {
			return errv(sheet.ErrRef)
		}
	}
	return refv(s, refRange(r))
}

// name evaluates a defined name, or the name of a table: its data.
func (c *ctx) name(name string) val {
	if s := c.vars.find(name); s != nil {
		return s.v
	}
	for k, def := range c.e.WB.Names {
		if strings.EqualFold(k, name) {
			n, err := c.e.parse(def)
			if err != nil {
				return c.noName()
			}
			if c.e.depth > maxDepth {
				return c.noName()
			}
			c.e.depth++
			vars, arr := c.vars, c.arr
			c.vars, c.arr = nil, true
			v := c.eval(n)
			c.vars, c.arr = vars, arr
			c.e.depth--
			return v
		}
	}
	return c.table(&TableRef{Table: name}) // or #NAME?
}

// mapArgs applies a scalar operation element by element when any operand
// is an array or a multi-cell range, as Excel does in array formulas.
func (c *ctx) mapArgs(args []val, f func([]sheet.Value) sheet.Value) val {
	rows, cols := 1, 1
	multi := false
	arrs := make([]*array, len(args))
	for i, a := range args {
		if a.kind == vArray || a.kind == vRef && a.ref.r.From != a.ref.r.To {
			arrs[i] = c.toArray(a)
			multi = true
			rows, cols = max(rows, arrs[i].rows), max(cols, arrs[i].cols)
		}
	}
	vals := make([]sheet.Value, len(args))
	if !multi {
		for i, a := range args {
			vals[i] = c.intersect(a).v
		}
		return scalar(f(vals))
	}
	out := newArray(rows, cols)
	for r := 0; r < rows; r++ {
		for col := 0; col < cols; col++ {
			for i, a := range args {
				if arrs[i] != nil {
					// Arrays that are too small give #N/A outside.
					arr := arrs[i]
					if arr.rows != 1 && r >= arr.rows || arr.cols != 1 && col >= arr.cols {
						vals[i] = sheet.Err(sheet.ErrNA)
					} else {
						vals[i] = arr.at(r, col)
					}
				} else {
					vals[i] = c.intersect(a).v
				}
			}
			out.set(r, col, f(vals))
		}
	}
	return arrVal(out)
}

func (c *ctx) unary(n *unaryNode) val {
	x := c.eval(n.x)
	return c.mapArgs([]val{x}, func(v []sheet.Value) sheet.Value {
		f, err := toNum(v[0])
		if err != nil {
			return *err
		}
		switch n.op {
		case "-":
			return sheet.Num(-f)
		case "%":
			return sheet.Num(f / 100)
		}
		return sheet.Num(f)
	})
}

func (c *ctx) binary(n *binNode) val {
	a, b := c.eval(n.a), c.eval(n.b)
	return c.mapArgs([]val{a, b}, func(v []sheet.Value) sheet.Value { return binop(n.op, v[0], v[1]) })
}

func binop(op string, a, b sheet.Value) sheet.Value {
	switch op {
	case "&":
		if a.IsError() {
			return a
		}
		if b.IsError() {
			return b
		}
		return sheet.Str(toStr(a) + toStr(b))
	case "=", "<>", "<", "<=", ">", ">=":
		if a.IsError() {
			return a
		}
		if b.IsError() {
			return b
		}
		r := compare(a, b)
		switch op {
		case "=":
			return sheet.Boolean(r == 0)
		case "<>":
			return sheet.Boolean(r != 0)
		case "<":
			return sheet.Boolean(r < 0)
		case "<=":
			return sheet.Boolean(r <= 0)
		case ">":
			return sheet.Boolean(r > 0)
		default:
			return sheet.Boolean(r >= 0)
		}
	}
	x, err := toNum(a)
	if err != nil {
		return *err
	}
	y, err := toNum(b)
	if err != nil {
		return *err
	}
	var r float64
	switch op {
	case "+":
		r = x + y
	case "-":
		r = x - y
	case "*":
		r = x * y
	case "/":
		if y == 0 {
			return sheet.Err(sheet.ErrDiv0)
		}
		r = x / y
	case "^":
		if x == 0 && y == 0 {
			return sheet.Err(sheet.ErrNum)
		}
		if x == 0 && y < 0 {
			return sheet.Err(sheet.ErrDiv0)
		}
		r = math.Pow(x, y)
	}
	if math.IsNaN(r) || math.IsInf(r, 0) {
		return sheet.Err(sheet.ErrNum)
	}
	// Sums and differences are rounded like Excel does when the result is
	// tiny compared to the operands: 0.1+0.2-0.3 is 0, not 5.55E-17.
	if (op == "+" || op == "-") && r != 0 && math.Abs(r) < math.Max(math.Abs(x), math.Abs(y))*1e-15 {
		r = 0
	}
	return sheet.Num(r)
}

// ---- coercion ----

// toNum converts a value to a number as arithmetic does: text that reads as
// a number, date or percentage converts, other text is #VALUE!.
func toNum(v sheet.Value) (float64, *sheet.Value) {
	switch v.Kind {
	case sheet.Number, sheet.Bool:
		return v.Num, nil
	case sheet.Empty:
		return 0, nil
	case sheet.Text:
		if f, ok := textToNum(v.Str); ok {
			return f, nil
		}
		e := sheet.Err(sheet.ErrValue)
		return 0, &e
	}
	return 0, &v
}

func textToNum(s string) (float64, bool) {
	if strings.TrimSpace(s) == "" {
		return 0, false
	}
	pv, _ := numfmt.ParseInput(s, false)
	if pv.Kind == sheet.Number {
		return pv.Num, true
	}
	return 0, false
}

// toStr converts a value to text as & and the text functions do.
func toStr(v sheet.Value) string {
	if v.Kind == sheet.Empty {
		return ""
	}
	return v.String()
}

// toBool converts a value to a boolean as IF and AND do.
func toBool(v sheet.Value) (bool, *sheet.Value) {
	switch v.Kind {
	case sheet.Number, sheet.Bool:
		return v.Num != 0, nil
	case sheet.Empty:
		return false, nil
	case sheet.Text:
		switch strings.ToUpper(strings.TrimSpace(v.Str)) {
		case "TRUE":
			return true, nil
		case "FALSE":
			return false, nil
		}
		e := sheet.Err(sheet.ErrValue)
		return false, &e
	}
	return false, &v
}

// typeRank orders values of different types: numbers < text < booleans.
func typeRank(v sheet.Value) int {
	switch v.Kind {
	case sheet.Number:
		return 0
	case sheet.Text:
		return 1
	case sheet.Bool:
		return 2
	case sheet.Error:
		return 3
	}
	return -1
}

// compare compares two values as the comparison operators do: an empty
// value is 0, "" or FALSE depending on the other side; text compares
// case-insensitively.
func compare(a, b sheet.Value) int {
	if a.Kind == sheet.Empty {
		a = emptyAs(b)
	}
	if b.Kind == sheet.Empty {
		b = emptyAs(a)
	}
	ra, rb := typeRank(a), typeRank(b)
	if ra != rb {
		if ra < rb {
			return -1
		}
		return 1
	}
	switch a.Kind {
	case sheet.Number, sheet.Bool:
		switch {
		case a.Num == b.Num || approxEqual(a.Num, b.Num):
			return 0
		case a.Num < b.Num:
			return -1
		}
		return 1
	case sheet.Text:
		return compareText(a.Str, b.Str)
	}
	return 0
}

func emptyAs(other sheet.Value) sheet.Value {
	switch other.Kind {
	case sheet.Text:
		return sheet.Str("")
	case sheet.Bool:
		return sheet.Boolean(false)
	}
	return sheet.Num(0)
}

func compareText(a, b string) int {
	return strings.Compare(foldCase(a), foldCase(b))
}

func foldCase(s string) string { return strings.ToLower(s) }

func sortStrings(s []string) { sort.Strings(s) }

// approxEqual tells whether two numbers are equal in their first 15
// significant digits, as Excel compares them: 0.1+0.2=0.3 is TRUE.
func approxEqual(a, b float64) bool {
	if a == 0 || b == 0 || math.Signbit(a) != math.Signbit(b) {
		return false
	}
	return math.Abs(a-b) <= math.Max(math.Abs(a), math.Abs(b))*1e-15*2
}
