// Package timetable turns a weekly plan ("Mon, Wed, Fri at 4pm for 90 minutes,
// Kolkata time") into the actual moments a class meets.
package timetable

import (
	"errors"
	"fmt"
	"time"
)

// Days is a weekday bitmask with bit 0 as Sunday, the same numbering time.Weekday uses.
type Days uint8

func DaysOf(list ...time.Weekday) (Days, error) {
	var d Days
	for _, w := range list {
		if w < time.Sunday || w > time.Saturday {
			return 0, fmt.Errorf("%d is not a day of the week", w)
		}
		d |= 1 << w
	}
	return d, nil
}

func (d Days) Has(w time.Weekday) bool {
	return d&(1<<w) != 0
}

func (d Days) List() []time.Weekday {
	out := []time.Weekday{}
	for w := time.Sunday; w <= time.Saturday; w++ {
		if d.Has(w) {
			out = append(out, w)
		}
	}
	return out
}

type Plan struct {
	Days    Days
	Clock   string // "16:00", on the wall clock where the tutor lives
	Minutes int
	Zone    *time.Location
	First   string // "2026-09-01"
	Last    string // "" while the class keeps running
}

// OneOff is a plan with no repeating days that meets once, on First.
func (p Plan) OneOff() bool {
	return p.Days == 0
}

type Slot struct {
	Start time.Time
	End   time.Time
}

const dayLayout = "2006-01-02"

func (p Plan) Check() error {
	if _, _, err := ParseClock(p.Clock); err != nil {
		return err
	}
	if p.Minutes < 5 || p.Minutes > 600 {
		return errors.New("a class runs for 5 minutes to 10 hours")
	}
	if p.Zone == nil {
		return errors.New("a class needs a time zone")
	}

	first, err := ParseDay(p.First)
	if err != nil {
		return err
	}
	if p.Last != "" {
		last, err := ParseDay(p.Last)
		if err != nil {
			return err
		}
		if last.Before(first) {
			return errors.New("the last day comes before the first")
		}
	}
	if p.OneOff() && p.Last != "" && p.Last != p.First {
		return errors.New("pick the days of the week it repeats on")
	}

	return nil
}

// Between lists meetings starting in [from, to), walking days in the plan's own
// zone so 4pm stays 4pm across a daylight-saving change.
func (p Plan) Between(from, to time.Time) ([]Slot, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}

	h, m, _ := ParseClock(p.Clock)
	first, _ := ParseDay(p.First)

	last := first
	if !p.OneOff() {
		last, _ = ParseDay(p.Last)
		// Open-ended: walk until a day past the window, plus one for zones ahead of UTC.
		if p.Last == "" {
			last = civil(to.In(p.Zone)).AddDate(0, 0, 1)
		}
	}

	// No need to walk days from long ago; start the day before the window.
	if start := civil(from.In(p.Zone)).AddDate(0, 0, -1); start.After(first) {
		first = start
	}

	var out []Slot
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		if !p.OneOff() && !p.Days.Has(day.Weekday()) {
			continue
		}

		// time.Date settles a clock time that falls in a DST gap onto a real instant.
		start := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, p.Zone)
		if start.Before(from) || !start.Before(to) {
			continue
		}

		out = append(out, Slot{Start: start.UTC(), End: start.Add(time.Duration(p.Minutes) * time.Minute).UTC()})
	}

	return out, nil
}

// civil is the calendar date of t as a UTC midnight, which makes adding days safe
// from the 23- and 25-hour days a real zone has.
func civil(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func ParseClock(s string) (int, int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, 0, fmt.Errorf("%q is not a time like 16:30", s)
	}
	return t.Hour(), t.Minute(), nil
}

func ParseDay(s string) (time.Time, error) {
	t, err := time.Parse(dayLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date like 2026-09-01", s)
	}
	return t, nil
}

// DayOf is the calendar date a moment falls on in a zone, as "2006-01-02".
func DayOf(t time.Time, zone *time.Location) string {
	return t.In(zone).Format(dayLayout)
}
