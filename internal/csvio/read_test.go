package csvio

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// cells describes the cells of a sheet as "A1=n:1 B1=t:x", row by row.
func cells(s *sheet.Sheet) string {
	var out []string
	for _, a := range s.Addrs() {
		v := s.Value(a)
		kind := "_ntbe"[v.Kind : v.Kind+1]
		out = append(out, a.String()+"="+kind+":"+v.String())
	}
	return strings.Join(out, " ")
}

func textOnly(field string) (sheet.Value, string) { return sheet.Str(field), "" }

func TestRead(t *testing.T) {
	tests := []struct {
		name, in string
		delim    rune
		want     string
	}{
		// RFC 4180.
		{"simple", "a,b,c\r\n", 0, "A1=t:a B1=t:b C1=t:c"},
		{"two rows", "a,b\r\nc,d\r\n", 0, "A1=t:a B1=t:b A2=t:c B2=t:d"},
		{"no final newline", "a,b\r\nc,d", 0, "A1=t:a B1=t:b A2=t:c B2=t:d"},
		{"LF", "a,b\nc,d\n", 0, "A1=t:a B1=t:b A2=t:c B2=t:d"},
		{"CR", "a,b\rc,d\r", 0, "A1=t:a B1=t:b A2=t:c B2=t:d"},
		{"mixed line ends", "a\r\nb\nc\rd", 0, "A1=t:a A2=t:b A3=t:c A4=t:d"},
		{"quoted", `"a","b"` + "\r\n", 0, "A1=t:a B1=t:b"},
		{"quoted delimiter", `"a,b",c`, 0, "A1=t:a,b B1=t:c"},
		{"doubled quote", `"say ""hi""",x`, 0, `A1=t:say "hi" B1=t:x`},
		{"only quotes", `""""`, ',', `A1=t:"`},
		{"quoted empty", `"",x`, 0, "B1=t:x"},
		{"quoted CRLF", "\"a\r\nb\",c\r\nd,e", 0, "A1=t:a\nb B1=t:c A2=t:d B2=t:e"},
		{"quoted LF", "\"a\nb\",c", 0, "A1=t:a\nb B1=t:c"},
		{"quoted CR", "\"a\rb\",c", 0, "A1=t:a\nb B1=t:c"},
		{"quoted CR CRLF", "\"a\r\r\nb\",c", 0, "A1=t:a\n\nb B1=t:c"},
		{"quoted many lines", "\"1\n2\n3\n4\"", ',', "A1=t:1\n2\n3\n4"},
		{"quoted last field newline", "a,\"x\ny\"\r\n", 0, "A1=t:a B1=t:x\ny"},
		// Real-world bends.
		{"bare quote inside", `ab"c,d`, 0, `A1=t:ab"c B1=t:d`},
		{"bare quotes inches", `5" screen,7"`, 0, `A1=t:5" screen B1=t:7"`},
		{"text after closing quote", `"abc"def,x`, 0, "A1=t:abcdef B1=t:x"},
		{"space after closing quote", `"q" r,y`, 0, "A1=t:q r B1=t:y"},
		{"quote after text after quote", `"a"b"c",d`, 0, `A1=t:ab"c" B1=t:d`},
		{"unterminated quote", "a,\"bc\r\nd,e\r\n", 0, "A1=t:a B1=t:\"bc A2=t:d B2=t:e"},
		{"unterminated at end", `a,"b`, 0, `A1=t:a B1=t:"b`},
		{"unterminated after doubled", `a,"b""c`, 0, `A1=t:a B1=t:"b""c`},
		{"closed much later", "\"a\n\nb\n\",c", 0, "A1=t:a\n\nb\n B1=t:c"},
		{"space before quote", ` "a",b`, 0, `A1=t: "a" B1=t:b`},
		{"trailing delimiter", "a,b,\r\n1,2,\r\n", ',', "A1=t:a B1=t:b A2=n:1 B2=n:2"},
		{"leading delimiter", ",a", ',', "B1=t:a"},
		{"only delimiters", ",,,\r\n", ',', ""},
		{"ragged", "a\r\nb,c,d\r\ne,f", ',', "A1=t:a A2=t:b B2=t:c C2=t:d A3=t:e B3=t:f"},
		{"blank lines kept", "a\r\n\r\n\r\nb\r\n", ',', "A1=t:a A4=t:b"},
		{"blank first line", "\r\na", ',', "A2=t:a"},
		{"blank lines LF", "a\n\nb", ',', "A1=t:a A3=t:b"},
		{"empty", "", 0, ""},
		{"only newline", "\r\n", 0, ""},
		{"spaces kept", " a , b ", ',', "A1=t: a  B1=t: b "},
		{"tab inside comma file", "a\tb,c", ',', "A1=t:a\tb B1=t:c"},
		{"double BOM", "\uFEFF\uFEFFa,b", 0, "A1=t:a B1=t:b"},
		{"BOM character inside", "a,\uFEFFb", 0, "A1=t:a B1=t:\uFEFFb"},
		{"NUL dropped", "a\x00b,c,\x00", ',', "A1=t:ab B1=t:c"},
		// Delimiters.
		{"semicolon", "a;b;c\r\n1;2;3", 0, "A1=t:a B1=t:b C1=t:c A2=n:1 B2=n:2 C2=n:3"},
		{"tab", "a\tb\r\n1\t2", 0, "A1=t:a B1=t:b A2=n:1 B2=n:2"},
		{"pipe", "a|b\r\n1|2", 0, "A1=t:a B1=t:b A2=n:1 B2=n:2"},
		{"semicolon decimal comma", "1,5;2,5\r\n3,5;4,5", 0, "A1=t:1,5 B1=t:2,5 A2=t:3,5 B2=t:4,5"},
		{"given delimiter", "a;b,c", ',', "A1=t:a;b B1=t:c"},
		{"multibyte delimiter", "a§b§c", '§', "A1=t:a B1=t:b C1=t:c"},
		{"sep line", "sep=;\r\na;b", ',', "A1=t:a B1=t:b"},
		{"sep line tab", "sep=\t\na\tb", 0, "A1=t:a B1=t:b"},
		{"sep line upper", "SEP=|\na|b", 0, "A1=t:a B1=t:b"},
		{"quoted sep line is text", "\"sep=;\"\r\na;b", ';', "A1=t:sep=; A2=t:a B2=t:b"},
		{"sep line only", "sep=;", 0, ""},
		{"not a sep line", "sep=;x\r\na", ',', "A1=t:sep=;x A2=t:a"},
		{"sep line later", "a\r\nsep=;", ',', "A1=t:a A2=t:sep=;"},
		// Values with the default Parse.
		{"numbers", "1,-2,3.5,1e3,.5,1.50", 0, "A1=n:1 B1=n:-2 C1=n:3.5 D1=n:1000 E1=n:0.5 F1=n:1.5"},
		{"leading zeros", "007,00.5,0.5,0", 0, "A1=t:007 B1=t:00.5 C1=n:0.5 D1=n:0"},
		{"phone", "+31612345678,0612345678", 0, "A1=t:+31612345678 B1=t:0612345678"},
		{"long digits", "1234567890123456,123456789012345", 0, "A1=t:1234567890123456 B1=n:123456789012345"},
		{"formula stays text", "=SUM(A1:A3),=1+1", 0, "A1=t:=SUM(A1:A3) B1=t:=1+1"},
		{"booleans stay text", "TRUE,false", 0, "A1=t:TRUE B1=t:false"},
		{"errors stay text", "#N/A,#DIV/0!", 0, "A1=t:#N/A B1=t:#DIV/0!"},
		{"quoted number", `"12",x`, 0, "A1=n:12 B1=t:x"},
		{"thousands separator", `"1,000",x`, 0, "A1=t:1,000 B1=t:x"},
		{"padded number", " 12 ,x", ',', "A1=n:12 B1=t:x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _, err := Read([]byte(tt.in), Options{Delimiter: tt.delim})
			if err != nil {
				t.Fatal(err)
			}
			if got := cells(s); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestReadInfo(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want Info
	}{
		{"utf-8 crlf", []byte("a,b\r\n"), Info{Delimiter: ',', Encoding: UTF8, LineEnding: "\r\n", Rows: 1, Cols: 2}},
		{"utf-8 lf", []byte("a;b;c\nd;e;f\n"), Info{Delimiter: ';', Encoding: UTF8, LineEnding: "\n", Rows: 2, Cols: 3}},
		{"cr", []byte("a\rb\r"), Info{Delimiter: ',', Encoding: UTF8, LineEnding: "\r", Rows: 2, Cols: 1}},
		{"no line end", []byte("a|b"), Info{Delimiter: '|', Encoding: UTF8, LineEnding: "\r\n", Rows: 1, Cols: 2}},
		{"line end in quotes first", []byte("\"a\nb\",c\r\n"), Info{Delimiter: ',', Encoding: UTF8, LineEnding: "\r\n", Rows: 1, Cols: 2}},
		{"bom", []byte("\xEF\xBB\xBFa,b\r\n"), Info{Delimiter: ',', Encoding: UTF8BOM, LineEnding: "\r\n", Rows: 1, Cols: 2}},
		{"utf-16le", utf16le("a\tb\r\n"), Info{Delimiter: '\t', Encoding: UTF16LE, LineEnding: "\r\n", Rows: 1, Cols: 2}},
		{"utf-16be", utf16be("a,b\n"), Info{Delimiter: ',', Encoding: UTF16BE, LineEnding: "\n", Rows: 1, Cols: 2}},
		{"utf-16le single column", utf16le("abc\r\n"), Info{Delimiter: '\t', Encoding: UTF16LE, LineEnding: "\r\n", Rows: 1, Cols: 1}},
		{"cp1252", []byte("caf\xe9,b\r\n"), Info{Delimiter: ',', Encoding: Windows1252, LineEnding: "\r\n", Rows: 1, Cols: 2}},
		{"sep line", []byte("sep=;\r\na;b"), Info{Delimiter: ';', Encoding: UTF8, LineEnding: "\r\n", SepLine: true, Rows: 1, Cols: 2}},
		{"ragged", []byte("a\nb,c,d\n"), Info{Delimiter: ',', Encoding: UTF8, LineEnding: "\n", Rows: 2, Cols: 3}},
		{"empty", nil, Info{Delimiter: ',', Encoding: UTF8, LineEnding: "\r\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, info, err := Read(tt.in, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if info != tt.want {
				t.Errorf("got  %+v\nwant %+v", info, tt.want)
			}
		})
	}
}

func utf16le(s string) []byte { return append([]byte{0xFF, 0xFE}, utf16bytes(s, false)...) }
func utf16be(s string) []byte { return append([]byte{0xFE, 0xFF}, utf16bytes(s, true)...) }

func utf16bytes(s string, big bool) []byte {
	var out []byte
	put := func(u uint16) {
		if big {
			out = append(out, byte(u>>8), byte(u))
		} else {
			out = append(out, byte(u), byte(u>>8))
		}
	}
	for _, r := range s {
		if r >= 0x10000 {
			r -= 0x10000
			put(uint16(0xD800 + r>>10))
			put(uint16(0xDC00 + r&0x3FF))
			continue
		}
		put(uint16(r))
	}
	return out
}

func TestEncodings(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want string
		enc  string
	}{
		{"ascii", []byte("abc"), "abc", UTF8},
		{"utf-8", []byte("Zoë 東京 🎉"), "Zoë 東京 🎉", UTF8},
		{"utf-8 bom", []byte("\xEF\xBB\xBFZoë"), "Zoë", UTF8BOM},
		{"bom only", []byte("\xEF\xBB\xBF"), "", UTF8BOM},
		{"bom then invalid", []byte("\xEF\xBB\xBFa\xb6b"), "a\uFFFDb", UTF8BOM},
		{"utf-16le", utf16le("Zoë 東京 🎉"), "Zoë 東京 🎉", UTF16LE},
		{"utf-16be", utf16be("Zoë 東京 🎉"), "Zoë 東京 🎉", UTF16BE},
		{"utf-16le no bom", utf16bytes("name,city\r\nZoë,Zürich\r\n", false), "name,city\r\nZoë,Zürich\r\n", UTF16LE},
		{"utf-16be no bom", utf16bytes("name,city\r\nZoë,Zürich\r\n", true), "name,city\r\nZoë,Zürich\r\n", UTF16BE},
		{"utf-16 odd byte", append(utf16le("ab"), 'c'), "ab", UTF16LE},
		{"utf-16 lone surrogate", []byte{0xFF, 0xFE, 0x00, 0xD8, 'a', 0}, "�a", UTF16LE},
		{"latin-1", []byte("na\xefve caf\xe9"), "naïve café", Windows1252},
		{"cp1252 quotes", []byte("\x93hi\x94 \x96 \x85"), "“hi” – …", Windows1252},
		{"cp1252 euro", []byte("\x80 5"), "€ 5", Windows1252},
		{"cp1252 undefined", []byte("\x81\x8d\x8f\x90\x9d"), "\u0081\u008d\u008f\u0090\u009d", Windows1252},
		{"truncated utf-8", []byte("caf\xc3"), "cafÃ", Windows1252},
		{"zeros are not utf-16", []byte("a\x00b\x00\x00\x00c,d"), "a\x00b\x00\x00\x00c,d", UTF8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, enc := decode(tt.in)
			if got != tt.want || enc != tt.enc {
				t.Errorf("decode = %q, %s; want %q, %s", got, enc, tt.want, tt.enc)
			}
		})
	}
}

func TestWindows1252(t *testing.T) {
	want := "€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ"
	runes := []rune(want)
	for i := 0; i < 32; i++ {
		b := byte(0x80 + i)
		t.Run(fmt.Sprintf("%02X", b), func(t *testing.T) {
			if got := decodeWindows1252([]byte{b}); got != string(runes[i]) {
				t.Errorf("0x%02X = %q, want %q", b, got, string(runes[i]))
			}
		})
	}
	for b := 0xA0; b <= 0xFF; b += 0x0F {
		t.Run(fmt.Sprintf("%02X", b), func(t *testing.T) {
			if got := decodeWindows1252([]byte{byte(b)}); got != string(rune(b)) {
				t.Errorf("0x%02X = %q", b, got)
			}
		})
	}
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	if got := decodeWindows1252(all); !utf8.ValidString(got) || utf8.RuneCountInString(got) != 256 {
		t.Errorf("all bytes: %d runes", utf8.RuneCountInString(got))
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name, in string
		want     rune
	}{
		{"comma", "a,b,c\n1,2,3\n", ','},
		{"semicolon", "a;b;c\n1;2;3\n", ';'},
		{"tab", "a\tb\n1\t2\n", '\t'},
		{"pipe", "a|b|c\n1|2|3\n", '|'},
		{"single column", "a\nb\nc\n", 0},
		{"empty", "", 0},
		{"decimal commas in semicolon file", "1,5;2,5;3,5\n4,5;5,5;6,5\n7;8;9\n", ';'},
		{"semicolons in quotes", "\"a;b\",c\n\"d;e\",f\n\"g;h\",i\n", ','},
		{"commas in quotes", "\"a,b\";c\n\"d,e\";f\n", ';'},
		{"commas in quoted text tab", "\"x, y, z\"\t1\n\"p, q\"\t2\n", '\t'},
		{"text with commas tab", "name\tdescription\nA\tred, green, blue\nB\tone, two\n", '\t'},
		{"consistent beats more", "a,b;c\nd,e;f\ng,h;i;j\n", ','},
		{"semicolon wins tie", "a,b;c;d\ne,f;g;h\n", ';'},
		{"semicolon wins tie with fewer fields", "a,b,c;d\ne,f,g;h\n", ';'},
		{"decimal commas ragged", "1,5;2,5\n3;4\n", ';'},
		{"header and ragged", "a,b,c\n1,2\n3,4\n5,6\n", ','},
		{"blank lines ignored", "a;b\n\n\nc;d\n\n", ';'},
		{"quoted newlines", "\"a\nb;c\",d\n\"e\",f\n", ','},
		{"trailing delimiters", "a;b;\nc;d;\n", ';'},
		{"pipe with commas in text", "id|text\n1|a, b\n2|c, d, e\n", '|'},
		{"one line", "a;b;c", ';'},
		{"tab beats space", "a b\tc d\ne f\tg h\n", '\t'},
		{"sentence with comma", "Hello, world\n", ','},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Detect(tt.in); got != tt.want {
				t.Errorf("Detect = %q, want %q", got, tt.want)
			}
		})
	}
	// Detection looks at the first records only.
	t.Run("first records", func(t *testing.T) {
		in := strings.Repeat("a;b\n", 60) + strings.Repeat("a,b,c,d\n", 200)
		if got := Detect(in); got != ';' {
			t.Errorf("Detect = %q", got)
		}
	})
}

func TestDefaultParse(t *testing.T) {
	tests := []struct {
		in   string
		kind sheet.Kind
		want string
	}{
		{"0", sheet.Number, "0"}, {"1", sheet.Number, "1"}, {"-1", sheet.Number, "-1"}, {"3.14", sheet.Number, "3.14"},
		{"-0.5", sheet.Number, "-0.5"}, {".5", sheet.Number, "0.5"}, {"5.", sheet.Number, "5"}, {"1.50", sheet.Number, "1.5"},
		{"1e3", sheet.Number, "1000"}, {"1E-3", sheet.Number, "0.001"}, {"-0", sheet.Number, "0"},
		{"123456789012345", sheet.Number, "123456789012345"}, {"0.000000000000001", sheet.Number, "1E-15"},
		{"999999999999999", sheet.Number, "999999999999999"}, {" 7", sheet.Number, "7"}, {"7 ", sheet.Number, "7"},
		{"1.234567890123450", sheet.Number, "1.23456789012345"},
		{"007", sheet.Text, "007"}, {"00", sheet.Text, "00"}, {"00.5", sheet.Text, "00.5"}, {"-007", sheet.Text, "-007"},
		{"+1", sheet.Text, "+1"}, {"+31612345678", sheet.Text, "+31612345678"}, {"1234567890123456", sheet.Text, "1234567890123456"},
		{"4111111111111111", sheet.Text, "4111111111111111"}, {"12345678901234567890", sheet.Text, "12345678901234567890"},
		{"1.2345678901234567", sheet.Text, "1.2345678901234567"},
		{"1,5", sheet.Text, "1,5"}, {"1 000", sheet.Text, "1 000"}, {"1.2.3", sheet.Text, "1.2.3"}, {"--1", sheet.Text, "--1"},
		{"1e", sheet.Text, "1e"}, {"e5", sheet.Text, "e5"}, {"Inf", sheet.Text, "Inf"}, {"NaN", sheet.Text, "NaN"},
		{"0x1F", sheet.Text, "0x1F"}, {"1_000", sheet.Text, "1_000"}, {"1e999", sheet.Text, "1e999"},
		{"12%", sheet.Text, "12%"}, {"$5", sheet.Text, "$5"}, {"€ 5", sheet.Text, "€ 5"}, {"2024-01-15", sheet.Text, "2024-01-15"},
		{"=1+1", sheet.Text, "=1+1"}, {"-", sheet.Text, "-"}, {".", sheet.Text, "."}, {"abc", sheet.Text, "abc"},
		{"TRUE", sheet.Text, "TRUE"}, {"#N/A", sheet.Text, "#N/A"}, {"１２", sheet.Text, "１２"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			v, f := DefaultParse(tt.in)
			if v.Kind != tt.kind || v.String() != tt.want || f != "" {
				t.Errorf("DefaultParse(%q) = %v %q %q, want %v %q", tt.in, v.Kind, v.String(), f, tt.kind, tt.want)
			}
		})
	}
}

func TestParseHook(t *testing.T) {
	wb := sheet.New()
	parse := func(f string) (sheet.Value, string) {
		switch {
		case strings.HasSuffix(f, "%"):
			n, _ := sheet.ParseNumber(strings.TrimSuffix(f, "%"))
			return sheet.Num(n / 100), "0%"
		case f == "skip":
			return sheet.Value{}, ""
		case f == "yes":
			return sheet.Boolean(true), ""
		}
		return DefaultParse(f)
	}
	s, _, err := Read([]byte("50%,skip,yes,7\r\n12.5%"), Options{Parse: parse, Workbook: wb})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cells(s), "A1=n:0.5 C1=b:TRUE D1=n:7 A2=n:0.125"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, a := range []sheet.Addr{{}, {Row: 1}} {
		if f := wb.CellStyle(s, a).NumFmt; f != "0%" {
			t.Errorf("%s format %q", a, f)
		}
	}
	if st := s.Cell(sheet.Addr{Col: 3}).Style; st != 0 {
		t.Errorf("D1 style %d", st)
	}
	// Without a workbook the formats are dropped.
	s, _, _ = Read([]byte("50%"), Options{Parse: parse})
	if c := s.Cell(sheet.Addr{}); c.Style != 0 || c.Value.Num != 0.5 {
		t.Errorf("without workbook: %+v", c)
	}
	// Parse sees fields as they are.
	var seen []string
	Read([]byte(`" a ",b""c,"x""y"`), Options{Parse: func(f string) (sheet.Value, string) { seen = append(seen, f); return sheet.Str(f), "" }})
	if got := strings.Join(seen, "|"); got != ` a |b""c|x"y` {
		t.Errorf("Parse saw %q", got)
	}
}

func TestTruncated(t *testing.T) {
	t.Run("columns", func(t *testing.T) {
		in := strings.Repeat("x,", sheet.MaxCols+5) + "\r\nend"
		s, info, err := Read([]byte(in), Options{})
		if !errors.Is(err, ErrTruncated) {
			t.Fatalf("err = %v", err)
		}
		if _, cols := s.Used(); cols != sheet.MaxCols {
			t.Errorf("%d columns", cols)
		}
		if info.Cols != sheet.MaxCols+6 || s.Value(sheet.Addr{Row: 1}).Str != "end" {
			t.Errorf("info %+v", info)
		}
	})
	t.Run("rows", func(t *testing.T) {
		if testing.Short() {
			t.Skip("a million rows")
		}
		in := strings.Repeat("1\n", sheet.MaxRows+3)
		s, info, err := Read([]byte(in), Options{Parse: textOnly})
		if !errors.Is(err, ErrTruncated) {
			t.Fatalf("err = %v", err)
		}
		if rows, _ := s.Used(); rows != sheet.MaxRows || info.Rows != sheet.MaxRows+3 {
			t.Errorf("%d rows, info %+v", rows, info)
		}
	})
}
