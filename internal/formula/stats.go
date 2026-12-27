package formula

import (
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// ---- criteria of COUNTIF, SUMIF and friends ----

type criterion struct {
	op    string // = <> < <= > >=
	v     sheet.Value
	re    *regexp.Regexp // wildcard pattern for = and <> on text
	blank bool           // "" or "=": matches empty cells
}

// parseCriterion reads ">5", "<>apple", "a*", "=", 5, TRUE.
func parseCriterion(v sheet.Value) criterion {
	if v.Kind != sheet.Text {
		if v.Kind == sheet.Empty {
			return criterion{op: "=", v: sheet.Num(0)}
		}
		return criterion{op: "=", v: v}
	}
	s := v.Str
	op := "="
	for _, o := range []string{"<=", ">=", "<>", "<", ">", "="} {
		if strings.HasPrefix(s, o) {
			op, s = o, s[len(o):]
			break
		}
	}
	cr := criterion{op: op}
	if s == "" {
		cr.blank = true
		cr.v = sheet.Str("")
		return cr
	}
	pv := sheet.Str(s)
	if f, ok := textToNum(s); ok {
		pv = sheet.Num(f)
	} else if strings.EqualFold(s, "TRUE") || strings.EqualFold(s, "FALSE") {
		pv = sheet.Boolean(strings.EqualFold(s, "TRUE"))
	} else {
		for _, code := range sheet.ErrorCodes {
			if strings.EqualFold(s, code) {
				pv = sheet.Err(code)
			}
		}
	}
	cr.v = pv
	if pv.Kind == sheet.Text && (op == "=" || op == "<>") && strings.ContainsAny(s, "*?~") {
		cr.re = wildcard(s)
	}
	return cr
}

// wildcard compiles a pattern with * and ? (and ~ to escape them),
// matching the whole text case-insensitively.
func wildcard(p string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?is)^")
	rs := []rune(p)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '~' && i+1 < len(rs) && strings.ContainsRune("*?~", rs[i+1]):
			b.WriteString(regexp.QuoteMeta(string(rs[i+1])))
			i++
		case r == '*':
			b.WriteString(".*")
		case r == '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func (cr criterion) match(v sheet.Value) bool {
	if cr.blank {
		empty := v.Kind == sheet.Empty || v.Kind == sheet.Text && v.Str == ""
		if cr.op == "=" {
			return empty
		}
		if cr.op == "<>" {
			return !empty
		}
	}
	if cr.re != nil {
		ok := v.Kind == sheet.Text && cr.re.MatchString(v.Str)
		if cr.op == "<>" {
			return !ok
		}
		return ok
	}
	if v.Kind == sheet.Empty {
		// Empty cells match only "" (above) and <> criteria.
		return cr.op == "<>"
	}
	// Text that reads as a number matches a number criterion for = and
	// <> (COUNTIF(A:A, 7) counts the text "7", as in Excel); otherwise
	// only values of the same kind compare: ">5" does not match text.
	if v.Kind == sheet.Text && cr.v.Kind == sheet.Number && (cr.op == "=" || cr.op == "<>") {
		if f, ok := textToNum(v.Str); ok {
			v = sheet.Num(f)
		}
	}
	if v.Kind != cr.v.Kind {
		return cr.op == "<>"
	}
	r := compare(v, cr.v)
	switch cr.op {
	case "=":
		return r == 0
	case "<>":
		return r != 0
	case "<":
		return r < 0
	case "<=":
		return r <= 0
	case ">":
		return r > 0
	case ">=":
		return r >= 0
	}
	return false
}

// shape is the size of a reference or array argument.
func (c *ctx) shape(v val) (int, int) {
	switch v.kind {
	case vRef:
		return v.ref.r.Rows(), v.ref.r.Cols()
	case vArray:
		return v.arr.rows, v.arr.cols
	}
	return 1, 1
}

// cellAt reads the value at an offset of a reference or array.
func (c *ctx) cellAt(v val, r, col int) sheet.Value {
	switch v.kind {
	case vRef:
		return c.value(v.ref.sh, sheet.Addr{Row: v.ref.r.From.Row + r, Col: v.ref.r.From.Col + col})
	case vArray:
		if r < v.arr.rows && col < v.arr.cols {
			return v.arr.v[r*v.arr.cols+col]
		}
		return sheet.Value{}
	}
	return v.v
}

// ifsMatch finds the positions (row, col offsets) where all criteria
// ranges match their criteria. The ranges must have the same shape.
func (c *ctx) ifsMatch(pairs []val) ([][2]int, *sheet.Value) {
	if len(pairs)%2 != 0 {
		e := sheet.Err(sheet.ErrValue)
		return nil, &e
	}
	rows, cols := c.shape(pairs[0])
	var crs []criterion
	for i := 0; i < len(pairs); i += 2 {
		r, cl := c.shape(pairs[i])
		if r != rows || cl != cols {
			e := sheet.Err(sheet.ErrValue)
			return nil, &e
		}
		cv := c.scalarOf(pairs[i+1])
		if cv.IsError() {
			return nil, &cv
		}
		crs = append(crs, parseCriterion(cv))
	}
	// Large ranges: only rows that have cells in the first range can
	// match, unless a criterion matches empty cells.
	first := pairs[0]
	emptyMatches := false
	for _, cr := range crs {
		if cr.match(sheet.Value{}) {
			emptyMatches = true
		}
	}
	var out [][2]int
	visit := func(r, col int) {
		for i, cr := range crs {
			if !cr.match(c.cellAt(pairs[2*i], r, col)) {
				return
			}
		}
		out = append(out, [2]int{r, col})
	}
	if first.kind == vRef && !emptyMatches {
		r := clip(first.ref.sh, first.ref.r)
		rows, cols = r.Rows(), r.Cols()
	}
	if first.kind == vRef && !emptyMatches && rows*cols > 4*first.ref.sh.Len()+64 {
		for _, a := range first.ref.sh.ShownAddrs() {
			if first.ref.r.Contains(a) {
				visit(a.Row-first.ref.r.From.Row, a.Col-first.ref.r.From.Col)
			}
		}
		return out, nil
	}
	for r := 0; r < rows; r++ {
		for col := 0; col < cols; col++ {
			visit(r, col)
		}
	}
	return out, nil
}

// sumAt sums the numbers of a range at the matched positions.
func (c *ctx) numbersAt(v val, at [][2]int) []float64 {
	var xs []float64
	for _, p := range at {
		if x := c.cellAt(v, p[0], p[1]); x.Kind == sheet.Number {
			xs = append(xs, x.Num)
		}
	}
	return xs
}

func (c *ctx) firstErrorAt(v val, at [][2]int) *sheet.Value {
	for _, p := range at {
		if x := c.cellAt(v, p[0], p[1]); x.IsError() {
			return &x
		}
	}
	return nil
}

// resized makes the sum range of SUMIF the size of the criteria range,
// starting at its own top left cell, as Excel does.
func resized(sumRange, like val, c *ctx) val {
	if sumRange.kind != vRef || like.kind != vRef {
		return sumRange
	}
	r := sumRange.ref.r
	r.To = sheet.Addr{Row: r.From.Row + like.ref.r.Rows() - 1, Col: r.From.Col + like.ref.r.Cols() - 1}
	return refv(sumRange.ref.sh, r)
}

// ---- statistics ----

func mean(xs []float64) float64 { return sum(xs) / float64(len(xs)) }

func variance(xs []float64, sample bool) (float64, bool) {
	n := float64(len(xs))
	if n == 0 || sample && n < 2 {
		return 0, false
	}
	m := mean(xs)
	s := 0.0
	for _, x := range xs {
		s += (x - m) * (x - m)
	}
	if sample {
		return s / (n - 1), true
	}
	return s / n, true
}

func sorted(xs []float64) []float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return s
}

func percentileInc(xs []float64, p float64) (float64, bool) {
	if len(xs) == 0 || p < 0 || p > 1 {
		return 0, false
	}
	s := sorted(xs)
	h := p * float64(len(s)-1)
	lo := math.Floor(h)
	if int(lo) >= len(s)-1 {
		return s[len(s)-1], true
	}
	return s[int(lo)] + (h-lo)*(s[int(lo)+1]-s[int(lo)]), true
}

func percentileExc(xs []float64, p float64) (float64, bool) {
	n := float64(len(xs))
	if n == 0 || p <= 0 || p >= 1 {
		return 0, false
	}
	s := sorted(xs)
	h := p * (n + 1)
	if h < 1 || h > n {
		return 0, false
	}
	lo := math.Floor(h)
	if int(lo) >= len(s) {
		return s[len(s)-1], true
	}
	return s[int(lo)-1] + (h-lo)*(s[int(lo)]-s[int(lo)-1]), true
}

// pairs collects the numbers of two ranges at the positions where both
// are numbers (CORREL, SLOPE, ...).
func (c *ctx) pairs(a, b val) ([]float64, []float64, *sheet.Value) {
	x, y := c.toArray(a), c.toArray(b)
	if len(x.v) != len(y.v) {
		e := sheet.Err(sheet.ErrNA)
		return nil, nil, &e
	}
	var xs, ys []float64
	for i := range x.v {
		if x.v[i].IsError() {
			return nil, nil, &x.v[i]
		}
		if y.v[i].IsError() {
			return nil, nil, &y.v[i]
		}
		if x.v[i].Kind == sheet.Number && y.v[i].Kind == sheet.Number {
			xs = append(xs, x.v[i].Num)
			ys = append(ys, y.v[i].Num)
		}
	}
	return xs, ys, nil
}

func aggregate(name string, all bool, f func(xs []float64) val) {
	reg(name, 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, all)
		if err != nil {
			return scalar(*err)
		}
		return f(xs)
	})
}

func init() {
	avg := func(xs []float64) val {
		if len(xs) == 0 {
			return errv(sheet.ErrDiv0)
		}
		return numOK(mean(xs))
	}
	aggregate("AVERAGE", false, avg)
	aggregate("AVERAGEA", true, avg)
	maxf := func(xs []float64) val {
		if len(xs) == 0 {
			return num(0)
		}
		m := xs[0]
		for _, x := range xs {
			m = math.Max(m, x)
		}
		return num(m)
	}
	minf := func(xs []float64) val {
		if len(xs) == 0 {
			return num(0)
		}
		m := xs[0]
		for _, x := range xs {
			m = math.Min(m, x)
		}
		return num(m)
	}
	aggregate("MAX", false, maxf)
	aggregate("MAXA", true, maxf)
	aggregate("MIN", false, minf)
	aggregate("MINA", true, minf)
	reg("COUNT", 1, -1, func(c *ctx, args []val) val {
		n := 0
		for _, a := range args {
			if a.kind == vScalar {
				switch a.v.Kind {
				case sheet.Number, sheet.Bool:
					n++
				case sheet.Text:
					if _, ok := textToNum(a.v.Str); ok {
						n++
					}
				}
				continue
			}
			c.each(a, func(v sheet.Value) bool {
				if v.Kind == sheet.Number {
					n++
				}
				return true
			})
		}
		return num(float64(n))
	})
	reg("COUNTA", 1, -1, func(c *ctx, args []val) val {
		n := 0
		for _, a := range args {
			if a.kind == vScalar {
				n++ // also an empty argument
				continue
			}
			c.each(a, func(v sheet.Value) bool {
				if v.Kind != sheet.Empty {
					n++
				}
				return true
			})
		}
		return num(float64(n))
	})
	reg("COUNTBLANK", 1, 1, func(c *ctx, args []val) val {
		a := args[0]
		if a.kind != vRef {
			return errv(sheet.ErrValue)
		}
		total := a.ref.r.Rows() * a.ref.r.Cols()
		filled := 0
		c.each(a, func(v sheet.Value) bool {
			if v.Kind != sheet.Empty && !(v.Kind == sheet.Text && v.Str == "") {
				filled++
			}
			return true
		})
		return num(float64(total - filled))
	})
	regLift("COUNTIF", 2, 2, argAt(1), func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args)
		if err != nil {
			return scalar(*err)
		}
		return num(float64(len(at)))
	})
	regLift("COUNTIFS", 2, -1, oddArgs, func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args)
		if err != nil {
			return scalar(*err)
		}
		return num(float64(len(at)))
	})
	regLift("SUMIF", 2, 3, argAt(1), func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args[:2])
		if err != nil {
			return scalar(*err)
		}
		target := args[0]
		if len(args) > 2 {
			target = resized(args[2], args[0], c)
		}
		if e := c.firstErrorAt(target, at); e != nil {
			return scalar(*e)
		}
		return numOK(sum(c.numbersAt(target, at)))
	})
	regLift("SUMIFS", 3, -1, evenArgs, func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args[1:])
		if err != nil {
			return scalar(*err)
		}
		if r, cl := c.shape(args[0]); r != firstRows(c, args[1]) || cl != firstCols(c, args[1]) {
			return errv(sheet.ErrValue)
		}
		if e := c.firstErrorAt(args[0], at); e != nil {
			return scalar(*e)
		}
		return numOK(sum(c.numbersAt(args[0], at)))
	})
	regLift("AVERAGEIF", 2, 3, argAt(1), func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args[:2])
		if err != nil {
			return scalar(*err)
		}
		target := args[0]
		if len(args) > 2 {
			target = resized(args[2], args[0], c)
		}
		xs := c.numbersAt(target, at)
		if len(xs) == 0 {
			return errv(sheet.ErrDiv0)
		}
		return numOK(mean(xs))
	})
	regLift("AVERAGEIFS", 3, -1, evenArgs, func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args[1:])
		if err != nil {
			return scalar(*err)
		}
		xs := c.numbersAt(args[0], at)
		if len(xs) == 0 {
			return errv(sheet.ErrDiv0)
		}
		return numOK(mean(xs))
	})
	regLift("MAXIFS", 3, -1, evenArgs, func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args[1:])
		if err != nil {
			return scalar(*err)
		}
		xs := c.numbersAt(args[0], at)
		if len(xs) == 0 {
			return num(0)
		}
		return num(slicesMax(xs))
	})
	regLift("MINIFS", 3, -1, evenArgs, func(c *ctx, args []val) val {
		at, err := c.ifsMatch(args[1:])
		if err != nil {
			return scalar(*err)
		}
		xs := c.numbersAt(args[0], at)
		if len(xs) == 0 {
			return num(0)
		}
		return num(slicesMin(xs))
	})
	aggregate("MEDIAN", false, func(xs []float64) val {
		if len(xs) == 0 {
			return errv(sheet.ErrNum)
		}
		p, _ := percentileInc(xs, 0.5)
		return num(p)
	})
	modeSngl := func(xs []float64) val {
		counts := map[float64]int{}
		best, bestN := 0.0, 1
		for _, x := range xs {
			counts[x]++
			if n := counts[x]; n > bestN {
				best, bestN = x, n
			}
		}
		if bestN < 2 {
			return errv(sheet.ErrNA)
		}
		return num(best)
	}
	aggregate("MODE", false, modeSngl)
	aggregate("MODE.SNGL", false, modeSngl)
	varf := func(sample bool, all bool, sqrt bool) func(xs []float64) val {
		return func(xs []float64) val {
			v, ok := variance(xs, sample)
			if !ok {
				return errv(sheet.ErrDiv0)
			}
			if sqrt {
				v = math.Sqrt(v)
			}
			return numOK(v)
		}
	}
	for name, d := range map[string][3]bool{
		"STDEV": {true, false, true}, "STDEV.S": {true, false, true}, "STDEVA": {true, true, true},
		"STDEVP": {false, false, true}, "STDEV.P": {false, false, true}, "STDEVPA": {false, true, true},
		"VAR": {true, false, false}, "VAR.S": {true, false, false}, "VARA": {true, true, false},
		"VARP": {false, false, false}, "VAR.P": {false, false, false}, "VARPA": {false, true, false},
	} {
		aggregate(name, d[1], varf(d[0], d[1], d[2]))
	}
	aggregate("DEVSQ", false, func(xs []float64) val {
		if len(xs) == 0 {
			return errv(sheet.ErrNum)
		}
		m := mean(xs)
		s := 0.0
		for _, x := range xs {
			s += (x - m) * (x - m)
		}
		return num(s)
	})
	aggregate("AVEDEV", false, func(xs []float64) val {
		if len(xs) == 0 {
			return errv(sheet.ErrNum)
		}
		m := mean(xs)
		s := 0.0
		for _, x := range xs {
			s += math.Abs(x - m)
		}
		return num(s / float64(len(xs)))
	})
	aggregate("GEOMEAN", false, func(xs []float64) val {
		if len(xs) == 0 {
			return errv(sheet.ErrNum)
		}
		s := 0.0
		for _, x := range xs {
			if x <= 0 {
				return errv(sheet.ErrNum)
			}
			s += math.Log(x)
		}
		return numOK(math.Exp(s / float64(len(xs))))
	})
	aggregate("HARMEAN", false, func(xs []float64) val {
		if len(xs) == 0 {
			return errv(sheet.ErrNum)
		}
		s := 0.0
		for _, x := range xs {
			if x <= 0 {
				return errv(sheet.ErrNum)
			}
			s += 1 / x
		}
		return numOK(float64(len(xs)) / s)
	})
	kth := func(largest bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			xs, err := c.collect(args[:1], false)
			if err != nil {
				return scalar(*err)
			}
			k, kerr := c.numOf(args[1])
			if kerr != nil {
				return scalar(*kerr)
			}
			k = math.Ceil(k)
			if k < 1 || int(k) > len(xs) {
				return errv(sheet.ErrNum)
			}
			s := sorted(xs)
			if largest {
				return num(s[len(s)-int(k)])
			}
			return num(s[int(k)-1])
		}
	}
	regLift("LARGE", 2, 2, argAt(1), kth(true))
	regLift("SMALL", 2, 2, argAt(1), kth(false))
	pct := func(f func([]float64, float64) (float64, bool), quart bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			xs, err := c.collect(args[:1], false)
			if err != nil {
				return scalar(*err)
			}
			p, perr := c.numOf(args[1])
			if perr != nil {
				return scalar(*perr)
			}
			if quart {
				p = math.Trunc(p)
				if p < 0 || p > 4 {
					return errv(sheet.ErrNum)
				}
				p /= 4
			}
			r, ok := f(xs, p)
			if !ok {
				return errv(sheet.ErrNum)
			}
			return num(r)
		}
	}
	regLift("PERCENTILE", 2, 2, argAt(1), pct(percentileInc, false))
	regLift("PERCENTILE.INC", 2, 2, argAt(1), pct(percentileInc, false))
	regLift("PERCENTILE.EXC", 2, 2, argAt(1), pct(percentileExc, false))
	regLift("QUARTILE", 2, 2, argAt(1), pct(percentileInc, true))
	regLift("QUARTILE.INC", 2, 2, argAt(1), pct(percentileInc, true))
	regLift("QUARTILE.EXC", 2, 2, argAt(1), func(c *ctx, args []val) val {
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		q, qerr := c.numOf(args[1])
		if qerr != nil {
			return scalar(*qerr)
		}
		q = math.Trunc(q)
		if q <= 0 || q >= 4 {
			return errv(sheet.ErrNum)
		}
		r, ok := percentileExc(xs, q/4)
		if !ok {
			return errv(sheet.ErrNum)
		}
		return num(r)
	})
	rank := func(avg bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			x, err := c.numOf(args[0])
			if err != nil {
				return scalar(*err)
			}
			xs, cerr := c.collect(args[1:2], false)
			if cerr != nil {
				return scalar(*cerr)
			}
			asc := false
			if len(args) > 2 {
				o, oerr := c.numOf(args[2])
				if oerr != nil {
					return scalar(*oerr)
				}
				asc = o != 0
			}
			better, equal := 0, 0
			for _, y := range xs {
				switch {
				case y == x:
					equal++
				case asc && y < x || !asc && y > x:
					better++
				}
			}
			if equal == 0 {
				return errv(sheet.ErrNA)
			}
			if avg {
				return num(float64(better) + float64(equal+1)/2)
			}
			return num(float64(better + 1))
		}
	}
	regLift("RANK", 2, 3, argAt(0), rank(false))
	regLift("RANK.EQ", 2, 3, argAt(0), rank(false))
	regLift("RANK.AVG", 2, 3, argAt(0), rank(true))
	regLift("PERCENTRANK", 2, 3, argAt(1), percentRank(false))
	regLift("PERCENTRANK.INC", 2, 3, argAt(1), percentRank(false))
	regLift("PERCENTRANK.EXC", 2, 3, argAt(1), percentRank(true))
	reg("CORREL", 2, 2, func(c *ctx, args []val) val {
		xs, ys, err := c.pairs(args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		r, ok := correl(xs, ys)
		if !ok {
			return errv(sheet.ErrDiv0)
		}
		return num(r)
	})
	funcs["PEARSON"] = funcs["CORREL"]
	reg("RSQ", 2, 2, func(c *ctx, args []val) val {
		xs, ys, err := c.pairs(args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		r, ok := correl(xs, ys)
		if !ok {
			return errv(sheet.ErrDiv0)
		}
		return num(r * r)
	})
	reg("COVARIANCE.P", 2, 2, covar(false))
	reg("COVAR", 2, 2, covar(false))
	reg("COVARIANCE.S", 2, 2, covar(true))
	reg("SLOPE", 2, 2, func(c *ctx, args []val) val {
		ys, xs, err := c.pairs(args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		m, _, ok := linreg(xs, ys)
		if !ok {
			return errv(sheet.ErrDiv0)
		}
		return num(m)
	})
	reg("INTERCEPT", 2, 2, func(c *ctx, args []val) val {
		ys, xs, err := c.pairs(args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		_, b, ok := linreg(xs, ys)
		if !ok {
			return errv(sheet.ErrDiv0)
		}
		return num(b)
	})
	forecast := func(c *ctx, args []val) val {
		x, err := c.numOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		ys, xs, perr := c.pairs(args[1], args[2])
		if perr != nil {
			return scalar(*perr)
		}
		m, b, ok := linreg(xs, ys)
		if !ok {
			return errv(sheet.ErrDiv0)
		}
		return num(m*x + b)
	}
	reg("FORECAST", 3, 3, forecast)
	reg("FORECAST.LINEAR", 3, 3, forecast)
	reg("STEYX", 2, 2, func(c *ctx, args []val) val {
		ys, xs, err := c.pairs(args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		n := float64(len(xs))
		if n < 3 {
			return errv(sheet.ErrDiv0)
		}
		m, b, ok := linreg(xs, ys)
		if !ok {
			return errv(sheet.ErrDiv0)
		}
		s := 0.0
		for i := range xs {
			d := ys[i] - (m*xs[i] + b)
			s += d * d
		}
		return num(math.Sqrt(s / (n - 2)))
	})
	regNum("STANDARDIZE", 3, 3, func(x []float64) sheet.Value {
		if x[2] <= 0 {
			return errValue(sheet.ErrNum)
		}
		return nval((x[0] - x[1]) / x[2])
	})
	regScalar("NORM.DIST", 4, 4, normDist)
	regScalar("NORMDIST", 4, 4, normDist)
	regNum("NORM.S.DIST", 2, 2, func(x []float64) sheet.Value {
		if x[1] != 0 {
			return nval(0.5 * math.Erfc(-x[0]/math.Sqrt2))
		}
		return nval(math.Exp(-x[0]*x[0]/2) / math.Sqrt(2*math.Pi))
	})
	regNum("NORMSDIST", 1, 1, func(x []float64) sheet.Value { return nval(0.5 * math.Erfc(-x[0]/math.Sqrt2)) })
	normInv := func(x []float64) sheet.Value {
		p, m, sd := x[0], x[1], x[2]
		if p <= 0 || p >= 1 || sd <= 0 {
			return errValue(sheet.ErrNum)
		}
		return nval(m + sd*math.Sqrt2*math.Erfinv(2*p-1))
	}
	regNum("NORM.INV", 3, 3, normInv)
	regNum("NORMINV", 3, 3, normInv)
	sInv := func(x []float64) sheet.Value {
		if x[0] <= 0 || x[0] >= 1 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Sqrt2 * math.Erfinv(2*x[0]-1))
	}
	regNum("NORM.S.INV", 1, 1, sInv)
	regNum("NORMSINV", 1, 1, sInv)
	regNum("FISHER", 1, 1, func(x []float64) sheet.Value {
		if x[0] <= -1 || x[0] >= 1 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Atanh(x[0]))
	})
	regNum("FISHERINV", 1, 1, func(x []float64) sheet.Value { return nval(math.Tanh(x[0])) })
	regNum("GAMMA", 1, 1, func(x []float64) sheet.Value {
		if x[0] <= 0 && x[0] == math.Trunc(x[0]) {
			return errValue(sheet.ErrNum)
		}
		return numResult(math.Gamma(x[0]))
	})
	regNum("GAMMALN", 1, 1, func(x []float64) sheet.Value {
		if x[0] <= 0 {
			return errValue(sheet.ErrNum)
		}
		r, _ := math.Lgamma(x[0])
		return nval(r)
	})
	funcs["GAMMALN.PRECISE"] = funcs["GAMMALN"]
	regScalar("EXPON.DIST", 3, 3, exponDist)
	regScalar("EXPONDIST", 3, 3, exponDist)
	regScalar("BINOM.DIST", 4, 4, binomDist)
	regScalar("BINOMDIST", 4, 4, binomDist)
	regScalar("POISSON.DIST", 3, 3, poissonDist)
	regScalar("POISSON", 3, 3, poissonDist)
}

func firstRows(c *ctx, v val) int { r, _ := c.shape(v); return r }
func firstCols(c *ctx, v val) int { _, cl := c.shape(v); return cl }

func slicesMax(xs []float64) float64 {
	m := xs[0]
	for _, x := range xs {
		m = math.Max(m, x)
	}
	return m
}

func slicesMin(xs []float64) float64 {
	m := xs[0]
	for _, x := range xs {
		m = math.Min(m, x)
	}
	return m
}

func correl(xs, ys []float64) (float64, bool) {
	if len(xs) < 2 {
		return 0, false
	}
	mx, my := mean(xs), mean(ys)
	var sxy, sxx, syy float64
	for i := range xs {
		dx, dy := xs[i]-mx, ys[i]-my
		sxy += dx * dy
		sxx += dx * dx
		syy += dy * dy
	}
	if sxx == 0 || syy == 0 {
		return 0, false
	}
	return sxy / math.Sqrt(sxx*syy), true
}

func linreg(xs, ys []float64) (slope, intercept float64, ok bool) {
	if len(xs) < 1 {
		return 0, 0, false
	}
	mx, my := mean(xs), mean(ys)
	var sxy, sxx float64
	for i := range xs {
		sxy += (xs[i] - mx) * (ys[i] - my)
		sxx += (xs[i] - mx) * (xs[i] - mx)
	}
	if sxx == 0 {
		return 0, 0, false
	}
	slope = sxy / sxx
	return slope, my - slope*mx, true
}

func covar(sample bool) func(c *ctx, args []val) val {
	return func(c *ctx, args []val) val {
		xs, ys, err := c.pairs(args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		n := float64(len(xs))
		if n == 0 || sample && n < 2 {
			return errv(sheet.ErrDiv0)
		}
		mx, my := mean(xs), mean(ys)
		s := 0.0
		for i := range xs {
			s += (xs[i] - mx) * (ys[i] - my)
		}
		if sample {
			return num(s / (n - 1))
		}
		return num(s / n)
	}
}

func percentRank(exc bool) func(c *ctx, args []val) val {
	return func(c *ctx, args []val) val {
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		x, xerr := c.numOf(args[1])
		if xerr != nil {
			return scalar(*xerr)
		}
		digits := 3
		if len(args) > 2 {
			d, derr := c.numOf(args[2])
			if derr != nil {
				return scalar(*derr)
			}
			if d < 1 {
				return errv(sheet.ErrNum)
			}
			digits = int(d)
		}
		s := sorted(xs)
		n := len(s)
		if n == 0 || x < s[0] || x > s[n-1] {
			return errv(sheet.ErrNA)
		}
		var r float64
		for i := 0; i < n; i++ {
			if s[i] == x {
				if exc {
					r = float64(i+1) / float64(n+1)
				} else if n == 1 {
					r = 1
				} else {
					r = float64(i) / float64(n-1)
				}
				break
			}
			if i+1 < n && s[i] < x && x < s[i+1] {
				var lo, hi float64
				if exc {
					lo, hi = float64(i+1)/float64(n+1), float64(i+2)/float64(n+1)
				} else {
					lo, hi = float64(i)/float64(n-1), float64(i+1)/float64(n-1)
				}
				r = lo + (x-s[i])/(s[i+1]-s[i])*(hi-lo)
				break
			}
		}
		p := math.Pow(10, float64(digits))
		return num(math.Floor(r*p+1e-9) / p)
	}
}

func normDist(a []sheet.Value) sheet.Value {
	var x [3]float64
	for i := 0; i < 3; i++ {
		f, err := toNum(a[i])
		if err != nil {
			return *err
		}
		x[i] = f
	}
	cum, err := toBool(a[3])
	if err != nil {
		return *err
	}
	if x[2] <= 0 {
		return errValue(sheet.ErrNum)
	}
	z := (x[0] - x[1]) / x[2]
	if cum {
		return nval(0.5 * math.Erfc(-z/math.Sqrt2))
	}
	return nval(math.Exp(-z*z/2) / (x[2] * math.Sqrt(2*math.Pi)))
}

func exponDist(a []sheet.Value) sheet.Value {
	x, err := toNum(a[0])
	if err != nil {
		return *err
	}
	l, err := toNum(a[1])
	if err != nil {
		return *err
	}
	cum, berr := toBool(a[2])
	if berr != nil {
		return *berr
	}
	if x < 0 || l <= 0 {
		return errValue(sheet.ErrNum)
	}
	if cum {
		return nval(1 - math.Exp(-l*x))
	}
	return nval(l * math.Exp(-l*x))
}

func binomDist(a []sheet.Value) sheet.Value {
	var x [3]float64
	for i := 0; i < 3; i++ {
		f, err := toNum(a[i])
		if err != nil {
			return *err
		}
		x[i] = f
	}
	cum, err := toBool(a[3])
	if err != nil {
		return *err
	}
	k, n, p := math.Trunc(x[0]), math.Trunc(x[1]), x[2]
	if k < 0 || k > n || p < 0 || p > 1 || n > 1e7 {
		return errValue(sheet.ErrNum)
	}
	pmf := func(k float64) float64 { return binomial(n, k) * math.Pow(p, k) * math.Pow(1-p, n-k) }
	if !cum {
		return nval(pmf(k))
	}
	s := 0.0
	for i := 0.0; i <= k; i++ {
		s += pmf(i)
	}
	return nval(math.Min(1, s))
}

func poissonDist(a []sheet.Value) sheet.Value {
	x, err := toNum(a[0])
	if err != nil {
		return *err
	}
	m, err := toNum(a[1])
	if err != nil {
		return *err
	}
	cum, berr := toBool(a[2])
	if berr != nil {
		return *berr
	}
	k := math.Trunc(x)
	if k < 0 || m < 0 || k > 1e7 {
		return errValue(sheet.ErrNum)
	}
	pmf := func(k float64) float64 {
		lg, _ := math.Lgamma(k + 1)
		return math.Exp(k*math.Log(m) - m - lg)
	}
	if m == 0 {
		return nval(1)
	}
	if !cum {
		return nval(pmf(k))
	}
	s := 0.0
	for i := 0.0; i <= k; i++ {
		s += pmf(i)
	}
	return nval(math.Min(1, s))
}
