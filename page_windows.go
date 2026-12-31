package main

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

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
//     window. The extra ones are named after their page in the taskbar.

// pageWindow is an open extra window.
type pageWindow struct {
	win *application.WebviewWindow
	// saved is the window as the database has it.
	saved store.PageWindow
	// page is the page the window shows; nil on the start page and in the
	// settings, where saved keeps the page before.
	page *store.Page
	// settled records the window's place once it stopped moving.
	settled *time.Timer
}

// settleTime is how long a window must keep its place before it is saved.
const settleTime = 500 * time.Millisecond

// cascadeStep is how far a new window sits below and beside the window it was
// opened from, so it does not cover it, in display-independent pixels.
const cascadeStep = 32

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
// window that already shows it, unless that is the one asking.
func (s *ShellService) OpenWindow(ctx context.Context, page store.Page) error {
	if !multiWindow {
		return errors.New("Greenlight runs in a browser here and cannot open windows.")
	}
	caller := s.callingPageWindow(ctx)
	s.mu.Lock()
	open := len(s.pageWindows)
	var shown *application.WebviewWindow
	for _, p := range s.pageWindows {
		if p != caller && p.page != nil && p.page.Same(page) {
			shown = p.win
		}
	}
	s.mu.Unlock()
	if shown != nil {
		bringToFront(shown)
		return nil
	}

	pw := store.PageWindow{Page: page}
	var screen *application.Screen
	if from, ok := ctx.Value(application.WindowKey).(application.Window); ok {
		if from.IsMaximised() || from.IsFullscreen() {
			screen, _ = from.GetScreen()
		} else {
			pw.Bounds = store.WindowBounds(from.Bounds())
			pw.Bounds.X += cascadeStep * (open + 1)
			pw.Bounds.Y += cascadeStep * (open + 1)
		}
	}
	err := s.settings.withStore(func(st *store.Store) (err error) {
		pw.ID, err = st.SavePageWindow(ctx, pw)
		return err
	})
	if err != nil {
		return err
	}
	s.openPageWindow(pw, screen, false)
	return nil
}

// ShowPage tells which page the calling window shows, nil on the start page
// and in the settings, and what its taskbar button should say. An extra
// window opens on that page again after a restart; the main window always
// starts on the start page.
func (s *ShellService) ShowPage(ctx context.Context, page *store.Page, title string) {
	p := s.callingPageWindow(ctx)
	if p == nil {
		return
	}
	p.win.SetTitle(title)
	s.mu.Lock()
	defer s.mu.Unlock()
	p.page = page
	if page != nil && !page.Same(p.saved.Page) {
		p.saved.Page = *page
		s.savePageWindow(p)
	}
}

// restorePageWindows opens the extra windows that were open at the end of
// the last run. It runs once, when the main window is first shown. A call
// that comes while the windows are still being opened returns at once: Wails
// handles clicks while it creates a window, so waiting for the first call
// could wait on the same thread, forever.
func (s *ShellService) restorePageWindows(open func(store.PageWindow)) {
	if !multiWindow || !s.restored.CompareAndSwap(false, true) {
		return
	}
	var windows []store.PageWindow
	err := s.settings.withStore(func(st *store.Store) (err error) {
		windows, err = st.RestorePageWindows(context.Background())
		return err
	})
	if err != nil {
		application.Get().Logger.Error("reopening the windows", "error", err)
	}
	for _, w := range windows {
		open(w)
	}
}

// reopenPageWindow opens a window of the last run, behind the one in use.
func (s *ShellService) reopenPageWindow(w store.PageWindow) { s.openPageWindow(w, nil, true) }

// openPageWindow opens a stored window in its place, or centred on screen
// when it has none yet. With behind set, it leaves the window in use in
// front.
func (s *ShellService) openPageWindow(pw store.PageWindow, screen *application.Screen, behind bool) {
	app := application.Get()
	s.mu.Lock()
	theme := s.theme
	s.mu.Unlock()
	opts := windowOptions("page-"+strconv.FormatInt(pw.ID, 10), pageURL(pw.Page), theme)
	opts.Screen = screen
	placeWindow(&opts, pw.Bounds, app.Screen.GetAll())
	// Wails activates a window when it first shows it, which is once its page
	// has loaded. One that belongs behind therefore stays hidden until then
	// and is shown here, handing the focus back.
	opts.Hidden = behind
	// Not NewWithOptions, which already runs the window: its events and its
	// page's calls need the listeners and the entry in pageWindows.
	w := application.NewWindow(opts)

	p := &pageWindow{win: w, saved: pw, page: &pw.Page}
	s.mu.Lock()
	s.pageWindows[w.ID()] = p
	s.mu.Unlock()
	followPlace := func() {
		p.settled = time.AfterFunc(settleTime, func() { s.recordPlace(p) })
		for _, moved := range []events.WindowEventType{events.Common.WindowDidMove, events.Common.WindowDidResize} {
			w.OnWindowEvent(moved, func(*application.WindowEvent) { p.settled.Reset(settleTime) })
		}
	}
	if behind {
		var shown sync.Once // a reload reports ready again
		w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			shown.Do(func() {
				s.showBehind(p)
				followPlace()
			})
		})
	}
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		if s.quitting.Load() {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.pageWindows, w.ID())
		err := s.settings.withStore(func(st *store.Store) error { return st.RemovePageWindow(context.Background(), pw.ID) })
		if err != nil {
			app.Logger.Error("forgetting a closed window", "error", err)
		}
	})
	app.Window.Add(w)
	w.Run()
	if !behind {
		followPlace()
	}
}

// showBehind shows a reopened window for the first time. When another
// Greenlight window has the focus, it keeps it: the main one after a start,
// or whichever the user went to since. It runs in one go on the main thread,
// so no click comes in between.
func (s *ShellService) showBehind(p *pageWindow) {
	s.mu.Lock()
	others := []*application.WebviewWindow{s.window}
	for _, o := range s.pageWindows {
		if o != p {
			others = append(others, o.win)
		}
	}
	s.mu.Unlock()
	application.InvokeSync(func() {
		focused := slices.IndexFunc(others, (*application.WebviewWindow).IsFocused)
		if p.saved.Maximised {
			// Not through the options: Wails v3.1.0 maximises before it
			// applies the position, which then moves the maximised window.
			p.win.Maximise()
		}
		p.win.Show()
		if focused >= 0 {
			others[focused].Focus()
		}
	})
}

// placeWindow puts a window where it was. When its title bar is on none of
// the screens any more, so it could not be moved back, it goes to the middle
// of the primary one.
func placeWindow(opts *application.WebviewWindowOptions, b store.WindowBounds, screens []*application.Screen) {
	if b == (store.WindowBounds{}) {
		return
	}
	opts.InitialPosition = application.WindowXY
	opts.X, opts.Y, opts.Width, opts.Height = b.X, b.Y, b.Width, b.Height
	titleBar := application.Rect{X: b.X, Y: b.Y, Width: b.Width, Height: titleBarHeight}
	for _, screen := range screens {
		if in := titleBar.Intersect(screen.WorkArea); in.Width >= 100 && in.Height >= titleBarHeight/2 {
			return
		}
	}
	for _, screen := range screens {
		if screen.IsPrimary {
			opts.InitialPosition = application.WindowCentered
			opts.Screen = screen
			opts.X, opts.Y = 0, 0
			opts.Width = min(b.Width, screen.WorkArea.Width)
			opts.Height = min(b.Height, screen.WorkArea.Height)
		}
	}
}

// recordPlace saves where an extra window is, after it was moved, resized or
// maximised.
func (s *ShellService) recordPlace(p *pageWindow) {
	if s.quitting.Load() || p.win.IsMinimised() || p.win.IsFullscreen() {
		return
	}
	maximised, bounds := p.win.IsMaximised(), p.win.Bounds()
	screen, _ := p.win.GetScreen()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pageWindows[p.win.ID()] != p {
		return // closed meanwhile
	}
	p.saved.Maximised = maximised
	if !maximised {
		p.saved.Bounds = store.WindowBounds(bounds)
	} else if screen != nil {
		p.saved.Bounds = boundsOn(screen, p.saved.Bounds)
	}
	s.savePageWindow(p)
}

// boundsOn is where a window maximised on screen goes when it is no longer
// maximised: where it was, if that is mostly on that screen, else the middle
// of it. Reopened there, it is maximised on the same screen again.
func boundsOn(screen *application.Screen, b store.WindowBounds) store.WindowBounds {
	in := application.Rect(b).Intersect(screen.Bounds)
	if b.Width > 0 && 2*in.Width*in.Height >= b.Width*b.Height {
		return b
	}
	if b.Width == 0 { // maximised before its first place was saved
		b.Width, b.Height = windowWidth, windowHeight
	}
	area := screen.WorkArea
	b.Width, b.Height = min(b.Width, area.Width), min(b.Height, area.Height)
	b.X, b.Y = area.X+(area.Width-b.Width)/2, area.Y+(area.Height-b.Height)/2
	return b
}

// savePageWindow writes an extra window to the database. The caller holds
// s.mu, so a closed window is not written again.
func (s *ShellService) savePageWindow(p *pageWindow) {
	err := s.settings.withStore(func(st *store.Store) error {
		_, err := st.SavePageWindow(context.Background(), p.saved)
		return err
	})
	// Off its page, that page may have been deleted, which leaves nothing to
	// open again.
	if err != nil && p.page != nil {
		application.Get().Logger.Error("saving an open window", "error", err)
	}
}

// callingPageWindow is the extra window a bound method was called from, nil
// for the main window.
func (s *ShellService) callingPageWindow(ctx context.Context) *pageWindow {
	w, ok := ctx.Value(application.WindowKey).(application.Window)
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pageWindows[w.ID()]
}

// emitToCurrent sends an event to the active window alone, for the native
// context menus: the window that was right-clicked acts on the choice.
func emitToCurrent(name string, data any) {
	if w := application.Get().Window.Current(); w != nil {
		w.DispatchWailsEvent(&application.CustomEvent{Name: name, Data: data})
	}
}
