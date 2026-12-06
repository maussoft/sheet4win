package csvio

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// grid makes a sheet from rows of cells: "" is no cell, a leading "#"
// a number.
func grid(rows ...[]string) *sheet.Sheet {
	s := sheet.NewSheet("Sheet1")
	for r, row := range rows {
		for c, f := range row {
			a := sheet.Addr{Row: r, Col: c}
			switch {
			case f == "":
			case strings.HasPrefix(f, "#") && len(f) > 1:
				n, _ := sheet.ParseNumber(f[1:])
				s.SetValue(a, sheet.Num(n))
			default:
				s.SetValue(a, sheet.Str(f))
			}
		}
	}
	return s
}

func TestWrite(t *testing.T) {
	tests := []struct {
		name string
		s    *sheet.Sheet
		opts WriteOptions
		want string
	}{
		{"empty", grid(), WriteOptions{}, ""},
		{"one cell", grid([]string{"a"}), WriteOptions{}, "a\r\n"},
		{"row", grid([]string{"a", "b", "c"}), WriteOptions{}, "a,b,c\r\n"},
		{"numbers", grid([]string{"#1", "#-2.5", "#1e20", "#0.1", "#123456789012345678"}), WriteOptions{}, "1,-2.5,1E+20,0.1,1.23456789012346E+17\r\n"},
		{"rectangular", grid([]string{"a", "b", "c"}, []string{"d"}), WriteOptions{}, "a,b,c\r\nd,,\r\n"},
		{"empty row inside", grid([]string{"a", "b"}, nil, []string{"c"}), WriteOptions{}, "a,b\r\n,\r\nc,\r\n"},
		{"leading empty cells", grid([]string{"", "", "x"}), WriteOptions{}, ",,x\r\n"},
		{"starts at B2", grid(nil, []string{"", "x"}), WriteOptions{}, ",\r\n,x\r\n"},
		{"quote delimiter", grid([]string{"a,b", "c"}), WriteOptions{}, "\"a,b\",c\r\n"},
		{"quote quotes", grid([]string{`say "hi"`}), WriteOptions{}, "\"say \"\"hi\"\"\"\r\n"},
		{"quote lone quote", grid([]string{`"`}), WriteOptions{}, "\"\"\"\"\r\n"},
		{"quote LF", grid([]string{"a\nb"}), WriteOptions{}, "\"a\nb\"\r\n"},
		{"quote CR", grid([]string{"a\rb"}), WriteOptions{}, "\"a\rb\"\r\n"},
		{"quote leading space", grid([]string{" a"}), WriteOptions{}, "\" a\"\r\n"},
		{"quote trailing space", grid([]string{"a "}), WriteOptions{}, "\"a \"\r\n"},
		{"quote leading tab", grid([]string{"\ta"}), WriteOptions{}, "\"\ta\"\r\n"},
		{"inner space not quoted", grid([]string{"a b"}), WriteOptions{}, "a b\r\n"},
		{"semicolon not quoted with comma", grid([]string{"a;b"}), WriteOptions{}, "a;b\r\n"},
		{"semicolon delimiter", grid([]string{"a;b", "1,5"}), WriteOptions{Delimiter: ';'}, "\"a;b\";1,5\r\n"},
		{"tab delimiter", grid([]string{"a\tb", "c"}), WriteOptions{Delimiter: '\t'}, "\"a\tb\"\tc\r\n"},
		{"pipe delimiter", grid([]string{"a|b", "c"}), WriteOptions{Delimiter: '|'}, "\"a|b\"|c\r\n"},
		{"multibyte delimiter", grid([]string{"a", "b§c"}), WriteOptions{Delimiter: '§'}, "a§\"b§c\"\r\n"},
		{"LF", grid([]string{"a"}, []string{"b"}), WriteOptions{LineEnding: "\n"}, "a\nb\n"},
		{"BOM", grid([]string{"é"}), WriteOptions{BOM: true}, "\uFEFFé\r\n"},
		{"BOM empty", grid(), WriteOptions{BOM: true}, "\uFEFF"},
		{"sep= protected", grid([]string{"sep=;"}), WriteOptions{}, "\"sep=;\"\r\n"},
		{"sep= elsewhere", grid([]string{"a", "sep=;"}), WriteOptions{}, "a,sep=;\r\n"},
		{"formula text not quoted", grid([]string{"=SUM(A1)"}), WriteOptions{}, "=SUM(A1)\r\n"},
		{"unicode", grid([]string{"中文", "🎉"}), WriteOptions{}, "中文,🎉\r\n"},
		{"BOM character first", grid([]string{"\uFEFFx", "\uFEFFy"}), WriteOptions{}, "\"\uFEFFx\",\uFEFFy\r\n"},
		{"NUL dropped", grid([]string{"a\x00b", "\x00"}), WriteOptions{}, "ab,\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(Write(tt.s, tt.opts)); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestWriteValues(t *testing.T) {
	s := sheet.NewSheet("S")
	s.SetValue(sheet.Addr{}, sheet.Boolean(true))
	s.SetValue(sheet.Addr{Col: 1}, sheet.Boolean(false))
	s.SetValue(sheet.Addr{Col: 2}, sheet.Err(sheet.ErrDiv0))
	s.Set(sheet.Addr{Col: 3}, &sheet.Cell{Formula: "1+1", Value: sheet.Num(2)})
	s.Set(sheet.Addr{Col: 4}, &sheet.Cell{Formula: `"a"&","`, Value: sheet.Str("a,")})
	s.Set(sheet.Addr{Col: 5}, &sheet.Cell{Formula: "NOW()"})
	s.Set(sheet.Addr{Col: 6}, &sheet.Cell{Style: 3}) // styled empty: not part of the used range
	if got, want := string(Write(s, WriteOptions{})), "TRUE,FALSE,#DIV/0!,2,\"a,\",\r\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// Format decides the text, and is quoted as needed.
	format := func(c sheet.Cell) string {
		if c.Value.Kind == sheet.Number {
			return fmt.Sprintf("%.2f", c.Value.Num)
		}
		return strings.ToUpper(c.Value.String())
	}
	s = grid([]string{"#1.5", "x y", "#1000"})
	if got, want := string(Write(s, WriteOptions{Format: format, Delimiter: ';'})), "1.50;X Y;1000.00\r\n"; got != want {
		t.Errorf("Format: got %q, want %q", got, want)
	}
	if got, want := string(Write(s, WriteOptions{Format: func(sheet.Cell) string { return " padded" }})), "\" padded\",\" padded\",\" padded\"\r\n"; got != want {
		t.Errorf("Format quoting: got %q, want %q", got, want)
	}
}

// TestWriteReadBack reads what Write writes, for every quirk of
// TestWrite with text values. CRLF and CR in text come back as LF.
func TestWriteReadBack(t *testing.T) {
	texts := []string{"plain", "a,b", "a;b", "a\tb", "a|b", `"`, `""`, `a"b`, `"a"`, "a\nb", "a\r\nb", "a\rb", "\n", " ", "  x  ",
		"\tx", "sep=;", "=1+1", "007", "日本", "🎉", "end\""}
	for _, d := range []rune{',', ';', '\t', '|'} {
		for i, txt := range texts {
			t.Run(fmt.Sprintf("%q/%d", d, i), func(t *testing.T) {
				s := sheet.NewSheet("Sheet1")
				s.SetValue(sheet.Addr{}, sheet.Str(txt))
				s.SetValue(sheet.Addr{Col: 1}, sheet.Str("next"))
				s.SetValue(sheet.Addr{Row: 1}, sheet.Str("row2"))
				data := Write(s, WriteOptions{Delimiter: d})
				back, _, err := Read(data, Options{Delimiter: d, Parse: textOnly})
				if err != nil {
					t.Fatal(err)
				}
				want := sheet.NewSheet("Sheet1")
				s.Each(func(a sheet.Addr, c *sheet.Cell) {
					want.SetValue(a, sheet.Str(lineBreaks.Replace(c.Value.Str)))
				})
				if got, want := cells(back), cells(want); got != want {
					t.Errorf("wrote %q, read %q, want %q", data, got, want)
				}
			})
		}
	}
}

// randomSheet makes a sheet of random text and numbers.
func randomSheet(r *rand.Rand) *sheet.Sheet {
	alphabet := []rune("abcXYZ 0129.,;|\t\"'\r\n=+-éß中🎉")
	s := sheet.NewSheet("Sheet1")
	rows, cols := r.Intn(12)+1, r.Intn(8)+1
	for i := r.Intn(rows*cols + 1); i > 0; i-- {
		a := sheet.Addr{Row: r.Intn(rows), Col: r.Intn(cols)}
		if r.Intn(3) == 0 {
			s.SetValue(a, sheet.Num(math.Round(r.NormFloat64()*1e6)/1e3))
			continue
		}
		var b strings.Builder
		for j := r.Intn(12) + 1; j > 0; j-- {
			b.WriteRune(alphabet[r.Intn(len(alphabet))])
		}
		s.SetValue(a, sheet.Str(b.String()))
	}
	return s
}

// TestRandomRoundTrip writes random sheets and reads them back: with a
// Parse that keeps text, every cell comes back as written (CRLF and CR as LF).
func TestRandomRoundTrip(t *testing.T) {
	for seed := int64(0); seed < 150; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(seed))
			s := randomSheet(r)
			d := Delimiters[r.Intn(len(Delimiters))]
			opts := WriteOptions{Delimiter: d, BOM: r.Intn(2) == 0, LineEnding: []string{"\r\n", "\n"}[r.Intn(2)]}
			data := Write(s, opts)
			back, info, err := Read(data, Options{Delimiter: d, Parse: textOnly})
			if err != nil {
				t.Fatal(err)
			}
			want := sheet.NewSheet("Sheet1")
			s.Each(func(a sheet.Addr, c *sheet.Cell) {
				if txt := c.Value.String(); txt != "" {
					want.SetValue(a, sheet.Str(lineBreaks.Replace(txt)))
				}
			})
			if got, w := cells(back), cells(want); got != w {
				t.Errorf("wrote %q\nread %q\nwant %q", data, got, w)
			}
			if wantEnc := map[bool]string{true: UTF8BOM, false: UTF8}[opts.BOM]; info.Encoding != wantEnc {
				t.Errorf("encoding %s, want %s", info.Encoding, wantEnc)
			}
			// With the default Parse numbers come back as numbers.
			back, _, _ = Read(data, Options{Delimiter: d})
			s.Each(func(a sheet.Addr, c *sheet.Cell) {
				if c.Value.Kind == sheet.Number && !back.Value(a).Equal(c.Value) {
					t.Errorf("%s: %s, want %v", a, back.Value(a).String(), c.Value.Num)
				}
			})
		})
	}
}

// FuzzRead checks that Read never panics and that after one round of
// Read and Write the output is stable.
func FuzzRead(f *testing.F) {
	for _, seed := range []string{"a,b\r\n1,2", "\"a\"\"b\",\"c\nd\"", "sep=;\na;b", "\xEF\xBB\xBFx", "\xFF\xFEa\x00", "caf\xe9",
		"\"unterminated", "a\"b,c", ",,,\n\n\n", " 007,+1,1e5", "1,5;2,5\n3,5;4,5"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s, _, err := Read(data, Options{})
		if err != nil && s == nil {
			return
		}
		w1 := Write(s, WriteOptions{})
		s2, _, err := Read(w1, Options{Delimiter: ','})
		if err != nil {
			t.Fatalf("read back: %v", err)
		}
		w2 := Write(s2, WriteOptions{})
		if !bytes.Equal(w1, w2) {
			t.Fatalf("not stable:\n%q\n%q", w1, w2)
		}
	})
}
