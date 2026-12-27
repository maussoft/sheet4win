package formula

import (
	"math"
	"sort"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// optNums reads the numbers of a function with optional arguments: the
// missing ones get their defaults.
func optNums(c *ctx, args []val, defaults []float64) ([]float64, *sheet.Value) {
	out := append([]float64(nil), defaults...)
	for i, a := range args {
		if i >= len(out) {
			break
		}
		if isMissing(a) {
			continue
		}
		f, err := c.numOf(a)
		if err != nil {
			return nil, err
		}
		out[i] = f
	}
	return out, nil
}

// fv and pmt follow the annuity equation of Excel:
// pv*(1+r)^n + pmt*(1+r*type)*((1+r)^n-1)/r + fv = 0.
func fvOf(r, n, pmt, pv, typ float64) float64 {
	if r == 0 {
		return -(pv + pmt*n)
	}
	f := math.Pow(1+r, n)
	return -(pv*f + pmt*(1+r*typ)*(f-1)/r)
}

func pmtOf(r, n, pv, fv, typ float64) float64 {
	if r == 0 {
		return -(pv + fv) / n
	}
	f := math.Pow(1+r, n)
	return -(pv*f + fv) * r / ((1 + r*typ) * (f - 1))
}

func ipmtOf(r, per, n, pv, fv, typ float64) float64 {
	p := pmtOf(r, n, pv, fv, typ)
	if per == 1 && typ == 1 {
		return 0
	}
	// The balance after per-1 periods.
	bal := fvOf(r, per-1, p, pv, typ)
	ip := bal * r
	if typ == 1 {
		ip /= 1 + r
	}
	return ip
}

func init() {
	reg("PMT", 3, 5, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		if x[1] == 0 {
			return errv(sheet.ErrNum)
		}
		return numOK(pmtOf(x[0], x[1], x[2], x[3], boolNum(x[4])))
	})
	reg("FV", 3, 5, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		return numOK(fvOf(x[0], x[1], x[2], x[3], boolNum(x[4])))
	})
	reg("PV", 3, 5, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		r, n, p, fv, typ := x[0], x[1], x[2], x[3], boolNum(x[4])
		if r == 0 {
			return numOK(-(fv + p*n))
		}
		f := math.Pow(1+r, n)
		return numOK(-(fv + p*(1+r*typ)*(f-1)/r) / f)
	})
	reg("NPER", 3, 5, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		r, p, pv, fv, typ := x[0], x[1], x[2], x[3], boolNum(x[4])
		if r == 0 {
			if p == 0 {
				return errv(sheet.ErrNum)
			}
			return numOK(-(pv + fv) / p)
		}
		num := p*(1+r*typ) - fv*r
		den := pv*r + p*(1+r*typ)
		if num/den <= 0 {
			return errv(sheet.ErrNum)
		}
		return numOK(math.Log(num/den) / math.Log(1+r))
	})
	reg("RATE", 3, 6, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 0, 0.1})
		if err != nil {
			return scalar(*err)
		}
		n, p, pv, fv, typ, guess := x[0], x[1], x[2], x[3], boolNum(x[4]), x[5]
		f := func(r float64) float64 {
			if math.Abs(r) < 1e-12 {
				return pv + p*n + fv
			}
			g := math.Pow(1+r, n)
			return pv*g + p*(1+r*typ)*(g-1)/r + fv
		}
		r, ok := solve(f, guess)
		if !ok {
			return errv(sheet.ErrNum)
		}
		return num(r)
	})
	reg("IPMT", 4, 6, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		r, per, n, pv, fv, typ := x[0], x[1], x[2], x[3], x[4], boolNum(x[5])
		if per < 1 || per > n {
			return errv(sheet.ErrNum)
		}
		return numOK(ipmtOf(r, per, n, pv, fv, typ))
	})
	reg("PPMT", 4, 6, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		r, per, n, pv, fv, typ := x[0], x[1], x[2], x[3], x[4], boolNum(x[5])
		if per < 1 || per > n {
			return errv(sheet.ErrNum)
		}
		return numOK(pmtOf(r, n, pv, fv, typ) - ipmtOf(r, per, n, pv, fv, typ))
	})
	reg("NPV", 2, -1, func(c *ctx, args []val) val {
		r, err := c.numOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		xs, cerr := c.collect(args[1:], false)
		if cerr != nil {
			return scalar(*cerr)
		}
		s := 0.0
		for i, x := range xs {
			s += x / math.Pow(1+r, float64(i+1))
		}
		return numOK(s)
	})
	reg("IRR", 1, 2, func(c *ctx, args []val) val {
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		guess := 0.1
		if len(args) > 1 && !isMissing(args[1]) {
			g, gerr := c.numOf(args[1])
			if gerr != nil {
				return scalar(*gerr)
			}
			guess = g
		}
		pos, neg := false, false
		for _, x := range xs {
			pos = pos || x > 0
			neg = neg || x < 0
		}
		if !pos || !neg {
			return errv(sheet.ErrNum)
		}
		r, ok := solve(func(r float64) float64 {
			s := 0.0
			for i, x := range xs {
				s += x / math.Pow(1+r, float64(i))
			}
			return s
		}, guess)
		if !ok {
			return errv(sheet.ErrNum)
		}
		return num(r)
	})
	reg("SLN", 3, 3, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		if x[2] == 0 {
			return errv(sheet.ErrDiv0)
		}
		return num((x[0] - x[1]) / x[2])
	})
	reg("SYD", 4, 4, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0})
		if err != nil {
			return scalar(*err)
		}
		cost, salvage, life, per := x[0], x[1], x[2], x[3]
		if life <= 0 || per <= 0 || per > life {
			return errv(sheet.ErrNum)
		}
		return num((cost - salvage) * (life - per + 1) * 2 / (life * (life + 1)))
	})
	reg("DDB", 4, 5, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0, 0, 0, 2})
		if err != nil {
			return scalar(*err)
		}
		cost, salvage, life, per, factor := x[0], x[1], x[2], x[3], x[4]
		if life <= 0 || per <= 0 || per > life || factor <= 0 || cost < 0 || salvage < 0 {
			return errv(sheet.ErrNum)
		}
		if per > 1e6 {
			return errv(sheet.ErrNum)
		}
		book := cost
		dep := 0.0
		for i := 1.0; i <= per; i++ {
			dep = math.Min(book*factor/life, math.Max(0, book-salvage))
			book -= dep
		}
		return num(dep)
	})
	reg("EFFECT", 2, 2, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0})
		if err != nil {
			return scalar(*err)
		}
		n := math.Trunc(x[1])
		if x[0] <= 0 || n < 1 {
			return errv(sheet.ErrNum)
		}
		return num(math.Pow(1+x[0]/n, n) - 1)
	})
	reg("NOMINAL", 2, 2, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{0, 0})
		if err != nil {
			return scalar(*err)
		}
		n := math.Trunc(x[1])
		if x[0] <= 0 || n < 1 {
			return errv(sheet.ErrNum)
		}
		return num(n * (math.Pow(1+x[0], 1/n) - 1))
	})

	// ---- subtotals ----
	subtotal := func(c *ctx, fn int, refs []val, ignoreErrors bool) val {
		// Cells holding SUBTOTAL or AGGREGATE are skipped, so that totals
		// of subtotals don't count twice.
		var vals []val
		for _, r := range refs {
			if r.kind != vRef {
				vals = append(vals, r)
				continue
			}
			a := newArray(0, 1)
			c.each(r, func(v sheet.Value) bool { return true })
			rr := clip(r.ref.sh, r.ref.r)
			for row := rr.From.Row; row <= rr.To.Row; row++ {
				if r.ref.sh.HiddenRows[row] && (fn > 100 || filteredOut(r.ref.sh, sheet.Addr{Row: row, Col: rr.From.Col})) {
					continue
				}
				for col := rr.From.Col; col <= rr.To.Col; col++ {
					addr := sheet.Addr{Row: row, Col: col}
					if cell := r.ref.sh.Cell(addr); cell != nil && isSubtotal(cell.Formula) {
						continue
					}
					v := c.value(r.ref.sh, addr)
					if ignoreErrors && v.IsError() {
						continue
					}
					a.v = append(a.v, v)
					a.rows++
				}
			}
			vals = append(vals, arrVal(a))
		}
		names := map[int]string{1: "AVERAGE", 2: "COUNT", 3: "COUNTA", 4: "MAX", 5: "MIN", 6: "PRODUCT",
			7: "STDEV.S", 8: "STDEV.P", 9: "SUM", 10: "VAR.S", 11: "VAR.P", 12: "MEDIAN", 14: "LARGE", 15: "SMALL", 16: "PERCENTILE.INC", 17: "QUARTILE.INC", 18: "PERCENTILE.EXC", 19: "QUARTILE.EXC"}
		name, ok := names[fn%100]
		if !ok {
			return errv(sheet.ErrValue)
		}
		return funcs[name].f(c, vals)
	}
	reg("SUBTOTAL", 2, -1, func(c *ctx, args []val) val {
		fn, err := c.intOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		if fn%100 > 11 || fn%100 < 1 || fn > 111 {
			return errv(sheet.ErrValue)
		}
		return subtotal(c, fn, args[1:], false)
	})
	reg("AGGREGATE", 3, -1, func(c *ctx, args []val) val {
		fn, err := c.intOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		opt, err := c.intOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		if fn < 1 || fn > 19 || opt < 0 || opt > 7 {
			return errv(sheet.ErrValue)
		}
		hidden := opt == 1 || opt == 3 || opt == 5 || opt == 7
		errs := opt == 2 || opt == 3 || opt == 6 || opt == 7
		code := fn
		if hidden {
			code += 100
		}
		if fn >= 14 {
			if len(args) < 4 {
				return errv(sheet.ErrValue)
			}
			names := map[int]string{14: "LARGE", 15: "SMALL", 16: "PERCENTILE.INC", 17: "QUARTILE.INC", 18: "PERCENTILE.EXC", 19: "QUARTILE.EXC"}
			var xs []sheet.Value
			for _, v := range c.toArray(args[2]).v {
				switch {
				case v.Kind == sheet.Number:
					xs = append(xs, v)
				case v.IsError() && !errs:
					return scalar(v)
				}
			}
			a := newArray(len(xs), 1)
			copy(a.v, xs)
			return funcs[names[fn]].f(c, []val{arrVal(a), args[3]})
		}
		if fn == 13 {
			var xs []sheet.Value
			for _, a := range args[2:] {
				for _, v := range c.values(a) {
					if v.Kind == sheet.Number || v.IsError() && !errs {
						xs = append(xs, v)
					}
				}
			}
			a := newArray(len(xs), 1)
			copy(a.v, xs)
			return funcs["MODE.SNGL"].f(c, []val{arrVal(a)})
		}
		return subtotal(c, code, args[2:], errs)
	})

	// ---- dynamic arrays ----
	reg("SEQUENCE", 1, 4, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{1, 1, 1, 1})
		if err != nil {
			return scalar(*err)
		}
		rows, cols := int(x[0]), int(x[1])
		if rows < 1 || cols < 1 || rows*cols > 1<<20 {
			return errv(sheet.ErrCalc)
		}
		a := newArray(rows, cols)
		for i := range a.v {
			a.v[i] = sheet.Num(x[2] + float64(i)*x[3])
		}
		return arrVal(a)
	})
	reg("TRANSPOSE", 1, 1, func(c *ctx, args []val) val {
		a := c.toArray(args[0])
		if args[0].kind == vRef {
			r := args[0].ref.r
			a = c.toArray(refv(args[0].ref.sh, r))
		}
		t := newArray(a.cols, a.rows)
		for i := 0; i < a.rows; i++ {
			for j := 0; j < a.cols; j++ {
				t.set(j, i, emptyToZero(a.at(i, j)))
			}
		}
		return arrVal(t)
	})
	reg("SORT", 1, 4, func(c *ctx, args []val) val {
		if args[0].isErr() {
			return args[0]
		}
		a := c.toArray(args[0])
		byCol, err := c.optBool(args, 3, false)
		if err != nil {
			return scalar(*err)
		}
		list := func(i int) ([]float64, *sheet.Value) {
			if i >= len(args) || isMissing(args[i]) {
				return []float64{1}, nil
			}
			var out []float64
			for _, v := range c.values(args[i]) {
				f, err := toNum(v)
				if err != nil {
					return nil, err
				}
				out = append(out, math.Trunc(f))
			}
			return out, nil
		}
		idx, err := list(1)
		if err != nil {
			return scalar(*err)
		}
		orders, err := list(2)
		if err != nil {
			return scalar(*err)
		}
		if len(orders) != 1 && len(orders) != len(idx) {
			return errv(sheet.ErrValue)
		}
		var keys []sortKey
		for k, i := range idx {
			order := orders[min(k, len(orders)-1)]
			width := a.cols
			if byCol {
				width = a.rows
			}
			if i < 1 || int(i) > width || order != 1 && order != -1 {
				return errv(sheet.ErrValue)
			}
			key := sortKey{desc: order < 0}
			if byCol {
				for j := range a.cols {
					key.v = append(key.v, a.at(int(i)-1, j))
				}
			} else {
				for j := range a.rows {
					key.v = append(key.v, a.at(j, int(i)-1))
				}
			}
			keys = append(keys, key)
		}
		return sortArray(a, keys, byCol)
	})
	reg("SORTBY", 2, -1, func(c *ctx, args []val) val {
		if args[0].isErr() {
			return args[0]
		}
		a := c.toArray(args[0])
		var keys []sortKey
		byCol := false
		for i := 1; i < len(args); i += 2 {
			k := c.toArray(args[i])
			across := k.rows == 1 && k.cols == a.cols && (k.cols > 1 || a.rows > 1)
			if !across && (k.cols != 1 || k.rows != a.rows) || i > 1 && across != byCol {
				return errv(sheet.ErrValue)
			}
			byCol = across
			order, err := c.optInt(args, i+1, 1)
			if err != nil {
				return scalar(*err)
			}
			if order != 1 && order != -1 {
				return errv(sheet.ErrValue)
			}
			keys = append(keys, sortKey{k.v, order < 0})
		}
		return sortArray(a, keys, byCol)
	})
	reg("UNIQUE", 1, 3, func(c *ctx, args []val) val {
		a := c.toArray(args[0])
		byCol, once := false, false
		if len(args) > 1 && !isMissing(args[1]) {
			b, err := c.boolOf(args[1])
			if err != nil {
				return scalar(*err)
			}
			byCol = b
		}
		if len(args) > 2 && !isMissing(args[2]) {
			b, err := c.boolOf(args[2])
			if err != nil {
				return scalar(*err)
			}
			once = b
		}
		n, width := a.rows, a.cols
		if byCol {
			n, width = a.cols, a.rows
		}
		item := func(i int) []sheet.Value {
			out := make([]sheet.Value, width)
			for w := 0; w < width; w++ {
				if byCol {
					out[w] = a.at(w, i)
				} else {
					out[w] = a.at(i, w)
				}
			}
			return out
		}
		keyOf := func(vs []sheet.Value) string {
			k := ""
			for _, v := range vs {
				k += string(rune('0'+typeRank(v)+1)) + foldCase(v.String()) + "\x00"
			}
			return k
		}
		counts := map[string]int{}
		var order []int
		for i := 0; i < n; i++ {
			k := keyOf(item(i))
			if counts[k] == 0 {
				order = append(order, i)
			}
			counts[k]++
		}
		var keep []int
		for _, i := range order {
			if !once || counts[keyOf(item(i))] == 1 {
				keep = append(keep, i)
			}
		}
		if len(keep) == 0 {
			return errv(sheet.ErrCalc)
		}
		var out *array
		if byCol {
			out = newArray(width, len(keep))
		} else {
			out = newArray(len(keep), width)
		}
		for k, i := range keep {
			for w, v := range item(i) {
				if byCol {
					out.set(w, k, emptyToZero(v))
				} else {
					out.set(k, w, emptyToZero(v))
				}
			}
		}
		return arrVal(out)
	})
	reg("FILTER", 2, 3, func(c *ctx, args []val) val {
		a := c.toArray(args[0])
		inc := c.toArray(args[1])
		vertical := inc.cols == 1 && inc.rows == a.rows
		horizontal := inc.rows == 1 && inc.cols == a.cols && !vertical
		if !vertical && !horizontal {
			return errv(sheet.ErrValue)
		}
		var keep []int
		for i, v := range inc.v {
			if v.IsError() {
				return scalar(v)
			}
			b, err := toBool(v)
			if err != nil {
				return scalar(*err)
			}
			if b {
				keep = append(keep, i)
			}
		}
		if len(keep) == 0 {
			if len(args) > 2 {
				return args[2]
			}
			return errv(sheet.ErrCalc)
		}
		var out *array
		if vertical {
			out = newArray(len(keep), a.cols)
			for k, i := range keep {
				for j := 0; j < a.cols; j++ {
					out.set(k, j, emptyToZero(a.at(i, j)))
				}
			}
		} else {
			out = newArray(a.rows, len(keep))
			for k, j := range keep {
				for i := 0; i < a.rows; i++ {
					out.set(i, k, emptyToZero(a.at(i, j)))
				}
			}
		}
		return arrVal(out)
	})
}

type sortKey struct {
	v    []sheet.Value
	desc bool
}

// sortArray sorts the rows (or the columns) of a by keys.
func sortArray(a *array, keys []sortKey, byCol bool) val {
	rows, cols := span(0, a.rows), span(0, a.cols)
	perm := rows
	if byCol {
		perm = cols
	}
	sort.SliceStable(perm, func(i, j int) bool {
		for _, k := range keys {
			x, y := k.v[perm[i]], k.v[perm[j]]
			r := sortCompare(x, y)
			if r == 0 {
				continue
			}
			// Empty cells come last in either order.
			if k.desc && x.Kind != sheet.Empty && y.Kind != sheet.Empty {
				return r > 0
			}
			return r < 0
		}
		return false
	})
	return pick(a, rows, cols)
}

// sortCompare orders values for SORT: numbers, text, booleans, errors,
// then empty cells.
func sortCompare(a, b sheet.Value) int {
	if a.Kind == sheet.Empty || b.Kind == sheet.Empty {
		switch {
		case a.Kind == b.Kind:
			return 0
		case a.Kind == sheet.Empty:
			return 1
		}
		return -1
	}
	return compare(a, b)
}

func isSubtotal(f string) bool {
	if f == "" {
		return false
	}
	n, err := Parse(f)
	if err != nil {
		return false
	}
	found := false
	walk(n, func(x Node) {
		if c, ok := x.(*callNode); ok && (c.name == "SUBTOTAL" || c.name == "AGGREGATE") {
			found = true
		}
	})
	return found
}

func walk(n Node, f func(Node)) {
	f(n)
	switch n := n.(type) {
	case *callNode:
		for _, a := range n.args {
			walk(a, f)
		}
	case *applyNode:
		walk(n.f, f)
		for _, a := range n.args {
			walk(a, f)
		}
	case *unaryNode:
		walk(n.x, f)
	case *binNode:
		walk(n.a, f)
		walk(n.b, f)
	case *rangeNode:
		walk(n.a, f)
		walk(n.b, f)
	}
}

func boolNum(f float64) float64 {
	if f != 0 {
		return 1
	}
	return 0
}

// solve finds a root of f near guess with Newton's method, falling back
// to bisection over a wide bracket.
func solve(f func(float64) float64, guess float64) (float64, bool) {
	x := guess
	for i := 0; i < 100; i++ {
		y := f(x)
		if math.Abs(y) < 1e-10 {
			return x, true
		}
		h := 1e-7 * math.Max(1, math.Abs(x))
		d := (f(x+h) - f(x-h)) / (2 * h)
		if d == 0 || math.IsNaN(d) {
			break
		}
		nx := x - y/d
		if math.IsNaN(nx) || math.IsInf(nx, 0) || nx <= -1 {
			break
		}
		if math.Abs(nx-x) < 1e-12 {
			return nx, true
		}
		x = nx
	}
	// Bisection between -0.9999 and a large rate.
	lo, hi := -0.9999, 10.0
	flo, fhi := f(lo), f(hi)
	if math.IsNaN(flo) || math.IsNaN(fhi) || flo*fhi > 0 {
		// There may be several roots: take the one nearest to the guess.
		best := math.Inf(1)
		at, ft := 0.0, math.NaN()
		for i := 0; i <= 400; i++ {
			x := math.Exp(math.Log(1e-4)+float64(i)/400*math.Log(1e7)) - 1
			y := f(x)
			if d := math.Abs(x - guess); ft*y <= 0 && d < best {
				best, lo, hi, flo = d, at, x, ft
			}
			at, ft = x, y
		}
		if math.IsInf(best, 1) {
			return 0, false
		}
	}
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		fm := f(mid)
		if math.Abs(fm) < 1e-10 {
			return mid, true
		}
		if fm*flo < 0 {
			hi = mid
		} else {
			lo, flo = mid, fm
		}
	}
	return (lo + hi) / 2, true
}
