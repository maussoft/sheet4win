package numfmt

import (
	"testing"
	"time"

	"github.com/maussoft/sheet4win/internal/sheet"
)

func init() {
	Now = func() time.Time { return time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC) }
}

type parseCase struct {
	in     string
	kind   sheet.Kind
	num    float64
	str    string
	format string
}

func num(in string, f float64, format string) parseCase {
	return parseCase{in: in, kind: sheet.Number, num: f, format: format}
}

func text(in string) parseCase { return parseCase{in: in, kind: sheet.Text, str: in} }

func TestParseInput(t *testing.T) {
	tests := []parseCase{
		{in: "", kind: sheet.Empty},
		{in: "   ", kind: sheet.Text, str: "   "},
		num("0", 0, ""),
		num("42", 42, ""),
		num("-42", -42, ""),
		num("+42", 42, ""),
		num("3.14", 3.14, ""),
		num(".5", 0.5, ""),
		num("-.5", -0.5, ""),
		num("5.", 5, ""),
		num("007", 7, ""),
		num(" 12 ", 12, ""),
		num("1e5", 1e5, FmtScientific),
		num("1.5E-3", 0.0015, FmtScientific),
		num("-2E+10", -2e10, FmtScientific),
		num("1,234", 1234, FmtThousands),
		num("1,234,567", 1234567, FmtThousands),
		num("1,234.50", 1234.5, FmtThousands2),
		num("-1,234.5", -1234.5, FmtThousands2),
		text("1,23"),
		text("12,34,567"),
		text("1,2345"),
		text(",123"),
		num("12%", 0.12, FmtPercent),
		num("12.5%", 0.125, FmtPercent2),
		num("-5%", -0.05, FmtPercent),
		num("100 %", 1, FmtPercent),
		num("(5)", -5, ""),
		num("(1,234.5)", -1234.5, FmtThousands2),
		num("$5", 5, "$#,##0_);($#,##0)"),
		num("$1,234.50", 1234.5, "$#,##0.00_);($#,##0.00)"),
		num("-$5", -5, "$#,##0_);($#,##0)"),
		num("$-5", -5, "$#,##0_);($#,##0)"),
		num("($5.25)", -5.25, "$#,##0.00_);($#,##0.00)"),
		num("€10", 10, `"€"#,##0_);("€"#,##0)`),
		num("£3.50", 3.5, `"£"#,##0.00_);("£"#,##0.00)`),
		num("10 €", 10, `#,##0 "€"`),
		text("10,50 €"),
		num("1 1/2", 1.5, FmtFraction),
		num("0 3/4", 0.75, FmtFraction),
		num("-2 1/4", -2.25, FmtFraction),
		num("1 3/16", 1.1875, FmtFraction2),
		text("1 1/0"),
		text("abc"),
		text("12abc"),
		text("1.2.3"),
		text("--5"),
		text("5-"),
		text("e5"),
		text("$"),
		text("%"),
		text("1e"),
		text("0x1F"),
		text("Inf"),
		text("NaN"),
		text("1_000"),
		{in: "TRUE", kind: sheet.Bool, num: 1},
		{in: "true", kind: sheet.Bool, num: 1},
		{in: "False", kind: sheet.Bool},
		{in: "#N/A", kind: sheet.Error, str: "#N/A"},
		{in: "#div/0!", kind: sheet.Error, str: "#DIV/0!"},
		{in: "#REF!", kind: sheet.Error, str: "#REF!"},
		text("#HASHTAG"),
		// Dates
		num("2024-01-15", 45306, FmtISODate),
		num("2024/01/15", 45306, FmtISODate),
		num("2024-1-5", 45296, FmtISODate),
		num("2024-02-29", 45351, FmtISODate),
		text("2023-02-29"),
		text("2024-13-01"),
		text("2024-00-10"),
		num("1/15/2024", 45306, FmtUSDate),
		num("01/15/2024", 45306, FmtUSDate),
		num("1/15/24", 45306, FmtUSDate),
		num("1/15/99", 36175, FmtUSDate),
		num("1/15/29", 47133, FmtUSDate),
		num("1/15/30", 10973, FmtUSDate),
		num("3/1", 45352, FmtDayMonth),
		num("1/2", 45293, FmtDayMonth),
		text("13/1/2024"),
		text("2/30/2024"),
		num("1-Mar-2024", 45352, FmtDayMonYear),
		num("1 Mar 2024", 45352, FmtDayMonYear),
		num("1-mar-24", 45352, FmtDayMonYear),
		num("Mar 1, 2024", 45352, FmtDayMonYear),
		num("March 1, 2024", 45352, FmtDayMonYear),
		num("1-Mar", 45352, FmtDayMonth),
		num("Mar 1", 45352, FmtDayMonth),
		num("Mar-2024", 45352, FmtMonthYear),
		num("Mar-24", 45352, FmtMonthYear),
		num("Sept 1, 2024", 45536, FmtDayMonYear),
		text("Foo 1, 2024"),
		text("31-Feb-2024"),
		// Times
		num("13:45", 0.5729166666666666, FmtTime),
		num("0:00", 0, FmtTime),
		num("13:45:30", 0.5732638888888889, FmtTimeSec),
		num("1:45 PM", 0.5729166666666666, FmtTimeAMPM),
		num("1:45 pm", 0.5729166666666666, FmtTimeAMPM),
		num("1:45PM", 0.5729166666666666, FmtTimeAMPM),
		num("12:00 AM", 0, FmtTimeAMPM),
		num("12:00 PM", 0.5, FmtTimeAMPM),
		num("1 PM", 13.0/24, FmtTimeAMPM),
		num("11am", 11.0/24, FmtTimeAMPM),
		num("11:59:59 PM", 86399.0/86400, FmtTimeSecAP),
		num("25:30", 1.0625, "[h]:mm"),
		num("100:00:00", 100.0/24, "[h]:mm:ss"),
		num("13:45:30.5", (13*3600+45*60+30.5)/86400, FmtTimeSec),
		text("13:60"),
		text("13:5"),
		text("13:45:61"),
		text("13 PM"),
		text("0:00 AM"),
		text("1:2:3:4"),
		// Date and time
		num("2024-01-15 13:45", 45306+0.5729166666666666, FmtISODateTm),
		num("2024-01-15 13:45:30", 45306+0.5732638888888889, FmtISODateSec),
		num("2024-01-15T13:45:30", 45306+0.5732638888888889, FmtISODateSec),
		num("2024-01-15T13:45:30Z", 45306+0.5732638888888889, FmtISODateSec),
		num("1/15/2024 1:45 PM", 45306+0.5729166666666666, FmtUSDateTm),
		text("2024-01-15 25:99"),
		text("hello 13:45"),
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			v, f := ParseInput(tt.in, false)
			if v.Kind != tt.kind {
				t.Fatalf("ParseInput(%q) kind = %v (%v), want %v", tt.in, v.Kind, v, tt.kind)
			}
			switch tt.kind {
			case sheet.Number, sheet.Bool:
				if d := v.Num - tt.num; d > 1e-9 || d < -1e-9 {
					t.Errorf("ParseInput(%q) = %v, want %v", tt.in, v.Num, tt.num)
				}
			case sheet.Text, sheet.Error:
				if v.Str != tt.str {
					t.Errorf("ParseInput(%q) = %q, want %q", tt.in, v.Str, tt.str)
				}
			}
			if f != tt.format {
				t.Errorf("ParseInput(%q) format = %q, want %q", tt.in, f, tt.format)
			}
		})
	}
}

func TestParseField(t *testing.T) {
	tests := []struct {
		in   string
		kind sheet.Kind
	}{
		{"007", sheet.Text},
		{"0", sheet.Number},
		{"0.5", sheet.Number},
		{"00.5", sheet.Text},
		{"1234567890123456", sheet.Text},
		{"123456789012345", sheet.Number},
		{"4111 1111 1111 1111", sheet.Text},
		{"+31 20 123 4567", sheet.Text},
		{"+5", sheet.Text},
		{"=SUM(A1:A3)", sheet.Text},
		{"=1+1", sheet.Text},
		{" 42", sheet.Number},
		{" abc", sheet.Text},
		{"1,234", sheet.Number},
		{"2024-01-15", sheet.Number},
		{"TRUE", sheet.Bool},
		{"12%", sheet.Number},
		{"1.5E+3", sheet.Number},
		{"12345678901234567890", sheet.Text},
		{"-0", sheet.Number},
		{"", sheet.Empty},
	}
	for _, tt := range tests {
		if v, _ := ParseField(tt.in, false); v.Kind != tt.kind {
			t.Errorf("ParseField(%q) = %v (%v), want kind %v", tt.in, v, v.Kind, tt.kind)
		}
	}
	if v, _ := ParseField(" abc", false); v.Str != " abc" {
		t.Errorf("spaces lost: %q", v.Str)
	}
}

// TestFormatParseRoundTrip: what a format shows can be typed back to the
// same value, for the formats typing produces.
func TestFormatParseRoundTrip(t *testing.T) {
	values := []float64{0, 1, -1, 12.5, 1234.56, -98765.43, 0.07, 45306, 45306.5729166667}
	formats := []string{"", FmtThousands2, FmtPercent2, FmtISODate, FmtISODateTm, FmtUSDate, "$#,##0.00_);($#,##0.00)", FmtScientific}
	for _, f := range formats {
		for _, v := range values {
			if (f == FmtISODate || f == FmtUSDate || f == FmtISODateTm) && v < 1 {
				continue
			}
			shown := FormatNumber(v, f, false).Text
			back, _ := ParseInput(shown, false)
			if back.Kind != sheet.Number {
				t.Errorf("%v in %q shows %q, which reads back as %v", v, f, shown, back)
				continue
			}
			// The format rounds; reading back must give the shown value.
			again := FormatNumber(back.Num, f, false).Text
			if again != shown {
				t.Errorf("%v in %q: %q reads back as %v, shown %q", v, f, shown, back.Num, again)
			}
		}
	}
}

func FuzzParseInput(f *testing.F) {
	for _, s := range []string{"1,234.5", "$5", "12%", "2024-01-15 13:45", "1:30 PM", "1 1/2", "(5)", "Mar 1, 2024"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, format := ParseInput(s, false)
		if v.Kind == sheet.Number {
			// What was read must format without trouble.
			FormatNumber(v.Num, format, false)
		}
		ParseField(s, true)
	})
}
