package timetable

import (
	"testing"
	"time"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	z, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("no zone data for %s: %v", name, err)
	}
	return z
}

func TestAWeekOfWeekdayClasses(t *testing.T) {
	kolkata := zone(t, "Asia/Kolkata")
	days, _ := DaysOf(time.Monday, time.Wednesday, time.Friday)
	p := Plan{Days: days, Clock: "16:00", Minutes: 90, Zone: kolkata, First: "2026-09-01"}

	from := time.Date(2026, 9, 7, 0, 0, 0, 0, kolkata) // a Monday
	slots, err := p.Between(from, from.AddDate(0, 0, 7))
	if err != nil {
		t.Fatal(err)
	}

	if len(slots) != 3 {
		t.Fatalf("got %d slots, want Mon, Wed and Fri", len(slots))
	}
	want := time.Date(2026, 9, 7, 10, 30, 0, 0, time.UTC)
	if !slots[0].Start.Equal(want) || slots[0].End.Sub(slots[0].Start) != 90*time.Minute {
		t.Errorf("first slot = %+v, want 10:30 UTC for 90 minutes", slots[0])
	}
}

// 4pm in London is 15:00 UTC in summer and 16:00 UTC in winter. The tutor still
// teaches at 4pm, so the UTC time has to move with the clocks.
func TestTheWallClockSurvivesDaylightSaving(t *testing.T) {
	london := zone(t, "Europe/London")
	days, _ := DaysOf(time.Saturday, time.Sunday, time.Monday)
	p := Plan{Days: days, Clock: "16:00", Minutes: 60, Zone: london, First: "2026-10-01"}

	from := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	slots, err := p.Between(from, from.AddDate(0, 0, 3))
	if err != nil {
		t.Fatal(err)
	}

	if len(slots) != 3 {
		t.Fatalf("got %d slots, want 3", len(slots))
	}
	if slots[0].Start.Hour() != 15 || slots[1].Start.Hour() != 16 {
		t.Errorf("UTC hours = %d then %d, want 15 then 16 after the clocks go back", slots[0].Start.Hour(), slots[1].Start.Hour())
	}
}

func TestAOneOffMeetsOnce(t *testing.T) {
	p := Plan{Clock: "18:30", Minutes: 60, Zone: time.UTC, First: "2026-09-10", Last: "2026-09-10"}

	slots, err := p.Between(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 1 || slots[0].Start.Day() != 10 {
		t.Errorf("slots = %+v, want the one on the 10th", slots)
	}
}

func TestTheFirstAndLastDayAreKept(t *testing.T) {
	every, _ := DaysOf(time.Sunday, time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday)
	p := Plan{Days: every, Clock: "09:00", Minutes: 30, Zone: time.UTC, First: "2026-09-03", Last: "2026-09-05"}

	slots, _ := p.Between(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	if len(slots) != 3 {
		t.Errorf("got %d slots, want the 3rd, 4th and 5th", len(slots))
	}
}

func TestTheWindowIsHalfOpen(t *testing.T) {
	daily, _ := DaysOf(time.Thursday)
	p := Plan{Days: daily, Clock: "10:00", Minutes: 30, Zone: time.UTC, First: "2026-09-01"}
	at := time.Date(2026, 9, 3, 10, 0, 0, 0, time.UTC)

	if s, _ := p.Between(at, at.Add(time.Minute)); len(s) != 1 {
		t.Error("a slot starting exactly at from was left out")
	}
	if s, _ := p.Between(at.Add(-time.Hour), at); len(s) != 0 {
		t.Error("a slot starting exactly at to was kept")
	}
}

func TestBadPlansAreRefused(t *testing.T) {
	mon, _ := DaysOf(time.Monday)
	for name, p := range map[string]Plan{
		"bad clock":     {Days: mon, Clock: "4pm", Minutes: 60, Zone: time.UTC, First: "2026-09-01"},
		"too short":     {Days: mon, Clock: "16:00", Minutes: 2, Zone: time.UTC, First: "2026-09-01"},
		"no zone":       {Days: mon, Clock: "16:00", Minutes: 60, First: "2026-09-01"},
		"backwards":     {Days: mon, Clock: "16:00", Minutes: 60, Zone: time.UTC, First: "2026-09-10", Last: "2026-09-01"},
		"loose one-off": {Clock: "16:00", Minutes: 60, Zone: time.UTC, First: "2026-09-01", Last: "2026-09-05"},
	} {
		if err := p.Check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDaysRoundTrip(t *testing.T) {
	d, err := DaysOf(time.Monday, time.Friday)
	if err != nil {
		t.Fatal(err)
	}
	if got := d.List(); len(got) != 2 || got[0] != time.Monday || got[1] != time.Friday {
		t.Errorf("List() = %v", got)
	}
	if _, err := DaysOf(9); err == nil {
		t.Error("day 9 was accepted")
	}
}
