package formula

import (
	"math"
	"slices"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// fnDef is a function: eager functions get their arguments evaluated,
// lazy ones (IF, IFERROR, CHOOSE, ...) evaluate what they need.
type fnDef struct {
	min, max int // max -1 is any number
	f        func(c *ctx, args []val) val
	lazy     func(c *ctx, args []Node) val
	// single tells which arguments take one value: given an array there,
	// the function is computed for each element.
	single func(i int) bool
	mapped bool // f does that itself
}

var funcs = map[string]*fnDef{}

func reg(name string, min, max int, f func(c *ctx, args []val) val) {
	if single := moreSingles[name]; single != nil {
		regLift(name, min, max, single, f)
		return
	}
	funcs[name] = &fnDef{min: min, max: max, f: f}
}

// regLift registers a function that takes one value for some arguments, see
// lift.
func regLift(name string, min, max int, single func(i int) bool, f func(c *ctx, args []val) val) {
	funcs[name] = &fnDef{min: min, max: max, f: lift(single, f), single: single}
}

func anyArg(int) bool { return true }

// moreSingles are the arguments that take one value, for functions
// registered with reg.
var moreSingles = map[string]func(i int) bool{
	"ADDRESS": anyArg, "DATE": anyArg, "DATEDIF": anyArg, "DDB": anyArg, "EFFECT": anyArg, "FV": anyArg,
	"HYPERLINK": anyArg, "IPMT": anyArg, "NOMINAL": anyArg, "NPER": anyArg, "PMT": anyArg, "PPMT": anyArg,
	"PV": anyArg, "RANDBETWEEN": anyArg, "RATE": anyArg, "REGEXTEST": anyArg, "REGEXREPLACE": anyArg,
	"SLN": anyArg, "SYD": anyArg, "TEXTAFTER": argAt(0, 2, 3, 4, 5), "TEXTBEFORE": argAt(0, 2, 3, 4, 5),
	"TIME": anyArg, "FORECAST": argAt(0), "FORECAST.LINEAR": argAt(0), "INDEX": argAt(1, 2),
	"NETWORKDAYS": argAt(0, 1), "NETWORKDAYS.INTL": argAt(0, 1), "WORKDAY": argAt(0, 1),
	"WORKDAY.INTL": argAt(0, 1), "PROB": argAt(2, 3), "SUBTOTAL": argAt(0), "Z.TEST": argAt(1),
	"NPV": argAt(0), "REGEXEXTRACT": argAt(0, 1),
}

func regLazy(name string, min, max int, f func(c *ctx, args []Node) val) {
	funcs[name] = &fnDef{min: min, max: max, lazy: f}
}

// regScalar registers a function of scalar arguments; given arrays or
// ranges it is applied element by element.
func regScalar(name string, min, max int, f func(args []sheet.Value) sheet.Value) {
	reg(name, min, max, func(c *ctx, args []val) val { return c.mapArgs(args, f) })
	funcs[name].single, funcs[name].mapped = anyArg, true
}

// regNum registers a function of numbers.
func regNum(name string, min, max int, f func(x []float64) sheet.Value) {
	regScalar(name, min, max, func(args []sheet.Value) sheet.Value {
		xs := make([]float64, len(args))
		for i, a := range args {
			x, err := toNum(a)
			if err != nil {
				return *err
			}
			xs[i] = x
		}
		return f(xs)
	})
}

// lift makes a function that takes single values for some arguments (single
// tells which, by index) accept arrays there: it is computed for every
// element, so SUM(COUNTIF(A:A,{"x","y"})) counts both. A range is an array in
// an array formula; else it gives one value, by implicit intersection.
func lift(single func(i int) bool, f func(c *ctx, args []val) val) func(c *ctx, args []val) val {
	return func(c *ctx, args []val) val {
		var at []int
		var arrs []val
		for i, a := range args {
			if !single(i) {
				continue
			}
			if a.kind == vRef && c.arr && a.ref.r.From != a.ref.r.To {
				a = arrVal(c.toArray(a))
			}
			if a.kind == vArray && len(a.arr.v) > 0 {
				at = append(at, i)
				arrs = append(arrs, a)
			}
		}
		if at == nil {
			return f(c, args)
		}
		one := append([]val(nil), args...)
		size := 1
		for _, a := range arrs {
			size = max(size, len(a.arr.v))
		}
		if size == 1 {
			for j, i := range at {
				one[i] = scalar(arrs[j].arr.v[0])
			}
			return f(c, one)
		}
		// Equal elements are computed once: a whole column of criteria has
		// many blanks, and each takes a pass over the range.
		type key [2]sheet.Value
		done := map[key]sheet.Value{}
		return c.mapArgs(arrs, func(x []sheet.Value) sheet.Value {
			var k key
			if len(x) <= len(k) {
				copy(k[:], x)
				if v, ok := done[k]; ok {
					return v
				}
			}
			for j, i := range at {
				one[i] = scalar(x[j])
			}
			v := f(c, one)
			if v.kind == vArray && len(v.arr.v) > 0 {
				v = scalar(v.arr.v[0])
			}
			res := c.intersect(v).v
			if len(x) <= len(k) {
				done[k] = res
			}
			return res
		})
	}
}

// argAt is for lift: the arguments with these indexes.
func argAt(idx ...int) func(int) bool {
	return func(i int) bool { return slices.Contains(idx, i) }
}

// Criteria of COUNTIFS (range, criterion, ...) and of SUMIFS (the range to
// sum first), for lift.
func oddArgs(i int) bool  { return i%2 == 1 }
func evenArgs(i int) bool { return i > 0 && i%2 == 0 }

func (c *ctx) call(n *callNode) val {
	def := funcs[n.name]
	if def == nil || c.vars.find(n.name) != nil {
		// A name that holds a LAMBDA.
		v := c.name(n.name)
		if v.kind == vLambda {
			return c.applyNodes(v.fn, n.args)
		}
		if v.isErr() {
			return v
		}
		return errv(sheet.ErrValue)
	}
	if len(n.args) < def.min || def.max >= 0 && len(n.args) > def.max {
		return errv(sheet.ErrValue)
	}
	if def.lazy != nil {
		return def.lazy(c, n.args)
	}
	if len(n.args) > 0 {
		if u, ok := n.args[0].(*unionNode); ok && (n.name == "AREAS" || n.name == "INDEX") {
			return c.areas(n, u)
		}
	}
	args := make([]val, len(n.args))
	arr := c.arr
	if n.name == "SUMPRODUCT" || n.name == "MMULT" {
		c.arr = true // these take arrays in any formula
	}
	for i, a := range n.args {
		args[i] = c.eval(a)
	}
	c.arr = arr
	return def.f(c, args)
}

func nval(f float64) sheet.Value { return sheet.Num(f) }

func numResult(f float64) sheet.Value {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return sheet.Err(sheet.ErrNum)
	}
	return sheet.Num(f)
}

func errValue(code string) sheet.Value { return sheet.Err(code) }

// scalarOf is the single value of an argument (implicit intersection).
func (c *ctx) scalarOf(v val) sheet.Value { return c.intersect(v).v }

// numOf converts an argument to a number.
func (c *ctx) numOf(v val) (float64, *sheet.Value) { return toNum(c.scalarOf(v)) }

// strOf converts an argument to text.
func (c *ctx) strOf(v val) (string, *sheet.Value) {
	s := c.scalarOf(v)
	if s.IsError() {
		return "", &s
	}
	return toStr(s), nil
}

func (c *ctx) intOf(v val) (int, *sheet.Value) {
	f, err := c.numOf(v)
	if err != nil {
		return 0, err
	}
	if math.Abs(f) > 1e15 {
		e := sheet.Err(sheet.ErrNum)
		return 0, &e
	}
	return int(math.Trunc(f)), nil
}

func (c *ctx) boolOf(v val) (bool, *sheet.Value) { return toBool(c.scalarOf(v)) }

// isMissing tells whether an argument was left out: f(a,,b).
func isMissing(v val) bool { return v.kind == vScalar && v.v.Kind == sheet.Empty }

// collect gathers the numbers of aggregate arguments (SUM, AVERAGE, MAX,
// ...). Numbers typed as arguments count, also as text ("5") or booleans;
// in references and arrays only numbers count, unless all is set (the
// "A" functions), which counts text as 0 and booleans as 1 or 0.
func (c *ctx) collect(args []val, all bool) ([]float64, *sheet.Value) {
	var out []float64
	for _, a := range args {
		if a.kind == vScalar {
			v := a.v
			switch v.Kind {
			case sheet.Error:
				return nil, &v
			case sheet.Text:
				f, ok := textToNum(v.Str)
				if !ok {
					e := sheet.Err(sheet.ErrValue)
					return nil, &e
				}
				out = append(out, f)
			case sheet.Number, sheet.Bool:
				out = append(out, v.Num)
			case sheet.Empty:
				out = append(out, 0)
			}
			continue
		}
		var bad *sheet.Value
		c.each(a, func(v sheet.Value) bool {
			switch v.Kind {
			case sheet.Number:
				out = append(out, v.Num)
			case sheet.Error:
				bad = &v
				return false
			case sheet.Bool:
				if all {
					out = append(out, v.Num)
				}
			case sheet.Text:
				if all {
					out = append(out, 0)
				}
			}
			return true
		})
		if bad != nil {
			return nil, bad
		}
	}
	return out, nil
}

// values lists the values of an argument: a reference or array gives all
// its cells (row by row), a scalar itself.
func (c *ctx) values(v val) []sheet.Value {
	switch v.kind {
	case vScalar:
		return []sheet.Value{v.v}
	}
	return c.toArray(v).v
}

// ---- math ----

func sum(xs []float64) float64 {
	// Kahan summation keeps long columns of cents exact.
	var s, comp float64
	for _, x := range xs {
		y := x - comp
		t := s + y
		comp = (t - s) - y
		s = t
	}
	return s
}

func init() {
	reg("SUM", 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, false)
		if err != nil {
			return scalar(*err)
		}
		return numOK(sum(xs))
	})
	reg("PRODUCT", 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, false)
		if err != nil {
			return scalar(*err)
		}
		if len(xs) == 0 {
			return num(0)
		}
		p := 1.0
		for _, x := range xs {
			p *= x
		}
		return numOK(p)
	})
	reg("SUMSQ", 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, false)
		if err != nil {
			return scalar(*err)
		}
		s := 0.0
		for _, x := range xs {
			s += x * x
		}
		return numOK(s)
	})
	regNum("ABS", 1, 1, func(x []float64) sheet.Value { return nval(math.Abs(x[0])) })
	regNum("SIGN", 1, 1, func(x []float64) sheet.Value {
		switch {
		case x[0] > 0:
			return nval(1)
		case x[0] < 0:
			return nval(-1)
		}
		return nval(0)
	})
	regNum("INT", 1, 1, func(x []float64) sheet.Value { return nval(math.Floor(x[0])) })
	regNum("TRUNC", 1, 2, func(x []float64) sheet.Value {
		d := 0.0
		if len(x) > 1 {
			d = math.Trunc(x[1])
		}
		p := math.Pow(10, d)
		return numResult(math.Trunc(roundSig(x[0]*p)) / p)
	})
	regNum("ROUND", 2, 2, func(x []float64) sheet.Value { return numResult(roundHalfAway(x[0], int(math.Trunc(x[1])))) })
	regNum("ROUNDUP", 2, 2, func(x []float64) sheet.Value { return numResult(roundDir(x[0], int(math.Trunc(x[1])), true)) })
	regNum("ROUNDDOWN", 2, 2, func(x []float64) sheet.Value { return numResult(roundDir(x[0], int(math.Trunc(x[1])), false)) })
	regNum("MROUND", 2, 2, func(x []float64) sheet.Value {
		n, m := x[0], x[1]
		if m == 0 {
			return nval(0)
		}
		if n*m < 0 {
			return errValue(sheet.ErrNum)
		}
		return numResult(roundHalfAway(n/m, 0) * m)
	})
	regNum("CEILING", 1, 2, func(x []float64) sheet.Value {
		n, sig := x[0], 1.0
		if len(x) > 1 {
			sig = x[1]
		}
		if sig == 0 {
			return nval(0)
		}
		if n > 0 && sig < 0 {
			return errValue(sheet.ErrNum)
		}
		if n < 0 && sig > 0 {
			// Excel 2010+: rounds toward zero... towards +infinity.
			return numResult(math.Ceil(roundSig(n/sig)) * sig)
		}
		if sig < 0 {
			return numResult(-math.Ceil(roundSig(-n/-sig)) * -sig)
		}
		return numResult(math.Ceil(roundSig(n/sig)) * sig)
	})
	regNum("CEILING.MATH", 1, 3, func(x []float64) sheet.Value {
		n, sig, mode := x[0], 1.0, 0.0
		if len(x) > 1 {
			sig = math.Abs(x[1])
		}
		if len(x) > 2 {
			mode = x[2]
		}
		if sig == 0 {
			return nval(0)
		}
		if n < 0 && mode != 0 {
			return numResult(-math.Ceil(roundSig(-n/sig)) * sig)
		}
		return numResult(math.Ceil(roundSig(n/sig)) * sig)
	})
	regNum("CEILING.PRECISE", 1, 2, func(x []float64) sheet.Value {
		n, sig := x[0], 1.0
		if len(x) > 1 {
			sig = math.Abs(x[1])
		}
		if sig == 0 {
			return nval(0)
		}
		return numResult(math.Ceil(roundSig(n/sig)) * sig)
	})
	funcs["ISO.CEILING"] = funcs["CEILING.PRECISE"]
	regNum("FLOOR", 1, 2, func(x []float64) sheet.Value {
		n, sig := x[0], 1.0
		if len(x) > 1 {
			sig = x[1]
		}
		if sig == 0 {
			if n == 0 {
				return nval(0)
			}
			return errValue(sheet.ErrDiv0)
		}
		if n > 0 && sig < 0 {
			return errValue(sheet.ErrNum)
		}
		if sig < 0 {
			return numResult(-math.Floor(roundSig(-n/-sig)) * -sig)
		}
		return numResult(math.Floor(roundSig(n/sig)) * sig)
	})
	regNum("FLOOR.MATH", 1, 3, func(x []float64) sheet.Value {
		n, sig, mode := x[0], 1.0, 0.0
		if len(x) > 1 {
			sig = math.Abs(x[1])
		}
		if len(x) > 2 {
			mode = x[2]
		}
		if sig == 0 {
			return nval(0)
		}
		if n < 0 && mode != 0 {
			return numResult(-math.Floor(roundSig(-n/sig)) * sig)
		}
		return numResult(math.Floor(roundSig(n/sig)) * sig)
	})
	regNum("FLOOR.PRECISE", 1, 2, func(x []float64) sheet.Value {
		n, sig := x[0], 1.0
		if len(x) > 1 {
			sig = math.Abs(x[1])
		}
		if sig == 0 {
			return nval(0)
		}
		return numResult(math.Floor(roundSig(n/sig)) * sig)
	})
	regNum("MOD", 2, 2, func(x []float64) sheet.Value {
		n, d := x[0], x[1]
		if d == 0 {
			return errValue(sheet.ErrDiv0)
		}
		m := n - d*math.Floor(n/d)
		if math.Abs(m-d) < math.Abs(d)*1e-15 {
			m = 0
		}
		return numResult(m)
	})
	regNum("QUOTIENT", 2, 2, func(x []float64) sheet.Value {
		if x[1] == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return numResult(math.Trunc(x[0] / x[1]))
	})
	regNum("POWER", 2, 2, func(x []float64) sheet.Value { return binop("^", nval(x[0]), nval(x[1])) })
	regNum("SQRT", 1, 1, func(x []float64) sheet.Value {
		if x[0] < 0 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Sqrt(x[0]))
	})
	regNum("SQRTPI", 1, 1, func(x []float64) sheet.Value {
		if x[0] < 0 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Sqrt(x[0] * math.Pi))
	})
	regNum("EXP", 1, 1, func(x []float64) sheet.Value { return numResult(math.Exp(x[0])) })
	regNum("LN", 1, 1, func(x []float64) sheet.Value {
		if x[0] <= 0 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Log(x[0]))
	})
	regNum("LOG10", 1, 1, func(x []float64) sheet.Value {
		if x[0] <= 0 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Log10(x[0]))
	})
	regNum("LOG", 1, 2, func(x []float64) sheet.Value {
		base := 10.0
		if len(x) > 1 {
			base = x[1]
		}
		if x[0] <= 0 || base <= 0 {
			return errValue(sheet.ErrNum)
		}
		if base == 1 {
			return errValue(sheet.ErrDiv0)
		}
		if base == 10 {
			return nval(math.Log10(x[0]))
		}
		return nval(math.Log(x[0]) / math.Log(base))
	})
	reg("PI", 0, 0, func(c *ctx, args []val) val { return num(math.Pi) })
	trig := map[string]func(float64) float64{
		"SIN": math.Sin, "COS": math.Cos, "TAN": math.Tan, "ATAN": math.Atan,
		"SINH": math.Sinh, "COSH": math.Cosh, "TANH": math.Tanh, "ASINH": math.Asinh,
	}
	for name, f := range trig {
		regNum(name, 1, 1, func(x []float64) sheet.Value { return numResult(f(x[0])) })
	}
	regNum("ASIN", 1, 1, func(x []float64) sheet.Value {
		if x[0] < -1 || x[0] > 1 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Asin(x[0]))
	})
	regNum("ACOS", 1, 1, func(x []float64) sheet.Value {
		if x[0] < -1 || x[0] > 1 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Acos(x[0]))
	})
	regNum("ACOSH", 1, 1, func(x []float64) sheet.Value {
		if x[0] < 1 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Acosh(x[0]))
	})
	regNum("ATANH", 1, 1, func(x []float64) sheet.Value {
		if x[0] <= -1 || x[0] >= 1 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Atanh(x[0]))
	})
	regNum("ATAN2", 2, 2, func(x []float64) sheet.Value {
		// Excel's argument order is x, y.
		if x[0] == 0 && x[1] == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return nval(math.Atan2(x[1], x[0]))
	})
	regNum("COT", 1, 1, func(x []float64) sheet.Value {
		if x[0] == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return numResult(1 / math.Tan(x[0]))
	})
	regNum("SEC", 1, 1, func(x []float64) sheet.Value { return numResult(1 / math.Cos(x[0])) })
	regNum("CSC", 1, 1, func(x []float64) sheet.Value {
		if x[0] == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return numResult(1 / math.Sin(x[0]))
	})
	regNum("DEGREES", 1, 1, func(x []float64) sheet.Value { return nval(x[0] * 180 / math.Pi) })
	regNum("RADIANS", 1, 1, func(x []float64) sheet.Value { return nval(x[0] * math.Pi / 180) })
	regNum("EVEN", 1, 1, func(x []float64) sheet.Value {
		n := math.Ceil(math.Abs(x[0]))
		if math.Mod(n, 2) != 0 {
			n++
		}
		return nval(math.Copysign(n, x[0]))
	})
	regNum("ODD", 1, 1, func(x []float64) sheet.Value {
		n := math.Ceil(math.Abs(x[0]))
		if math.Mod(n, 2) == 0 {
			n++
		}
		return nval(math.Copysign(n, x[0]))
	})
	regNum("FACT", 1, 1, func(x []float64) sheet.Value {
		n := math.Trunc(x[0])
		if n < 0 || n > 170 {
			return errValue(sheet.ErrNum)
		}
		r := 1.0
		for i := 2.0; i <= n; i++ {
			r *= i
		}
		return numResult(r)
	})
	regNum("FACTDOUBLE", 1, 1, func(x []float64) sheet.Value {
		n := math.Trunc(x[0])
		if n < -1 || n > 300 {
			return errValue(sheet.ErrNum)
		}
		r := 1.0
		for i := n; i > 1; i -= 2 {
			r *= i
		}
		return numResult(r)
	})
	regNum("COMBIN", 2, 2, func(x []float64) sheet.Value {
		n, k := math.Trunc(x[0]), math.Trunc(x[1])
		if n < 0 || k < 0 || k > n {
			return errValue(sheet.ErrNum)
		}
		return numResult(math.Round(binomial(n, k)))
	})
	regNum("COMBINA", 2, 2, func(x []float64) sheet.Value {
		n, k := math.Trunc(x[0]), math.Trunc(x[1])
		if n < 0 || k < 0 || n == 0 && k > 0 {
			return errValue(sheet.ErrNum)
		}
		if k == 0 {
			return nval(1)
		}
		return numResult(math.Round(binomial(n+k-1, k)))
	})
	regNum("PERMUT", 2, 2, func(x []float64) sheet.Value {
		n, k := math.Trunc(x[0]), math.Trunc(x[1])
		if n < 0 || k < 0 || k > n || k > 1e6 {
			return errValue(sheet.ErrNum)
		}
		r := 1.0
		for i := 0.0; i < k; i++ {
			r *= n - i
		}
		return numResult(r)
	})
	reg("GCD", 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, false)
		if err != nil {
			return scalar(*err)
		}
		g := 0.0
		for _, x := range xs {
			x = math.Trunc(x)
			if x < 0 {
				return errv(sheet.ErrNum)
			}
			g = gcd(g, x)
		}
		return num(g)
	})
	reg("LCM", 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, false)
		if err != nil {
			return scalar(*err)
		}
		l := 1.0
		for _, x := range xs {
			x = math.Trunc(x)
			if x < 0 {
				return errv(sheet.ErrNum)
			}
			if x == 0 {
				return num(0)
			}
			l = l * x / gcd(l, x)
		}
		return numOK(l)
	})
	reg("RAND", 0, 0, func(c *ctx, args []val) val { return num(c.e.Rand()) })
	reg("RANDBETWEEN", 2, 2, func(c *ctx, args []val) val {
		lo, err := c.numOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		hi, err := c.numOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		lo, hi = math.Ceil(lo), math.Floor(hi)
		if lo > hi {
			return errv(sheet.ErrNum)
		}
		return num(lo + math.Floor(c.e.Rand()*(hi-lo+1)))
	})
	reg("SUMPRODUCT", 1, -1, func(c *ctx, args []val) val {
		var arrs []*array
		for _, a := range args {
			arrs = append(arrs, c.toArray(a))
		}
		rows, cols := arrs[0].rows, arrs[0].cols
		for _, a := range arrs[1:] {
			if a.rows != rows || a.cols != cols {
				return errv(sheet.ErrValue)
			}
		}
		total := 0.0
		for i := 0; i < rows*cols; i++ {
			p := 1.0
			for _, a := range arrs {
				v := a.v[i]
				switch v.Kind {
				case sheet.Error:
					return scalar(v)
				case sheet.Number:
					p *= v.Num
				default:
					p = 0 // text, booleans and blanks count as 0
				}
			}
			total += p
		}
		return numOK(total)
	})
	reg("SUMX2MY2", 2, 2, func(c *ctx, args []val) val {
		return pairSum(c, args, func(x, y float64) float64 { return x*x - y*y })
	})
	reg("SUMX2PY2", 2, 2, func(c *ctx, args []val) val {
		return pairSum(c, args, func(x, y float64) float64 { return x*x + y*y })
	})
	reg("SUMXMY2", 2, 2, func(c *ctx, args []val) val {
		return pairSum(c, args, func(x, y float64) float64 { return (x - y) * (x - y) })
	})
	regScalar("BASE", 2, 3, func(a []sheet.Value) sheet.Value {
		n, e1 := toNum(a[0])
		radix, e2 := toNum(a[1])
		if e1 != nil {
			return *e1
		}
		if e2 != nil {
			return *e2
		}
		minLen := 0.0
		if len(a) > 2 {
			m, err := toNum(a[2])
			if err != nil {
				return *err
			}
			minLen = m
		}
		if n < 0 || radix < 2 || radix > 36 || n >= 1<<53 {
			return errValue(sheet.ErrNum)
		}
		s := strings.ToUpper(formatBase(uint64(n), int(radix)))
		for len(s) < int(minLen) {
			s = "0" + s
		}
		return sheet.Str(s)
	})
	regScalar("DECIMAL", 2, 2, func(a []sheet.Value) sheet.Value {
		radix, err := toNum(a[1])
		if err != nil {
			return *err
		}
		if radix < 2 || radix > 36 {
			return errValue(sheet.ErrNum)
		}
		s := strings.ToLower(toStr(a[0]))
		n := 0.0
		for _, ch := range s {
			var d int
			switch {
			case ch >= '0' && ch <= '9':
				d = int(ch - '0')
			case ch >= 'a' && ch <= 'z':
				d = int(ch-'a') + 10
			default:
				return errValue(sheet.ErrNum)
			}
			if d >= int(radix) {
				return errValue(sheet.ErrNum)
			}
			n = n*radix + float64(d)
		}
		return sheet.Num(n)
	})
	regScalar("ROMAN", 1, 2, func(a []sheet.Value) sheet.Value {
		n, err := toNum(a[0])
		if err != nil {
			return *err
		}
		n = math.Trunc(n)
		if n < 0 || n > 3999 {
			return errValue(sheet.ErrValue)
		}
		form := 0.0
		if len(a) > 1 && a[1].Kind == sheet.Bool {
			form = 4 - 4*a[1].Num // TRUE is the classic form
		} else if len(a) > 1 {
			if form, err = toNum(a[1]); err != nil {
				return *err
			}
		}
		if form = math.Trunc(form); form < 0 || form > 4 {
			return errValue(sheet.ErrValue)
		}
		return sheet.Str(roman(int(n), int(form)))
	})
	regScalar("ARABIC", 1, 1, func(a []sheet.Value) sheet.Value {
		s := strings.ToUpper(strings.TrimSpace(toStr(a[0])))
		neg := strings.HasPrefix(s, "-")
		s = strings.TrimPrefix(s, "-")
		vals := map[rune]int{'I': 1, 'V': 5, 'X': 10, 'L': 50, 'C': 100, 'D': 500, 'M': 1000}
		total, prev := 0, 0
		rs := []rune(s)
		for i := len(rs) - 1; i >= 0; i-- {
			v, ok := vals[rs[i]]
			if !ok {
				return errValue(sheet.ErrValue)
			}
			if v < prev {
				total -= v
			} else {
				total += v
				prev = v
			}
		}
		if neg {
			total = -total
		}
		return nval(float64(total))
	})
}

func pairSum(c *ctx, args []val, f func(x, y float64) float64) val {
	a, b := c.toArray(args[0]), c.toArray(args[1])
	if len(a.v) != len(b.v) {
		return errv(sheet.ErrNA)
	}
	s := 0.0
	for i := range a.v {
		if a.v[i].IsError() {
			return scalar(a.v[i])
		}
		if b.v[i].IsError() {
			return scalar(b.v[i])
		}
		if a.v[i].Kind == sheet.Number && b.v[i].Kind == sheet.Number {
			s += f(a.v[i].Num, b.v[i].Num)
		}
	}
	return numOK(s)
}

func formatBase(n uint64, radix int) string {
	if n == 0 {
		return "0"
	}
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	var b []byte
	for n > 0 {
		b = append([]byte{digits[n%uint64(radix)]}, b...)
		n /= uint64(radix)
	}
	return string(b)
}

// roman writes a number in roman numerals; the forms 1 to 4 are ever
// shorter ones: 499 is CDXCIX, LDVLIV, XDIX, VDIV and ID.
func roman(n, form int) string {
	vals := []int{1000, 999, 995, 990, 950, 900, 500, 499, 495, 490, 450, 400, 100, 99, 95, 90, 50, 49, 45, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "IM", "VM", "XM", "LM", "CM", "D", "ID", "VD", "XD", "LD", "CD", "C", "IC", "VC", "XC", "L", "IL", "VL", "XL", "X", "IX", "V", "IV", "I"}
	forms := []int{0, 4, 3, 2, 1, 0, 0, 4, 3, 2, 1, 0, 0, 2, 1, 0, 0, 2, 1, 0, 0, 0, 0, 0, 0}
	var b strings.Builder
	for i, v := range vals {
		for forms[i] <= form && n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

func gcd(a, b float64) float64 {
	for b != 0 {
		a, b = b, math.Mod(a, b)
	}
	return a
}

func binomial(n, k float64) float64 {
	if k > n-k {
		k = n - k
	}
	if k > 1e6 {
		// Too many factors to multiply: use the log gamma function.
		a, _ := math.Lgamma(n + 1)
		b, _ := math.Lgamma(k + 1)
		c, _ := math.Lgamma(n - k + 1)
		return math.Exp(a - b - c)
	}
	r := 1.0
	for i := 1.0; i <= k; i++ {
		r = r * (n - k + i) / i
	}
	return r
}

// roundSig rounds to 15 significant digits, to undo binary noise before
// rounding to a step (FLOOR(0.3/0.1) must see 3, not 2.9999999999999996).
func roundSig(x float64) float64 {
	if x == 0 || math.IsInf(x, 0) || math.IsNaN(x) {
		return x
	}
	d := math.Ceil(math.Log10(math.Abs(x)))
	p := math.Pow(10, 15-d)
	return math.Round(x*p) / p
}

// roundHalfAway rounds to n decimals, half away from zero, as ROUND does
// on the decimal value Excel shows (so ROUND(2.675, 2) is 2.68).
func roundHalfAway(x float64, n int) float64 {
	if n > 15 {
		return x
	}
	p := math.Pow(10, float64(n))
	y := roundSig(x * p)
	r := math.Round(y) / p
	if n < 0 {
		r = math.Round(y) * math.Pow(10, float64(-n))
	}
	return r
}

func roundDir(x float64, n int, up bool) float64 {
	p := math.Pow(10, float64(n))
	y := roundSig(math.Abs(x) * p)
	if up {
		y = math.Ceil(y)
	} else {
		y = math.Floor(y)
	}
	if n < 0 {
		return math.Copysign(y*math.Pow(10, float64(-n)), x)
	}
	return math.Copysign(y/p, x)
}
