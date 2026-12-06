package formula

import (
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/sheet"
)

func mustRegexp(s string) *regexp.Regexp { return regexp.MustCompile(s) }

func (c *ctx) d1904() bool { return c.e.WB.Date1904 }

// serialArg reads a date argument: a number, or text that is a date.
func serialArg(v sheet.Value, d1904 bool) (float64, *sheet.Value) {
	if v.Kind == sheet.Text {
		if f, _, ok := numfmt.ParseDate(v.Str, d1904); ok {
			return f, nil
		}
	}
	f, err := toNum(v)
	if err != nil {
		return 0, err
	}
	if f < 0 {
		e := sheet.Err(sheet.ErrNum)
		return 0, &e
	}
	return f, nil
}

func dateFn(name string, min, max int, f func(c *ctx, s []float64, given int) sheet.Value) {
	reg(name, min, max, func(c *ctx, args []val) val {
		return c.mapArgs(args, func(a []sheet.Value) sheet.Value {
			xs := make([]float64, len(a))
			for i, v := range a {
				if i == 0 {
					x, err := serialArg(v, c.d1904())
					if err != nil {
						return *err
					}
					xs[i] = x
					continue
				}
				x, err := toNum(v)
				if err != nil {
					return *err
				}
				xs[i] = x
			}
			return f(c, xs, len(a))
		})
	})
}

func (c *ctx) parts(serial float64) numfmt.Parts {
	p, _ := numfmt.Split(serial, c.d1904())
	return p
}

func (c *ctx) dateOf(serial float64) time.Time {
	return numfmt.FromSerial(math.Floor(serial), c.d1904())
}

func (c *ctx) serialOf(t time.Time) float64 { return numfmt.ToSerial(t, c.d1904()) }

func init() {
	reg("TODAY", 0, 0, func(c *ctx, args []val) val {
		n := c.e.Now()
		return num(c.serialOf(time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)))
	})
	reg("NOW", 0, 0, func(c *ctx, args []val) val {
		n := c.e.Now()
		return num(c.serialOf(time.Date(n.Year(), n.Month(), n.Day(), n.Hour(), n.Minute(), n.Second(), n.Nanosecond(), time.UTC)))
	})
	reg("DATE", 3, 3, func(c *ctx, args []val) val {
		return c.mapArgs(args, func(a []sheet.Value) sheet.Value {
			var x [3]float64
			for i := range x {
				f, err := toNum(a[i])
				if err != nil {
					return *err
				}
				x[i] = math.Trunc(f)
			}
			y := int(x[0])
			if y < 1900 && !c.d1904() || y < 1904 && c.d1904() {
				if y < 0 {
					return sheet.Err(sheet.ErrNum)
				}
				if y < 1900 {
					y += 1900
				}
			}
			if y > 9999 {
				return sheet.Err(sheet.ErrNum)
			}
			// Excel: DATE(1900,2,29) is serial 60, the day that never was.
			if !c.d1904() && y == 1900 && x[1] == 2 && x[2] == 29 {
				return sheet.Num(60)
			}
			s := numfmt.DateSerial(y, int(x[1]), int(x[2]), c.d1904())
			if s < 0 {
				return sheet.Err(sheet.ErrNum)
			}
			// Months and days that roll past Feb 1900 count the fake leap
			// day too.
			return sheet.Num(s)
		})
	})
	reg("TIME", 3, 3, func(c *ctx, args []val) val {
		return c.mapArgs(args, func(a []sheet.Value) sheet.Value {
			var x [3]float64
			for i := range x {
				f, err := toNum(a[i])
				if err != nil {
					return *err
				}
				x[i] = math.Trunc(f)
			}
			secs := x[0]*3600 + x[1]*60 + x[2]
			if secs < 0 {
				return sheet.Err(sheet.ErrNum)
			}
			return sheet.Num(math.Mod(secs, 86400) / 86400)
		})
	})
	dateFn("YEAR", 1, 1, func(c *ctx, s []float64, _ int) sheet.Value { return nval(float64(c.parts(s[0]).Year)) })
	dateFn("MONTH", 1, 1, func(c *ctx, s []float64, _ int) sheet.Value { return nval(float64(c.parts(s[0]).Month)) })
	dateFn("DAY", 1, 1, func(c *ctx, s []float64, _ int) sheet.Value { return nval(float64(c.parts(s[0]).Day)) })
	dateFn("HOUR", 1, 1, func(c *ctx, s []float64, _ int) sheet.Value { return nval(float64(c.parts(toSecond(s[0])).Hour)) })
	dateFn("MINUTE", 1, 1, func(c *ctx, s []float64, _ int) sheet.Value { return nval(float64(c.parts(toSecond(s[0])).Minute)) })
	dateFn("SECOND", 1, 1, func(c *ctx, s []float64, _ int) sheet.Value { return nval(float64(c.parts(toSecond(s[0])).Second)) })
	dateFn("WEEKDAY", 1, 2, func(c *ctx, s []float64, given int) sheet.Value {
		kind := 1.0
		if given > 1 {
			kind = s[1]
		}
		wd := numfmt.Weekday(s[0], c.d1904()) // 0 Sunday
		switch int(kind) {
		case 1, 17:
			return nval(float64(wd + 1))
		case 2, 11:
			return nval(float64((wd+6)%7 + 1))
		case 3:
			return nval(float64((wd + 6) % 7))
		case 12, 13, 14, 15, 16:
			start := int(kind) - 10 // 12 Tuesday=2 ... 16 Saturday=6
			return nval(float64((wd-start+7)%7 + 1))
		}
		return errValue(sheet.ErrNum)
	})
	dateFn("WEEKNUM", 1, 2, func(c *ctx, s []float64, given int) sheet.Value {
		kind := 1
		if given > 1 {
			kind = int(s[1])
		}
		if kind == 21 {
			_, w := c.dateOf(s[0]).ISOWeek()
			return nval(float64(w))
		}
		start := map[int]int{1: 0, 17: 0, 2: 1, 11: 1, 12: 2, 13: 3, 14: 4, 15: 5, 16: 6}
		st, ok := start[kind]
		if !ok {
			return errValue(sheet.ErrNum)
		}
		t := c.dateOf(s[0])
		jan1 := time.Date(t.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		offset := (int(jan1.Weekday()) - st + 7) % 7
		return nval(float64((t.YearDay()-1+offset)/7 + 1))
	})
	dateFn("ISOWEEKNUM", 1, 1, func(c *ctx, s []float64, _ int) sheet.Value {
		_, w := c.dateOf(s[0]).ISOWeek()
		return nval(float64(w))
	})
	dateFn("EDATE", 2, 2, func(c *ctx, s []float64, _ int) sheet.Value {
		return nval(c.addMonths(s[0], int(math.Trunc(s[1])), false))
	})
	dateFn("EOMONTH", 2, 2, func(c *ctx, s []float64, _ int) sheet.Value {
		return nval(c.addMonths(s[0], int(math.Trunc(s[1])), true))
	})
	dateFn("DAYS", 2, 2, func(c *ctx, s []float64, _ int) sheet.Value {
		return nval(math.Floor(s[0]) - math.Floor(s[1]))
	})
	reg("DATEDIF", 3, 3, func(c *ctx, args []val) val {
		a, err := serialArg(c.scalarOf(args[0]), c.d1904())
		if err != nil {
			return scalar(*err)
		}
		b, err := serialArg(c.scalarOf(args[1]), c.d1904())
		if err != nil {
			return scalar(*err)
		}
		unit, err := c.strOf(args[2])
		if err != nil {
			return scalar(*err)
		}
		a, b = math.Floor(a), math.Floor(b)
		if a > b {
			return errv(sheet.ErrNum)
		}
		pa, pb := c.parts(a), c.parts(b)
		months := (pb.Year-pa.Year)*12 + pb.Month - pa.Month
		if pb.Day < pa.Day {
			months--
		}
		switch strings.ToUpper(unit) {
		case "D":
			return num(b - a)
		case "M":
			return num(float64(months))
		case "Y":
			return num(float64(months / 12))
		case "YM":
			return num(float64(months % 12))
		case "MD":
			d := pb.Day - pa.Day
			if d < 0 {
				// Days in the month before b's month.
				prev := time.Date(pb.Year, time.Month(pb.Month), 0, 0, 0, 0, 0, time.UTC)
				d += prev.Day()
			}
			return num(float64(d))
		case "YD":
			ta := c.dateOf(a)
			y := pb.Year
			if pb.Month < pa.Month || pb.Month == pa.Month && pb.Day < pa.Day {
				y--
			}
			start := time.Date(y, ta.Month(), ta.Day(), 0, 0, 0, 0, time.UTC)
			return num(math.Round(c.dateOf(b).Sub(start).Hours() / 24))
		}
		return errv(sheet.ErrNum)
	})
	dateFn("DAYS360", 2, 3, func(c *ctx, s []float64, given int) sheet.Value {
		european := given > 2 && s[2] != 0
		a, b := c.parts(s[0]), c.parts(s[1])
		d1, d2 := a.Day, b.Day
		if european {
			d1, d2 = min(d1, 30), min(d2, 30)
		} else {
			lastFeb := func(p numfmt.Parts) bool {
				return p.Month == 2 && p.Day == time.Date(p.Year, 3, 0, 0, 0, 0, 0, time.UTC).Day()
			}
			if lastFeb(a) {
				if lastFeb(b) {
					d2 = 30
				}
				d1 = 30
			}
			if d2 == 31 && d1 >= 30 {
				d2 = 30
			}
			if d1 == 31 {
				d1 = 30
			}
		}
		return nval(float64((b.Year-a.Year)*360 + (b.Month-a.Month)*30 + d2 - d1))
	})
	reg("NETWORKDAYS", 2, 3, func(c *ctx, args []val) val {
		return c.networkDays(args, 1, "")
	})
	reg("NETWORKDAYS.INTL", 2, 4, func(c *ctx, args []val) val {
		return c.networkDays(append(args[:2:2], args[min(3, len(args)):]...), 0, weekendArg(c, args, 2))
	})
	reg("WORKDAY", 2, 3, func(c *ctx, args []val) val {
		return c.workday(args, "")
	})
	reg("WORKDAY.INTL", 2, 4, func(c *ctx, args []val) val {
		return c.workday(append(args[:2:2], args[min(3, len(args)):]...), weekendArg(c, args, 2))
	})
	regScalar("DATEVALUE", 1, 1, func(a []sheet.Value) sheet.Value {
		if a[0].Kind != sheet.Text {
			if a[0].IsError() {
				return a[0]
			}
			return errValue(sheet.ErrValue)
		}
		f, _, ok := numfmt.ParseDate(a[0].Str, false)
		if !ok {
			return errValue(sheet.ErrValue)
		}
		return nval(math.Floor(f))
	})
	regScalar("TIMEVALUE", 1, 1, func(a []sheet.Value) sheet.Value {
		if a[0].Kind != sheet.Text {
			if a[0].IsError() {
				return a[0]
			}
			return errValue(sheet.ErrValue)
		}
		f, _, ok := numfmt.ParseDate(a[0].Str, false)
		if !ok {
			return errValue(sheet.ErrValue)
		}
		return nval(f - math.Floor(f))
	})
	dateFn("YEARFRAC", 2, 3, func(c *ctx, s []float64, given int) sheet.Value {
		basis := 0
		if given > 2 {
			basis = int(s[2])
		}
		a, b := math.Floor(s[0]), math.Floor(s[1])
		if a > b {
			a, b = b, a
		}
		pa, pb := c.parts(a), c.parts(b)
		switch basis {
		case 0: // US 30/360
			d1, d2 := pa.Day, pb.Day
			if d1 == 31 {
				d1 = 30
			}
			if d2 == 31 && d1 >= 30 {
				d2 = 30
			}
			lastFeb := func(p numfmt.Parts) bool {
				return p.Month == 2 && p.Day == time.Date(p.Year, 3, 0, 0, 0, 0, 0, time.UTC).Day()
			}
			if lastFeb(pa) {
				d1 = 30
				if lastFeb(pb) {
					d2 = 30
				}
			}
			return nval(float64((pb.Year-pa.Year)*360+(pb.Month-pa.Month)*30+d2-d1) / 360)
		case 1: // actual/actual
			if pa.Year == pb.Year {
				days := 365.0
				if isLeap(pa.Year) {
					days = 366
				}
				return nval((b - a) / days)
			}
			// Less than a year apart across a year end.
			oneYear := c.serialOf(time.Date(pa.Year+1, time.Month(pa.Month), pa.Day, 0, 0, 0, 0, time.UTC))
			if b <= oneYear {
				days := 365.0
				if isLeap(pa.Year) && (pa.Month < 3) || isLeap(pb.Year) && (pb.Month > 2 || pb.Month == 2 && pb.Day == 29) {
					days = 366
				}
				return nval((b - a) / days)
			}
			total := 0.0
			for y := pa.Year; y <= pb.Year; y++ {
				if isLeap(y) {
					total += 366
				} else {
					total += 365
				}
			}
			return nval((b - a) / (total / float64(pb.Year-pa.Year+1)))
		case 2:
			return nval((b - a) / 360)
		case 3:
			return nval((b - a) / 365)
		case 4:
			d1, d2 := min(pa.Day, 30), min(pb.Day, 30)
			return nval(float64((pb.Year-pa.Year)*360+(pb.Month-pa.Month)*30+d2-d1) / 360)
		}
		return errValue(sheet.ErrNum)
	})
}

func isLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// addMonths is EDATE (and EOMONTH with end set): the same day n months
// later, clamped to the end of the month.
func (c *ctx) addMonths(serial float64, n int, end bool) float64 {
	t := c.dateOf(serial)
	y, m := t.Year(), int(t.Month())+n
	first := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	d := t.Day()
	if end || d > last {
		d = last
	}
	return c.serialOf(time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, time.UTC))
}

// weekendArg reads the weekend of the .INTL functions: a number 1-17 or a
// seven character mask "0000011" from Monday.
func weekendArg(c *ctx, args []val, i int) string {
	if len(args) <= i || isMissing(args[i]) {
		return "0000011"
	}
	v := c.scalarOf(args[i])
	if v.Kind == sheet.Text {
		return v.Str
	}
	f, err := toNum(v)
	if err != nil {
		return "bad"
	}
	masks := map[int]string{1: "0000011", 2: "1000001", 3: "1100000", 4: "0110000", 5: "0011000", 6: "0001100", 7: "0000110",
		11: "0000001", 12: "1000000", 13: "0100000", 14: "0010000", 15: "0001000", 16: "0000100", 17: "0000010"}
	if m, ok := masks[int(f)]; ok {
		return m
	}
	return "bad"
}

func (c *ctx) holidays(args []val, i int) (map[float64]bool, *sheet.Value) {
	h := map[float64]bool{}
	if len(args) <= i {
		return h, nil
	}
	for _, v := range c.values(args[i]) {
		switch v.Kind {
		case sheet.Number:
			h[math.Floor(v.Num)] = true
		case sheet.Error:
			return nil, &v
		}
	}
	return h, nil
}

func isWeekend(serial float64, mask string, d1904 bool) bool {
	wd := numfmt.Weekday(serial, d1904) // 0 Sunday
	return mask[(wd+6)%7] == '1'        // the mask starts on Monday
}

func (c *ctx) networkDays(args []val, _ int, mask string) val {
	if mask == "" {
		mask = "0000011"
	}
	if len(mask) != 7 || strings.Trim(mask, "01") != "" || mask == "1111111" {
		return errv(sheet.ErrValue)
	}
	a, err := serialArg(c.scalarOf(args[0]), c.d1904())
	if err != nil {
		return scalar(*err)
	}
	b, err := serialArg(c.scalarOf(args[1]), c.d1904())
	if err != nil {
		return scalar(*err)
	}
	h, herr := c.holidays(args, 2)
	if herr != nil {
		return scalar(*herr)
	}
	a, b = math.Floor(a), math.Floor(b)
	sign := 1.0
	if a > b {
		a, b, sign = b, a, -1
	}
	if b > 3e6 {
		return errv(sheet.ErrNum)
	}
	n := 0.0
	for d := a; d <= b; d++ {
		if !isWeekend(d, mask, c.d1904()) && !h[d] {
			n++
		}
	}
	return num(sign * n)
}

func (c *ctx) workday(args []val, mask string) val {
	if mask == "" {
		mask = "0000011"
	}
	if len(mask) != 7 || strings.Trim(mask, "01") != "" || mask == "1111111" {
		return errv(sheet.ErrValue)
	}
	start, err := serialArg(c.scalarOf(args[0]), c.d1904())
	if err != nil {
		return scalar(*err)
	}
	days, err := c.numOf(args[1])
	if err != nil {
		return scalar(*err)
	}
	h, herr := c.holidays(args, 2)
	if herr != nil {
		return scalar(*herr)
	}
	if math.Abs(days) > 3e6 {
		return errv(sheet.ErrNum)
	}
	d := math.Floor(start)
	step := 1.0
	n := math.Trunc(days)
	if n < 0 {
		step, n = -1, -n
	}
	for n > 0 {
		d += step
		if !isWeekend(d, mask, c.d1904()) && !h[d] {
			n--
		}
	}
	return num(d)
}

// toSecond rounds a serial to the whole second, as HOUR, MINUTE and
// SECOND see it: 23:59:59.6 is midnight.
func toSecond(serial float64) float64 { return math.Round(serial*86400) / 86400 }
