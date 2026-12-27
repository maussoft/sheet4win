package formula

import (
	"testing"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// tableFixture has the table Sales in A1:C5 of Sheet1, with a totals row.
func tableFixture() *sheet.Workbook {
	wb := sheet.New()
	s := wb.Sheets[0]
	for r, row := range [][]any{{"Item", "Unit Price", "a[b]#'c"}, {"pen", 2, 10}, {"ink", 5, 20}, {"pad", 4, 30}, {"Total", 11, 60}} {
		for c, v := range row {
			a := sheet.Addr{Row: r, Col: c}
			switch v := v.(type) {
			case int:
				s.SetValue(a, sheet.Num(float64(v)))
			case string:
				s.SetValue(a, sheet.Str(v))
			}
		}
	}
	ref, _ := sheet.ParseRange("A1:C5")
	s.Tables = []*sheet.Table{{Name: "Sales", Ref: ref, Header: true, Totals: true,
		Columns: []sheet.TableColumn{{Name: "Item"}, {Name: "Unit Price"}, {Name: "a[b]#'c"}}}}
	wb.Names["Prices"] = "Sales[Unit Price]"
	wb.AddSheet()
	return wb
}

func TestTableRefs(t *testing.T) {
	tests := []struct{ formula, want string }{
		{"SUM(Sales[Unit Price])", "11"},
		{"SUM(sales[UNIT PRICE])", "11"},
		{"SUM(Sales[[Unit Price]])", "11"},
		{"SUM(Sales[ Unit Price ])", "11"},
		{"SUM(Sales[a'[b']'#''c])", "60"},
		{"SUM(Sales)", "71"},
		{"SUM(Sales[])", "71"},
		{"ROWS(Sales[#All])", "5"},
		{"ROWS(Sales[#Data])", "3"},
		{"Sales[[#Headers],[Unit Price]]", `"Unit Price"`},
		{"COLUMNS(Sales[#Headers])", "3"},
		{"Sales[[#Totals],[Unit Price]]", "11"},
		{"ROWS(Sales[[#Headers],[#Data],[Item]])", "4"},
		{"ROWS(Sales[[#Data],[#Totals]])", "4"},
		{"COLUMNS(Sales[[Item]:[Unit Price]])", "2"},
		{"COLUMNS(Sales[[#All], [Unit Price]:[Item]])", "2"},
		{"Sales[[#This Row],[Unit Price]]", "5"},
		{"Sales[@Item]", `"ink"`},
		{"Sales[@[Unit Price]]*2", "10"},
		{"SUM(Sales[@[Unit Price]:[a'[b']'#''c]])", "25"},
		{"COLUMNS(Sales[@])", "3"},
		{"Sales[Item]", `"ink"`}, // implicit intersection
		{"SUM(Prices)", "11"},
		{"SUM(INDIRECT(\"Sales[Unit Price]\"))", "11"},
		{"ROWS(INDIRECT(\"Sales\"))", "3"},
		{"VLOOKUP(\"pad\",Sales[#All],2,FALSE)", "4"},
		{"SUM(Sales[Nope])", "#REF!"},
		{"SUM(Nope[Item])", "#NAME?"},
		{"[@Item]", "#NAME?"}, // not in the table
	}
	wb := tableFixture()
	e := NewEngine(wb)
	at := sheet.Addr{Row: 2, Col: 9}
	for _, tt := range tests {
		if got := e.Eval(0, at, tt.formula); !matches(got, tt.want) {
			t.Errorf("=%s: got %s, want %s", tt.formula, result(got), tt.want)
		}
	}
	for _, row := range []int{0, 4, 9} {
		if got := e.Eval(0, sheet.Addr{Row: row, Col: 9}, "Sales[@Item]"); got != sheet.Err(sheet.ErrValue) {
			t.Errorf("[@Item] in row %d is %s", row+1, result(got))
		}
	}
	if got := e.Eval(0, sheet.Addr{Row: 3}, "[@Item]"); got != sheet.Str("pad") {
		t.Errorf("[@Item] in the table is %s", result(got))
	}
}

// SUBTOTAL leaves out rows hidden by a filter, but counts rows hidden by
// hand.
func TestTableSubtotal(t *testing.T) {
	wb := tableFixture()
	s := wb.Sheets[0]
	s.HiddenRows[2] = true
	e := NewEngine(wb)
	at := sheet.Addr{Row: 9, Col: 9}
	if got := e.Eval(0, at, "SUBTOTAL(9,Sales[Unit Price])"); got.Num != 11 {
		t.Errorf("hidden by hand: %s", result(got))
	}
	s.Tables[0].Columns[1].Filter = "<filters/>"
	if got := e.Eval(0, at, "SUBTOTAL(9,Sales[Unit Price])"); got.Num != 6 {
		t.Errorf("hidden by the filter: %s", result(got))
	}
}

func TestTableRewrite(t *testing.T) {
	wb := tableFixture()
	tb := wb.Sheets[0].Tables[0]
	tests := []struct{ name, got, want string }{
		{"show", Show("Sales[[#This Row],[Item]]+Sales[[#This Row],[Unit Price]]&\"[#This Row]\""), "Sales[@Item]+Sales[@[Unit Price]]&\"[#This Row]\""},
		{"show row", Show("SUM(Sales[#This Row])"), "SUM(Sales[@])"},
		{"canonical", Canonical("sum(Sales[@Item], a1)"), "SUM(Sales[[#This Row],[Item]], A1)"},
		{"shift", Shift("Sales[Item]&A1", 1, 1), "Sales[Item]&B2"},
		{"rename", RenameTables("Sales[Item]&Sales&Sales(1)&\"Sales\"", map[string]string{"sales": "X"}), "X[Item]&X&Sales(1)&\"Sales\""},
		{"delete table", DeleteTable("SUM(Sales[Item])+ROWS(Sales)", "Sales"), "SUM(#REF!)+ROWS(#REF!)"},
		{"swap columns", RenameColumns("Sales[[Item]:[Unit Price]]", "Sales", map[string]string{"item": "Unit Price", "unit price": "Item"}), "Sales[[Unit Price]:[Item]]"},
		{"delete last", DeleteColumns("SUM(Sales[[Item]:[a'[b']'#''c]])", tb, 2, 3), "SUM(Sales[[Item]:[Unit Price]])"},
		{"delete to one", DeleteColumns("SUM(Sales[[#All],[Item]:[Unit Price]])", tb, 1, 2), "SUM(Sales[[#All],[Item]])"},
		{"delete other", DeleteColumns("SUM(Sales[Item])", tb, 1, 3), "SUM(Sales[Item])"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, tt.got, tt.want)
		}
	}
	// Not references to tables: other workbooks, and broken brackets.
	for _, src := range []string{"[1]Sheet1!A1", "[0]!Name", "Sales[", "Sales[[Item]", "Sales[#Nope]", "Sales[[Item],[#All]]", "Sales[Item]x", "Sales[a[b]"} {
		if Valid(src) == nil {
			t.Errorf("%s parses", src)
		}
	}
}
