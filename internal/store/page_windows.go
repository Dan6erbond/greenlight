package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// WindowBounds is a window's place on the screens, in display-independent
// pixels; zero when it is not known yet.
type WindowBounds struct {
	X, Y, Width, Height int
}

// PageWindow is a window opened beside the main one.
type PageWindow struct {
	// ID identifies the stored window; 0 for one that is not stored yet.
	ID int64
	// Page is the page the window shows, or showed last.
	Page Page
	// Bounds is where the window is when it is not maximised.
	Bounds    WindowBounds
	Maximised bool
}

// RestorePageWindows lists the windows to open again at start, oldest first.
// It forgets those of repos that have left the sidebar, so they don't turn
// up again when the repo is added much later.
func (s *Store) RestorePageWindows(ctx context.Context) ([]PageWindow, error) {
	var out []PageWindow
	err := s.tx(ctx, func(q *db.Queries) (err error) {
		if err := q.DeleteUnlistedPageWindows(ctx); err != nil {
			return fmt.Errorf("forgetting the windows of removed repos: %w", err)
		}
		out, err = listPageWindows(ctx, q)
		return err
	})
	return out, err
}

func listPageWindows(ctx context.Context, q *db.Queries) ([]PageWindow, error) {
	rows, err := q.ListPageWindows(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the open windows: %w", err)
	}
	var out []PageWindow
	for _, r := range rows {
		out = append(out, PageWindow{
			ID:        r.ID,
			Page:      pageFromColumns(r.DashboardID, r.ProviderKind, r.ServerHost, r.RepoFullPath),
			Bounds:    WindowBounds{X: int(r.X), Y: int(r.Y), Width: int(r.Width), Height: int(r.Height)},
			Maximised: r.Maximised != 0,
		})
	}
	return out, nil
}

// SavePageWindow records an open window and returns its id. A window that
// lost its row with the page it showed gets it back.
func (s *Store) SavePageWindow(ctx context.Context, w PageWindow) (id int64, err error) {
	err = s.tx(ctx, func(q *db.Queries) error {
		id, err = writePageWindow(ctx, q, w)
		return err
	})
	return id, err
}

func writePageWindow(ctx context.Context, q *db.Queries, w PageWindow) (int64, error) {
	pageID, err := ensurePage(ctx, q, w.Page)
	if err != nil {
		return 0, err
	}
	id, err := q.SavePageWindow(ctx, db.SavePageWindowParams{
		ID: sql.NullInt64{Int64: w.ID, Valid: w.ID != 0}, PageID: pageID,
		X: int64(w.Bounds.X), Y: int64(w.Bounds.Y), Width: int64(w.Bounds.Width), Height: int64(w.Bounds.Height),
		Maximised: boolInt(w.Maximised),
	})
	if err != nil {
		return 0, fmt.Errorf("saving the open window: %w", err)
	}
	return id, nil
}

// RemovePageWindow forgets a closed window.
func (s *Store) RemovePageWindow(ctx context.Context, id int64) error {
	return s.tx(ctx, func(q *db.Queries) error { return q.DeletePageWindow(ctx, id) })
}
