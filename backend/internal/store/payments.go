package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

var PayMethods = []string{"cash", "upi", "bank", "card", "other"}

type Payment struct {
	ID        string
	StudentID string
	Minor     int64
	Currency  string
	Method    string
	PaidOn    string
	ForMonth  string
	Note      *string
	CreatedAt time.Time
}

// MonthTotal is money that arrived in a calendar month, by the day it was paid, not
// the month it was for: "what came in during March" is the tutor's question.
type MonthTotal struct {
	Month    string
	Currency string
	Minor    int64
}

const paymentColumns = "p.id, p.student_id, p.amount_minor, p.currency, p.method, p.paid_on, p.for_month, p.note, p.created_at"

func (s *Store) AddPayment(ctx context.Context, p Payment) (Payment, error) {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO payments (id, student_id, amount_minor, currency, method, paid_on, for_month, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.StudentID, p.Minor, p.Currency, p.Method, p.PaidOn, p.ForMonth, p.Note, formatTime(s.now()))
	if isForeignKey(err) {
		return Payment{}, ErrNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("recording a payment: %w", err)
	}

	return s.Payment(ctx, p.ID)
}

func (s *Store) Payment(ctx context.Context, id string) (Payment, error) {
	list, err := s.listPayments(ctx, "SELECT "+paymentColumns+" FROM payments p WHERE p.id = ?", id)
	if err != nil {
		return Payment{}, err
	}
	if len(list) == 0 {
		return Payment{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) RemovePayment(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM payments WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("removing a payment: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) PaymentsForMonth(ctx context.Context, tutorID, month string) ([]Payment, error) {
	return s.listPayments(ctx, "SELECT "+paymentColumns+` FROM payments p
		JOIN enrolments e ON e.student_id = p.student_id
		WHERE e.tutor_id = ? AND p.for_month = ? ORDER BY p.paid_on, p.created_at`, tutorID, month)
}

func (s *Store) PaymentsOf(ctx context.Context, studentID string) ([]Payment, error) {
	return s.listPayments(ctx, "SELECT "+paymentColumns+` FROM payments p
		WHERE p.student_id = ? ORDER BY p.for_month DESC, p.paid_on DESC`, studentID)
}

func (s *Store) Received(ctx context.Context, tutorID, fromMonth string) ([]MonthTotal, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(p.paid_on, 1, 7) AS month, p.currency, SUM(p.amount_minor)
		FROM payments p JOIN enrolments e ON e.student_id = p.student_id
		WHERE e.tutor_id = ? AND p.paid_on >= ?
		GROUP BY month, p.currency ORDER BY month, p.currency`, tutorID, fromMonth+"-01")
	if err != nil {
		return nil, fmt.Errorf("adding up payments: %w", err)
	}
	defer rows.Close()

	out := []MonthTotal{}
	for rows.Next() {
		var t MonthTotal
		if err := rows.Scan(&t.Month, &t.Currency, &t.Minor); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) listPayments(ctx context.Context, query string, args ...any) ([]Payment, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing payments: %w", err)
	}
	defer rows.Close()

	out := []Payment{}
	for rows.Next() {
		var (
			p       Payment
			note    sql.NullString
			created string
		)
		if err := rows.Scan(&p.ID, &p.StudentID, &p.Minor, &p.Currency, &p.Method, &p.PaidOn, &p.ForMonth, &note, &created); err != nil {
			return nil, fmt.Errorf("listing payments: %w", err)
		}
		p.Note = optionalString(note)
		if p.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
