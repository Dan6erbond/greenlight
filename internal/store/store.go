// Package store keeps Greenlight's settings in one SQLite database,
// greenlight.db in the app data folder: the app settings with the app-wide
// ignore globs, the providers, the dashboards and the per-repo settings.
//
// The schema is a set of goose migrations embedded in the binary and applied
// on open. The queries are SQL in queries/, turned into typed Go code in db/
// by sqlc (`go tool sqlc generate` from the repo root). Only Go touches the
// database; the frontend reaches it through the settings service.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/Dan6erbond/greenlight/internal/defaults"
	"github.com/Dan6erbond/greenlight/internal/store/db"
)

const (
	// FileName is the database's file name in the data folder.
	FileName = "greenlight.db"
	// DataDirEnv overrides the app data folder, for development and tests.
	DataDirEnv = "GREENLIGHT_DATA_DIR"
	// appDir is the folder inside the app data folder that holds the database.
	appDir = "greenlight"
	// busyTimeoutMillis is how long a connection waits for another one's
	// write lock before giving up with SQLITE_BUSY.
	busyTimeoutMillis = 5000
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Dir returns the folder that holds the database: <app data folder>/greenlight,
// where the app data folder is the GREENLIGHT_DATA_DIR environment variable
// when it is set and appDataHome otherwise (Wails'
// application.Path(application.PathDataHome) in the app).
func Dir(getenv func(string) string, appDataHome string) (string, error) {
	base := strings.TrimSpace(getenv(DataDirEnv))
	if base == "" {
		base = appDataHome
	}
	if base == "" {
		return "", errors.New("finding the app data folder: it is empty")
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return "", fmt.Errorf("finding the app data folder: %w", err)
	}
	return filepath.Join(abs, appDir), nil
}

// Store is the settings database. It is safe for concurrent use.
type Store struct {
	db   *sql.DB
	q    *db.Queries
	path string
}

// Open opens (and creates, if needed) greenlight.db in dir, applies the
// migrations and seeds the shipped ignore globs on first run.
func Open(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating %s: %w", dir, err)
	}
	path := filepath.Join(dir, FileName)
	// modernc.org/sqlite applies each _pragma to every new connection, so
	// every connection in the pool has foreign keys on and the busy timeout.
	// _txlock=immediate takes the write lock when a transaction begins, so
	// two transactions never deadlock upgrading from a read lock.
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)" +
		fmt.Sprintf("&_pragma=busy_timeout(%d)", busyTimeoutMillis) +
		"&_pragma=synchronous(NORMAL)&_txlock=immediate"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	s := &Store{db: sqlDB, q: db.New(sqlDB), path: path}
	if err := s.init(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) init(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return err
	}
	if err := migrate(ctx, s.db); err != nil {
		return err
	}
	return s.seed(ctx)
}

// migrate applies every pending embedded migration.
func migrate(ctx context.Context, sqlDB *sql.DB) error {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, sub)
	if err != nil {
		return fmt.Errorf("preparing the migrations: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("applying the migrations: %w", err)
	}
	return nil
}

// seed writes the shipped ignore globs into the app settings once, on the
// first open. Later versions' new defaults reach an existing database only
// through RestoreDefaultIgnoreGlobs.
func (s *Store) seed(ctx context.Context) error {
	return s.tx(ctx, func(q *db.Queries) error {
		row, err := q.GetAppSettings(ctx)
		if err != nil {
			return err
		}
		if row.IgnoreDefaultsSeeded != 0 {
			return nil
		}
		if err := writeAppIgnoreGlobs(ctx, q, defaults.IgnoreGlobs); err != nil {
			return err
		}
		return q.MarkIgnoreDefaultsSeeded(ctx)
	})
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Path is the database file.
func (s *Store) Path() string { return s.path }

// tx runs fn in one transaction and commits it when fn returns no error.
func (s *Store) tx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(s.q.WithTx(tx)); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
