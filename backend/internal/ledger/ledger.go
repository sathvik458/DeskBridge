// Package ledger works out who owes what for a month from the fees a tutor set
// and the payments they wrote down. It never moves money; it only adds up.
package ledger

import (
	"fmt"
	"sort"
	"time"
)

const (
	Paid    = "paid"
	Partial = "partial"
	Unpaid  = "unpaid"
	Free    = "free"
)

// Fee is what one student is charged a month, from the day they joined until the
// day they left (empty while they are still coming).
type Fee struct {
	StudentID string
	Name      string
	Minor     int64
	Currency  string
	Joined    string // 2026-06-01
	Left      string // 2026-09-14, or ""
}

type Payment struct {
	StudentID string
	Minor     int64
	Currency  string
	ForMonth  string // 2026-09
}

type Line struct {
	Fee
	PaidMinor int64
	Status    string
}

type Total struct {
	Currency  string
	DueMinor  int64
	PaidMinor int64
}

type Sheet struct {
	Month  string
	Lines  []Line
	Totals []Total
}

// ParseMonth accepts "2026-09" and nothing looser.
func ParseMonth(s string) (time.Time, error) {
	t, err := time.Parse("2006-01", s)
	if err != nil || len(s) != 7 {
		return time.Time{}, fmt.Errorf("%q is not a month like 2026-09", s)
	}
	return t, nil
}

// For builds one month's sheet: anyone enrolled at some point in the month, plus
// anyone who paid for it anyway, so no payment goes missing.
func For(month string, fees []Fee, payments []Payment) (Sheet, error) {
	start, err := ParseMonth(month)
	if err != nil {
		return Sheet{}, err
	}
	first := start.Format("2006-01-02")
	last := start.AddDate(0, 1, -1).Format("2006-01-02")

	paid := map[string]map[string]int64{}
	for _, p := range payments {
		if p.ForMonth != month {
			continue
		}
		if paid[p.StudentID] == nil {
			paid[p.StudentID] = map[string]int64{}
		}
		paid[p.StudentID][p.Currency] += p.Minor
	}

	sheet := Sheet{Month: month}
	totals := map[string]*Total{}
	total := func(cur string) *Total {
		if totals[cur] == nil {
			totals[cur] = &Total{Currency: cur}
		}
		return totals[cur]
	}

	for _, f := range fees {
		charged := f.Joined <= last && (f.Left == "" || f.Left >= first)
		got := paid[f.StudentID]
		if !charged && len(got) == 0 {
			continue
		}

		line := Line{Fee: f, PaidMinor: got[f.Currency]}
		if !charged {
			line.Minor = 0
		}
		line.Status = status(line.Minor, line.PaidMinor)
		sheet.Lines = append(sheet.Lines, line)

		total(f.Currency).DueMinor += line.Minor
		for cur, amount := range got {
			total(cur).PaidMinor += amount
		}
	}

	sort.SliceStable(sheet.Lines, func(i, j int) bool {
		a, b := sheet.Lines[i], sheet.Lines[j]
		if rank(a.Status) != rank(b.Status) {
			return rank(a.Status) < rank(b.Status)
		}
		return a.Name < b.Name
	})

	for _, t := range totals {
		sheet.Totals = append(sheet.Totals, *t)
	}
	sort.Slice(sheet.Totals, func(i, j int) bool { return sheet.Totals[i].Currency < sheet.Totals[j].Currency })

	return sheet, nil
}

func status(due, paid int64) string {
	switch {
	case due == 0:
		return Free
	case paid >= due:
		return Paid
	case paid > 0:
		return Partial
	}
	return Unpaid
}

// Who still owes comes first, since that is who the tutor opens the page to find.
func rank(s string) int {
	switch s {
	case Unpaid:
		return 0
	case Partial:
		return 1
	case Paid:
		return 2
	}
	return 3
}

// Months lists n months ending with the given one, oldest first.
func Months(last string, n int) ([]string, error) {
	end, err := ParseMonth(last)
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, n)
	for i := n - 1; i >= 0; i-- {
		out = append(out, end.AddDate(0, -i, 0).Format("2006-01"))
	}
	return out, nil
}
