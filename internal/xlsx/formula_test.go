package xlsx

import "testing"

func TestShiftFormula(t *testing.T) {
	tests := []struct {
		f      string
		dr, dc int
		want   string
	}{
		{"A1", 0, 0, "A1"},
		{"A1", 1, 0, "A2"},
		{"A1", 0, 1, "B1"},
		{"A1", 5, 3, "D6"},
		{"B2", -1, -1, "A1"},
		{"A1", -1, 0, "#REF!"},
		{"A1", 0, -1, "#REF!"},
		{"$A$1", 5, 5, "$A$1"},
		{"$A1", 2, 2, "$A3"},
		{"A$1", 2, 2, "C$1"},
		{"a1", 1, 1, "B2"},
		{"Z1", 0, 1, "AA1"},
		{"AZ1", 0, 1, "BA1"},
		{"XFD1", 0, 1, "#REF!"},
		{"XFC1", 0, 1, "XFD1"},
		{"A1048576", 1, 0, "#REF!"},
		{"A1048575", 1, 0, "A1048576"},
		{"A1+B1", 1, 0, "A2+B2"},
		{"SUM(A1:A3)", 1, 0, "SUM(A2:A4)"},
		{"SUM(A1:A3)", 0, 2, "SUM(C1:C3)"},
		{"SUM($A$1:A3)", 2, 0, "SUM($A$1:A5)"},
		{"SUM(A:A)", 3, 1, "SUM(B:B)"},
		{"SUM($A:$A)", 3, 1, "SUM($A:$A)"},
		{"SUM(A:C)", 0, 2, "SUM(C:E)"},
		{"SUM(1:1)", 2, 5, "SUM(3:3)"},
		{"SUM($1:$1)", 2, 5, "SUM($1:$1)"},
		{"SUM(2:4)", -1, 0, "SUM(1:3)"},
		{"SUM(A1:A3)", -1, 0, "SUM(#REF!)"},
		{"Sheet1!A1", 1, 1, "Sheet1!B2"},
		{"Sheet1!$A$1", 1, 1, "Sheet1!$A$1"},
		{"'My Sheet'!A1", 1, 0, "'My Sheet'!A2"},
		{"'It''s'!B2*2", 1, 0, "'It''s'!B3*2"},
		{"SUM(Sheet2!A1:B2)", 1, 1, "SUM(Sheet2!B2:C3)"},
		{"AB1!A1", 1, 0, "AB1!A2"},
		{`"A1"&A1`, 1, 0, `"A1"&A2`},
		{`"say ""A1"""&B1`, 1, 0, `"say ""A1"""&B2`},
		{"LOG10(A1)", 1, 0, "LOG10(A2)"},
		{"LOG10", 1, 0, "LOG11"},
		{"ATAN2(A1,B1)", 0, 1, "ATAN2(B1,C1)"},
		{"DAYS360(A1,B1)", 1, 0, "DAYS360(A2,B2)"},
		{"1E5+A1", 1, 0, "1E5+A2"},
		{"1.5E+10*A1", 1, 0, "1.5E+10*A2"},
		{"A1*1.5", 1, 0, "A2*1.5"},
		{"TRUE", 1, 0, "TRUE"},
		{"MyName+A1", 1, 0, "MyName+A2"},
		{"Table1[Col1]+A1", 1, 0, "Table1[Col1]+A2"},
		{"Table1[[#This Row],[A1]]", 1, 0, "Table1[[#This Row],[A1]]"},
		{"[1]Sheet1!A1", 1, 0, "[1]Sheet1!A2"},
		{"#REF!+A1", 1, 0, "#REF!+A2"},
		{"IF(A1>0,#N/A,B1)", 1, 0, "IF(A2>0,#N/A,B2)"},
		{"A1 B1", 1, 0, "A2 B2"},
		{"(A1)", 0, 1, "(B1)"},
		{"-A1%", 1, 0, "-A2%"},
		{"A1:B2 B1:C3", 1, 1, "B2:C3 C2:D4"},
		{"R1C1", 1, 1, "R1C1"},
		{"_xlfn.CONCAT(A1,B1)", 1, 0, "_xlfn.CONCAT(A2,B2)"},
		{"STDEV.S(A1:A9)", 1, 0, "STDEV.S(A2:A10)"},
		{"A1.B2", 1, 0, "A1.B2"},
		{"$A$1+$B2+C$3+D4", 10, 10, "$A$1+$B12+M$3+N14"},
		{"OFFSET(A1,1,1)", 1, 0, "OFFSET(A2,1,1)"},
		{"ABCD1", 1, 0, "ABCD1"},
		{"A0", 1, 0, "A0"},
		{"SUM(A1:B)", 1, 0, "SUM(A2:B)"},
		{"", 1, 1, ""},
		{`"unterminated A1`, 1, 0, `"unterminated A1`},
		{"Ünï+A1", 1, 0, "Ünï+A2"},
	}
	for _, tt := range tests {
		t.Run(tt.f, func(t *testing.T) {
			if got := ShiftFormula(tt.f, tt.dr, tt.dc); got != tt.want {
				t.Errorf("ShiftFormula(%q, %d, %d) = %q, want %q", tt.f, tt.dr, tt.dc, got, tt.want)
			}
		})
	}
}

func TestPrefixes(t *testing.T) {
	tests := []struct{ file, model string }{
		{"_xlfn.CONCAT(A1,B1)", "CONCAT(A1,B1)"},
		{"_xlfn.XLOOKUP(A1,B:B,C:C)", "XLOOKUP(A1,B:B,C:C)"},
		{"_xlfn._xlws.FILTER(A1:A9,B1:B9>0)", "FILTER(A1:A9,B1:B9>0)"},
		{"_xlfn._xlws.SORT(A1:A9)", "SORT(A1:A9)"},
		{"_xlfn.STDEV.S(A1:A9)", "STDEV.S(A1:A9)"},
		{"SUM(A1:A9)", "SUM(A1:A9)"},
		{"_xlfn.IFS(A1>0,1,TRUE,2)", "IFS(A1>0,1,TRUE,2)"},
		{"_xlfn.TEXTJOIN(\",\",TRUE,A1:A3)", "TEXTJOIN(\",\",TRUE,A1:A3)"},
		{"_xlfn.IFNA(_xlfn.XMATCH(1,A:A),0)", "IFNA(XMATCH(1,A:A),0)"},
		{"_xlfn.LET(x,1,x+1)", "LET(x,1,x+1)"},
		{"_xlfn.SEQUENCE(3)", "SEQUENCE(3)"},
		{"_xlfn.MAXIFS(A:A,B:B,\">0\")", "MAXIFS(A:A,B:B,\">0\")"},
		{"_xlfn.SWITCH(A1,1,\"a\",\"b\")", "SWITCH(A1,1,\"a\",\"b\")"},
		{"_xlfn.UNIQUE(A1:A9)", "UNIQUE(A1:A9)"},
		{"_xlfn._xlws.SORTBY(A1:A9,B1:B9)", "SORTBY(A1:A9,B1:B9)"},
	}
	for _, tt := range tests {
		t.Run("strip "+tt.file, func(t *testing.T) {
			if got := stripPrefixes(tt.file); got != tt.model {
				t.Errorf("stripPrefixes(%q) = %q, want %q", tt.file, got, tt.model)
			}
		})
		t.Run("add "+tt.model, func(t *testing.T) {
			if got := addPrefixes(tt.model); got != tt.file {
				t.Errorf("addPrefixes(%q) = %q, want %q", tt.model, got, tt.file)
			}
		})
	}
	// Text in strings is left alone both ways.
	for _, f := range []string{`"_xlfn.CONCAT(" & A1`, `"CONCAT(1)"`, `'_xlfn.x'!A1`} {
		t.Run("literal "+f, func(t *testing.T) {
			if got := stripPrefixes(f); got != f {
				t.Errorf("stripPrefixes(%q) = %q", f, got)
			}
			if got := addPrefixes(stripPrefixes(f)); got != f {
				t.Errorf("addPrefixes(%q) = %q", f, got)
			}
		})
	}
	// Names that look like new functions but are not called.
	for _, f := range []string{"CONCAT", "CONCAT+1", "MyCONCAT(1)", "Table[CONCAT(x)]"} {
		t.Run("not a call "+f, func(t *testing.T) {
			if got := addPrefixes(f); got != f {
				t.Errorf("addPrefixes(%q) = %q", f, got)
			}
		})
	}
}
