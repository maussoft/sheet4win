package formula

import "strings"

// futureFuncs are the functions newer than Excel 2007. In .xlsx files
// they are written with the prefix "_xlfn." (and some with "_xlfn._xlws."),
// or Excel shows #NAME?.
var futureFuncs = map[string]string{}

func init() {
	for _, name := range strings.Fields(`
		ACOT ACOTH AGGREGATE ARABIC BASE BETA.DIST BETA.INV BINOM.DIST BINOM.DIST.RANGE BINOM.INV BITAND BITLSHIFT BITOR
		BITRSHIFT BITXOR CEILING.MATH CEILING.PRECISE CHISQ.DIST CHISQ.DIST.RT CHISQ.INV CHISQ.INV.RT CHISQ.TEST
		COMBINA CONCAT CONFIDENCE.NORM CONFIDENCE.T COT COTH COVARIANCE.P COVARIANCE.S CSC CSCH DAYS DECIMAL
		ERF.PRECISE ERFC.PRECISE EXPON.DIST F.DIST F.DIST.RT F.INV F.INV.RT F.TEST FLOOR.MATH FLOOR.PRECISE
		FORECAST.ETS FORECAST.LINEAR FORMULATEXT GAMMA GAMMA.DIST GAMMA.INV GAMMALN.PRECISE GAUSS HYPGEOM.DIST IFNA IFS
		IMCOSH IMCOT IMCSC ISFORMULA ISOWEEKNUM LOGNORM.DIST LOGNORM.INV MAXIFS MINIFS MODE.MULT MODE.SNGL MUNIT
		NEGBINOM.DIST NETWORKDAYS.INTL NORM.DIST NORM.INV NORM.S.DIST NORM.S.INV NUMBERVALUE PDURATION
		PERCENTILE.EXC PERCENTILE.INC PERCENTRANK.EXC PERCENTRANK.INC PERMUTATIONA PHI POISSON.DIST QUARTILE.EXC
		QUARTILE.INC RANK.AVG RANK.EQ RRI SEC SECH SHEET SHEETS SKEW.P STDEV.P STDEV.S SWITCH T.DIST T.DIST.2T
		T.DIST.RT T.INV T.INV.2T T.TEST TEXTJOIN UNICHAR UNICODE VAR.P VAR.S WEIBULL.DIST WORKDAY.INTL XOR Z.TEST
		XLOOKUP XMATCH SEQUENCE SORTBY UNIQUE RANDARRAY TEXTBEFORE TEXTAFTER TEXTSPLIT LET LAMBDA VSTACK HSTACK
		TOCOL TOROW TAKE DROP CHOOSECOLS CHOOSEROWS EXPAND WRAPCOLS WRAPROWS ISOMITTED`) {
		futureFuncs[name] = "_xlfn."
	}
	futureFuncs["SORT"] = "_xlfn._xlws."
	futureFuncs["FILTER"] = "_xlfn._xlws."
}

// FilePrefixes adds the "_xlfn." prefixes that .xlsx files need to the
// function names of a formula.
func FilePrefixes(src string) string {
	return renameFuncs(src, func(name string) string {
		up := strings.ToUpper(name)
		if strings.HasPrefix(up, "_XL") {
			return name
		}
		if p, ok := futureFuncs[up]; ok {
			return p + up
		}
		return name
	})
}

// StripPrefixes removes the "_xlfn.", "_xlws." and "_xlpm." prefixes of
// function names, as read from .xlsx files.
func StripPrefixes(src string) string {
	if !strings.Contains(strings.ToLower(src), "_xl") {
		return src
	}
	return renameFuncs(src, func(name string) string {
		for {
			up := strings.ToUpper(name)
			switch {
			case strings.HasPrefix(up, "_XLFN."), strings.HasPrefix(up, "_XLWS."), strings.HasPrefix(up, "_XLPM."):
				name = name[6:]
				continue
			}
			return name
		}
	})
}

// renameFuncs rewrites the names of the functions called in a formula.
func renameFuncs(src string, f func(string) string) string {
	toks, err := Lex(src)
	if err != nil {
		return src
	}
	var b strings.Builder
	last := 0
	for i, t := range toks {
		if t.Type != tkName {
			continue
		}
		next := i + 1
		for next < len(toks) && toks[next].Type == tkSpace {
			next++
		}
		if next >= len(toks) || toks[next].Type != tkLParen {
			continue
		}
		b.WriteString(src[last:t.Pos])
		b.WriteString(f(t.Text))
		last = t.End
	}
	b.WriteString(src[last:])
	return b.String()
}
