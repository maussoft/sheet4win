package sheet

import "sort"

// ArrayKind tells how a formula that gives more than one value is shown.
type ArrayKind uint8

const (
	// OneValue is a formula of before dynamic arrays: it gives one value,
	// by implicit intersection where it has a range.
	OneValue ArrayKind = iota
	// Dynamic is a formula whose result spills into the cells next to it.
	Dynamic
	// Fixed is an array formula entered with Ctrl+Shift+Enter: its values
	// fill the Rows by Cols cells it was entered in.
	Fixed
)

// Spill is the result of an array formula, row by row. It is not changed
// once it is made, so copies of a cell share it.
type Spill struct {
	Rows, Cols int
	V          []Value
}

// Equal tells whether two results are the same.
func (p *Spill) Equal(q *Spill) bool {
	if p == nil || q == nil {
		return p == q
	}
	if p.Rows != q.Rows || p.Cols != q.Cols || len(p.V) != len(q.V) {
		return false
	}
	for i := range p.V {
		if p.V[i] != q.V[i] {
			return false
		}
	}
	return true
}

// Area is the range the array formula at a fills.
func (p *Spill) Area(a Addr) Range {
	return Range{From: a, To: Addr{Row: a.Row + p.Rows - 1, Col: a.Col + p.Cols - 1}}
}

// SetSpills records which ranges hold the results of array formulas; the
// formula is in the first cell of each. They may not overlap.
func (s *Sheet) SetSpills(areas []Range) {
	s.spills = areas
	s.spillCols = nil
	if len(areas) == 0 {
		return
	}
	s.spillCols = map[int][]Range{}
	for _, r := range areas {
		for c := r.From.Col; c <= r.To.Col; c++ {
			s.spillCols[c] = append(s.spillCols[c], r)
		}
	}
	for _, list := range s.spillCols {
		sort.Slice(list, func(i, j int) bool { return list[i].From.Row < list[j].From.Row })
	}
}

// Spills are the ranges with the results of array formulas.
func (s *Sheet) Spills() []Range { return s.spills }

// SpillAt is the range of the array formula whose result covers a; the
// formula itself is in its first cell.
func (s *Sheet) SpillAt(a Addr) (Range, bool) {
	list := s.spillCols[a.Col]
	i := sort.Search(len(list), func(i int) bool { return list[i].To.Row >= a.Row })
	if i < len(list) && list[i].From.Row <= a.Row {
		return list[i], true
	}
	return Range{}, false
}

// filled tells whether a cell has content of its own.
func (c *Cell) filled() bool { return c != nil && (c.Value.Kind != Empty || c.Formula != "") }

// spilled is the value an array formula in another cell gives at a.
func (s *Sheet) spilled(a Addr) (Value, bool) {
	if s.spillCols == nil {
		return Value{}, false
	}
	r, ok := s.SpillAt(a)
	if !ok || r.From == a {
		return Value{}, false
	}
	from := s.cells[r.From]
	if from == nil || from.Spill == nil {
		return Value{}, false
	}
	p := from.Spill
	i, j := a.Row-r.From.Row, a.Col-r.From.Col
	if i >= p.Rows || j >= p.Cols {
		return Value{}, false
	}
	return p.V[i*p.Cols+j], true
}

// IsSpilled tells whether the value at a comes from an array formula in
// another cell.
func (s *Sheet) IsSpilled(a Addr) bool {
	if s.cells[a].filled() {
		return false
	}
	_, ok := s.spilled(a)
	return ok
}

// Shown is the cell at a as it is shown: its own, or with the value that an
// array formula spills in it. It returns nil when there is nothing, and may
// not be changed.
func (s *Sheet) Shown(a Addr) *Cell {
	c := s.cells[a]
	if c.filled() {
		return c
	}
	v, ok := s.spilled(a)
	if !ok {
		return c
	}
	out := &Cell{Value: v}
	if c != nil {
		out.Style = c.Style
	}
	return out
}

// ShownAddrs is like Addrs, with the cells that array formulas spill in.
func (s *Sheet) ShownAddrs() []Addr {
	list := s.Addrs()
	if len(s.spills) == 0 {
		return list
	}
	n := len(list)
	for _, r := range s.spills {
		for row := r.From.Row; row <= r.To.Row; row++ {
			for col := r.From.Col; col <= r.To.Col; col++ {
				a := Addr{Row: row, Col: col}
				if s.cells[a] == nil {
					list = append(list, a)
				}
			}
		}
	}
	if len(list) > n {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Row != list[j].Row {
				return list[i].Row < list[j].Row
			}
			return list[i].Col < list[j].Col
		})
	}
	return list
}
