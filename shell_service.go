package main

import (
	"context"
	_ "embed"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"

	"github.com/Dan6erbond/greenlight/internal/store"
)

// trayIcon is the app icon, shown in the system tray.
//
//go:embed build/appicon.png
var trayIcon []byte

// singleInstanceID identifies Greenlight's running instance, so a second
// launch can find the first one. It matches productIdentifier in
// build/config.yml.
const singleInstanceID = "com.dan6erbond.greenlight"

// dashboardMenu is the name of the native context menu of a dashboard. The
// frontend attaches it with the --custom-contextmenu CSS property and puts
// the dashboard id in --custom-contextmenu-data.
const dashboardMenu = "dashboard"

// EventDashboardMenu carries a DashboardMenuEvent when the user picks an
// entry of a dashboard's native context menu. It lives here rather than in
// events.go because only the shell sends it.
const EventDashboardMenu = "greenlight:dashboard-menu"

func init() {
	application.RegisterEvent[DashboardMenuEvent]("greenlight:dashboard-menu")
}

// The actions of the dashboard context menu, sent to the frontend in a
// DashboardMenuEvent.
const (
	DashboardMenuOpen   = "open"
	DashboardMenuDelete = "delete"
)

// ShellService is the desktop shell around the main window: the system tray,
// single instance, the taskbar or dock badge, the native context menus and
// the window's own theme. Its exported methods are bound to the frontend.
type ShellService struct {
	// dock draws the taskbar overlay badge on Windows and the dock badge on
	// macOS. Its lifecycle runs inside this service's, so the frontend only
	// sees SetBadgeCount.
	dock *dock.DockService

	mu     sync.Mutex
	window *application.WebviewWindow
	// quitting is set when the user chose Quit, so closing the window then
	// really closes it instead of hiding it to the tray.
	quitting atomic.Bool
}

// NewShellService creates the shell. Call install once the app exists.
func NewShellService() *ShellService {
	return &ShellService{dock: dock.New()}
}

// ServiceStartup starts the badge support.
func (s *ShellService) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	if err := s.dock.ServiceStartup(ctx, opts); err != nil {
		// A missing badge is no reason to keep the app from starting.
		application.Get().Logger.Warn("the taskbar badge is not available", "error", err)
	}
	return nil
}

// ServiceShutdown releases the badge support.
func (s *ShellService) ServiceShutdown() error {
	return s.dock.ServiceShutdown()
}

// SetBadgeCount shows count on the taskbar button (Windows) or the dock icon
// (macOS); zero or less removes the badge. Counts above 99 show as "99+".
func (s *ShellService) SetBadgeCount(count int) error {
	if count <= 0 {
		return s.dock.RemoveBadge()
	}
	label := strconv.Itoa(count)
	if count > 99 {
		label = "99+"
	}
	return s.dock.SetBadge(label)
}

// DashboardMenuEvent is sent when the user picks an entry of a dashboard's
// native context menu.
type DashboardMenuEvent struct {
	DashboardID int64 `json:"dashboardId"`
	// Action is "open" or "delete".
	Action string `json:"action"`
}

// singleInstance makes a second launch focus the running window and exit.
func (s *ShellService) singleInstance() *application.SingleInstanceOptions {
	return &application.SingleInstanceOptions{
		UniqueID:               singleInstanceID,
		OnSecondInstanceLaunch: func(application.SecondInstanceData) { s.showWindow() },
	}
}

// install adds the tray icon and the native context menus. It runs before
// app.Run.
func (s *ShellService) install(app *application.App) {
	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("Greenlight")
	menu := app.NewMenu()
	menu.Add("Open Greenlight").OnClick(func(*application.Context) { s.showWindow() })
	menu.AddSeparator()
	menu.Add("Quit Greenlight").OnClick(func(*application.Context) {
		s.quitting.Store(true)
		app.Quit()
	})
	tray.SetMenu(menu)
	tray.OnClick(s.showWindow)

	dashboard := app.ContextMenu.New()
	dashboard.Add("Open").OnClick(dashboardAction(DashboardMenuOpen))
	dashboard.AddSeparator()
	dashboard.Add("Delete dashboard…").OnClick(dashboardAction(DashboardMenuDelete))
	app.ContextMenu.Add(dashboardMenu, dashboard)
}

// dashboardAction forwards a context menu click to the frontend, which owns
// navigation and the delete confirmation.
func dashboardAction(action string) func(*application.Context) {
	return func(ctx *application.Context) {
		id, err := strconv.ParseInt(ctx.ContextMenuData(), 10, 64)
		if err != nil {
			application.Get().Logger.Warn("dashboard context menu without a dashboard id", "data", ctx.ContextMenuData())
			return
		}
		emit(EventDashboardMenu, DashboardMenuEvent{DashboardID: id, Action: action})
	}
}

// openMainWindow creates the main window with a theme. Wails v3.1.0 reads a
// window's theme (Windows.Theme, Mac.Appearance) only when it creates the
// window, so this runs during the settings service's startup, after the
// database is open; applyTheme changes it later through the Windows API.
//
// The window is frameless: the frontend draws the title bar, with Windows
// caption buttons that the WebView2 non-client region support turns into
// real ones (snap layouts on the maximise button, the system menu on a right
// click in the title bar). On macOS the traffic lights stay, inset in the
// sidebar. The Mica backdrop (Windows 11) and the translucent backdrop
// (macOS) show through the transparent parts of the page.
func (s *ShellService) openMainWindow(theme store.Theme) {
	winTheme := application.SystemDefault
	macAppearance := application.DefaultAppearance
	switch theme {
	case store.ThemeLight:
		winTheme = application.Light
		macAppearance = application.NSAppearanceNameAqua
	case store.ThemeDark:
		winTheme = application.Dark
		macAppearance = application.NSAppearanceNameDarkAqua
	}
	app := application.Get()
	w := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:           "main",
		Title:          "Greenlight",
		Width:          1280,
		Height:         832,
		MinWidth:       480,
		MinHeight:      480,
		Frameless:      true,
		BackgroundType: application.BackgroundTypeTranslucent,
		URL:            "/",
		// The page shows Greenlight's own context menus and hides the
		// browser's (index.css sets --default-contextmenu), so text fields
		// still get cut, copy and paste.
		Windows: application.WindowsWindow{
			Theme:                      winTheme,
			BackdropType:               application.Mica,
			NonClientRegionSupport:     true,
			WebView2CompositionHosting: true,
		},
		Mac: application.MacWindow{
			Appearance:              macAppearance,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 40,
		},
	})
	// Closing the window hides it to the tray; Quit in the tray menu ends
	// the app.
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if s.quitting.Load() {
			return
		}
		w.Hide()
		e.Cancel()
	})
	s.mu.Lock()
	s.window = w
	s.mu.Unlock()
}

// showWindow brings the main window back from the tray, a minimised state or
// behind other windows.
func (s *ShellService) showWindow() {
	s.mu.Lock()
	w := s.window
	s.mu.Unlock()
	if w == nil {
		return
	}
	w.Show()
	w.Restore()
	w.Focus()
}

// applyTheme gives the open window the stored theme, so the Mica backdrop
// and the native menus match the page.
func (s *ShellService) applyTheme(theme store.Theme) {
	s.mu.Lock()
	w := s.window
	s.mu.Unlock()
	if w == nil {
		return
	}
	setNativeTheme(w, theme)
}
