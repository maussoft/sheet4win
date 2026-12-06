// Package sheet is the spreadsheet model of sheet4win: workbooks, sheets,
// cells, values and styles. It has no user interface and no file formats;
// those are in the other packages and work on any platform.
package sheet

import (
	"math"
	"strconv"
	"strings"
)

// Kind is the type of a value.
type Kind uint8

const (
	Empty Kind = iota
	Number
	Text
	Bool
	Error
)

// Value is the content of a cell, or the result of a formula. Dates and
// times are numbers (serial days since 1899-12-30), formatted by the cell's
// number format, as in Excel and Numbers.
type Value struct {
	Kind Kind
	Num  float64 // Number; Bool is 1 or 0
	Str  string  // Text, or the error code of an Error such as "#DIV/0!"
}

// The error values of Excel.
const (
	ErrNull  = "#NULL!"
	ErrDiv0  = "#DIV/0!"
	ErrValue = "#VALUE!"
	ErrRef   = "#REF!"
	ErrName  = "#NAME?"
	ErrNum   = "#NUM!"
	ErrNA    = "#N/A"
	ErrCalc  = "#CALC!"
	ErrSpill = "#SPILL!"
)

// ErrorCodes lists the error values that can be typed or read from files.
var ErrorCodes = []string{ErrNull, ErrDiv0, ErrValue, ErrRef, ErrName, ErrNum, ErrNA, ErrCalc, ErrSpill, "#GETTING_DATA"}

func Num(f float64) Value   { return Value{Kind: Number, Num: f} }
func Str(s string) Value    { return Value{Kind: Text, Str: s} }
func Err(code string) Value { return Value{Kind: Error, Str: code} }

func Boolean(b bool) Value {
	if b {
		return Value{Kind: Bool, Num: 1}
	}
	return Value{Kind: Bool}
}

// IsError tells whether v is an error value.
func (v Value) IsError() bool { return v.Kind == Error }

// IsEmpty tells whether v is empty.
func (v Value) IsEmpty() bool { return v.Kind == Empty }

// True is the value of a Bool.
func (v Value) True() bool { return v.Num != 0 }

// Equal compares two values exactly (text case-sensitive).
func (v Value) Equal(w Value) bool {
	if v.Kind != w.Kind {
		return false
	}
	switch v.Kind {
	case Number, Bool:
		return v.Num == w.Num || math.IsNaN(v.Num) && math.IsNaN(w.Num)
	case Text, Error:
		return v.Str == w.Str
	}
	return true
}

// String is the value as plain text without a number format: numbers in the
// General format of Excel, booleans as TRUE and FALSE.
func (v Value) String() string {
	switch v.Kind {
	case Number:
		return FormatGeneral(v.Num)
	case Text, Error:
		return v.Str
	case Bool:
		if v.True() {
			return "TRUE"
		}
		return "FALSE"
	}
	return ""
}

// FormatGeneral formats a number as Excel's General format does in a wide
// cell: up to 15 significant digits, scientific notation for very large and
// very small numbers.
func FormatGeneral(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return ErrNum
	}
	if f == 0 {
		return "0"
	}
	// Round to 15 significant digits, the precision Excel shows.
	if g, err := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 15, 64), 64); err == nil {
		f = g
	}
	if abs := math.Abs(f); abs >= 1e-9 && abs < 1e15 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	// Excel writes 1.5E+20 and 1E-10: at least two digits in the exponent.
	mant, exp, _ := strings.Cut(strconv.FormatFloat(f, 'E', 14, 64), "E")
	if strings.Contains(mant, ".") {
		mant = strings.TrimRight(strings.TrimRight(mant, "0"), ".")
	}
	digits := strings.TrimLeft(exp[1:], "0")
	for len(digits) < 2 {
		digits = "0" + digits
	}
	return mant + "E" + exp[:1] + digits
}

// ParseNumber reads a number as typed in a cell or written in a CSV file:
// an optional sign, digits with an optional decimal point and exponent. It
// does not accept thousands separators, currency or percent signs; see
// numfmt.ParseInput for those.
func ParseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	// strconv accepts things that are not numbers in a spreadsheet.
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r == '.' || r == '-' || r == '+' || r == 'e' || r == 'E') {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}
