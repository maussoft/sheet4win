package formula

import (
	"math"

	"github.com/maussoft/sheet4win/internal/sheet"
)

type matrix [][]float64

func newMatrix(rows, cols int) matrix {
	m := make(matrix, rows)
	for i := range m {
		m[i] = make([]float64, cols)
	}
	return m
}

// matrixOf reads a matrix of numbers; anything else in it is an error.
func (c *ctx) matrixOf(v val) (matrix, *sheet.Value) {
	a := c.toArray(v)
	m := newMatrix(a.rows, a.cols)
	for i, x := range a.v {
		if x.IsError() {
			return nil, &x
		}
		if x.Kind != sheet.Number {
			e := sheet.Err(sheet.ErrValue)
			return nil, &e
		}
		m[i/a.cols][i%a.cols] = x.Num
	}
	return m, nil
}

func (m matrix) val() val {
	a := newArray(len(m), len(m[0]))
	for i, row := range m {
		for j, x := range row {
			a.set(i, j, numResult(x))
		}
	}
	return arrVal(a)
}

// eliminate reduces a square matrix with partial pivoting, doing the same
// to b, and returns the determinant.
func eliminate(m, b matrix) float64 {
	n, det := len(m), 1.0
	for i := range n {
		p := i
		for r := i + 1; r < n; r++ {
			if math.Abs(m[r][i]) > math.Abs(m[p][i]) {
				p = r
			}
		}
		if m[p][i] == 0 {
			return 0
		}
		if p != i {
			m[p], m[i] = m[i], m[p]
			if b != nil {
				b[p], b[i] = b[i], b[p]
			}
			det = -det
		}
		det *= m[i][i]
		for r := range n {
			if r == i || r < i && b == nil {
				continue
			}
			f := m[r][i] / m[i][i]
			if f == 0 {
				continue
			}
			for k := i; k < n; k++ {
				m[r][k] -= f * m[i][k]
			}
			if b != nil {
				for k := range b[r] {
					b[r][k] -= f * b[i][k]
				}
			}
		}
	}
	return det
}

// regression is a least squares fit of y on the columns of x.
type regression struct {
	coef, se       []float64 // of each column
	b, seB         float64   // the constant
	r2, seY, f, df float64
	ssReg, ssResid float64
}

func regress(x matrix, y []float64, constant bool) (*regression, bool) {
	n, k := len(y), len(x[0])
	mx, my := make([]float64, k), 0.0
	if constant {
		for j := range k {
			for i := range n {
				mx[j] += x[i][j] / float64(n)
			}
		}
		my = mean(y)
	}
	// Orthogonalize the columns, twice for precision. One that depends on
	// the others gets coefficient 0, as in Excel.
	q, r := make([][]float64, k), newMatrix(k, k)
	used := make([]bool, k)
	df := float64(n)
	if constant {
		df--
	}
	for j := range k {
		q[j] = make([]float64, n)
		size := 0.0
		for i := range n {
			q[j][i] = x[i][j] - mx[j]
			size += q[j][i] * q[j][i]
		}
		for range 2 {
			for l := range j {
				if !used[l] {
					continue
				}
				d := 0.0
				for i := range n {
					d += q[l][i] * q[j][i]
				}
				r[l][j] += d
				for i := range n {
					q[j][i] -= d * q[l][i]
				}
			}
		}
		left := 0.0
		for _, v := range q[j] {
			left += v * v
		}
		if left <= size*1e-20 || left == 0 {
			continue
		}
		used[j] = true
		df--
		r[j][j] = math.Sqrt(left)
		for i := range n {
			q[j][i] /= r[j][j]
		}
	}
	if df < 0 {
		return nil, false
	}
	g := &regression{coef: make([]float64, k), se: make([]float64, k), df: df}
	qy := make([]float64, k)
	for j := range k {
		for i := range n {
			qy[j] += q[j][i] * (y[i] - my)
		}
	}
	inv := newMatrix(k, k) // the inverse of r
	for j := k - 1; j >= 0; j-- {
		if !used[j] {
			continue
		}
		g.coef[j] = qy[j]
		inv[j][j] = 1
		for l := j + 1; l < k; l++ {
			if used[l] {
				g.coef[j] -= r[j][l] * g.coef[l]
				for m := range k {
					inv[j][m] -= r[j][l] * inv[l][m]
				}
			}
		}
		g.coef[j] /= r[j][j]
		for m := range k {
			inv[j][m] /= r[j][j]
		}
	}
	g.b = my
	for j := range k {
		g.b -= g.coef[j] * mx[j]
	}
	if !constant {
		g.b = 0
	}
	total := 0.0
	for i := range n {
		fit := g.b
		for j := range k {
			fit += g.coef[j] * x[i][j]
		}
		g.ssResid += (y[i] - fit) * (y[i] - fit)
		total += (y[i] - my) * (y[i] - my)
	}
	g.ssReg = math.Max(0, total-g.ssResid)
	g.r2 = 1
	if total > 0 {
		g.r2 = g.ssReg / total
	}
	s2 := g.ssResid / df
	g.seY = math.Sqrt(s2)
	terms := 0.0
	at := 0.0
	if constant {
		at = 1 / float64(n)
	}
	for m := range k {
		d := 0.0
		for j := range k {
			g.se[j] += inv[j][m] * inv[j][m]
			d += inv[j][m] * mx[j]
		}
		at += d * d
		if used[m] {
			terms++
		}
	}
	for j := range k {
		g.se[j] = math.Sqrt(g.se[j] * s2)
	}
	g.seB = math.Sqrt(at * s2)
	g.f = g.ssReg / terms / s2
	return g, true
}

// fitArgs reads the arguments of LINEST, TREND and their exponential
// versions: y, x (1, 2, 3, ... when left out) with a row for each y.
func (c *ctx) fitArgs(args []val, ix, iconst int, exp bool) (y []float64, x matrix, constant, across bool, err *sheet.Value) {
	fail := func(code string) *sheet.Value { e := sheet.Err(code); return &e }
	ym, err := c.matrixOf(args[0])
	if err != nil {
		return
	}
	rows, cols := len(ym), len(ym[0])
	for _, row := range ym {
		for _, v := range row {
			if exp {
				if v <= 0 {
					err = fail(sheet.ErrNum)
					return
				}
				v = math.Log(v)
			}
			y = append(y, v)
		}
	}
	across = rows == 1 && cols > 1
	if len(args) > ix && !isMissing(args[ix]) {
		var xm matrix
		if xm, err = c.matrixOf(args[ix]); err != nil {
			return
		}
		switch {
		case len(xm) == rows && len(xm[0]) == cols:
			for _, row := range xm {
				for _, v := range row {
					x = append(x, []float64{v})
				}
			}
		case cols == 1 && len(xm) == rows:
			x = xm
		case rows == 1 && len(xm[0]) == cols:
			x = transpose(xm)
		default:
			err = fail(sheet.ErrRef)
			return
		}
	} else {
		for i := range y {
			x = append(x, []float64{float64(i + 1)})
		}
	}
	constant, err = c.optBool(args, iconst, true)
	return
}

func transpose(m matrix) matrix {
	t := newMatrix(len(m[0]), len(m))
	for i, row := range m {
		for j, v := range row {
			t[j][i] = v
		}
	}
	return t
}

func init() {
	reg("MMULT", 2, 2, func(c *ctx, args []val) val {
		a, err := c.matrixOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		b, err := c.matrixOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		if len(a[0]) != len(b) {
			return errv(sheet.ErrValue)
		}
		out := newMatrix(len(a), len(b[0]))
		for i := range a {
			for k, v := range a[i] {
				for j := range out[i] {
					out[i][j] += v * b[k][j]
				}
			}
		}
		return out.val()
	})
	square := func(name string, f func(m matrix) val) {
		reg(name, 1, 1, func(c *ctx, args []val) val {
			m, err := c.matrixOf(args[0])
			if err != nil {
				return scalar(*err)
			}
			if len(m) != len(m[0]) {
				return errv(sheet.ErrValue)
			}
			return f(m)
		})
	}
	square("MDETERM", func(m matrix) val {
		whole := true
		for _, row := range m {
			for _, v := range row {
				whole = whole && v == math.Trunc(v)
			}
		}
		d := eliminate(m, nil)
		if r := math.Round(d); whole && math.Abs(d) < 1e12 && math.Abs(d-r) < 1e-9*math.Max(1, math.Abs(d)) {
			d = r // of whole numbers it is one too
		}
		return numOK(d)
	})
	unit := func(n int) matrix {
		m := newMatrix(n, n)
		for i := range m {
			m[i][i] = 1
		}
		return m
	}
	square("MINVERSE", func(m matrix) val {
		size := 0.0
		for _, row := range m {
			for _, v := range row {
				size = math.Max(size, math.Abs(v))
			}
		}
		b := unit(len(m))
		eliminate(m, b)
		for i := range m {
			if math.Abs(m[i][i]) <= size*1e-15 {
				return errv(sheet.ErrNum)
			}
			for j := range b[i] {
				b[i][j] /= m[i][i]
			}
		}
		return b.val()
	})
	reg("MUNIT", 1, 1, func(c *ctx, args []val) val {
		n, err := c.intOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		if !validSize(n, n) {
			return errv(sheet.ErrValue)
		}
		return unit(n).val()
	})
	est := func(exp bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			y, x, constant, _, err := c.fitArgs(args, 1, 2, exp)
			if err != nil {
				return scalar(*err)
			}
			stats, err := c.optBool(args, 3, false)
			if err != nil {
				return scalar(*err)
			}
			g, ok := regress(x, y, constant)
			if !ok {
				return errv(sheet.ErrNum)
			}
			k := len(g.coef)
			rows := 1
			if stats {
				rows = 5
			}
			out := newArray(rows, k+1)
			for i := range out.v {
				out.v[i] = sheet.Err(sheet.ErrNA)
			}
			show := func(v float64) sheet.Value {
				if exp {
					v = math.Exp(v)
				}
				return numResult(v)
			}
			for j := range k { // the last column first
				out.set(0, j, show(g.coef[k-1-j]))
			}
			out.set(0, k, show(g.b))
			if stats {
				for j := range k {
					out.set(1, j, numResult(g.se[k-1-j]))
				}
				if constant {
					out.set(1, k, numResult(g.seB))
				}
				for i, v := range []float64{g.r2, g.seY, g.f, g.df, g.ssReg, g.ssResid} {
					out.set(2+i/2, i%2, numResult(v))
				}
			}
			return arrVal(out)
		}
	}
	reg("LINEST", 1, 4, est(false))
	reg("LOGEST", 1, 4, est(true))
	trend := func(exp bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			y, x, constant, across, err := c.fitArgs(args, 1, 3, exp)
			if err != nil {
				return scalar(*err)
			}
			g, ok := regress(x, y, constant)
			if !ok {
				return errv(sheet.ErrNum)
			}
			k := len(g.coef)
			nx, rows, cols := x, len(y), 1
			if across {
				rows, cols = 1, len(y)
			}
			if len(args) > 2 && !isMissing(args[2]) {
				m, err := c.matrixOf(args[2])
				if err != nil {
					return scalar(*err)
				}
				switch {
				case k == 1:
					nx, rows, cols = nil, len(m), len(m[0])
					for _, row := range m {
						for _, v := range row {
							nx = append(nx, []float64{v})
						}
					}
				case !across && len(m[0]) == k:
					nx, rows, cols = m, len(m), 1
				case across && len(m) == k:
					nx, rows, cols = transpose(m), 1, len(m[0])
				default:
					return errv(sheet.ErrRef)
				}
			}
			out := newArray(rows, cols)
			for i, row := range nx {
				v := g.b
				for j, f := range row {
					v += g.coef[j] * f
				}
				if exp {
					v = math.Exp(v)
				}
				out.v[i] = numResult(v)
			}
			return arrVal(out)
		}
	}
	reg("TREND", 1, 4, trend(false))
	reg("GROWTH", 1, 4, trend(true))
	reg("SERIESSUM", 4, 4, func(c *ctx, args []val) val {
		var p [3]float64
		for i := range p {
			f, err := c.numOf(args[i])
			if err != nil {
				return scalar(*err)
			}
			p[i] = f
		}
		s := 0.0
		for i, v := range c.values(args[3]) {
			f, err := toNum(v)
			if err != nil {
				return scalar(*err)
			}
			s += f * math.Pow(p[0], p[1]+float64(i)*p[2])
		}
		return numOK(s)
	})
	reg("MULTINOMIAL", 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, false)
		if err != nil {
			return scalar(*err)
		}
		r, n := 1.0, 0.0
		for _, x := range xs {
			x = math.Trunc(x)
			if x < 0 {
				return errv(sheet.ErrNum)
			}
			n += x
			r *= chooseF(n, x)
		}
		return numOK(math.Round(r))
	})
	hyp := func(name string, f func(x float64) sheet.Value) {
		regNum(name, 1, 1, func(x []float64) sheet.Value { return f(x[0]) })
	}
	hyp("COTH", func(x float64) sheet.Value {
		if x == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return nval(1 / math.Tanh(x))
	})
	hyp("CSCH", func(x float64) sheet.Value {
		if x == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return nval(1 / math.Sinh(x))
	})
	hyp("SECH", func(x float64) sheet.Value { return nval(1 / math.Cosh(x)) })
	hyp("ACOT", func(x float64) sheet.Value { return nval(math.Pi/2 - math.Atan(x)) })
	hyp("ACOTH", func(x float64) sheet.Value {
		if math.Abs(x) <= 1 {
			return errValue(sheet.ErrNum)
		}
		return nval(math.Atanh(1 / x))
	})
}
