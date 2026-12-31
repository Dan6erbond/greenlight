package main

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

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

// repoMenu and removableRepoMenu are the native context menus of a repo in
// the sidebar: the second, for a repo added directly that no dashboard
// pins, adds "Remove from sidebar". The frontend puts the repo's page
// parameter ("kind:host/path") in --custom-contextmenu-data.
const (
	repoMenu          = "repo"
	removableRepoMenu = "repo-removable"
)

// EventRepoMenu carries a RepoMenuEvent when the user picks an entry of a
// repo's native context menu.
const EventRepoMenu = "greenlight:repo-menu"

func init() {
	application.RegisterEvent[DashboardMenuEvent]("greenlight:dashboard-menu")
	application.RegisterEvent[RepoMenuEvent]("greenlight:repo-menu")
}

// The actions of the repo context menus, sent in a RepoMenuEvent.
const (
	RepoMenuOpen = "open"
	// RepoMenuSplit opens the repo page beside the page that is open.
	RepoMenuSplit = "split"
	// RepoMenuWindow opens the repo page in a window of its own.
	RepoMenuWindow   = "window"
	RepoMenuSettings = "settings"
	RepoMenuRemove   = "remove"
)

// RepoMenuEvent is sent when the user picks an entry of a repo's native
// context menu.
type RepoMenuEvent struct {
	// Repo is the repo's page parameter as the frontend set it,
	// "kind:host/path".
	Repo string `json:"repo"`
	// Action is "open", "split", "window", "settings" or "remove".
	Action string `json:"action"`
}

// The actions of the dashboard context menu, sent to the frontend in a
// DashboardMenuEvent.
const (
	DashboardMenuOpen = "open"
	// DashboardMenuSplit opens the dashboard beside the page that is open.
	DashboardMenuSplit = "split"
	// DashboardMenuWindow opens the dashboard in a window of its own.
	DashboardMenuWindow = "window"
	DashboardMenuEdit   = "edit"
	// DashboardMenuDuplicate opens the dashboard sheet prefilled from the
	// dashboard, to create a copy.
	DashboardMenuDuplicate = "duplicate"
	DashboardMenuDelete    = "delete"
)

// ShellService is the desktop shell around the main window: the system tray,
// single instance, the taskbar or dock badge, the native context menus and
// the window's own theme. Its exported methods are bound to the frontend.
type ShellService struct {
	// badge draws the taskbar overlay badge on Windows and the dock badge on
	// macOS. Its lifecycle runs inside this service's, so the frontend only
	// sees SetBadgeCount.
	badge *badge
	// autostart registers the app to start at login; set by install.
	autostart autostarter
	// startupDisabled reports whether the user turned the start at login off
	// in the system's own settings, by the registration's name.
	startupDisabled func(name string) (bool, error)
	// startHidden keeps the main window in the tray at start, for a start at
	// login (see startHiddenArg).
	startHidden bool

	// settings reaches the database, which keeps the extra windows.
	settings *SettingsService
	// restored is set once the extra windows of the last run are being opened.
	restored atomic.Bool

	mu     sync.Mutex
	window *application.WebviewWindow
	// pageWindows are the open extra windows, by their Wails window id.
	pageWindows map[uint]*pageWindow
	// theme is the stored theme, which the windows' frames follow.
	theme store.Theme
	// frameDark is whether the frames were last set dark, so they are only
	// switched when that changes. frameKnown is false until the first
	// switch.
	frameDark, frameKnown bool
	// quitting is set once the app quits, so closing the main window then
	// really closes it instead of hiding it to the tray, and the extra
	// windows stay recorded for the next start.
	quitting atomic.Bool
}

// NewShellService creates the shell; args are the process's arguments. Call
// install once the app exists.
func NewShellService(args []string) *ShellService {
	s := &ShellService{startHidden: slices.Contains(args, startHiddenArg), startupDisabled: startupDisabled, pageWindows: map[uint]*pageWindow{}}
	s.badge = newBadge(s.mainWindow)
	return s
}

// ServiceStartup starts the badge support.
func (s *ShellService) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	if err := s.badge.startup(ctx, opts); err != nil {
		// A missing badge is no reason to keep the app from starting.
		application.Get().Logger.Warn("the taskbar badge is not available", "error", err)
	}
	return nil
}

// ServiceShutdown releases the badge support.
func (s *ShellService) ServiceShutdown() error {
	return s.badge.shutdown()
}

// SetBadgeCount shows count on the taskbar button (Windows) or the dock icon
// (macOS); zero or less removes the badge. Counts above 9 show as "9+". Only
// the main window has a badge; calls from the others are ignored.
func (s *ShellService) SetBadgeCount(ctx context.Context, count int) error {
	if s.callingPageWindow(ctx) != nil {
		return nil
	}
	return s.badge.set(badgeLabel(count))
}

// badgeLabel is the badge text for count, empty when there is no badge to
// show (zero or less). Counts above 9 show as "9+", because two digits are
// not readable at a taskbar badge's 16 pixels.
func badgeLabel(count int) string {
	switch {
	case count <= 0:
		return ""
	case count > 9:
		return "9+"
	default:
		return strconv.Itoa(count)
	}
}

// Quit ends the app, unlike closing the window, which hides it to the tray.
func (s *ShellService) Quit() { application.Get().Quit() }

// shouldQuit lets the app quit, whatever asked for it, and notes that it
// does.
func (s *ShellService) shouldQuit() bool {
	s.quitting.Store(true)
	return true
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
	// Action is "open", "split", "window", "edit", "duplicate" or "delete".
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
	s.autostart = app.Autostart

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
	menu.Add("Quit Greenlight").OnClick(func(*application.Context) { s.Quit() })
	tray.SetMenu(menu)
	// Wails calls this on the main thread, which has to stay free while
	// showWindow opens windows; it runs the menu's callbacks on their own.
	tray.OnClick(func() { go s.showWindow() })

	dashboard := app.ContextMenu.New()
	dashboard.Add("Open").OnClick(dashboardAction(DashboardMenuOpen))
	dashboard.Add("Open in split view").OnClick(dashboardAction(DashboardMenuSplit))
	dashboard.Add("Open in new window").OnClick(dashboardAction(DashboardMenuWindow))
	dashboard.AddSeparator()
	dashboard.Add("Edit dashboard…").OnClick(dashboardAction(DashboardMenuEdit))
	dashboard.Add("Duplicate dashboard…").OnClick(dashboardAction(DashboardMenuDuplicate))
	dashboard.AddSeparator()
	dashboard.Add("Delete dashboard…").OnClick(dashboardAction(DashboardMenuDelete))
	app.ContextMenu.Add(dashboardMenu, dashboard)

	// A repo that a dashboard pins stays in the sidebar while it is pinned,
	// so only a repo added directly (and pinned nowhere) gets "Remove".
	for name, removable := range map[string]bool{repoMenu: false, removableRepoMenu: true} {
		repo := app.ContextMenu.New()
		repo.Add("Open").OnClick(repoAction(RepoMenuOpen))
		repo.Add("Open in split view").OnClick(repoAction(RepoMenuSplit))
		repo.Add("Open in new window").OnClick(repoAction(RepoMenuWindow))
		repo.AddSeparator()
		repo.Add("Repo settings…").OnClick(repoAction(RepoMenuSettings))
		if removable {
			repo.AddSeparator()
			repo.Add("Remove from sidebar").OnClick(repoAction(RepoMenuRemove))
		}
		app.ContextMenu.Add(name, repo)
	}
}

// repoAction forwards a repo context menu click to the frontend, which
// owns navigation and the sidebar's repos.
func repoAction(action string) func(*application.Context) {
	return func(ctx *application.Context) {
		key := repoMenuKey(ctx.ContextMenuData())
		if key == "" {
			application.Get().Logger.Warn("repo context menu without a repo", "data", ctx.ContextMenuData())
			return
		}
		emitToCurrent(EventRepoMenu, RepoMenuEvent{Repo: key, Action: action})
	}
}

// repoMenuKey reads the repo the frontend put in --custom-contextmenu-data,
// dropping surrounding spaces and quotes as dashboardMenuID does.
func repoMenuKey(data string) string {
	return strings.Trim(strings.TrimSpace(data), `"'`)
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
		emitToCurrent(EventDashboardMenu, DashboardMenuEvent{DashboardID: id, Action: action})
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
	opts := windowOptions("main", "/", theme)
	opts.Hidden = s.startHidden
	w := application.Get().Window.NewWithOptions(opts)
	// Closing the window hides it to the tray; Quit in the tray menu, the app
	// menu and the command palette ends the app.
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
	// The windows of the last run follow once the main one has its page, so
	// they open behind it.
	w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		if !s.startHidden {
			s.restorePageWindows(s.reopenPageWindow)
		}
	})
	s.mu.Lock()
	s.window = w
	s.theme = theme
	s.frameDark, s.frameKnown = opts.Windows.Theme == application.Dark, true
	s.mu.Unlock()
}

// titleBarHeight is the height of the title bar the page draws.
const titleBarHeight = 40

// windowWidth and windowHeight are the size a window first opens in.
const (
	windowWidth  = 1280
	windowHeight = 832
)

// windowOptions are the options of a Greenlight window, the main one and the
// extra ones alike.
func windowOptions(name, url string, theme store.Theme) application.WebviewWindowOptions {
	winTheme, macAppearance := windowThemes(theme, systemDarkMode())
	return application.WebviewWindowOptions{
		Name:           name,
		Title:          "Greenlight",
		Width:          windowWidth,
		Height:         windowHeight,
		MinWidth:       480,
		MinHeight:      480,
		Frameless:      true,
		BackgroundType: application.BackgroundTypeTranslucent,
		URL:            url,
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
			InvisibleTitleBarHeight: titleBarHeight,
		},
	}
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
// behind other windows. After a hidden start, the extra windows of the last
// run follow behind it.
func (s *ShellService) showWindow() {
	if w := s.mainWindow(); w != nil {
		bringToFront(w)
		s.restorePageWindows(s.reopenPageWindow)
	}
}

// bringToFront shows and focuses a window. It does not call Restore, which
// in Wails v3.1.0 also un-maximises a maximised window.
func bringToFront(w *application.WebviewWindow) {
	w.Show()
	if w.IsMinimised() {
		w.UnMinimise()
	}
	w.Focus()
}

// mainWindow is the main window, nil until openMainWindow created it.
func (s *ShellService) mainWindow() *application.WebviewWindow {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.window
}

// applyTheme stores the theme the user picked and gives the open windows'
// frames the matching light or dark look, so the Mica backdrop and the native
// menus match the page.
func (s *ShellService) applyTheme(theme store.Theme) {
	s.mu.Lock()
	s.theme = theme
	s.mu.Unlock()
	application.InvokeSync(s.syncFrameTheme)
}

// syncFrameTheme sets the windows' frames to the stored theme, reading the
// current Windows setting for "system". It switches the frames only when their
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
	for _, p := range s.pageWindows {
		setFrameDark(p.win, dark)
	}
	if setFrameDark(s.window, dark) {
		s.frameDark, s.frameKnown = dark, true
	}
}
