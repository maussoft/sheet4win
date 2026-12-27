package edit

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/maussoft/sheet4win/internal/sheet"
)

// FillSeries extends the cells of src over dst by dragging the fill
// handle: dst contains src and extends it down, up, right or left. Each
// line (column when filling down or up, row otherwise) continues on its
// own:
//
//   - two or more numbers continue their linear trend (1, 3 gives 5, 7);
//   - a single number or date is copied, unless step is not 0, when it
//     counts up by step (Ctrl while dragging gives 1 for a single number);
//   - text ending in a number counts up ("Item 1", "Item 2");
//   - names of months and weekdays continue ("Jan", "Feb");
//   - formulas are copied with their references adjusted;
//   - anything else repeats.
func (d *Doc) FillSeries(si int, src, dst sheet.Range, step float64) {
	if d.Sheet(si) == nil {
		return
	}
	src, dst = src.Norm(), dst.Norm()
	vertical := dst.Cols() == src.Cols()
	d.begin("Fill", false)
	if vertical {
		for col := dst.From.Col; col <= dst.To.Col; col++ {
			var line []sheet.Addr
			for row := src.From.Row; row <= src.To.Row; row++ {
				line = append(line, sheet.Addr{Row: row, Col: col})
			}
			if dst.From.Row < src.From.Row { // upwards
				var targets []sheet.Addr
				for row := src.From.Row - 1; row >= dst.From.Row; row-- {
					targets = append(targets, sheet.Addr{Row: row, Col: col})
				}
				d.extend(si, reverse(line), targets, step, -1)
			} else {
				var targets []sheet.Addr
				for row := src.To.Row + 1; row <= dst.To.Row; row++ {
					targets = append(targets, sheet.Addr{Row: row, Col: col})
				}
				d.extend(si, line, targets, step, 1)
			}
		}
	} else {
		for row := dst.From.Row; row <= dst.To.Row; row++ {
			var line []sheet.Addr
			for col := src.From.Col; col <= src.To.Col; col++ {
				line = append(line, sheet.Addr{Row: row, Col: col})
			}
			var targets []sheet.Addr
			if dst.From.Col < src.From.Col {
				for col := src.From.Col - 1; col >= dst.From.Col; col-- {
					targets = append(targets, sheet.Addr{Row: row, Col: col})
				}
				d.extend(si, reverse(line), targets, step, -1)
			} else {
				for col := src.To.Col + 1; col <= dst.To.Col; col++ {
					targets = append(targets, sheet.Addr{Row: row, Col: col})
				}
				d.extend(si, line, targets, step, 1)
			}
		}
	}
	d.commit()
}

func reverse(a []sheet.Addr) []sheet.Addr {
	out := make([]sheet.Addr, len(a))
	for i, x := range a {
		out[len(a)-1-i] = x
	}
	return out
}

var trailingNumber = regexp.MustCompile(`^(.*?)(\d+)$`)

// extend fills targets from the cells of line, in order.
func (d *Doc) extend(si int, line, targets []sheet.Addr, step float64, dir int) {
	s := d.WB.Sheets[si]
	cells := make([]*sheet.Cell, len(line))
	for i, a := range line {
		cells[i] = s.Shown(a)
	}
	// All numbers (no formulas): a linear trend.
	nums := make([]float64, 0, len(cells))
	for _, c := range cells {
		if c == nil || c.Formula != "" || c.Value.Kind != sheet.Number {
			nums = nil
			break
		}
		nums = append(nums, c.Value.Num)
	}
	if len(nums) > 0 {
		var slope, last float64
		switch {
		case len(nums) >= 2:
			slope, last = trend(nums)
		default:
			slope, last = step*float64(dir), nums[0]
		}
		for k, a := range targets {
			c := copyCell(cells[(k+len(cells))%len(cells)])
			c.Value = sheet.Num(roundSeries(last + slope*float64(k+1)))
			d.set(si, a, c)
		}
		return
	}
	// Text with a number at the end, or names of months and days, when
	// all source cells are such text of one kind.
	if next := textSeries(cells, dir); next != nil {
		for k, a := range targets {
			c := copyCell(cells[k%len(cells)])
			c.Value = sheet.Str(next(k + 1))
			d.set(si, a, c)
		}
		return
	}
	// Repeat, adjusting formulas.
	for k, a := range targets {
		from := line[k%len(line)]
		d.set(si, a, d.shifted(si, from, a))
	}
}

// trend is the least squares line through nums at 0, 1, 2...: its slope,
// and its value at the last point.
func trend(nums []float64) (slope, last float64) {
	n := float64(len(nums))
	var sx, sy, sxx, sxy float64
	for i, y := range nums {
		x := float64(i)
		sx += x
		sy += y
		sxx += x * x
		sxy += x * y
	}
	slope = (n*sxy - sx*sy) / (n*sxx - sx*sx)
	intercept := (sy - slope*sx) / n
	return slope, intercept + slope*(n-1)
}

// roundSeries removes the noise of float steps (0.1+0.2) at 15 digits.
func roundSeries(f float64) float64 {
	g, err := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 15, 64), 64)
	if err != nil {
		return f
	}
	return g
}

var (
	monthsShort = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	monthsLong  = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	daysShort   = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	daysLong    = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	nameLists   = [][]string{monthsLong, monthsShort, daysLong, daysShort}
)

// textSeries returns the k-th text after the last of cells, or nil when
// the cells are not a text series. A single cell counts in direction dir
// (1 or -1).
func textSeries(cells []*sheet.Cell, dir int) func(k int) string {
	texts := make([]string, len(cells))
	for i, c := range cells {
		if c == nil || c.Formula != "" || c.Value.Kind != sheet.Text {
			return nil
		}
		texts[i] = c.Value.Str
	}
	// Names of months or days, in the case of the last one.
	for _, list := range nameLists {
		idx := make([]int, len(texts))
		ok := true
		for i, t := range texts {
			idx[i] = indexFold(list, t)
			if idx[i] < 0 {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		step := dir
		if len(idx) >= 2 {
			step = ((idx[1]-idx[0])%len(list) + len(list)) % len(list)
			if step == 0 {
				step = 1
			}
		}
		last := texts[len(texts)-1]
		return func(k int) string {
			name := list[((idx[len(idx)-1]+step*k)%len(list)+len(list))%len(list)]
			return matchCase(name, last)
		}
	}
	// A common prefix and a trailing number.
	var prefix string
	var nums []float64
	width := 0
	for i, t := range texts {
		m := trailingNumber.FindStringSubmatch(t)
		if m == nil || i > 0 && m[1] != prefix {
			return nil
		}
		prefix = m[1]
		n, _ := strconv.ParseFloat(m[2], 64)
		nums = append(nums, n)
		if strings.HasPrefix(m[2], "0") {
			width = len(m[2])
		}
	}
	step, last := float64(dir), nums[len(nums)-1]
	if len(nums) >= 2 {
		step, last = trend(nums)
	}
	return func(k int) string {
		n := int64(last + step*float64(k) + 0.5)
		if last+step*float64(k) < 0 {
			n = -n
		}
		s := strconv.FormatInt(max(n, 0), 10)
		for len(s) < width {
			s = "0" + s
		}
		return prefix + s
	}
}

func indexFold(list []string, s string) int {
	for i, x := range list {
		if strings.EqualFold(x, s) {
			return i
		}
	}
	return -1
}

// matchCase gives name the case of like: upper, lower or as listed.
func matchCase(name, like string) string {
	switch like {
	case strings.ToUpper(like):
		return strings.ToUpper(name)
	case strings.ToLower(like):
		return strings.ToLower(name)
	}
	return name
}
