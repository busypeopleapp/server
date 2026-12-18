package workhours

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// MaxRangesPerDay is the most working ranges of a day.
	MaxRangesPerDay = 6
	// dayMinutes is the length of a day, in minutes: the end of the last
	// range ("24:00").
	dayMinutes = 24 * 60
)

// ErrInvalidSchedule is returned for a working range that is not
// "HH:MM"-"HH:MM" within a day, ending after it starts, or ranges of a day
// that overlap, or are more than [MaxRangesPerDay].
var ErrInvalidSchedule = errors.New("invalid schedule")

// dayNames name the week days in the schedule's JSON, by [time.Weekday].
var dayNames = [7]string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// Range is a span of local time of a day, in minutes after midnight:
// [Start, End). End is 1440 for a range going on until midnight.
type Range struct {
	Start int
	End   int
}

// Schedule is the working ranges of each week day, by [time.Weekday], in
// order. A day without ranges is not worked.
type Schedule [7][]Range

// DefaultSchedule is Monday to Friday, 8:00 to 20:00.
func DefaultSchedule() Schedule {
	var s Schedule
	for d := time.Monday; d <= time.Friday; d++ {
		s[d] = []Range{{Start: 8 * 60, End: 20 * 60}}
	}
	return s
}

// Validate checks each day's ranges: within the day, ending after they
// start, in order and apart, at most [MaxRangesPerDay].
func (s Schedule) Validate() error {
	for _, ranges := range s {
		if len(ranges) > MaxRangesPerDay {
			return ErrInvalidSchedule
		}
		for k, r := range ranges {
			if r.Start < 0 || r.End > dayMinutes || r.End <= r.Start || k > 0 && r.Start < ranges[k-1].End {
				return ErrInvalidSchedule
			}
		}
	}
	return nil
}

// Contains tells whether a moment, read in `loc`, falls in a working range.
func (s Schedule) Contains(t time.Time, loc *time.Location) bool {
	t = t.In(loc)
	at := secondOfDay(t)
	return slices.ContainsFunc(s[t.Weekday()], func(r Range) bool { return at >= r.Start*60 && at < r.End*60 })
}

// Fits tells whether [start, end), read in `loc`, lies within one working
// range of start's day. An end at the next midnight ends the day.
func (s Schedule) Fits(start, end time.Time, loc *time.Location) bool {
	start, end = start.In(loc), end.In(loc)
	from, to := secondOfDay(start), secondOfDay(end)
	y, m, d := start.Date()
	if next := time.Date(y, m, d+1, 0, 0, 0, 0, loc); end.Equal(next) {
		to = dayMinutes * 60
	} else if ey, em, ed := end.Date(); ey != y || em != m || ed != d {
		return false
	}
	return slices.ContainsFunc(s[start.Weekday()], func(r Range) bool {
		return from >= r.Start*60 && from < r.End*60 && to <= r.End*60
	})
}

// MarshalJSON writes the schedule as {"monday": [{"start": "08:00",
// "end": "12:00"}, ...], ...}, every day present.
func (s Schedule) MarshalJSON() ([]byte, error) {
	out := make(map[string][]rangeJSON, len(dayNames))
	for d, name := range dayNames {
		ranges := make([]rangeJSON, 0, len(s[d]))
		for _, r := range s[d] {
			ranges = append(ranges, rangeJSON{Start: clock(r.Start), End: clock(r.End)})
		}
		out[name] = ranges
	}
	return json.Marshal(out)
}

// UnmarshalJSON reads the form [Schedule.MarshalJSON] writes; days left
// out are not worked. The ranges of a day are put in order.
func (s *Schedule) UnmarshalJSON(data []byte) error {
	var in map[string][]rangeJSON
	if err := json.Unmarshal(data, &in); err != nil {
		return ErrInvalidSchedule
	}
	var out Schedule
	for name, ranges := range in {
		d := slices.Index(dayNames[:], strings.ToLower(name))
		if d < 0 {
			return ErrInvalidSchedule
		}
		for _, r := range ranges {
			start, okStart := parseClock(r.Start)
			end, okEnd := parseClock(r.End)
			if !okStart || !okEnd {
				return ErrInvalidSchedule
			}
			out[d] = append(out[d], Range{Start: start, End: end})
		}
		slices.SortFunc(out[d], func(a, b Range) int { return a.Start - b.Start })
	}
	*s = out
	return nil
}

// rangeJSON is a working range in the schedule's JSON.
type rangeJSON struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// secondOfDay is the seconds of `t` after its local midnight, as a clock
// reads it.
func secondOfDay(t time.Time) int {
	return t.Hour()*3600 + t.Minute()*60 + t.Second()
}

// clock writes minutes after midnight as "HH:MM".
func clock(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

// parseClock reads "HH:MM", "24:00" included.
func parseClock(v string) (int, bool) {
	var h, m int
	if n, err := fmt.Sscanf(v, "%d:%d", &h, &m); err != nil || n != 2 || len(v) != 5 {
		return 0, false
	}
	if h < 0 || m < 0 || m > 59 || h > 24 || h == 24 && m != 0 {
		return 0, false
	}
	return h*60 + m, true
}
