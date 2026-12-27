package formula

import (
	"math"
	"net/url"
	"regexp"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// Half width katakana and their full width forms; those with a voiced
// mark follow with the mark.
var (
	halfKana = []rune("｡｢｣､･ｦｧｨｩｪｫｬｭｮｯｰｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄﾅﾆﾇﾈﾉﾊﾋﾌﾍﾎﾏﾐﾑﾒﾓﾔﾕﾖﾗﾘﾙﾚﾛﾜﾝﾞﾟ")
	fullKana = []rune("。「」、・ヲァィゥェォャュョッーアイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワン゛゜")
	toHalf   = map[rune]string{'　': " ", '”': `"`, '’': "'", '‘': "`", '￥': `\`}
	toFull   = map[string]rune{" ": '　', `"`: '”', "'": '’', "`": '‘', `\`: '￥'}
)

func init() {
	for i, h := range halfKana {
		toHalf[fullKana[i]], toFull[string(h)] = string(h), fullKana[i]
	}
	voiced := func(base, full string, mark string) {
		b, f := []rune(base), []rune(full)
		for i := range b {
			toHalf[f[i]], toFull[string(b[i])+mark] = string(b[i])+mark, f[i]
		}
	}
	voiced("ｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄﾊﾋﾌﾍﾎｳ", "ガギグゲゴザジズゼゾダヂヅデドバビブベボヴ", "ﾞ")
	voiced("ﾊﾋﾌﾍﾎ", "パピプペポ", "ﾟ")
	textFn("ASC", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		var b strings.Builder
		for _, r := range s[0] {
			if h, ok := toHalf[r]; ok {
				b.WriteString(h)
			} else if r >= 0xFF01 && r <= 0xFF5E {
				b.WriteRune(r - 0xFEE0)
			} else {
				b.WriteRune(r)
			}
		}
		return sheet.Str(b.String())
	})
	textFn("DBCS", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		var b strings.Builder
		rs := []rune(s[0])
		for i := 0; i < len(rs); i++ {
			if i+1 < len(rs) {
				if f, ok := toFull[string(rs[i:i+2])]; ok {
					b.WriteRune(f)
					i++
					continue
				}
			}
			if f, ok := toFull[string(rs[i])]; ok {
				b.WriteRune(f)
			} else if rs[i] > ' ' && rs[i] <= '~' {
				b.WriteRune(rs[i] + 0xFEE0)
			} else {
				b.WriteRune(rs[i])
			}
		}
		return sheet.Str(b.String())
	})
	textFn("BAHTTEXT", 1, 1, 0, func(_ []string, n []float64, _ int) sheet.Value { return sheet.Str(bahtText(n[0])) })
	textFn("ENCODEURL", 1, 1, 1, func(s []string, _ []float64, _ int) sheet.Value {
		return sheet.Str(strings.ReplaceAll(url.QueryEscape(s[0]), "+", "%20"))
	})

	// ---- regular expressions ----
	// Go has no lookaround and backreferences; formulas with those keep
	// the stored value.
	expr := func(c *ctx, args []val, icase int) (*regexp.Regexp, val, bool) {
		p, err := c.strOf(args[1])
		if err != nil {
			return nil, scalar(*err), false
		}
		fold, err := c.optInt(args, icase, 0)
		if err != nil {
			return nil, scalar(*err), false
		}
		if fold == 1 {
			p = "(?i)" + p
		}
		re, bad := regexp.Compile(p)
		if bad != nil {
			if strings.Contains(p, "(?") || strings.Contains(p, `\`) {
				return nil, c.noName(), false
			}
			return nil, errv(sheet.ErrValue), false
		}
		return re, val{}, true
	}
	reg("REGEXTEST", 2, 3, func(c *ctx, args []val) val {
		re, bad, ok := expr(c, args, 2)
		if !ok {
			return bad
		}
		return c.mapArgs(args[:1], func(v []sheet.Value) sheet.Value {
			if v[0].IsError() {
				return v[0]
			}
			return sheet.Boolean(re.MatchString(toStr(v[0])))
		})
	})
	reg("REGEXEXTRACT", 2, 4, func(c *ctx, args []val) val {
		re, bad, ok := expr(c, args, 3)
		if !ok {
			return bad
		}
		mode, err := c.optInt(args, 2, 0)
		if err != nil {
			return scalar(*err)
		}
		if mode == 0 {
			return c.mapArgs(args[:1], func(v []sheet.Value) sheet.Value {
				if v[0].IsError() {
					return v[0]
				}
				at := re.FindStringIndex(toStr(v[0]))
				if at == nil {
					return sheet.Err(sheet.ErrNA)
				}
				return sheet.Str(toStr(v[0])[at[0]:at[1]])
			})
		}
		text, err := c.strOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		var found []string
		switch mode {
		case 1:
			found = re.FindAllString(text, -1)
		case 2:
			if m := re.FindStringSubmatch(text); len(m) > 1 {
				found = m[1:]
			}
		default:
			return errv(sheet.ErrValue)
		}
		if len(found) == 0 {
			return errv(sheet.ErrNA)
		}
		out := newArray(len(found), 1)
		if mode == 2 {
			out = newArray(1, len(found))
		}
		for i, s := range found {
			out.v[i] = sheet.Str(s)
		}
		return arrVal(out)
	})
	group := mustRegexp(`\$(\d+)`)
	reg("REGEXREPLACE", 3, 5, func(c *ctx, args []val) val {
		re, bad, ok := expr(c, args, 4)
		if !ok {
			return bad
		}
		with, err := c.strOf(args[2])
		if err != nil {
			return scalar(*err)
		}
		with = group.ReplaceAllString(with, "$${$1}")
		n, err := c.optInt(args, 3, 0)
		if err != nil {
			return scalar(*err)
		}
		return c.mapArgs(args[:1], func(v []sheet.Value) sheet.Value {
			if v[0].IsError() {
				return v[0]
			}
			s := toStr(v[0])
			if n == 0 {
				return sheet.Str(re.ReplaceAllString(s, with))
			}
			all := re.FindAllStringSubmatchIndex(s, -1)
			i := n - 1
			if n < 0 {
				i = len(all) + n
			}
			if i < 0 || i >= len(all) {
				return sheet.Str(s)
			}
			m := all[i]
			return sheet.Str(s[:m[0]] + string(re.ExpandString(nil, with, s, m)) + s[m[1]:])
		})
	})

	// ---- information ----
	reg("HYPERLINK", 1, 2, func(c *ctx, args []val) val { return scalar(c.scalarOf(args[len(args)-1])) })
	reg("SHEETS", 0, 1, func(c *ctx, args []val) val {
		if len(args) > 0 {
			if args[0].kind != vRef {
				return errv(sheet.ErrNA)
			}
			return num(1)
		}
		return num(float64(len(c.e.WB.Sheets)))
	})
	reg("SHEET", 0, 1, func(c *ctx, args []val) val {
		s := c.sh
		if len(args) > 0 {
			switch a := args[0]; {
			case a.kind == vRef:
				s = a.ref.sh
			case a.isErr():
				return a
			default:
				if s = c.e.WB.Sheet(toStr(c.scalarOf(a))); s == nil {
					return errv(sheet.ErrNA)
				}
			}
		}
		for i, o := range c.e.WB.Sheets {
			if o == s {
				return num(float64(i + 1))
			}
		}
		return errv(sheet.ErrNA)
	})
	reg("CELL", 1, 2, func(c *ctx, args []val) val {
		what, err := c.strOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		s, at := c.sh, c.at
		if len(args) > 1 {
			if args[1].isErr() {
				return args[1]
			}
			if args[1].kind != vRef {
				return errv(sheet.ErrValue)
			}
			s, at = args[1].ref.sh, args[1].ref.r.From
		}
		switch strings.ToLower(what) {
		case "address":
			a := "$" + sheet.ColName(at.Col) + "$" + itoa(at.Row+1)
			if s != c.sh {
				a = QuoteSheet(s.Name) + "!" + a
			}
			return str(a)
		case "row":
			return num(float64(at.Row + 1))
		case "col":
			return num(float64(at.Col + 1))
		case "contents":
			return scalar(emptyToZero(c.value(s, at)))
		case "type":
			switch v := c.value(s, at); v.Kind {
			case sheet.Empty:
				return str("b")
			case sheet.Text:
				return str("l")
			}
			return str("v")
		}
		return c.noName() // about the format or the file: not known here
	})
	reg("INFO", 1, 1, func(c *ctx, args []val) val {
		what, err := c.strOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		switch strings.ToLower(what) {
		case "numfile":
			return num(float64(len(c.e.WB.Sheets)))
		case "recalc":
			return str("Automatic")
		case "origin":
			return str("$A:$A$1")
		case "system":
			return str("pcdos")
		case "directory", "osversion", "release":
			return c.noName()
		}
		return errv(sheet.ErrValue)
	})
}

// aliases of functions defined in files that come later: the functions on
// bytes count characters, as Excel does outside China, Japan and Korea.
var byteFuncs = map[string]string{"FINDB": "FIND", "LEFTB": "LEFT", "LENB": "LEN", "MIDB": "MID", "REPLACEB": "REPLACE", "RIGHTB": "RIGHT", "SEARCHB": "SEARCH"}

func init() {
	for name, of := range byteFuncs {
		funcs[name] = funcs[of]
	}
}

// bahtText writes an amount in Thai.
func bahtText(f float64) string {
	digits := []string{"", "หนึ่ง", "สอง", "สาม", "สี่", "ห้า", "หก", "เจ็ด", "แปด", "เก้า"}
	places := []string{"", "สิบ", "ร้อย", "พัน", "หมื่น", "แสน"}
	var words func(s string) string
	words = func(s string) string {
		out := ""
		if len(s) > 6 {
			out = words(s[:len(s)-6]) + "ล้าน"
			s = s[len(s)-6:]
		}
		long := out != "" || len(strings.TrimLeft(s, "0")) > 1
		for i, r := range s {
			d, p := int(r-'0'), len(s)-1-i
			switch {
			case d == 0:
			case p == 1 && d == 1:
				out += "สิบ"
			case p == 1 && d == 2:
				out += "ยี่สิบ"
			case p == 0 && d == 1 && long:
				out += "เอ็ด"
			default:
				out += digits[d] + places[p]
			}
		}
		return out
	}
	total := math.Round(math.Abs(f) * 100)
	baht, satang := math.Floor(total/100), math.Mod(total, 100)
	out := ""
	if f < 0 && total > 0 {
		out = "ลบ"
	}
	if baht > 0 {
		out += words(sheet.FormatGeneral(baht)) + "บาท"
	}
	switch {
	case satang > 0:
		out += words(sheet.FormatGeneral(satang)) + "สตางค์"
	case baht > 0:
		out += "ถ้วน"
	default:
		out += "ศูนย์บาทถ้วน"
	}
	return out
}
