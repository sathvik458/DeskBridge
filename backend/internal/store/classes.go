package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/timetable"
)

// Class is the plan; a Meeting is one sitting of it. Everyone means every student on
// the tutor's roster, including ones who join later, which is what a tuition batch is.
type Class struct {
	ID         string
	TutorID    string
	Title      string
	Days       timetable.Days
	Clock      string
	Minutes    int
	Zone       string
	FirstDay   string
	LastDay    *string
	JoinLink   *string
	Everyone   bool
	Students   []string
	ArchivedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (c Class) Plan() (timetable.Plan, error) {
	zone, err := time.LoadLocation(c.Zone)
	if err != nil {
		return timetable.Plan{}, fmt.Errorf("class %s has an unknown zone %q", c.ID, c.Zone)
	}

	p := timetable.Plan{Days: c.Days, Clock: c.Clock, Minutes: c.Minutes, Zone: zone, First: c.FirstDay}
	if c.LastDay != nil {
		p.Last = *c.LastDay
	}
	return p, nil
}

type Meeting struct {
	ID          string
	ClassID     string
	StartsAt    time.Time
	EndsAt      time.Time
	CancelledAt *time.Time
	WarnedAt    *time.Time
	OpenedAt    *time.Time
}

// Sitting is a meeting with what a screen needs from its class, and for the tutor,
// how many came out of how many were expected.
type Sitting struct {
	Meeting
	Title    string
	TutorID  string
	JoinLink *string
	Present  int
	Expected int
	Attended bool
}

const classColumns = `id, tutor_id, title, weekdays, starts_at, minutes, zone, first_day, last_day,
	join_link, everyone, archived_at, created_at, updated_at`

func (s *Store) CreateClass(ctx context.Context, c Class) (Class, error) {
	now := formatTime(s.now())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Class{}, fmt.Errorf("creating class: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, "INSERT INTO classes ("+classColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)",
		c.ID, c.TutorID, c.Title, int(c.Days), c.Clock, c.Minutes, c.Zone, c.FirstDay, c.LastDay,
		c.JoinLink, c.Everyone, now, now)
	if err != nil {
		return Class{}, fmt.Errorf("creating class: %w", err)
	}

	if err := setClassStudents(ctx, tx, c); err != nil {
		return Class{}, err
	}
	if err := tx.Commit(); err != nil {
		return Class{}, fmt.Errorf("creating class: %w", err)
	}

	return s.Class(ctx, c.ID)
}

// UpdateClass saves the new plan and clears the meetings it no longer describes.
// Anything that already happened, was cancelled, or has a recording stays put.
func (s *Store) UpdateClass(ctx context.Context, c Class) (Class, error) {
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Class{}, fmt.Errorf("updating class: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		UPDATE classes SET title = ?, weekdays = ?, starts_at = ?, minutes = ?, zone = ?, first_day = ?,
		       last_day = ?, join_link = ?, everyone = ?, updated_at = ?
		WHERE id = ?`,
		c.Title, int(c.Days), c.Clock, c.Minutes, c.Zone, c.FirstDay, c.LastDay, c.JoinLink, c.Everyone,
		formatTime(now), c.ID)
	if err != nil {
		return Class{}, fmt.Errorf("updating class: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Class{}, ErrNotFound
	}

	if err := setClassStudents(ctx, tx, c); err != nil {
		return Class{}, err
	}
	if err := dropUntouchedMeetings(ctx, tx, c.ID, now); err != nil {
		return Class{}, err
	}
	if err := tx.Commit(); err != nil {
		return Class{}, fmt.Errorf("updating class: %w", err)
	}

	return s.Class(ctx, c.ID)
}

func (s *Store) ArchiveClass(ctx context.Context, id string) error {
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("archiving class: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, "UPDATE classes SET archived_at = ?, updated_at = ? WHERE id = ? AND archived_at IS NULL",
		formatTime(now), formatTime(now), id)
	if err != nil {
		return fmt.Errorf("archiving class: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	if err := dropUntouchedMeetings(ctx, tx, id, now); err != nil {
		return err
	}
	return tx.Commit()
}

func setClassStudents(ctx context.Context, tx *sql.Tx, c Class) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM class_students WHERE class_id = ?", c.ID); err != nil {
		return fmt.Errorf("saving who is in the class: %w", err)
	}
	if c.Everyone {
		return nil
	}

	for _, id := range c.Students {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO class_students (class_id, student_id) VALUES (?, ?)", c.ID, id); err != nil {
			return fmt.Errorf("saving who is in the class: %w", err)
		}
	}
	return nil
}

func dropUntouchedMeetings(ctx context.Context, tx *sql.Tx, classID string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `
		DELETE FROM meetings
		WHERE class_id = ? AND starts_at > ? AND cancelled_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM attendance a WHERE a.meeting_id = meetings.id)
		  AND NOT EXISTS (SELECT 1 FROM materials m WHERE m.meeting_id = meetings.id)`,
		classID, formatTime(now))
	if err != nil {
		return fmt.Errorf("clearing old meetings: %w", err)
	}
	return nil
}

func (s *Store) Class(ctx context.Context, id string) (Class, error) {
	list, err := s.listClasses(ctx, "WHERE id = ?", id)
	if err != nil {
		return Class{}, err
	}
	if len(list) == 0 {
		return Class{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) Classes(ctx context.Context, tutorID string) ([]Class, error) {
	return s.listClasses(ctx, "WHERE tutor_id = ? AND archived_at IS NULL", tutorID)
}

// ClassesFor is what one student is part of: the batches for everyone, plus the ones
// they were picked for by name.
func (s *Store) ClassesFor(ctx context.Context, studentID string) ([]Class, error) {
	return s.listClasses(ctx, `
		WHERE archived_at IS NULL AND (
		  (everyone = 1 AND tutor_id = (SELECT tutor_id FROM enrolments WHERE student_id = ?))
		  OR id IN (SELECT class_id FROM class_students WHERE student_id = ?))`, studentID, studentID)
}

// OpenClasses is every class still running, for the worker that plans ahead.
func (s *Store) OpenClasses(ctx context.Context) ([]Class, error) {
	return s.listClasses(ctx, "WHERE archived_at IS NULL")
}

func (s *Store) listClasses(ctx context.Context, where string, args ...any) ([]Class, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+classColumns+" FROM classes "+where+" ORDER BY starts_at, title", args...)
	if err != nil {
		return nil, fmt.Errorf("listing classes: %w", err)
	}

	out := []Class{}
	for rows.Next() {
		var (
			c                   Class
			days                int
			lastDay, link, arch sql.NullString
			created, updated    string
		)
		err := rows.Scan(&c.ID, &c.TutorID, &c.Title, &days, &c.Clock, &c.Minutes, &c.Zone, &c.FirstDay,
			&lastDay, &link, &c.Everyone, &arch, &created, &updated)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("listing classes: %w", err)
		}

		c.Days = timetable.Days(days)
		c.LastDay, c.JoinLink = optionalString(lastDay), optionalString(link)
		if c.ArchivedAt, err = optionalTime(arch); err == nil {
			if c.CreatedAt, err = parseTime(created); err == nil {
				c.UpdatedAt, err = parseTime(updated)
			}
		}
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing classes: %w", err)
	}

	for i := range out {
		if out[i].Everyone {
			continue
		}
		if out[i].Students, err = s.classStudents(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}

	return out, nil
}

func (s *Store) classStudents(ctx context.Context, classID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT student_id FROM class_students WHERE class_id = ? ORDER BY student_id", classID)
	if err != nil {
		return nil, fmt.Errorf("reading who is in a class: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// PlanAhead writes out meetings up to until. Safe to repeat: existing meetings are
// left alone and a cancelled day stays cancelled even if the time moves.
func (s *Store) PlanAhead(ctx context.Context, c Class, until time.Time) (int, error) {
	if c.ArchivedAt != nil {
		return 0, nil
	}

	p, err := c.Plan()
	if err != nil {
		return 0, err
	}

	// From the length of one class back, so a class added mid-sitting still gets today's.
	slots, err := p.Between(s.now().Add(-time.Duration(c.Minutes)*time.Minute), until)
	if err != nil {
		return 0, fmt.Errorf("planning class %s: %w", c.ID, err)
	}
	if len(slots) == 0 {
		return 0, nil
	}

	cancelled, err := s.cancelledDays(ctx, c.ID, p.Zone)
	if err != nil {
		return 0, err
	}

	added := 0
	for _, slot := range slots {
		if cancelled[timetable.DayOf(slot.Start, p.Zone)] {
			continue
		}

		res, err := s.db.ExecContext(ctx,
			"INSERT OR IGNORE INTO meetings (id, class_id, starts_at, ends_at) VALUES (?, ?, ?, ?)",
			meetingID(c.ID, slot.Start), c.ID, formatTime(slot.Start), formatTime(slot.End))
		if err != nil {
			return added, fmt.Errorf("planning class %s: %w", c.ID, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}

	return added, nil
}

// A meeting's id comes from its class and start, so planning the same week twice
// can never make two rows for one sitting.
func meetingID(classID string, start time.Time) string {
	return classID + "-" + start.UTC().Format("20060102T1504")
}

func (s *Store) cancelledDays(ctx context.Context, classID string, zone *time.Location) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT starts_at FROM meetings WHERE class_id = ? AND cancelled_at IS NOT NULL AND starts_at > ?",
		classID, formatTime(s.now().Add(-24*time.Hour)))
	if err != nil {
		return nil, fmt.Errorf("reading cancelled days: %w", err)
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		at, err := parseTime(raw)
		if err != nil {
			return nil, err
		}
		out[timetable.DayOf(at, zone)] = true
	}
	return out, rows.Err()
}

const sittingQuery = `
	SELECT m.id, m.class_id, m.starts_at, m.ends_at, m.cancelled_at, m.warned_at, m.opened_at,
	       c.title, c.tutor_id, c.join_link,
	       (SELECT COUNT(*) FROM attendance a WHERE a.meeting_id = m.id),
	       CASE WHEN c.everyone = 1
	            THEN (SELECT COUNT(*) FROM enrolments e WHERE e.tutor_id = c.tutor_id AND e.archived_at IS NULL)
	            ELSE (SELECT COUNT(*) FROM class_students cs JOIN enrolments e ON e.student_id = cs.student_id
	                  WHERE cs.class_id = c.id AND e.archived_at IS NULL) END,
	       EXISTS (SELECT 1 FROM attendance a WHERE a.meeting_id = m.id AND a.student_id = ?)
	FROM meetings m JOIN classes c ON c.id = m.class_id`

func (s *Store) Sitting(ctx context.Context, id, viewerID string) (Sitting, error) {
	list, err := s.sittings(ctx, sittingQuery+" WHERE m.id = ?", viewerID, id)
	if err != nil {
		return Sitting{}, err
	}
	if len(list) == 0 {
		return Sitting{}, ErrNotFound
	}
	return list[0], nil
}

// SittingsFor is the tutor's diary between two moments.
func (s *Store) SittingsFor(ctx context.Context, tutorID string, from, to time.Time) ([]Sitting, error) {
	return s.sittings(ctx, sittingQuery+`
		WHERE c.tutor_id = ? AND m.starts_at >= ? AND m.starts_at < ? ORDER BY m.starts_at`,
		tutorID, tutorID, formatTime(from), formatTime(to))
}

// SittingsOf is one student's diary: only the classes they are part of.
func (s *Store) SittingsOf(ctx context.Context, studentID string, from, to time.Time) ([]Sitting, error) {
	return s.sittings(ctx, sittingQuery+`
		WHERE m.starts_at >= ? AND m.starts_at < ? AND (
		  (c.everyone = 1 AND c.tutor_id = (SELECT tutor_id FROM enrolments WHERE student_id = ?))
		  OR c.id IN (SELECT class_id FROM class_students WHERE student_id = ?))
		ORDER BY m.starts_at`,
		studentID, formatTime(from), formatTime(to), studentID, studentID)
}

// DueForWarning skips meetings that already started, so a server back from an
// outage doesn't send stale "starting in 5 minutes" pings.
func (s *Store) DueForWarning(ctx context.Context, now time.Time, lead time.Duration) ([]Sitting, error) {
	return s.sittings(ctx, sittingQuery+`
		WHERE m.cancelled_at IS NULL AND c.archived_at IS NULL AND m.warned_at IS NULL AND m.starts_at > ? AND m.starts_at <= ?`,
		"", formatTime(now), formatTime(now.Add(lead)))
}

// DueForOpening is meetings that have started and not finished, and not yet rung.
func (s *Store) DueForOpening(ctx context.Context, now time.Time) ([]Sitting, error) {
	return s.sittings(ctx, sittingQuery+`
		WHERE m.cancelled_at IS NULL AND c.archived_at IS NULL AND m.opened_at IS NULL AND m.starts_at <= ? AND m.ends_at > ?`,
		"", formatTime(now), formatTime(now))
}

// Claim marks one reminder sent. The WHERE makes it a compare-and-set: if two
// copies of the worker ever run, only one of them gets true back and rings.
func (s *Store) Claim(ctx context.Context, meetingID, which string) (bool, error) {
	column := map[string]string{"warned": "warned_at", "opened": "opened_at"}[which]
	if column == "" {
		return false, fmt.Errorf("no such reminder %q", which)
	}

	res, err := s.db.ExecContext(ctx,
		"UPDATE meetings SET "+column+" = ? WHERE id = ? AND "+column+" IS NULL",
		formatTime(s.now()), meetingID)
	if err != nil {
		return false, fmt.Errorf("claiming a reminder: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) SetCancelled(ctx context.Context, meetingID string, cancelled bool) error {
	var at any
	if cancelled {
		at = formatTime(s.now())
	}

	res, err := s.db.ExecContext(ctx, "UPDATE meetings SET cancelled_at = ? WHERE id = ?", at, meetingID)
	if err != nil {
		return fmt.Errorf("cancelling a meeting: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) sittings(ctx context.Context, query string, args ...any) ([]Sitting, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing meetings: %w", err)
	}
	defer rows.Close()

	out := []Sitting{}
	for rows.Next() {
		var (
			m                         Sitting
			starts, ends              string
			cancelled, warned, opened sql.NullString
			link                      sql.NullString
		)
		err := rows.Scan(&m.ID, &m.ClassID, &starts, &ends, &cancelled, &warned, &opened,
			&m.Title, &m.TutorID, &link, &m.Present, &m.Expected, &m.Attended)
		if err != nil {
			return nil, fmt.Errorf("listing meetings: %w", err)
		}

		m.JoinLink = optionalString(link)
		if m.StartsAt, err = parseTime(starts); err != nil {
			return nil, err
		}
		if m.EndsAt, err = parseTime(ends); err != nil {
			return nil, err
		}
		for _, pair := range []struct {
			raw sql.NullString
			to  **time.Time
		}{{cancelled, &m.CancelledAt}, {warned, &m.WarnedAt}, {opened, &m.OpenedAt}} {
			if *pair.to, err = optionalTime(pair.raw); err != nil {
				return nil, err
			}
		}

		out = append(out, m)
	}
	return out, rows.Err()
}

// Audience is everyone a meeting concerns: the tutor and the students expected at it.
func (s *Store) Audience(ctx context.Context, meetingID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.tutor_id FROM meetings m JOIN classes c ON c.id = m.class_id WHERE m.id = ?
		UNION
		SELECT e.student_id FROM meetings m JOIN classes c ON c.id = m.class_id
		JOIN enrolments e ON e.tutor_id = c.tutor_id AND e.archived_at IS NULL
		WHERE m.id = ? AND (c.everyone = 1 OR e.student_id IN (SELECT student_id FROM class_students WHERE class_id = c.id))`,
		meetingID, meetingID)
	if err != nil {
		return nil, fmt.Errorf("working out who a meeting is for: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, rows.Err()
}

type Seat struct {
	StudentID string
	Name      string
	Present   bool
	How       *string
	JoinedAt  *time.Time
}

// Register is the attendance sheet: everyone expected, ticked or not.
func (s *Store) Register(ctx context.Context, meetingID string) ([]Seat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, u.display_name, a.how, a.joined_at
		FROM meetings m JOIN classes c ON c.id = m.class_id
		JOIN enrolments e ON e.tutor_id = c.tutor_id
		JOIN users u ON u.id = e.student_id
		LEFT JOIN attendance a ON a.meeting_id = m.id AND a.student_id = u.id
		WHERE m.id = ?
		  AND (c.everyone = 1 OR u.id IN (SELECT student_id FROM class_students WHERE class_id = c.id))
		  AND (e.archived_at IS NULL OR a.student_id IS NOT NULL)
		ORDER BY u.display_name COLLATE NOCASE`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("reading the register: %w", err)
	}
	defer rows.Close()

	out := []Seat{}
	for rows.Next() {
		var (
			seat    Seat
			how, at sql.NullString
		)
		if err := rows.Scan(&seat.StudentID, &seat.Name, &how, &at); err != nil {
			return nil, err
		}
		seat.How = optionalString(how)
		seat.Present = how.Valid
		if seat.JoinedAt, err = optionalTime(at); err != nil {
			return nil, err
		}
		out = append(out, seat)
	}
	return out, rows.Err()
}

const (
	AttendedJoined = "joined"
	AttendedMarked = "marked"
)

// Attend records a student as there. The first record wins: if they pressed Join,
// the tutor ticking them later does not overwrite when they actually arrived.
func (s *Store) Attend(ctx context.Context, meetingID, studentID, how string) error {
	_, err := s.db.ExecContext(ctx,
		"INSERT OR IGNORE INTO attendance (meeting_id, student_id, joined_at, how) VALUES (?, ?, ?, ?)",
		meetingID, studentID, formatTime(s.now()), how)
	if isForeignKey(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("recording attendance: %w", err)
	}
	return nil
}

func (s *Store) Unattend(ctx context.Context, meetingID, studentID string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM attendance WHERE meeting_id = ? AND student_id = ?", meetingID, studentID); err != nil {
		return fmt.Errorf("clearing attendance: %w", err)
	}
	return nil
}

// Expects says whether a student belongs at a meeting.
func (s *Store) Expects(ctx context.Context, meetingID, studentID string) (bool, error) {
	people, err := s.Audience(ctx, meetingID)
	if err != nil {
		return false, err
	}
	for _, p := range people {
		if p == studentID {
			return true, nil
		}
	}
	return false, nil
}
