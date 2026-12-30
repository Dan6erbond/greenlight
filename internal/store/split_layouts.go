package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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
// own included. A page that was never split has none.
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
			out = append(out, SplitPane{Page: pageFromColumns(r.DashboardID, r.ProviderKind, r.ServerHost, r.RepoFullPath), Size: r.Size})
		}
		return nil
	})
	return out, err
}

// SaveSplitLayout replaces the panes of main's split. panes lists main
// itself too, and no page twice.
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
	})
}

// key identifies the page, ignoring the case of a repo's host and path.
func (p Page) key() string {
	if p.Repo == nil {
		return fmt.Sprint(p.DashboardID)
	}
	return repoKeyString(p.Repo.ProviderKind, p.Repo.ServerHost, p.Repo.RepoFullPath)
}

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

// dropUnlistedRepoPages takes the repos that neither a dashboard pins nor
// the sidebar lists directly out of every split layout.
func dropUnlistedRepoPages(ctx context.Context, q *db.Queries) error {
	if err := q.DeleteUnlistedRepoPages(ctx); err != nil {
		return fmt.Errorf("removing the repos that left the sidebar from the split views: %w", err)
	}
	return nil
}
