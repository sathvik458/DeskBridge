package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/marking"
)

const attemptColumns = `t.id, t.assessment_id, t.student_id, u.display_name, t.started_at, t.deadline_at,
	t.submitted_at, t.late, t.auto, t.leaves, t.score, t.graded_at, t.feedback`

// StartAttempt is safe to press twice: the unique (assessment, student) pair hands
// back the first attempt, so a refresh can never restart a student's clock.
func (s *Store) StartAttempt(ctx context.Context, a Attempt) (Attempt, error) {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO attempts (id, assessment_id, student_id, started_at, deadline_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (assessment_id, student_id) DO NOTHING`,
		a.ID, a.AssessmentID, a.StudentID, formatTime(a.StartedAt), timeOrNil(a.DeadlineAt))
	if err != nil {
		return Attempt{}, fmt.Errorf("starting: %w", err)
	}
	return s.AttemptFor(ctx, a.AssessmentID, a.StudentID)
}

func (s *Store) AttemptFor(ctx context.Context, assessmentID, studentID string) (Attempt, error) {
	return s.oneAttempt(ctx, "WHERE t.assessment_id = ? AND t.student_id = ?", assessmentID, studentID)
}

func (s *Store) AttemptByID(ctx context.Context, id string) (Attempt, error) {
	return s.oneAttempt(ctx, "WHERE t.id = ?", id)
}

func (s *Store) Attempts(ctx context.Context, assessmentID string) ([]Attempt, error) {
	return s.attempts(ctx, "WHERE t.assessment_id = ? ORDER BY u.display_name COLLATE NOCASE", assessmentID)
}

func (s *Store) oneAttempt(ctx context.Context, where string, args ...any) (Attempt, error) {
	list, err := s.attempts(ctx, where, args...)
	if err != nil {
		return Attempt{}, err
	}
	if len(list) == 0 {
		return Attempt{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) attempts(ctx context.Context, where string, args ...any) ([]Attempt, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+attemptColumns+" FROM attempts t JOIN users u ON u.id = t.student_id "+where, args...)
	if err != nil {
		return nil, fmt.Errorf("reading attempts: %w", err)
	}
	defer rows.Close()

	out := []Attempt{}
	for rows.Next() {
		var (
			a                           Attempt
			started                     string
			deadline, submitted, graded sql.NullString
			score                       sql.NullInt64
			feedback                    sql.NullString
		)
		if err := rows.Scan(&a.ID, &a.AssessmentID, &a.StudentID, &a.StudentName, &started, &deadline,
			&submitted, &a.Late, &a.Auto, &a.Leaves, &score, &graded, &feedback); err != nil {
			return nil, fmt.Errorf("reading attempts: %w", err)
		}
		if a.StartedAt, err = parseTime(started); err != nil {
			return nil, err
		}
		for _, pair := range []struct {
			raw sql.NullString
			to  **time.Time
		}{{deadline, &a.DeadlineAt}, {submitted, &a.SubmittedAt}, {graded, &a.GradedAt}} {
			if *pair.to, err = optionalTime(pair.raw); err != nil {
				return nil, err
			}
		}
		if score.Valid {
			n := int(score.Int64)
			a.Score = &n
		}
		a.Feedback = optionalString(feedback)
		out = append(out, a)
	}
	return out, rows.Err()
}

// SaveAnswer touches the attempt row first to take the write lock, so a submit at
// the same moment either includes this answer or refuses it.
func (s *Store) SaveAnswer(ctx context.Context, a Answer) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saving answer: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, "UPDATE attempts SET id = id WHERE id = ? AND submitted_at IS NULL", a.AttemptID)
	if err != nil {
		return fmt.Errorf("saving answer: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrHandedIn
	}

	var picked any
	if a.Picked != nil {
		raw, _ := json.Marshal(a.Picked)
		picked = string(raw)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO answers (attempt_id, question_id, picked, text, file_path, file_name, file_size, saved_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (attempt_id, question_id) DO UPDATE SET
			picked = excluded.picked, text = excluded.text, saved_at = excluded.saved_at,
			file_path = COALESCE(excluded.file_path, answers.file_path),
			file_name = COALESCE(excluded.file_name, answers.file_name),
			file_size = COALESCE(excluded.file_size, answers.file_size)`,
		a.AttemptID, a.QuestionID, picked, a.Text, a.FilePath, a.FileName, nullSize(a.FileSize), formatTime(s.now()))
	if isForeignKey(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("saving answer: %w", err)
	}
	return tx.Commit()
}

func nullSize(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

// ReplaceFile swaps the file on an answer and returns the old path for cleanup.
func (s *Store) ReplaceFile(ctx context.Context, a Answer) (*string, error) {
	var old sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT file_path FROM answers WHERE attempt_id = ? AND question_id = ?", a.AttemptID, a.QuestionID).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("replacing a file: %w", err)
	}
	if err := s.SaveAnswer(ctx, a); err != nil {
		return nil, err
	}
	return optionalString(old), nil
}

func (s *Store) Answers(ctx context.Context, attemptID string) ([]Answer, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT attempt_id, question_id, picked, text, file_path, file_name, file_size, points, note, saved_at
		FROM answers WHERE attempt_id = ?`, attemptID)
	if err != nil {
		return nil, fmt.Errorf("reading answers: %w", err)
	}
	defer rows.Close()

	out := []Answer{}
	for rows.Next() {
		var (
			a                              Answer
			picked, text, path, name, note sql.NullString
			size, points                   sql.NullInt64
			saved                          string
		)
		if err := rows.Scan(&a.AttemptID, &a.QuestionID, &picked, &text, &path, &name, &size, &points, &note, &saved); err != nil {
			return nil, fmt.Errorf("reading answers: %w", err)
		}
		if picked.Valid {
			if err := json.Unmarshal([]byte(picked.String), &a.Picked); err != nil {
				return nil, fmt.Errorf("reading answers: %w", err)
			}
		}
		a.Text, a.FilePath, a.FileName, a.Note = optionalString(text), optionalString(path), optionalString(name), optionalString(note)
		a.FileSize = size.Int64
		if points.Valid {
			n := int(points.Int64)
			a.Points = &n
		}
		if a.SavedAt, err = parseTime(saved); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Submit stores the machine's marks; unanswered questions get an empty zero row.
// The score is set only when nothing is left for a person to read.
func (s *Store) Submit(ctx context.Context, attemptID string, late, auto bool, marks map[string]*int) (Attempt, error) {
	now := formatTime(s.now())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attempt{}, fmt.Errorf("handing in: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, "UPDATE attempts SET submitted_at = ?, late = ?, auto = ? WHERE id = ? AND submitted_at IS NULL",
		now, late, auto, attemptID)
	if err != nil {
		return Attempt{}, fmt.Errorf("handing in: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Attempt{}, ErrHandedIn
	}

	if err := writeMarks(ctx, tx, attemptID, marks, now); err != nil {
		return Attempt{}, err
	}
	if err := settle(ctx, tx, attemptID, now); err != nil {
		return Attempt{}, err
	}
	if err := tx.Commit(); err != nil {
		return Attempt{}, fmt.Errorf("handing in: %w", err)
	}
	return s.AttemptByID(ctx, attemptID)
}

func writeMarks(ctx context.Context, tx *sql.Tx, attemptID string, marks map[string]*int, now string) error {
	for qid, pts := range marks {
		var p any
		if pts != nil {
			p = *pts
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO answers (attempt_id, question_id, points, saved_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (attempt_id, question_id) DO UPDATE SET points = excluded.points`,
			attemptID, qid, p, now)
		if err != nil {
			return fmt.Errorf("writing marks: %w", err)
		}
	}
	return nil
}

// settle sets the total once every answer has points, and only then.
func settle(ctx context.Context, tx *sql.Tx, attemptID, now string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE attempts SET score = (SELECT COALESCE(SUM(points), 0) FROM answers WHERE attempt_id = ?), graded_at = ?
		WHERE id = ? AND submitted_at IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM answers WHERE attempt_id = ? AND points IS NULL)`,
		attemptID, now, attemptID, attemptID)
	if err != nil {
		return fmt.Errorf("adding up marks: %w", err)
	}
	return nil
}

// Unsubmit is Google Classroom's "unsubmit": allowed until the tutor marks it, for
// assignments only, and it clears the machine's marks so they are redone.
func (s *Store) Unsubmit(ctx context.Context, attemptID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("unsubmitting: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		UPDATE attempts SET submitted_at = NULL, late = 0, score = NULL, graded_at = NULL
		WHERE id = ? AND submitted_at IS NOT NULL AND tutor_marked = 0`, attemptID)
	if err != nil {
		return fmt.Errorf("unsubmitting: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrHandedIn
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM answers WHERE attempt_id = ? AND picked IS NULL AND text IS NULL AND file_path IS NULL`, attemptID); err != nil {
		return fmt.Errorf("unsubmitting: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE answers SET points = NULL WHERE attempt_id = ?", attemptID); err != nil {
		return fmt.Errorf("unsubmitting: %w", err)
	}
	return tx.Commit()
}

// Grade saves the tutor's marks and feedback; finish also totals it up and fails
// with ErrUnmarked if anything is still unmarked.
func (s *Store) Grade(ctx context.Context, attemptID string, marks map[string]Given, feedback *string, finish bool) (Attempt, error) {
	now := formatTime(s.now())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attempt{}, fmt.Errorf("marking: %w", err)
	}
	defer tx.Rollback()

	for qid, m := range marks {
		res, err := tx.ExecContext(ctx, "UPDATE answers SET points = ?, note = ? WHERE attempt_id = ? AND question_id = ?",
			m.Points, m.Note, attemptID, qid)
		if err != nil {
			return Attempt{}, fmt.Errorf("marking: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return Attempt{}, ErrNotFound
		}
	}

	if _, err := tx.ExecContext(ctx, "UPDATE attempts SET feedback = ? WHERE id = ?", feedback, attemptID); err != nil {
		return Attempt{}, fmt.Errorf("marking: %w", err)
	}

	if finish {
		var waiting bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM answers WHERE attempt_id = ? AND points IS NULL)", attemptID).Scan(&waiting); err != nil {
			return Attempt{}, fmt.Errorf("marking: %w", err)
		}
		if waiting {
			return Attempt{}, ErrUnmarked
		}
		if err := settle(ctx, tx, attemptID, now); err != nil {
			return Attempt{}, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE attempts SET tutor_marked = 1 WHERE id = ?", attemptID); err != nil {
			return Attempt{}, fmt.Errorf("marking: %w", err)
		}
	} else if _, err := tx.ExecContext(ctx, "UPDATE attempts SET graded_at = NULL, score = NULL, tutor_marked = 0 WHERE id = ?", attemptID); err != nil {
		return Attempt{}, fmt.Errorf("marking: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Attempt{}, fmt.Errorf("marking: %w", err)
	}
	return s.AttemptByID(ctx, attemptID)
}

// Retake throws an attempt away so the student can start again. Any files it
// held stop being referenced and the orphan sweep takes them.
func (s *Store) Retake(ctx context.Context, attemptID string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM attempts WHERE id = ?", attemptID)
	if err != nil {
		return fmt.Errorf("allowing a retake: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

var counted = map[string]bool{"left": true, "fullscreen_off": true}

// LogEvent records what the test page saw, and returns how many times the student has
// now left the test. Events after hand-in are dropped, not stored.
func (s *Store) LogEvent(ctx context.Context, attemptID, kind string) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("noting an event: %w", err)
	}
	defer tx.Rollback()

	bump := 0
	if counted[kind] {
		bump = 1
	}
	res, err := tx.ExecContext(ctx, "UPDATE attempts SET leaves = leaves + ? WHERE id = ? AND submitted_at IS NULL", bump, attemptID)
	if err != nil {
		return 0, fmt.Errorf("noting an event: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrHandedIn
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO attempt_events (attempt_id, kind, at) VALUES (?, ?, ?)",
		attemptID, kind, formatTime(s.now())); err != nil {
		return 0, fmt.Errorf("noting an event: %w", err)
	}

	var leaves int
	if err := tx.QueryRowContext(ctx, "SELECT leaves FROM attempts WHERE id = ?", attemptID).Scan(&leaves); err != nil {
		return 0, fmt.Errorf("noting an event: %w", err)
	}
	return leaves, tx.Commit()
}

type AttemptEvent struct {
	Kind string
	At   time.Time
}

func (s *Store) Events(ctx context.Context, attemptID string) ([]AttemptEvent, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT kind, at FROM attempt_events WHERE attempt_id = ? ORDER BY id", attemptID)
	if err != nil {
		return nil, fmt.Errorf("reading events: %w", err)
	}
	defer rows.Close()

	out := []AttemptEvent{}
	for rows.Next() {
		var (
			e  AttemptEvent
			at string
		)
		if err := rows.Scan(&e.Kind, &at); err != nil {
			return nil, err
		}
		if e.At, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// OverdueTests are timed attempts whose clock ran out without a hand-in, usually
// because the tab was closed. The worker submits them with what was saved.
func (s *Store) OverdueTests(ctx context.Context, now time.Time) ([]Attempt, error) {
	return s.attempts(ctx, `JOIN assessments a ON a.id = t.assessment_id
		WHERE t.submitted_at IS NULL AND a.kind = 'test' AND t.deadline_at < ?`, formatTime(now.Add(-marking.Grace)))
}

// DueWithin is published work due in (now, now+within] that has not had the named
// reminder yet.
func (s *Store) DueWithin(ctx context.Context, now time.Time, within time.Duration, reminder string) ([]Assessment, error) {
	column := map[string]string{"day": "warned_day_at", "hour": "warned_hour_at"}[reminder]
	if column == "" {
		return nil, fmt.Errorf("no such reminder %q", reminder)
	}
	return s.assessments(ctx, "SELECT "+assessmentColumns+` FROM assessments a
		WHERE a.state = 'published' AND a.archived_at IS NULL AND a.`+column+` IS NULL
		  AND a.due_at > ? AND a.due_at <= ?`, formatTime(now), formatTime(now.Add(within)))
}

// ClaimReminder is the same compare-and-set the class bell uses.
func (s *Store) ClaimReminder(ctx context.Context, assessmentID, reminder string) (bool, error) {
	column := map[string]string{"day": "warned_day_at", "hour": "warned_hour_at"}[reminder]
	if column == "" {
		return false, fmt.Errorf("no such reminder %q", reminder)
	}
	res, err := s.db.ExecContext(ctx, "UPDATE assessments SET "+column+" = ? WHERE id = ? AND "+column+" IS NULL",
		formatTime(s.now()), assessmentID)
	if err != nil {
		return false, fmt.Errorf("claiming a reminder: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// StillToHandIn is who a reminder should go to: set the work, not yet submitted.
func (s *Store) StillToHandIn(ctx context.Context, assessmentID string) ([]string, error) {
	takers, err := s.Takers(ctx, assessmentID)
	if err != nil {
		return nil, err
	}
	done, err := s.attempts(ctx, "WHERE t.assessment_id = ? AND t.submitted_at IS NOT NULL", assessmentID)
	if err != nil {
		return nil, err
	}

	handedIn := map[string]bool{}
	for _, a := range done {
		handedIn[a.StudentID] = true
	}
	out := []string{}
	for _, u := range takers {
		if !handedIn[u.ID] {
			out = append(out, u.ID)
		}
	}
	return out, nil
}

type WrittenAnswer struct {
	StudentID   string
	StudentName string
	QuestionID  string
	Text        string
}

// WrittenAnswers is every handed-in text answer on an assessment, for the copy check.
func (s *Store) WrittenAnswers(ctx context.Context, assessmentID string) ([]WrittenAnswer, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.student_id, u.display_name, a.question_id, a.text
		FROM answers a JOIN attempts t ON t.id = a.attempt_id JOIN users u ON u.id = t.student_id
		WHERE t.assessment_id = ? AND t.submitted_at IS NOT NULL AND a.text IS NOT NULL AND trim(a.text) <> ''
		ORDER BY a.question_id, u.display_name`, assessmentID)
	if err != nil {
		return nil, fmt.Errorf("reading written answers: %w", err)
	}
	defer rows.Close()

	out := []WrittenAnswer{}
	for rows.Next() {
		var w WrittenAnswer
		if err := rows.Scan(&w.StudentID, &w.StudentName, &w.QuestionID, &w.Text); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
