package main

import (
	"context"
	"net/url"
	"strconv"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/Dan6erbond/greenlight/internal/store"
)

// The windows opened beside the main one ("Open in new window"). Each is a
// whole Greenlight window that starts on its page and can go anywhere from
// there. With several windows open:
//
//   - Closing an extra window closes just that window, and it stays closed at
//     the next start. Closing the main window hides it to the tray as ever
//     and leaves the extra ones open.
//   - Quit ends the app with every window. The extra ones that were open come
//     back at the next start; a start at login keeps them away until the main
//     window is shown.
//   - The tray icon, and starting Greenlight again, bring back the main
//     window.
//   - The badge sits on the main window's taskbar button and is counted by
//     that window.
//   - Every window has the same title bar, whose buttons act on their own
//     window, and is named after its page in the taskbar.

// pageWindowName is the Wails name of an extra window, "page-" and its id.
// The frontend reads the id from it.
func pageWindowName(id int64) string { return "page-" + strconv.FormatInt(id, 10) }

// pageURL is where the frontend shows a page: its router's hash route.
func pageURL(p store.Page) string {
	if p.Repo == nil {
		return "/#/dashboards/" + strconv.FormatInt(p.DashboardID, 10)
	}
	return "/#/repos/" + url.PathEscape(p.Repo.ProviderKind+":"+p.Repo.ServerHost+"/"+p.Repo.RepoFullPath)
}

// SupportsWindows reports whether pages can open in windows of their own.
func (s *ShellService) SupportsWindows() bool { return multiWindow }

// OpenWindow opens a page in a window of its own, or focuses the extra
// window that already shows it.
func (s *ShellService) OpenWindow(ctx context.Context, page store.Page) error {
	var id int64
	err := s.settings.withStore(func(st *store.Store) error {
		open, err := st.PageWindows(ctx)
		if err != nil {
			return err
		}
		for _, w := range open {
			if w.Page.Same(page) && s.pageWindow(w.ID) != nil {
				id = w.ID
				return nil
			}
		}
		id, err = st.AddPageWindow(ctx, page)
		return err
	})
	if err != nil {
		return err
	}
	if w := s.pageWindow(id); w != nil {
		bringToFront(w)
		return nil
	}
	s.openPageWindow(store.PageWindow{ID: id, Page: page})
	return nil
}

// SetWindowPage records the page an extra window went to, so it opens there
// again after a restart.
func (s *ShellService) SetWindowPage(ctx context.Context, id int64, page store.Page) error {
	if s.pageWindow(id) == nil {
		return nil
	}
	return s.settings.withStore(func(st *store.Store) error {
		return st.SetPageWindow(ctx, store.PageWindow{ID: id, Page: page})
	})
}

// restorePageWindows opens the extra windows that were open at the end of
// the last run. It runs once, when the main window is first shown.
func (s *ShellService) restorePageWindows() {
	s.restore.Do(func() {
		var open []store.PageWindow
		err := s.settings.withStore(func(st *store.Store) (err error) {
			open, err = st.PageWindows(context.Background())
			return err
		})
		if err != nil {
			application.Get().Logger.Error("reopening the windows", "error", err)
		}
		for _, w := range open {
			s.openPageWindow(w)
		}
	})
}

func (s *ShellService) openPageWindow(pw store.PageWindow) {
	s.mu.Lock()
	theme := s.theme
	s.mu.Unlock()
	w := application.Get().Window.NewWithOptions(windowOptions(pageWindowName(pw.ID), pageURL(pw.Page), theme))
	s.mu.Lock()
	s.pageWindows[pw.ID] = w
	s.mu.Unlock()
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		if s.quitting.Load() {
			return
		}
		s.mu.Lock()
		delete(s.pageWindows, pw.ID)
		s.mu.Unlock()
		err := s.settings.withStore(func(st *store.Store) error { return st.RemovePageWindow(context.Background(), pw.ID) })
		if err != nil {
			application.Get().Logger.Error("forgetting a closed window", "error", err)
		}
	})
}

// pageWindow is an open extra window, nil when it is closed.
func (s *ShellService) pageWindow(id int64) *application.WebviewWindow {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pageWindows[id]
}

// emitToCurrent sends an event to the active window alone, for the native
// context menus: the window that was right-clicked acts on the choice.
func emitToCurrent(name string, data any) {
	if w := application.Get().Window.Current(); w != nil {
		w.DispatchWailsEvent(&application.CustomEvent{Name: name, Data: data})
	}
}
