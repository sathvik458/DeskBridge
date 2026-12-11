package database

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const createMigrationsTable = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    applied_at TEXT NOT NULL
) STRICT;`

// Rebuilding a table others point at needs foreign keys off, or the drop cascades
// into every child row. Such a file says so on its first line.
const keysOffMarker = "-- deskbridge: foreign-keys-off"

type migration struct {
	version int
	name    string
	script  string
	keysOff bool
}

// Migrate applies every migration that has not run yet, oldest first.
func Migrate(ctx context.Context, db *sql.DB, log *slog.Logger) error {
	if _, err := db.ExecContext(ctx, createMigrationsTable); err != nil {
		return fmt.Errorf("creating schema_migrations: %w", err)
	}

	migrations, err := loadMigrations()
	if err != nil {
		return err
	}

	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}

		if err := apply(ctx, db, m); err != nil {
			return err
		}

		log.Info("migration applied", "version", m.version, "name", m.name)
	}

	return nil
}

// One pinned connection: foreign_keys is per connection and can't change inside a
// transaction. The change and its version row commit together.
func apply(ctx context.Context, db *sql.DB, m migration) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migration %d: taking a connection: %w", m.version, err)
	}
	defer conn.Close()

	if m.keysOff {
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
			return fmt.Errorf("migration %d: turning foreign keys off: %w", m.version, err)
		}
		defer func() {
			if _, back := conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON"); back != nil && err == nil {
				err = fmt.Errorf("migration %d: turning foreign keys back on: %w", m.version, back)
			}
		}()
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migration %d: starting transaction: %w", m.version, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, m.script); err != nil {
		return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
	}

	// With keys off nothing stopped a broken reference, so check before committing.
	if m.keysOff {
		if err := keysStillHold(ctx, tx); err != nil {
			return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
		}
	}

	appliedAt := time.Now().UTC().Format(time.RFC3339)

	_, err = tx.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)",
		m.version, m.name, appliedAt,
	)
	if err != nil {
		return fmt.Errorf("migration %d: recording version: %w", m.version, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migration %d: committing: %w", m.version, err)
	}

	return nil
}

func keysStillHold(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("checking foreign keys: %w", err)
	}
	defer rows.Close()

	broken := 0
	for rows.Next() {
		broken++
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("checking foreign keys: %w", err)
	}
	if broken > 0 {
		return fmt.Errorf("%d rows point at something that is no longer there", broken)
	}

	return nil
}

func appliedVersions(ctx context.Context, db *sql.DB) (map[int]bool, error) {
	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("reading applied migrations: %w", err)
	}
	defer rows.Close()

	applied := make(map[int]bool)

	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("scanning applied migration: %w", err)
		}
		applied[version] = true
	}

	return applied, rows.Err()
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return nil, fmt.Errorf("reading migrations directory: %w", err)
	}

	var migrations []migration
	seen := make(map[int]string)

	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}

		version, name, err := parseMigrationName(entry.Name())
		if err != nil {
			return nil, err
		}

		if clash, ok := seen[version]; ok {
			return nil, fmt.Errorf("two migrations share version %d: %s and %s", version, clash, entry.Name())
		}
		seen[version] = entry.Name()

		script, err := migrationFiles.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", entry.Name(), err)
		}

		text := string(script)
		migrations = append(migrations, migration{
			version: version,
			name:    name,
			script:  text,
			keysOff: strings.HasPrefix(text, keysOffMarker),
		})
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].version < migrations[j].version
	})

	return migrations, nil
}

func parseMigrationName(filename string) (int, string, error) {
	base := strings.TrimSuffix(filename, ".sql")

	prefix, name, found := strings.Cut(base, "_")
	if !found || name == "" {
		return 0, "", fmt.Errorf("migration %q must be named NNNN_description.sql", filename)
	}

	version, err := strconv.Atoi(prefix)
	if err != nil {
		return 0, "", fmt.Errorf("migration %q has a non-numeric version: %w", filename, err)
	}

	if version < 1 {
		return 0, "", fmt.Errorf("migration %q must have a version of 1 or more", filename)
	}

	return version, name, nil
}
