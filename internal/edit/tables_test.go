package edit

import (
	"strings"
	"testing"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

// tableDoc has the table Sales in B2:E5: Item, Price, Qty, Total.
func tableDoc(t *testing.T) *Doc {
	t.Helper()
	d := newDoc(t, "B2=Item", "C2=Price", "D2=Qty", "E2=Total", "B3=pen", "C3=2", "D3=10", "B4=ink", "C4=5", "D4=3", "B5=pad", "C5=4", "D5=1")
	d.WB.Sheets[0].Tables = []*sheet.Table{{Name: "Sales", Ref: rng("B2:E5"), Header: true, Filter: true,
		Columns: []sheet.TableColumn{{Name: "Item"}, {Name: "Price"}, {Name: "Qty"}, {Name: "Total", Formula: "Sales[[#This Row],[Price]]*Sales[[#This Row],[Qty]]"}}}}
	if err := d.InputRange(0, rng("E3:E5"), "=[@Price]*[@Qty]"); err != nil {
		t.Fatal(err)
	}
	d.undo, d.version, d.saved = nil, 0, 0
	return d
}

func input(t *testing.T, d *Doc, a, text string) {
	t.Helper()
	if err := d.Input(0, at(a), text); err != nil {
		t.Fatalf("%s %s: %v", a, text, err)
	}
}

// checkTables checks what Excel demands of the tables of a file: a unique
// name in the header for each column, and no overlaps.
func checkTables(t *testing.T, d *Doc) {
	t.Helper()
	tables := map[string]bool{}
	for _, s := range d.WB.Sheets {
		for i, tb := range s.Tables {
			if tables[strings.ToLower(tb.Name)] {
				t.Fatalf("two tables %s", tb.Name)
			}
			tables[strings.ToLower(tb.Name)] = true
			if len(tb.Columns) != tb.Ref.Cols() {
				t.Fatalf("%s: %d columns in %s", tb.Name, len(tb.Columns), tb.Ref)
			}
			if _, ok := tb.Data(); !ok {
				t.Fatalf("%s: no rows in %s", tb.Name, tb.Ref)
			}
			for _, o := range s.Tables[:i] {
				if o.Ref.Overlaps(tb.Ref) {
					t.Fatalf("%s overlaps %s", tb.Name, o.Name)
				}
			}
			names := map[string]bool{}
			for j, c := range tb.Columns {
				if c.Name == "" || names[strings.ToLower(c.Name)] {
					t.Fatalf("%s: column name %q", tb.Name, c.Name)
				}
				names[strings.ToLower(c.Name)] = true
				if h := s.Cell(sheet.Addr{Row: tb.Ref.From.Row, Col: tb.Ref.From.Col + j}); tb.Header && (h == nil || h.Value != sheet.Str(c.Name) || h.Formula != "") {
					t.Fatalf("%s: header of %q is %+v", tb.Name, c.Name, h)
				}
			}
		}
	}
}

func TestTableInput(t *testing.T) {
	d := tableDoc(t)
	expect(t, d, 0, map[string]string{"E3": "20 =Sales[[#This Row],[Price]]*Sales[[#This Row],[Qty]]", "E4": "15 =Sales[[#This Row],[Price]]*Sales[[#This Row],[Qty]]"})
	if got := d.EditText(0, at("E3")); got != "=Sales[@Price]*Sales[@Qty]" {
		t.Errorf("edit text %q", got)
	}
	input(t, d, "G1", "=sum( sales[total] )")
	expect(t, d, 0, map[string]string{"G1": "39 =SUM( Sales[Total] )"})
	for a, text := range map[string]string{"G2": "=SUM(Nope[Price])", "G3": "=SUM(Sales[Nope])", "G9": "=[@Price]"} {
		if d.Input(0, at(a), text) == nil {
			t.Errorf("%s is accepted", text)
		}
	}
}

func TestTableRenameColumn(t *testing.T) {
	d := tableDoc(t)
	input(t, d, "G1", "=SUM(Sales[Price])")
	d.WB.Names["P"] = "Sales[Price]"
	before := snapshot(d.WB)
	input(t, d, "C2", "Cost [EUR]")
	expect(t, d, 0, map[string]string{"G1": "11 =SUM(Sales[[Cost '[EUR']]])", "E3": "20 =Sales[[#This Row],[Cost '[EUR']]]*Sales[[#This Row],[Qty]]"})
	if n := d.WB.Names["P"]; n != "Sales[[Cost '[EUR']]]" {
		t.Errorf("name %s", n)
	}
	after := snapshot(d.WB)
	d.Undo()
	if got := snapshot(d.WB); got != before {
		t.Errorf("undo:\n%s", diff(got, before))
	}
	d.Redo()
	if got := snapshot(d.WB); got != after {
		t.Errorf("redo:\n%s", diff(got, after))
	}
	// Empty and repeated headers get a name; the other column keeps its.
	d.Clear(0, rng("C2"))
	input(t, d, "B2", "qty")
	input(t, d, "E2", "2024")
	checkTables(t, d)
	expect(t, d, 0, map[string]string{"B2": "qty2", "C2": "Column1", "D2": "Qty", "E2": "2024", "G1": "11 =SUM(Sales[Column1])"})
}

func TestTableInsertDelete(t *testing.T) {
	ref := func(d *Doc) string {
		if len(d.WB.Sheets[0].Tables) == 0 {
			return "none"
		}
		return d.WB.Sheets[0].Tables[0].Ref.String()
	}
	tests := []struct {
		name  string
		axis  formula.Axis
		at, n int
		ref   string
		cell  string
		want  string
	}{
		{"row above", formula.Rows, 0, 1, "B3:E6", "G2", "11 =SUM(Sales[Price])"},
		{"row inside", formula.Rows, 3, 2, "B2:E7", "G1", "11 =SUM(Sales[Price])"},
		{"row below", formula.Rows, 5, 1, "B2:E5", "G1", "11 =SUM(Sales[Price])"},
		{"delete a row", formula.Rows, 2, -1, "B2:E4", "G1", "9 =SUM(Sales[Price])"},
		{"delete the data", formula.Rows, 2, -3, "B2:E3", "G1", "0 =SUM(Sales[Price])"},
		{"delete the table", formula.Rows, 1, -4, "none", "G1", "#REF! =SUM(#REF!)"},
		{"column inside", formula.Cols, 2, 1, "B2:F5", "H1", "11 =SUM(Sales[Price])"},
		{"delete a column", formula.Cols, 3, -1, "B2:D5", "F1", "11 =SUM(Sales[Price])"},
		{"delete the column", formula.Cols, 2, -1, "B2:D5", "F1", "#REF! =SUM(#REF!)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := tableDoc(t)
			input(t, d, "G1", "=SUM(Sales[Price])")
			input(t, d, "J9", "below")
			before := snapshot(d.WB)
			d.Insert(0, tt.axis, tt.at, tt.n)
			checkTables(t, d)
			if got := ref(d); got != tt.ref {
				t.Errorf("table at %s, want %s", got, tt.ref)
			}
			expect(t, d, 0, map[string]string{tt.cell: tt.want})
			d.Undo()
			if got := snapshot(d.WB); got != before {
				t.Errorf("undo:\n%s", diff(got, before))
			}
		})
	}
	// A range of columns shrinks.
	d := tableDoc(t)
	input(t, d, "G1", "=COUNTA(Sales[[Price]:[Total]])")
	d.Insert(0, formula.Cols, 4, -1)
	expect(t, d, 0, map[string]string{"F1": "6 =COUNTA(Sales[[Price]:[Qty]])"})
}

func TestTableSheets(t *testing.T) {
	d := tableDoc(t)
	input(t, d, "G1", "=ROWS(Sales)")
	i := d.DuplicateSheet(0)
	checkTables(t, d)
	expect(t, d, i, map[string]string{"G1": "3 =ROWS(Sales2)", "E3": "20 =Sales2[[#This Row],[Price]]*Sales2[[#This Row],[Qty]]"})
	if err := d.Input(i, at("H1"), "=SUM(Sales[Price])"); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteSheet(0); err != nil {
		t.Fatal(err)
	}
	expect(t, d, 0, map[string]string{"H1": "#REF! =SUM(#REF!)", "G1": "3 =ROWS(Sales2)"})
}

func TestTableMove(t *testing.T) {
	d := tableDoc(t)
	input(t, d, "G1", "=SUM(Sales[Total])")
	d.Paste(0, rng("J10"), d.Copy(0, rng("B2:E5"), true))
	checkTables(t, d)
	if r := d.WB.Sheets[0].Tables[0].Ref.String(); r != "J10:M13" {
		t.Errorf("moved to %s", r)
	}
	expect(t, d, 0, map[string]string{"G1": "39 =SUM(Sales[Total])"})
	d.Merge(0, rng("I10:J10"))
	if len(d.WB.Sheets[0].Merges) != 0 {
		t.Error("merged cells in a table")
	}
}

// The table and its formulas are the same after saving, also when edited.
func TestTableSave(t *testing.T) {
	d := tableDoc(t)
	input(t, d, "C2", "Unit\nprice #1")
	input(t, d, "G1", "=SUM(Sales[[#Data],[Unit\nprice '#1]])")
	d.WB.Sheets[0].Tables[0].Columns[1].Filter = `<customFilters><customFilter operator="greaterThan" val="1"></customFilter></customFilters>`
	data, err := xlsx.Write(d.WB)
	if err != nil {
		t.Fatal(err)
	}
	wb, err := xlsx.Read(data)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := snapshot(New(wb).WB), snapshot(d.WB); got != want {
		t.Errorf("after saving:\n%s", diff(got, want))
	}
}
