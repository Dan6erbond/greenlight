// Package store keeps Greenlight's settings in one SQLite database,
// greenlight.db in the app data folder: the app settings with the app-wide
// ignore globs, the providers and their servers, the dashboards and the
// per-repo settings, plus the cache (cache.go): stored HTTP responses for
// conditional requests, pull request snapshots, the last sync per repo and
// each repo's .gitattributes. The cache tables are separate from the
// settings: export and import leave them out, and ClearCache empties them
// without touching a setting.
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
// migrations and seeds the shipped ignore globs on first run. A database
// written by a newer Greenlight is refused with ErrNewerDatabase.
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
	// A database migrated by a newer Greenlight has tables or columns this
	// version does not know; writing to it could lose or break that data, so
	// it is refused before any migration runs.
	current, latest, err := p.GetVersions(ctx)
	if err != nil {
		return fmt.Errorf("reading the database version: %w", err)
	}
	if current > latest {
		return ErrNewerDatabase
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("applying the migrations: %w", err)
	}
	return nil
}

// ErrNewerDatabase is returned by Open for a database that a newer version
// of Greenlight has migrated past the migrations this version knows. Its
// text is shown to the user as it is.
var ErrNewerDatabase = errors.New("This database was created by a newer version of Greenlight.")

// seed writes the shipped ignore globs into the app settings once, on the
// first open. Later versions' new defaults reach an existing database only
// through RestoreDefaultIgnoreGlobs.
func (s *Store) seed(ctx context.Context) error {
	return s.tx(ctx, func(q *db.Queries) error {
		row, err := q.GetAppSettings(ctx)
		if err != nil {
			return err
		}
		if row.IgnoreDefaultsSeeded == 0 {
			if err := writeAppIgnoreGlobs(ctx, q, defaults.IgnoreGlobs); err != nil {
				return err
			}
			if err := q.MarkIgnoreDefaultsSeeded(ctx); err != nil {
				return err
			}
		}
		// The shipped file categories are seeded the same way, once, on the
		// first open of a version that has them.
		seeded, err := q.CategoryDefaultsSeeded(ctx)
		if err != nil || seeded != 0 {
			return err
		}
		cur, err := readAppCategories(ctx, q)
		if err != nil {
			return err
		}
		cats, _ := mergeShippedCategories(cur)
		if err := writeAppCategories(ctx, q, cats); err != nil {
			return err
		}
		return q.MarkCategoryDefaultsSeeded(ctx)
	})
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Path is the database file.
func (s *Store) Path() string { return s.path }

// tx runs fn in one write transaction and commits it when fn returns no
// error. The DSN's _txlock=immediate makes it BEGIN IMMEDIATE, so it takes
// the write lock at the start.
func (s *Store) tx(ctx context.Context, fn func(q *db.Queries) error) error {
	return s.runTx(ctx, nil, fn)
}

// readTx runs fn in one read-only transaction, so its reads see one
// consistent state. modernc.org/sqlite starts a read-only transaction with a
// plain (deferred) BEGIN whatever _txlock says, so a read never waits for the
// write lock.
func (s *Store) readTx(ctx context.Context, fn func(q *db.Queries) error) error {
	return s.runTx(ctx, &sql.TxOptions{ReadOnly: true}, fn)
}

func (s *Store) runTx(ctx context.Context, opts *sql.TxOptions, fn func(q *db.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	if err := fn(s.q.WithTx(tx)); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// ensureServer records a server, and its provider kind, unless they are
// already known. Pinned repos and repo settings reference the server row.
func ensureServer(ctx context.Context, q *db.Queries, kind, host string) error {
	if err := q.EnsureProvider(ctx, kind); err != nil {
		return fmt.Errorf("saving the provider %q: %w", kind, err)
	}
	if err := q.EnsureServer(ctx, db.EnsureServerParams{ProviderKind: kind, Host: host}); err != nil {
		return fmt.Errorf("saving the server %s: %w", host, err)
	}
	return nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
