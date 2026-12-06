package numfmt

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/maussoft/sheet4win/internal/sheet"
)

func TestFormatNumber(t *testing.T) {
	tests := []struct {
		v      float64
		format string
		want   string
	}{
		// General
		{0, "", "0"},
		{1, "General", "1"},
		{-1.5, "General", "-1.5"},
		{0.1 + 0.2, "", "0.3"},
		{1e20, "", "1E+20"},
		{1.5e-10, "", "1.5E-10"},
		{123456789012345, "", "123456789012345"},
		{1234567890123456, "", "1.23456789012346E+15"},
		{1 / 3.0, "", "0.333333333333333"},
		// Digits
		{1234.5678, "0", "1235"},
		{1234.5, "0", "1235"},
		{-1234.5, "0", "-1235"},
		{0.5, "0", "1"},
		{1234.5678, "0.00", "1234.57"},
		{0, "0.00", "0.00"},
		{-0.001, "0.00", "0.00"},
		{-0.005, "0.00", "-0.01"},
		{2.675, "0.00", "2.68"},
		{1.005, "0.00", "1.01"},
		{1234.5678, "#,##0", "1,235"},
		{1234567.891, "#,##0.00", "1,234,567.89"},
		{-1234567.891, "#,##0.00", "-1,234,567.89"},
		{999.999, "#,##0.00", "1,000.00"},
		{0, "#,##0", "0"},
		{0.5, "#.00", ".50"},
		{0, "#", ""},
		{0, "#.##", "."},
		{1.5, "#.##", "1.5"},
		{1.5, "0.0#", "1.5"},
		{1.567, "0.0#", "1.57"},
		{12, "000", "012"},
		{12345, "000", "12345"},
		{42, "000000", "000042"},
		{1.5, "?.??", "1.5 "},
		{12.25, "???.???", " 12.25 "},
		{5, "00.00", "05.00"},
		// Thousands and scaling
		{1234567, "#,##0,", "1,235"},
		{1234567, "0,", "1235"},
		{1234567, "0.0,,", "1.2"},
		{1234567, `0.0,,"M"`, "1.2M"},
		{1500, `#,##0.0,"K"`, "1.5K"},
		{12345678, "#,###", "12,345,678"},
		{123, "#,###", "123"},
		{1234, "0,000", "1,234"},
		{5, "000,000", "000,005"},
		// Percent
		{0.25, "0%", "25%"},
		{0.256, "0.0%", "25.6%"},
		{1.5, "0%", "150%"},
		{-0.1234, "0.00%", "-12.34%"},
		{0.001, "0%", "0%"},
		{0.5, "%0", "%50"},
		// Scientific
		{12345678, "0.00E+00", "1.23E+07"},
		{0.000123, "0.00E+00", "1.23E-04"},
		{-12345678, "0.00E+00", "-1.23E+07"},
		{0, "0.00E+00", "0.00E+00"},
		{12345, "0.0E+0", "1.2E+4"},
		{12345, "##0.0E+0", "12.3E+3"},
		{1234567, "##0.0E+0", "1.2E+6"},
		{9.999, "0.00E+00", "1.00E+01"},
		{123, "0E+00", "1E+02"},
		{123, "0.00e-00", "1.23E02"},
		{0.0123, "0.00E-00", "1.23E-02"},
		// Fractions
		{1.5, "# ?/?", "1 1/2"},
		{0.75, "# ?/?", " 3/4"},
		{0.75, "?/?", "3/4"},
		{2.25, "?/?", "9/4"},
		{3.14159, "# ??/??", "3 14/99"},
		{3.14159, "# ?/?", "3 1/7"},
		{0.3333, "# ??/??", "  1/3 "},
		{0.75, "?/8", "6/8"},
		{1.5, "# ?/4", "1 2/4"},
		{-1.5, "# ?/?", "-1 1/2"},
		{3, "# ?/?", "3    "},
		{0.125, "# ???/???", "   1/8  "},
		// Sections
		{5, "0;(0)", "5"},
		{-5, "0;(0)", "(5)"},
		{0, "0;(0);\"zero\"", "zero"},
		{-5, "0;-0;0", "-5"},
		{-5, "0;0", "5"},
		{5, `"pos";"neg";"zero"`, "pos"},
		{-5, `"pos";"neg";"zero"`, "neg"},
		{0, `"pos";"neg";"zero"`, "zero"},
		{-1234.5, "#,##0.00;[Red]-#,##0.00", "-1,234.50"},
		{1234.5, "$#,##0.00_);($#,##0.00)", "$1,234.50 "},
		{-1234.5, "$#,##0.00_);($#,##0.00)", "($1,234.50)"},
		{-1234.5, "$#,##0.00_);[Red]($#,##0.00)", "($1,234.50)"},
		{0, "#,##0.00;-#,##0.00;-", "-"},
		// Conditions
		{50, "[<100]0;[>=100]0.0", "50"},
		{150, "[<100]0;[>=100]0.0", "150.0"},
		{-5, "[<0]\"neg\";0", "neg"},
		{5, "[>10]\"big\";[<=10]\"small\"", "small"},
		{15, "[>10]\"big\";[<=10]\"small\"", "big"},
		{5000, `[<1000]0;[<1000000]0.0,"K";0.0,,"M"`, "5.0K"},
		{5000000, `[<1000]0;[<1000000]0.0,"K";0.0,,"M"`, "5.0M"},
		// Literals and escapes
		{5, `0 "items"`, "5 items"},
		{5, `0\x`, "5x"},
		{5, `"$"0`, "$5"},
		{5, `0_)`, "5 "},
		{5, `[$€-407] #,##0.00`, "€ 5.00"},
		{5, `#,##0.00 [$€-1]`, "5.00 €"},
		{5, `[$-409]0.0`, "5.0"},
		{5551234567, "(###) ###-####", "(555) 123-4567"},
		{123456789, "000-00-0000", "123-45-6789"},
		{1, `0 \"x\"`, `1 "x"`},
		{1, `0 """quoted"""`, `1 quoted`},
		{-3, "0;0 CR", "3 CR"},
		// Text sections
		{5, `0;0;0;"text: "@`, "5"},
		// Dates
		{45306, "yyyy-mm-dd", "2024-01-15"},
		{45306, "m/d/yyyy", "1/15/2024"},
		{45306, "mm/dd/yy", "01/15/24"},
		{45306, "d-mmm-yy", "15-Jan-24"},
		{45306, "d-mmm", "15-Jan"},
		{45306, "mmm-yy", "Jan-24"},
		{45306, "mmmm d, yyyy", "January 15, 2024"},
		{45306, "mmmmm", "J"},
		{45306, "dddd", "Monday"},
		{45306, "ddd", "Mon"},
		{45306, "dd", "15"},
		{45306, "d", "15"},
		{45306, "yy", "24"},
		{45306, "yyyy", "2024"},
		{45306, "dddd, mmmm dd, yyyy", "Monday, January 15, 2024"},
		{45306, "[$-409]mmmm d, yyyy;@", "January 15, 2024"},
		{45351, "yyyy-mm-dd", "2024-02-29"},
		{1, "yyyy-mm-dd", "1900-01-01"},
		{59, "yyyy-mm-dd", "1900-02-28"},
		{60, "yyyy-mm-dd", "1900-02-29"},
		{61, "yyyy-mm-dd", "1900-03-01"},
		{0, "yyyy-mm-dd", "1900-01-00"},
		{2958465, "yyyy-mm-dd", "9999-12-31"},
		{-1, "yyyy-mm-dd", "###########"},
		{2958466, "yyyy-mm-dd", "###########"},
		{36526, "dddd", "Saturday"},
		{1, "dddd", "Sunday"},
		// Times
		{0.5, "h:mm", "12:00"},
		{0.5, "hh:mm:ss", "12:00:00"},
		{0.75, "h:mm AM/PM", "6:00 PM"},
		{0.25, "h:mm AM/PM", "6:00 AM"},
		{0, "h:mm AM/PM", "12:00 AM"},
		{0.5, "h:mm AM/PM", "12:00 PM"},
		{0.75, "h:mm a/p", "6:00 p"},
		{0.75, "h:mm A/P", "6:00 P"},
		{0.75, "hh:mm am/pm", "06:00 PM"},
		{0.520833333333333, "h:mm", "12:30"},
		{0.999999, "h:mm:ss", "0:00:00"},
		{0.99999, "h:mm:ss", "23:59:59"},
		{1.0 / 86400 * 30.4, "mm:ss", "00:30"},
		{1.0 / 86400 * 30.4, "mm:ss.0", "00:30.4"},
		{1.0 / 86400 * 30.456, "mm:ss.00", "00:30.46"},
		{1.0 / 86400 * 59.96, "mm:ss.0", "01:00.0"},
		{45306.75, "yyyy-mm-dd hh:mm", "2024-01-15 18:00"},
		{45306.75, "m/d/yyyy h:mm", "1/15/2024 18:00"},
		{45306.75, "yyyy-mm-dd hh:mm:ss", "2024-01-15 18:00:00"},
		{45306 + 13.0/24 + 5.0/1440, "h:m", "13:5"},
		// m is minutes after h and before s
		{0.5 + 7.0/1440, "h:mm", "12:07"},
		{45306 + 7.0/1440, "mm:ss", "07:00"},
		{45306, "mm", "01"},
		{45306 + 7.0/1440, "hh mm", "00 07"},
		// Elapsed time
		{1.5, "[h]:mm", "36:00"},
		{1.5, "[hh]:mm:ss", "36:00:00"},
		{0.5, "[m]", "720"},
		{0.5, "[mm]:ss", "720:00"},
		{1.0 / 24, "[ss]", "3600"},
		{2.75, "[h]", "66"},
		{1.0/1440*90 + 1.0/86400*30, "[m]:ss", "90:30"},
		// Colors
		{-5, "[Red]0", "-5"},
		{5, "[Blue]0;[Red]0", "5"},
		// Mixed
		{12.5, "0.0 \"°C\"", "12.5 °C"},
		{1e6, "#,##0", "1,000,000"},
		{1e15, "#,##0", "1,000,000,000,000,000"},
		{0.1, "0.000000000000", "0.100000000000"},
		{123.456, "0.0\\%", "123.5%"},
		{1234.5, "* #,##0", "1,235"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%v %s", tt.v, tt.format), func(t *testing.T) {
			if got := FormatNumber(tt.v, tt.format, false).Text; got != tt.want {
				t.Errorf("FormatNumber(%v, %q) = %q, want %q", tt.v, tt.format, got, tt.want)
			}
		})
	}
}

func TestFormatColor(t *testing.T) {
	tests := []struct {
		v      float64
		format string
		color  string
	}{
		{-5, "[Red]0", "FF0000"},
		{5, "[Red]0", "FF0000"},
		{5, "0;[Red]-0", ""},
		{-5, "0;[Red]-0", "FF0000"},
		{-5, "[Blue]0;[Red]-0", "FF0000"},
		{5, "[Blue]0;[Red]-0", "0000FF"},
		{0, "[Green]0;[Red]0;[Yellow]0", "FFFF00"},
		{5, "[Color 10]0", "008000"},
		{5, "[COLOR3]0", "FF0000"},
		{5, "[color 99]0", ""},
		{150, "[Red][>100]0;0", "FF0000"},
		{50, "[Red][>100]0;0", ""},
		{5, "[Magenta]0", "FF00FF"},
		{5, "[Cyan]0", "00FFFF"},
		{5, "[White]0", "FFFFFF"},
		{5, "[Black]0", "000000"},
	}
	for _, tt := range tests {
		if got := FormatNumber(tt.v, tt.format, false).Color; got != tt.color {
			t.Errorf("color of %v in %q = %q, want %q", tt.v, tt.format, got, tt.color)
		}
	}
}

func TestFormatValues(t *testing.T) {
	tests := []struct {
		v      sheet.Value
		format string
		want   string
	}{
		{sheet.Str("abc"), "", "abc"},
		{sheet.Str("abc"), "0.00", "abc"},
		{sheet.Str("abc"), "@", "abc"},
		{sheet.Str("abc"), `0;0;0;"[" @ "]"`, "[ abc ]"},
		{sheet.Str("abc"), `0;0;0;@" kg"`, "abc kg"},
		{sheet.Str("abc"), `@ "suffix"`, "abc suffix"},
		{sheet.Num(5), "@", "5"},
		{sheet.Num(1.5), "@", "1.5"},
		{sheet.Boolean(true), "0.00", "TRUE"},
		{sheet.Boolean(false), "", "FALSE"},
		{sheet.Err(sheet.ErrDiv0), "0.00", "#DIV/0!"},
		{sheet.Value{}, "0.00", ""},
		{sheet.Num(math.Inf(1)), "", "#NUM!"},
	}
	for _, tt := range tests {
		if got := Format(tt.v, tt.format, false).Text; got != tt.want {
			t.Errorf("Format(%v, %q) = %q, want %q", tt.v, tt.format, got, tt.want)
		}
	}
}

func TestFill(t *testing.T) {
	r := FormatNumber(1234.5, `$* #,##0.00`, false)
	if r.Text != "$1,234.50" || r.Fill != ' ' || r.FillAt != 1 {
		t.Errorf("fill: %+v", r)
	}
	r = FormatNumber(5, `0*-`, false)
	if r.Text != "5" || r.Fill != '-' || r.FillAt != 1 {
		t.Errorf("fill at end: %+v", r)
	}
}

func TestDate1904(t *testing.T) {
	tests := []struct {
		v    float64
		want string
	}{
		{0, "1904-01-01"},
		{1, "1904-01-02"},
		{45306 - Days1904, "2024-01-15"},
		{59, "1904-02-29"},
	}
	for _, tt := range tests {
		if got := FormatNumber(tt.v, "yyyy-mm-dd", true).Text; got != tt.want {
			t.Errorf("1904: %v = %q, want %q", tt.v, got, tt.want)
		}
	}
	if got := FormatNumber(0, "dddd", true).Text; got != "Friday" {
		t.Errorf("1904-01-01 = %s, want Friday", got)
	}
}

// TestSerialRoundTrip checks every day from 1900-03-01 to 9999-12-31 in
// both date systems.
func TestSerialRoundTrip(t *testing.T) {
	for _, d1904 := range []bool{false, true} {
		start := time.Date(1900, 3, 1, 0, 0, 0, 0, time.UTC)
		if d1904 {
			start = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		prev := -1.0
		for d := start; d.Year() < 10000; d = d.AddDate(0, 0, 1) {
			s := ToSerial(d, d1904)
			if prev >= 0 && s != prev+1 {
				t.Fatalf("serial of %s = %v, previous %v", d.Format("2006-01-02"), s, prev)
			}
			prev = s
			if back := FromSerial(s, d1904); !back.Equal(d) {
				t.Fatalf("FromSerial(%v) = %v, want %v", s, back, d)
			}
			p, ok := Split(s, d1904)
			if !ok || p.Year != d.Year() || p.Month != int(d.Month()) || p.Day != d.Day() || p.Weekday != int(d.Weekday()) {
				t.Fatalf("Split(%v) = %+v, want %s", s, p, d.Format("2006-01-02 Mon"))
			}
		}
	}
	// Known serials.
	known := map[string]float64{"1900-01-01": 1, "1900-02-28": 59, "1900-03-01": 61, "1970-01-01": 25569,
		"2000-01-01": 36526, "2024-01-15": 45306, "9999-12-31": 2958465}
	for s, want := range known {
		d, _ := time.Parse("2006-01-02", s)
		if got := ToSerial(d, false); got != want {
			t.Errorf("ToSerial(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestTimeOfDay(t *testing.T) {
	for sec := 0; sec < 86400; sec += 7 {
		s := 45306 + float64(sec)/86400
		p, _ := Split(s, false)
		if p.Hour*3600+p.Minute*60+p.Second != sec {
			t.Fatalf("Split(%v) = %d:%d:%d, want %d s", s, p.Hour, p.Minute, p.Second, sec)
		}
	}
}

func TestDateSerial(t *testing.T) {
	tests := []struct {
		y, m, d int
		want    float64
	}{
		{2024, 1, 15, 45306},
		{2024, 13, 1, 45658},
		{2024, 3, 0, 45351},
		{2024, 0, 1, 45261},
		{2024, 1, 0, 45291},
		{2024, -1, 1, 45231},
		{2023, 2, 29, 44986},
		{1900, 3, 1, 61},
	}
	for _, tt := range tests {
		if got := DateSerial(tt.y, tt.m, tt.d, false); got != tt.want {
			t.Errorf("DateSerial(%d,%d,%d) = %v, want %v", tt.y, tt.m, tt.d, got, tt.want)
		}
	}
}

func TestIsDate(t *testing.T) {
	dates := []string{"yyyy-mm-dd", "m/d/yy", "h:mm", "[h]:mm", "d-mmm", "mmm-yy", "hh:mm:ss AM/PM", "dddd", "[$-409]d-mmm-yy;@", "yyyy\"年\"m\"月\"d\"日\""}
	for _, f := range dates {
		if !IsDate(f) {
			t.Errorf("IsDate(%q) = false", f)
		}
	}
	notDates := []string{"", "General", "0.00", "#,##0", "0%", "@", `"day"0`, "0.00E+00", `0 "mm"`, "[Red]0", "# ?/?", `\d0`}
	for _, f := range notDates {
		if IsDate(f) {
			t.Errorf("IsDate(%q) = true", f)
		}
	}
	if !HasDate("yyyy-mm-dd hh:mm") || HasDate("hh:mm") || HasDate("[h]:mm:ss") {
		t.Error("HasDate")
	}
	if !IsText("@") || IsText("0") || IsText(`0;0;0;@`) {
		t.Error("IsText")
	}
	if !IsPercent("0.0%") || IsPercent("0.0") {
		t.Error("IsPercent")
	}
	for f, want := range map[string]int{"": -1, "0": 0, "0.00": 2, "#,##0.000": 3, "0.0%": 1, "0.00E+00": 2, "$#,##0.00_);($#,##0.00)": 2} {
		if got := Decimals(f); got != want {
			t.Errorf("Decimals(%q) = %d, want %d", f, got, want)
		}
	}
}

// TestNoPanic formats many numbers with many odd formats.
func TestNoPanic(t *testing.T) {
	formats := []string{"", "0", ";", ";;", ";;;", ";;;;", "[", "]", "\"", "\\", "_", "*", "[Red", "0.0.0", ",,,", "%%%", "E+", "0E+", "?/", "/",
		"#/#", "[h", "[>]0", "[>a]0", "[<=]0", ".", "0.", ".0", "yyyyyyyy", "mmmmmmmm", "ddddddd", "hhhh", "ssss", "AM/P", "a/", "@@@", "0@", "[$", "[$-", "0;@;@;@;@",
		"# ?/?;# ?/?", "0/0", "0 0/0", "?/??", "# /", "0,0,0.0,0", "#,##0,,,,,,", "[mm]:[ss]", "e", "ee", "B1yyyy", "[DBNum1]0", "[$€-x-sysdate]"}
	values := []float64{0, 1, -1, 0.5, -0.5, 1e300, -1e300, 1e-300, 123456.789, 60, 2958465, 2958466, -2958466, math.MaxFloat64, math.SmallestNonzeroFloat64}
	for _, f := range formats {
		for _, v := range values {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("FormatNumber(%v, %q) panicked: %v", v, f, r)
					}
				}()
				FormatNumber(v, f, false)
				Format(sheet.Str("x"), f, false)
			}()
		}
	}
}

func FuzzFormat(f *testing.F) {
	for _, s := range []string{"0.00", "#,##0", "yyyy-mm-dd", "[h]:mm", "# ?/?", "0.00E+00", `[Red][<0]0;0;"z";@`} {
		f.Add(s, 1234.5)
	}
	f.Fuzz(func(t *testing.T, format string, v float64) {
		FormatNumber(v, format, false)
		Format(sheet.Str("x"), format, true)
		IsDate(format)
		Decimals(format)
	})
}

func BenchmarkFormat(b *testing.B) {
	for b.Loop() {
		FormatNumber(1234567.891, "#,##0.00;[Red](#,##0.00)", false)
		FormatNumber(45306.75, "yyyy-mm-dd hh:mm", false)
	}
}
