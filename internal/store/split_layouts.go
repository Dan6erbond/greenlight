package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// Page names a page of the app that a pane can show: a dashboard or a repo
// page. Exactly one of the two is set.
type Page struct {
	// DashboardID is the dashboard; 0 for a repo page.
	DashboardID int64 `json:"dashboardId"`
	// Repo is the repo page's repo; nil for a dashboard.
	Repo *RepoKey `json:"repo"`
}

// SplitPane is one pane of a split view.
type SplitPane struct {
	Page Page `json:"page"`
	// Size is the pane's width relative to the other panes.
	Size float64 `json:"size"`
}

// SplitLayout returns the panes that main shows side by side, in order, its
// own included. A page that was never split has none. Repos that left the
// sidebar are left out until they are listed again.
func (s *Store) SplitLayout(ctx context.Context, main Page) ([]SplitPane, error) {
	out := []SplitPane{}
	err := s.readTx(ctx, func(q *db.Queries) error {
		id, err := pageID(ctx, q, main)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := q.ListSplitPanes(ctx, id)
		if err != nil {
			return fmt.Errorf("reading the split view: %w", err)
		}
		for _, r := range rows {
			if r.Listed == 0 {
				continue
			}
			out = append(out, SplitPane{Page: pageFromColumns(r.DashboardID, r.ProviderKind, r.ServerHost, r.RepoFullPath), Size: r.Size})
		}
		return nil
	})
	return out, err
}

// SaveSplitLayout replaces the panes of main's split. panes lists main
// itself too, and no page twice. The panes that SplitLayout leaves out keep
// their places.
func (s *Store) SaveSplitLayout(ctx context.Context, main Page, panes []SplitPane) error {
	seen := map[string]bool{}
	for _, p := range panes {
		seen[p.Page.key()] = true
	}
	if len(seen) != len(panes) || !seen[main.key()] {
		return &ValidationError{Problems: []string{"a split view shows its main page and every other page exactly once"}}
	}
	return s.tx(ctx, func(q *db.Queries) error {
		mainID, err := ensurePage(ctx, q, main)
		if err != nil {
			return err
		}
		stored, err := q.ListSplitPanes(ctx, mainID)
		if err != nil {
			return fmt.Errorf("reading the split view: %w", err)
		}
		all := slices.Clone(panes)
		for i, r := range stored {
			p := pageFromColumns(r.DashboardID, r.ProviderKind, r.ServerHost, r.RepoFullPath)
			if r.Listed == 0 && !seen[p.key()] {
				all = slices.Insert(all, min(i, len(all)), SplitPane{Page: p, Size: r.Size})
			}
		}
		return writeSplitPanes(ctx, q, mainID, all)
	})
}

// writeSplitPanes replaces the stored panes of a main page.
func writeSplitPanes(ctx context.Context, q *db.Queries, mainID int64, panes []SplitPane) error {
	if err := q.DeleteSplitPanes(ctx, mainID); err != nil {
		return fmt.Errorf("saving the split view: %w", err)
	}
	for i, p := range panes {
		id, err := ensurePage(ctx, q, p.Page)
		if err != nil {
			return err
		}
		if err := q.InsertSplitPane(ctx, db.InsertSplitPaneParams{MainPageID: mainID, Position: int64(i), PageID: id, Size: p.Size}); err != nil {
			return fmt.Errorf("saving the split view: %w", err)
		}
	}
	return nil
}

// savedSplit is a main page's split as an import carries it over.
type savedSplit struct {
	main  Page
	panes []SplitPane
}

// readAllSplits lists every split, for an import to restore.
func readAllSplits(ctx context.Context, q *db.Queries) ([]savedSplit, error) {
	mains, err := q.ListSplitMainPages(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the split views: %w", err)
	}
	out := make([]savedSplit, len(mains))
	for i, m := range mains {
		out[i].main = pageFromColumns(m.DashboardID, m.ProviderKind, m.ServerHost, m.RepoFullPath)
		rows, err := q.ListSplitPanes(ctx, m.ID)
		if err != nil {
			return nil, fmt.Errorf("reading the split views: %w", err)
		}
		for _, r := range rows {
			out[i].panes = append(out[i].panes, SplitPane{Page: pageFromColumns(r.DashboardID, r.ProviderKind, r.ServerHost, r.RepoFullPath), Size: r.Size})
		}
	}
	return out, nil
}

// pagesIn holds the keys of the pages a snapshot has.
func pagesIn(snap Snapshot) map[string]bool {
	exists := map[string]bool{}
	repo := func(r PinnedRepo) {
		exists[repoKeyString(r.ProviderKind, r.ServerHost, r.RepoFullPath)] = true
	}
	for _, d := range snap.Dashboards {
		exists[Page{DashboardID: d.ID}.key()] = true
		for _, r := range d.Repos {
			repo(r)
		}
	}
	for _, r := range snap.SidebarRepos {
		repo(r)
	}
	return exists
}

// restoreSplits writes back the splits whose main page exists after an
// import, with those of their panes that do.
func restoreSplits(ctx context.Context, q *db.Queries, splits []savedSplit, exists map[string]bool) error {
	for _, s := range splits {
		if !exists[s.main.key()] {
			continue
		}
		mainID, err := ensurePage(ctx, q, s.main)
		if err != nil {
			return err
		}
		panes := slices.DeleteFunc(s.panes, func(p SplitPane) bool { return !exists[p.Page.key()] })
		if err := writeSplitPanes(ctx, q, mainID, panes); err != nil {
			return err
		}
	}
	return nil
}

// key identifies the page, ignoring the case of a repo's host and path.
func (p Page) key() string {
	if p.Repo == nil {
		return fmt.Sprint(p.DashboardID)
	}
	return repoKeyString(p.Repo.ProviderKind, p.Repo.ServerHost, p.Repo.RepoFullPath)
}

// Same reports whether both name the same page.
func (p Page) Same(o Page) bool { return p.key() == o.key() }

// pageID finds a page's row; sql.ErrNoRows when it has none.
func pageID(ctx context.Context, q *db.Queries, p Page) (int64, error) {
	if p.Repo == nil {
		return q.GetDashboardPageID(ctx, number(p.DashboardID))
	}
	return q.GetRepoPageID(ctx, db.GetRepoPageIDParams{
		ProviderKind: text(p.Repo.ProviderKind), ServerHost: text(p.Repo.ServerHost), RepoFullPath: text(p.Repo.RepoFullPath),
	})
}

// ensurePage finds a page's row, or adds it.
func ensurePage(ctx context.Context, q *db.Queries, p Page) (int64, error) {
	var err error
	if p.Repo == nil {
		err = q.EnsureDashboardPage(ctx, number(p.DashboardID))
	} else {
		err = q.EnsureRepoPage(ctx, db.EnsureRepoPageParams{
			ProviderKind: text(p.Repo.ProviderKind), ServerHost: text(p.Repo.ServerHost), RepoFullPath: text(p.Repo.RepoFullPath),
		})
	}
	if err != nil {
		return 0, fmt.Errorf("saving the page: %w", err)
	}
	return pageID(ctx, q, p)
}

func pageFromColumns(dashboardID sql.NullInt64, kind, host, path sql.NullString) Page {
	if dashboardID.Valid {
		return Page{DashboardID: dashboardID.Int64}
	}
	return Page{Repo: &RepoKey{ProviderKind: kind.String, ServerHost: host.String, RepoFullPath: path.String}}
}

func text(v string) sql.NullString { return sql.NullString{String: v, Valid: true} }

func number(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }
