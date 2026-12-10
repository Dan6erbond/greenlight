package main

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"strings"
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
	DashboardMenuOpen = "open"
	DashboardMenuEdit = "edit"
	// DashboardMenuDuplicate opens the dashboard sheet prefilled from the
	// dashboard, to create a copy.
	DashboardMenuDuplicate = "duplicate"
	DashboardMenuDelete    = "delete"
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
	// theme is the stored theme, which the window's frame follows.
	theme store.Theme
	// frameDark is whether the frame was last set dark, so the frame is
	// only switched when that changes. frameKnown is false until the first
	// switch.
	frameDark, frameKnown bool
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
	label, ok := badgeLabel(count)
	if !ok {
		return s.dock.RemoveBadge()
	}
	return s.dock.SetBadge(label)
}

// badgeLabel is the badge text for count; ok is false when there is no badge
// to show (zero or less). Counts above 99 show as "99+".
func badgeLabel(count int) (label string, ok bool) {
	switch {
	case count <= 0:
		return "", false
	case count > 99:
		return "99+", true
	default:
		return strconv.Itoa(count), true
	}
}

// BackdropSupported reports whether the main window has a translucent
// backdrop the page can show through: Mica on Windows 11 (build 22621 and
// later), the translucent backdrop on macOS. Older Windows versions and
// Linux draw an opaque window, so the page paints its own background there.
func (s *ShellService) BackdropSupported() bool {
	return backdropSupported()
}

// DashboardMenuEvent is sent when the user picks an entry of a dashboard's
// native context menu.
type DashboardMenuEvent struct {
	DashboardID int64 `json:"dashboardId"`
	// Action is "open", "edit", "duplicate" or "delete".
	Action string `json:"action"`
}

// singleInstance makes a second launch focus the running window and exit.
func (s *ShellService) singleInstance() *application.SingleInstanceOptions {
	return &application.SingleInstanceOptions{
		UniqueID:               singleInstanceID,
		OnSecondInstanceLaunch: func(application.SecondInstanceData) { s.showWindow() },
	}
}

// install adds the tray icon, the native context menus and the listener that
// keeps the window's frame on the stored theme. It runs before app.Run.
func (s *ShellService) install(app *application.App) {
	// The main window is always created with an explicit light or dark
	// Windows theme (see windowThemes), so Wails registers no theme listener
	// of its own and this one alone decides the frame. With the stored theme
	// on "system", it follows the new Windows setting.
	app.Event.OnApplicationEvent(events.Windows.SystemThemeChanged, func(*application.ApplicationEvent) {
		application.InvokeAsync(s.syncFrameTheme)
	})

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
	dashboard.Add("Edit dashboard…").OnClick(dashboardAction(DashboardMenuEdit))
	dashboard.Add("Duplicate dashboard…").OnClick(dashboardAction(DashboardMenuDuplicate))
	dashboard.AddSeparator()
	dashboard.Add("Delete dashboard…").OnClick(dashboardAction(DashboardMenuDelete))
	app.ContextMenu.Add(dashboardMenu, dashboard)
}

// dashboardAction forwards a context menu click to the frontend, which owns
// navigation, the dashboard sheet and the delete confirmation.
func dashboardAction(action string) func(*application.Context) {
	return func(ctx *application.Context) {
		id, err := dashboardMenuID(ctx.ContextMenuData())
		if err != nil {
			application.Get().Logger.Warn("dashboard context menu without a dashboard id", "data", ctx.ContextMenuData())
			return
		}
		emit(EventDashboardMenu, DashboardMenuEvent{DashboardID: id, Action: action})
	}
}

// dashboardMenuID reads the dashboard id the frontend put in
// --custom-contextmenu-data. Wails hands the CSS value over as written, so
// surrounding spaces and quotes are dropped first.
func dashboardMenuID(data string) (int64, error) {
	data = strings.Trim(strings.TrimSpace(data), `"'`)
	id, err := strconv.ParseInt(data, 10, 64)
	if err != nil {
		return 0, err
	}
	if id <= 0 {
		return 0, fmt.Errorf("dashboard id %d is not positive", id)
	}
	return id, nil
}

// openMainWindow creates the main window with a theme. Wails v3.1.0 reads a
// window's theme (Windows.Theme, Mac.Appearance) only when it creates the
// window, so this runs during the settings service's startup, after the
// database is open; applyTheme and the SystemThemeChanged listener change
// the frame later through the Windows API.
//
// The window is frameless: the frontend draws the title bar, with Windows
// caption buttons that the WebView2 non-client region support turns into
// real ones (snap layouts on the maximise button, the system menu on a right
// click in the title bar). On macOS the traffic lights stay, inset in the
// sidebar. The Mica backdrop (Windows 11) and the translucent backdrop
// (macOS) show through the transparent parts of the page.
func (s *ShellService) openMainWindow(theme store.Theme) {
	winTheme, macAppearance := windowThemes(theme, systemDarkMode())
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
	//
	// On Linux the tray needs a StatusNotifierItem host (KDE, or GNOME with
	// the AppIndicator extension). Wails v3.1.0 only logs a failed tray
	// registration and offers no way to ask whether the tray is shown, so
	// the window hides there too; without a tray host, starting Greenlight
	// again (single instance) brings the window back, and quitting needs
	// the process to be ended.
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if s.quitting.Load() {
			return
		}
		w.Hide()
		e.Cancel()
	})
	s.mu.Lock()
	s.window = w
	s.theme = theme
	s.frameDark, s.frameKnown = winTheme == application.Dark, true
	s.mu.Unlock()
}

// windowThemes maps the stored theme to the themes Wails applies when it
// creates the window. On Windows it is always Light or Dark, never
// SystemDefault: a SystemDefault window gets Wails' own listener that resets
// the frame to the Windows setting whenever that changes, which would undo
// a light or dark theme the user picked later. systemDark is whether
// Windows currently uses dark apps. macOS follows the system on its own with
// the default appearance.
func windowThemes(theme store.Theme, systemDark bool) (application.Theme, application.MacAppearanceType) {
	win := application.Light
	if frameDark(theme, systemDark) {
		win = application.Dark
	}
	switch theme {
	case store.ThemeLight:
		return win, application.NSAppearanceNameAqua
	case store.ThemeDark:
		return win, application.NSAppearanceNameDarkAqua
	default:
		return win, application.DefaultAppearance
	}
}

// frameDark is whether the window's frame is dark for the stored theme:
// "dark" always, "light" never, and "system" (or anything unknown) when the
// operating system uses dark apps.
func frameDark(theme store.Theme, systemDark bool) bool {
	switch theme {
	case store.ThemeDark:
		return true
	case store.ThemeLight:
		return false
	default:
		return systemDark
	}
}

// showWindow brings the main window back from the tray, a minimised state or
// behind other windows. It does not call Restore, which in Wails v3.1.0 also
// un-maximises a maximised window.
func (s *ShellService) showWindow() {
	s.mu.Lock()
	w := s.window
	s.mu.Unlock()
	if w == nil {
		return
	}
	w.Show()
	if w.IsMinimised() {
		w.UnMinimise()
	}
	w.Focus()
}

// applyTheme stores the theme the user picked and gives the open window's
// frame the matching light or dark look, so the Mica backdrop and the native
// menus match the page.
func (s *ShellService) applyTheme(theme store.Theme) {
	s.mu.Lock()
	s.theme = theme
	s.mu.Unlock()
	application.InvokeSync(s.syncFrameTheme)
}

// syncFrameTheme sets the window's frame to the stored theme, reading the
// current Windows setting for "system". It switches the frame only when its
// light or dark state changes, and leaves it alone in high-contrast mode, as
// Wails does. It runs on the main thread.
func (s *ShellService) syncFrameTheme() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.window == nil {
		return
	}
	dark := frameDark(s.theme, systemDarkMode())
	if s.frameKnown && s.frameDark == dark {
		return
	}
	if setFrameDark(s.window, dark) {
		s.frameDark, s.frameKnown = dark, true
	}
}
