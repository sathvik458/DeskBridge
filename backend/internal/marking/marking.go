// Package marking holds classwork's rules with no storage in them: when an attempt
// starts and ends, how an answer scores, and when a mark may be seen.
package marking

import (
	"errors"
	"hash/fnv"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	Choice = "choice"
	Multi  = "multi"
	Short  = "short"
	Long   = "long"
	File   = "file"
)

// Grace covers the network: an answer sent in the last second of a test arrives a
// moment after the clock runs out and should still count.
const Grace = 30 * time.Second

var (
	ErrNotOpen = errors.New("this hasn't opened yet")
	ErrClosed  = errors.New("this has closed")
)

type Window struct {
	Opens     *time.Time
	Due       time.Time
	LateUntil *time.Time
	Minutes   int // 0 means no time limit
}

// Closes is the last moment anything is accepted: the late cut-off if there is
// one, otherwise the due time.
func (w Window) Closes() time.Time {
	if w.LateUntil != nil {
		return *w.LateUntil
	}
	return w.Due
}

func (w Window) CanStart(now time.Time) error {
	if w.Opens != nil && now.Before(*w.Opens) {
		return ErrNotOpen
	}
	if !now.Before(w.Closes()) {
		return ErrClosed
	}
	return nil
}

// Deadline for one student is their own time limit or the closing time, whichever
// comes first. Starting a 60-minute test ten minutes before it closes gives ten.
func (w Window) Deadline(started time.Time) time.Time {
	end := w.Closes()
	if w.Minutes > 0 {
		if own := started.Add(time.Duration(w.Minutes) * time.Minute); own.Before(end) {
			return own
		}
	}
	return end
}

func (w Window) Late(submitted time.Time) bool {
	return submitted.After(w.Due)
}

type Question struct {
	ID       string
	Kind     string
	Choices  []string
	Picks    []int    // the right choices, for choice and multi
	Accepted []string // accepted short answers
	Points   int
}

type Answer struct {
	Picked  []int
	Text    string
	HasFile bool
}

// Mark scores one answer. done is false when a person has to read it: long
// answers and files always, and a short answer with nothing to compare against.
func Mark(q Question, a Answer) (points int, done bool) {
	switch q.Kind {
	case Choice, Multi:
		got := slices.Clone(a.Picked)
		want := slices.Clone(q.Picks)
		slices.Sort(got)
		slices.Sort(want)
		got = slices.Compact(got)
		if len(want) > 0 && slices.Equal(got, want) {
			return q.Points, true
		}
		return 0, true

	case Short:
		if len(q.Accepted) == 0 {
			return 0, false
		}
		for _, ok := range q.Accepted {
			if Same(a.Text, ok) {
				return q.Points, true
			}
		}
		return 0, true
	}

	// An empty long answer or a missing file is still zero, and needs no reading.
	if strings.TrimSpace(a.Text) == "" && !a.HasFile {
		return 0, true
	}
	return 0, false
}

// Same compares a short answer the way a fair teacher would: case, spacing and a
// trailing full stop don't matter, and 3.50 is 3.5.
func Same(given, want string) bool {
	g, w := tidy(given), tidy(want)
	if g == "" {
		return false
	}
	if gn, err1 := strconv.ParseFloat(g, 64); err1 == nil {
		if wn, err2 := strconv.ParseFloat(w, 64); err2 == nil {
			return math.Abs(gn-wn) <= 1e-9*math.Max(1, math.Abs(wn))
		}
	}
	return g == w
}

func tidy(s string) string {
	s = strings.Join(strings.Fields(strings.ToLower(s)), " ")
	return strings.TrimRightFunc(s, func(r rune) bool { return unicode.IsPunct(r) && r != '%' })
}

const (
	OnSubmit = "on_submit"
	AfterDue = "after_due"
	Manual   = "manual"
)

// ShowMark says whether a student may see their mark yet. Only marks a person
// has finished are ever shown, so a half-marked test never reads as a low score.
func ShowMark(policy string, now, closes time.Time, released, graded bool) bool {
	if !graded {
		return false
	}
	switch policy {
	case OnSubmit:
		return true
	case AfterDue:
		return !now.Before(closes)
	}
	return released
}

// Order shuffles questions per student, the same way every time they reload, so
// two students side by side don't see question 3 at the same moment.
func Order(ids []string, seed string) []string {
	out := slices.Clone(ids)
	key := func(id string) uint64 {
		h := fnv.New64a()
		h.Write([]byte(seed + "/" + id))
		return h.Sum64()
	}
	slices.SortStableFunc(out, func(a, b string) int {
		ka, kb := key(a), key(b)
		switch {
		case ka < kb:
			return -1
		case ka > kb:
			return 1
		}
		return 0
	})
	return out
}
