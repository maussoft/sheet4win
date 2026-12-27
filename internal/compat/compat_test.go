// Package compat tests sheet4win with workbooks of others: the test suite
// of Apache POI, downloaded by compat.sh.
//
// Every formula is recalculated and compared with the value stored in the
// file. The known differences are in testdata/poi.txt, one line for each
// file, kind of difference and sheet:
//
//	file <tab> kind <tab> sheet <tab> cells
//
// The kinds are open (the file cannot be read; the error instead of a
// sheet), name (#NAME?, a function or syntax that is not supported), value
// (another result) and save (the cell is not the same after saving).
package compat

import (
	"flag"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/maussoft/sheet4win/internal/xlsx"
)

var update = flag.Bool("update", false, "write the known differences again")

const (
	corpus = "../../compat/poi/test-data/spreadsheet"
	known  = "testdata/poi.txt"
)

// group is a line of the list, without the cells.
type group struct{ file, kind, sheet string }

// found is a difference: the cell and a description for the log.
type found map[group]map[sheet.Addr]string

func (f found) add(g group, a sheet.Addr, text string) {
	if f[g] == nil {
		f[g] = map[sheet.Addr]string{}
	}
	f[g][a] = text
}

func TestPOI(t *testing.T) {
	if _, err := os.Stat(corpus); err != nil {
		t.Skip("no workbooks; run ./compat.sh")
	}
	var files []string
	err := filepath.WalkDir(corpus, func(path string, d fs.DirEntry, err error) error {
		if ext := strings.ToLower(filepath.Ext(path)); err == nil && !d.IsDir() && (ext == ".xlsx" || ext == ".xlsm") {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no workbooks in " + corpus)
	}
	want, err := readKnown()
	if err != nil && !*update {
		t.Fatal(err)
	}
	var mu sync.Mutex
	all := found{}
	formulas := 0
	t.Run("files", func(t *testing.T) {
		for _, path := range files {
			name, _ := filepath.Rel(corpus, path)
			name = filepath.ToSlash(name)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, n := check(t, name, path)
				mu.Lock()
				defer mu.Unlock()
				formulas += n
				for g, cells := range got {
					all[g] = cells
					if !*update {
						report(t, g, cells, want[g])
					}
				}
			})
		}
	})
	t.Logf("%d files, %d formulas", len(files), formulas)
	if *update {
		// Not after a run of only some of the files (go test -run).
		if f := flag.Lookup("test.run"); f != nil && strings.Contains(f.Value.String(), "/") {
			t.Fatal("-update needs all files")
		}
		if err := writeKnown(all); err != nil {
			t.Fatal(err)
		}
		return
	}
	fixed := 0
	for g, cells := range want {
		for a := range cells {
			if _, ok := all[g][a]; !ok {
				fixed++
			}
		}
	}
	if fixed > 0 {
		t.Logf("%d known differences are gone; run ./compat.sh -update", fixed)
	}
}

// report fails the test for the differences that are not known.
func report(t *testing.T, g group, cells map[sheet.Addr]string, known map[sheet.Addr]bool) {
	n := 0
	for _, a := range sorted(cells) {
		if known[a] {
			continue
		}
		if n++; n <= 5 {
			t.Errorf("%s: %s", g.kind, cells[a])
		}
	}
	if n > 5 {
		t.Errorf("%s: %d more on sheet %q", g.kind, n-5, g.sheet)
	}
}

// check reads, recalculates and saves a file, and returns the differences
// and the number of formulas.
func check(t *testing.T, name, path string) (found, int) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := found{}
	wb, err := xlsx.Read(data)
	if err != nil {
		out.add(group{name, "open", err.Error()}, sheet.Addr{}, err.Error())
		return out, 0
	}
	stored := make([]map[sheet.Addr]sheet.Value, len(wb.Sheets))
	n := 0
	for i, s := range wb.Sheets {
		stored[i] = map[sheet.Addr]sheet.Value{}
		s.Each(func(a sheet.Addr, c *sheet.Cell) {
			if c.Formula != "" {
				stored[i][a] = c.Value
				n++
			}
			if p := c.Spill; p != nil {
				// All values of an array formula.
				for k, v := range p.V {
					stored[i][sheet.Addr{Row: a.Row + k/p.Cols, Col: a.Col + k%p.Cols}] = v
				}
			}
		})
	}
	// The clock and the random numbers are fixed, so that every run gives
	// the same differences.
	e := formula.NewEngine(wb)
	e.Now = func() time.Time { return time.Date(2026, 3, 15, 10, 30, 0, 0, time.UTC) }
	e.Rand = func() float64 { return 0.5 }
	e.Recalc()
	for i, s := range wb.Sheets {
		for a, want := range stored[i] {
			c := s.Shown(a)
			if c == nil {
				c = &sheet.Cell{}
			}
			if want.Kind == sheet.Empty || same(want, c.Value) {
				continue // some programs store no value
			}
			kind := "value"
			if c.Value.Kind == sheet.Error && c.Value.Str == sheet.ErrName {
				kind = "name"
			}
			out.add(group{name, kind, s.Name}, a, fmt.Sprintf("%s!%s =%s: got %s, stored %s",
				s.Name, a, short(c.Formula), short(c.Value.String()), short(want.String())))
		}
	}

	saved, err := xlsx.Write(wb)
	if err != nil {
		t.Errorf("save: %v", err)
		return out, n
	}
	again, err := xlsx.Read(saved)
	if err != nil {
		t.Errorf("read what was saved: %v", err)
		return out, n
	}
	if len(again.Sheets) != len(wb.Sheets) {
		t.Errorf("%d sheets after saving, want %d", len(again.Sheets), len(wb.Sheets))
		return out, n
	}
	for i, s := range wb.Sheets {
		s.Each(func(a sheet.Addr, c *sheet.Cell) {
			var got sheet.Cell
			if o := again.Sheets[i].Cell(a); o != nil {
				got = *o
			}
			if got.Formula != c.Formula || !same(c.Value, got.Value) || got.Array != c.Array || !sameSpill(got.Spill, c.Spill) {
				out.add(group{name, "save", s.Name}, a, fmt.Sprintf("%s!%s: %s =%s became %s =%s", s.Name, a,
					short(c.Value.String()), short(c.Formula), short(got.Value.String()), short(got.Formula)))
			}
		})
	}
	return out, n
}

func sameSpill(p, q *sheet.Spill) bool {
	if p == nil || q == nil {
		return p == q
	}
	if p.Rows != q.Rows || p.Cols != q.Cols {
		return false
	}
	for i := range p.V {
		if !same(p.V[i], q.V[i]) {
			return false
		}
	}
	return true
}

// same compares values: numbers to seven digits (files of other programs
// do not store all digits), and an empty text is an empty cell.
func same(a, b sheet.Value) bool {
	if a.Kind == sheet.Number && b.Kind == sheet.Number {
		d := math.Abs(a.Num - b.Num)
		return d <= 1e-9 || d <= 1e-7*math.Max(math.Abs(a.Num), math.Abs(b.Num))
	}
	blank := func(v sheet.Value) bool { return v.Kind == sheet.Empty || v.Kind == sheet.Text && v.Str == "" }
	return a.Equal(b) || blank(a) && blank(b)
}

func short(s string) string {
	if len(s) > 100 {
		s = s[:100] + "..."
	}
	return strings.Trim(strconv.Quote(s), `"`)
}

func sorted[V any](cells map[sheet.Addr]V) []sheet.Addr {
	list := make([]sheet.Addr, 0, len(cells))
	for a := range cells {
		list = append(list, a)
	}
	// By column, so that runs of cells become ranges in the list.
	sort.Slice(list, func(i, j int) bool {
		if list[i].Col != list[j].Col {
			return list[i].Col < list[j].Col
		}
		return list[i].Row < list[j].Row
	})
	return list
}

func readKnown() (map[group]map[sheet.Addr]bool, error) {
	data, err := os.ReadFile(known)
	if err != nil {
		return nil, err
	}
	out := map[group]map[sheet.Addr]bool{}
	for i, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("%s:%d: %d fields, want 4", known, i+1, len(f))
		}
		name, err := strconv.Unquote(f[2])
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %v", known, i+1, err)
		}
		cells := map[sheet.Addr]bool{}
		for _, part := range strings.Fields(f[3]) {
			r, ok := sheet.ParseRange(part)
			if !ok {
				return nil, fmt.Errorf("%s:%d: bad cells %q", known, i+1, part)
			}
			for row := r.From.Row; row <= r.To.Row; row++ {
				for col := r.From.Col; col <= r.To.Col; col++ {
					cells[sheet.Addr{Row: row, Col: col}] = true
				}
			}
		}
		out[group{f[0], f[1], name}] = cells
	}
	return out, nil
}

func writeKnown(all found) error {
	var lines []string
	for g, cells := range all {
		var parts []string
		list := sorted(cells)
		for i := 0; i < len(list); {
			j := i + 1
			for j < len(list) && list[j].Col == list[i].Col && list[j].Row == list[j-1].Row+1 {
				j++
			}
			parts = append(parts, sheet.Range{From: list[i], To: list[j-1]}.String())
			i = j
		}
		lines = append(lines, g.file+"\t"+g.kind+"\t"+strconv.Quote(g.sheet)+"\t"+strings.Join(parts, " ")+"\n")
	}
	sort.Strings(lines)
	return os.WriteFile(known, []byte(strings.Join(lines, "")), 0o644)
}
