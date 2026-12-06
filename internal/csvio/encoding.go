package csvio

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// The encodings Read recognises, as reported in Info.Encoding.
const (
	UTF8        = "utf-8"
	UTF8BOM     = "utf-8-bom"
	UTF16LE     = "utf-16le"
	UTF16BE     = "utf-16be"
	Windows1252 = "windows-1252"
)

// cp1252 maps the bytes 0x80 to 0x9F of Windows-1252 to Unicode. The five
// bytes that code page leaves undefined (0x81, 0x8D, 0x8F, 0x90 and 0x9D)
// become the C1 control characters of the same value, as Windows'
// MultiByteToWideChar does. The bytes 0xA0 to 0xFF are those of Latin-1.
var cp1252 = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, // 80-87
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F, // 88-8F
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, // 90-97
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178, // 98-9F
}

// decodeWindows1252 converts Windows-1252 text to UTF-8.
func decodeWindows1252(data []byte) string {
	var b strings.Builder
	b.Grow(len(data) + len(data)/8)
	for _, c := range data {
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case c < 0xA0:
			b.WriteRune(cp1252[c-0x80])
		default:
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}

// decodeUTF16 converts UTF-16 without its byte order mark to UTF-8. An odd
// last byte is dropped; unpaired surrogates become U+FFFD.
func decodeUTF16(data []byte, bigEndian bool) string {
	units := make([]uint16, len(data)/2)
	for i := range units {
		if bigEndian {
			units[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
		} else {
			units[i] = uint16(data[2*i+1])<<8 | uint16(data[2*i])
		}
	}
	return string(utf16.Decode(units))
}

// looksUTF16 guesses whether data without a byte order mark is UTF-16 by
// the zero bytes that ASCII text has in every other position. It returns
// the encoding or "".
func looksUTF16(data []byte) string {
	n := min(len(data), 4096) &^ 1
	if n < 4 {
		return ""
	}
	var even, odd int
	for i := 0; i < n; i += 2 {
		if data[i] == 0 {
			even++
		}
		if data[i+1] == 0 {
			odd++
		}
	}
	pairs := n / 2
	switch {
	case odd*10 >= pairs*7 && even*10 < pairs:
		return UTF16LE
	case even*10 >= pairs*7 && odd*10 < pairs:
		return UTF16BE
	}
	return ""
}

// decode converts a file to UTF-8 text and reports its encoding: a byte
// order mark decides first, then UTF-16 without one, then valid UTF-8, and
// anything else is read as Windows-1252, the code page of Excel on western
// Windows.
func decode(data []byte) (string, string) {
	switch {
	case len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF:
		// The mark says UTF-8: bytes that are not become U+FFFD.
		return strings.ToValidUTF8(string(data[3:]), "\uFFFD"), UTF8BOM
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		return decodeUTF16(data[2:], false), UTF16LE
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		return decodeUTF16(data[2:], true), UTF16BE
	}
	if enc := looksUTF16(data); enc != "" {
		return decodeUTF16(data, enc == UTF16BE), enc
	}
	if utf8.Valid(data) {
		return string(data), UTF8
	}
	return decodeWindows1252(data), Windows1252
}
