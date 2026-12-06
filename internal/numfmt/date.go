// Package numfmt formats values with Excel number formats ("#,##0.00",
// "0%", "yyyy-mm-dd", "[h]:mm" and so on) and reads what is typed in a cell
// ("12%", "$1,200", "2024-03-01", "1:30 PM") into a value and a format.
package numfmt

import (
	"math"
	"time"
)

// Dates are serial numbers: days since 1899-12-30, so 1 is 1900-01-01.
// Like Lotus 1-2-3, Excel counts a 1900-02-29 that never was: serial 60.
// Serials 1 to 59 are therefore one day further from the epoch than the
// calendar says. In the 1904 date system of old Mac files, 0 is
// 1904-01-01 and there is no such quirk.
var (
	epoch1900 = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	epoch1904 = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
)

// Days1904 is the number of days between the two epochs: the 1900 serial
// of 1904-01-01.
const Days1904 = 1462

// FromSerial converts a serial date to a time (UTC), rounded to the
// millisecond. Serial 60, the fake leap day, comes out as 1900-02-28.
func FromSerial(serial float64, date1904 bool) time.Time {
	serial = roundMs(serial)
	days := math.Floor(serial)
	ms := math.Round((serial - days) * 86400000)
	base := epoch1904
	if !date1904 {
		base = epoch1900
		if days < 60 {
			days++
		}
	}
	return base.AddDate(0, 0, int(days)).Add(time.Duration(ms) * time.Millisecond)
}

// ToSerial converts a time (its clock reading, the zone is ignored) to a
// serial date, the inverse of FromSerial.
func ToSerial(t time.Time, date1904 bool) float64 {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	secs := float64(t.Hour()*3600+t.Minute()*60+t.Second()) + float64(t.Nanosecond())/1e9
	base := epoch1904
	if !date1904 {
		base = epoch1900
	}
	// Whole days by Unix time: time.Duration would overflow after 292 years.
	days := float64((d.Unix() - base.Unix()) / 86400)
	if !date1904 && days < 61 {
		days--
	}
	return days + secs/86400
}

// DateSerial is the serial of a calendar date; months and days out of
// range roll over as in DATE(): month 13 is January of the next year.
func DateSerial(y, m, d int, date1904 bool) float64 {
	t := time.Date(y, time.Month(1), 1, 0, 0, 0, 0, time.UTC).AddDate(0, m-1, d-1)
	return ToSerial(t, date1904)
}

func roundMs(serial float64) float64 {
	return math.Round(serial*86400000) / 86400000
}

// Parts is a serial split into the calendar date and the time of day, as
// Excel shows them: serial 60 is 1900-02-29 and 0 is 1900-01-00.
type Parts struct {
	Year, Month, Day     int
	Hour, Minute, Second int
	Frac                 float64 // fraction of the second
	Weekday              int     // 0 is Sunday
}

// Split splits a serial date; negative serials are not dates and return
// false.
func Split(serial float64, date1904 bool) (Parts, bool) {
	if serial < 0 || serial >= 2958466 { // 10000-01-01
		return Parts{}, false
	}
	serial = roundMs(serial)
	var p Parts
	day := math.Floor(serial)
	switch {
	case !date1904 && day == 60:
		p.Year, p.Month, p.Day = 1900, 2, 29
	case !date1904 && day == 0:
		p.Year, p.Month, p.Day = 1900, 1, 0
	default:
		t := FromSerial(day, date1904)
		p.Year, p.Month, p.Day = t.Year(), int(t.Month()), t.Day()
	}
	ms := int64(math.Round((serial - day) * 86400000))
	p.Hour = int(ms / 3600000)
	p.Minute = int(ms / 60000 % 60)
	p.Second = int(ms / 1000 % 60)
	p.Frac = float64(ms%1000) / 1000
	p.Weekday = Weekday(serial, date1904)
	return p, true
}

// Weekday of a serial date, 0 is Sunday. Excel's serial 1 (1900-01-01) is
// a Sunday; it was a Monday, but the fake leap day shifts every weekday
// before March 1900, and Excel keeps that.
func Weekday(serial float64, date1904 bool) int {
	n := int(math.Floor(serial))
	if date1904 {
		n += Days1904
	}
	return ((n+6)%7 + 7) % 7
}
