package ledger

import "testing"

func fees() []Fee {
	return []Fee{
		{StudentID: "a", Name: "Aarav", Minor: 300000, Currency: "INR", Joined: "2026-06-01"},
		{StudentID: "m", Name: "Mira", Minor: 250000, Currency: "INR", Joined: "2026-09-20"},
		{StudentID: "k", Name: "Kabir", Minor: 300000, Currency: "INR", Joined: "2026-06-01", Left: "2026-08-10"},
		{StudentID: "z", Name: "Zoe", Minor: 0, Currency: "INR", Joined: "2026-01-01"},
	}
}

func TestAMonthAddsUp(t *testing.T) {
	sheet, err := For("2026-09", fees(), []Payment{
		{StudentID: "a", Minor: 300000, Currency: "INR", ForMonth: "2026-09"},
		{StudentID: "m", Minor: 100000, Currency: "INR", ForMonth: "2026-09"},
		{StudentID: "a", Minor: 300000, Currency: "INR", ForMonth: "2026-08"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, l := range sheet.Lines {
		got[l.StudentID] = l.Status
	}
	want := map[string]string{"a": Paid, "m": Partial, "z": Free}
	for id, s := range want {
		if got[id] != s {
			t.Errorf("%s = %q, want %q", id, got[id], s)
		}
	}
	if _, there := got["k"]; there {
		t.Error("Kabir left in August but is charged for September")
	}

	if len(sheet.Totals) != 1 || sheet.Totals[0].DueMinor != 550000 || sheet.Totals[0].PaidMinor != 400000 {
		t.Errorf("totals = %+v, want 5,500 due and 4,000 paid", sheet.Totals)
	}
}

func TestWhoOwesComesFirst(t *testing.T) {
	sheet, _ := For("2026-09", fees(), []Payment{{StudentID: "a", Minor: 300000, Currency: "INR", ForMonth: "2026-09"}})

	if sheet.Lines[0].Status != Unpaid {
		t.Errorf("first line = %+v, want an unpaid one", sheet.Lines[0])
	}
}

// A payment is never dropped from view, even for a month the student was not charged.
func TestAPaymentOutsideTheChargedMonthsStillShows(t *testing.T) {
	sheet, _ := For("2026-09", fees(), []Payment{{StudentID: "k", Minor: 50000, Currency: "INR", ForMonth: "2026-09"}})

	for _, l := range sheet.Lines {
		if l.StudentID == "k" {
			if l.Minor != 0 || l.PaidMinor != 50000 {
				t.Errorf("Kabir = %+v", l)
			}
			return
		}
	}
	t.Error("Kabir's payment is missing from the sheet")
}

func TestCurrenciesAreNotMixed(t *testing.T) {
	sheet, _ := For("2026-09", fees()[:1], []Payment{{StudentID: "a", Minor: 300000, Currency: "USD", ForMonth: "2026-09"}})

	if sheet.Lines[0].Status != Unpaid {
		t.Errorf("status = %q, dollars should not settle a rupee fee", sheet.Lines[0].Status)
	}
	if len(sheet.Totals) != 2 {
		t.Errorf("totals = %+v, want one per currency", sheet.Totals)
	}
}

func TestMonthsCountBackAcrossTheYear(t *testing.T) {
	got, err := Months("2026-02", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != "2025-12" || got[2] != "2026-02" {
		t.Errorf("Months() = %v", got)
	}
	if _, err := For("Sept", nil, nil); err == nil {
		t.Error("a bad month was accepted")
	}
}
