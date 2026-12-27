package formula

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/sheet"
)

// textArgs converts scalar arguments: the first ones to text, the rest to
// numbers, as most text functions take them.
func textFn(name string, min, max, nText int, f func(s []string, n []float64, given int) sheet.Value) {
	regScalar(name, min, max, func(a []sheet.Value) sheet.Value {
		var ss []string
		var ns []float64
		for i, v := range a {
			if v.IsError() {
				return v
			}
			if i < nText {
				ss = append(ss, toStr(v))
				continue
			}
			x, err := toNum(v)
			if err != nil {
				return *err
			}
			ns = append(ns, x)
		}
		return f(ss, ns, len(a))
	})
}

// delimAt is the length of the longest delimiter at s[i:], or 0.
func delimAt(s string, i int, delims []string, fold bool) int {
	n := 0
	for _, d := range delims {
		if len(d) > n && len(s)-i >= len(d) && (s[i:i+len(d)] == d || fold && strings.EqualFold(s[i:i+len(d)], d)) {
			n = len(d)
		}
	}
	return n
}

func runes(s string) []rune { return []rune(s) }

func init() {
	reg("CONCATENATE", 1, -1, func(c *ctx, args []val) val {
		return c.mapArgs(args, func(v []sheet.Value) sheet.Value {
			var b strings.Builder
			for _, x := range v {
				if x.IsError() {
					return x
				}
				b.WriteString(toStr(x))
			}
			return sheet.Str(b.String())
		})
	})
	reg("CONCAT", 1, -1, func(c *ctx, args []val) val {
		var b strings.Builder
		for _, a := range args {
			for _, x := range c.values(a) {
				if x.IsError() {
					return scalar(x)
				}
				b.WriteString(toStr(x))
			}
		}
		return str(b.String())
	})
	reg("TEXTJOIN", 3, -1, func(c *ctx, args []val) val {
		delim, err := c.strOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		skip, berr := c.boolOf(args[1])
		if berr != nil {
			return scalar(*berr)
		}
		var parts []string
		for _, a := range args[2:] {
			for _, x := range c.values(a) {
				if x.IsError() {
					return scalar(x)
				}
				s := toStr(x)
				if skip && s == "" {
					continue
				}
				parts = append(parts, s)
			}
		}
		return str(strings.Join(parts, delim))
	})
	textFn("LEN", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		return nval(float64(utf8.RuneCountInString(s[0])))
	})
	textFn("LEFT", 1, 2, 1, func(s []string, n []float64, given int) sheet.Value {
		k := 1.0
		if given > 1 {
			k = n[0]
		}
		if k < 0 {
			return errValue(sheet.ErrValue)
		}
		r := runes(s[0])
		return sheet.Str(string(r[:min(len(r), int(k))]))
	})
	textFn("RIGHT", 1, 2, 1, func(s []string, n []float64, given int) sheet.Value {
		k := 1.0
		if given > 1 {
			k = n[0]
		}
		if k < 0 {
			return errValue(sheet.ErrValue)
		}
		r := runes(s[0])
		return sheet.Str(string(r[len(r)-min(len(r), int(k)):]))
	})
	textFn("MID", 3, 3, 1, func(s []string, n []float64, _ int) sheet.Value {
		start, k := int(n[0]), int(n[1])
		if start < 1 || k < 0 {
			return errValue(sheet.ErrValue)
		}
		r := runes(s[0])
		if start > len(r) {
			return sheet.Str("")
		}
		return sheet.Str(string(r[start-1 : min(len(r), start-1+k)]))
	})
	textFn("LOWER", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value { return sheet.Str(strings.ToLower(s[0])) })
	textFn("UPPER", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value { return sheet.Str(strings.ToUpper(s[0])) })
	textFn("PROPER", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		var b strings.Builder
		prevLetter := false
		for _, r := range s[0] {
			if unicode.IsLetter(r) {
				if prevLetter {
					b.WriteRune(unicode.ToLower(r))
				} else {
					b.WriteRune(unicode.ToUpper(r))
				}
				prevLetter = true
			} else {
				b.WriteRune(r)
				prevLetter = false
			}
		}
		return sheet.Str(b.String())
	})
	textFn("TRIM", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		// Only spaces, and inner runs become one space.
		return sheet.Str(strings.Join(strings.FieldsFunc(s[0], func(r rune) bool { return r == ' ' }), " "))
	})
	textFn("CLEAN", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		return sheet.Str(strings.Map(func(r rune) rune {
			if r < 32 {
				return -1
			}
			return r
		}, s[0]))
	})
	textFn("REPT", 2, 2, 1, func(s []string, n []float64, _ int) sheet.Value {
		if n[0] < 0 || float64(len(s[0]))*n[0] > 32767 {
			return errValue(sheet.ErrValue)
		}
		return sheet.Str(strings.Repeat(s[0], int(n[0])))
	})
	textFn("EXACT", 2, 2, 2, func(s []string, _ []float64, _ int) sheet.Value { return sheet.Boolean(s[0] == s[1]) })
	find := func(fold bool) func(s []string, n []float64, given int) sheet.Value {
		return func(s []string, n []float64, given int) sheet.Value {
			start := 1
			if given > 2 {
				start = int(n[0])
			}
			hay := runes(s[1])
			if start < 1 || start > len(hay)+1 {
				return errValue(sheet.ErrValue)
			}
			needle := s[0]
			if fold {
				re := wildcardSearch(needle)
				loc := re.FindStringIndex(string(hay[start-1:]))
				if loc == nil {
					return errValue(sheet.ErrValue)
				}
				return nval(float64(start + utf8.RuneCountInString(string(hay[start-1:])[:loc[0]])))
			}
			i := strings.Index(string(hay[start-1:]), needle)
			if i < 0 {
				return errValue(sheet.ErrValue)
			}
			return nval(float64(start + utf8.RuneCountInString(string(hay[start-1:])[:i])))
		}
	}
	textFn("FIND", 2, 3, 2, find(false))
	textFn("SEARCH", 2, 3, 2, find(true))
	textFn("SUBSTITUTE", 3, 4, 3, func(s []string, n []float64, given int) sheet.Value {
		text, old, repl := s[0], s[1], s[2]
		if old == "" {
			return sheet.Str(text)
		}
		if given < 4 {
			return sheet.Str(strings.ReplaceAll(text, old, repl))
		}
		k := int(n[0])
		if k < 1 {
			return errValue(sheet.ErrValue)
		}
		idx := 0
		for i := 1; ; i++ {
			j := strings.Index(text[idx:], old)
			if j < 0 {
				return sheet.Str(text)
			}
			if i == k {
				return sheet.Str(text[:idx+j] + repl + text[idx+j+len(old):])
			}
			idx += j + len(old)
		}
	})
	regScalar("REPLACE", 4, 4, func(a []sheet.Value) sheet.Value {
		for _, v := range a {
			if v.IsError() {
				return v
			}
		}
		start, err := toNum(a[1])
		if err != nil {
			return *err
		}
		k, err := toNum(a[2])
		if err != nil {
			return *err
		}
		if start < 1 || k < 0 {
			return errValue(sheet.ErrValue)
		}
		r := runes(toStr(a[0]))
		s := min(len(r), int(start)-1)
		e := min(len(r), s+int(k))
		return sheet.Str(string(r[:s]) + toStr(a[3]) + string(r[e:]))
	})
	textFn("CHAR", 1, 1, 0, func(_ []string, n []float64, _ int) sheet.Value {
		c := int(n[0])
		if c < 1 || c > 255 {
			return errValue(sheet.ErrValue)
		}
		return sheet.Str(string(cp1252[c]))
	})
	textFn("CODE", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		if s[0] == "" {
			return errValue(sheet.ErrValue)
		}
		r, _ := utf8.DecodeRuneInString(s[0])
		for i, x := range cp1252 {
			if x == r && i > 0 {
				return nval(float64(i))
			}
		}
		return nval(63) // "?"
	})
	textFn("UNICHAR", 1, 1, 0, func(_ []string, n []float64, _ int) sheet.Value {
		c := int(n[0])
		if c < 1 || c > unicode.MaxRune || c >= 0xD800 && c <= 0xDFFF {
			return errValue(sheet.ErrValue)
		}
		return sheet.Str(string(rune(c)))
	})
	textFn("UNICODE", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		if s[0] == "" {
			return errValue(sheet.ErrValue)
		}
		r, _ := utf8.DecodeRuneInString(s[0])
		return nval(float64(r))
	})
	regScalar("T", 1, 1, func(a []sheet.Value) sheet.Value {
		switch a[0].Kind {
		case sheet.Text, sheet.Error:
			return a[0]
		}
		return sheet.Str("")
	})
	regScalar("VALUE", 1, 1, func(a []sheet.Value) sheet.Value {
		switch a[0].Kind {
		case sheet.Number:
			return a[0]
		case sheet.Error:
			return a[0]
		case sheet.Bool:
			return errValue(sheet.ErrValue)
		case sheet.Empty:
			return nval(0)
		}
		if f, ok := textToNum(a[0].Str); ok {
			return nval(f)
		}
		return errValue(sheet.ErrValue)
	})
	regScalar("NUMBERVALUE", 1, 3, func(a []sheet.Value) sheet.Value {
		for _, v := range a {
			if v.IsError() {
				return v
			}
		}
		s := toStr(a[0])
		dec, group := ".", ","
		if len(a) > 1 && a[1].Kind != sheet.Empty {
			dec = toStr(a[1])
		}
		if len(a) > 2 && a[2].Kind != sheet.Empty {
			group = toStr(a[2])
		}
		if dec == "" || dec == group {
			return errValue(sheet.ErrValue)
		}
		s = strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)
		s = strings.ReplaceAll(s, group[:1], "")
		s = strings.Replace(s, dec[:1], ".", 1)
		pct := 0
		for strings.HasSuffix(s, "%") {
			pct++
			s = s[:len(s)-1]
		}
		if s == "" {
			return nval(0)
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return errValue(sheet.ErrValue)
		}
		return nval(f / math.Pow(100, float64(pct)))
	})
	regScalar("TEXT", 2, 2, func(a []sheet.Value) sheet.Value {
		if a[0].IsError() {
			return a[0]
		}
		if a[1].IsError() {
			return a[1]
		}
		format := toStr(a[1])
		v := a[0]
		if v.Kind == sheet.Text {
			if f, ok := textToNum(v.Str); ok {
				v = sheet.Num(f)
			}
		}
		if v.Kind == sheet.Empty {
			v = sheet.Num(0)
		}
		return sheet.Str(numfmt.Format(v, format, false).Text)
	})
	fixed := func(currency bool) func(a []sheet.Value) sheet.Value {
		return func(a []sheet.Value) sheet.Value {
			x, err := toNum(a[0])
			if err != nil {
				return *err
			}
			d := 2.0
			if len(a) > 1 && a[1].Kind != sheet.Empty {
				if d, err = toNum(a[1]); err != nil {
					return *err
				}
			}
			noCommas := false
			if !currency && len(a) > 2 {
				b, berr := toBool(a[2])
				if berr != nil {
					return *berr
				}
				noCommas = b
			}
			x = roundHalfAway(x, int(d))
			format := "#,##0"
			if noCommas {
				format = "0"
			}
			if d > 0 {
				format += "." + strings.Repeat("0", int(d))
			}
			if currency {
				format = "$" + format + "_);($" + format + ")"
				r := numfmt.FormatNumber(x, format, false).Text
				return sheet.Str(strings.TrimRight(r, " "))
			}
			return sheet.Str(numfmt.FormatNumber(x, format, false).Text)
		}
	}
	regScalar("FIXED", 1, 3, fixed(false))
	regScalar("DOLLAR", 1, 2, fixed(true))
	textAround := func(after bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			var delims []string
			for _, v := range c.values(args[1]) {
				if v.IsError() {
					return scalar(v)
				}
				delims = append(delims, toStr(v))
			}
			n, err := c.optInt(args, 2, 1)
			if err != nil {
				return scalar(*err)
			}
			fold, err := c.optInt(args, 3, 0)
			if err != nil {
				return scalar(*err)
			}
			atEnd, err := c.optInt(args, 4, 0)
			if err != nil {
				return scalar(*err)
			}
			return c.mapArgs(args[:1], func(v []sheet.Value) sheet.Value {
				if v[0].IsError() {
					return v[0]
				}
				text := toStr(v[0])
				if n == 0 {
					return sheet.Err(sheet.ErrValue)
				}
				var at [][2]int // where each delimiter starts and ends
				if slices.Contains(delims, "") {
					at = [][2]int{{0, 0}}
					if n < 0 {
						at = [][2]int{{len(text), len(text)}}
					}
				} else {
					for i := 0; i < len(text); {
						if m := delimAt(text, i, delims, fold == 1); m > 0 {
							at = append(at, [2]int{i, i + m})
							i += m
						} else {
							i++
						}
					}
					if atEnd != 0 && n > 0 {
						at = append(at, [2]int{len(text), len(text)})
					} else if atEnd != 0 {
						at = append([][2]int{{0, 0}}, at...)
					}
				}
				i := n - 1
				if n < 0 {
					i = len(at) + n
				}
				if i < 0 || i >= len(at) {
					if len(args) > 5 && !isMissing(args[5]) {
						return c.scalarOf(args[5])
					}
					return sheet.Err(sheet.ErrNA)
				}
				if after {
					return sheet.Str(text[at[i][1]:])
				}
				return sheet.Str(text[:at[i][0]])
			})
		}
	}
	reg("TEXTBEFORE", 2, 6, textAround(false))
	reg("TEXTAFTER", 2, 6, textAround(true))
}

// wildcardSearch compiles a SEARCH pattern: * and ? with ~ escapes,
// found anywhere, case-insensitively.
func wildcardSearch(p string) interface {
	FindStringIndex(string) []int
} {
	re := wildcard(p)
	src := re.String()
	src = strings.TrimSuffix(strings.Replace(src, "^", "", 1), "$")
	return mustRegexp(src)
}

// cp1252 maps the codes of CHAR and CODE (Windows-1252, as Excel for
// Windows uses).
var cp1252 = func() [256]rune {
	var t [256]rune
	for i := range t {
		t[i] = rune(i)
	}
	high := []rune{0x20AC, 0x81, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x8D, 0x017D, 0x8F,
		0x90, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x9D, 0x017E, 0x0178}
	copy(t[0x80:], high)
	return t
}()
