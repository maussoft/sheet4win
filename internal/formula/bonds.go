package formula

import (
	"math"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// dayCount is the days between two dates in a day count basis: 0 US
// 30/360, 1 actual/actual, 2 actual/360, 3 actual/365, 4 European 30/360.
func (c *ctx) dayCount(a, b, basis float64) float64 {
	if basis == 0 || basis == 4 {
		return funcs["DAYS360"].f(c, []val{num(a), num(b), boolean(basis == 4)}).v.Num
	}
	return b - a
}

func (c *ctx) yearFrac(a, b, basis float64) float64 {
	return funcs["YEARFRAC"].f(c, []val{num(a), num(b), num(basis)}).v.Num
}

// coupons are the coupon dates of a security: every 12/f months, counted
// from an anchor date.
type coupons struct {
	c        *ctx
	anchor   float64
	months   int
	eom      bool // at the end of the month
	f, basis float64
	actual   bool // periods have the length of the day count
}

func (c *ctx) coupons(anchor, f, basis float64) coupons {
	return coupons{c: c, anchor: anchor, months: 12 / int(f), eom: c.addMonths(anchor, 0, true) == anchor, f: f, basis: basis}
}

func (p coupons) date(k int) float64 { return p.c.addMonths(p.anchor, k*p.months, p.eom) }

// before is the number of the last coupon date on or before d.
func (p coupons) before(d float64) int {
	k := int(math.Floor((d - p.anchor) / 365.25 * p.f))
	for p.date(k) > d {
		k--
	}
	for p.date(k+1) <= d {
		k++
	}
	return k
}

// length is the days in the coupon period that starts at coupon k.
func (p coupons) length(k int) float64 {
	switch {
	case p.basis == 1 || p.actual && (p.basis == 2 || p.basis == 3):
		return p.date(k+1) - p.date(k)
	case p.basis == 3:
		return 365 / p.f
	}
	return 360 / p.f
}

// periods counts the coupon periods between two dates, with fractions.
func (p coupons) periods(from, to float64) float64 {
	n := 0.0
	for k := p.before(from); p.date(k) < to; k++ {
		a, b := math.Max(from, p.date(k)), math.Min(to, p.date(k+1))
		if a == p.date(k) && b == p.date(k+1) {
			n++
			continue
		}
		if b == p.date(k+1) && (p.basis == 0 || p.basis == 4) {
			// What is left of the period, so that the parts add up.
			n += 1 - p.c.dayCount(p.date(k), a, p.basis)/p.length(k)
			continue
		}
		n += p.c.dayCount(a, b, p.basis) / p.length(k)
	}
	return n
}

// bond is the position of a settlement date between coupons.
type bond struct {
	n       float64 // coupons to come
	a, e, d float64 // days since the last coupon, in the period, to the next
}

func (c *ctx) bond(settle, mat, f, basis float64) bond {
	p := c.coupons(mat, f, basis)
	k := p.before(settle)
	b := bond{n: float64(-k), a: c.dayCount(p.date(k), settle, basis), e: p.length(k)}
	b.d = b.e - b.a // in every basis, also when that is not the actual days
	return b
}

func (b bond) price(rate, yld, red, f float64) float64 {
	cp, t := 100*rate/f, b.d/b.e
	if b.n == 1 {
		return (red+cp)/(1+t*yld/f) - cp*b.a/b.e
	}
	q, s := 1+yld/f, 0.0
	for k := 0.0; k < b.n; k++ {
		s += cp / math.Pow(q, k+t)
	}
	return s + red/math.Pow(q, b.n-1+t) - cp*b.a/b.e
}

func (b bond) duration(rate, yld, f float64) float64 {
	cp, t, q := 100*rate/f, b.d/b.e, 1+yld/f
	s, w := 0.0, 0.0
	for k := 0.0; k < b.n; k++ {
		v := cp
		if k == b.n-1 {
			v += 100
		}
		v /= math.Pow(q, k+t)
		s += v
		w += v * (k + t)
	}
	return w / s / f
}

func init() {
	numErr := errValue(sheet.ErrNum)
	d := func(n int, more ...float64) []float64 { return append(make([]float64, n), more...) }
	// fin registers a function; the first dates arguments are whole days,
	// and its last argument, when it has one, is the day count basis.
	fin := func(name string, min, dates int, defaults []float64, basis bool, f func(c *ctx, x []float64) sheet.Value) {
		regOpt(name, min, defaults, func(c *ctx, x []float64) sheet.Value {
			for i := range dates {
				if x[i] = math.Floor(x[i]); x[i] < 0 || x[i] > 2958465 {
					return numErr
				}
			}
			if basis {
				b := &x[len(x)-1]
				if *b = math.Trunc(*b); *b < 0 || *b > 4 {
					return numErr
				}
			}
			return f(c, x)
		})
	}
	freq := func(f *float64) bool { *f = math.Trunc(*f); return *f == 1 || *f == 2 || *f == 4 }

	// ---- coupons ----
	coup := func(name string, f func(p coupons, k int, settle float64) float64) {
		fin(name, 3, 2, d(4), true, func(c *ctx, x []float64) sheet.Value {
			if !freq(&x[2]) || x[0] >= x[1] {
				return numErr
			}
			p := c.coupons(x[1], x[2], x[3])
			return nval(f(p, p.before(x[0]), x[0]))
		})
	}
	coup("COUPPCD", func(p coupons, k int, _ float64) float64 { return p.date(k) })
	coup("COUPNCD", func(p coupons, k int, _ float64) float64 { return p.date(k + 1) })
	coup("COUPNUM", func(p coupons, k int, _ float64) float64 { return float64(-k) })
	coup("COUPDAYS", func(p coupons, k int, _ float64) float64 { return p.length(k) })
	coup("COUPDAYBS", func(p coupons, k int, s float64) float64 { return p.c.dayCount(p.date(k), s, p.basis) })
	coup("COUPDAYSNC", func(p coupons, k int, s float64) float64 {
		if p.basis == 0 || p.basis == 4 {
			return p.length(k) - p.c.dayCount(p.date(k), s, p.basis)
		}
		return p.date(k+1) - s
	})

	// ---- bonds with coupons ----
	fin("PRICE", 6, 2, d(7), true, func(c *ctx, x []float64) sheet.Value {
		if !freq(&x[5]) || x[0] >= x[1] || x[2] < 0 || x[3] < 0 || x[4] <= 0 {
			return numErr
		}
		return numResult(c.bond(x[0], x[1], x[5], x[6]).price(x[2], x[3], x[4], x[5]))
	})
	fin("YIELD", 6, 2, d(7), true, func(c *ctx, x []float64) sheet.Value {
		rate, pr, red, f := x[2], x[3], x[4], x[5]
		if !freq(&f) || x[0] >= x[1] || rate < 0 || pr <= 0 || red <= 0 {
			return numErr
		}
		b := c.bond(x[0], x[1], f, x[6])
		if b.n == 1 {
			paid := pr/100 + b.a/b.e*rate/f
			return numResult((red/100 + rate/f - paid) / paid * f * b.e / b.d)
		}
		y, ok := solve(func(y float64) float64 { return b.price(rate, y, red, f) - pr }, math.Max(rate, 0.01))
		if !ok {
			return numErr
		}
		return nval(y)
	})
	for name, modified := range map[string]bool{"DURATION": false, "MDURATION": true} {
		fin(name, 5, 2, d(6), true, func(c *ctx, x []float64) sheet.Value {
			if !freq(&x[4]) || x[0] >= x[1] || x[2] < 0 || x[3] < 0 {
				return numErr
			}
			v := c.bond(x[0], x[1], x[4], x[5]).duration(x[2], x[3], x[4])
			if modified {
				v /= 1 + x[3]/x[4]
			}
			return numResult(v)
		})
	}
	// Odd first period: settlement, maturity, issue, first coupon.
	oddF := func(c *ctx, x []float64, rate, red, f, basis float64) func(yld float64) float64 {
		settle, mat, issue, first := x[0], x[1], x[2], x[3]
		p := c.coupons(first, f, basis)
		cp := 100 * rate / f
		n := math.Round((mat - first) / 365.25 * f)
		wait := p.periods(settle, first)
		paid, accrued := p.periods(issue, first), p.periods(issue, settle)
		return func(yld float64) float64 {
			q := 1 + yld/f
			s := red/math.Pow(q, n+wait) + cp*paid/math.Pow(q, wait) - cp*accrued
			for k := 1.0; k <= n; k++ {
				s += cp / math.Pow(q, k+wait)
			}
			return s
		}
	}
	oddFValid := func(x []float64) bool { return x[1] > x[3] && x[3] > x[0] && x[0] > x[2] }
	fin("ODDFPRICE", 8, 4, d(9), true, func(c *ctx, x []float64) sheet.Value {
		if !freq(&x[7]) || !oddFValid(x) || x[4] < 0 || x[5] < 0 || x[6] <= 0 {
			return numErr
		}
		return numResult(oddF(c, x, x[4], x[6], x[7], x[8])(x[5]))
	})
	fin("ODDFYIELD", 8, 4, d(9), true, func(c *ctx, x []float64) sheet.Value {
		if !freq(&x[7]) || !oddFValid(x) || x[4] < 0 || x[5] <= 0 || x[6] <= 0 {
			return numErr
		}
		f := oddF(c, x, x[4], x[6], x[7], x[8])
		y, ok := solve(func(y float64) float64 { return f(y) - x[5] }, math.Max(x[4], 0.01))
		if !ok {
			return numErr
		}
		return nval(y)
	})
	// Odd last period: settlement, maturity, last coupon.
	for name, yield := range map[string]bool{"ODDLPRICE": false, "ODDLYIELD": true} {
		fin(name, 7, 3, d(8), true, func(c *ctx, x []float64) sheet.Value {
			settle, mat, last, rate, red, f := x[0], x[1], x[2], x[3], x[5], x[6]
			if !freq(&f) || settle >= mat || last >= settle || rate < 0 || x[4] < 0 || red <= 0 {
				return numErr
			}
			p, cp := c.coupons(last, f, x[7]), 100*rate/f
			p.actual = true
			all, a, dsc := p.periods(last, mat), p.periods(last, settle), p.periods(settle, mat)
			if yield {
				paid := x[4] + a*cp
				return numResult((red + all*cp - paid) / paid * f / dsc)
			}
			return numResult((red+all*cp)/(1+dsc*x[4]/f) - a*cp)
		})
	}

	// ---- securities without coupons, and interest at maturity ----
	disc := func(name string, f func(a, b, t float64) float64) {
		fin(name, 4, 2, d(5), true, func(c *ctx, x []float64) sheet.Value {
			if x[0] >= x[1] || x[2] <= 0 || x[3] <= 0 {
				return numErr
			}
			return numResult(f(x[2], x[3], c.yearFrac(x[0], x[1], x[4])))
		})
	}
	disc("DISC", func(pr, red, t float64) float64 { return (red - pr) / red / t })
	disc("INTRATE", func(in, red, t float64) float64 { return (red - in) / in / t })
	disc("PRICEDISC", func(rate, red, t float64) float64 { return red - rate*red*t })
	disc("YIELDDISC", func(pr, red, t float64) float64 { return (red/pr - 1) / t })
	fin("RECEIVED", 4, 2, d(5), true, func(c *ctx, x []float64) sheet.Value {
		v := 1 - x[3]*c.yearFrac(x[0], x[1], x[4])
		if x[0] >= x[1] || x[2] <= 0 || x[3] <= 0 || v <= 0 {
			return numErr
		}
		return numResult(x[2] / v)
	})
	fin("PRICEMAT", 5, 3, d(6), true, func(c *ctx, x []float64) sheet.Value {
		if x[0] >= x[1] || x[2] > x[0] || x[3] < 0 || x[4] < 0 {
			return numErr
		}
		im, is, sm := c.yearFrac(x[2], x[1], x[5]), c.yearFrac(x[2], x[0], x[5]), c.yearFrac(x[0], x[1], x[5])
		return numResult((100+im*x[3]*100)/(1+sm*x[4]) - is*x[3]*100)
	})
	fin("YIELDMAT", 5, 3, d(6), true, func(c *ctx, x []float64) sheet.Value {
		if x[0] >= x[1] || x[2] > x[0] || x[3] < 0 || x[4] <= 0 {
			return numErr
		}
		im, is, sm := c.yearFrac(x[2], x[1], x[5]), c.yearFrac(x[2], x[0], x[5]), c.yearFrac(x[0], x[1], x[5])
		return numResult(((1+im*x[3])/(x[4]/100+is*x[3]) - 1) / sm)
	})
	fin("ACCRINTM", 3, 2, d(3, 1000, 0), true, func(c *ctx, x []float64) sheet.Value {
		if x[0] >= x[1] || x[2] <= 0 || x[3] <= 0 {
			return numErr
		}
		return numResult(x[3] * x[2] * c.yearFrac(x[0], x[1], x[4]))
	})
	fin("ACCRINT", 6, 3, []float64{0, 0, 0, 0, 1000, 0, 0, 1}, false, func(c *ctx, x []float64) sheet.Value {
		issue, first, settle := x[0], x[1], x[2]
		x[6] = math.Trunc(x[6])
		if issue >= settle || x[3] <= 0 || x[4] <= 0 || !freq(&x[5]) || x[6] < 0 || x[6] > 4 {
			return numErr
		}
		if x[7] == 0 && settle > first {
			issue = first
		}
		return numResult(x[4] * x[3] / x[5] * c.coupons(first, x[5], x[6]).periods(issue, settle))
	})

	// ---- treasury bills ----
	bill := func(name string, f func(v, days float64) float64) {
		fin(name, 3, 2, d(3), false, func(c *ctx, x []float64) sheet.Value {
			if x[0] >= x[1] || x[1] > c.addMonths(x[0], 12, false) || x[2] <= 0 {
				return numErr
			}
			v := f(x[2], x[1]-x[0])
			if v < 0 {
				return numErr
			}
			return numResult(v)
		})
	}
	bill("TBILLPRICE", func(v, days float64) float64 { return 100 * (1 - v*days/360) })
	bill("TBILLYIELD", func(v, days float64) float64 { return (100 - v) / v * 360 / days })
	bill("TBILLEQ", func(v, days float64) float64 {
		if days <= 182 {
			return 365 * v / (360 - v*days)
		}
		price, year := 1-v*days/360, 365.0
		if days == 366 {
			year = 366
		}
		t := days / year
		return 2 * (math.Sqrt(t*t-(2*t-1)*(1-1/price)) - t) / (2*t - 1)
	})

	// ---- the currencies the euro replaced ----
	type currency struct {
		rate   float64
		digits int
	}
	euro := map[string]currency{"EUR": {1, 2}, "ATS": {13.7603, 2}, "BEF": {40.3399, 0}, "CYP": {0.585274, 2}, "DEM": {1.95583, 2},
		"EEK": {15.6466, 2}, "ESP": {166.386, 0}, "FIM": {5.94573, 2}, "FRF": {6.55957, 2}, "GRD": {340.75, 0}, "HRK": {7.5345, 2},
		"IEP": {0.787564, 2}, "ITL": {1936.27, 0}, "LTL": {3.4528, 2}, "LUF": {40.3399, 0}, "LVL": {0.702804, 2}, "MTL": {0.4293, 2},
		"NLG": {2.20371, 2}, "PTE": {200.482, 0}, "SIT": {239.64, 2}, "SKK": {30.126, 2}}
	regScalar("EUROCONVERT", 3, 5, func(a []sheet.Value) sheet.Value {
		x, err := toNum(a[0])
		if err != nil {
			return *err
		}
		for _, v := range a[1:] {
			if v.IsError() {
				return v
			}
		}
		from, ok := euro[strings.ToUpper(toStr(a[1]))]
		to, ok2 := euro[strings.ToUpper(toStr(a[2]))]
		if !ok || !ok2 {
			return errValue(sheet.ErrValue)
		}
		full := false
		if len(a) > 3 {
			if full, err = toBool(a[3]); err != nil {
				return *err
			}
		}
		if strings.EqualFold(toStr(a[1]), toStr(a[2])) {
			return nval(x)
		}
		x /= from.rate
		if len(a) > 4 && a[4].Kind != sheet.Empty {
			d, err := toNum(a[4])
			if err != nil {
				return *err
			}
			if d < 3 {
				return errValue(sheet.ErrValue)
			}
			x = roundHalfAway(x, int(math.Min(d, 15)))
		}
		if x *= to.rate; !full {
			x = roundHalfAway(x, to.digits)
		}
		return numResult(x)
	})

	// ---- loans and rates ----
	cum := func(name string, principal bool) {
		regOpt(name, 6, d(6), func(_ *ctx, x []float64) sheet.Value {
			r, n, pv, from, to, typ := x[0], x[1], x[2], math.Ceil(x[3]), math.Floor(x[4]), x[5]
			if r <= 0 || n <= 0 || pv <= 0 || x[3] < 1 || x[4] < x[3] || to > n || typ != 0 && typ != 1 {
				return numErr
			}
			s := 0.0
			for per := from; per <= to; per++ {
				i := ipmtOf(r, per, n, pv, 0, typ)
				if principal {
					i = pmtOf(r, n, pv, 0, typ) - i
				}
				s += i
			}
			return numResult(s)
		})
	}
	cum("CUMIPMT", false)
	cum("CUMPRINC", true)
	regNum("ISPMT", 4, 4, func(x []float64) sheet.Value {
		if x[2] == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return numResult(x[3] * x[0] * (x[1]/x[2] - 1))
	})
	regNum("PDURATION", 3, 3, func(x []float64) sheet.Value {
		if x[0] <= 0 || x[1] <= 0 || x[2] <= 0 {
			return numErr
		}
		return numResult(math.Log(x[2]/x[1]) / math.Log1p(x[0]))
	})
	regNum("RRI", 3, 3, func(x []float64) sheet.Value {
		if x[0] <= 0 || x[1] == 0 {
			return numErr
		}
		return numResult(math.Pow(x[2]/x[1], 1/x[0]) - 1)
	})
	dollar := func(name string, conv func(whole, frac, f, ten float64) float64) {
		regNum(name, 2, 2, func(x []float64) sheet.Value {
			f := math.Trunc(x[1])
			if f < 0 {
				return numErr
			}
			if f < 1 {
				return errValue(sheet.ErrDiv0)
			}
			whole, frac := math.Modf(x[0])
			return numResult(conv(whole, frac, f, math.Pow(10, math.Ceil(math.Log10(f)))))
		})
	}
	dollar("DOLLARDE", func(whole, frac, f, ten float64) float64 { return whole + frac*ten/f })
	dollar("DOLLARFR", func(whole, frac, f, ten float64) float64 { return whole + frac*f/ten })
	reg("FVSCHEDULE", 2, 2, func(c *ctx, args []val) val {
		v, err := c.numOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		for _, r := range c.values(args[1]) {
			f, err := toNum(r)
			if err != nil {
				return scalar(*err)
			}
			v *= 1 + f
		}
		return numOK(v)
	})
	reg("MIRR", 3, 3, func(c *ctx, args []val) val {
		xs, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		fr, err := c.numOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		rr, err := c.numOf(args[2])
		if err != nil {
			return scalar(*err)
		}
		n, pos, neg := float64(len(xs)), 0.0, 0.0
		for i, x := range xs {
			if x > 0 {
				pos += x * math.Pow(1+rr, n-1-float64(i))
			} else {
				neg += x / math.Pow(1+fr, float64(i))
			}
		}
		if pos == 0 || neg == 0 || n < 2 {
			return errv(sheet.ErrDiv0)
		}
		return numOK(math.Pow(-pos/neg, 1/(n-1)) - 1)
	})
	flows := func(c *ctx, a, b val) (xs, ds []float64, err *sheet.Value) {
		bad := sheet.Err(sheet.ErrNum)
		vs, dates := c.values(a), c.values(b)
		if len(vs) != len(dates) {
			return nil, nil, &bad
		}
		for i := range vs {
			x, err := toNum(vs[i])
			if err != nil {
				return nil, nil, err
			}
			day, err := toNum(dates[i])
			if err != nil {
				return nil, nil, err
			}
			day = math.Floor(day)
			if day < 0 || i > 0 && day < ds[0] {
				return nil, nil, &bad
			}
			xs, ds = append(xs, x), append(ds, day)
		}
		return xs, ds, nil
	}
	xnpv := func(r float64, xs, ds []float64) float64 {
		s := 0.0
		for i, x := range xs {
			s += x / math.Pow(1+r, (ds[i]-ds[0])/365)
		}
		return s
	}
	reg("XNPV", 3, 3, func(c *ctx, args []val) val {
		r, err := c.numOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		xs, ds, err := flows(c, args[1], args[2])
		if err != nil {
			return scalar(*err)
		}
		if r <= -1 {
			return errv(sheet.ErrNum)
		}
		return numOK(xnpv(r, xs, ds))
	})
	reg("XIRR", 2, 3, func(c *ctx, args []val) val {
		xs, ds, err := flows(c, args[0], args[1])
		if err != nil {
			return scalar(*err)
		}
		guess := 0.1
		if len(args) > 2 && !isMissing(args[2]) {
			if guess, err = c.numOf(args[2]); err != nil {
				return scalar(*err)
			}
		}
		if guess <= -1 || len(xs) == 0 || slicesMax(xs) <= 0 || slicesMin(xs) >= 0 {
			return errv(sheet.ErrNum)
		}
		r, ok := solve(func(r float64) float64 { return xnpv(r, xs, ds) }, guess)
		if !ok {
			return errv(sheet.ErrNum)
		}
		return num(r)
	})

	// ---- depreciation ----
	regOpt("DB", 4, d(4, 12), func(_ *ctx, x []float64) sheet.Value {
		cost, salvage, life, per, month := x[0], x[1], x[2], math.Trunc(x[3]), math.Trunc(x[4])
		if cost < 0 || salvage < 0 || life <= 0 || per < 1 || month < 1 || month > 12 || per > life+1 || per > life && month == 12 || per > 1e6 {
			return numErr
		}
		if cost == 0 {
			return nval(0)
		}
		rate := math.Round((1-math.Pow(salvage/cost, 1/life))*1000) / 1000
		total, dep := 0.0, cost*rate*month/12
		for i := 2.0; i <= per; i++ {
			total += dep
			dep = (cost - total) * rate
			if i > life {
				dep *= (12 - month) / 12
			}
		}
		return numResult(dep)
	})
	regOpt("VDB", 5, d(5, 2, 0), func(_ *ctx, x []float64) sheet.Value {
		cost, salvage, life, from, to, factor, noSwitch := x[0], x[1], x[2], x[3], x[4], x[5], x[6] != 0
		if cost < 0 || salvage < 0 || life <= 0 || from < 0 || to < from || to > life || factor < 0 || to > 1e6 {
			return numErr
		}
		// The depreciation up to a time; within a period it is linear.
		upTo := func(t float64) float64 {
			total, straight := 0.0, 0.0
			for i := 0.0; i < t; i++ {
				left := cost - total - salvage
				dep := math.Min((cost-total)*math.Min(1, factor/life), math.Max(0, left))
				if !noSwitch {
					if straight == 0 && left > 0 && left/(life-i) > dep {
						straight = left / (life - i)
					}
					if straight > 0 {
						dep = math.Min(straight, math.Max(0, left))
					}
				}
				total += dep * math.Min(1, t-i)
			}
			return total
		}
		return numResult(upTo(to) - upTo(from))
	})
	amor := func(name string, f func(cost, first, salvage, per, rate float64) float64) {
		regOpt(name, 6, d(7), func(c *ctx, x []float64) sheet.Value {
			cost, date, first, salvage, per, rate, basis := x[0], math.Floor(x[1]), math.Floor(x[2]), x[3], math.Trunc(x[4]), x[5], math.Trunc(x[6])
			if cost <= 0 || date < 0 || date > first || salvage < 0 || salvage > cost || per < 0 || rate <= 0 || basis < 0 || basis > 4 || basis == 2 {
				return numErr
			}
			return numResult(f(cost, c.yearFrac(date, first, basis), salvage, per, rate))
		})
	}
	amor("AMORLINC", func(cost, first, salvage, per, rate float64) float64 {
		one, start := cost*rate, first*rate*cost
		full := math.Trunc((cost - salvage - start) / one)
		switch {
		case per == 0:
			return start
		case full < 0:
			return 0
		case per <= full:
			return one
		case per == full+1:
			return cost - salvage - one*full - start
		}
		return 0
	})
	amor("AMORDEGRC", func(cost, first, salvage, per, rate float64) float64 {
		switch life := 1 / rate; {
		case life < 3:
		case life < 5:
			rate *= 1.5
		case life <= 6:
			rate *= 2
		default:
			rate *= 2.5
		}
		dep := math.Round(first * rate * cost)
		cost -= dep
		rest := cost - salvage
		for n := 0.0; n < per; n++ {
			dep = math.Round(rate * cost)
			if rest -= dep; rest < 0 {
				if per-n <= 1 {
					return math.Round(cost * 0.5)
				}
				return 0
			}
			cost -= dep
		}
		return dep
	})
}
