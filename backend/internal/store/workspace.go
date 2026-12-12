package store

import (
	"context"
	"fmt"
)

// ModuleSwitches is only what someone has changed; the module package supplies
// the defaults for the rest.
func (s *Store) ModuleSwitches(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT key, enabled FROM modules")
	if err != nil {
		return nil, fmt.Errorf("reading modules: %w", err)
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var (
			key string
			on  bool
		)
		if err := rows.Scan(&key, &on); err != nil {
			return nil, fmt.Errorf("reading modules: %w", err)
		}
		out[key] = on
	}
	return out, rows.Err()
}

func (s *Store) SetModule(ctx context.Context, key string, on bool) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO modules (key, enabled, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at`,
		key, on, formatTime(s.now()))
	if err != nil {
		return fmt.Errorf("switching module %s: %w", key, err)
	}
	return nil
}

func (s *Store) Settings(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT key, value FROM settings")
	if err != nil {
		return nil, fmt.Errorf("reading settings: %w", err)
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("reading settings: %w", err)
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (s *Store) SaveSettings(ctx context.Context, values map[string]string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saving settings: %w", err)
	}
	defer tx.Rollback()

	now := formatTime(s.now())
	for k, v := range values {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, k, v, now)
		if err != nil {
			return fmt.Errorf("saving setting %s: %w", k, err)
		}
	}
	return tx.Commit()
}
