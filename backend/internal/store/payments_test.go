package store

import (
	"context"
	"errors"
	"testing"
)

func pay(t *testing.T, s *Store, id string, minor int64, paidOn, forMonth string) {
	t.Helper()
	_, err := s.AddPayment(context.Background(), Payment{
		ID: id, StudentID: testUserID, Minor: minor, Currency: "INR", Method: "upi", PaidOn: paidOn, ForMonth: forMonth,
	})
	if err != nil {
		t.Fatalf("AddPayment(%s) returned: %v", id, err)
	}
}

func TestPaymentsAreKeptByMonth(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	pay(t, s, "p1", 300000, "2026-09-03", "2026-09")
	pay(t, s, "p2", 300000, "2026-09-28", "2026-10")

	sept, err := s.PaymentsForMonth(ctx, supporterID, "2026-09")
	if err != nil || len(sept) != 1 || sept[0].ID != "p1" {
		t.Errorf("September = %+v, %v", sept, err)
	}

	// Both arrived in September, whatever month they were for.
	in, err := s.Received(ctx, supporterID, "2026-01")
	if err != nil {
		t.Fatalf("Received() returned: %v", err)
	}
	if len(in) != 1 || in[0].Month != "2026-09" || in[0].Minor != 600000 {
		t.Errorf("received = %+v", in)
	}
}

func TestABadPaymentIsRefused(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.AddPayment(ctx, Payment{ID: "p1", StudentID: testUserID, Minor: 0, Currency: "INR", Method: "upi", PaidOn: "2026-09-01", ForMonth: "2026-09"})
	if err == nil {
		t.Error("a zero payment was accepted")
	}

	_, err = s.AddPayment(ctx, Payment{ID: "p2", StudentID: "ghost", Minor: 10, Currency: "INR", Method: "upi", PaidOn: "2026-09-01", ForMonth: "2026-09"})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("payment for nobody: %v, want ErrNotFound", err)
	}
}

func TestRemovingAPayment(t *testing.T) {
	s := newTestStore(t)
	pay(t, s, "p1", 1000, "2026-09-03", "2026-09")

	if err := s.RemovePayment(context.Background(), "p1"); err != nil {
		t.Fatalf("RemovePayment() returned: %v", err)
	}
	if err := s.RemovePayment(context.Background(), "p1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second remove: %v, want ErrNotFound", err)
	}
}
