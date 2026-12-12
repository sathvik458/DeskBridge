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

const (
	KindAssignment = "assignment"
	KindTest       = "test"

	Draft     = "draft"
	Published = "published"
)

var (
	// ErrHandedIn means the attempt is already submitted, so it takes no more answers.
	ErrHandedIn = errors.New("already handed in")
	// ErrLocked means someone has started, so the questions can no longer change.
	ErrLocked = errors.New("questions are locked once a student has started")
	// ErrUnmarked means some answer still has no points.
	ErrUnmarked = errors.New("some answers still need marking")
)

type Assessment struct {
	ID           string
	TutorID      string
	Kind         string
	State        string
	Title        string
	Instructions string
	OpensAt      *time.Time
	DueAt        *time.Time
	LateUntil    *time.Time
	Minutes      int
	Everyone     bool
	Shuffle      bool
	Results      string
	MaxLeaves    int
	PaperPath    *string
	PaperName    *string
	ReleasedAt   *time.Time
	PublishedAt  *time.Time
	ArchivedAt   *time.Time
	Students     []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Window is only meaningful once there is a due time, which publishing requires.
func (a Assessment) Window() marking.Window {
	w := marking.Window{Opens: a.OpensAt, LateUntil: a.LateUntil, Minutes: a.Minutes}
	if a.DueAt != nil {
		w.Due = *a.DueAt
	}
	return w
}

type Question struct {
	ID           string
	AssessmentID string
	Position     int
	Kind         string
	Prompt       string
	Choices      []string
	Picks        []int
	Accepted     []string
	Points       int
}

func (q Question) Rule() marking.Question {
	return marking.Question{ID: q.ID, Kind: q.Kind, Choices: q.Choices, Picks: q.Picks, Accepted: q.Accepted, Points: q.Points}
}

type Attempt struct {
	ID           string
	AssessmentID string
	StudentID    string
	StudentName  string
	StartedAt    time.Time
	DeadlineAt   *time.Time
	SubmittedAt  *time.Time
	Late         bool
	Auto         bool
	Leaves       int
	Score        *int
	GradedAt     *time.Time
	Feedback     *string
}

type Answer struct {
	AttemptID  string
	QuestionID string
	Picked     []int
	Text       *string
	FilePath   *string
	FileName   *string
	FileSize   int64
	Points     *int
	Note       *string
	SavedAt    time.Time
}

// Tally is a tutor's row: how many were set it, handed in, and are waiting to be marked.
type Tally struct {
	Assessment
	Assigned  int
	Submitted int
	ToMark    int
	Points    int
}

// Work is a student's row: the assessment and, if they have started, their attempt.
type Work struct {
	Assessment
	Attempt *Attempt
	Points  int
}

type Given struct {
	Points int
	Note   *string
}

const assessmentColumns = `a.id, a.tutor_id, a.kind, a.state, a.title, a.instructions, a.opens_at, a.due_at,
	a.late_until, a.minutes, a.everyone, a.shuffle, a.results, a.max_leaves, a.paper_path, a.paper_name,
	a.released_at, a.published_at, a.archived_at, a.created_at, a.updated_at`

// audienceOf is who an assessment is set for, as a reusable SQL condition on a.
const audienceOf = `(
	(a.everyone = 1 AND a.tutor_id = (SELECT tutor_id FROM enrolments WHERE student_id = ? AND archived_at IS NULL))
	OR a.id IN (SELECT assessment_id FROM assessment_students WHERE student_id = ?))`

func timeOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func intOrNil(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func (s *Store) CreateAssessment(ctx context.Context, a Assessment, qs []Question) (Assessment, error) {
	now := formatTime(s.now())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Assessment{}, fmt.Errorf("creating assessment: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO assessments (id, tutor_id, kind, state, title, instructions, opens_at, due_at, late_until,
		                         minutes, everyone, shuffle, results, max_leaves, created_at, updated_at)
		VALUES (?, ?, ?, 'draft', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.TutorID, a.Kind, a.Title, a.Instructions, timeOrNil(a.OpensAt), timeOrNil(a.DueAt),
		timeOrNil(a.LateUntil), intOrNil(a.Minutes), a.Everyone, a.Shuffle, a.Results, a.MaxLeaves, now, now)
	if err != nil {
		return Assessment{}, fmt.Errorf("creating assessment: %w", err)
	}

	if err := setAudience(ctx, tx, a); err != nil {
		return Assessment{}, err
	}
	if err := writeQuestions(ctx, tx, a.ID, qs); err != nil {
		return Assessment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Assessment{}, fmt.Errorf("creating assessment: %w", err)
	}

	return s.Assessment(ctx, a.ID)
}

// UpdateAssessment saves the questions too when qs is not nil. Dates can always
// move; questions freeze once anyone starts, since changing them mid-answer is unfair.
func (s *Store) UpdateAssessment(ctx context.Context, a Assessment, qs []Question) (Assessment, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Assessment{}, fmt.Errorf("updating assessment: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		UPDATE assessments SET kind = ?, title = ?, instructions = ?, opens_at = ?, due_at = ?, late_until = ?,
		       minutes = ?, everyone = ?, shuffle = ?, results = ?, max_leaves = ?, updated_at = ?
		WHERE id = ? AND archived_at IS NULL`,
		a.Kind, a.Title, a.Instructions, timeOrNil(a.OpensAt), timeOrNil(a.DueAt), timeOrNil(a.LateUntil),
		intOrNil(a.Minutes), a.Everyone, a.Shuffle, a.Results, a.MaxLeaves, formatTime(s.now()), a.ID)
	if err != nil {
		return Assessment{}, fmt.Errorf("updating assessment: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Assessment{}, ErrNotFound
	}

	if err := setAudience(ctx, tx, a); err != nil {
		return Assessment{}, err
	}

	if qs != nil {
		var started bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM attempts WHERE assessment_id = ?)", a.ID).Scan(&started); err != nil {
			return Assessment{}, fmt.Errorf("updating assessment: %w", err)
		}
		if started {
			return Assessment{}, ErrLocked
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM questions WHERE assessment_id = ?", a.ID); err != nil {
			return Assessment{}, fmt.Errorf("updating assessment: %w", err)
		}
		if err := writeQuestions(ctx, tx, a.ID, qs); err != nil {
			return Assessment{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return Assessment{}, fmt.Errorf("updating assessment: %w", err)
	}
	return s.Assessment(ctx, a.ID)
}

func setAudience(ctx context.Context, tx *sql.Tx, a Assessment) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM assessment_students WHERE assessment_id = ?", a.ID); err != nil {
		return fmt.Errorf("saving who it is for: %w", err)
	}
	if a.Everyone {
		return nil
	}
	for _, id := range a.Students {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO assessment_students (assessment_id, student_id) VALUES (?, ?)", a.ID, id); err != nil {
			return fmt.Errorf("saving who it is for: %w", err)
		}
	}
	return nil
}

func writeQuestions(ctx context.Context, tx *sql.Tx, assessmentID string, qs []Question) error {
	for i, q := range qs {
		choices, _ := json.Marshal(nonNil(q.Choices))
		var accepted []byte
		if q.Kind == marking.Choice || q.Kind == marking.Multi {
			accepted, _ = json.Marshal(nonNilInts(q.Picks))
		} else {
			accepted, _ = json.Marshal(nonNil(q.Accepted))
		}

		_, err := tx.ExecContext(ctx, `
			INSERT INTO questions (id, assessment_id, position, kind, prompt, choices, accepted, points)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			q.ID, assessmentID, i, q.Kind, q.Prompt, string(choices), string(accepted), q.Points)
		if err != nil {
			return fmt.Errorf("saving question %d: %w", i+1, err)
		}
	}
	return nil
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func nonNilInts(list []int) []int {
	if list == nil {
		return []int{}
	}
	return list
}

func (s *Store) Publish(ctx context.Context, id string) (Assessment, error) {
	now := formatTime(s.now())
	res, err := s.db.ExecContext(ctx,
		"UPDATE assessments SET state = 'published', published_at = ?, updated_at = ? WHERE id = ? AND state = 'draft' AND due_at IS NOT NULL",
		now, now, id)
	if err != nil {
		return Assessment{}, fmt.Errorf("publishing: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Assessment{}, ErrNotFound
	}
	return s.Assessment(ctx, id)
}

func (s *Store) ArchiveAssessment(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE assessments SET archived_at = ?, updated_at = ? WHERE id = ? AND archived_at IS NULL",
		formatTime(s.now()), formatTime(s.now()), id)
	if err != nil {
		return fmt.Errorf("archiving assessment: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ReleaseMarks(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE assessments SET released_at = ?, updated_at = ? WHERE id = ?",
		formatTime(s.now()), formatTime(s.now()), id)
	if err != nil {
		return fmt.Errorf("releasing marks: %w", err)
	}
	return nil
}

// SetPaper attaches the question paper and hands back the one it replaced, so
// the caller can remove that file once the row no longer points at it.
func (s *Store) SetPaper(ctx context.Context, id, path, name string) (*string, error) {
	var old sql.NullString
	if err := s.db.QueryRowContext(ctx, "SELECT paper_path FROM assessments WHERE id = ?", id).Scan(&old); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("attaching paper: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE assessments SET paper_path = ?, paper_name = ?, updated_at = ? WHERE id = ?",
		path, name, formatTime(s.now()), id); err != nil {
		return nil, fmt.Errorf("attaching paper: %w", err)
	}
	return optionalString(old), nil
}

func (s *Store) Assessment(ctx context.Context, id string) (Assessment, error) {
	list, err := s.assessments(ctx, "SELECT "+assessmentColumns+" FROM assessments a WHERE a.id = ?", id)
	if err != nil {
		return Assessment{}, err
	}
	if len(list) == 0 {
		return Assessment{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) Questions(ctx context.Context, assessmentID string) ([]Question, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, assessment_id, position, kind, prompt, choices, accepted, points FROM questions WHERE assessment_id = ? ORDER BY position",
		assessmentID)
	if err != nil {
		return nil, fmt.Errorf("listing questions: %w", err)
	}
	defer rows.Close()

	out := []Question{}
	for rows.Next() {
		var (
			q                 Question
			choices, accepted string
		)
		if err := rows.Scan(&q.ID, &q.AssessmentID, &q.Position, &q.Kind, &q.Prompt, &choices, &accepted, &q.Points); err != nil {
			return nil, fmt.Errorf("listing questions: %w", err)
		}
		if err := json.Unmarshal([]byte(choices), &q.Choices); err != nil {
			return nil, fmt.Errorf("question %s choices: %w", q.ID, err)
		}
		if q.Kind == marking.Choice || q.Kind == marking.Multi {
			err = json.Unmarshal([]byte(accepted), &q.Picks)
		} else {
			err = json.Unmarshal([]byte(accepted), &q.Accepted)
		}
		if err != nil {
			return nil, fmt.Errorf("question %s key: %w", q.ID, err)
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// TutorClasswork is the tutor's list, newest due first, with the three numbers
// that tell them what needs doing.
func (s *Store) TutorClasswork(ctx context.Context, tutorID string) ([]Tally, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+assessmentColumns+`,
		CASE WHEN a.everyone = 1
		     THEN (SELECT COUNT(*) FROM enrolments e WHERE e.tutor_id = a.tutor_id AND e.archived_at IS NULL)
		     ELSE (SELECT COUNT(*) FROM assessment_students x JOIN enrolments e ON e.student_id = x.student_id
		           WHERE x.assessment_id = a.id AND e.archived_at IS NULL) END,
		(SELECT COUNT(*) FROM attempts t WHERE t.assessment_id = a.id AND t.submitted_at IS NOT NULL),
		(SELECT COUNT(*) FROM attempts t WHERE t.assessment_id = a.id AND t.submitted_at IS NOT NULL AND t.graded_at IS NULL),
		(SELECT COALESCE(SUM(points), 0) FROM questions q WHERE q.assessment_id = a.id)
		FROM assessments a WHERE a.tutor_id = ? AND a.archived_at IS NULL
		ORDER BY a.state = 'draft' DESC, a.due_at DESC, a.created_at DESC`, tutorID)
	if err != nil {
		return nil, fmt.Errorf("listing classwork: %w", err)
	}
	defer rows.Close()

	out := []Tally{}
	for rows.Next() {
		var t Tally
		a, err := scanAssessment(rows, &t.Assigned, &t.Submitted, &t.ToMark, &t.Points)
		if err != nil {
			return nil, fmt.Errorf("listing classwork: %w", err)
		}
		t.Assessment = a
		out = append(out, t)
	}
	return out, rows.Err()
}

// StudentClasswork is what a student has been set and can already see, with
// their attempt if they have one.
func (s *Store) StudentClasswork(ctx context.Context, studentID string) ([]Work, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+assessmentColumns+`,
		(SELECT COALESCE(SUM(points), 0) FROM questions q WHERE q.assessment_id = a.id), t.id
		FROM assessments a LEFT JOIN attempts t ON t.assessment_id = a.id AND t.student_id = ?
		WHERE a.state = 'published' AND a.archived_at IS NULL AND (a.opens_at IS NULL OR a.opens_at <= ?)
		  AND `+audienceOf+`
		ORDER BY a.due_at`, studentID, formatTime(s.now()), studentID, studentID)
	if err != nil {
		return nil, fmt.Errorf("listing classwork: %w", err)
	}

	var (
		out []Work
		ids []sql.NullString
	)
	for rows.Next() {
		var (
			w  Work
			id sql.NullString
		)
		a, err := scanAssessment(rows, &w.Points, &id)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("listing classwork: %w", err)
		}
		w.Assessment = a
		out = append(out, w)
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing classwork: %w", err)
	}

	for i, id := range ids {
		if !id.Valid {
			continue
		}
		at, err := s.AttemptByID(ctx, id.String)
		if err != nil {
			return nil, err
		}
		out[i].Attempt = &at
	}
	if out == nil {
		out = []Work{}
	}
	return out, nil
}

// SetFor says whether a student is one of the people an assessment is set for.
func (s *Store) SetFor(ctx context.Context, assessmentID, studentID string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM assessments a WHERE a.id = ? AND "+audienceOf+")",
		assessmentID, studentID, studentID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("checking who it is for: %w", err)
	}
	return ok, nil
}

// Takers is everyone an assessment is set for, by name, so the results table can
// list the students who never started as well as those who did.
func (s *Store) Takers(ctx context.Context, assessmentID string) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, u.username, u.display_name, u.role, u.created_at, u.updated_at
		FROM assessments a JOIN enrolments e ON e.tutor_id = a.tutor_id AND e.archived_at IS NULL
		JOIN users u ON u.id = e.student_id
		WHERE a.id = ? AND (a.everyone = 1 OR u.id IN (SELECT student_id FROM assessment_students WHERE assessment_id = a.id))
		ORDER BY u.display_name COLLATE NOCASE`, assessmentID)
	if err != nil {
		return nil, fmt.Errorf("listing takers: %w", err)
	}
	defer rows.Close()

	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) assessments(ctx context.Context, query string, args ...any) ([]Assessment, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading assessments: %w", err)
	}

	out := []Assessment{}
	for rows.Next() {
		a, err := scanAssessment(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("reading assessments: %w", err)
		}
		out = append(out, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range out {
		if out[i].Everyone {
			continue
		}
		if out[i].Students, err = s.assessmentStudents(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) assessmentStudents(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT student_id FROM assessment_students WHERE assessment_id = ? ORDER BY student_id", id)
	if err != nil {
		return nil, fmt.Errorf("reading who it is for: %w", err)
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

func scanAssessment(src scanner, extra ...any) (Assessment, error) {
	var (
		a                                     Assessment
		opens, due, late, released, pub, arch sql.NullString
		minutes                               sql.NullInt64
		paper, paperName                      sql.NullString
		created, updated                      string
	)
	dest := append([]any{&a.ID, &a.TutorID, &a.Kind, &a.State, &a.Title, &a.Instructions, &opens, &due, &late,
		&minutes, &a.Everyone, &a.Shuffle, &a.Results, &a.MaxLeaves, &paper, &paperName,
		&released, &pub, &arch, &created, &updated}, extra...)
	if err := src.Scan(dest...); err != nil {
		return Assessment{}, err
	}

	a.Minutes = int(minutes.Int64)
	a.PaperPath, a.PaperName = optionalString(paper), optionalString(paperName)

	var err error
	for _, pair := range []struct {
		raw sql.NullString
		to  **time.Time
	}{{opens, &a.OpensAt}, {due, &a.DueAt}, {late, &a.LateUntil}, {released, &a.ReleasedAt}, {pub, &a.PublishedAt}, {arch, &a.ArchivedAt}} {
		if *pair.to, err = optionalTime(pair.raw); err != nil {
			return Assessment{}, err
		}
	}
	if a.CreatedAt, err = parseTime(created); err != nil {
		return Assessment{}, err
	}
	if a.UpdatedAt, err = parseTime(updated); err != nil {
		return Assessment{}, err
	}
	return a, nil
}
