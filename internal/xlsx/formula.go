package xlsx

import (
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// ShiftFormula moves the relative references of a formula by dr rows and
// dc columns, as a copy of the formula from one cell to another does; it
// is how the cells of a shared formula get their own formula from the
// master cell. It handles A1, $A$1, A$1 and $A1, ranges (A1:B2), whole
// columns (A:B, $A:$A) and rows (1:3), and sheet qualified references
// (Sheet1!A1, 'My sheet'!A1). It leaves alone text in string literals,
// quoted sheet names, structured references in brackets, function names
// (LOG10( is a function, LOG10 alone a cell), defined names and numbers.
// A reference moved off the sheet becomes #REF!.
func ShiftFormula(f string, dr, dc int) string {
	if dr == 0 && dc == 0 {
		return f
	}
	var b strings.Builder
	b.Grow(len(f) + 8)
	i := 0
	for i < len(f) {
		c := f[i]
		switch {
		case c == '"':
			j := skipQuoted(f, i, '"')
			b.WriteString(f[i:j])
			i = j
		case c == '\'':
			j := skipQuoted(f, i, '\'')
			b.WriteString(f[i:j])
			i = j
		case c == '[':
			j := skipBrackets(f, i)
			b.WriteString(f[i:j])
			i = j
		case c == '#':
			// Error literals such as #REF! and #N/A.
			j := i + 1
			for j < len(f) && (isWordChar(f[j]) || f[j] == '/' || f[j] == '!' || f[j] == '?') {
				j++
			}
			b.WriteString(f[i:j])
			i = j
		case isWordChar(c) || c == '$':
			j := i
			for j < len(f) && (isWordChar(f[j]) || f[j] == '$') {
				j++
			}
			// A word directly after a word character, a dot or a digit
			// that is part of a number is never a reference start; the
			// scanner only gets here at the start of a word.
			if out, n, ok := shiftRefAt(f, i, dr, dc); ok {
				b.WriteString(out)
				i = n
				continue
			}
			b.WriteString(f[i:j])
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// isWordChar tells whether c can be part of a name, a reference or a
// number.
func isWordChar(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '\\' || c >= 0x80
}

// skipQuoted returns the index after a quoted string starting at i, with
// doubled quotes inside.
func skipQuoted(f string, i int, q byte) int {
	j := i + 1
	for j < len(f) {
		if f[j] == q {
			if j+1 < len(f) && f[j+1] == q {
				j += 2
				continue
			}
			return j + 1
		}
		j++
	}
	return len(f)
}

// skipBrackets returns the index after nested brackets starting at i.
func skipBrackets(f string, i int) int {
	depth := 0
	for j := i; j < len(f); j++ {
		switch f[j] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return j + 1
			}
		case '\'':
			// An escaped bracket inside a structured reference.
			j++
		}
	}
	return len(f)
}

// refPart is one end of a reference: a column, a row or both.
type refPart struct {
	col, row       int // -1 when absent
	absCol, absRow bool
}

// parseRefPart reads a cell ($A$1), column ($A) or row ($1) reference at
// i; it returns the index after it.
func parseRefPart(f string, i int) (refPart, int, bool) {
	p := refPart{col: -1, row: -1}
	j := i
	if j < len(f) && f[j] == '$' {
		p.absCol = true
		j++
	}
	k := j
	for k < len(f) && (f[k]|0x20 >= 'a' && f[k]|0x20 <= 'z') {
		k++
	}
	if k > j {
		if k-j > 3 {
			return p, i, false
		}
		p.col = sheet.ColIndex(f[j:k])
		if p.col < 0 {
			return p, i, false
		}
		j = k
		if j < len(f) && f[j] == '$' {
			p.absRow = true
			j++
		}
	} else if p.absCol {
		// "$1": an absolute row.
		p.absRow, p.absCol = true, false
	}
	k = j
	for k < len(f) && f[k] >= '0' && f[k] <= '9' {
		k++
	}
	if k > j {
		n, err := strconv.Atoi(f[j:k])
		if err != nil || n < 1 || n > sheet.MaxRows {
			return p, i, false
		}
		p.row = n - 1
		j = k
	} else if p.absRow && p.col >= 0 {
		return p, i, false // "A$" without a row
	}
	if p.col < 0 && p.row < 0 {
		return p, i, false
	}
	// The reference must end the word.
	if j < len(f) && (isWordChar(f[j]) || f[j] == '$' || f[j] == '(') {
		return p, i, false
	}
	return p, j, true
}

// shift moves a reference part; ok is false when it falls off the sheet.
func (p refPart) shift(dr, dc int) (refPart, bool) {
	if p.col >= 0 && !p.absCol {
		p.col += dc
		if p.col < 0 || p.col >= sheet.MaxCols {
			return p, false
		}
	}
	if p.row >= 0 && !p.absRow {
		p.row += dr
		if p.row < 0 || p.row >= sheet.MaxRows {
			return p, false
		}
	}
	return p, true
}

func (p refPart) String() string {
	var b strings.Builder
	if p.col >= 0 {
		if p.absCol {
			b.WriteByte('$')
		}
		b.WriteString(sheet.ColName(p.col))
	}
	if p.row >= 0 {
		if p.absRow {
			b.WriteByte('$')
		}
		b.WriteString(strconv.Itoa(p.row + 1))
	}
	return b.String()
}

// shiftRefAt tries to read a reference or range at i and returns it
// shifted and the index after it. A lone column or row is only a
// reference as part of a range (A:B, 1:3); a word followed by "!" is a
// sheet name and is skipped together with the reference after it.
func shiftRefAt(f string, i, dr, dc int) (string, int, bool) {
	// A sheet name: Sheet1!A1.
	j := i
	for j < len(f) && (isWordChar(f[j]) || f[j] == '$') {
		j++
	}
	if j < len(f) && f[j] == '!' {
		if out, n, ok := shiftRefAt(f, j+1, dr, dc); ok {
			return f[i:j+1] + out, n, true
		}
		return f[i : j+1], j + 1, true
	}
	a, n, ok := parseRefPart(f, i)
	if !ok {
		return "", i, false
	}
	// A word that starts with a digit is a number unless it is a row
	// range; a reference after a dot or digit is part of something else.
	if i > 0 && (isWordChar(f[i-1]) || f[i-1] == '$') {
		return "", i, false
	}
	if n < len(f) && f[n] == ':' {
		if b, m, ok := parseRefPart(f, n+1); ok && (a.col >= 0) == (b.col >= 0) && (a.row >= 0) == (b.row >= 0) {
			sa, okA := a.shift(dr, dc)
			sb, okB := b.shift(dr, dc)
			if !okA || !okB {
				return "#REF!", m, true
			}
			return sa.String() + ":" + sb.String(), m, true
		}
	}
	if a.col < 0 || a.row < 0 {
		return "", i, false
	}
	s, ok := a.shift(dr, dc)
	if !ok {
		return "#REF!", n, true
	}
	return s.String(), n, true
}

// futureFunctions are the functions newer than Excel 2007, which files
// store with an "_xlfn." prefix (and a few with "_xlfn._xlws."). Read
// removes the prefixes; Write puts them back for these names.
var futureFunctions = map[string]string{}

func init() {
	for _, name := range strings.Fields(`ACOT ACOTH AGGREGATE ARABIC ARRAYTOTEXT BASE BETA.DIST BETA.INV BINOM.DIST
		BINOM.DIST.RANGE BINOM.INV BITAND BITLSHIFT BITOR BITRSHIFT BITXOR BYCOL BYROW CEILING.MATH
		CEILING.PRECISE CHISQ.DIST CHISQ.DIST.RT CHISQ.INV CHISQ.INV.RT CHISQ.TEST CHOOSECOLS CHOOSEROWS
		COMBINA CONCAT CONFIDENCE.NORM CONFIDENCE.T COT COTH COVARIANCE.P COVARIANCE.S CSC CSCH DAYS
		DECIMAL DROP ERF.PRECISE ERFC.PRECISE EXPAND EXPON.DIST F.DIST F.DIST.RT F.INV F.INV.RT F.TEST
		FIELDVALUE FILTERXML FLOOR.MATH FLOOR.PRECISE FORECAST.ETS FORECAST.ETS.CONFINT
		FORECAST.ETS.SEASONALITY FORECAST.ETS.STAT FORECAST.LINEAR FORMULATEXT GAMMA GAMMA.DIST
		GAMMA.INV GAMMALN.PRECISE GAUSS HSTACK HYPGEOM.DIST IFNA IFS IMCOSH IMCOT IMCSC IMCSCH IMSEC
		IMSECH IMSINH IMTAN ISFORMULA ISOMITTED ISOWEEKNUM LAMBDA LET LOGNORM.DIST LOGNORM.INV MAKEARRAY
		MAP MAXIFS MINIFS MODE.MULT MODE.SNGL MUNIT NEGBINOM.DIST NETWORKDAYS.INTL NORM.DIST NORM.INV
		NORM.S.DIST NORM.S.INV NUMBERVALUE PDURATION PERCENTILE.EXC PERCENTILE.INC PERCENTRANK.EXC
		PERCENTRANK.INC PERMUTATIONA PHI POISSON.DIST QUARTILE.EXC QUARTILE.INC RANDARRAY RANK.AVG
		RANK.EQ REDUCE RRI SCAN SEC SECH SEQUENCE SHEET SHEETS SKEW.P STDEV.P STDEV.S SWITCH T.DIST
		T.DIST.2T T.DIST.RT T.INV T.INV.2T T.TEST TAKE TEXTAFTER TEXTBEFORE TEXTJOIN TEXTSPLIT TOCOL
		TOROW UNICHAR UNICODE UNIQUE VALUETOTEXT VAR.P VAR.S VSTACK WEBSERVICE WEIBULL.DIST
		WORKDAY.INTL WRAPCOLS WRAPROWS XLOOKUP XMATCH XOR Z.TEST ENCODEURL IMAGE`) {
		futureFunctions[name] = "_xlfn."
	}
	for _, name := range []string{"FILTER", "SORT", "SORTBY"} {
		futureFunctions[name] = "_xlfn._xlws."
	}
}

// stripPrefixes removes the "_xlfn." and "_xlws." prefixes of
// function names, outside string literals.
func stripPrefixes(f string) string {
	if !strings.Contains(f, "_xl") {
		return f
	}
	var b strings.Builder
	for i := 0; i < len(f); {
		switch c := f[i]; {
		case c == '"' || c == '\'':
			j := skipQuoted(f, i, c)
			b.WriteString(f[i:j])
			i = j
		case strings.HasPrefix(f[i:], "_xlfn.") && (i == 0 || !isWordChar(f[i-1])):
			i += len("_xlfn.")
		case strings.HasPrefix(f[i:], "_xlws.") && (i == 0 || !isWordChar(f[i-1]) || strings.HasSuffix(f[:i], "_xlfn.")):
			i += len("_xlws.")
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// addPrefixes puts the "_xlfn." prefixes on the functions newer than
// Excel 2007, which Excel needs to recognise them in a file.
func addPrefixes(f string) string {
	var b strings.Builder
	for i := 0; i < len(f); {
		c := f[i]
		switch {
		case c == '"' || c == '\'':
			j := skipQuoted(f, i, c)
			b.WriteString(f[i:j])
			i = j
		case c == '[':
			j := skipBrackets(f, i)
			b.WriteString(f[i:j])
			i = j
		case isWordChar(c):
			j := i
			for j < len(f) && isWordChar(f[j]) {
				j++
			}
			word := f[i:j]
			if j < len(f) && f[j] == '(' {
				if p, ok := futureFunctions[strings.ToUpper(word)]; ok {
					b.WriteString(p)
				}
			}
			b.WriteString(word)
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}
