package formula

import (
	"math"
	"slices"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// optInt and optBool read an argument that may be left out.
func (c *ctx) optInt(args []val, i, def int) (int, *sheet.Value) {
	if i >= len(args) || isMissing(args[i]) {
		return def, nil
	}
	return c.intOf(args[i])
}

func (c *ctx) optBool(args []val, i int, def bool) (bool, *sheet.Value) {
	if i >= len(args) || isMissing(args[i]) {
		return def, nil
	}
	return c.boolOf(args[i])
}

// pick makes an array of the given rows and columns of a.
func pick(a *array, rows, cols []int) val {
	if len(rows) == 0 || len(cols) == 0 {
		return errv(sheet.ErrCalc)
	}
	out := newArray(len(rows), len(cols))
	for i, r := range rows {
		for j, col := range cols {
			out.set(i, j, emptyToZero(a.at(r, col)))
		}
	}
	return arrVal(out)
}

func span(from, to int) []int {
	var out []int
	for i := from; i < to; i++ {
		out = append(out, i)
	}
	return out
}

func init() {
	choose := func(byCol bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			if args[0].isErr() {
				return args[0]
			}
			a := c.toArray(args[0])
			n := a.rows
			if byCol {
				n = a.cols
			}
			var idx []int
			for _, arg := range args[1:] {
				for _, v := range c.values(arg) {
					f, err := toNum(v)
					if err != nil {
						return scalar(*err)
					}
					i := int(math.Trunc(f))
					if i < 0 {
						i += n + 1
					}
					if i < 1 || i > n {
						return errv(sheet.ErrValue)
					}
					idx = append(idx, i-1)
				}
			}
			if byCol {
				return pick(a, span(0, a.rows), idx)
			}
			return pick(a, idx, span(0, a.cols))
		}
	}
	reg("CHOOSECOLS", 2, -1, choose(true))
	reg("CHOOSEROWS", 2, -1, choose(false))
	cut := func(drop bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			if args[0].isErr() {
				return args[0]
			}
			a := c.toArray(args[0])
			idx := [2][]int{span(0, a.rows), span(0, a.cols)}
			for k := range 2 {
				if k+1 >= len(args) || isMissing(args[k+1]) {
					continue
				}
				n, err := c.intOf(args[k+1])
				if err != nil {
					return scalar(*err)
				}
				size := len(idx[k])
				m := min(max(n, -n), size)
				switch {
				case drop && n >= 0:
					idx[k] = idx[k][m:]
				case drop:
					idx[k] = idx[k][:size-m]
				case n >= 0:
					idx[k] = idx[k][:m]
				default:
					idx[k] = idx[k][size-m:]
				}
			}
			return pick(a, idx[0], idx[1])
		}
	}
	reg("TAKE", 2, 3, cut(false))
	reg("DROP", 2, 3, cut(true))
	reg("EXPAND", 2, 4, func(c *ctx, args []val) val {
		if args[0].isErr() {
			return args[0]
		}
		a := c.toArray(args[0])
		rows, err := c.optInt(args, 1, a.rows)
		if err != nil {
			return scalar(*err)
		}
		cols, err := c.optInt(args, 2, a.cols)
		if err != nil {
			return scalar(*err)
		}
		if rows < a.rows || cols < a.cols {
			return errv(sheet.ErrValue)
		}
		if !validSize(rows, cols) {
			return errv(sheet.ErrNum)
		}
		pad := sheet.Err(sheet.ErrNA)
		if len(args) > 3 && !isMissing(args[3]) {
			pad = c.scalarOf(args[3])
		}
		out := newArray(rows, cols)
		for r := range rows {
			for col := range cols {
				v := pad
				if r < a.rows && col < a.cols {
					v = emptyToZero(a.at(r, col))
				}
				out.set(r, col, v)
			}
		}
		return arrVal(out)
	})
	stack := func(down bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			rows, cols := 0, 0
			var arrs []*array
			for _, v := range args {
				a := c.toArray(v)
				arrs = append(arrs, a)
				if down {
					rows, cols = rows+a.rows, max(cols, a.cols)
				} else {
					rows, cols = max(rows, a.rows), cols+a.cols
				}
			}
			if !validSize(rows, cols) {
				return errv(sheet.ErrNum)
			}
			out := newArray(rows, cols)
			for i := range out.v {
				out.v[i] = sheet.Err(sheet.ErrNA)
			}
			at := 0
			for _, a := range arrs {
				for r := range a.rows {
					for col := range a.cols {
						if down {
							out.set(at+r, col, emptyToZero(a.at(r, col)))
						} else {
							out.set(r, at+col, emptyToZero(a.at(r, col)))
						}
					}
				}
				if down {
					at += a.rows
				} else {
					at += a.cols
				}
			}
			return arrVal(out)
		}
	}
	reg("VSTACK", 1, -1, stack(true))
	reg("HSTACK", 1, -1, stack(false))
	flat := func(col bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			if args[0].isErr() && len(args) == 1 {
				return args[0]
			}
			a := c.toArray(args[0])
			ignore, err := c.optInt(args, 1, 0)
			if err != nil {
				return scalar(*err)
			}
			byCol, err := c.optBool(args, 2, false)
			if err != nil {
				return scalar(*err)
			}
			if ignore < 0 || ignore > 3 {
				return errv(sheet.ErrValue)
			}
			var vs []sheet.Value
			for i := range a.v {
				v := a.v[i]
				if byCol {
					v = a.at(i%a.rows, i/a.rows)
				}
				if v.Kind == sheet.Empty && ignore&1 != 0 || v.IsError() && ignore&2 != 0 {
					continue
				}
				vs = append(vs, emptyToZero(v))
			}
			if len(vs) == 0 {
				return errv(sheet.ErrCalc)
			}
			out := newArray(1, len(vs))
			if col {
				out = newArray(len(vs), 1)
			}
			copy(out.v, vs)
			return arrVal(out)
		}
	}
	reg("TOCOL", 1, 3, flat(true))
	reg("TOROW", 1, 3, flat(false))
	wrap := func(rows bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			if args[0].isErr() {
				return args[0]
			}
			list, ok := c.vector(args[0])
			if !ok {
				return errv(sheet.ErrValue)
			}
			n, err := c.intOf(args[1])
			if err != nil {
				return scalar(*err)
			}
			if n < 1 {
				return errv(sheet.ErrNum)
			}
			pad := sheet.Err(sheet.ErrNA)
			if len(args) > 2 && !isMissing(args[2]) {
				pad = c.scalarOf(args[2])
			}
			lines := (len(list) + n - 1) / n
			if !validSize(lines, n) {
				return errv(sheet.ErrNum)
			}
			out := newArray(n, lines)
			if rows {
				out = newArray(lines, n)
			}
			for i := range lines * n {
				v := pad
				if i < len(list) {
					v = emptyToZero(list[i])
				}
				if rows {
					out.set(i/n, i%n, v)
				} else {
					out.set(i%n, i/n, v)
				}
			}
			return arrVal(out)
		}
	}
	reg("WRAPROWS", 2, 3, wrap(true))
	reg("WRAPCOLS", 2, 3, wrap(false))
	reg("RANDARRAY", 0, 5, func(c *ctx, args []val) val {
		x, err := optNums(c, args, []float64{1, 1, 0, 1, 0})
		if err != nil {
			return scalar(*err)
		}
		rows, cols, lo, hi, whole := int(x[0]), int(x[1]), x[2], x[3], x[4] != 0
		if !validSize(rows, cols) || lo > hi || whole && (lo != math.Trunc(lo) || hi != math.Trunc(hi)) {
			return errv(sheet.ErrValue)
		}
		out := newArray(rows, cols)
		for i := range out.v {
			if whole {
				out.v[i] = sheet.Num(lo + math.Floor(c.e.Rand()*(hi-lo+1)))
			} else {
				out.v[i] = sheet.Num(lo + c.e.Rand()*(hi-lo))
			}
		}
		return arrVal(out)
	})
	reg("TRIMRANGE", 1, 3, func(c *ctx, args []val) val {
		if args[0].kind != vRef {
			return args[0]
		}
		var mode [2]int
		for i := range mode {
			m, err := c.optInt(args, i+1, 3)
			if err != nil {
				return scalar(*err)
			}
			if m < 0 || m > 3 {
				return errv(sheet.ErrValue)
			}
			mode[i] = m
		}
		s, r := args[0].ref.sh, args[0].ref.r
		used, any := sheet.Range{}, false
		for _, a := range s.ShownAddrs() {
			if cell := s.Shown(a); !r.Contains(a) || cell.Value.Kind == sheet.Empty && cell.Formula == "" {
				continue
			}
			if !any {
				used, any = sheet.Range{From: a, To: a}, true
				continue
			}
			used.From.Row, used.From.Col = min(used.From.Row, a.Row), min(used.From.Col, a.Col)
			used.To.Row, used.To.Col = max(used.To.Row, a.Row), max(used.To.Col, a.Col)
		}
		if !any {
			return errv(sheet.ErrRef)
		}
		if mode[0]&1 != 0 {
			r.From.Row = used.From.Row
		}
		if mode[0]&2 != 0 {
			r.To.Row = used.To.Row
		}
		if mode[1]&1 != 0 {
			r.From.Col = used.From.Col
		}
		if mode[1]&2 != 0 {
			r.To.Col = used.To.Col
		}
		return refv(s, r)
	})
	reg("SINGLE", 1, 1, func(c *ctx, args []val) val { return scalar(c.scalarOf(args[0])) }) // the @ operator
	reg("PERCENTOF", 2, 2, func(c *ctx, args []val) val {
		part, err := c.collect(args[:1], false)
		if err != nil {
			return scalar(*err)
		}
		all, err := c.collect(args[1:], false)
		if err != nil {
			return scalar(*err)
		}
		if sum(all) == 0 {
			return errv(sheet.ErrDiv0)
		}
		return numOK(sum(part) / sum(all))
	})

	// ---- arrays and text ----
	quoted := func(v sheet.Value, strict bool) string {
		if strict && v.Kind == sheet.Text {
			return `"` + strings.ReplaceAll(v.Str, `"`, `""`) + `"`
		}
		return v.String()
	}
	reg("VALUETOTEXT", 1, 2, func(c *ctx, args []val) val {
		f, err := c.optInt(args, 1, 0)
		if err != nil {
			return scalar(*err)
		}
		if f != 0 && f != 1 {
			return errv(sheet.ErrValue)
		}
		return c.mapArgs(args[:1], func(v []sheet.Value) sheet.Value { return sheet.Str(quoted(v[0], f == 1)) })
	})
	reg("ARRAYTOTEXT", 1, 2, func(c *ctx, args []val) val {
		f, err := c.optInt(args, 1, 0)
		if err != nil {
			return scalar(*err)
		}
		if f != 0 && f != 1 {
			return errv(sheet.ErrValue)
		}
		a := c.toArray(args[0])
		var b strings.Builder
		for i, v := range a.v {
			switch {
			case i == 0:
			case f == 0:
				b.WriteString(", ")
			case i%a.cols == 0:
				b.WriteString(";")
			default:
				b.WriteString(",")
			}
			b.WriteString(quoted(v, f == 1))
		}
		if f == 1 {
			return str("{" + b.String() + "}")
		}
		return str(b.String())
	})
	reg("TEXTSPLIT", 2, 6, func(c *ctx, args []val) val {
		text, err := c.strOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		delims := func(i int) []string {
			var out []string
			if i < len(args) && !isMissing(args[i]) {
				for _, v := range c.values(args[i]) {
					out = append(out, toStr(v))
				}
			}
			return out
		}
		colD, rowD := delims(1), delims(2)
		if len(colD) == 0 && len(rowD) == 0 || slices.Contains(colD, "") || slices.Contains(rowD, "") {
			return errv(sheet.ErrValue)
		}
		skip, err := c.optBool(args, 3, false)
		if err != nil {
			return scalar(*err)
		}
		fold, err := c.optInt(args, 4, 0)
		if err != nil {
			return scalar(*err)
		}
		pad := sheet.Err(sheet.ErrNA)
		if len(args) > 5 && !isMissing(args[5]) {
			pad = c.scalarOf(args[5])
		}
		split := func(s string, ds []string) []string {
			var out []string
			start := 0
			for i := 0; i < len(s) && len(ds) > 0; {
				n := delimAt(s, i, ds, fold == 1)
				if n == 0 {
					i++
					continue
				}
				out = append(out, s[start:i])
				i += n
				start = i
			}
			out = append(out, s[start:])
			if skip {
				out = slices.DeleteFunc(out, func(s string) bool { return s == "" })
			}
			return out
		}
		var rows [][]string
		width := 0
		for _, line := range split(text, rowD) {
			row := split(line, colD)
			rows = append(rows, row)
			width = max(width, len(row))
		}
		if len(rows) == 0 || width == 0 {
			return errv(sheet.ErrCalc)
		}
		out := newArray(len(rows), width)
		for i, row := range rows {
			for j := range width {
				out.set(i, j, pad)
				if j < len(row) {
					out.set(i, j, sheet.Str(row[j]))
				}
			}
		}
		return arrVal(out)
	})
}
