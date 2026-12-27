package formula

import (
	"math"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// regOpt registers a function of numbers with defaults for the arguments
// that are left out.
func regOpt(name string, min int, defaults []float64, f func(c *ctx, x []float64) sheet.Value) {
	reg(name, min, len(defaults), func(c *ctx, args []val) val {
		return c.mapArgs(args, func(a []sheet.Value) sheet.Value {
			x := append([]float64(nil), defaults...)
			for i, v := range a {
				if v.Kind == sheet.Empty {
					continue
				}
				n, err := toNum(v)
				if err != nil {
					return *err
				}
				x[i] = n
			}
			return f(c, x)
		})
	})
	funcs[name].single, funcs[name].mapped = anyArg, true
}

func lgamma(x float64) float64 { r, _ := math.Lgamma(x); return r }

// gammaInc gives the regularized incomplete gamma functions P and Q.
func gammaInc(a, x float64) (p, q float64) {
	switch {
	case x <= 0:
		return 0, 1
	case math.IsInf(x, 1):
		return 1, 0
	}
	pre := math.Exp(a*math.Log(x) - x - lgamma(a))
	if x < a+1 {
		s, t := 1/a, 1/a
		for n := 1.0; n < 100000; n++ {
			t *= x / (a + n)
			s += t
			if t < s*1e-17 {
				break
			}
		}
		p = math.Min(1, s*pre)
		return p, 1 - p
	}
	const tiny = 1e-300
	b := x + 1 - a
	c, d := 1/tiny, 1/b
	h := d
	for i := 1.0; i < 100000; i++ {
		an := -i * (i - a)
		b += 2
		if d = an*d + b; math.Abs(d) < tiny {
			d = tiny
		}
		if c = b + an/c; math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		h *= d * c
		if math.Abs(d*c-1) < 1e-16 {
			break
		}
	}
	q = math.Min(1, pre*h)
	return 1 - q, q
}

// betaInc is the regularized incomplete beta function of x, with y = 1-x
// given apart to keep its digits.
func betaInc(a, b, x, y float64) float64 {
	if x <= 0 {
		return 0
	}
	if y <= 0 {
		return 1
	}
	pre := math.Exp(lgamma(a+b) - lgamma(a) - lgamma(b) + a*math.Log(x) + b*math.Log(y))
	if x > (a+1)/(a+b+2) {
		return 1 - pre*betaFrac(b, a, y)/b
	}
	return pre * betaFrac(a, b, x) / a
}

func betaFrac(a, b, x float64) float64 {
	const tiny = 1e-300
	fix := func(v float64) float64 {
		if math.Abs(v) < tiny {
			return tiny
		}
		return v
	}
	c, d := 1.0, 1/fix(1-(a+b)*x/(a+1))
	h := d
	for m := 1.0; m < 100000; m++ {
		n := m * (b - m) * x / ((a + 2*m - 1) * (a + 2*m))
		d = 1 / fix(1+n*d)
		c = fix(1 + n/c)
		h *= d * c
		n = -(a + m) * (a + b + m) * x / ((a + 2*m) * (a + 2*m + 1))
		d = 1 / fix(1+n*d)
		c = fix(1 + n/c)
		h *= d * c
		if math.Abs(d*c-1) < 1e-16 {
			break
		}
	}
	return h
}

// invert finds x in lo..hi (hi may be infinite) where the monotonous f
// reaches p.
func invert(f func(float64) float64, p, lo, hi float64) float64 {
	if math.IsInf(hi, 1) {
		up := f(lo+1e-9) < p
		for hi = lo + 1; hi < 1e300 && (f(hi) < p) == up; hi *= 2 {
		}
	}
	rising := f(hi) >= f(lo)
	for range 2000 {
		mid := lo + (hi-lo)/2
		if mid > 0 && lo == 0 && hi > 1e-300 && mid > 1e-3 {
			mid = hi / 16 // small roots keep their digits
		}
		if mid <= lo || mid >= hi {
			break
		}
		if (f(mid) < p) == rising {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo + (hi-lo)/2
}

// tTail is the probability of |t| above x.
func tTail(x, df float64) float64 {
	return betaInc(df/2, 0.5, df/(df+x*x), x*x/(df+x*x))
}

func tCDF(x, df float64) float64 {
	if x > 0 {
		return 1 - tTail(x, df)/2
	}
	return tTail(x, df) / 2
}

// tInv2 is the x with probability p that |t| is above it.
func tInv2(p, df float64) float64 {
	if p >= 1 {
		return 0
	}
	return invert(func(x float64) float64 { return tTail(x, df) }, p, 0, math.Inf(1))
}

func fTail(x, a, b float64) float64 { return betaInc(b/2, a/2, b/(b+a*x), a*x/(b+a*x)) }
func fCDF(x, a, b float64) float64  { return betaInc(a/2, b/2, a*x/(b+a*x), b/(b+a*x)) }

func phi(x float64) float64      { return math.Exp(-x*x/2) / math.Sqrt(2*math.Pi) }
func normCDF(x float64) float64  { return 0.5 * math.Erfc(-x/math.Sqrt2) }
func normSInv(p float64) float64 { return -math.Sqrt2 * math.Erfcinv(2*p) }

func lchoose(n, k float64) float64 { return lgamma(n+1) - lgamma(k+1) - lgamma(n-k+1) }

// choose is n over k: exact for small numbers.
func chooseF(n, k float64) float64 {
	if k < 0 || k > n {
		return 0
	}
	if n < 1000 || math.Min(k, n-k) <= 1000 {
		if b := binomial(n, k); !math.IsInf(b, 0) && !math.IsNaN(b) {
			return b
		}
	}
	return math.Exp(lchoose(n, k))
}

func binomPMF(k, n, p float64) float64 {
	switch {
	case p == 0 || p == 1:
		if k == n*p {
			return 1
		}
		return 0
	case n < 500:
		return chooseF(n, k) * math.Pow(p, k) * math.Pow(1-p, n-k)
	}
	return math.Exp(lchoose(n, k) + k*math.Log(p) + (n-k)*math.Log1p(-p))
}

func init() {
	bad := errValue(sheet.ErrNum)
	alias := func(old, name string) { funcs[old] = funcs[name] }
	o := func(n int) []float64 { return make([]float64, n) }

	// ---- normal ----
	regNum("GAUSS", 1, 1, func(x []float64) sheet.Value { return nval(math.Erf(x[0]/math.Sqrt2) / 2) })
	regNum("PHI", 1, 1, func(x []float64) sheet.Value { return nval(phi(x[0])) })
	regOpt("LOGNORM.DIST", 4, o(4), func(_ *ctx, x []float64) sheet.Value {
		if x[0] <= 0 || x[2] <= 0 {
			return bad
		}
		z := (math.Log(x[0]) - x[1]) / x[2]
		if x[3] != 0 {
			return nval(normCDF(z))
		}
		return numResult(phi(z) / (x[0] * x[2]))
	})
	regNum("LOGNORMDIST", 3, 3, func(x []float64) sheet.Value {
		if x[0] <= 0 || x[2] <= 0 {
			return bad
		}
		return nval(normCDF((math.Log(x[0]) - x[1]) / x[2]))
	})
	regNum("LOGNORM.INV", 3, 3, func(x []float64) sheet.Value {
		if x[0] <= 0 || x[0] >= 1 || x[2] <= 0 {
			return bad
		}
		return numResult(math.Exp(x[1] + x[2]*normSInv(x[0])))
	})
	alias("LOGINV", "LOGNORM.INV")
	regNum("CONFIDENCE.NORM", 3, 3, func(x []float64) sheet.Value {
		n := math.Trunc(x[2])
		if x[0] <= 0 || x[0] >= 1 || x[1] <= 0 || n < 1 {
			return bad
		}
		return nval(-normSInv(x[0]/2) * x[1] / math.Sqrt(n))
	})
	alias("CONFIDENCE", "CONFIDENCE.NORM")
	regNum("CONFIDENCE.T", 3, 3, func(x []float64) sheet.Value {
		n := math.Trunc(x[2])
		if x[0] <= 0 || x[0] >= 1 || x[1] <= 0 || n < 1 {
			return bad
		}
		if n == 1 {
			return errValue(sheet.ErrDiv0)
		}
		return nval(tInv2(x[0], n-1) * x[1] / math.Sqrt(n))
	})

	// ---- t ----
	regOpt("T.DIST", 3, o(3), func(_ *ctx, x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if df < 1 {
			return bad
		}
		if x[2] != 0 {
			return nval(tCDF(x[0], df))
		}
		return nval(math.Exp(lgamma((df+1)/2)-lgamma(df/2)-(df+1)/2*math.Log1p(x[0]*x[0]/df)) / math.Sqrt(df*math.Pi))
	})
	regNum("T.DIST.RT", 2, 2, func(x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if df < 1 {
			return bad
		}
		return nval(tCDF(-x[0], df))
	})
	regNum("T.DIST.2T", 2, 2, func(x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if df < 1 || x[0] < 0 {
			return bad
		}
		return nval(tTail(x[0], df))
	})
	regNum("TDIST", 3, 3, func(x []float64) sheet.Value {
		df, tails := math.Trunc(x[1]), math.Trunc(x[2])
		if df < 1 || x[0] < 0 || tails != 1 && tails != 2 {
			return bad
		}
		return nval(tTail(x[0], df) * tails / 2)
	})
	regNum("T.INV.2T", 2, 2, func(x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if df < 1 || x[0] <= 0 || x[0] > 1 {
			return bad
		}
		return numResult(tInv2(x[0], df))
	})
	alias("TINV", "T.INV.2T")
	regNum("T.INV", 2, 2, func(x []float64) sheet.Value {
		p, df := x[0], math.Trunc(x[1])
		if df < 1 || p <= 0 || p >= 1 {
			return bad
		}
		if p < 0.5 {
			return numResult(-tInv2(2*p, df))
		}
		return numResult(tInv2(2*(1-p), df))
	})

	// ---- chi squared and gamma ----
	gammaPDF := func(x, a, b float64) float64 {
		if x == 0 {
			switch {
			case a < 1:
				return math.Inf(1)
			case a == 1:
				return 1 / b
			}
			return 0
		}
		return math.Exp((a-1)*math.Log(x/b)-x/b-lgamma(a)) / b
	}
	validDF := func(df float64) bool { return df >= 1 && df <= 1e10 }
	regOpt("CHISQ.DIST", 3, o(3), func(_ *ctx, x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if x[0] < 0 || !validDF(df) {
			return bad
		}
		if x[2] != 0 {
			p, _ := gammaInc(df/2, x[0]/2)
			return nval(p)
		}
		return numResult(gammaPDF(x[0], df/2, 2))
	})
	regNum("CHISQ.DIST.RT", 2, 2, func(x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if x[0] < 0 || !validDF(df) {
			return bad
		}
		_, q := gammaInc(df/2, x[0]/2)
		return nval(q)
	})
	alias("CHIDIST", "CHISQ.DIST.RT")
	regNum("CHISQ.INV", 2, 2, func(x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if x[0] < 0 || x[0] >= 1 || !validDF(df) {
			return bad
		}
		if x[0] == 0 {
			return nval(0)
		}
		return numResult(2 * invert(func(v float64) float64 { p, _ := gammaInc(df/2, v); return p }, x[0], 0, math.Inf(1)))
	})
	regNum("CHISQ.INV.RT", 2, 2, func(x []float64) sheet.Value {
		df := math.Trunc(x[1])
		if x[0] <= 0 || x[0] > 1 || !validDF(df) {
			return bad
		}
		if x[0] == 1 {
			return nval(0)
		}
		return numResult(2 * invert(func(v float64) float64 { _, q := gammaInc(df/2, v); return q }, x[0], 0, math.Inf(1)))
	})
	alias("CHIINV", "CHISQ.INV.RT")
	regOpt("GAMMA.DIST", 4, o(4), func(_ *ctx, x []float64) sheet.Value {
		if x[0] < 0 || x[1] <= 0 || x[2] <= 0 {
			return bad
		}
		if x[3] != 0 {
			p, _ := gammaInc(x[1], x[0]/x[2])
			return nval(p)
		}
		return numResult(gammaPDF(x[0], x[1], x[2]))
	})
	alias("GAMMADIST", "GAMMA.DIST")
	regNum("GAMMA.INV", 3, 3, func(x []float64) sheet.Value {
		if x[0] < 0 || x[0] >= 1 || x[1] <= 0 || x[2] <= 0 {
			return bad
		}
		if x[0] == 0 {
			return nval(0)
		}
		return numResult(x[2] * invert(func(v float64) float64 { p, _ := gammaInc(x[1], v); return p }, x[0], 0, math.Inf(1)))
	})
	alias("GAMMAINV", "GAMMA.INV")

	// ---- F ----
	regOpt("F.DIST", 4, o(4), func(_ *ctx, x []float64) sheet.Value {
		v, a, b := x[0], math.Trunc(x[1]), math.Trunc(x[2])
		if v < 0 || !validDF(a) || !validDF(b) {
			return bad
		}
		if x[3] != 0 {
			return nval(fCDF(v, a, b))
		}
		if v == 0 {
			if a == 2 {
				return nval(1)
			}
			if a < 2 {
				return bad
			}
			return nval(0)
		}
		return numResult(math.Exp(lgamma((a+b)/2) - lgamma(a/2) - lgamma(b/2) + a/2*math.Log(a/b) + (a/2-1)*math.Log(v) - (a+b)/2*math.Log1p(a*v/b)))
	})
	regNum("F.DIST.RT", 3, 3, func(x []float64) sheet.Value {
		a, b := math.Trunc(x[1]), math.Trunc(x[2])
		if x[0] < 0 || !validDF(a) || !validDF(b) {
			return bad
		}
		return nval(fTail(x[0], a, b))
	})
	alias("FDIST", "F.DIST.RT")
	regNum("F.INV", 3, 3, func(x []float64) sheet.Value {
		a, b := math.Trunc(x[1]), math.Trunc(x[2])
		if x[0] < 0 || x[0] >= 1 || !validDF(a) || !validDF(b) {
			return bad
		}
		if x[0] == 0 {
			return nval(0)
		}
		return numResult(invert(func(v float64) float64 { return fCDF(v, a, b) }, x[0], 0, math.Inf(1)))
	})
	regNum("F.INV.RT", 3, 3, func(x []float64) sheet.Value {
		a, b := math.Trunc(x[1]), math.Trunc(x[2])
		if x[0] <= 0 || x[0] > 1 || !validDF(a) || !validDF(b) {
			return bad
		}
		if x[0] == 1 {
			return nval(0)
		}
		return numResult(invert(func(v float64) float64 { return fTail(v, a, b) }, x[0], 0, math.Inf(1)))
	})
	alias("FINV", "F.INV.RT")

	// ---- beta and Weibull ----
	betaCDF := func(x, a, b, lo, hi float64) sheet.Value {
		if a <= 0 || b <= 0 || x < lo || x > hi || lo == hi {
			return bad
		}
		return nval(betaInc(a, b, (x-lo)/(hi-lo), (hi-x)/(hi-lo)))
	}
	regOpt("BETA.DIST", 4, []float64{0, 0, 0, 0, 0, 1}, func(_ *ctx, x []float64) sheet.Value {
		a, b, lo, hi := x[1], x[2], x[4], x[5]
		if x[3] != 0 {
			return betaCDF(x[0], a, b, lo, hi)
		}
		if a <= 0 || b <= 0 || x[0] < lo || x[0] > hi || lo == hi || x[0] == lo && a < 1 || x[0] == hi && b < 1 {
			return bad
		}
		z := (x[0] - lo) / (hi - lo)
		return numResult(math.Pow(z, a-1) * math.Pow(1-z, b-1) * math.Exp(lgamma(a+b)-lgamma(a)-lgamma(b)) / (hi - lo))
	})
	regOpt("BETADIST", 3, []float64{0, 0, 0, 0, 1}, func(_ *ctx, x []float64) sheet.Value { return betaCDF(x[0], x[1], x[2], x[3], x[4]) })
	regOpt("BETA.INV", 3, []float64{0, 0, 0, 0, 1}, func(_ *ctx, x []float64) sheet.Value {
		if x[0] <= 0 || x[0] > 1 || x[1] <= 0 || x[2] <= 0 || x[3] >= x[4] {
			return bad
		}
		if x[0] == 1 {
			return nval(x[4])
		}
		return nval(x[3] + (x[4]-x[3])*invert(func(v float64) float64 { return betaInc(x[1], x[2], v, 1-v) }, x[0], 0, 1))
	})
	alias("BETAINV", "BETA.INV")
	regOpt("WEIBULL.DIST", 4, o(4), func(_ *ctx, x []float64) sheet.Value {
		v, a, b := x[0], x[1], x[2]
		if v < 0 || a <= 0 || b <= 0 {
			return bad
		}
		if x[3] != 0 {
			return nval(-math.Expm1(-math.Pow(v/b, a)))
		}
		return numResult(a / b * math.Pow(v/b, a-1) * math.Exp(-math.Pow(v/b, a)))
	})
	alias("WEIBULL", "WEIBULL.DIST")

	// ---- discrete ----
	hyper := func(k, n, m, all float64, cum bool) sheet.Value {
		k, n, m, all = math.Trunc(k), math.Trunc(n), math.Trunc(m), math.Trunc(all)
		if k < 0 || n < 0 || n > all || m < 0 || m > all || all <= 0 || k > math.Min(n, m) || !cum && k < n-all+m {
			return bad
		}
		p := func(k float64) float64 {
			if n-k > all-m {
				return 0
			}
			if all < 1000 {
				if v := chooseF(m, k) * chooseF(all-m, n-k) / chooseF(all, n); !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0 {
					return v
				}
			}
			return math.Exp(lchoose(m, k) + lchoose(all-m, n-k) - lchoose(all, n))
		}
		if !cum {
			return nval(p(k))
		}
		s := 0.0
		for i := math.Max(0, n-all+m); i <= k; i++ {
			s += p(i)
		}
		return nval(math.Min(1, s))
	}
	regOpt("HYPGEOM.DIST", 5, o(5), func(_ *ctx, x []float64) sheet.Value { return hyper(x[0], x[1], x[2], x[3], x[4] != 0) })
	regNum("HYPGEOMDIST", 4, 4, func(x []float64) sheet.Value { return hyper(x[0], x[1], x[2], x[3], false) })
	negbin := func(f, s, p float64, cum bool) sheet.Value {
		f, s = math.Trunc(f), math.Trunc(s)
		if f < 0 || s < 1 || p < 0 || p > 1 {
			return bad
		}
		if cum {
			return nval(betaInc(s, f+1, p, 1-p))
		}
		return numResult(chooseF(f+s-1, s-1) * math.Pow(p, s) * math.Pow(1-p, f))
	}
	regOpt("NEGBINOM.DIST", 4, o(4), func(_ *ctx, x []float64) sheet.Value { return negbin(x[0], x[1], x[2], x[3] != 0) })
	regNum("NEGBINOMDIST", 3, 3, func(x []float64) sheet.Value { return negbin(x[0], x[1], x[2], false) })
	regNum("BINOM.INV", 3, 3, func(x []float64) sheet.Value {
		n, p, alpha := math.Trunc(x[0]), x[1], x[2]
		if n < 0 || p < 0 || p > 1 || alpha <= 0 || alpha >= 1 || n > 1e7 {
			return bad
		}
		s := 0.0
		for k := 0.0; k < n; k++ {
			if s += binomPMF(k, n, p); s >= alpha {
				return nval(k)
			}
		}
		return nval(n)
	})
	alias("CRITBINOM", "BINOM.INV")
	regOpt("BINOM.DIST.RANGE", 3, []float64{0, 0, 0, math.NaN()}, func(_ *ctx, x []float64) sheet.Value {
		n, p, lo := math.Trunc(x[0]), x[1], math.Trunc(x[2])
		hi := lo
		if !math.IsNaN(x[3]) {
			hi = math.Trunc(x[3])
		}
		if n < 0 || p < 0 || p > 1 || lo < 0 || lo > n || hi < lo || hi > n || n > 1e7 {
			return bad
		}
		s := 0.0
		for k := lo; k <= hi; k++ {
			s += binomPMF(k, n, p)
		}
		return nval(math.Min(1, s))
	})
	regNum("PERMUTATIONA", 2, 2, func(x []float64) sheet.Value {
		n, k := math.Trunc(x[0]), math.Trunc(x[1])
		if n < 0 || k < 0 {
			return bad
		}
		return numResult(math.Pow(n, k))
	})

	// ---- samples ----
	skew := func(population bool) func(xs []float64) val {
		return func(xs []float64) val {
			n := float64(len(xs))
			v, ok := variance(xs, !population)
			if n < 3 || !ok || v == 0 {
				return errv(sheet.ErrDiv0)
			}
			m, sd, s := mean(xs), math.Sqrt(v), 0.0
			for _, x := range xs {
				s += math.Pow((x-m)/sd, 3)
			}
			if population {
				return num(s / n)
			}
			return num(s * n / ((n - 1) * (n - 2)))
		}
	}
	aggregate("SKEW", false, skew(false))
	aggregate("SKEW.P", false, skew(true))
	aggregate("KURT", false, func(xs []float64) val {
		n := float64(len(xs))
		v, ok := variance(xs, true)
		if n < 4 || !ok || v == 0 {
			return errv(sheet.ErrDiv0)
		}
		m, s := mean(xs), 0.0
		for _, x := range xs {
			s += (x - m) * (x - m) * (x - m) * (x - m) / (v * v)
		}
		return num(s*n*(n+1)/((n-1)*(n-2)*(n-3)) - 3*(n-1)*(n-1)/((n-2)*(n-3)))
	})
	regLift("TRIMMEAN", 2, 2, argAt(1), func(c *ctx, args []val) val {
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		p, err := c.numOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		if p < 0 || p >= 1 || len(xs) == 0 {
			return errv(sheet.ErrNum)
		}
		cut := int(float64(len(xs))*p/2 + 1e-12)
		return num(mean(sorted(xs)[cut : len(xs)-cut]))
	})
	reg("PROB", 3, 4, func(c *ctx, args []val) val {
		xs, ps, err := c.pairs(args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		lo, err := c.numOf(args[2])
		if err != nil {
			return scalar(*err)
		}
		hi := lo
		if len(args) > 3 && !isMissing(args[3]) {
			if hi, err = c.numOf(args[3]); err != nil {
				return scalar(*err)
			}
		}
		s := 0.0
		for i, p := range ps {
			if p <= 0 || p > 1 {
				return errv(sheet.ErrNum)
			}
			if xs[i] >= lo && xs[i] <= hi {
				s += p
			}
		}
		if math.Abs(sum(ps)-1) > 1e-7 {
			return errv(sheet.ErrNum)
		}
		return num(s)
	})
	reg("Z.TEST", 2, 3, func(c *ctx, args []val) val {
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		x, err := c.numOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		if len(xs) == 0 {
			return errv(sheet.ErrNA)
		}
		v, ok := variance(xs, true)
		sd := math.Sqrt(v)
		if len(args) > 2 && !isMissing(args[2]) {
			if sd, err = c.numOf(args[2]); err != nil {
				return scalar(*err)
			}
			if ok = true; sd <= 0 {
				return errv(sheet.ErrNum)
			}
		}
		if !ok || sd == 0 {
			return errv(sheet.ErrDiv0)
		}
		return num(normCDF(-(mean(xs) - x) / (sd / math.Sqrt(float64(len(xs))))))
	})
	alias("ZTEST", "Z.TEST")
	reg("F.TEST", 2, 2, func(c *ctx, args []val) val {
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		ys, err := c.collect(args[1:], false)
		if err != nil {
			return scalar(*err)
		}
		a, ok := variance(xs, true)
		b, ok2 := variance(ys, true)
		if !ok || !ok2 || a == 0 || b == 0 {
			return errv(sheet.ErrDiv0)
		}
		n, m := float64(len(xs)-1), float64(len(ys)-1)
		return num(2 * math.Min(fTail(a/b, n, m), fCDF(a/b, n, m)))
	})
	alias("FTEST", "F.TEST")
	reg("T.TEST", 4, 4, func(c *ctx, args []val) val {
		tails, err := c.intOf(args[2])
		if err != nil {
			return scalar(*err)
		}
		kind, err := c.intOf(args[3])
		if err != nil {
			return scalar(*err)
		}
		if tails != 1 && tails != 2 || kind < 1 || kind > 3 {
			return errv(sheet.ErrNum)
		}
		var t, df float64
		if kind == 1 {
			xs, ys, err := c.pairs(args[0], args[1])
			if err != nil {
				return scalar(*err)
			}
			for i := range xs {
				xs[i] -= ys[i]
			}
			v, ok := variance(xs, true)
			if !ok || v == 0 {
				return errv(sheet.ErrDiv0)
			}
			n := float64(len(xs))
			t, df = mean(xs)/math.Sqrt(v/n), n-1
		} else {
			xs, err := c.collect(args[:1], false)
			if err != nil {
				return scalar(*err)
			}
			ys, err := c.collect(args[1:2], false)
			if err != nil {
				return scalar(*err)
			}
			a, ok := variance(xs, true)
			b, ok2 := variance(ys, true)
			n, m := float64(len(xs)), float64(len(ys))
			if !ok || !ok2 || a+b == 0 {
				return errv(sheet.ErrDiv0)
			}
			if kind == 2 {
				df = n + m - 2
				t = (mean(xs) - mean(ys)) / math.Sqrt(((n-1)*a+(m-1)*b)/df*(1/n+1/m))
			} else {
				a, b = a/n, b/m
				df = (a + b) * (a + b) / (a*a/(n-1) + b*b/(m-1))
				t = (mean(xs) - mean(ys)) / math.Sqrt(a+b)
			}
		}
		return num(tTail(math.Abs(t), df) * float64(tails) / 2)
	})
	alias("TTEST", "T.TEST")
	reg("CHISQ.TEST", 2, 2, func(c *ctx, args []val) val {
		a, b := c.toArray(args[0]), c.toArray(args[1])
		if a.rows != b.rows || a.cols != b.cols || len(a.v) < 2 {
			return errv(sheet.ErrNA)
		}
		s := 0.0
		for i := range a.v {
			for _, v := range []sheet.Value{a.v[i], b.v[i]} {
				if v.IsError() {
					return scalar(v)
				}
			}
			if a.v[i].Kind != sheet.Number || b.v[i].Kind != sheet.Number {
				continue
			}
			if b.v[i].Num == 0 {
				return errv(sheet.ErrDiv0)
			}
			if b.v[i].Num < 0 {
				return errv(sheet.ErrNum)
			}
			d := a.v[i].Num - b.v[i].Num
			s += d * d / b.v[i].Num
		}
		df := float64((a.rows - 1) * (a.cols - 1))
		if a.rows == 1 || a.cols == 1 {
			df = float64(len(a.v) - 1)
		}
		_, q := gammaInc(df/2, s/2)
		return num(q)
	})
	alias("CHITEST", "CHISQ.TEST")
	reg("MODE.MULT", 1, -1, func(c *ctx, args []val) val {
		xs, err := c.collect(args, false)
		if err != nil {
			return scalar(*err)
		}
		counts, best := map[float64]int{}, 1
		for _, x := range xs {
			counts[x]++
			best = max(best, counts[x])
		}
		if best < 2 {
			return errv(sheet.ErrNA)
		}
		var out []sheet.Value
		for _, x := range xs {
			if counts[x] == best {
				out = append(out, sheet.Num(x))
				counts[x] = 0
			}
		}
		a := newArray(len(out), 1)
		copy(a.v, out)
		return arrVal(a)
	})
	reg("FREQUENCY", 2, 2, func(c *ctx, args []val) val {
		// Only numbers count; text and blanks are skipped in both.
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		bins, err := c.collect(args[1:], false)
		if err != nil {
			return scalar(*err)
		}
		first := map[float64]int{}
		for i, b := range bins {
			if _, ok := first[b]; !ok {
				first[b] = i
			}
		}
		s := sorted(bins)
		out := newArray(len(bins)+1, 1)
		for i := range out.v {
			out.v[i] = sheet.Num(0)
		}
		for _, x := range xs {
			lo, hi := 0, len(s)
			for lo < hi {
				if m := (lo + hi) / 2; s[m] < x {
					lo = m + 1
				} else {
					hi = m
				}
			}
			at := len(bins)
			if lo < len(s) {
				at = first[s[lo]]
			}
			out.v[at].Num++
		}
		return arrVal(out)
	})
}
