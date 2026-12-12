package marking

import (
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 9, 7, 10, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

func TestTheDeadlineIsTheEarlierOfTimeLimitAndClose(t *testing.T) {
	w := Window{Due: at(120), Minutes: 60}

	if got := w.Deadline(at(0)); !got.Equal(at(60)) {
		t.Errorf("started early: %s, want the full hour", got.Sub(t0))
	}
	if got := w.Deadline(at(110)); !got.Equal(at(120)) {
		t.Errorf("started late: %s, want cut at the close", got.Sub(t0))
	}
	if got := (Window{Due: at(120)}).Deadline(at(5)); !got.Equal(at(120)) {
		t.Errorf("no limit: %s, want the close", got.Sub(t0))
	}
}

func TestStartingNeedsAnOpenWindow(t *testing.T) {
	opens := at(30)
	late := at(180)
	w := Window{Opens: &opens, Due: at(120), LateUntil: &late}

	if err := w.CanStart(at(0)); err != ErrNotOpen {
		t.Errorf("before opening: %v", err)
	}
	if err := w.CanStart(at(150)); err != nil {
		t.Errorf("in the late window: %v", err)
	}
	if err := w.CanStart(at(180)); err != ErrClosed {
		t.Errorf("at the late cut-off: %v", err)
	}
	if !w.Late(at(121)) || w.Late(at(120)) {
		t.Error("late is after the due time, not at it")
	}
}

func TestChoicesMarkAllOrNothing(t *testing.T) {
	q := Question{Kind: Multi, Picks: []int{0, 2}, Points: 4}

	for _, c := range []struct {
		picked []int
		want   int
	}{
		{[]int{2, 0}, 4},
		{[]int{0, 2, 2}, 4},
		{[]int{0}, 0},
		{[]int{0, 1, 2}, 0},
		{nil, 0},
	} {
		if got, done := Mark(q, Answer{Picked: c.picked}); got != c.want || !done {
			t.Errorf("picked %v: %d (done %v), want %d", c.picked, got, done, c.want)
		}
	}

	// A question with no right answer set cannot be won by picking nothing.
	if got, _ := Mark(Question{Kind: Choice, Points: 1}, Answer{}); got != 0 {
		t.Error("an empty pick matched an empty key")
	}
}

func TestShortAnswersAreComparedFairly(t *testing.T) {
	q := Question{Kind: Short, Accepted: []string{"Photosynthesis", "3.5"}, Points: 2}

	for given, want := range map[string]int{
		"  photosynthesis. ": 2,
		"PHOTO SYNTHESIS":    0,
		"3.50":               2,
		"7/2":                0,
		"":                   0,
	} {
		if got, done := Mark(q, Answer{Text: given}); got != want || !done {
			t.Errorf("%q: %d (done %v), want %d", given, got, done, want)
		}
	}

	if _, done := Mark(Question{Kind: Short, Points: 1}, Answer{Text: "anything"}); done {
		t.Error("a short answer with no key should wait for the tutor")
	}
}

func TestWrittenAnswersWaitForAPerson(t *testing.T) {
	if _, done := Mark(Question{Kind: Long, Points: 5}, Answer{Text: "an essay"}); done {
		t.Error("a long answer was marked by itself")
	}
	if _, done := Mark(Question{Kind: File, Points: 5}, Answer{HasFile: true}); done {
		t.Error("a file was marked by itself")
	}
	if got, done := Mark(Question{Kind: File, Points: 5}, Answer{}); got != 0 || !done {
		t.Error("nothing handed in should simply be zero")
	}
}

func TestMarksShowOnlyWhenThePolicySaysSo(t *testing.T) {
	closes := at(60)
	for _, c := range []struct {
		policy           string
		now              time.Time
		released, graded bool
		want             bool
	}{
		{OnSubmit, at(0), false, true, true},
		{OnSubmit, at(0), false, false, false},
		{AfterDue, at(30), false, true, false},
		{AfterDue, at(60), false, true, true},
		{Manual, at(90), false, true, false},
		{Manual, at(90), true, true, true},
	} {
		if got := ShowMark(c.policy, c.now, closes, c.released, c.graded); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestEachStudentGetsTheirOwnStableOrder(t *testing.T) {
	ids := []string{"q1", "q2", "q3", "q4", "q5", "q6"}

	a1, a2 := Order(ids, "attempt-a"), Order(ids, "attempt-a")
	if !slices.Equal(a1, a2) {
		t.Error("the same attempt got two orders")
	}
	if slices.Equal(a1, Order(ids, "attempt-b")) && slices.Equal(a1, Order(ids, "attempt-c")) {
		t.Error("three attempts got the same order")
	}

	sorted := slices.Clone(a1)
	slices.Sort(sorted)
	if !slices.Equal(sorted, ids) {
		t.Errorf("questions were lost or duplicated: %v", a1)
	}
}
