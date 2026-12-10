package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/Dan6erbond/greenlight/internal/defaults"
	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// AppSettings returns the app settings with the app-wide ignore globs.
func (s *Store) AppSettings(ctx context.Context) (AppSettings, error) {
	var out AppSettings
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readAppSettings(ctx, q)
		return err
	})
	return out, err
}

func readAppSettings(ctx context.Context, q *db.Queries) (AppSettings, error) {
	row, err := q.GetAppSettings(ctx)
	if err != nil {
		return AppSettings{}, fmt.Errorf("reading the app settings: %w", err)
	}
	globs, err := q.ListAppIgnoreGlobs(ctx)
	if err != nil {
		return AppSettings{}, fmt.Errorf("reading the app-wide ignore globs: %w", err)
	}
	cats, err := readAppCategories(ctx, q)
	if err != nil {
		return AppSettings{}, err
	}
	return AppSettings{
		Categories:              cats,
		ReadingPaceLinesPerHour: int(row.ReadingPaceLinesPerHour),
		RefreshIntervalMinutes:  int(row.RefreshIntervalMinutes),
		Theme:                   Theme(row.Theme),
		IgnoreGlobs:             globs,
	}, nil
}

// SaveAppSettings validates and stores the app settings, replacing the
// app-wide ignore globs, and returns them as stored.
func (s *Store) SaveAppSettings(ctx context.Context, in AppSettings) (AppSettings, error) {
	in, err := normalizeAppSettings(in)
	if err != nil {
		return AppSettings{}, err
	}
	var out AppSettings
	err = s.tx(ctx, func(q *db.Queries) error {
		if err := writeAppSettings(ctx, q, in); err != nil {
			return err
		}
		out, err = readAppSettings(ctx, q)
		return err
	})
	return out, err
}

func writeAppSettings(ctx context.Context, q *db.Queries, in AppSettings) error {
	if err := q.UpdateAppSettings(ctx, db.UpdateAppSettingsParams{
		ReadingPaceLinesPerHour: int64(in.ReadingPaceLinesPerHour),
		RefreshIntervalMinutes:  int64(in.RefreshIntervalMinutes),
		Theme:                   string(in.Theme),
	}); err != nil {
		return fmt.Errorf("saving the app settings: %w", err)
	}
	if err := writeAppCategories(ctx, q, in.Categories); err != nil {
		return err
	}
	return writeAppIgnoreGlobs(ctx, q, in.IgnoreGlobs)
}

func writeAppIgnoreGlobs(ctx context.Context, q *db.Queries, globs []string) error {
	if err := q.DeleteAppIgnoreGlobs(ctx); err != nil {
		return fmt.Errorf("saving the app-wide ignore globs: %w", err)
	}
	for i, g := range globs {
		if err := q.InsertAppIgnoreGlob(ctx, db.InsertAppIgnoreGlobParams{Position: int64(i), Glob: g}); err != nil {
			return fmt.Errorf("saving the app-wide ignore glob %q: %w", g, err)
		}
	}
	return nil
}

// RestoreDefaultIgnoreGlobs appends every shipped default ignore glob missing
// from the app-wide globs, and every shipped file category (or shipped glob
// of a category) missing from the app-wide categories, keeping the user's
// order, additions, colours and switches. It returns the settings as stored
// and how many globs and categories were added.
func (s *Store) RestoreDefaultIgnoreGlobs(ctx context.Context) (AppSettings, int, error) {
	var (
		out   AppSettings
		added int
	)
	err := s.tx(ctx, func(q *db.Queries) error {
		cur, err := readAppSettings(ctx, q)
		if err != nil {
			return err
		}
		globs := slices.Clone(cur.IgnoreGlobs)
		have := make(map[string]bool, len(globs))
		for _, g := range globs {
			have[g] = true
		}
		for _, g := range defaults.IgnoreGlobs {
			if !have[g] {
				have[g] = true
				globs = append(globs, g)
				added++
			}
		}
		if added > 0 {
			if err := writeAppIgnoreGlobs(ctx, q, globs); err != nil {
				return err
			}
		}
		cats, addedCats := mergeShippedCategories(cur.Categories)
		if addedCats > 0 {
			if err := writeAppCategories(ctx, q, cats); err != nil {
				return err
			}
			added += addedCats
		}
		out, err = readAppSettings(ctx, q)
		return err
	})
	if err != nil {
		return AppSettings{}, 0, err
	}
	return out, added, nil
}

// Providers lists the provider kinds with a stored row, by kind.
func (s *Store) Providers(ctx context.Context) ([]Provider, error) {
	var out []Provider
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readProviders(ctx, q)
		return err
	})
	return out, err
}

// Servers lists the known servers, by provider kind and host.
func (s *Store) Servers(ctx context.Context) ([]Server, error) {
	var out []Server
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readServers(ctx, q)
		return err
	})
	return out, err
}

func readServers(ctx context.Context, q *db.Queries) ([]Server, error) {
	rows, err := q.ListServers(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the servers: %w", err)
	}
	out := make([]Server, len(rows))
	for i, r := range rows {
		out[i] = Server{ProviderKind: r.ProviderKind, Host: r.Host}
	}
	return out, nil
}

func readProviders(ctx context.Context, q *db.Queries) ([]Provider, error) {
	rows, err := q.ListProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the providers: %w", err)
	}
	out := make([]Provider, len(rows))
	for i, r := range rows {
		out[i] = Provider{Kind: r.Kind, Enabled: r.Enabled != 0}
	}
	return out, nil
}

// ProviderEnabled reports whether a provider kind is enabled. A kind without
// a stored row is enabled, because providers are on by default.
func (s *Store) ProviderEnabled(ctx context.Context, kind string) (bool, error) {
	kind = normalizeKind(kind)
	if kind == "" {
		return false, &ValidationError{Problems: []string{"a provider kind is needed"}}
	}
	enabled := true
	err := s.readTx(ctx, func(q *db.Queries) error {
		row, err := q.GetProvider(ctx, kind)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading the provider %q: %w", kind, err)
		}
		enabled = row.Enabled != 0
		return nil
	})
	return enabled, err
}

// SetProviderEnabled switches a provider kind on or off, creating its row if
// needed, and returns it as stored.
func (s *Store) SetProviderEnabled(ctx context.Context, kind string, enabled bool) (Provider, error) {
	kind = normalizeKind(kind)
	if kind == "" {
		return Provider{}, &ValidationError{Problems: []string{"a provider kind is needed"}}
	}
	if err := s.q.UpsertProvider(ctx, db.UpsertProviderParams{Kind: kind, Enabled: boolInt(enabled)}); err != nil {
		return Provider{}, fmt.Errorf("saving the provider %q: %w", kind, err)
	}
	return Provider{Kind: kind, Enabled: enabled}, nil
}

// RepoSettings returns the settings of one repo. A repo without stored
// settings gets the defaults: no ignore globs and automatic approvals.
func (s *Store) RepoSettings(ctx context.Context, key RepoKey) (RepoSettings, error) {
	var p problems
	key = normalizeRepoKey(&p, key)
	if err := p.err(); err != nil {
		return RepoSettings{}, err
	}
	var out RepoSettings
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readRepoSettings(ctx, q, key)
		return err
	})
	return out, err
}

func readRepoSettings(ctx context.Context, q *db.Queries, key RepoKey) (RepoSettings, error) {
	row, err := q.GetRepoSettings(ctx, db.GetRepoSettingsParams{
		ProviderKind: key.ProviderKind, ServerHost: key.ServerHost, RepoFullPath: key.RepoFullPath,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return RepoSettings{RepoKey: key, IgnoreGlobs: []string{}, Categories: []Category{}}, nil
	}
	if err != nil {
		return RepoSettings{}, fmt.Errorf("reading the settings of %s: %w", key.RepoFullPath, err)
	}
	globs, err := q.ListRepoIgnoreGlobs(ctx, row.ID)
	if err != nil {
		return RepoSettings{}, fmt.Errorf("reading the ignore globs of %s: %w", key.RepoFullPath, err)
	}
	catRows, err := q.ListRepoCategories(ctx, row.ID)
	if err != nil {
		return RepoSettings{}, fmt.Errorf("reading the file categories of %s: %w", key.RepoFullPath, err)
	}
	cats, err := repoCategories(catRows)
	if err != nil {
		return RepoSettings{}, err
	}
	return repoSettingsFromRow(row, globs, cats[row.ID]), nil
}

func repoSettingsFromRow(row db.RepoSetting, globs []string, cats []Category) RepoSettings {
	if cats == nil {
		cats = []Category{}
	}
	out := RepoSettings{
		RepoKey:     RepoKey{ProviderKind: row.ProviderKind, ServerHost: row.ServerHost, RepoFullPath: row.RepoFullPath},
		IgnoreGlobs: globs,
		Categories:  cats,
	}
	if row.RequiredApprovals.Valid {
		n := int(row.RequiredApprovals.Int64)
		out.RequiredApprovals = &n
	}
	return out
}

// ListRepoSettings returns every repo with stored settings.
func (s *Store) ListRepoSettings(ctx context.Context) ([]RepoSettings, error) {
	var out []RepoSettings
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readAllRepoSettings(ctx, q)
		return err
	})
	return out, err
}

func readAllRepoSettings(ctx context.Context, q *db.Queries) ([]RepoSettings, error) {
	rows, err := q.ListRepoSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the repo settings: %w", err)
	}
	globRows, err := q.ListAllRepoIgnoreGlobs(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the repo ignore globs: %w", err)
	}
	catRows, err := q.ListAllRepoCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the repo file categories: %w", err)
	}
	cats, err := repoCategories(catRows)
	if err != nil {
		return nil, err
	}
	globs := map[int64][]string{}
	for _, g := range globRows {
		globs[g.RepoSettingsID] = append(globs[g.RepoSettingsID], g.Glob)
	}
	out := make([]RepoSettings, len(rows))
	for i, r := range rows {
		gs := globs[r.ID]
		if gs == nil {
			gs = []string{}
		}
		out[i] = repoSettingsFromRow(r, gs, cats[r.ID])
	}
	return out, nil
}

// SaveRepoSettings validates and stores one repo's settings and returns them
// as stored. Settings equal to the defaults remove the repo's row.
func (s *Store) SaveRepoSettings(ctx context.Context, in RepoSettings) (RepoSettings, error) {
	in, err := normalizeRepoSettings(in)
	if err != nil {
		return RepoSettings{}, err
	}
	var out RepoSettings
	err = s.tx(ctx, func(q *db.Queries) error {
		if err := writeRepoSettings(ctx, q, in); err != nil {
			return err
		}
		out, err = readRepoSettings(ctx, q, in.RepoKey)
		return err
	})
	return out, err
}

func writeRepoSettings(ctx context.Context, q *db.Queries, in RepoSettings) error {
	if in.isDefault() {
		row, err := q.GetRepoSettings(ctx, db.GetRepoSettingsParams{
			ProviderKind: in.ProviderKind, ServerHost: in.ServerHost, RepoFullPath: in.RepoFullPath,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading the settings of %s: %w", in.RepoFullPath, err)
		}
		return q.DeleteRepoSettings(ctx, row.ID)
	}
	if err := ensureServer(ctx, q, in.ProviderKind, in.ServerHost); err != nil {
		return err
	}
	approvals := sql.NullInt64{}
	if in.RequiredApprovals != nil {
		approvals = sql.NullInt64{Int64: int64(*in.RequiredApprovals), Valid: true}
	}
	id, err := q.UpsertRepoSettings(ctx, db.UpsertRepoSettingsParams{
		ProviderKind: in.ProviderKind, ServerHost: in.ServerHost, RepoFullPath: in.RepoFullPath,
		RequiredApprovals: approvals,
	})
	if err != nil {
		return fmt.Errorf("saving the settings of %s: %w", in.RepoFullPath, err)
	}
	if err := q.DeleteRepoIgnoreGlobs(ctx, id); err != nil {
		return fmt.Errorf("saving the ignore globs of %s: %w", in.RepoFullPath, err)
	}
	for i, g := range in.IgnoreGlobs {
		if err := q.InsertRepoIgnoreGlob(ctx, db.InsertRepoIgnoreGlobParams{RepoSettingsID: id, Position: int64(i), Glob: g}); err != nil {
			return fmt.Errorf("saving the ignore glob %q of %s: %w", g, in.RepoFullPath, err)
		}
	}
	return writeRepoCategories(ctx, q, id, in.Categories)
}
