package numfmt

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// Formats that typing gives a cell, as in Excel (en-US).
const (
	FmtPercent    = "0%"
	FmtPercent2   = "0.00%"
	FmtThousands  = "#,##0"
	FmtThousands2 = "#,##0.00"
	FmtScientific = "0.00E+00"
	FmtFraction   = "# ?/?"
	FmtFraction2  = "# ??/??"
	FmtISODate    = "yyyy-mm-dd"
	FmtISODateTm  = "yyyy-mm-dd hh:mm"
	FmtISODateSec = "yyyy-mm-dd hh:mm:ss"
	FmtUSDate     = "m/d/yyyy"
	FmtUSDateTm   = "m/d/yyyy h:mm"
	FmtDayMonth   = "d-mmm"
	FmtDayMonYear = "d-mmm-yy"
	FmtMonthYear  = "mmm-yy"
	FmtTime       = "h:mm"
	FmtTimeSec    = "h:mm:ss"
	FmtTimeAMPM   = "h:mm AM/PM"
	FmtTimeSecAP  = "h:mm:ss AM/PM"
)

// Now is the clock for dates typed without a year; tests replace it.
var Now = time.Now

// ParseInput reads what is typed in a cell: numbers (also with thousands
// separators, a currency sign, a percent sign, in parentheses or in
// scientific notation), fractions, dates, times, TRUE and FALSE, and error
// codes. It returns the value and the number format the cell should get
// ("" to keep the cell's format). Anything else is text.
func ParseInput(s string, date1904 bool) (sheet.Value, string) {
	t := strings.TrimSpace(s)
	if t == "" {
		if s == "" {
			return sheet.Value{}, ""
		}
		return sheet.Str(s), ""
	}
	switch strings.ToUpper(t) {
	case "TRUE":
		return sheet.Boolean(true), ""
	case "FALSE":
		return sheet.Boolean(false), ""
	}
	for _, code := range sheet.ErrorCodes {
		if strings.EqualFold(t, code) {
			return sheet.Err(code), ""
		}
	}
	if f, format, ok := parseNumber(t); ok {
		return sheet.Num(f), format
	}
	if f, format, ok := parseFraction(t); ok {
		return sheet.Num(f), format
	}
	if f, format, ok := ParseDate(t, date1904); ok {
		return sheet.Num(f), format
	}
	return sheet.Str(s), ""
}

// ParseField reads a field of a CSV file like ParseInput, but keeps as
// text what a number would lose: leading zeros ("007", zip codes),
// numbers with more than 15 digits (card and account numbers) and a
// leading plus ("+31 ...", phone numbers). Numbers, LibreOffice and
// Google Sheets keep those as text too.
func ParseField(s string, date1904 bool) (sheet.Value, string) {
	t := strings.TrimSpace(s)
	if t != s && t != "" {
		// Spaces around a field are data in a CSV file.
		if _, _, ok := parseNumber(t); !ok {
			return sheet.Str(s), ""
		}
	}
	if strings.HasPrefix(t, "+") {
		return sheet.Str(s), ""
	}
	digits := 0
	for i := 0; i < len(t); i++ {
		if t[i] >= '0' && t[i] <= '9' {
			digits++
		}
	}
	if len(t) > 1 && t[0] == '0' && t[1] >= '0' && t[1] <= '9' {
		return sheet.Str(s), ""
	}
	if digits > 15 && !strings.ContainsAny(t, "eE") {
		if _, _, ok := parseNumber(t); ok {
			return sheet.Str(s), ""
		}
	}
	if len(t) > 0 && t[0] == '=' {
		return sheet.Str(s), ""
	}
	return ParseInput(s, date1904)
}

// currencies are the symbols recognised before a number.
var currencies = []string{"$", "€", "£", "¥"}

// parseNumber reads numbers with an optional sign, currency, thousands
// separators, percent or parentheses.
func parseNumber(t string) (float64, string, bool) {
	neg := false
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		neg = true
		t = strings.TrimSpace(t[1 : len(t)-1])
	}
	if strings.HasPrefix(t, "-") {
		if neg {
			return 0, "", false
		}
		neg = true
		t = strings.TrimSpace(t[1:])
	} else if strings.HasPrefix(t, "+") && !neg {
		t = strings.TrimSpace(t[1:])
	}
	cur := ""
	for _, c := range currencies {
		if strings.HasPrefix(t, c) {
			cur = c
			t = strings.TrimSpace(t[len(c):])
			break
		}
	}
	if cur != "" && strings.HasPrefix(t, "-") && !neg {
		neg = true
		t = strings.TrimSpace(t[1:])
	}
	if cur == "" {
		for _, c := range []string{"€"} { // 5 € and 5€ as in Europe
			if strings.HasSuffix(t, c) {
				cur = c + "_after"
				t = strings.TrimSpace(t[:len(t)-len(c)])
			}
		}
	}
	pct := false
	if strings.HasSuffix(t, "%") {
		pct = true
		t = strings.TrimSpace(t[:len(t)-1])
	}
	if t == "" {
		return 0, "", false
	}
	thousands := false
	if strings.Contains(t, ",") {
		ip, fp, hasPoint := strings.Cut(t, ".")
		groups := strings.Split(ip, ",")
		if len(groups[0]) < 1 || len(groups[0]) > 3 {
			return 0, "", false
		}
		for _, g := range groups[1:] {
			if len(g) != 3 {
				return 0, "", false
			}
		}
		t = strings.Join(groups, "")
		if hasPoint {
			t += "." + fp
		}
		thousands = true
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= '0' && c <= '9' || c == '.' || c == 'e' || c == 'E' || (c == '+' || c == '-') && i > 0 && (t[i-1] == 'e' || t[i-1] == 'E')) {
			return 0, "", false
		}
	}
	if t[0] == 'e' || t[0] == 'E' {
		return 0, "", false
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, "", false
	}
	if neg {
		f = -f
	}
	_, frac, hasDec := strings.Cut(t, ".")
	exp := strings.ContainsAny(t, "eE")
	if exp {
		frac, _, _ = strings.Cut(frac, "e")
		frac, _, _ = strings.Cut(frac, "E")
	}
	format := ""
	switch {
	case pct:
		f /= 100
		format = FmtPercent
		if hasDec && len(frac) > 0 {
			format = FmtPercent2
		}
	case cur != "":
		sym := strings.TrimSuffix(cur, "_after")
		if strings.HasSuffix(cur, "_after") {
			format = "#,##0 \"" + sym + "\""
			if hasDec {
				format = "#,##0.00 \"" + sym + "\""
			}
		} else {
			format = "\"" + sym + "\"#,##0"
			if sym == "$" {
				format = "$#,##0"
			}
			if hasDec {
				format += ".00"
			}
			// Negative amounts in parentheses, as Excel's currency format.
			format = format + "_);(" + format + ")"
		}
	case exp:
		format = FmtScientific
	case thousands:
		format = FmtThousands
		if hasDec {
			format = FmtThousands2
		}
	}
	return f, format, true
}

// parseFraction reads "1 1/2" and "0 3/4" (a plain "1/2" is a date, as
// in Excel).
func parseFraction(t string) (float64, string, bool) {
	neg := strings.HasPrefix(t, "-")
	t = strings.TrimPrefix(t, "-")
	whole, frac, ok := strings.Cut(t, " ")
	if !ok {
		return 0, "", false
	}
	frac = strings.TrimSpace(frac)
	n, d, ok := strings.Cut(frac, "/")
	if !ok {
		return 0, "", false
	}
	w, err1 := strconv.Atoi(whole)
	num, err2 := strconv.Atoi(n)
	den, err3 := strconv.Atoi(d)
	if err1 != nil || err2 != nil || err3 != nil || den == 0 || w < 0 || num < 0 || den < 0 {
		return 0, "", false
	}
	f := float64(w) + float64(num)/float64(den)
	if neg {
		f = -f
	}
	format := FmtFraction
	if den >= 10 {
		format = FmtFraction2
	}
	return f, format, true
}

var monthAbbr = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "sept": 9, "oct": 10, "nov": 11, "dec": 12,
}

func monthByName(s string) int {
	s = strings.ToLower(s)
	if m, ok := monthAbbr[s]; ok {
		return m
	}
	for i, name := range monthNames {
		if strings.EqualFold(name, s) {
			return i + 1
		}
	}
	return 0
}

func validDate(y, m, d int) bool {
	if m < 1 || m > 12 || d < 1 || y < 1900 || y > 9999 {
		return false
	}
	return d <= time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// fullYear expands a two-digit year as Excel does: 00-29 are 2000-2029,
// 30-99 are 1930-1999.
func fullYear(y int, digits int) int {
	if digits <= 2 {
		if y < 30 {
			return 2000 + y
		}
		return 1900 + y
	}
	return y
}

// ParseDate reads a date, a time or both: 2024-03-01, 2024-03-01 13:45,
// 2024-03-01T13:45:00, 3/1/2024, 3/1, 1-Mar-2024, 1 Mar 2024, Mar 1, 2024,
// Mar-24, 13:45, 13:45:30, 1:45 PM. It returns the serial and a format.
func ParseDate(t string, date1904 bool) (float64, string, bool) {
	t = strings.TrimSpace(t)
	datePart, timePart := t, ""
	if i := strings.IndexAny(t, "T "); i > 0 && strings.Contains(t[i:], ":") {
		datePart, timePart = t[:i], strings.TrimSpace(t[i+1:])
		if t[i] == 'T' {
			timePart = strings.TrimSuffix(timePart, "Z")
		}
	} else if strings.Contains(t, ":") || bareHour.MatchString(t) {
		datePart, timePart = "", t
	}
	var serial float64
	format := ""
	if datePart != "" {
		s, f, ok := parseDateOnly(datePart, date1904)
		if !ok {
			return 0, "", false
		}
		serial, format = s, f
	}
	if timePart != "" {
		frac, tf, ok := parseTime(timePart)
		if !ok {
			return 0, "", false
		}
		serial += frac
		switch {
		case format == "":
			format = tf
		case format == FmtISODate && strings.Count(timePart, ":") >= 2:
			format = FmtISODateSec
		case format == FmtISODate:
			format = FmtISODateTm
		default:
			format = FmtUSDateTm
		}
	}
	return serial, format, true
}

func parseDateOnly(t string, date1904 bool) (float64, string, bool) {
	ser := func(y, m, d int) float64 { return DateSerial(y, m, d, date1904) }
	// ISO: 2024-03-01, 2024/03/01.
	for _, sep := range []string{"-", "/"} {
		p := strings.Split(t, sep)
		if len(p) == 3 && len(p[0]) == 4 {
			y, e1 := strconv.Atoi(p[0])
			m, e2 := strconv.Atoi(p[1])
			d, e3 := strconv.Atoi(p[2])
			if e1 == nil && e2 == nil && e3 == nil && validDate(y, m, d) {
				return ser(y, m, d), FmtISODate, true
			}
			return 0, "", false
		}
	}
	// US: 3/1/2024, 3/1/24, 3/1.
	if p := strings.Split(t, "/"); len(p) >= 2 && len(p) <= 3 {
		m, e1 := strconv.Atoi(p[0])
		d, e2 := strconv.Atoi(p[1])
		y := Now().Year()
		var e3 error
		if len(p) == 3 {
			y, e3 = strconv.Atoi(p[2])
			y = fullYear(y, len(p[2]))
		}
		if e1 == nil && e2 == nil && e3 == nil && validDate(y, m, d) {
			if len(p) == 2 {
				return ser(y, m, d), FmtDayMonth, true
			}
			return ser(y, m, d), FmtUSDate, true
		}
		// m/yyyy: the first of the month.
		if len(p) == 2 && e1 == nil && e2 == nil && len(p[1]) == 4 && validDate(d, m, 1) {
			return ser(d, m, 1), FmtMonthYear, true
		}
		return 0, "", false
	}
	// 1-Mar-2024, 1 Mar 2024, 1-Mar, Mar-24, Mar 1, 2024, March 1 2024.
	f := strings.FieldsFunc(t, func(r rune) bool { return r == '-' || r == ' ' || r == ',' })
	switch len(f) {
	case 2:
		if m := monthByName(f[1]); m > 0 { // 1-Mar
			if d, err := strconv.Atoi(f[0]); err == nil && validDate(Now().Year(), m, d) {
				return ser(Now().Year(), m, d), FmtDayMonth, true
			}
		}
		if m := monthByName(f[0]); m > 0 {
			n, err := strconv.Atoi(f[1])
			if err != nil {
				return 0, "", false
			}
			if len(f[1]) == 4 || n > 31 { // Mar-2024, Mar-99
				y := fullYear(n, len(f[1]))
				if validDate(y, m, 1) {
					return ser(y, m, 1), FmtMonthYear, true
				}
				return 0, "", false
			}
			if len(f[1]) == 2 && strings.Contains(t, "-") { // Mar-24 is March 2024
				y := fullYear(n, 2)
				return ser(y, m, 1), FmtMonthYear, true
			}
			if validDate(Now().Year(), m, n) { // Mar 1
				return ser(Now().Year(), m, n), FmtDayMonth, true
			}
		}
	case 3:
		var d, m, y int
		var err1, err2 error
		var ylen int
		if m = monthByName(f[1]); m > 0 { // 1-Mar-2024
			d, err1 = strconv.Atoi(f[0])
			y, err2 = strconv.Atoi(f[2])
			ylen = len(f[2])
		} else if m = monthByName(f[0]); m > 0 { // Mar 1, 2024
			d, err1 = strconv.Atoi(f[1])
			y, err2 = strconv.Atoi(f[2])
			ylen = len(f[2])
		} else {
			return 0, "", false
		}
		y = fullYear(y, ylen)
		if err1 == nil && err2 == nil && validDate(y, m, d) {
			return ser(y, m, d), FmtDayMonYear, true
		}
	}
	return 0, "", false
}

// bareHour is a time typed as an hour only: 1 PM, 11am.
var bareHour = regexp.MustCompile(`^(?i)\d{1,2}\s*[ap]m?$`)

// parseTime reads 13:45, 13:45:30, 13:45:30.5, 1:45 PM, 1 PM.
func parseTime(t string) (float64, string, bool) {
	ampm := ""
	up := strings.ToUpper(t)
	for _, suffix := range []string{"AM", "PM", "A", "P"} {
		if strings.HasSuffix(up, suffix) {
			ampm = suffix[:1]
			t = strings.TrimSpace(t[:len(t)-len(suffix)])
			break
		}
	}
	parts := strings.Split(t, ":")
	if len(parts) > 3 || len(parts) == 1 && ampm == "" {
		return 0, "", false
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 {
		return 0, "", false
	}
	m, s := 0, 0.0
	if len(parts) > 1 {
		if len(parts[1]) != 2 {
			return 0, "", false
		}
		m, err = strconv.Atoi(parts[1])
		if err != nil || m > 59 || m < 0 {
			return 0, "", false
		}
	}
	if len(parts) > 2 {
		s, err = strconv.ParseFloat(parts[2], 64)
		if err != nil || s >= 60 || s < 0 || len(parts[2]) < 2 {
			return 0, "", false
		}
	}
	format := FmtTime
	if len(parts) > 2 {
		format = FmtTimeSec
	}
	if ampm != "" {
		if h < 1 || h > 12 {
			return 0, "", false
		}
		h %= 12
		if ampm == "P" {
			h += 12
		}
		format = FmtTimeAMPM
		if len(parts) > 2 {
			format = FmtTimeSecAP
		}
	} else if h >= 24 && len(parts) < 2 {
		return 0, "", false
	}
	if h >= 24 {
		// 25:30 is a duration of more than a day.
		format = "[h]:mm"
		if len(parts) > 2 {
			format = "[h]:mm:ss"
		}
	}
	return (float64(h)*3600 + float64(m)*60 + s) / 86400, format, true
}
