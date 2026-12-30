package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// Dashboards lists every dashboard in sidebar order, with its pinned repos
// and excluded authors.
func (s *Store) Dashboards(ctx context.Context) ([]Dashboard, error) {
	var out []Dashboard
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readDashboards(ctx, q)
		return err
	})
	return out, err
}

func readDashboards(ctx context.Context, q *db.Queries) ([]Dashboard, error) {
	rows, err := q.ListDashboards(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the dashboards: %w", err)
	}
	repoRows, err := q.ListAllDashboardRepos(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the pinned repos: %w", err)
	}
	authorRows, err := q.ListAllExcludedAuthors(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the excluded authors: %w", err)
	}
	repos := map[int64][]PinnedRepo{}
	for _, r := range repoRows {
		repos[r.DashboardID] = append(repos[r.DashboardID], pinnedRepoFromRow(r))
	}
	authors := map[int64][]string{}
	for _, a := range authorRows {
		authors[a.DashboardID] = append(authors[a.DashboardID], a.Login)
	}
	catRows, err := q.ListAllDashboardCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the dashboards' file categories: %w", err)
	}
	cats, err := dashboardCategories(catRows)
	if err != nil {
		return nil, err
	}
	out := make([]Dashboard, len(rows))
	for i, r := range rows {
		out[i] = dashboardFromRow(r, repos[r.ID], authors[r.ID], cats[r.ID])
	}
	return out, nil
}

// Dashboard returns one dashboard, or ErrNotFound.
func (s *Store) Dashboard(ctx context.Context, id int64) (Dashboard, error) {
	var out Dashboard
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readDashboard(ctx, q, id)
		return err
	})
	return out, err
}

func readDashboard(ctx context.Context, q *db.Queries, id int64) (Dashboard, error) {
	row, err := q.GetDashboard(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Dashboard{}, fmt.Errorf("dashboard %d: %w", id, ErrNotFound)
	}
	if err != nil {
		return Dashboard{}, fmt.Errorf("reading dashboard %d: %w", id, err)
	}
	repoRows, err := q.ListDashboardRepos(ctx, id)
	if err != nil {
		return Dashboard{}, fmt.Errorf("reading the pinned repos of dashboard %d: %w", id, err)
	}
	authors, err := q.ListExcludedAuthors(ctx, id)
	if err != nil {
		return Dashboard{}, fmt.Errorf("reading the excluded authors of dashboard %d: %w", id, err)
	}
	catRows, err := q.ListDashboardCategories(ctx, id)
	if err != nil {
		return Dashboard{}, fmt.Errorf("reading the file categories of dashboard %d: %w", id, err)
	}
	cats, err := dashboardCategories(catRows)
	if err != nil {
		return Dashboard{}, err
	}
	repos := make([]PinnedRepo, len(repoRows))
	for i, r := range repoRows {
		repos[i] = pinnedRepoFromRow(r)
	}
	return dashboardFromRow(row, repos, authors, cats[id]), nil
}

func pinnedRepoFromRow(r db.DashboardRepo) PinnedRepo {
	return PinnedRepo{
		ProviderKind: r.ProviderKind, ServerHost: r.ServerHost,
		AccountLogin: r.AccountLogin, RepoFullPath: r.RepoFullPath,
	}
}

func dashboardFromRow(r db.Dashboard, repos []PinnedRepo, authors []string, cats []Category) Dashboard {
	if cats == nil {
		cats = []Category{}
	}
	if repos == nil {
		repos = []PinnedRepo{}
	}
	if authors == nil {
		authors = []string{}
	}
	return Dashboard{
		ID:              r.ID,
		Name:            r.Name,
		Mode:            domain.DashboardMode(r.Mode),
		DefaultFilter:   domain.Filter(r.DefaultFilter),
		DefaultSort:     domain.Sort(r.DefaultSort),
		ShowDrafts:      r.ShowDrafts != 0,
		Position:        int(r.Position),
		Repos:           repos,
		ExcludedAuthors: authors,
		Categories:      cats,
		OtherMode:       modeViewFromRow(r.OtherFilter, r.OtherSort, r.OtherShowDrafts),
	}
}

func modeViewFromRow(filter, sort string, showDrafts int64) ModeView {
	return ModeView{Filter: domain.Filter(filter), Sort: domain.Sort(sort), ShowDrafts: showDrafts != 0}
}

// CreateDashboard validates the input, adds the dashboard at the end of the
// sidebar and returns it as stored.
func (s *Store) CreateDashboard(ctx context.Context, in DashboardInput) (Dashboard, error) {
	in, err := normalizeDashboard(in)
	if err != nil {
		return Dashboard{}, err
	}
	var out Dashboard
	err = s.tx(ctx, func(q *db.Queries) error {
		pos, err := q.NextDashboardPosition(ctx)
		if err != nil {
			return fmt.Errorf("finding the next dashboard position: %w", err)
		}
		id, err := q.InsertDashboard(ctx, db.InsertDashboardParams{
			Name: in.Name, Mode: string(in.Mode), DefaultFilter: string(in.DefaultFilter),
			DefaultSort: string(in.DefaultSort), ShowDrafts: boolInt(*in.ShowDrafts), Position: pos,
			OtherFilter: string(in.OtherMode.Filter), OtherSort: string(in.OtherMode.Sort), OtherShowDrafts: boolInt(in.OtherMode.ShowDrafts),
		})
		if err != nil {
			return fmt.Errorf("saving the dashboard %q: %w", in.Name, err)
		}
		if err := writeDashboardChildren(ctx, q, id, in); err != nil {
			return err
		}
		out, err = readDashboard(ctx, q, id)
		return err
	})
	return out, err
}

// UpdateDashboard validates the input, replaces the dashboard's fields,
// pinned repos and excluded authors, and returns it as stored. Its position
// stays as it is.
func (s *Store) UpdateDashboard(ctx context.Context, id int64, in DashboardInput) (Dashboard, error) {
	in, err := normalizeDashboard(in)
	if err != nil {
		return Dashboard{}, err
	}
	var out Dashboard
	err = s.tx(ctx, func(q *db.Queries) error {
		n, err := q.UpdateDashboard(ctx, db.UpdateDashboardParams{
			Name: in.Name, Mode: string(in.Mode), DefaultFilter: string(in.DefaultFilter),
			DefaultSort: string(in.DefaultSort), ShowDrafts: boolInt(*in.ShowDrafts), ID: id,
			OtherFilter: string(in.OtherMode.Filter), OtherSort: string(in.OtherMode.Sort), OtherShowDrafts: boolInt(in.OtherMode.ShowDrafts),
		})
		if err != nil {
			return fmt.Errorf("saving dashboard %d: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("dashboard %d: %w", id, ErrNotFound)
		}
		if err := q.DeleteDashboardRepos(ctx, id); err != nil {
			return fmt.Errorf("saving the pinned repos of dashboard %d: %w", id, err)
		}
		if err := q.DeleteExcludedAuthors(ctx, id); err != nil {
			return fmt.Errorf("saving the excluded authors of dashboard %d: %w", id, err)
		}
		if err := writeDashboardChildren(ctx, q, id, in); err != nil {
			return err
		}
		if err := dropUnlistedRepoPages(ctx, q); err != nil {
			return err
		}
		out, err = readDashboard(ctx, q, id)
		return err
	})
	return out, err
}

// SaveDashboardView stores the filter, sort and drafts setting a dashboard
// opens with, leaving its name, mode, pinned repos and excluded authors
// alone, and returns the dashboard as stored. An empty filter or sort, or a
// nil ShowDrafts, keeps the stored value. The values are validated as in
// UpdateDashboard, so a sort must fit the dashboard's mode.
func (s *Store) SaveDashboardView(ctx context.Context, id int64, v DashboardView) (Dashboard, error) {
	var out Dashboard
	err := s.tx(ctx, func(q *db.Queries) error {
		d, err := readDashboard(ctx, q, id)
		if err != nil {
			return err
		}
		in := DashboardInput{
			Name: d.Name, Mode: d.Mode, DefaultFilter: cmp.Or(v.DefaultFilter, d.DefaultFilter),
			DefaultSort: cmp.Or(v.DefaultSort, d.DefaultSort), ShowDrafts: cmp.Or(v.ShowDrafts, &d.ShowDrafts),
			Repos: d.Repos, ExcludedAuthors: d.ExcludedAuthors, Categories: d.Categories, OtherMode: d.OtherMode,
		}
		if in, err = normalizeDashboard(in); err != nil {
			return err
		}
		if _, err := q.UpdateDashboard(ctx, db.UpdateDashboardParams{
			Name: in.Name, Mode: string(in.Mode), DefaultFilter: string(in.DefaultFilter),
			DefaultSort: string(in.DefaultSort), ShowDrafts: boolInt(*in.ShowDrafts), ID: id,
			OtherFilter: string(in.OtherMode.Filter), OtherSort: string(in.OtherMode.Sort), OtherShowDrafts: boolInt(in.OtherMode.ShowDrafts),
		}); err != nil {
			return fmt.Errorf("saving dashboard %d: %w", id, err)
		}
		out, err = readDashboard(ctx, q, id)
		return err
	})
	return out, err
}

// writeDashboardChildren inserts a dashboard's pinned repos and excluded
// authors; the caller has removed the old ones.
func writeDashboardChildren(ctx context.Context, q *db.Queries, id int64, in DashboardInput) error {
	for i, r := range in.Repos {
		if err := ensureServer(ctx, q, r.ProviderKind, r.ServerHost); err != nil {
			return err
		}
		if err := q.InsertDashboardRepo(ctx, db.InsertDashboardRepoParams{
			DashboardID: id, Position: int64(i), ProviderKind: r.ProviderKind,
			ServerHost: r.ServerHost, AccountLogin: r.AccountLogin, RepoFullPath: r.RepoFullPath,
		}); err != nil {
			return fmt.Errorf("pinning %s to the dashboard %q: %w", r.RepoFullPath, in.Name, err)
		}
	}
	for i, a := range in.ExcludedAuthors {
		if err := q.InsertExcludedAuthor(ctx, db.InsertExcludedAuthorParams{DashboardID: id, Position: int64(i), Login: a}); err != nil {
			return fmt.Errorf("excluding %q on the dashboard %q: %w", a, in.Name, err)
		}
	}
	return writeDashboardCategories(ctx, q, id, in.Categories)
}

// DeleteDashboard removes a dashboard with its pinned repos, excluded
// authors and split view, takes it (and the repos only it listed) out of the
// other split views, and closes the gap in the sidebar order.
func (s *Store) DeleteDashboard(ctx context.Context, id int64) error {
	return s.tx(ctx, func(q *db.Queries) error {
		n, err := q.DeleteDashboard(ctx, id)
		if err != nil {
			return fmt.Errorf("deleting dashboard %d: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("dashboard %d: %w", id, ErrNotFound)
		}
		if err := dropUnlistedRepoPages(ctx, q); err != nil {
			return err
		}
		ids, err := q.ListDashboardIDs(ctx)
		if err != nil {
			return fmt.Errorf("reading the dashboard order: %w", err)
		}
		return writePositions(ctx, q, ids)
	})
}

// ReorderDashboards sets the sidebar order. ids must list every dashboard
// exactly once, in the new order. It returns the dashboards in that order.
func (s *Store) ReorderDashboards(ctx context.Context, ids []int64) ([]Dashboard, error) {
	var out []Dashboard
	err := s.tx(ctx, func(q *db.Queries) error {
		cur, err := q.ListDashboardIDs(ctx)
		if err != nil {
			return fmt.Errorf("reading the dashboard order: %w", err)
		}
		want := slices.Sorted(slices.Values(cur))
		got := slices.Sorted(slices.Values(ids))
		if !slices.Equal(want, got) {
			return &ValidationError{Problems: []string{
				fmt.Sprintf("the new order must list every dashboard exactly once (have %v, got %v)", cur, ids),
			}}
		}
		if err := writePositions(ctx, q, ids); err != nil {
			return err
		}
		out, err = readDashboards(ctx, q)
		return err
	})
	return out, err
}

func writePositions(ctx context.Context, q *db.Queries, ids []int64) error {
	for i, id := range ids {
		if _, err := q.SetDashboardPosition(ctx, db.SetDashboardPositionParams{Position: int64(i), ID: id}); err != nil {
			return fmt.Errorf("saving the position of dashboard %d: %w", id, err)
		}
	}
	return nil
}
