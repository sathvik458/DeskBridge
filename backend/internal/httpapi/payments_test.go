package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/store"
)

type fakePaymentStore struct {
	rows []store.Payment
}

func newFakePaymentStore() *fakePaymentStore {
	return &fakePaymentStore{}
}

func (f *fakePaymentStore) AddPayment(_ context.Context, p store.Payment) (store.Payment, error) {
	p.CreatedAt = fixedNow
	f.rows = append(f.rows, p)
	return p, nil
}

func (f *fakePaymentStore) Payment(_ context.Context, id string) (store.Payment, error) {
	for _, p := range f.rows {
		if p.ID == id {
			return p, nil
		}
	}
	return store.Payment{}, store.ErrNotFound
}

func (f *fakePaymentStore) RemovePayment(_ context.Context, id string) error {
	for i, p := range f.rows {
		if p.ID == id {
			f.rows = append(f.rows[:i], f.rows[i+1:]...)
			return nil
		}
	}
	return store.ErrNotFound
}

func (f *fakePaymentStore) PaymentsForMonth(_ context.Context, _, month string) ([]store.Payment, error) {
	out := []store.Payment{}
	for _, p := range f.rows {
		if p.ForMonth == month {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakePaymentStore) PaymentsOf(_ context.Context, studentID string) ([]store.Payment, error) {
	out := []store.Payment{}
	for _, p := range f.rows {
		if p.StudentID == studentID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakePaymentStore) Received(context.Context, string, string) ([]store.MonthTotal, error) {
	totals := map[string]int64{}
	for _, p := range f.rows {
		totals[p.PaidOn[:7]] += p.Minor
	}
	out := []store.MonthTotal{}
	for m, v := range totals {
		out = append(out, store.MonthTotal{Month: m, Currency: "INR", Minor: v})
	}
	return out, nil
}

// fixedNow is in August 2026; the default student pays 3,000 a month.
func TestAPaymentWithBlanksFillsInTheUsual(t *testing.T) {
	s := newTestServer(t, fixedNow)
	s.now = func() time.Time { return fixedNow }

	rec := fire(t, s, asTutor(http.MethodPost, "/api/payments", `{"student_id":"default-student","amount_minor":150000}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	got := readJSON[paymentOut](t, rec)
	if got.Currency != "INR" || got.Method != "cash" || got.PaidOn != "2026-08-27" || got.ForMonth != "2026-08" {
		t.Errorf("payment = %+v", got)
	}

	sheet := readJSON[sheetOut](t, fire(t, s, asTutor(http.MethodGet, "/api/payments", "")))
	if sheet.Month != "2026-08" || len(sheet.Lines) != 1 || sheet.Lines[0].Status != "partial" || len(sheet.Lines[0].Payments) != 1 {
		t.Errorf("sheet = %+v", sheet)
	}
	if sheet.Totals[0].DueMinor != 300000 || sheet.Totals[0].PaidMinor != 150000 {
		t.Errorf("totals = %+v", sheet.Totals)
	}
}

func TestBadPaymentsAreRefused(t *testing.T) {
	for name, body := range map[string]string{
		"zero":      `{"student_id":"default-student","amount_minor":0}`,
		"method":    `{"student_id":"default-student","amount_minor":100,"method":"cheque"}`,
		"future":    `{"student_id":"default-student","amount_minor":100,"paid_on":"2030-01-01"}`,
		"bad day":   `{"student_id":"default-student","amount_minor":100,"paid_on":"2026-02-30"}`,
		"bad month": `{"student_id":"default-student","amount_minor":100,"for_month":"Sept"}`,
		"currency":  `{"student_id":"default-student","amount_minor":100,"currency":"rupees"}`,
		"huge":      `{"student_id":"default-student","amount_minor":99999999999}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newTestServer(t, fixedNow)
			s.now = func() time.Time { return fixedNow }
			if rec := fire(t, s, asTutor(http.MethodPost, "/api/payments", body)); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400. body %s", rec.Code, rec.Body)
			}
		})
	}

	s := newTestServer(t, fixedNow)
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/payments", `{"student_id":"stranger","amount_minor":100}`)); rec.Code != http.StatusNotFound {
		t.Errorf("stranger: status = %d, want 404", rec.Code)
	}
}

func TestMoneyIsTheTutorsBusiness(t *testing.T) {
	s := newTestServer(t, fixedNow)

	for _, path := range []string{"/api/payments", "/api/payments/received"} {
		if rec := fire(t, s, asStudent(http.MethodGet, path, "")); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", path, rec.Code)
		}
	}

	// ...except their own record, which they can always see.
	if rec := fire(t, s, asStudent(http.MethodGet, "/api/payments/mine", "")); rec.Code != http.StatusOK {
		t.Errorf("mine: status = %d, want 200", rec.Code)
	}
}

func TestReceivedHasNoGaps(t *testing.T) {
	s := newTestServer(t, fixedNow)
	s.now = func() time.Time { return fixedNow }
	fire(t, s, asTutor(http.MethodPost, "/api/payments", `{"student_id":"default-student","amount_minor":300000,"paid_on":"2026-06-02","for_month":"2026-06"}`))

	got := readJSON[[]receivedOut](t, fire(t, s, asTutor(http.MethodGet, "/api/payments/received?months=4", "")))
	if len(got) != 4 || got[0].Month != "2026-05" || got[3].Month != "2026-08" {
		t.Fatalf("months = %+v", got)
	}
	if got[1].Totals["INR"] != 300000 || len(got[0].Totals) != 0 {
		t.Errorf("received = %+v", got)
	}
}

func TestRemovingAPaymentPutsTheMonthBack(t *testing.T) {
	s := newTestServer(t, fixedNow)
	s.now = func() time.Time { return fixedNow }

	p := readJSON[paymentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/payments", `{"student_id":"default-student","amount_minor":300000}`)))
	if rec := fire(t, s, asTutor(http.MethodDelete, "/api/payments/"+p.ID, "")); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}

	sheet := readJSON[sheetOut](t, fire(t, s, asTutor(http.MethodGet, "/api/payments", "")))
	if sheet.Lines[0].Status != "unpaid" {
		t.Errorf("status = %q after removing the only payment", sheet.Lines[0].Status)
	}
}
