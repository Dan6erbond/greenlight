package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fsutil"
	"github.com/Dan6erbond/greenlight/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// maxImportBytes caps the size of an imported settings file. A real export is
// a few kilobytes; the cap keeps a wrongly chosen large file from being read
// into memory.
const maxImportBytes = 4 << 20

// exportFileName is the file name the export dialog suggests.
const exportFileName = "greenlight-settings.yaml"

// dialogCancelledText is the error text Wails v3.1.0 returns on Windows when
// the user closes a file dialog without choosing a file. It is ErrorCancelled
// in Wails' internal/go-common-file-dialog/cfd/errors.go, returned by
// cfd/vtblCommonFunc.go and cfd/iFileOpenDialog.go and passed through
// pkg/application/dialogs_windows.go unwrapped. The package is internal, so
// errors.Is cannot reach the value and the text is compared instead. On macOS
// and Linux a closed dialog returns an empty path and no error.
const dialogCancelledText = "cancelled by user"

// httpCacheMaxAge is how long a stored HTTP response that was neither
// fetched nor revalidated stays in the cache; older ones are pruned at
// start.
const httpCacheMaxAge = 30 * 24 * time.Hour

// providerSwitches is what the settings service tells about the stored
// provider switches: the discovery registry.
type providerSwitches interface {
	SetEnabled(enabled map[domain.ProviderKind]bool)
}

// errShuttingDown is what every settings call returns once the app has
// started to quit and the database is closed.
var errShuttingDown = errors.New("Greenlight is shutting down.")

// SettingsService is bound to the frontend; its exported methods become
// TypeScript functions in frontend/bindings/github.com/Dan6erbond/greenlight/settingsservice.ts.
// It exposes the settings store (internal/store) plus export to and import
// from a YAML file through the native file dialogs.
type SettingsService struct {
	// mu guards store, storeErr and closed. Every call holds the read lock
	// for as long as it uses the store, so shutdown (which takes the write
	// lock) waits for running calls before it closes the database.
	mu       sync.RWMutex
	store    *store.Store
	storeErr error
	closed   bool
	// openMainWindow creates the main window with the stored theme. Wails
	// v3.1.0 applies a window's theme only when the window is created, so
	// the window is created once the database is open (see ServiceStartup).
	openMainWindow func(store.Theme)
	// providers, when set, gets the stored provider switches when the
	// database opens and after every SetProviderEnabled. switchMu keeps two
	// concurrent switches from applying their reads out of order.
	providers providerSwitches
	switchMu  sync.Mutex
	// onThemeChange, when set, is called with the stored theme after every
	// successful SaveAppSettings and ImportSettings, so the open window's
	// own theme follows.
	onThemeChange func(store.Theme)
}

// NewSettingsService creates the bound settings service. The database is
// opened in ServiceStartup rather than here, so that constructing the service
// (for example while generating the bindings) never creates a database.
// openMainWindow, when not nil, is called once during startup with the
// stored theme (or the system theme when the database cannot be read).
func NewSettingsService(openMainWindow func(store.Theme)) *SettingsService {
	return &SettingsService{openMainWindow: openMainWindow}
}

// ServiceStartup is called by Wails when the app starts, before any window
// runs. It opens the database in the app data folder (or
// GREENLIGHT_DATA_DIR); a database that cannot be opened does not stop the
// app, the settings bindings report the error instead. Then it creates the
// main window with the stored theme.
func (s *SettingsService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	st, err := openStore(ctx)
	s.mu.Lock()
	s.store, s.storeErr = st, err
	s.mu.Unlock()
	app := application.Get()
	if err != nil {
		if app != nil {
			app.Logger.Error("opening the settings database", "error", err)
		}
	} else {
		if app != nil {
			app.Logger.Info("settings database", "path", st.Path())
		}
		s.applyProviderSwitches(ctx)
		s.pruneHTTPCache(ctx)
	}
	if s.openMainWindow != nil {
		s.openMainWindow(s.startupTheme(ctx))
	}
	return nil
}

// startupTheme is the stored theme, or the system theme when the settings
// cannot be read.
func (s *SettingsService) startupTheme(ctx context.Context) store.Theme {
	theme := store.ThemeSystem
	_ = s.withStore(func(st *store.Store) error {
		app, err := st.AppSettings(ctx)
		if err == nil && app.Theme.Valid() {
			theme = app.Theme
		}
		return err
	})
	return theme
}

func openStore(ctx context.Context) (*store.Store, error) {
	dir, err := store.Dir(os.Getenv, application.Path(application.PathDataHome))
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, dir)
}

// ServiceShutdown closes the database when the app quits. It waits for the
// calls still using the database; later calls get errShuttingDown.
func (s *SettingsService) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.store == nil {
		return nil
	}
	err := s.store.Close()
	s.store = nil
	return err
}

// withStore runs fn with the open store while holding the read lock, so the
// store cannot be closed under it. It returns errShuttingDown after shutdown
// and the reason the database could not be opened when it is not open.
func (s *SettingsService) withStore(fn func(*store.Store) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return errShuttingDown
	}
	if s.store == nil {
		if errors.Is(s.storeErr, store.ErrNewerDatabase) {
			return store.ErrNewerDatabase
		}
		return fmt.Errorf("the settings database could not be opened: %w", s.storeErr)
	}
	return fn(s.store)
}

// StorageInfo says where the settings live.
type StorageInfo struct {
	// DatabasePath is the greenlight.db in use.
	DatabasePath string `json:"databasePath"`
}

// GetStorageInfo returns where the settings database lives.
func (s *SettingsService) GetStorageInfo() (StorageInfo, error) {
	var out StorageInfo
	err := s.withStore(func(st *store.Store) error {
		out = StorageInfo{DatabasePath: st.Path()}
		return nil
	})
	return out, err
}

// GetAppSettings returns the app settings with the app-wide ignore globs.
func (s *SettingsService) GetAppSettings(ctx context.Context) (store.AppSettings, error) {
	var out store.AppSettings
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.AppSettings(ctx)
		return err
	})
	return out, err
}

// SaveAppSettings validates and stores the app settings and returns them as
// stored. An empty theme is stored as "system".
//
// The stored theme is also applied to the open window, which on Windows
// switches the Mica tint and the native menus. Styling the page itself is up
// to the frontend.
func (s *SettingsService) SaveAppSettings(ctx context.Context, in store.AppSettings) (store.AppSettings, error) {
	var out store.AppSettings
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SaveAppSettings(ctx, in)
		return err
	})
	if err == nil && s.onThemeChange != nil {
		s.onThemeChange(out.Theme)
	}
	return out, err
}

// RestoreResult is the app settings after restoring the shipped ignore globs.
type RestoreResult struct {
	Settings store.AppSettings `json:"settings"`
	// Added is how many shipped globs were missing and have been added.
	Added int `json:"added"`
}

// RestoreDefaultIgnoreGlobs appends the shipped default ignore globs missing
// from the app settings.
func (s *SettingsService) RestoreDefaultIgnoreGlobs(ctx context.Context) (RestoreResult, error) {
	var out RestoreResult
	err := s.withStore(func(st *store.Store) (err error) {
		out.Settings, out.Added, err = st.RestoreDefaultIgnoreGlobs(ctx)
		return err
	})
	if err != nil {
		return RestoreResult{}, err
	}
	return out, nil
}

// ListDashboards returns every dashboard in sidebar order.
func (s *SettingsService) ListDashboards(ctx context.Context) ([]store.Dashboard, error) {
	var out []store.Dashboard
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.Dashboards(ctx)
		return err
	})
	return out, err
}

// GetDashboard returns one dashboard.
func (s *SettingsService) GetDashboard(ctx context.Context, id int64) (store.Dashboard, error) {
	var out store.Dashboard
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.Dashboard(ctx, id)
		return err
	})
	return out, err
}

// CreateDashboard adds a dashboard at the end of the sidebar. An empty
// default filter or sort, and a missing showDrafts, take the mode's defaults.
func (s *SettingsService) CreateDashboard(ctx context.Context, in store.DashboardInput) (store.Dashboard, error) {
	var out store.Dashboard
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.CreateDashboard(ctx, in)
		return err
	})
	return out, err
}

// UpdateDashboard replaces a dashboard's settings, pinned repos and excluded
// authors.
func (s *SettingsService) UpdateDashboard(ctx context.Context, id int64, in store.DashboardInput) (store.Dashboard, error) {
	var out store.Dashboard
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.UpdateDashboard(ctx, id, in)
		return err
	})
	return out, err
}

// SaveDashboardView stores the filter, sort and drafts setting a dashboard
// opens with, as the dashboard page changes them; empty values keep the
// stored ones.
func (s *SettingsService) SaveDashboardView(ctx context.Context, id int64, v store.DashboardView) (store.Dashboard, error) {
	var out store.Dashboard
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SaveDashboardView(ctx, id, v)
		return err
	})
	return out, err
}

// DeleteDashboard removes a dashboard.
func (s *SettingsService) DeleteDashboard(ctx context.Context, id int64) error {
	return s.withStore(func(st *store.Store) error {
		return st.DeleteDashboard(ctx, id)
	})
}

// ReorderDashboards sets the sidebar order; ids lists every dashboard once.
func (s *SettingsService) ReorderDashboards(ctx context.Context, ids []int64) ([]store.Dashboard, error) {
	var out []store.Dashboard
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.ReorderDashboards(ctx, ids)
		return err
	})
	return out, err
}

// GetRepoSettings returns one repo's settings, or the defaults when it has
// none stored.
func (s *SettingsService) GetRepoSettings(ctx context.Context, key store.RepoKey) (store.RepoSettings, error) {
	var out store.RepoSettings
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.RepoSettings(ctx, key)
		return err
	})
	return out, err
}

// ListRepoSettings returns every repo with stored settings.
func (s *SettingsService) ListRepoSettings(ctx context.Context) ([]store.RepoSettings, error) {
	var out []store.RepoSettings
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.ListRepoSettings(ctx)
		return err
	})
	return out, err
}

// SaveRepoSettings stores one repo's settings and returns them as stored.
func (s *SettingsService) SaveRepoSettings(ctx context.Context, in store.RepoSettings) (store.RepoSettings, error) {
	var out store.RepoSettings
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SaveRepoSettings(ctx, in)
		return err
	})
	return out, err
}

// ListSidebarRepos lists the sidebar's "Repositories" group: every repo a
// dashboard pins and every repo added directly, once each, sorted by path.
func (s *SettingsService) ListSidebarRepos(ctx context.Context) ([]store.SidebarRepo, error) {
	var out []store.SidebarRepo
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SidebarRepos(ctx)
		return err
	})
	return out, err
}

// AddSidebarRepo adds a repo to the sidebar directly, read through the
// given account, and returns its sidebar entry. Adding a repo that is
// already there changes its account.
func (s *SettingsService) AddSidebarRepo(ctx context.Context, repo store.PinnedRepo) (store.SidebarRepo, error) {
	var out store.SidebarRepo
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.AddSidebarRepo(ctx, repo)
		return err
	})
	return out, err
}

// RemoveSidebarRepo takes a directly added repo off the sidebar; a
// dashboard that pins it keeps it listed.
func (s *SettingsService) RemoveSidebarRepo(ctx context.Context, key store.RepoKey) error {
	return s.withStore(func(st *store.Store) error {
		return st.RemoveSidebarRepo(ctx, key)
	})
}

// sidebarRepo returns one repo's sidebar entry, or store.ErrNotFound when
// the repo is not in the sidebar. It is not bound to the frontend.
func (s *SettingsService) sidebarRepo(ctx context.Context, key store.RepoKey) (store.SidebarRepo, error) {
	var out store.SidebarRepo
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SidebarRepo(ctx, key)
		return err
	})
	return out, err
}

// GetRepoView returns the mode, filter, sort and drafts setting a repo page
// opens with.
func (s *SettingsService) GetRepoView(ctx context.Context, key store.RepoKey) (store.RepoView, error) {
	var out store.RepoView
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.RepoView(ctx, key)
		return err
	})
	return out, err
}

// SaveRepoView stores what a repo page opens with, as the page changes it;
// empty values keep the stored ones, and a new mode resets the sort and
// drafts setting to that mode's defaults unless they are given too.
func (s *SettingsService) SaveRepoView(ctx context.Context, key store.RepoKey, in store.RepoViewInput) (store.RepoView, error) {
	var out store.RepoView
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SaveRepoView(ctx, key, in)
		return err
	})
	return out, err
}

// GetSplitLayout returns the panes a page shows side by side, in order, its
// own included; none when it was never split.
func (s *SettingsService) GetSplitLayout(ctx context.Context, main store.Page) ([]store.SplitPane, error) {
	var out []store.SplitPane
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SplitLayout(ctx, main)
		return err
	})
	return out, err
}

// SaveSplitLayout replaces the panes a page shows side by side; panes lists
// the page itself too.
func (s *SettingsService) SaveSplitLayout(ctx context.Context, main store.Page, panes []store.SplitPane) error {
	return s.withStore(func(st *store.Store) error { return st.SaveSplitLayout(ctx, main, panes) })
}

// ListProviders returns the provider kinds with a stored row and whether
// each is enabled. Kinds without a row are enabled.
func (s *SettingsService) ListProviders(ctx context.Context) ([]store.Provider, error) {
	var out []store.Provider
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.Providers(ctx)
		return err
	})
	return out, err
}

// IsProviderEnabled reports whether a provider kind is enabled.
func (s *SettingsService) IsProviderEnabled(ctx context.Context, kind string) (bool, error) {
	var out bool
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.ProviderEnabled(ctx, kind)
		return err
	})
	return out, err
}

// SetProviderEnabled switches a provider kind on or off; discovery follows
// the switch at once.
func (s *SettingsService) SetProviderEnabled(ctx context.Context, kind string, enabled bool) (store.Provider, error) {
	var out store.Provider
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.SetProviderEnabled(ctx, kind, enabled)
		return err
	})
	if err != nil {
		return store.Provider{}, err
	}
	s.applyProviderSwitches(ctx)
	return out, nil
}

// applyProviderSwitches hands the stored provider switches to the registry.
// A kind without a stored row stays enabled. When they cannot be read, the
// registry keeps what it had and the error is logged.
func (s *SettingsService) applyProviderSwitches(ctx context.Context) {
	if s.providers == nil {
		return
	}
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	var rows []store.Provider
	err := s.withStore(func(st *store.Store) (err error) {
		rows, err = st.Providers(ctx)
		return err
	})
	if err != nil {
		if app := application.Get(); app != nil {
			app.Logger.Error("reading the provider switches", "error", err)
		}
		return
	}
	enabled := make(map[domain.ProviderKind]bool, len(rows))
	for _, p := range rows {
		enabled[domain.ProviderKind(p.Kind)] = p.Enabled
	}
	s.providers.SetEnabled(enabled)
}

// pruneHTTPCache drops stored HTTP responses not used for httpCacheMaxAge.
func (s *SettingsService) pruneHTTPCache(ctx context.Context) {
	err := s.withStore(func(st *store.Store) error {
		_, err := st.PruneHTTPCache(ctx, time.Now().Add(-httpCacheMaxAge))
		return err
	})
	if err != nil {
		if app := application.Get(); app != nil {
			app.Logger.Warn("pruning the HTTP cache", "error", err)
		}
	}
}

// ClearCache empties every cache table: stored HTTP responses, pull request
// snapshots, sync times and .gitattributes. Settings are not touched. The
// next refresh of every dashboard fetches everything again.
func (s *SettingsService) ClearCache(ctx context.Context) error {
	return s.withStore(func(st *store.Store) error { return st.ClearCache(ctx) })
}

// ListServers returns the known servers, by provider kind and host.
func (s *SettingsService) ListServers(ctx context.Context) ([]store.Server, error) {
	var out []store.Server
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.Servers(ctx)
		return err
	})
	return out, err
}

// RenameServer changes a server's host (for a self-hosted forge that moved);
// every pinned repo and repo setting on it follows. It is refused when the
// provider kind already has a server with the new host.
func (s *SettingsService) RenameServer(ctx context.Context, providerKind, oldHost, newHost string) (store.Server, error) {
	var out store.Server
	err := s.withStore(func(st *store.Store) (err error) {
		out, err = st.RenameServer(ctx, providerKind, oldHost, newHost)
		return err
	})
	return out, err
}

// FileResult is the outcome of an export or import through a file dialog.
type FileResult struct {
	// Cancelled is true when the user closed the dialog without choosing a
	// file; nothing was written or changed then.
	Cancelled bool `json:"cancelled"`
	// Path is the file written or read.
	Path string `json:"path"`
}

// dialogOutcome turns a file dialog's result into whether the user cancelled
// it, or an error. Windows reports a closed dialog as the error
// dialogCancelledText; macOS and Linux as an empty path without an error.
func dialogOutcome(path string, err error) (cancelled bool, _ error) {
	if err != nil {
		if err.Error() == dialogCancelledText {
			return true, nil
		}
		return false, err
	}
	return path == "", nil
}

// ExportSettings asks for a file with the native save dialog and writes every
// setting (not the cache) to it as YAML. The dialog is shown without holding
// the store, so a dialog left open never delays shutdown.
func (s *SettingsService) ExportSettings(ctx context.Context) (FileResult, error) {
	if err := s.withStore(func(*store.Store) error { return nil }); err != nil {
		return FileResult{}, err
	}
	app := application.Get()
	if app == nil {
		return FileResult{}, errors.New("the app is not running")
	}
	path, err := app.Dialog.SaveFile().
		SetMessage("Export Greenlight settings").
		SetFilename(exportFileName).
		AddFilter("YAML files", "*.yaml;*.yml").
		CanCreateDirectories(true).
		PromptForSingleSelection()
	cancelled, err := dialogOutcome(path, err)
	if err != nil {
		return FileResult{}, fmt.Errorf("showing the save dialog: %w", err)
	}
	if cancelled {
		return FileResult{Cancelled: true}, nil
	}
	var buf bytes.Buffer
	if err := s.withStore(func(st *store.Store) error { return st.ExportYAML(ctx, &buf) }); err != nil {
		return FileResult{}, err
	}
	if err := fsutil.WriteFileAtomic(path, buf.Bytes()); err != nil {
		return FileResult{}, err
	}
	return FileResult{Path: path}, nil
}

// ImportResult is the outcome of an import.
type ImportResult struct {
	FileResult
	// Settings are the settings as stored after the import; empty when
	// cancelled.
	Settings store.Snapshot `json:"settings"`
}

// ImportSettings asks for a file with the native open dialog and replaces
// every setting with its contents. The file is validated as a whole first;
// an invalid file changes nothing. The dialog is shown without holding the
// store, so a dialog left open never delays shutdown.
func (s *SettingsService) ImportSettings(ctx context.Context) (ImportResult, error) {
	if err := s.withStore(func(*store.Store) error { return nil }); err != nil {
		return ImportResult{}, err
	}
	app := application.Get()
	if app == nil {
		return ImportResult{}, errors.New("the app is not running")
	}
	path, err := app.Dialog.OpenFile().
		SetTitle("Import Greenlight settings").
		SetMessage("Importing replaces all settings").
		AddFilter("YAML files", "*.yaml;*.yml").
		CanChooseFiles(true).
		PromptForSingleSelection()
	cancelled, err := dialogOutcome(path, err)
	if err != nil {
		return ImportResult{}, fmt.Errorf("showing the open dialog: %w", err)
	}
	if cancelled {
		return ImportResult{FileResult: FileResult{Cancelled: true}}, nil
	}
	return s.importFile(ctx, path)
}

// importFile replaces every setting with the contents of the file at path.
// After a successful import the imported theme goes to onThemeChange, so the
// window's own theme follows it as it does after SaveAppSettings.
func (s *SettingsService) importFile(ctx context.Context, path string) (ImportResult, error) {
	data, err := readFileLimited(path, maxImportBytes)
	if err != nil {
		return ImportResult{}, err
	}
	var snap store.Snapshot
	err = s.withStore(func(st *store.Store) (err error) {
		snap, err = st.ImportYAML(ctx, bytes.NewReader(data))
		return err
	})
	if err != nil {
		return ImportResult{}, err
	}
	if s.onThemeChange != nil {
		s.onThemeChange(snap.Settings.Theme)
	}
	return ImportResult{FileResult: FileResult{Path: path}, Settings: snap}, nil
}

func readFileLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than %d MB, which is too large for a settings file", path, limit>>20)
	}
	return data, nil
}
