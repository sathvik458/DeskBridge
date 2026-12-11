package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	MessageKindPlain        = "message"
	MessageKindHelp         = "help_request"
	MessageKindTiming       = "timing_request"
	MessageKindAnnouncement = "announcement"
)

// Message is one line in the conversation between the tutor and one student. Every
// student has their own thread; StudentID says whose.
type Message struct {
	ID         string
	StudentID  string
	SenderID   string
	SessionID  *string
	Kind       string
	Body       string
	ProposedAt *time.Time
	ReadAt     *time.Time
	CreatedAt  time.Time
}

func (m Message) IsRead() bool {
	return m.ReadAt != nil
}

// FromStudent is all a thread needs to tell its two sides apart.
func (m Message) FromStudent() bool {
	return m.SenderID == m.StudentID
}

// Thread is the tutor's view of one conversation: who it is with, the latest line,
// and how many lines the tutor has not read.
type Thread struct {
	StudentID string
	Name      string
	Last      *Message
	Unread    int
}

const messageColumns = "id, student_id, sender_id, session_id, kind, body, proposed_at, read_at, created_at"

func (s *Store) CreateMessage(ctx context.Context, m Message) (Message, error) {
	m.CreatedAt = s.now()

	if err := insertMessage(ctx, s.db, m); err != nil {
		if isForeignKey(err) {
			return Message{}, ErrNoSuchSession
		}
		return Message{}, fmt.Errorf("creating message: %w", err)
	}

	return s.Message(ctx, m.ID)
}

// Announce drops the same note into several threads at once, so a timetable change
// reaches every student who needs it, all or nothing.
func (s *Store) Announce(ctx context.Context, all []Message) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("announcing: %w", err)
	}
	defer tx.Rollback()

	now := s.now()
	for _, m := range all {
		m.CreatedAt = now
		m.Kind = MessageKindAnnouncement
		if err := insertMessage(ctx, tx, m); err != nil {
			return fmt.Errorf("announcing to %s: %w", m.StudentID, err)
		}
	}

	return tx.Commit()
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertMessage(ctx context.Context, db execer, m Message) error {
	var proposed any
	if m.ProposedAt != nil {
		proposed = formatTime(*m.ProposedAt)
	}

	_, err := db.ExecContext(ctx,
		"INSERT INTO messages ("+messageColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?)",
		m.ID, m.StudentID, m.SenderID, m.SessionID, m.Kind, m.Body, proposed, formatTime(m.CreatedAt))
	return err
}

func (s *Store) Message(ctx context.Context, id string) (Message, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+messageColumns+" FROM messages WHERE id = ?", id)

	m, err := scanMessage(row)
	if err != nil {
		return Message{}, fmt.Errorf("looking up message %s: %w", id, err)
	}

	return m, nil
}

// ThreadWith is one student's conversation, newest first, because a limit is only
// useful if it keeps the most recent.
func (s *Store) ThreadWith(ctx context.Context, studentID string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	return s.listMessages(ctx,
		"SELECT "+messageColumns+" FROM messages WHERE student_id = ? ORDER BY created_at DESC, id DESC LIMIT ?",
		studentID, limit)
}

// UnreadFor is what the viewer has not read yet. A student passes their own thread;
// the tutor passes "" to see all of their students at once, which the help banner needs.
func (s *Store) UnreadFor(ctx context.Context, viewerID, studentID string) ([]Message, error) {
	query := "SELECT " + messageColumns + " FROM messages WHERE sender_id <> ? AND read_at IS NULL"
	args := []any{viewerID}

	if studentID != "" {
		query += " AND student_id = ?"
		args = append(args, studentID)
	} else {
		query += " AND student_id IN (SELECT student_id FROM enrolments WHERE tutor_id = ?)"
		args = append(args, viewerID)
	}

	return s.listMessages(ctx, query+" ORDER BY created_at", args...)
}

func (s *Store) MarkThreadRead(ctx context.Context, viewerID, studentID string) (int, error) {
	res, err := s.db.ExecContext(ctx,
		"UPDATE messages SET read_at = ? WHERE student_id = ? AND sender_id <> ? AND read_at IS NULL",
		formatTime(s.now()), studentID, viewerID)
	if err != nil {
		return 0, fmt.Errorf("marking messages read: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("marking messages read: %w", err)
	}

	return int(n), nil
}

// The reader is part of the WHERE clause, so nobody can mark their own message read
// and clear it from the other person's unread list before they have seen it.
func (s *Store) MarkMessageRead(ctx context.Context, id, readerID string) (Message, error) {
	_, err := s.db.ExecContext(ctx,
		"UPDATE messages SET read_at = ? WHERE id = ? AND read_at IS NULL AND sender_id != ?",
		formatTime(s.now()), id, readerID)
	if err != nil {
		return Message{}, fmt.Errorf("marking message %s read: %w", id, err)
	}

	// Reading it back covers both "already read" and "no such message", which the
	// row count alone cannot tell apart.
	return s.Message(ctx, id)
}

// Threads is the tutor's inbox: one row per active student, latest line first.
func (s *Store) Threads(ctx context.Context, tutorID string) ([]Thread, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.student_id, u.display_name,
		       (SELECT COUNT(*) FROM messages m
		        WHERE m.student_id = e.student_id AND m.sender_id <> ? AND m.read_at IS NULL)
		FROM enrolments e JOIN users u ON u.id = e.student_id
		WHERE e.tutor_id = ? AND e.archived_at IS NULL`, tutorID, tutorID)
	if err != nil {
		return nil, fmt.Errorf("listing threads: %w", err)
	}

	var out []Thread
	for rows.Next() {
		var t Thread
		if err := rows.Scan(&t.StudentID, &t.Name, &t.Unread); err != nil {
			rows.Close()
			return nil, fmt.Errorf("listing threads: %w", err)
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing threads: %w", err)
	}

	for i := range out {
		last, err := s.ThreadWith(ctx, out[i].StudentID, 1)
		if err != nil {
			return nil, err
		}
		if len(last) == 1 {
			out[i].Last = &last[0]
		}
	}

	sortThreads(out)
	return out, nil
}

// Unread threads first, then the most recent conversation, then by name.
func sortThreads(list []Thread) {
	slices.SortStableFunc(list, func(a, b Thread) int {
		if (a.Unread > 0) != (b.Unread > 0) {
			if a.Unread > 0 {
				return -1
			}
			return 1
		}
		if c := lastAt(b).Compare(lastAt(a)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}

func lastAt(t Thread) time.Time {
	if t.Last == nil {
		return time.Time{}
	}
	return t.Last.CreatedAt
}

func (s *Store) listMessages(ctx context.Context, query string, args ...any) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing messages: %w", err)
	}
	defer rows.Close()

	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("listing messages: %w", err)
		}
		out = append(out, m)
	}

	return out, rows.Err()
}

func scanMessage(src scanner) (Message, error) {
	var (
		m                Message
		sessionID        sql.NullString
		proposed, readAt sql.NullString
		createdAt        string
	)

	err := src.Scan(&m.ID, &m.StudentID, &m.SenderID, &sessionID, &m.Kind, &m.Body, &proposed, &readAt, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, err
	}

	m.SessionID = optionalString(sessionID)

	if m.ProposedAt, err = optionalTime(proposed); err != nil {
		return Message{}, err
	}
	if m.ReadAt, err = optionalTime(readAt); err != nil {
		return Message{}, err
	}
	if m.CreatedAt, err = parseTime(createdAt); err != nil {
		return Message{}, err
	}

	return m, nil
}
