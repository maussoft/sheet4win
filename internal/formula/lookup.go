package formula

import (
	"math"
	"slices"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

func init() {
	// ---- logical ----
	regLazy("IF", 1, 3, func(c *ctx, args []Node) val {
		cond := c.eval(args[0])
		if cond.kind != vScalar {
			// IF over an array: element by element.
			var rest []val
			for _, a := range args[1:] {
				rest = append(rest, c.eval(a))
			}
			for len(rest) < 2 {
				rest = append(rest, boolean(false))
			}
			return c.mapArgs(append([]val{cond}, rest...), func(v []sheet.Value) sheet.Value {
				b, err := toBool(v[0])
				if err != nil {
					return *err
				}
				if b {
					return emptyToZero(v[1])
				}
				return emptyToZero(v[2])
			})
		}
		b, err := toBool(cond.v)
		if err != nil {
			return scalar(*err)
		}
		if b {
			if len(args) < 2 {
				return boolean(true)
			}
			return c.eval(args[1])
		}
		if len(args) < 3 {
			return boolean(false)
		}
		return c.eval(args[2])
	})
	regLazy("IFS", 2, -1, func(c *ctx, args []Node) val {
		if len(args)%2 != 0 {
			return errv(sheet.ErrValue)
		}
		for i := 0; i < len(args); i += 2 {
			cond := c.eval(args[i])
			if c.multi(cond) {
				// An array: the conditions from here on for each element.
				vals := []val{cond}
				for _, a := range args[i+1:] {
					vals = append(vals, c.eval(a))
				}
				return c.mapArgs(vals, func(v []sheet.Value) sheet.Value {
					for i := 0; i < len(v); i += 2 {
						b, err := toBool(v[i])
						if err != nil {
							return *err
						}
						if b {
							return emptyToZero(v[i+1])
						}
					}
					return sheet.Err(sheet.ErrNA)
				})
			}
			b, err := toBool(c.scalarOf(cond))
			if err != nil {
				return scalar(*err)
			}
			if b {
				return c.eval(args[i+1])
			}
		}
		return errv(sheet.ErrNA)
	})
	regLazy("IFERROR", 2, 2, func(c *ctx, args []Node) val {
		v := c.eval(args[0])
		if v.kind == vScalar {
			if v.isErr() {
				return c.eval(args[1])
			}
			return v
		}
		alt := c.eval(args[1])
		return c.mapArgs([]val{v, alt}, func(x []sheet.Value) sheet.Value {
			if x[0].IsError() {
				return x[1]
			}
			return x[0]
		})
	})
	regLazy("IFNA", 2, 2, func(c *ctx, args []Node) val {
		v := c.eval(args[0])
		if v.kind == vScalar && v.v.Kind == sheet.Error && v.v.Str == sheet.ErrNA {
			return c.eval(args[1])
		}
		if c.multi(v) {
			a := c.toArray(v)
			if !slices.ContainsFunc(a.v, func(x sheet.Value) bool { return x.Kind == sheet.Error && x.Str == sheet.ErrNA }) {
				return v
			}
			return c.mapArgs([]val{v, c.eval(args[1])}, func(x []sheet.Value) sheet.Value {
				if x[0].Kind == sheet.Error && x[0].Str == sheet.ErrNA {
					return x[1]
				}
				return x[0]
			})
		}
		return v
	})
	regLazy("SWITCH", 3, -1, func(c *ctx, args []Node) val {
		first := c.eval(args[0])
		if c.multi(first) {
			vals := []val{first}
			for _, a := range args[1:] {
				vals = append(vals, c.eval(a))
			}
			return c.mapArgs(vals, func(v []sheet.Value) sheet.Value {
				if v[0].IsError() {
					return v[0]
				}
				rest := v[1:]
				for i := 0; i+1 < len(rest); i += 2 {
					if rest[i].IsError() {
						return rest[i]
					}
					if compare(v[0], rest[i]) == 0 && typeRank(v[0]) == typeRank(rest[i]) {
						return emptyToZero(rest[i+1])
					}
				}
				if len(rest)%2 == 1 {
					return emptyToZero(rest[len(rest)-1])
				}
				return sheet.Err(sheet.ErrNA)
			})
		}
		x := c.scalarOf(first)
		if x.IsError() {
			return scalar(x)
		}
		rest := args[1:]
		for i := 0; i+1 < len(rest); i += 2 {
			v := c.scalarOf(c.eval(rest[i]))
			if v.IsError() {
				return scalar(v)
			}
			if compare(x, v) == 0 && typeRank(x) == typeRank(v) {
				return c.eval(rest[i+1])
			}
		}
		if len(rest)%2 == 1 {
			return c.eval(rest[len(rest)-1])
		}
		return errv(sheet.ErrNA)
	})
	regLazy("CHOOSE", 2, -1, func(c *ctx, args []Node) val {
		idx := c.eval(args[0])
		if idx.kind != vScalar {
			var opts []val
			for _, a := range args[1:] {
				opts = append(opts, c.eval(a))
			}
			return c.mapArgs(append([]val{idx}, opts...), func(v []sheet.Value) sheet.Value {
				f, err := toNum(v[0])
				if err != nil {
					return *err
				}
				i := int(f)
				if i < 1 || i >= len(v) {
					return sheet.Err(sheet.ErrValue)
				}
				return v[i]
			})
		}
		f, err := toNum(idx.v)
		if err != nil {
			return scalar(*err)
		}
		i := int(f)
		if i < 1 || i >= len(args) {
			return errv(sheet.ErrValue)
		}
		return c.eval(args[i])
	})
	logic := func(name string, combine func(acc, b bool) bool, start bool) {
		reg(name, 1, -1, func(c *ctx, args []val) val {
			acc, any := start, false
			if name == "XOR" {
				acc = false
			}
			for _, a := range args {
				var bad *sheet.Value
				visit := func(v sheet.Value, direct bool) {
					switch v.Kind {
					case sheet.Error:
						bad = &v
					case sheet.Number, sheet.Bool:
						acc = combine(acc, v.Num != 0)
						any = true
					case sheet.Text:
						if direct {
							b, err := toBool(v)
							if err != nil {
								bad = err
								return
							}
							acc = combine(acc, b)
							any = true
						}
					case sheet.Empty:
						if direct {
							acc = combine(acc, false)
							any = true
						}
					}
				}
				if a.kind == vScalar {
					visit(a.v, true)
				} else {
					c.each(a, func(v sheet.Value) bool {
						visit(v, false)
						return bad == nil
					})
				}
				if bad != nil {
					return scalar(*bad)
				}
			}
			if !any {
				return errv(sheet.ErrValue)
			}
			return boolean(acc)
		})
	}
	logic("AND", func(acc, b bool) bool { return acc && b }, true)
	logic("OR", func(acc, b bool) bool { return acc || b }, false)
	logic("XOR", func(acc, b bool) bool { return acc != b }, false)
	regScalar("NOT", 1, 1, func(a []sheet.Value) sheet.Value {
		b, err := toBool(a[0])
		if err != nil {
			return *err
		}
		return sheet.Boolean(!b)
	})
	reg("TRUE", 0, 0, func(c *ctx, args []val) val { return boolean(true) })
	reg("FALSE", 0, 0, func(c *ctx, args []val) val { return boolean(false) })

	// ---- information ----
	is := func(name string, f func(v sheet.Value) bool) {
		regScalar(name, 1, 1, func(a []sheet.Value) sheet.Value { return sheet.Boolean(f(a[0])) })
	}
	is("ISBLANK", func(v sheet.Value) bool { return v.Kind == sheet.Empty })
	is("ISNUMBER", func(v sheet.Value) bool { return v.Kind == sheet.Number })
	is("ISTEXT", func(v sheet.Value) bool { return v.Kind == sheet.Text })
	is("ISNONTEXT", func(v sheet.Value) bool { return v.Kind != sheet.Text })
	is("ISLOGICAL", func(v sheet.Value) bool { return v.Kind == sheet.Bool })
	is("ISERROR", func(v sheet.Value) bool { return v.Kind == sheet.Error })
	is("ISERR", func(v sheet.Value) bool { return v.Kind == sheet.Error && v.Str != sheet.ErrNA })
	is("ISNA", func(v sheet.Value) bool { return v.Kind == sheet.Error && v.Str == sheet.ErrNA })
	evenOdd := func(odd bool) func(a []sheet.Value) sheet.Value {
		return func(a []sheet.Value) sheet.Value {
			if a[0].Kind == sheet.Bool {
				return sheet.Err(sheet.ErrValue)
			}
			f, err := toNum(a[0])
			if err != nil {
				return *err
			}
			isOdd := math.Mod(math.Abs(math.Trunc(f)), 2) == 1
			return sheet.Boolean(isOdd == odd)
		}
	}
	regScalar("ISEVEN", 1, 1, evenOdd(false))
	regScalar("ISODD", 1, 1, evenOdd(true))
	reg("ISREF", 1, 1, func(c *ctx, args []val) val { return boolean(args[0].kind == vRef) })
	reg("ISFORMULA", 1, 1, func(c *ctx, args []val) val {
		if args[0].kind != vRef {
			return errv(sheet.ErrValue)
		}
		return c.eachCell(args[0], func(cell *sheet.Cell) sheet.Value { return sheet.Boolean(cell != nil && cell.Formula != "") })
	})
	reg("FORMULATEXT", 1, 1, func(c *ctx, args []val) val {
		if args[0].kind != vRef {
			return errv(sheet.ErrValue)
		}
		return c.eachCell(args[0], func(cell *sheet.Cell) sheet.Value {
			if cell == nil || cell.Formula == "" {
				return sheet.Err(sheet.ErrNA)
			}
			f := cell.Formula
			if cell.Array == sheet.OneValue {
				f = Explicit(f, c.e.WB.Names)
			}
			return sheet.Str("=" + Show(f))
		})
	})
	reg("NA", 0, 0, func(c *ctx, args []val) val { return errv(sheet.ErrNA) })
	regScalar("ERROR.TYPE", 1, 1, func(a []sheet.Value) sheet.Value {
		if a[0].Kind != sheet.Error {
			return sheet.Err(sheet.ErrNA)
		}
		codes := map[string]float64{sheet.ErrNull: 1, sheet.ErrDiv0: 2, sheet.ErrValue: 3, sheet.ErrRef: 4,
			sheet.ErrName: 5, sheet.ErrNum: 6, sheet.ErrNA: 7, "#GETTING_DATA": 8, sheet.ErrSpill: 9, sheet.ErrCalc: 14}
		return sheet.Num(codes[a[0].Str])
	})
	reg("TYPE", 1, 1, func(c *ctx, args []val) val {
		a := args[0]
		if a.kind == vArray || a.kind == vRef && a.ref.r.From != a.ref.r.To {
			return num(64)
		}
		v := c.scalarOf(a)
		switch v.Kind {
		case sheet.Text:
			return num(2)
		case sheet.Bool:
			return num(4)
		case sheet.Error:
			return num(16)
		}
		return num(1)
	})
	regScalar("N", 1, 1, func(a []sheet.Value) sheet.Value {
		switch a[0].Kind {
		case sheet.Number, sheet.Bool:
			return sheet.Num(a[0].Num)
		case sheet.Error:
			return a[0]
		}
		return sheet.Num(0)
	})

	// ---- references ----
	reg("ROW", 0, 1, func(c *ctx, args []val) val {
		if len(args) == 0 || isMissing(args[0]) {
			if c.fixed != nil && c.fixed.Rows > 1 { // {=ROW()} for several rows
				return c.lineNumbers(sheet.Range{From: c.at, To: sheet.Addr{Row: c.at.Row + c.fixed.Rows - 1, Col: c.at.Col}}, true)
			}
			return num(float64(c.at.Row + 1))
		}
		if args[0].kind != vRef {
			return errv(sheet.ErrValue)
		}
		r := args[0].ref.r
		if r.Rows() == 1 {
			return num(float64(r.From.Row + 1))
		}
		return c.lineNumbers(r, true)
	})
	reg("COLUMN", 0, 1, func(c *ctx, args []val) val {
		if len(args) == 0 || isMissing(args[0]) {
			if c.fixed != nil && c.fixed.Cols > 1 {
				return c.lineNumbers(sheet.Range{From: c.at, To: sheet.Addr{Row: c.at.Row, Col: c.at.Col + c.fixed.Cols - 1}}, false)
			}
			return num(float64(c.at.Col + 1))
		}
		if args[0].kind != vRef {
			return errv(sheet.ErrValue)
		}
		r := args[0].ref.r
		if r.Cols() == 1 {
			return num(float64(r.From.Col + 1))
		}
		return c.lineNumbers(r, false)
	})
	reg("ROWS", 1, 1, func(c *ctx, args []val) val {
		if args[0].isErr() {
			return args[0]
		}
		r, _ := c.shape(args[0])
		return num(float64(r))
	})
	reg("COLUMNS", 1, 1, func(c *ctx, args []val) val {
		if args[0].isErr() {
			return args[0]
		}
		_, cl := c.shape(args[0])
		return num(float64(cl))
	})
	reg("AREAS", 1, 1, func(c *ctx, args []val) val {
		if args[0].kind != vRef {
			return errv(sheet.ErrValue)
		}
		return num(1)
	})
	reg("ADDRESS", 2, 5, func(c *ctx, args []val) val {
		row, err := c.intOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		col, err := c.intOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		abs := 1
		if len(args) > 2 && !isMissing(args[2]) {
			if abs, err = c.intOf(args[2]); err != nil {
				return scalar(*err)
			}
		}
		a1 := true
		if len(args) > 3 && !isMissing(args[3]) {
			b, berr := c.boolOf(args[3])
			if berr != nil {
				return scalar(*berr)
			}
			a1 = b
		}
		if row < 1 || row > sheet.MaxRows || col < 1 || col > sheet.MaxCols || abs < 1 || abs > 4 {
			return errv(sheet.ErrValue)
		}
		var s string
		if a1 {
			cr, cc := "", ""
			if abs == 1 || abs == 3 {
				cc = "$"
			}
			if abs == 1 || abs == 2 {
				cr = "$"
			}
			s = cc + sheet.ColName(col-1) + cr + itoa(row)
		} else {
			rs, cs := "R"+itoa(row), "C"+itoa(col)
			if abs == 2 || abs == 4 {
				cs = "C[" + itoa(col) + "]"
			}
			if abs == 3 || abs == 4 {
				rs = "R[" + itoa(row) + "]"
			}
			s = rs + cs
		}
		if len(args) > 4 && !isMissing(args[4]) {
			name, serr := c.strOf(args[4])
			if serr != nil {
				return scalar(*serr)
			}
			s = QuoteSheet(name) + "!" + s
		}
		return str(s)
	})
	reg("INDIRECT", 1, 2, func(c *ctx, args []val) val {
		text, err := c.strOf(args[0])
		if err != nil {
			return scalar(*err)
		}
		toks, lerr := Lex(strings.TrimSpace(text))
		if lerr == nil && len(toks) == 1 && toks[0].Type == tkTable {
			if v := c.table(toks[0].Table); v.kind == vRef {
				return v
			}
			return errv(sheet.ErrRef)
		}
		if lerr != nil || len(toks) != 1 || toks[0].Type != tkRef {
			// A defined name works too.
			for k := range c.e.WB.Names {
				if strings.EqualFold(k, text) {
					return c.name(k)
				}
			}
			if _, t := c.e.WB.Table(text); t != nil {
				return c.table(&TableRef{Table: text})
			}
			return errv(sheet.ErrRef)
		}
		return c.ref(toks[0].Ref)
	})
	reg("OFFSET", 3, 5, func(c *ctx, args []val) val {
		base := args[0]
		if base.kind != vRef {
			return errv(sheet.ErrValue)
		}
		dr, err := c.intOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		dc, err := c.intOf(args[2])
		if err != nil {
			return scalar(*err)
		}
		h, w := base.ref.r.Rows(), base.ref.r.Cols()
		if len(args) > 3 && !isMissing(args[3]) {
			if h, err = c.intOf(args[3]); err != nil {
				return scalar(*err)
			}
		}
		if len(args) > 4 && !isMissing(args[4]) {
			if w, err = c.intOf(args[4]); err != nil {
				return scalar(*err)
			}
		}
		if h == 0 || w == 0 {
			return errv(sheet.ErrRef)
		}
		from := sheet.Addr{Row: base.ref.r.From.Row + dr, Col: base.ref.r.From.Col + dc}
		to := sheet.Addr{Row: from.Row + h - 1, Col: from.Col + w - 1}
		if h < 0 {
			from.Row, to.Row = from.Row+h+1, from.Row
		}
		if w < 0 {
			from.Col, to.Col = from.Col+w+1, from.Col
		}
		if from.Row < 0 || from.Col < 0 || to.Row >= sheet.MaxRows || to.Col >= sheet.MaxCols {
			return errv(sheet.ErrRef)
		}
		return refv(base.ref.sh, sheet.Range{From: from, To: to})
	})
	reg("INDEX", 2, 4, func(c *ctx, args []val) val {
		src := args[0]
		if src.isErr() {
			return src
		}
		rows, cols := c.shape(src)
		r, err := c.intOf(args[1])
		if err != nil {
			return scalar(*err)
		}
		col := 0
		hasCol := len(args) > 2 && !isMissing(args[2])
		if hasCol {
			if col, err = c.intOf(args[2]); err != nil {
				return scalar(*err)
			}
		}
		// INDEX(row_vector, n) picks the nth column.
		if !hasCol && rows == 1 && cols > 1 {
			r, col = 1, r
		}
		if r < 0 || col < 0 || r > rows || col > cols {
			return errv(sheet.ErrRef)
		}
		if src.kind == vRef {
			from, to := src.ref.r.From, src.ref.r.To
			if r > 0 {
				from.Row, to.Row = from.Row+r-1, from.Row+r-1
			}
			if col > 0 {
				from.Col, to.Col = from.Col+col-1, from.Col+col-1
			}
			return refv(src.ref.sh, sheet.Range{From: from, To: to})
		}
		a := c.toArray(src)
		switch {
		case r > 0 && col > 0:
			return scalar(a.at(r-1, col-1))
		case r > 0 && cols == 1:
			return scalar(a.at(r-1, 0))
		case r > 0:
			out := newArray(1, a.cols)
			for j := 0; j < a.cols; j++ {
				out.v[j] = a.at(r-1, j)
			}
			return arrVal(out)
		case col > 0:
			out := newArray(a.rows, 1)
			for i := 0; i < a.rows; i++ {
				out.v[i] = a.at(i, col-1)
			}
			return arrVal(out)
		}
		return src
	})
	regLift("MATCH", 2, 3, argAt(0), func(c *ctx, args []val) val {
		x := c.scalarOf(args[0])
		if x.IsError() {
			return scalar(x)
		}
		mode := 1
		if len(args) > 2 && !isMissing(args[2]) {
			m, err := c.numOf(args[2])
			if err != nil {
				return scalar(*err)
			}
			mode = int(m)
			if m > 0 {
				mode = 1
			} else if m < 0 {
				mode = -1
			}
		}
		list, ok := c.vector(args[1])
		if !ok {
			return errv(sheet.ErrNA)
		}
		i := match(x, list, mode)
		if i < 0 {
			return errv(sheet.ErrNA)
		}
		return num(float64(i + 1))
	})
	regLift("XMATCH", 2, 4, argAt(0), func(c *ctx, args []val) val {
		x := c.scalarOf(args[0])
		if x.IsError() {
			return scalar(x)
		}
		list, ok := c.vector(args[1])
		if !ok {
			return errv(sheet.ErrValue)
		}
		matchMode, searchMode := 0, 1
		var err *sheet.Value
		if len(args) > 2 && !isMissing(args[2]) {
			if matchMode, err = c.intOf(args[2]); err != nil {
				return scalar(*err)
			}
		}
		if len(args) > 3 && !isMissing(args[3]) {
			if searchMode, err = c.intOf(args[3]); err != nil {
				return scalar(*err)
			}
		}
		i := xmatch(x, list, matchMode, searchMode)
		if i < 0 {
			return errv(sheet.ErrNA)
		}
		return num(float64(i + 1))
	})
	vh := func(vertical bool) func(c *ctx, args []val) val {
		return func(c *ctx, args []val) val {
			x := c.scalarOf(args[0])
			if x.IsError() {
				return scalar(x)
			}
			table := args[1]
			if table.isErr() {
				return table
			}
			n, err := c.intOf(args[2])
			if err != nil {
				return scalar(*err)
			}
			approx := true
			if len(args) > 3 && !isMissing(args[3]) {
				b, berr := c.boolOf(args[3])
				if berr != nil {
					return scalar(*berr)
				}
				approx = b
			}
			rows, cols := c.shape(table)
			if n < 1 {
				return errv(sheet.ErrValue)
			}
			if vertical && n > cols || !vertical && n > rows {
				return errv(sheet.ErrRef)
			}
			// The first column (or row) of the table.
			var key val
			if table.kind == vRef {
				r := table.ref.r
				if vertical {
					r.To.Col = r.From.Col
				} else {
					r.To.Row = r.From.Row
				}
				key = refv(table.ref.sh, r)
			} else {
				a := c.toArray(table)
				var k *array
				if vertical {
					k = newArray(a.rows, 1)
					for i := 0; i < a.rows; i++ {
						k.v[i] = a.at(i, 0)
					}
				} else {
					k = newArray(1, a.cols)
					for i := 0; i < a.cols; i++ {
						k.v[i] = a.at(0, i)
					}
				}
				key = arrVal(k)
			}
			list, _ := c.vector(key)
			mode := 0
			if approx {
				mode = 1
			}
			i := match(x, list, mode)
			if i < 0 {
				return errv(sheet.ErrNA)
			}
			if vertical {
				return scalar(c.cellAt(table, i, n-1))
			}
			return scalar(c.cellAt(table, n-1, i))
		}
	}
	regLift("VLOOKUP", 3, 4, argAt(0, 2), vh(true))
	regLift("HLOOKUP", 3, 4, argAt(0, 2), vh(false))
	regLift("LOOKUP", 2, 3, argAt(0), func(c *ctx, args []val) val {
		x := c.scalarOf(args[0])
		if x.IsError() {
			return scalar(x)
		}
		src := args[1]
		var keys, results val
		if len(args) > 2 {
			keys, results = src, args[2]
		} else {
			// The array form: search the first row or column of the
			// longer side, return from the last.
			rows, cols := c.shape(src)
			a := c.toArray(src)
			k, r := newArray(1, 1), newArray(1, 1)
			if rows >= cols {
				k, r = newArray(a.rows, 1), newArray(a.rows, 1)
				for i := 0; i < a.rows; i++ {
					k.v[i], r.v[i] = a.at(i, 0), a.at(i, a.cols-1)
				}
			} else {
				k, r = newArray(1, a.cols), newArray(1, a.cols)
				for i := 0; i < a.cols; i++ {
					k.v[i], r.v[i] = a.at(0, i), a.at(a.rows-1, i)
				}
			}
			keys, results = arrVal(k), arrVal(r)
		}
		list, ok := c.vector(keys)
		if !ok {
			return errv(sheet.ErrNA)
		}
		i := match(x, list, 1)
		if i < 0 {
			return errv(sheet.ErrNA)
		}
		res, ok := c.vector(results)
		if !ok || i >= len(res) {
			return errv(sheet.ErrNA)
		}
		return scalar(res[i])
	})
	regLift("XLOOKUP", 3, 6, argAt(0), func(c *ctx, args []val) val {
		x := c.scalarOf(args[0])
		if x.IsError() {
			return scalar(x)
		}
		list, ok := c.vector(args[1])
		if !ok {
			return errv(sheet.ErrValue)
		}
		matchMode, searchMode := 0, 1
		var err *sheet.Value
		if len(args) > 4 && !isMissing(args[4]) {
			if matchMode, err = c.intOf(args[4]); err != nil {
				return scalar(*err)
			}
		}
		if len(args) > 5 && !isMissing(args[5]) {
			if searchMode, err = c.intOf(args[5]); err != nil {
				return scalar(*err)
			}
		}
		i := xmatch(x, list, matchMode, searchMode)
		if i < 0 {
			if len(args) > 3 && !isMissing(args[3]) {
				return args[3]
			}
			return errv(sheet.ErrNA)
		}
		ret := args[2]
		lr, lc := c.shape(args[1])
		rr, rc := c.shape(ret)
		vertical := lc == 1 && lr >= 1 && !(lr == 1 && lc > 1)
		if vertical && rr != lr || !vertical && rc != lc {
			return errv(sheet.ErrValue)
		}
		if ret.kind == vRef {
			r := ret.ref.r
			if vertical {
				r.From.Row += i
				r.To.Row = r.From.Row
			} else {
				r.From.Col += i
				r.To.Col = r.From.Col
			}
			return refv(ret.ref.sh, r)
		}
		a := c.toArray(ret)
		if vertical {
			out := newArray(1, a.cols)
			for j := 0; j < a.cols; j++ {
				out.v[j] = a.at(i, j)
			}
			if a.cols == 1 {
				return scalar(out.v[0])
			}
			return arrVal(out)
		}
		out := newArray(a.rows, 1)
		for j := 0; j < a.rows; j++ {
			out.v[j] = a.at(j, i)
		}
		if a.rows == 1 {
			return scalar(out.v[0])
		}
		return arrVal(out)
	})
}

func emptyToZero(v sheet.Value) sheet.Value {
	if v.Kind == sheet.Empty {
		return sheet.Num(0)
	}
	return v
}

func itoa(n int) string { return sheet.FormatGeneral(float64(n)) }

// vector reads a single row or column as a list; false for a block.
func (c *ctx) vector(v val) ([]sheet.Value, bool) {
	rows, cols := c.shape(v)
	if rows > 1 && cols > 1 {
		return nil, false
	}
	if v.kind == vScalar {
		return []sheet.Value{v.v}, true
	}
	return c.toArray(v).v, true
}

// match is MATCH: mode 0 exact (with wildcards for text), 1 the largest
// value <= x in an ascending list, -1 the smallest >= x in a descending
// list. Approximate matches use binary search like Excel.
func match(x sheet.Value, list []sheet.Value, mode int) int {
	if mode == 0 {
		var cr *criterion
		if x.Kind == sheet.Text && strings.ContainsAny(x.Str, "*?~") {
			cc := criterion{op: "=", v: x, re: wildcard(x.Str)}
			cr = &cc
		}
		for i, v := range list {
			if cr != nil {
				if cr.match(v) {
					return i
				}
				continue
			}
			if sameType(x, v) && compare(x, v) == 0 {
				return i
			}
		}
		return -1
	}
	// Binary search over the values of the same type as x; others are
	// skipped, as in Excel.
	lo, hi, found := 0, len(list)-1, -1
	for lo <= hi {
		mid := (lo + hi) / 2
		m := mid
		// Skip to a value of the same type.
		for m <= hi && !sameType(x, list[m]) {
			m++
		}
		if m > hi {
			hi = mid - 1
			continue
		}
		r := compare(list[m], x)
		if mode == 1 && r <= 0 || mode == -1 && r >= 0 {
			found = m
			lo = m + 1
		} else {
			hi = mid - 1
		}
	}
	return found
}

func sameType(a, b sheet.Value) bool {
	if a.Kind == sheet.Empty || b.Kind == sheet.Empty {
		return false
	}
	return typeRank(a) == typeRank(b)
}

// xmatch is XMATCH: match mode 0 exact, -1 exact or next smaller, 1 exact
// or next larger, 2 wildcards; search mode 1 first to last, -1 last to
// first, 2 and -2 binary search (treated as linear here, same result on
// sorted data).
func xmatch(x sheet.Value, list []sheet.Value, matchMode, searchMode int) int {
	idx := make([]int, len(list))
	for i := range idx {
		idx[i] = i
	}
	if searchMode == -1 || searchMode == -2 {
		for i, j := 0, len(idx)-1; i < j; i, j = i+1, j-1 {
			idx[i], idx[j] = idx[j], idx[i]
		}
	}
	var re *criterion
	if matchMode == 2 && x.Kind == sheet.Text {
		cc := criterion{op: "=", v: x, re: wildcard(x.Str)}
		re = &cc
	}
	best := -1
	for _, i := range idx {
		v := list[i]
		if re != nil {
			if re.match(v) {
				return i
			}
			continue
		}
		if !sameType(x, v) {
			continue
		}
		r := compare(v, x)
		if r == 0 {
			return i
		}
		switch matchMode {
		case -1:
			if r < 0 && (best < 0 || compare(v, list[best]) > 0) {
				best = i
			}
		case 1:
			if r > 0 && (best < 0 || compare(v, list[best]) < 0) {
				best = i
			}
		}
	}
	return best
}
