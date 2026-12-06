package formula

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// FixtureRows is the data of the formula test cases (testdata/cases.txt),
// rows 1 to 5 of columns A to I of Sheet1. Strings starting with "=" are
// formulas. tools/genrefcalc writes the same data for LibreOffice.
var FixtureRows = [][]any{
	{10, "apple", 1.5, true, 45306, 1, "one", "=1/0", 3},
	{20, "Banana", -2, false, 45351, 2, "two", nil, 1},
	{30, "cherry", 0, true, 45291, 3, "three", `=""`, 4},
	{40, "date", 3.25, 5, 45352, 4, "four", "  padded  text  ", 1},
	{50, "Apple pie", 100, "7", 45838, nil, nil, "1,234.5", 5},
}

// FixtureNames are the defined names of the fixture.
var FixtureNames = map[string]string{
	"Rate": "Sheet1!$C$1",
	"Data": "Sheet1!$A$1:$A$5",
}

// Case is a line of testdata/cases.txt.
type Case struct {
	Line     int
	Formula  string
	Expected string
	NoLO     bool
	Plain    bool
}

// ReadCases reads the case file format.
func ReadCases(f io.Reader) ([]Case, error) {
	var out []Case
	sc := bufio.NewScanner(f)
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "//") {
			continue
		}
		parts := strings.Split(text, " ==> ")
		if len(parts) < 2 {
			return nil, fmt.Errorf("line %d: no ==>", line)
		}
		c := Case{Line: line, Formula: parts[0], Expected: parts[1]}
		for _, flag := range parts[2:] {
			switch flag {
			case "nolo":
				c.NoLO = true
			case "plain":
				c.Plain = true
			default:
				return nil, fmt.Errorf("line %d: unknown flag %q", line, flag)
			}
		}
		out = append(out, c)
	}
	return out, sc.Err()
}

// CaseAddr is the cell of case i: K1, K2, ...
func CaseAddr(i int) sheet.Addr { return sheet.Addr{Row: i, Col: 10} }
