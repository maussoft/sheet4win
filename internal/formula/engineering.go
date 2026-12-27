package formula

import (
	"math"
	"math/cmplx"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// ---- number systems ----

// toDec reads a binary, octal or hexadecimal number of at most ten
// digits; with ten digits the first bit is the sign.
func toDec(v sheet.Value, base int) (float64, *sheet.Value) {
	if v.IsError() {
		return 0, &v
	}
	if v.Kind == sheet.Bool {
		e := sheet.Err(sheet.ErrValue)
		return 0, &e
	}
	s := toStr(v)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(s, base, 64)
	if err != nil || len(s) > 10 || s[0] == '+' {
		e := sheet.Err(sheet.ErrNum)
		return 0, &e
	}
	bits := map[int]uint{2: 10, 8: 30, 16: 40}[base]
	if n >= 1<<(bits-1) {
		return float64(int64(n) - 1<<bits), nil
	}
	return float64(n), nil
}

func fromDec(n float64, base int, places *float64) sheet.Value {
	n = math.Trunc(n)
	bits := map[int]uint{2: 10, 8: 30, 16: 40}[base]
	limit := float64(int64(1) << (bits - 1))
	if n < -limit || n >= limit {
		return sheet.Err(sheet.ErrNum)
	}
	if n < 0 {
		return sheet.Str(strings.ToUpper(strconv.FormatInt(int64(n)+1<<bits, base)))
	}
	s := strings.ToUpper(strconv.FormatInt(int64(n), base))
	if places != nil {
		p := math.Trunc(*places)
		if p < float64(len(s)) || p > 10 || p < 1 {
			return sheet.Err(sheet.ErrNum)
		}
		s = strings.Repeat("0", int(p)-len(s)) + s
	}
	return sheet.Str(s)
}

// ---- complex numbers ----

// parseComplex reads 3+4i, -j, 5; suffix is i or j, or 0 without one.
func parseComplex(v sheet.Value) (z complex128, suffix byte, err *sheet.Value) {
	bad := sheet.Err(sheet.ErrNum)
	switch v.Kind {
	case sheet.Error:
		return 0, 0, &v
	case sheet.Bool:
		bad = sheet.Err(sheet.ErrValue)
		return 0, 0, &bad
	case sheet.Number:
		return complex(v.Num, 0), 0, nil
	}
	s := strings.TrimSpace(v.Str)
	if v.Kind == sheet.Empty || s == "" {
		if v.Kind == sheet.Empty {
			return 0, 0, nil
		}
		return 0, 0, &bad
	}
	if last := s[len(s)-1]; last != 'i' && last != 'j' {
		f, ok := sheet.ParseNumber(s)
		if !ok {
			return 0, 0, &bad
		}
		return complex(f, 0), 0, nil
	}
	suffix, s = s[len(s)-1], s[:len(s)-1]
	// The sign that starts the imaginary part, not one of an exponent.
	at := 0
	for i := len(s) - 1; i > 0; i-- {
		if (s[i] == '+' || s[i] == '-') && s[i-1] != 'e' && s[i-1] != 'E' {
			at = i
			break
		}
	}
	re, im := 0.0, 0.0
	ok := true
	if at > 0 {
		if re, ok = sheet.ParseNumber(s[:at]); !ok {
			return 0, 0, &bad
		}
	}
	switch t := s[at:]; t {
	case "", "+":
		im = 1
	case "-":
		im = -1
	default:
		if im, ok = sheet.ParseNumber(t); !ok || at > 0 && t[0] != '+' && t[0] != '-' {
			return 0, 0, &bad
		}
	}
	return complex(re, im), suffix, nil
}

func formatComplex(z complex128, suffix byte) sheet.Value {
	re, im := real(z), imag(z)
	if cmplx.IsNaN(z) || cmplx.IsInf(z) {
		return sheet.Err(sheet.ErrNum)
	}
	if suffix == 0 {
		suffix = 'i'
	}
	if im == 0 {
		return sheet.Str(sheet.FormatGeneral(re))
	}
	s := ""
	if re != 0 {
		s = sheet.FormatGeneral(re)
		if im > 0 {
			s += "+"
		}
	}
	switch im {
	case 1:
	case -1:
		s += "-"
	default:
		s += sheet.FormatGeneral(im)
	}
	return sheet.Str(s + string(suffix))
}

// ---- Bessel functions ----

// besselI and besselK integrate their definitions; the trapezium rule is
// exact to the last digits for these.
func besselI(x float64, n int) float64 {
	const steps = 400
	s := (math.Exp(x) + math.Exp(-x)*math.Cos(float64(n)*math.Pi)) / 2
	for i := 1; i < steps; i++ {
		t := math.Pi * float64(i) / steps
		s += math.Exp(x*math.Cos(t)) * math.Cos(float64(n)*t)
	}
	if v := s / steps; math.Abs(v) > math.Exp(math.Abs(x))*1e-13 && math.Abs(x) < 700 && n < 100 {
		return v
	}
	// Small values: the series.
	term := math.Exp(float64(n)*math.Log(math.Abs(x)/2) - lgamma(float64(n)+1))
	s = 0
	for k := 1.0; k < 1000; k++ {
		s += term
		if term = term * x * x / 4 / (k * (k + float64(n))); term < s*1e-17 {
			break
		}
	}
	if x < 0 && n%2 == 1 {
		s = -s
	}
	return s
}

func besselK(x float64, n int) float64 {
	const h = 1.0 / 64
	s := math.Exp(-x) / 2
	for i := 1; i < 100000; i++ {
		t := h * float64(i)
		e := -x*math.Cosh(t) + float64(n)*t
		v := math.Exp(e) * (1 + math.Exp(-2*float64(n)*t)) / 2
		s += v
		if v < s*1e-18 && x*math.Sinh(t) > float64(n) {
			break
		}
	}
	return s * h
}

// ---- units ----

type unit struct {
	kind   string
	factor float64
	metric bool // takes prefixes
}

var units = map[string]unit{}

var metricPrefixes = map[string]float64{"Y": 1e24, "Z": 1e21, "E": 1e18, "P": 1e15, "T": 1e12, "G": 1e9, "M": 1e6, "k": 1e3, "h": 1e2,
	"da": 1e1, "e": 1e1, "d": 1e-1, "c": 1e-2, "m": 1e-3, "u": 1e-6, "n": 1e-9, "p": 1e-12, "f": 1e-15, "a": 1e-18, "z": 1e-21, "y": 1e-24}

var binaryPrefixes = map[string]float64{"Yi": 1 << 80, "Zi": 1 << 70, "Ei": 1 << 60, "Pi": 1 << 50, "Ti": 1 << 40, "Gi": 1 << 30, "Mi": 1 << 20, "ki": 1 << 10}

func init() {
	add := func(kind string, factor float64, metric bool, names ...string) {
		for _, n := range names {
			units[n] = unit{kind, factor, metric}
		}
	}
	const inch, lbm = 0.0254, 453.59237
	const foot, yard, mile, nmi, ly, pica = 12 * inch, 36 * inch, 63360 * inch, 1852.0, 9460730472580800.0, inch / 72
	add("mass", 1, true, "g")
	add("mass", 14593.9029372064, false, "sg")
	add("mass", lbm, false, "lbm")
	add("mass", 1.66053906660e-24, true, "u")
	add("mass", lbm/16, false, "ozm")
	add("mass", lbm/7000, false, "grain")
	add("mass", lbm*100, false, "cwt", "shweight")
	add("mass", lbm*112, false, "uk_cwt", "lcwt", "hweight")
	add("mass", lbm*14, false, "stone")
	add("mass", lbm*2000, false, "ton")
	add("mass", lbm*2240, false, "uk_ton", "LTON", "brton")
	add("length", 1, true, "m")
	add("length", mile, false, "mi")
	add("length", nmi, false, "Nmi")
	add("length", inch, false, "in")
	add("length", foot, false, "ft")
	add("length", yard, false, "yd")
	add("length", 1e-10, true, "ang")
	add("length", 45*inch, false, "ell")
	add("length", ly, true, "ly")
	add("length", 3.08567758128155e16, true, "parsec", "pc")
	add("length", pica, false, "Picapt", "Pica")
	add("length", inch/6, false, "pica")
	add("length", 5280*1200.0/3937, false, "survey_mi")
	add("time", 31557600, false, "yr")
	add("time", 86400, false, "day", "d")
	add("time", 3600, false, "hr")
	add("time", 60, false, "mn", "min")
	add("time", 1, true, "sec", "s")
	add("pressure", 1, true, "Pa", "p")
	add("pressure", 101325, true, "atm", "at")
	add("pressure", 133.322, true, "mmHg")
	add("pressure", 6894.75729316836, false, "psi")
	add("pressure", 101325.0/760, false, "Torr")
	const lbf, g0 = 4.4482216152605, 9.80665
	add("force", 1, true, "N")
	add("force", 1e-5, true, "dyn", "dy")
	add("force", lbf, false, "lbf")
	add("force", g0/1000, true, "pond")
	const btu, hp = 1055.05585262, 745.69987158227
	add("energy", 1, true, "J")
	add("energy", 1e-7, true, "e")
	add("energy", 4.184, true, "c")
	add("energy", 4.1868, true, "cal")
	add("energy", 1.602176634e-19, true, "eV", "ev")
	add("energy", hp*3600, false, "HPh", "hh")
	add("energy", 3600, true, "Wh", "wh")
	add("energy", lbf*foot, false, "flb")
	add("energy", btu, false, "BTU", "btu")
	add("power", hp, false, "HP", "h")
	add("power", 1, true, "W", "w")
	add("power", 735.49875, false, "PS")
	add("magnetism", 1, true, "T")
	add("magnetism", 1e-4, true, "ga")
	const gal = 231 * inch * inch * inch
	const ukpt = 0.00056826125
	add("volume", gal/768, false, "tsp")
	add("volume", 5e-6, false, "tspm")
	add("volume", gal/256, false, "tbs")
	add("volume", gal/128, false, "oz")
	add("volume", gal/16, false, "cup")
	add("volume", gal/8, false, "pt", "us_pt")
	add("volume", ukpt, false, "uk_pt")
	add("volume", gal/4, false, "qt")
	add("volume", 2*ukpt, false, "uk_qt")
	add("volume", gal, false, "gal")
	add("volume", 8*ukpt, false, "uk_gal")
	add("volume", 1e-3, true, "l", "L", "lt")
	add("volume", gal*42, false, "barrel")
	add("volume", 2150.42*inch*inch*inch, false, "bushel")
	add("volume", 100*foot*foot*foot, false, "GRT", "regton")
	add("volume", 40*foot*foot*foot, false, "MTON")
	for name, f := range map[string]float64{"ang": 1e-10, "ft": foot, "in": inch, "ly": ly, "m": 1, "mi": mile, "yd": yard, "Nmi": nmi, "Picapt": pica, "Pica": pica} {
		metric := name == "m" || name == "ang" || name == "ly"
		add("volume", f*f*f, metric, name+"3", name+"^3")
		add("area", f*f, metric, name+"2", name+"^2")
	}
	add("area", mile*mile/640, false, "uk_acre")
	const surveyFoot = 1200.0 / 3937
	add("area", 43560*surveyFoot*surveyFoot, false, "us_acre")
	add("area", 1e4, false, "ha")
	add("area", 100, true, "ar")
	add("area", 2500, false, "Morgen")
	add("information", 1, true, "bit")
	add("information", 8, true, "byte")
	add("speed", 1, true, "m/s", "m/sec")
	add("speed", 1.0/3600, true, "m/h", "m/hr")
	add("speed", mile/3600, false, "mph")
	add("speed", nmi/3600, false, "kn")
	add("speed", 6080*foot/3600, false, "admkn")
	add("temperature", 1, false, "C", "cel", "F", "fah", "Rank", "Reau")
	add("temperature", 1, true, "K", "kel")

	numErr := errValue(sheet.ErrNum)

	for name, base := range map[string]int{"BIN": 2, "OCT": 8, "HEX": 16} {
		regScalar(name+"2DEC", 1, 1, func(a []sheet.Value) sheet.Value {
			n, err := toDec(a[0], base)
			if err != nil {
				return *err
			}
			return nval(n)
		})
		places := func(a []sheet.Value) (*float64, *sheet.Value) {
			if len(a) < 2 || a[1].Kind == sheet.Empty {
				return nil, nil
			}
			p, err := toNum(a[1])
			return &p, err
		}
		regScalar("DEC2"+name, 1, 2, func(a []sheet.Value) sheet.Value {
			n, err := toNum(a[0])
			if err != nil {
				return *err
			}
			if a[0].Kind == sheet.Bool {
				return errValue(sheet.ErrValue)
			}
			p, err := places(a)
			if err != nil {
				return *err
			}
			return fromDec(n, base, p)
		})
		for to, toBase := range map[string]int{"BIN": 2, "OCT": 8, "HEX": 16} {
			if to == name {
				continue
			}
			regScalar(name+"2"+to, 1, 2, func(a []sheet.Value) sheet.Value {
				n, err := toDec(a[0], base)
				if err != nil {
					return *err
				}
				p, err := places(a)
				if err != nil {
					return *err
				}
				return fromDec(n, toBase, p)
			})
		}
	}
	const maxBits = 1 << 48
	bitwise := func(name string, f func(a, b uint64) uint64) {
		regNum(name, 2, 2, func(x []float64) sheet.Value {
			for _, v := range x {
				if v < 0 || v >= maxBits || v != math.Trunc(v) {
					return numErr
				}
			}
			return nval(float64(f(uint64(x[0]), uint64(x[1]))))
		})
	}
	bitwise("BITAND", func(a, b uint64) uint64 { return a & b })
	bitwise("BITOR", func(a, b uint64) uint64 { return a | b })
	bitwise("BITXOR", func(a, b uint64) uint64 { return a ^ b })
	shift := func(name string, sign float64) {
		regNum(name, 2, 2, func(x []float64) sheet.Value {
			n := math.Trunc(x[1]) * sign
			if x[0] < 0 || x[0] >= maxBits || x[0] != math.Trunc(x[0]) || math.Abs(n) > 53 {
				return numErr
			}
			v := math.Floor(x[0] * math.Pow(2, n))
			if v >= maxBits {
				return numErr
			}
			return nval(v)
		})
	}
	shift("BITLSHIFT", 1)
	shift("BITRSHIFT", -1)
	regOpt("DELTA", 1, []float64{0, 0}, func(_ *ctx, x []float64) sheet.Value { return nval(sheet.Boolean(x[0] == x[1]).Num) })
	regOpt("GESTEP", 1, []float64{0, 0}, func(_ *ctx, x []float64) sheet.Value { return nval(sheet.Boolean(x[0] >= x[1]).Num) })
	regOpt("ERF", 1, []float64{0, math.NaN()}, func(_ *ctx, x []float64) sheet.Value {
		if math.IsNaN(x[1]) {
			return nval(math.Erf(x[0]))
		}
		return nval(math.Erf(x[1]) - math.Erf(x[0]))
	})
	regNum("ERF.PRECISE", 1, 1, func(x []float64) sheet.Value { return nval(math.Erf(x[0])) })
	regNum("ERFC", 1, 1, func(x []float64) sheet.Value { return nval(math.Erfc(x[0])) })
	funcs["ERFC.PRECISE"] = funcs["ERFC"]
	bessel := func(name string, positive bool, f func(x float64, n int) float64) {
		regNum(name, 2, 2, func(x []float64) sheet.Value {
			n := math.Trunc(x[1])
			if n < 0 || n > 1e6 || positive && x[0] <= 0 {
				return numErr
			}
			return numResult(f(x[0], int(n)))
		})
	}
	bessel("BESSELJ", false, func(x float64, n int) float64 { return math.Jn(n, x) })
	bessel("BESSELY", true, func(x float64, n int) float64 { return math.Yn(n, x) })
	bessel("BESSELI", false, func(x float64, n int) float64 {
		if x == 0 {
			return sheet.Boolean(n == 0).Num
		}
		return besselI(x, n)
	})
	bessel("BESSELK", true, besselK)

	// ---- complex ----
	regScalar("COMPLEX", 2, 3, func(a []sheet.Value) sheet.Value {
		var x [2]float64
		for i := range x {
			f, err := toNum(a[i])
			if err != nil {
				return *err
			}
			x[i] = f
		}
		suffix := byte('i')
		if len(a) > 2 && a[2].Kind != sheet.Empty {
			if a[2].IsError() {
				return a[2]
			}
			if s := toStr(a[2]); s == "j" {
				suffix = 'j'
			} else if s != "i" && s != "" {
				return errValue(sheet.ErrValue)
			}
		}
		return formatComplex(complex(x[0], x[1]), suffix)
	})
	real1 := func(name string, f func(z complex128) sheet.Value) {
		regScalar(name, 1, 1, func(a []sheet.Value) sheet.Value {
			z, _, err := parseComplex(a[0])
			if err != nil {
				return *err
			}
			return f(z)
		})
	}
	real1("IMREAL", func(z complex128) sheet.Value { return nval(real(z)) })
	real1("IMAGINARY", func(z complex128) sheet.Value { return nval(imag(z)) })
	real1("IMABS", func(z complex128) sheet.Value { return nval(cmplx.Abs(z)) })
	real1("IMARGUMENT", func(z complex128) sheet.Value {
		if z == 0 {
			return errValue(sheet.ErrDiv0)
		}
		return nval(cmplx.Phase(z))
	})
	for name, f := range map[string]func(z complex128) complex128{
		"IMCONJUGATE": cmplx.Conj, "IMSIN": cmplx.Sin, "IMCOS": cmplx.Cos, "IMTAN": cmplx.Tan, "IMSINH": cmplx.Sinh, "IMCOSH": cmplx.Cosh,
		"IMCOT": func(z complex128) complex128 { return cmplx.Cos(z) / cmplx.Sin(z) }, "IMEXP": cmplx.Exp, "IMSQRT": cmplx.Sqrt,
		"IMSEC":  func(z complex128) complex128 { return 1 / cmplx.Cos(z) },
		"IMCSC":  func(z complex128) complex128 { return 1 / cmplx.Sin(z) },
		"IMSECH": func(z complex128) complex128 { return 1 / cmplx.Cosh(z) },
		"IMCSCH": func(z complex128) complex128 { return 1 / cmplx.Sinh(z) },
		"IMLN":   cmplx.Log, "IMLOG10": cmplx.Log10,
		"IMLOG2": func(z complex128) complex128 { return cmplx.Log(z) / complex(math.Ln2, 0) },
	} {
		regScalar(name, 1, 1, func(a []sheet.Value) sheet.Value {
			z, suffix, err := parseComplex(a[0])
			if err != nil {
				return *err
			}
			return formatComplex(f(z), suffix)
		})
	}
	two := func(name string, f func(a, b complex128) complex128) {
		regScalar(name, 2, 2, func(a []sheet.Value) sheet.Value {
			x, s1, err := parseComplex(a[0])
			if err != nil {
				return *err
			}
			y, s2, err := parseComplex(a[1])
			if err != nil {
				return *err
			}
			if s1 != 0 && s2 != 0 && s1 != s2 {
				return errValue(sheet.ErrValue)
			}
			return formatComplex(f(x, y), max(s1, s2))
		})
	}
	two("IMSUB", func(a, b complex128) complex128 { return a - b })
	two("IMDIV", func(a, b complex128) complex128 {
		if b == 0 {
			return cmplx.NaN()
		}
		d := real(b)*real(b) + imag(b)*imag(b)
		return complex((real(a)*real(b)+imag(a)*imag(b))/d, (imag(a)*real(b)-real(a)*imag(b))/d)
	})
	regScalar("IMPOWER", 2, 2, func(a []sheet.Value) sheet.Value {
		z, suffix, err := parseComplex(a[0])
		if err != nil {
			return *err
		}
		n, err := toNum(a[1])
		if err != nil {
			return *err
		}
		if z == 0 {
			if n <= 0 {
				return numErr
			}
			return sheet.Str("0")
		}
		sin, cos := math.Sincos(cmplx.Phase(z) * n)
		r := math.Pow(cmplx.Abs(z), n)
		return formatComplex(complex(r*cos, r*sin), suffix)
	})
	many := func(name string, start complex128, f func(a, b complex128) complex128) {
		reg(name, 1, -1, func(c *ctx, args []val) val {
			z, suffix := start, byte(0)
			for _, arg := range args {
				for _, v := range c.values(arg) {
					if v.Kind == sheet.Empty {
						continue
					}
					x, s, err := parseComplex(v)
					if err != nil {
						return scalar(*err)
					}
					if s != 0 && suffix != 0 && s != suffix {
						return errv(sheet.ErrValue)
					}
					suffix = max(suffix, s)
					z = f(z, x)
				}
			}
			return scalar(formatComplex(z, suffix))
		})
	}
	many("IMSUM", 0, func(a, b complex128) complex128 { return a + b })
	many("IMPRODUCT", 1, func(a, b complex128) complex128 { return a * b })

	// ---- CONVERT ----
	find := func(name string) (unit, bool) {
		if u, ok := units[name]; ok {
			return u, true
		}
		for n := 2; n >= 1; n-- {
			if len(name) <= n {
				continue
			}
			u, ok := units[name[n:]]
			if !ok {
				continue
			}
			if p, ok := binaryPrefixes[name[:n]]; ok && u.kind == "information" {
				u.factor *= p
				return u, true
			}
			if p, ok := metricPrefixes[name[:n]]; ok && u.metric {
				switch u.kind {
				case "area":
					p *= p
				case "volume":
					if strings.HasSuffix(name, "3") {
						p *= p * p
					}
				}
				if name[n:] == "ar" {
					p = metricPrefixes[name[:n]]
				}
				u.factor *= p
				return u, true
			}
		}
		return unit{}, false
	}
	regScalar("CONVERT", 3, 3, func(a []sheet.Value) sheet.Value {
		x, err := toNum(a[0])
		if err != nil {
			return *err
		}
		for _, v := range a[1:] {
			if v.IsError() {
				return v
			}
		}
		fromName, toName := toStr(a[1]), toStr(a[2])
		from, ok := find(fromName)
		to, ok2 := find(toName)
		if !ok || !ok2 || from.kind != to.kind {
			return errValue(sheet.ErrNA)
		}
		if from.kind != "temperature" {
			if fromName == toName {
				return nval(x)
			}
			return numResult(x * from.factor / to.factor)
		}
		if from == to && strings.EqualFold(fromName[:1], toName[:1]) && fromName[0] != 'R' && fromName[0] != 'r' {
			return nval(x)
		}
		switch fromName {
		case "C", "cel":
			x += 273.15
		case "F", "fah":
			x = (x + 459.67) / 1.8
		case "Rank":
			x /= 1.8
		case "Reau":
			x = x*1.25 + 273.15
		default:
			x *= from.factor
		}
		switch toName {
		case "C", "cel":
			x -= 273.15
		case "F", "fah":
			x = x*1.8 - 459.67
		case "Rank":
			x *= 1.8
		case "Reau":
			x = (x - 273.15) * 0.8
		default:
			x /= to.factor
		}
		return nval(roundSig(x))
	})
}
