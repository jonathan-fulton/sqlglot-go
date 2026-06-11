package optimizer

// Python date/datetime semantics for optimizer/simplify.py: a faithful
// equivalent of datetime.date / datetime.datetime values plus the subset of
// dateutil.relativedelta used by simplify's interval() helper (month
// arithmetic with end-of-month clamping, week/day deltas, time deltas that
// promote dates to datetimes).

import (
	"strings"
	"time"
)

// unsupportedUnitError mirrors simplify.UnsupportedUnit; it is raised via
// panic and recovered at the @catch(...) rule boundaries.
type unsupportedUnitError struct{ unit string }

func (e unsupportedUnitError) Error() string { return "Unsupported unit: " + e.unit }

// pyDate is a datetime.date (isDatetime=false) or datetime.datetime value.
type pyDate struct {
	t          time.Time // always UTC
	isDatetime bool
}

func newDate(year, month, day int) pyDate {
	return pyDate{t: time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)}
}

// date mirrors datetime.date(): drops the time component.
func (d pyDate) date() pyDate {
	y, m, day := d.t.Date()
	return newDate(y, int(m), day)
}

// asDatetime mirrors cast_as_datetime's date -> datetime promotion.
func (d pyDate) asDatetime() pyDate {
	d.isDatetime = true
	return d
}

// weekday mirrors date.weekday(): Monday == 0 ... Sunday == 6.
func (d pyDate) weekday() int {
	return (int(d.t.Weekday()) + 6) % 7
}

func (d pyDate) equal(other pyDate) bool {
	// Python: date(...) == datetime(...) is always False.
	return d.isDatetime == other.isDatetime && d.t.Equal(other.t)
}

// cmp orders two values of the same kind; mixed date/datetime ordering
// raises TypeError in Python, callers must avoid it.
func (d pyDate) cmp(other pyDate) int {
	if d.t.Before(other.t) {
		return -1
	}
	if d.t.After(other.t) {
		return 1
	}
	return 0
}

// String mirrors str(date) / str(datetime).
func (d pyDate) String() string {
	if !d.isDatetime {
		return d.t.Format("2006-01-02")
	}
	if d.t.Nanosecond() != 0 {
		return d.t.Format("2006-01-02 15:04:05.000000")
	}
	return d.t.Format("2006-01-02 15:04:05")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// parseISODate parses the YYYY-MM-DD prefix.
func parseISODate(s string) (int, int, int, bool) {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return 0, 0, 0, false
	}
	if !isDigits(s[:4]) || !isDigits(s[5:7]) || !isDigits(s[8:10]) {
		return 0, 0, 0, false
	}
	y := atoi(s[:4])
	m := atoi(s[5:7])
	d := atoi(s[8:10])
	if m < 1 || m > 12 || d < 1 || d > daysInMonth(y, m) {
		return 0, 0, 0, false
	}
	return y, m, d, true
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

func daysInMonth(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// pyFromISOFormat mirrors datetime.fromisoformat for the common forms:
// "YYYY-MM-DD[ T]HH:MM[:SS[.ffffff]][+HH:MM|Z]". Returns ok=false where
// Python would raise ValueError.
func pyFromISOFormat(s string) (pyDate, bool) {
	if len(s) < 10 {
		return pyDate{}, false
	}
	y, mo, d, ok := parseISODate(s[:10])
	if !ok {
		return pyDate{}, false
	}
	rest := s[10:]
	if rest == "" {
		return pyDate{t: time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC), isDatetime: true}, true
	}
	if rest[0] != ' ' && rest[0] != 'T' {
		return pyDate{}, false
	}
	rest = rest[1:]

	// Split off a timezone suffix, if any.
	tz := ""
	if strings.HasSuffix(rest, "Z") {
		tz = "Z"
		rest = rest[:len(rest)-1]
	} else if i := strings.IndexAny(rest, "+"); i >= 0 {
		tz = rest[i:]
		rest = rest[:i]
	} else if i := strings.LastIndexByte(rest, '-'); i >= 0 {
		tz = rest[i:]
		rest = rest[:i]
	}

	frac := 0
	if i := strings.IndexByte(rest, '.'); i >= 0 {
		fracStr := rest[i+1:]
		if !isDigits(fracStr) || len(fracStr) > 9 {
			return pyDate{}, false
		}
		for len(fracStr) < 9 {
			fracStr += "0"
		}
		frac = atoi(fracStr)
		rest = rest[:i]
	}

	var h, mi, sec int
	switch len(rest) {
	case 5: // HH:MM
		if rest[2] != ':' || !isDigits(rest[:2]) || !isDigits(rest[3:]) {
			return pyDate{}, false
		}
		h, mi = atoi(rest[:2]), atoi(rest[3:])
	case 8: // HH:MM:SS
		if rest[2] != ':' || rest[5] != ':' ||
			!isDigits(rest[:2]) || !isDigits(rest[3:5]) || !isDigits(rest[6:]) {
			return pyDate{}, false
		}
		h, mi, sec = atoi(rest[:2]), atoi(rest[3:5]), atoi(rest[6:])
	default:
		return pyDate{}, false
	}
	if h > 23 || mi > 59 || sec > 59 {
		return pyDate{}, false
	}

	loc := time.UTC
	switch {
	case tz == "" || tz == "Z":
	case len(tz) == 6 && (tz[0] == '+' || tz[0] == '-') && tz[3] == ':' &&
		isDigits(tz[1:3]) && isDigits(tz[4:]):
		offset := atoi(tz[1:3])*3600 + atoi(tz[4:])*60
		if tz[0] == '-' {
			offset = -offset
		}
		loc = time.FixedZone(tz, offset)
	default:
		return pyDate{}, false
	}

	return pyDate{t: time.Date(y, time.Month(mo), d, h, mi, sec, frac, loc), isDatetime: true}, true
}

// relativeDelta is the subset of dateutil.relativedelta produced by
// simplify.interval(): months, days, and an absolute time delta.
type relativeDelta struct {
	months  int
	days    int
	seconds int
}

// interval mirrors simplify.interval(unit, n); panics with
// unsupportedUnitError for unknown units (caught at rule boundaries).
func interval(unit string, n int) relativeDelta {
	switch unit {
	case "year":
		return relativeDelta{months: 12 * n}
	case "quarter":
		return relativeDelta{months: 3 * n}
	case "month":
		return relativeDelta{months: n}
	case "week":
		return relativeDelta{days: 7 * n}
	case "day":
		return relativeDelta{days: n}
	case "hour":
		return relativeDelta{seconds: 3600 * n}
	case "minute":
		return relativeDelta{seconds: 60 * n}
	case "second":
		return relativeDelta{seconds: n}
	}
	panic(unsupportedUnitError{unit: unit})
}

func (rd relativeDelta) negate() relativeDelta {
	return relativeDelta{months: -rd.months, days: -rd.days, seconds: -rd.seconds}
}

// addDelta mirrors date/datetime + relativedelta: months applied with
// end-of-month clamping, then days, then the time component (which promotes
// a date to a datetime, like dateutil).
func (d pyDate) addDelta(rd relativeDelta) pyDate {
	t := d.t
	if rd.months != 0 {
		y, m, day := t.Date()
		total := int(m) - 1 + rd.months
		newY := y + total/12
		newM := total%12 + 1
		if newM <= 0 {
			newM += 12
			newY--
		}
		if dim := daysInMonth(newY, newM); day > dim {
			day = dim
		}
		h, mi, s := t.Clock()
		t = time.Date(newY, time.Month(newM), day, h, mi, s, t.Nanosecond(), t.Location())
	}
	if rd.days != 0 {
		t = t.AddDate(0, 0, rd.days)
	}
	isDatetime := d.isDatetime
	if rd.seconds != 0 {
		t = t.Add(time.Duration(rd.seconds) * time.Second)
		isDatetime = true
	}
	return pyDate{t: t, isDatetime: isDatetime}
}

func (d pyDate) subDelta(rd relativeDelta) pyDate { return d.addDelta(rd.negate()) }

// dateFloor mirrors simplify.date_floor.
func dateFloor(d pyDate, unit string, weekOffset int) pyDate {
	y, m, _ := d.t.Date()
	replace := func(month, day int) pyDate {
		h, mi, s := d.t.Clock()
		return pyDate{
			t:          time.Date(y, time.Month(month), day, h, mi, s, d.t.Nanosecond(), d.t.Location()),
			isDatetime: d.isDatetime,
		}
	}
	switch unit {
	case "year":
		return replace(1, 1)
	case "quarter":
		switch {
		case m <= 3:
			return replace(1, 1)
		case m <= 6:
			return replace(4, 1)
		case m <= 9:
			return replace(7, 1)
		default:
			return replace(10, 1)
		}
	case "month":
		return replace(int(m), 1)
	case "week":
		// Assuming week starts on Monday (0) and ends on Sunday (6)
		return d.addDelta(relativeDelta{days: -(d.weekday() - weekOffset)})
	case "day":
		return d
	}
	panic(unsupportedUnitError{unit: unit})
}

// dateCeil mirrors simplify.date_ceil.
func dateCeil(d pyDate, unit string, weekOffset int) pyDate {
	floor := dateFloor(d, unit, weekOffset)
	if floor.equal(d) {
		return d
	}
	return floor.addDelta(interval(unit, 1))
}
