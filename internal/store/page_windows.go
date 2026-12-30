package store

import (
	"context"
	"fmt"

	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// PageWindow is a window opened beside the main one.
type PageWindow struct {
	ID int64
	// Page is the page the window shows, or showed last.
	Page Page
}

// PageWindows lists the windows open beside the main one, oldest first.
func (s *Store) PageWindows(ctx context.Context) ([]PageWindow, error) {
	var out []PageWindow
	err := s.readTx(ctx, func(q *db.Queries) error {
		rows, err := q.ListPageWindows(ctx)
		if err != nil {
			return fmt.Errorf("reading the open windows: %w", err)
		}
		for _, r := range rows {
			out = append(out, PageWindow{ID: r.ID, Page: pageFromColumns(r.DashboardID, r.ProviderKind, r.ServerHost, r.RepoFullPath)})
		}
		return nil
	})
	return out, err
}

// AddPageWindow records a new window that shows page and returns its id.
func (s *Store) AddPageWindow(ctx context.Context, page Page) (id int64, err error) {
	err = s.tx(ctx, func(q *db.Queries) error {
		pageID, err := ensurePage(ctx, q, page)
		if err != nil {
			return err
		}
		id, err = q.InsertPageWindow(ctx, pageID)
		return err
	})
	return id, err
}

// SetPageWindow records the page an open window shows now. The window may
// have lost its row with the page it showed before.
func (s *Store) SetPageWindow(ctx context.Context, w PageWindow) error {
	return s.tx(ctx, func(q *db.Queries) error {
		pageID, err := ensurePage(ctx, q, w.Page)
		if err != nil {
			return err
		}
		return q.UpsertPageWindow(ctx, db.UpsertPageWindowParams{ID: w.ID, PageID: pageID})
	})
}

// RemovePageWindow forgets a closed window.
func (s *Store) RemovePageWindow(ctx context.Context, id int64) error {
	return s.tx(ctx, func(q *db.Queries) error { return q.DeletePageWindow(ctx, id) })
}
