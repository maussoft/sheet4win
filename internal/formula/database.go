package formula

import (
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// dbCriterion tests a record: a column of the database, or for a
// criterion that is a formula the formula itself.
type dbCriterion struct {
	col  int
	cr   criterion
	test func(record int) bool
}

// dbCriteria reads the criteria range of the database functions: a header
// and rows of criteria. A record matches when it meets all criteria of one
// of the rows.
func (c *ctx) dbCriteria(db *array, arg val) ([][]dbCriterion, bool) {
	a := c.toArray(arg)
	if a.rows < 2 {
		return nil, false
	}
	var rows [][]dbCriterion
	for r := 1; r < a.rows; r++ {
		row := []dbCriterion{}
		for j := range a.cols {
			v := a.at(r, j)
			if v.Kind == sheet.Empty {
				continue
			}
			if v.IsError() {
				return nil, false
			}
			if col := dbColumn(db, a.at(0, j)); col >= 0 {
				// Text without an operator matches what starts with it.
				if v.Kind == sheet.Text && v.Str != "" && !strings.ContainsAny(v.Str[:1], "<>=") {
					if cr := parseCriterion(v); cr.v.Kind == sheet.Text {
						v = sheet.Str(v.Str + "*")
					}
				}
				row = append(row, dbCriterion{col: col, cr: parseCriterion(v)})
				continue
			}
			// A formula about the first record, like =B2>AVERAGE(B2:B9).
			var cell *sheet.Cell
			at := sheet.Addr{}
			if arg.kind == vRef {
				at = sheet.Addr{Row: arg.ref.r.From.Row + r, Col: arg.ref.r.From.Col + j}
				cell = arg.ref.sh.Cell(at)
			}
			if cell == nil || cell.Formula == "" {
				return nil, false
			}
			src, sh := cell.Formula, arg.ref.sh
			row = append(row, dbCriterion{test: func(rec int) bool {
				n, err := c.e.parse(Shift(src, rec, 0))
				if err != nil {
					return false
				}
				cc := &ctx{e: c.e, sh: sh, at: sheet.Addr{Row: at.Row + rec, Col: at.Col}}
				ok, bad := toBool(cc.final(cc.eval(n)))
				return bad == nil && ok
			}})
		}
		rows = append(rows, row)
	}
	return rows, true
}

func dbColumn(db *array, name sheet.Value) int {
	if name.Kind == sheet.Empty {
		return -1
	}
	for j := range db.cols {
		if h := db.at(0, j); h.Kind != sheet.Empty && strings.EqualFold(strings.TrimSpace(toStr(h)), strings.TrimSpace(toStr(name))) {
			return j
		}
	}
	return -1
}

// dbValues are the values of the field in the records that match; without
// a field (all is then true) one value for each record.
func (c *ctx) dbValues(args []val) (vs []sheet.Value, all bool, err *sheet.Value) {
	bad := sheet.Err(sheet.ErrValue)
	for _, a := range args {
		if a.isErr() {
			return nil, false, &a.v
		}
	}
	db := c.toArray(args[0])
	field := -1
	if isMissing(args[1]) {
		all = true
	} else if f := c.scalarOf(args[1]); f.IsError() {
		return nil, false, &f
	} else if f.Kind == sheet.Text {
		field = dbColumn(db, f)
	} else {
		field = int(f.Num) - 1
	}
	if !all && (field < 0 || field >= db.cols) {
		return nil, false, &bad
	}
	rows, ok := c.dbCriteria(db, args[2])
	if !ok {
		return nil, false, &bad
	}
	for r := 1; r < db.rows; r++ {
		for _, row := range rows {
			match := true
			for _, cr := range row {
				if cr.test != nil {
					match = cr.test(r - 1)
				} else {
					match = cr.cr.match(db.at(r, cr.col))
				}
				if !match {
					break
				}
			}
			if match {
				if all {
					vs = append(vs, sheet.Num(1))
				} else {
					vs = append(vs, db.at(r, field))
				}
				break
			}
		}
	}
	return vs, all, nil
}

func init() {
	// The others are the usual functions on the values that match.
	for name, fn := range map[string]string{"DSUM": "SUM", "DAVERAGE": "AVERAGE", "DMAX": "MAX", "DMIN": "MIN", "DPRODUCT": "PRODUCT",
		"DCOUNT": "COUNT", "DCOUNTA": "COUNTA", "DSTDEV": "STDEV.S", "DSTDEVP": "STDEV.P", "DVAR": "VAR.S", "DVARP": "VAR.P"} {
		reg(name, 3, 3, func(c *ctx, args []val) val {
			vs, all, err := c.dbValues(args)
			if err != nil {
				return scalar(*err)
			}
			if all && name != "DCOUNT" && name != "DCOUNTA" {
				return errv(sheet.ErrValue)
			}
			a := newArray(len(vs), 1)
			copy(a.v, vs)
			return funcs[fn].f(c, []val{arrVal(a)})
		})
	}
	reg("DGET", 3, 3, func(c *ctx, args []val) val {
		vs, all, err := c.dbValues(args)
		switch {
		case err != nil:
			return scalar(*err)
		case all || len(vs) == 0:
			return errv(sheet.ErrValue)
		case len(vs) > 1:
			return errv(sheet.ErrNum)
		}
		return scalar(vs[0])
	})
}
