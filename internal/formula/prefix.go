package formula

import "strings"

// futureFuncs are the functions newer than Excel 2007. In .xlsx files
// they are written with the prefix "_xlfn." (and some with "_xlfn._xlws."),
// or Excel shows #NAME?.
var futureFuncs = map[string]string{}

func init() {
	for _, name := range strings.Fields(`
		ACOT ACOTH AGGREGATE ANCHORARRAY ARABIC ARRAYTOTEXT BASE BETA.DIST BETA.INV BINOM.DIST BINOM.DIST.RANGE
		BINOM.INV BITAND BITLSHIFT BITOR BITRSHIFT BITXOR BYCOL BYROW CEILING.MATH CEILING.PRECISE CHISQ.DIST
		CHISQ.DIST.RT CHISQ.INV CHISQ.INV.RT CHISQ.TEST CHOOSECOLS CHOOSEROWS COMBINA CONCAT CONFIDENCE.NORM
		CONFIDENCE.T COT COTH COVARIANCE.P COVARIANCE.S CSC CSCH DAYS DECIMAL DETECTLANGUAGE DROP ENCODEURL ERF.PRECISE
		ERFC.PRECISE EXPAND EXPON.DIST F.DIST F.DIST.RT F.INV F.INV.RT F.TEST FIELDVALUE FILTERXML FLOOR.MATH
		FLOOR.PRECISE FORECAST.ETS FORECAST.ETS.CONFINT FORECAST.ETS.SEASONALITY FORECAST.ETS.STAT FORECAST.LINEAR
		FORMULATEXT GAMMA GAMMA.DIST GAMMA.INV GAMMALN.PRECISE GAUSS GROUPBY HSTACK HYPGEOM.DIST IFNA IFS IMAGE IMCOSH
		IMCOT IMCSC IMCSCH IMPORTCSV IMPORTTEXT IMSEC IMSECH IMSINH IMTAN ISFORMULA ISOMITTED ISOWEEKNUM LAMBDA LET
		LOGNORM.DIST LOGNORM.INV MAKEARRAY MAP MAXIFS MINIFS MODE.MULT MODE.SNGL MUNIT NEGBINOM.DIST NORM.DIST NORM.INV
		NORM.S.DIST NORM.S.INV NUMBERVALUE PDURATION PERCENTILE.EXC PERCENTILE.INC PERCENTOF PERCENTRANK.EXC
		PERCENTRANK.INC PERMUTATIONA PHI PIVOTBY POISSON.DIST QUARTILE.EXC QUARTILE.INC QUERYSTRING RANDARRAY RANK.AVG
		RANK.EQ REDUCE REGEXEXTRACT REGEXREPLACE REGEXTEST RRI SCAN SEC SECH SEQUENCE SHEET SHEETS SINGLE SKEW.P SORTBY
		STDEV.P STDEV.S STOCKHISTORY SWITCH T.DIST T.DIST.2T T.DIST.RT T.INV T.INV.2T T.TEST TAKE TEXTAFTER TEXTBEFORE
		TEXTJOIN TEXTSPLIT TOCOL TOROW TRANSLATE TRIMRANGE UNICHAR UNICODE UNIQUE VALUETOTEXT VAR.P VAR.S VSTACK
		WEBSERVICE WEIBULL.DIST WRAPCOLS WRAPROWS XLOOKUP XMATCH XOR Z.TEST`) {
		futureFuncs[name] = "_xlfn."
	}
	futureFuncs["SORT"] = "_xlfn._xlws."
	futureFuncs["FILTER"] = "_xlfn._xlws."
}

// FuturePrefix is the prefix of a function in files, or "".
func FuturePrefix(name string) string { return futureFuncs[strings.ToUpper(name)] }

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
