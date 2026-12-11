package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	RoleTutor   = "tutor"
	RoleStudent = "student"
)

var (
	ErrUsernameTaken = errors.New("that username is taken")
	ErrCodeRefused   = errors.New("that code is wrong or has expired")
)

// Enrolment is a student as the tutor's roster sees them: the account, how to reach
// them, and what they pay each month.
type Enrolment struct {
	Student    User
	TutorID    string
	Phone      *string
	FeeMinor   int64
	Currency   string
	JoinedOn   string
	Note       *string
	Claimed    bool
	CodeLive   bool
	ArchivedAt *time.Time
}

func (e Enrolment) Archived() bool {
	return e.ArchivedAt != nil
}

const enrolmentQuery = `
	SELECT u.id, u.username, u.display_name, u.role, u.created_at, u.updated_at,
	       e.tutor_id, e.phone, e.fee_minor, e.currency, e.joined_on, e.note,
	       u.pass_hash IS NOT NULL,
	       e.setup_hash IS NOT NULL AND e.setup_expires > ?,
	       e.archived_at
	FROM enrolments e JOIN users u ON u.id = e.student_id`

// AddStudent writes the account and its enrolment together, so a student never
// exists without a place on a roster, or the other way round.
func (s *Store) AddStudent(ctx context.Context, e Enrolment, codeHash string, codeExpires time.Time) (Enrolment, error) {
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Enrolment{}, fmt.Errorf("adding a student: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx,
		"INSERT INTO users ("+userColumns+") VALUES (?, ?, ?, ?, ?, ?)",
		e.Student.ID, e.Student.Username, e.Student.DisplayName, RoleStudent,
		formatTime(now), formatTime(now))
	if isUnique(err) {
		return Enrolment{}, ErrUsernameTaken
	}
	if err != nil {
		return Enrolment{}, fmt.Errorf("adding a student: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO enrolments (student_id, tutor_id, phone, fee_minor, currency, joined_on, note,
		                        setup_hash, setup_expires, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Student.ID, e.TutorID, e.Phone, e.FeeMinor, e.Currency, e.JoinedOn, e.Note,
		codeHash, formatTime(codeExpires), formatTime(now), formatTime(now))
	if err != nil {
		return Enrolment{}, fmt.Errorf("adding a student: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Enrolment{}, fmt.Errorf("adding a student: %w", err)
	}

	return s.Enrolment(ctx, e.Student.ID)
}

func (s *Store) Enrolment(ctx context.Context, studentID string) (Enrolment, error) {
	row := s.db.QueryRowContext(ctx, enrolmentQuery+" WHERE e.student_id = ?",
		formatTime(s.now()), studentID)

	e, err := scanEnrolment(row)
	if err != nil {
		return Enrolment{}, fmt.Errorf("looking up student %s: %w", studentID, err)
	}

	return e, nil
}

// Roster lists a tutor's students by name. Archived students stay in the database
// so their payments and attendance still add up, but are left out unless asked for.
func (s *Store) Roster(ctx context.Context, tutorID string, withArchived bool) ([]Enrolment, error) {
	query := enrolmentQuery + " WHERE e.tutor_id = ?"
	if !withArchived {
		query += " AND e.archived_at IS NULL"
	}
	query += " ORDER BY u.display_name COLLATE NOCASE, u.id"

	rows, err := s.db.QueryContext(ctx, query, formatTime(s.now()), tutorID)
	if err != nil {
		return nil, fmt.Errorf("reading the roster: %w", err)
	}
	defer rows.Close()

	out := []Enrolment{}
	for rows.Next() {
		e, err := scanEnrolment(rows)
		if err != nil {
			return nil, fmt.Errorf("reading the roster: %w", err)
		}
		out = append(out, e)
	}

	return out, rows.Err()
}

// UpdateEnrolment saves the editable parts: name, contact, fee and note. The username
// is left alone because it is what the student signs in with.
func (s *Store) UpdateEnrolment(ctx context.Context, e Enrolment) (Enrolment, error) {
	now := formatTime(s.now())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Enrolment{}, fmt.Errorf("updating student %s: %w", e.Student.ID, err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		UPDATE enrolments SET phone = ?, fee_minor = ?, currency = ?, note = ?, updated_at = ?
		WHERE student_id = ?`,
		e.Phone, e.FeeMinor, e.Currency, e.Note, now, e.Student.ID)
	if err != nil {
		return Enrolment{}, fmt.Errorf("updating student %s: %w", e.Student.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Enrolment{}, fmt.Errorf("student %s: %w", e.Student.ID, ErrNotFound)
	}

	_, err = tx.ExecContext(ctx, "UPDATE users SET display_name = ?, updated_at = ? WHERE id = ?",
		e.Student.DisplayName, now, e.Student.ID)
	if err != nil {
		return Enrolment{}, fmt.Errorf("updating student %s: %w", e.Student.ID, err)
	}

	if err := tx.Commit(); err != nil {
		return Enrolment{}, fmt.Errorf("updating student %s: %w", e.Student.ID, err)
	}

	return s.Enrolment(ctx, e.Student.ID)
}

func (s *Store) SetArchived(ctx context.Context, studentID string, archived bool) (Enrolment, error) {
	var at any
	if archived {
		at = formatTime(s.now())
	}

	res, err := s.db.ExecContext(ctx,
		"UPDATE enrolments SET archived_at = ?, updated_at = ? WHERE student_id = ?",
		at, formatTime(s.now()), studentID)
	if err != nil {
		return Enrolment{}, fmt.Errorf("archiving student %s: %w", studentID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Enrolment{}, fmt.Errorf("student %s: %w", studentID, ErrNotFound)
	}

	return s.Enrolment(ctx, studentID)
}

// SetSetupCode replaces whatever code the student had. A tutor uses it both for a
// new student and for one who has forgotten their password.
func (s *Store) SetSetupCode(ctx context.Context, studentID, codeHash string, expires time.Time) error {
	res, err := s.db.ExecContext(ctx,
		"UPDATE enrolments SET setup_hash = ?, setup_expires = ?, updated_at = ? WHERE student_id = ?",
		codeHash, formatTime(expires), formatTime(s.now()), studentID)
	if err != nil {
		return fmt.Errorf("setting a code for %s: %w", studentID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("student %s: %w", studentID, ErrNotFound)
	}

	return nil
}

// UseSetupCode compares in constant time, and the UPDATE repeats the hash in its
// WHERE so two people racing with one code cannot both win.
func (s *Store) UseSetupCode(ctx context.Context, username string, matches func(hash string) bool, passHash string) (User, error) {
	var (
		id, hash string
		expires  sql.NullString
		archived sql.NullString
	)

	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, COALESCE(e.setup_hash, ''), e.setup_expires, e.archived_at
		FROM users u JOIN enrolments e ON e.student_id = u.id
		WHERE u.username = ?`, username).Scan(&id, &hash, &expires, &archived)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrCodeRefused
	}
	if err != nil {
		return User{}, fmt.Errorf("checking a setup code: %w", err)
	}

	if hash == "" || archived.Valid || !matches(hash) || !expires.Valid || expires.String <= formatTime(s.now()) {
		return User{}, ErrCodeRefused
	}

	now := formatTime(s.now())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("using a setup code: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		"UPDATE enrolments SET setup_hash = NULL, setup_expires = NULL, updated_at = ? WHERE student_id = ? AND setup_hash = ?",
		now, id, hash)
	if err != nil {
		return User{}, fmt.Errorf("using a setup code: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return User{}, ErrCodeRefused
	}

	if _, err := tx.ExecContext(ctx, "UPDATE users SET pass_hash = ?, updated_at = ? WHERE id = ?", passHash, now, id); err != nil {
		return User{}, fmt.Errorf("using a setup code: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("using a setup code: %w", err)
	}

	return s.User(ctx, id)
}

func (s *Store) UsernameTaken(ctx context.Context, username string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE username = ?", username).Scan(&n); err != nil {
		return false, fmt.Errorf("checking username %s: %w", username, err)
	}
	return n > 0, nil
}

// TheTutor is the account that owns this server. A server holds one tutor's
// practice today; hosting several means this becomes a lookup by workspace.
func (s *Store) TheTutor(ctx context.Context) (User, error) {
	row := s.db.QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM users WHERE role = 'tutor' ORDER BY created_at, id LIMIT 1")

	u, err := scanUser(row)
	if err != nil {
		return User{}, fmt.Errorf("looking up the tutor: %w", err)
	}

	return u, nil
}

func scanEnrolment(src scanner) (Enrolment, error) {
	var (
		e                    Enrolment
		createdAt, updatedAt string
		phone, note          sql.NullString
		archived             sql.NullString
	)

	err := src.Scan(&e.Student.ID, &e.Student.Username, &e.Student.DisplayName, &e.Student.Role,
		&createdAt, &updatedAt, &e.TutorID, &phone, &e.FeeMinor, &e.Currency, &e.JoinedOn, &note,
		&e.Claimed, &e.CodeLive, &archived)
	if errors.Is(err, sql.ErrNoRows) {
		return Enrolment{}, ErrNotFound
	}
	if err != nil {
		return Enrolment{}, err
	}

	e.Phone = optionalString(phone)
	e.Note = optionalString(note)

	if e.Student.CreatedAt, err = parseTime(createdAt); err != nil {
		return Enrolment{}, err
	}
	if e.Student.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return Enrolment{}, err
	}
	if e.ArchivedAt, err = optionalTime(archived); err != nil {
		return Enrolment{}, err
	}

	return e, nil
}
