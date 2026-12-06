package numfmt

import (
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// Result is a formatted value.
type Result struct {
	Text  string
	Color string // RRGGBB from a [Red] style code, empty when none
	// Fill is the character of a "*x" code that repeats to fill the
	// cell, 0 when none; FillAt is the byte offset in Text where it goes.
	Fill   rune
	FillAt int
}

// Format formats a value with an Excel number format; an empty format is
// General. Text values use the text section of the format, if any.
func Format(v sheet.Value, format string, date1904 bool) Result {
	switch v.Kind {
	case sheet.Empty:
		return Result{}
	case sheet.Bool, sheet.Error:
		return Result{Text: v.String()}
	case sheet.Text:
		c := compile(format)
		if c.text == nil {
			return Result{Text: v.Str}
		}
		return c.text.formatText(v.Str)
	}
	return FormatNumber(v.Num, format, date1904)
}

// FormatNumber formats a number with an Excel number format.
func FormatNumber(f float64, format string, date1904 bool) Result {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return Result{Text: sheet.ErrNum}
	}
	c := compile(format)
	sec, abs := c.pick(f)
	if sec == nil {
		return Result{Text: sheet.FormatGeneral(f)}
	}
	r := sec.formatNumber(f, abs, date1904)
	r.Color = sec.color
	return r
}

// ---- compiled formats ----

type tokKind uint8

const (
	tLit       tokKind = iota // literal text
	tDigit                    // 0 # ?
	tPoint                    // decimal point
	tPercent                  // %
	tExp                      // E+ E- e+ e-
	tSlash                    // the / of a fraction
	tAt                       // @
	tGeneral                  // General
	tFill                     // *x
	tYear                     // y yy yyy yyyy
	tMonth                    // m mm mmm mmmm mmmmm
	tDay                      // d dd ddd dddd
	tHour                     // h hh
	tMinute                   // m mm after h or before s
	tSecond                   // s ss
	tSubSec                   // .0 .00 .000 after seconds
	tAMPM                     // AM/PM A/P
	tElapsedH                 // [h]
	tElapsedM                 // [m]
	tElapsedS                 // [s]
	tThousands                // a , between digit placeholders
)

type token struct {
	kind tokKind
	s    string // literal text, or the placeholder character(s)
	n    int    // width of date parts
}

type section struct {
	toks     []token
	color    string
	cond     string // "", "<", "<=", ">", ">=", "=", "<>"
	condVal  float64
	date     bool // has date or time parts
	general  bool
	text     bool // has @
	percent  int
	scale    int // number of scaling commas
	thousand bool
	exp      bool
	frac     bool
	ampm     bool
}

type compiled struct {
	sections []*section // number sections (at most 3)
	text     *section   // the text section
	general  bool       // the whole format is General
}

var (
	cacheMu sync.Mutex
	cache   = map[string]*compiled{}
)

func compile(format string) *compiled {
	cacheMu.Lock()
	c, ok := cache[format]
	cacheMu.Unlock()
	if ok {
		return c
	}
	c = parse(format)
	cacheMu.Lock()
	if len(cache) > 4096 {
		cache = map[string]*compiled{}
	}
	cache[format] = c
	cacheMu.Unlock()
	return c
}

// splitSections splits at the semicolons outside quotes and brackets.
func splitSections(format string) []string {
	var out []string
	var b strings.Builder
	quoted, bracket := false, false
	rs := []rune(format)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quoted:
			if r == '"' {
				quoted = false
			}
		case bracket:
			if r == ']' {
				bracket = false
			}
		case r == '"':
			quoted = true
		case r == '[':
			bracket = true
		case r == '\\' || r == '_' || r == '*':
			b.WriteRune(r)
			if i+1 < len(rs) {
				i++
				b.WriteRune(rs[i])
			}
			continue
		case r == ';':
			out = append(out, b.String())
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	return append(out, b.String())
}

func parse(format string) *compiled {
	c := &compiled{}
	if format == "" || strings.EqualFold(format, "general") {
		c.general = true
		return c
	}
	parts := splitSections(format)
	for i, p := range parts {
		s := parseSection(p)
		if i == 3 || s.text && i > 0 && i == len(parts)-1 || s.text && len(parts) == 1 {
			c.text = s
			if len(parts) == 1 {
				// "@" alone: numbers are General.
				return c
			}
			continue
		}
		if len(c.sections) < 3 {
			c.sections = append(c.sections, s)
		}
	}
	return c
}

var namedColors = map[string]string{
	"black": "000000", "blue": "0000FF", "cyan": "00FFFF", "green": "00FF00",
	"magenta": "FF00FF", "red": "FF0000", "white": "FFFFFF", "yellow": "FFFF00",
}

// colorIndex is Excel's 56-colour palette for [Color n].
var colorIndex = []string{
	"000000", "FFFFFF", "FF0000", "00FF00", "0000FF", "FFFF00", "FF00FF", "00FFFF",
	"800000", "008000", "000080", "808000", "800080", "008080", "C0C0C0", "808080",
	"9999FF", "993366", "FFFFCC", "CCFFFF", "660066", "FF8080", "0066CC", "CCCCFF",
	"000080", "FF00FF", "FFFF00", "00FFFF", "800080", "800000", "008080", "0000FF",
	"00CCFF", "CCFFFF", "CCFFCC", "FFFF99", "99CCFF", "FF99CC", "CC99FF", "FFCC99",
	"3366FF", "33CCCC", "99CC00", "FFCC00", "FF9900", "FF6600", "666699", "969696",
	"003366", "339966", "003300", "333300", "993300", "993366", "333399", "333333",
}

func parseSection(p string) *section {
	s := &section{}
	rs := []rune(p)
	lit := func(str string) {
		if n := len(s.toks); n > 0 && s.toks[n-1].kind == tLit {
			s.toks[n-1].s += str
			return
		}
		s.toks = append(s.toks, token{kind: tLit, s: str})
	}
	lower := func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	}
	run := func(i int, ch rune) int { // length of a run of ch (any case)
		n := 0
		for i+n < len(rs) && lower(rs[i+n]) == ch {
			n++
		}
		return n
	}
	afterPoint := false
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '"':
			j := i + 1
			for j < len(rs) && rs[j] != '"' {
				j++
			}
			lit(string(rs[i+1 : min(j, len(rs))]))
			i = j
		case r == '\\':
			if i+1 < len(rs) {
				i++
				lit(string(rs[i]))
			}
		case r == '_':
			if i+1 < len(rs) {
				i++
			}
			lit(" ")
		case r == '*':
			if i+1 < len(rs) {
				i++
				s.toks = append(s.toks, token{kind: tFill, s: string(rs[i])})
			}
		case r == '[':
			j := i + 1
			for j < len(rs) && rs[j] != ']' {
				j++
			}
			body := string(rs[i+1 : min(j, len(rs))])
			i = j
			s.bracket(body, lit)
		case r == '0' || r == '#' || r == '?':
			s.toks = append(s.toks, token{kind: tDigit, s: string(r)})
		case r == '.':
			// .0 after seconds is a fraction of a second.
			if n := run(i+1, '0'); n > 0 && s.lastDatePart() == tSecond {
				s.toks = append(s.toks, token{kind: tSubSec, n: n})
				i += n
				continue
			}
			if !afterPoint && !s.date {
				afterPoint = true
				s.toks = append(s.toks, token{kind: tPoint})
			} else {
				lit(".")
			}
		case r == ',':
			s.toks = append(s.toks, token{kind: tThousands})
		case r == '%':
			s.percent++
			s.toks = append(s.toks, token{kind: tPercent})
		case (r == 'E' || r == 'e') && i+1 < len(rs) && (rs[i+1] == '+' || rs[i+1] == '-'):
			s.exp = true
			s.toks = append(s.toks, token{kind: tExp, s: string(rs[i+1])})
			i++
		case r == '/' && s.hasDigit():
			s.frac = true
			s.toks = append(s.toks, token{kind: tSlash})
		case r == '@':
			s.text = true
			s.toks = append(s.toks, token{kind: tAt})
		case lower(r) == 'g' && strings.EqualFold(string(rs[i:min(i+7, len(rs))]), "general"):
			s.general = true
			s.toks = append(s.toks, token{kind: tGeneral})
			i += 6
		case lower(r) == 'a' && (strings.EqualFold(string(rs[i:min(i+5, len(rs))]), "am/pm") || strings.EqualFold(string(rs[i:min(i+3, len(rs))]), "a/p")):
			n := 3
			if strings.EqualFold(string(rs[i:min(i+5, len(rs))]), "am/pm") {
				n = 5
			}
			s.ampm, s.date = true, true
			s.toks = append(s.toks, token{kind: tAMPM, s: string(rs[i : i+n])})
			i += n - 1
		case lower(r) == 'y' || lower(r) == 'e' && !s.hasDigit():
			n := run(i, lower(r))
			s.date = true
			s.toks = append(s.toks, token{kind: tYear, n: n})
			i += n - 1
		case lower(r) == 'm':
			n := run(i, 'm')
			s.date = true
			s.toks = append(s.toks, token{kind: tMonth, n: n})
			i += n - 1
		case lower(r) == 'd':
			n := run(i, 'd')
			s.date = true
			s.toks = append(s.toks, token{kind: tDay, n: n})
			i += n - 1
		case lower(r) == 'h':
			n := run(i, 'h')
			s.date = true
			s.toks = append(s.toks, token{kind: tHour, n: n})
			i += n - 1
		case lower(r) == 's':
			n := run(i, 's')
			s.date = true
			s.toks = append(s.toks, token{kind: tSecond, n: n})
			i += n - 1
		default:
			lit(string(r))
		}
	}
	s.resolve()
	return s
}

func (s *section) hasDigit() bool {
	for _, t := range s.toks {
		if t.kind == tDigit {
			return true
		}
	}
	return false
}

func (s *section) lastDatePart() tokKind {
	for i := len(s.toks) - 1; i >= 0; i-- {
		switch k := s.toks[i].kind; k {
		case tYear, tMonth, tDay, tHour, tMinute, tSecond, tElapsedH, tElapsedM, tElapsedS:
			return k
		}
	}
	return tLit
}

// bracket handles [Red], [>100], [$€-407], [h], [mm], [ss].
func (s *section) bracket(body string, lit func(string)) {
	lb := strings.ToLower(body)
	switch {
	case namedColors[lb] != "":
		s.color = namedColors[lb]
	case strings.HasPrefix(lb, "color"):
		if n, err := strconv.Atoi(strings.TrimSpace(lb[5:])); err == nil && n >= 1 && n <= 56 {
			s.color = colorIndex[n-1]
		}
	case strings.HasPrefix(body, "$"):
		sym, _, _ := strings.Cut(body[1:], "-")
		lit(sym)
	case lb != "" && strings.Trim(lb, "h") == "":
		s.date = true
		s.toks = append(s.toks, token{kind: tElapsedH, n: len(lb)})
	case lb != "" && strings.Trim(lb, "m") == "":
		s.date = true
		s.toks = append(s.toks, token{kind: tElapsedM, n: len(lb)})
	case lb != "" && strings.Trim(lb, "s") == "":
		s.date = true
		s.toks = append(s.toks, token{kind: tElapsedS, n: len(lb)})
	default:
		for _, op := range []string{"<=", ">=", "<>", "<", ">", "="} {
			if strings.HasPrefix(body, op) {
				if v, err := strconv.ParseFloat(strings.TrimSpace(body[len(op):]), 64); err == nil {
					s.cond, s.condVal = op, v
				}
				return
			}
		}
	}
}

// resolve settles what the tokens mean in context: minutes against
// months, thousands separators against scaling commas, and the commas of
// date formats, which are literal.
func (s *section) resolve() {
	if s.date {
		// m after h, or before s, is minutes.
		for i, t := range s.toks {
			if t.kind != tMonth || t.n > 2 {
				continue
			}
			prev := s.prevDatePart(i)
			next := s.nextDatePart(i)
			if prev == tHour || prev == tElapsedH || next == tSecond || next == tElapsedS {
				s.toks[i].kind = tMinute
			}
		}
		for i, t := range s.toks {
			if t.kind == tThousands {
				s.toks[i] = token{kind: tLit, s: ","}
			}
			if t.kind == tPoint {
				s.toks[i] = token{kind: tLit, s: "."}
			}
		}
		s.mergeLits()
		return
	}
	// Commas: between digit placeholders they group thousands; right after
	// the last placeholder (before the point or the end) each divides by
	// 1000; elsewhere they are literal.
	lastInt, lastDigit, firstDigit := -1, -1, -1
	pointAt := len(s.toks)
	for i, t := range s.toks {
		if t.kind == tPoint && pointAt == len(s.toks) {
			pointAt = i
		}
		if t.kind == tDigit {
			if firstDigit < 0 {
				firstDigit = i
			}
			if i < pointAt {
				lastInt = i
			}
			lastDigit = i
		}
	}
	for i, t := range s.toks {
		if t.kind != tThousands {
			continue
		}
		switch {
		case firstDigit >= 0 && i > firstDigit && i < lastInt:
			s.thousand = true
			s.toks[i] = token{kind: tLit, s: ""}
		case lastDigit >= 0 && i > lastDigit && s.onlyCommasBetween(lastDigit, i) && (i+1 >= len(s.toks) || s.toks[i+1].kind != tDigit):
			s.scale++
			s.toks[i] = token{kind: tLit, s: ""}
		default:
			s.toks[i] = token{kind: tLit, s: ","}
		}
	}
	s.mergeLits()
}

func (s *section) onlyCommasBetween(a, b int) bool {
	for i := a + 1; i < b; i++ {
		if s.toks[i].kind != tThousands && !(s.toks[i].kind == tLit && s.toks[i].s == "") {
			return false
		}
	}
	return true
}

func (s *section) mergeLits() {
	out := s.toks[:0]
	for _, t := range s.toks {
		if t.kind == tLit {
			if t.s == "" {
				continue
			}
			if n := len(out); n > 0 && out[n-1].kind == tLit {
				out[n-1].s += t.s
				continue
			}
		}
		out = append(out, t)
	}
	s.toks = out
}

func isDatePart(k tokKind) bool {
	switch k {
	case tYear, tMonth, tDay, tHour, tMinute, tSecond, tElapsedH, tElapsedM, tElapsedS, tAMPM:
		return true
	}
	return false
}

func (s *section) prevDatePart(i int) tokKind {
	for j := i - 1; j >= 0; j-- {
		if k := s.toks[j].kind; isDatePart(k) && k != tAMPM {
			return k
		}
	}
	return tLit
}

func (s *section) nextDatePart(i int) tokKind {
	for j := i + 1; j < len(s.toks); j++ {
		if k := s.toks[j].kind; isDatePart(k) && k != tAMPM {
			return k
		}
	}
	return tLit
}

// pick chooses the section for a number; abs tells whether the section
// shows the absolute value (the negative section does: it writes its own
// minus sign or parentheses).
func (c *compiled) pick(f float64) (*section, bool) {
	if c.general || len(c.sections) == 0 {
		return nil, false
	}
	secs := c.sections
	if secs[0].cond != "" || len(secs) > 1 && secs[1].cond != "" {
		for i, s := range secs {
			if s.cond == "" {
				// The section without condition takes the rest.
				return s, i == 1 && f < 0 && secs[0].cond != "" && !(len(secs) > 2)
			}
			if s.matches(f) {
				return s, f < 0 && s.cond != "" && s.condVal <= 0 && (s.cond == "<" || s.cond == "<=")
			}
		}
		// No section matches: Excel shows hashes.
		return &section{toks: []token{{kind: tLit, s: "########"}}}, false
	}
	switch {
	case f > 0 || len(secs) == 1:
		return secs[0], false
	case f < 0:
		return secs[1], true
	default: // zero
		if len(secs) >= 3 {
			return secs[2], false
		}
		return secs[0], false
	}
}

func (s *section) matches(f float64) bool {
	switch s.cond {
	case "<":
		return f < s.condVal
	case "<=":
		return f <= s.condVal
	case ">":
		return f > s.condVal
	case ">=":
		return f >= s.condVal
	case "=":
		return f == s.condVal
	case "<>":
		return f != s.condVal
	}
	return true
}

func (s *section) formatText(str string) Result {
	var b strings.Builder
	var r Result
	for _, t := range s.toks {
		switch t.kind {
		case tAt:
			b.WriteString(str)
		case tLit:
			b.WriteString(t.s)
		case tFill:
			r.Fill, r.FillAt = []rune(t.s)[0], b.Len()
		}
	}
	r.Text, r.Color = b.String(), s.color
	return r
}

func (s *section) formatNumber(f float64, abs bool, date1904 bool) Result {
	if s.date {
		return s.formatDate(f, date1904)
	}
	neg := f < 0
	if abs || neg {
		f = math.Abs(f)
	}
	if s.general && !s.hasDigit() {
		var b strings.Builder
		if neg && !abs {
			b.WriteByte('-')
		}
		for _, t := range s.toks {
			switch t.kind {
			case tGeneral:
				b.WriteString(sheet.FormatGeneral(f))
			case tLit:
				b.WriteString(t.s)
			}
		}
		return Result{Text: b.String()}
	}
	for i := 0; i < s.percent; i++ {
		f *= 100
	}
	for i := 0; i < s.scale; i++ {
		f /= 1000
	}
	var text string
	var r Result
	switch {
	case s.exp:
		text = s.formatExp(f, &r)
	case s.frac:
		text = s.formatFrac(f, &r)
	default:
		text = s.formatFixed(f, &r)
	}
	if neg && !abs && !isZeroText(text) {
		text = "-" + text
		if r.Fill != 0 {
			r.FillAt++
		}
	}
	r.Text = text
	return r
}

// isZeroText tells whether a formatted number has no nonzero digit, so
// that -0.001 in "0.00" shows as 0.00, not -0.00.
func isZeroText(s string) bool {
	for _, c := range s {
		if c >= '1' && c <= '9' {
			return false
		}
	}
	return true
}

// roundDecimal rounds a non-negative number to n decimals, half away from
// zero on its 15-digit decimal representation (as Excel does, so 2.675
// rounds to 2.68), and returns the integer and fraction digits.
func roundDecimal(f float64, n int) (string, string) {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if g, err := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 15, 64), 64); err == nil {
		s = strconv.FormatFloat(g, 'f', -1, 64)
	}
	ip, fp, _ := strings.Cut(s, ".")
	if len(fp) <= n {
		return trimInt(ip), fp + strings.Repeat("0", n-len(fp))
	}
	up := fp[n] >= '5'
	digits := []byte(ip + fp[:n])
	if up {
		i := len(digits) - 1
		for ; i >= 0; i-- {
			if digits[i] == '9' {
				digits[i] = '0'
				continue
			}
			digits[i]++
			break
		}
		if i < 0 {
			digits = append([]byte{'1'}, digits...)
		}
	}
	return trimInt(string(digits[:len(digits)-n])), string(digits[len(digits)-n:])
}

func trimInt(s string) string {
	s = strings.TrimLeft(s, "0")
	return s
}

// numberParts are the placeholders before and after the point.
func (s *section) numberParts() (intToks, decToks []token, rest []token, before []token) {
	start := -1
	for i, t := range s.toks {
		if t.kind == tDigit || t.kind == tPoint {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, nil, nil, s.toks
	}
	before = s.toks[:start]
	end := len(s.toks)
	for i := len(s.toks) - 1; i >= start; i-- {
		if s.toks[i].kind == tDigit || s.toks[i].kind == tPoint {
			end = i + 1
			break
		}
	}
	mid := s.toks[start:end]
	rest = s.toks[end:]
	point := len(mid)
	for i, t := range mid {
		if t.kind == tPoint {
			point = i
			break
		}
	}
	intToks = mid[:point]
	if point < len(mid) {
		decToks = mid[point+1:]
	}
	return
}

func countDigits(toks []token) int {
	n := 0
	for _, t := range toks {
		if t.kind == tDigit {
			n++
		}
	}
	return n
}

// writeLits writes literal tokens and remembers a fill.
func writeLits(b *strings.Builder, toks []token, r *Result) {
	for _, t := range toks {
		switch t.kind {
		case tLit:
			b.WriteString(t.s)
		case tPercent:
			b.WriteByte('%')
		case tFill:
			r.Fill, r.FillAt = []rune(t.s)[0], b.Len()
		case tAt, tGeneral:
		}
	}
}

func (s *section) formatFixed(f float64, r *Result) string {
	intToks, decToks, rest, before := s.numberParts()
	var b strings.Builder
	writeLits(&b, before, r)
	if intToks == nil && decToks == nil && countDigits(s.toks) == 0 {
		// No placeholders at all: just the literals ("Yes";"No").
		writeLits(&b, rest, r)
		return b.String()
	}
	nDec := countDigits(decToks)
	ip, fp := roundDecimal(f, nDec)
	b.WriteString(fillInt(ip, intToks, s.thousand))
	hasPoint := false
	for _, t := range s.toks {
		if t.kind == tPoint {
			hasPoint = true
		}
	}
	if hasPoint {
		b.WriteByte('.')
	}
	b.WriteString(fillDec(fp, decToks))
	writeLits(&b, rest, r)
	return b.String()
}

// fillInt puts the integer digits into the placeholders, right to left;
// the leftmost placeholder takes all digits that are left.
func fillInt(digits string, toks []token, thousand bool) string {
	var out []string // reversed pieces
	k := 0           // digits written, for the thousands separators
	di := len(digits) - 1
	leftmost := -1
	for i, t := range toks {
		if t.kind == tDigit {
			leftmost = i
			break
		}
	}
	put := func(d byte) {
		if thousand && k > 0 && k%3 == 0 {
			out = append(out, ",")
		}
		out = append(out, string(d))
		k++
	}
	for i := len(toks) - 1; i >= 0; i-- {
		t := toks[i]
		switch t.kind {
		case tDigit:
			if di >= 0 {
				put(digits[di])
				di--
				if i == leftmost {
					for ; di >= 0; di-- {
						put(digits[di])
					}
				}
				continue
			}
			switch t.s {
			case "0":
				put('0')
			case "?":
				out = append(out, " ")
			}
		case tLit:
			out = append(out, t.s)
		case tPercent:
			out = append(out, "%")
		}
	}
	if leftmost < 0 {
		for ; di >= 0; di-- {
			put(digits[di])
		}
	}
	var b strings.Builder
	for i := len(out) - 1; i >= 0; i-- {
		b.WriteString(out[i])
	}
	return b.String()
}

// fillDec puts the decimals into the placeholders, left to right; # drops
// trailing zeros and ? turns them into spaces.
func fillDec(digits string, toks []token) string {
	// Which trailing digits are zero.
	last := len(digits) - 1
	for last >= 0 && digits[last] == '0' {
		last--
	}
	var b strings.Builder
	di := 0
	for _, t := range toks {
		switch t.kind {
		case tDigit:
			if di >= len(digits) {
				continue
			}
			d := digits[di]
			trailing := di > last
			di++
			switch {
			case !trailing || t.s == "0":
				b.WriteByte(d)
			case t.s == "?":
				b.WriteByte(' ')
			}
		case tLit:
			b.WriteString(t.s)
		case tPercent:
			b.WriteByte('%')
		}
	}
	return b.String()
}

func (s *section) formatExp(f float64, r *Result) string {
	// Split at the E: mantissa tokens and exponent tokens.
	ei := 0
	for i, t := range s.toks {
		if t.kind == tExp {
			ei = i
			break
		}
	}
	mant := &section{toks: s.toks[:ei], thousand: s.thousand}
	expToks := s.toks[ei+1:]
	intToks, decToks, _, _ := mant.numberParts()
	nInt := max(1, countDigits(intToks))
	nDec := countDigits(decToks)
	exp := 0
	if f != 0 {
		e := int(math.Floor(math.Log10(f)))
		if nInt > 1 && strings.Contains(tokString(intToks), "#") {
			// Engineering notation: the exponent is a multiple of the
			// number of integer placeholders.
			exp = int(math.Floor(float64(e)/float64(nInt))) * nInt
		} else {
			exp = e - (nInt - 1)
		}
	}
	m := f / math.Pow(10, float64(exp))
	ip, _ := roundDecimal(m, nDec)
	if len(ip) > nInt && !(nInt > 1 && strings.Contains(tokString(intToks), "#")) {
		exp++
		m = f / math.Pow(10, float64(exp))
	}
	var b strings.Builder
	b.WriteString(mant.formatFixed(m, r))
	b.WriteString(string(s.toks[ei].s[0:0]))
	b.WriteByte('E')
	sign := s.toks[ei].s
	if exp < 0 {
		b.WriteByte('-')
	} else if sign == "+" {
		b.WriteByte('+')
	}
	expDigits := strconv.Itoa(abs(exp))
	b.WriteString(fillInt(expDigits, expToks, false))
	return b.String()
}

func tokString(toks []token) string {
	var b strings.Builder
	for _, t := range toks {
		if t.kind == tDigit {
			b.WriteString(t.s)
		}
	}
	return b.String()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// formatFrac formats "# ?/?", "# ??/??" and fixed denominators "# ?/8".
func (s *section) formatFrac(f float64, r *Result) string {
	si := 0
	for i, t := range s.toks {
		if t.kind == tSlash {
			si = i
			break
		}
	}
	// Numerator: the digit run just before the slash; whole part: digits
	// before that, separated by a literal.
	numStart := si
	for numStart > 0 && s.toks[numStart-1].kind == tDigit {
		numStart--
	}
	wholeEnd := numStart
	for wholeEnd > 0 && s.toks[wholeEnd-1].kind != tDigit {
		wholeEnd--
	}
	hasWhole := wholeEnd > 0 && countDigits(s.toks[:wholeEnd]) > 0
	denToks := s.toks[si+1:]
	// A fixed denominator is a literal number after the slash.
	fixed := 0
	denEnd := 0
	for denEnd < len(denToks) && denToks[denEnd].kind == tDigit {
		denEnd++
	}
	if denEnd == 0 && len(denToks) > 0 && denToks[0].kind == tLit {
		lit := denToks[0].s
		n := 0
		for n < len(lit) && lit[n] >= '0' && lit[n] <= '9' {
			n++
		}
		if n > 0 {
			fixed, _ = strconv.Atoi(lit[:n])
			denToks = append([]token{{kind: tLit, s: lit[n:]}}, denToks[1:]...)
			denEnd = 0
		}
	}
	whole := 0.0
	frac := f
	if hasWhole {
		whole = math.Floor(f)
		frac = f - whole
	}
	var num, den int
	if fixed > 0 {
		den = fixed
		num = int(math.Round(frac * float64(den)))
	} else {
		maxDen := int(math.Pow(10, float64(max(1, countDigits(denToks[:denEnd]))))) - 1
		num, den = bestFraction(frac, maxDen)
	}
	if hasWhole && num == den && den > 0 {
		whole++
		num = 0
	}
	var b strings.Builder
	writeLits(&b, s.toks[:firstDigitIndex(s.toks)], r)
	if hasWhole {
		wt := s.toks[firstDigitIndex(s.toks):wholeEnd]
		ws := ""
		if whole > 0 {
			ws = strconv.FormatFloat(whole, 'f', 0, 64)
		}
		wholeText := fillInt(ws, wt, s.thousand)
		if num == 0 {
			// 3 with "# ?/?" is "3    ": the fraction becomes spaces.
			b.WriteString(wholeText)
			if whole == 0 {
				b.WriteString(strings.Repeat(" ", 0))
				b.Reset()
				writeLits(&b, s.toks[:firstDigitIndex(s.toks)], r)
				b.WriteString("0")
			}
			width := len(numText(0, s.toks[numStart:si])) + 1 + max(1, denEnd)
			if fixed > 0 {
				width = len(numText(0, s.toks[numStart:si])) + 1 + len(strconv.Itoa(fixed))
			}
			b.WriteString(strings.Repeat(" ", width+len(litBetween(s.toks[wholeEnd:numStart]))))
			writeLits(&b, denToks[denEnd:], r)
			return b.String()
		}
		b.WriteString(wholeText)
		writeLits(&b, s.toks[wholeEnd:numStart], r)
	}
	b.WriteString(fillInt(strconv.Itoa(num), s.toks[numStart:si], false))
	b.WriteByte('/')
	if fixed > 0 {
		b.WriteString(strconv.Itoa(fixed))
	} else {
		ds := strconv.Itoa(den)
		// Denominator placeholders pad on the right.
		pad := denEnd - len(ds)
		b.WriteString(ds)
		for i := 0; i < pad; i++ {
			if denToks[len(ds)+i].s == "?" {
				b.WriteByte(' ')
			} else if denToks[len(ds)+i].s == "0" {
				b.WriteByte('0')
			}
		}
	}
	writeLits(&b, denToks[denEnd:], r)
	return b.String()
}

func litBetween(toks []token) string {
	var b strings.Builder
	for _, t := range toks {
		if t.kind == tLit {
			b.WriteString(t.s)
		}
	}
	return b.String()
}

func numText(n int, toks []token) string { return fillInt(strconv.Itoa(n), toks, false) }

func firstDigitIndex(toks []token) int {
	for i, t := range toks {
		if t.kind == tDigit {
			return i
		}
	}
	return len(toks)
}

// bestFraction finds the closest fraction with a denominator up to maxDen.
func bestFraction(x float64, maxDen int) (int, int) {
	if x == 0 {
		return 0, 1
	}
	bestN, bestD, bestErr := 0, 1, math.Abs(x)
	for d := 1; d <= maxDen; d++ {
		n := int(math.Round(x * float64(d)))
		if e := math.Abs(x - float64(n)/float64(d)); e < bestErr-1e-12 {
			bestN, bestD, bestErr = n, d, e
			if e == 0 {
				break
			}
		}
	}
	return bestN, bestD
}

var (
	monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	dayNames   = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
)

func (s *section) formatDate(f float64, date1904 bool) Result {
	if f < 0 {
		return Result{Text: strings.Repeat("#", 11)}
	}
	// Seconds are rounded to the shown precision first, so 59.6 seconds
	// with "ss" carries into the next minute.
	subsec := 0
	for _, t := range s.toks {
		if t.kind == tSubSec {
			subsec = t.n
		}
	}
	unit := 86400 * math.Pow(10, float64(subsec))
	f = math.Round(f*unit) / unit
	p, ok := Split(f, date1904)
	if !ok {
		return Result{Text: strings.Repeat("#", 11)}
	}
	var b strings.Builder
	var r Result
	pad := func(n, width int) {
		str := strconv.Itoa(n)
		for i := len(str); i < width; i++ {
			b.WriteByte('0')
		}
		b.WriteString(str)
	}
	hour := p.Hour
	if s.ampm {
		hour %= 12
		if hour == 0 {
			hour = 12
		}
	}
	for _, t := range s.toks {
		switch t.kind {
		case tLit:
			b.WriteString(t.s)
		case tFill:
			r.Fill, r.FillAt = []rune(t.s)[0], b.Len()
		case tYear:
			if t.n <= 2 {
				pad(p.Year%100, 2)
			} else {
				pad(p.Year, 4)
			}
		case tMonth:
			switch {
			case t.n == 1:
				b.WriteString(strconv.Itoa(p.Month))
			case t.n == 2:
				pad(p.Month, 2)
			case t.n == 3:
				b.WriteString(monthNames[p.Month-1][:3])
			case t.n == 5:
				b.WriteString(monthNames[p.Month-1][:1])
			default:
				b.WriteString(monthNames[p.Month-1])
			}
		case tDay:
			switch {
			case t.n == 1:
				b.WriteString(strconv.Itoa(p.Day))
			case t.n == 2:
				pad(p.Day, 2)
			case t.n == 3:
				b.WriteString(dayNames[p.Weekday][:3])
			default:
				b.WriteString(dayNames[p.Weekday])
			}
		case tHour:
			pad(hour, min(t.n, 2))
		case tMinute:
			pad(p.Minute, min(t.n, 2))
		case tSecond:
			pad(p.Second, min(t.n, 2))
		case tSubSec:
			frac := strconv.FormatFloat(p.Frac, 'f', t.n, 64)
			b.WriteString(frac[1:]) // ".5"
		case tAMPM:
			am := p.Hour < 12
			switch strings.ToLower(t.s) {
			case "am/pm":
				if am {
					b.WriteString("AM")
				} else {
					b.WriteString("PM")
				}
			default: // a/p keeps the case of the code
				c := t.s[0]
				if !am {
					c = t.s[2]
				}
				b.WriteByte(c)
			}
		case tElapsedH:
			pad(int(math.Floor(f*24+1e-9)), t.n)
		case tElapsedM:
			pad(int(math.Floor(f*1440+1e-9)), t.n)
		case tElapsedS:
			pad(int(math.Floor(f*86400+1e-6)), t.n)
		case tDigit:
			b.WriteString(t.s)
		case tPercent:
			b.WriteByte('%')
		}
	}
	r.Text = b.String()
	return r
}

// ---- what a format is ----

// IsDate tells whether a format shows dates or times.
func IsDate(format string) bool {
	c := compile(format)
	return len(c.sections) > 0 && c.sections[0].date
}

// HasDate tells whether a format shows a calendar date (not only a time).
func HasDate(format string) bool {
	c := compile(format)
	if len(c.sections) == 0 {
		return false
	}
	for _, t := range c.sections[0].toks {
		if t.kind == tYear || t.kind == tMonth || t.kind == tDay {
			return true
		}
	}
	return false
}

// IsText tells whether a format is the text format "@": what is typed
// stays text.
func IsText(format string) bool {
	c := compile(format)
	return c.text != nil && len(c.sections) == 0
}

// IsPercent tells whether a format shows percentages.
func IsPercent(format string) bool {
	c := compile(format)
	return len(c.sections) > 0 && c.sections[0].percent > 0
}

// Decimals is the number of decimals a number format shows, -1 for
// General.
func Decimals(format string) int {
	c := compile(format)
	if len(c.sections) == 0 {
		return -1
	}
	_, dec, _, _ := c.sections[0].numberParts()
	n := 0
	for _, t := range dec {
		if t.kind == tExp {
			break
		}
		if t.kind == tDigit {
			n++
		}
	}
	return n
}
