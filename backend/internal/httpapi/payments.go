package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/ledger"
	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

type paymentOut struct {
	ID        string  `json:"id"`
	StudentID string  `json:"student_id"`
	Minor     int64   `json:"amount_minor"`
	Currency  string  `json:"currency"`
	Method    string  `json:"method"`
	PaidOn    string  `json:"paid_on"`
	ForMonth  string  `json:"for_month"`
	Note      *string `json:"note"`
}

func dressPayment(p store.Payment) paymentOut {
	return paymentOut{
		ID: p.ID, StudentID: p.StudentID, Minor: p.Minor, Currency: p.Currency,
		Method: p.Method, PaidOn: p.PaidOn, ForMonth: p.ForMonth, Note: p.Note,
	}
}

type lineOut struct {
	StudentID string       `json:"student_id"`
	Name      string       `json:"name"`
	FeeMinor  int64        `json:"fee_minor"`
	Currency  string       `json:"currency"`
	PaidMinor int64        `json:"paid_minor"`
	Status    string       `json:"status"`
	Payments  []paymentOut `json:"payments"`
}

type totalOut struct {
	Currency  string `json:"currency"`
	DueMinor  int64  `json:"due_minor"`
	PaidMinor int64  `json:"paid_minor"`
}

type sheetOut struct {
	Month  string     `json:"month"`
	Lines  []lineOut  `json:"lines"`
	Totals []totalOut `json:"totals"`
}

func (s *Server) thisMonth() string {
	return s.now().Format("2006-01")
}

// handleMonth is the fee sheet: everyone charged this month, what came in, and who
// still owes, worked out from the fees on the roster and the payments written down.
func (s *Server) handleMonth(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		month = s.thisMonth()
	}
	if _, err := ledger.ParseMonth(month); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	me := userOf(r)
	roster, err := s.roster.Roster(r.Context(), me.ID, true)
	if err == nil {
		var paid []store.Payment
		if paid, err = s.payments.PaymentsForMonth(r.Context(), me.ID, month); err == nil {
			var sheet ledger.Sheet
			if sheet, err = ledger.For(month, feesOf(roster), toLedger(paid)); err == nil {
				s.writeJSON(w, http.StatusOK, dressSheet(sheet, paid))
				return
			}
		}
	}

	s.log.Error("building the fee sheet", "month", month, "error", err)
	s.writeError(w, http.StatusInternalServerError, "could not add up the month")
}

func feesOf(roster []store.Enrolment) []ledger.Fee {
	out := make([]ledger.Fee, 0, len(roster))
	for _, e := range roster {
		f := ledger.Fee{
			StudentID: e.Student.ID, Name: e.Student.DisplayName,
			Minor: e.FeeMinor, Currency: e.Currency, Joined: e.JoinedOn,
		}
		if e.ArchivedAt != nil {
			f.Left = e.ArchivedAt.Format("2006-01-02")
		}
		out = append(out, f)
	}
	return out
}

func toLedger(paid []store.Payment) []ledger.Payment {
	out := make([]ledger.Payment, 0, len(paid))
	for _, p := range paid {
		out = append(out, ledger.Payment{StudentID: p.StudentID, Minor: p.Minor, Currency: p.Currency, ForMonth: p.ForMonth})
	}
	return out
}

func dressSheet(sheet ledger.Sheet, paid []store.Payment) sheetOut {
	out := sheetOut{Month: sheet.Month, Lines: []lineOut{}, Totals: []totalOut{}}

	for _, l := range sheet.Lines {
		line := lineOut{
			StudentID: l.StudentID, Name: l.Name, FeeMinor: l.Minor, Currency: l.Currency,
			PaidMinor: l.PaidMinor, Status: l.Status, Payments: []paymentOut{},
		}
		for _, p := range paid {
			if p.StudentID == l.StudentID {
				line.Payments = append(line.Payments, dressPayment(p))
			}
		}
		out.Lines = append(out.Lines, line)
	}

	for _, t := range sheet.Totals {
		out.Totals = append(out.Totals, totalOut{Currency: t.Currency, DueMinor: t.DueMinor, PaidMinor: t.PaidMinor})
	}
	return out
}

type paymentIn struct {
	StudentID string  `json:"student_id"`
	Minor     int64   `json:"amount_minor"`
	Currency  string  `json:"currency"`
	Method    string  `json:"method"`
	PaidOn    string  `json:"paid_on"`
	ForMonth  string  `json:"for_month"`
	Note      *string `json:"note"`
}

func (s *Server) handleAddPayment(w http.ResponseWriter, r *http.Request) {
	var in paymentIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	e, ok := s.ownStudent(w, r, in.StudentID)
	if !ok {
		return
	}

	// Blank means the usual: today, for this month, in the student's own currency.
	if in.PaidOn == "" {
		in.PaidOn = s.now().Format("2006-01-02")
	}
	if in.ForMonth == "" {
		in.ForMonth = in.PaidOn[:min(7, len(in.PaidOn))]
	}
	if in.Currency == "" {
		in.Currency = e.Currency
	}
	if in.Method == "" {
		in.Method = "cash"
	}

	currency, err := cleanCurrency(in.Currency)
	switch {
	case err != nil:
	case in.Minor <= 0:
		err = errors.New("the amount has to be more than zero")
	case in.Minor > 1_000_000_000:
		err = errors.New("that amount looks like a typo")
	case !slices.Contains(store.PayMethods, in.Method):
		err = errors.New("pay by cash, upi, bank, card or other")
	case !dayShape.MatchString(in.PaidOn) || in.PaidOn > s.now().AddDate(0, 0, 1).Format("2006-01-02"):
		err = errors.New("the paid date should be a day like 2026-09-05, not in the future")
	}
	if err == nil {
		if _, perr := time.Parse("2006-01-02", in.PaidOn); perr != nil {
			err = errors.New("the paid date should be a day like 2026-09-05")
		} else if _, merr := ledger.ParseMonth(in.ForMonth); merr != nil {
			err = merr
		}
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := s.payments.AddPayment(r.Context(), store.Payment{
		ID: newID(), StudentID: e.Student.ID, Minor: in.Minor, Currency: currency, Method: in.Method,
		PaidOn: in.PaidOn, ForMonth: in.ForMonth, Note: trimmedOrNil(in.Note),
	})
	if err != nil {
		s.log.Error("recording a payment", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not record the payment")
		return
	}

	s.tell(r, live.PaymentLogged, map[string]any{"payment_id": saved.ID, "student_id": saved.StudentID, "month": saved.ForMonth},
		s.tutorOnlyAudience(r))
	s.writeJSON(w, http.StatusCreated, dressPayment(saved))
}

func (s *Server) handleDeletePayment(w http.ResponseWriter, r *http.Request) {
	p, err := s.payments.Payment(r.Context(), r.PathValue("id"))
	if err == nil {
		if _, ok := s.ownStudent(w, r, p.StudentID); !ok {
			return
		}
		err = s.payments.RemovePayment(r.Context(), p.ID)
	}
	if errors.Is(err, store.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "no such payment")
		return
	}
	if err != nil {
		s.log.Error("removing a payment", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not remove the payment")
		return
	}

	s.tell(r, live.PaymentLogged, map[string]any{"payment_id": p.ID, "student_id": p.StudentID, "month": p.ForMonth},
		s.tutorOnlyAudience(r))
	w.WriteHeader(http.StatusNoContent)
}

type receivedOut struct {
	Month  string           `json:"month"`
	Totals map[string]int64 `json:"totals"`
}

// handleReceived is money in per month, a year back by default, with empty months
// kept so a chart of it has no gaps.
func (s *Server) handleReceived(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("months"))
	if n <= 0 || n > 36 {
		n = 12
	}

	months, err := ledger.Months(s.thisMonth(), n)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "could not work out the months")
		return
	}

	in, err := s.payments.Received(r.Context(), userOf(r).ID, months[0])
	if err != nil {
		s.log.Error("adding up payments", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not add up what came in")
		return
	}

	out := make([]receivedOut, 0, len(months))
	at := map[string]int{}
	for i, m := range months {
		out = append(out, receivedOut{Month: m, Totals: map[string]int64{}})
		at[m] = i
	}
	for _, t := range in {
		if i, ok := at[t.Month]; ok {
			out[i].Totals[t.Currency] += t.Minor
		}
	}

	s.writeJSON(w, http.StatusOK, out)
}

// handleMyPayments lets a student see what their tutor has written down, which
// settles most "but I paid on the 3rd" conversations before they start.
func (s *Server) handleMyPayments(w http.ResponseWriter, r *http.Request) {
	who, ok := s.whoseDesk(w, r)
	if !ok {
		return
	}

	list, err := s.payments.PaymentsOf(r.Context(), who)
	if err != nil {
		s.log.Error("listing a student's payments", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not list payments")
		return
	}

	out := make([]paymentOut, 0, len(list))
	for _, p := range list {
		out = append(out, dressPayment(p))
	}
	s.writeJSON(w, http.StatusOK, out)
}
