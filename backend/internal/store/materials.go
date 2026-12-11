package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	MaterialNote      = "note"
	MaterialRecording = "recording"

	StateWriting = "writing"
	StateReady   = "ready"
)

// ErrOutOfStep means a recording piece arrived out of order. The caller answers
// with how many pieces are already in, and the browser carries on from there.
var ErrOutOfStep = errors.New("recording piece out of order")

type Material struct {
	ID          string
	MeetingID   string
	Kind        string
	Title       string
	StoredPath  string
	ContentType string
	SizeBytes   int64
	Pieces      int
	State       string
	CreatedBy   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Shelved is a material with the class and day it came from, for the library list.
type Shelved struct {
	Material
	ClassTitle string
	HeldAt     time.Time
}

const materialColumns = `mt.id, mt.meeting_id, mt.kind, mt.title, mt.stored_path, mt.content_type,
	mt.size_bytes, mt.pieces, mt.state, mt.created_by, mt.created_at, mt.updated_at`

func (s *Store) AddMaterial(ctx context.Context, m Material) (Material, error) {
	now := formatTime(s.now())

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO materials (id, meeting_id, kind, title, stored_path, content_type, size_bytes, pieces,
		                       state, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.MeetingID, m.Kind, m.Title, m.StoredPath, m.ContentType, m.SizeBytes, m.Pieces,
		m.State, m.CreatedBy, now, now)
	if isForeignKey(err) {
		return Material{}, ErrNotFound
	}
	if err != nil {
		return Material{}, fmt.Errorf("adding material: %w", err)
	}

	return s.Material(ctx, m.ID)
}

func (s *Store) Material(ctx context.Context, id string) (Material, error) {
	list, err := s.listMaterials(ctx, "SELECT "+materialColumns+" FROM materials mt WHERE mt.id = ?", id)
	if err != nil {
		return Material{}, err
	}
	if len(list) == 0 {
		return Material{}, ErrNotFound
	}
	return list[0].Material, nil
}

// Library is every finished material a person can open, newest class first.
func (s *Store) Library(ctx context.Context, viewerID, role string) ([]Shelved, error) {
	query := "SELECT " + materialColumns + `, c.title, m.starts_at
		FROM materials mt JOIN meetings m ON m.id = mt.meeting_id JOIN classes c ON c.id = m.class_id
		WHERE mt.state = 'ready' AND `

	if role == RoleTutor {
		return s.listMaterials(ctx, query+"c.tutor_id = ? ORDER BY m.starts_at DESC, mt.created_at", viewerID)
	}

	return s.listMaterials(ctx, query+`(
		  (c.everyone = 1 AND c.tutor_id = (SELECT tutor_id FROM enrolments WHERE student_id = ?))
		  OR c.id IN (SELECT class_id FROM class_students WHERE student_id = ?))
		ORDER BY m.starts_at DESC, mt.created_at`, viewerID, viewerID)
}

func (s *Store) MaterialsFor(ctx context.Context, meetingID string) ([]Material, error) {
	list, err := s.listMaterials(ctx,
		"SELECT "+materialColumns+" FROM materials mt WHERE mt.meeting_id = ? ORDER BY mt.created_at", meetingID)
	if err != nil {
		return nil, err
	}

	out := make([]Material, 0, len(list))
	for _, m := range list {
		out = append(out, m.Material)
	}
	return out, nil
}

// AddPiece counts one more piece in. The piece number has to be the next one, so a
// retried piece that already landed is refused instead of being counted twice.
func (s *Store) AddPiece(ctx context.Context, id string, index int, size int64) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE materials SET pieces = pieces + 1, size_bytes = size_bytes + ?, updated_at = ?
		WHERE id = ? AND state = 'writing' AND pieces = ?`,
		size, formatTime(s.now()), id, index)
	if err != nil {
		return fmt.Errorf("counting a recording piece: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrOutOfStep
	}
	return nil
}

func (s *Store) FinishRecording(ctx context.Context, id string) (Material, error) {
	_, err := s.db.ExecContext(ctx,
		"UPDATE materials SET state = 'ready', updated_at = ? WHERE id = ? AND state = 'writing'",
		formatTime(s.now()), id)
	if err != nil {
		return Material{}, fmt.Errorf("finishing a recording: %w", err)
	}
	return s.Material(ctx, id)
}

// StaleRecordings are ones nobody has added to since before, usually because the
// tutor's laptop slept or the tab closed mid-class.
func (s *Store) StaleRecordings(ctx context.Context, before time.Time) ([]Material, error) {
	list, err := s.listMaterials(ctx,
		"SELECT "+materialColumns+" FROM materials mt WHERE mt.state = 'writing' AND mt.updated_at < ?",
		formatTime(before))
	if err != nil {
		return nil, err
	}

	out := make([]Material, 0, len(list))
	for _, m := range list {
		out = append(out, m.Material)
	}
	return out, nil
}

func (s *Store) RemoveMaterial(ctx context.Context, id string) (Material, error) {
	m, err := s.Material(ctx, id)
	if err != nil {
		return Material{}, err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM materials WHERE id = ?", id); err != nil {
		return Material{}, fmt.Errorf("removing material: %w", err)
	}
	return m, nil
}

func (s *Store) listMaterials(ctx context.Context, query string, args ...any) ([]Shelved, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing materials: %w", err)
	}
	defer rows.Close()

	cols, _ := rows.Columns()
	withClass := len(cols) > 12

	out := []Shelved{}
	for rows.Next() {
		var (
			m                Shelved
			created, updated string
			held             sql.NullString
		)
		dest := []any{&m.ID, &m.MeetingID, &m.Kind, &m.Title, &m.StoredPath, &m.ContentType,
			&m.SizeBytes, &m.Pieces, &m.State, &m.CreatedBy, &created, &updated}
		if withClass {
			dest = append(dest, &m.ClassTitle, &held)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("listing materials: %w", err)
		}

		if m.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		if m.UpdatedAt, err = parseTime(updated); err != nil {
			return nil, err
		}
		if held.Valid {
			if m.HeldAt, err = parseTime(held.String); err != nil {
				return nil, err
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
