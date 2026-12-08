package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/Dan6erbond/greenlight/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// maxImportBytes caps the size of an imported settings file. A real export is
// a few kilobytes; the cap keeps a wrongly chosen large file from being read
// into memory.
const maxImportBytes = 4 << 20

// exportFileName is the file name the export dialog suggests.
const exportFileName = "greenlight-settings.yaml"

// SettingsService is bound to the frontend; its exported methods become
// TypeScript functions in frontend/bindings/github.com/Dan6erbond/greenlight/settingsservice.ts.
// It exposes the settings store (internal/store) plus export to and import
// from a YAML file through the native file dialogs.
type SettingsService struct {
	mu       sync.RWMutex
	store    *store.Store
	storeErr error
}

// NewSettingsService creates the bound settings service. The database is
// opened in ServiceStartup rather than here, so that constructing the service
// (for example while generating the bindings) never creates a database.
func NewSettingsService() *SettingsService {
	return &SettingsService{}
}

// ServiceStartup is called by Wails when the app starts. It opens the
// database in the app data folder (or GREENLIGHT_DATA_DIR); a database that
// cannot be opened does not stop the app, the settings bindings report the
// error instead.
func (s *SettingsService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	st, err := openStore(ctx)
	s.mu.Lock()
	s.store, s.storeErr = st, err
	s.mu.Unlock()
	if err != nil {
		if app := application.Get(); app != nil {
			app.Logger.Error("opening the settings database", "error", err)
		}
	} else if app := application.Get(); app != nil {
		app.Logger.Info("settings database", "path", st.Path())
	}
	return nil
}

func openStore(ctx context.Context) (*store.Store, error) {
	dir, err := store.Dir(os.Getenv, application.Path(application.PathDataHome))
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, dir)
}

// ServiceShutdown closes the database when the app quits.
func (s *SettingsService) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return nil
	}
	err := s.store.Close()
	s.store = nil
	return err
}

func (s *SettingsService) get() (*store.Store, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return nil, errors.Join(errors.New("the settings database could not be opened"), s.storeErr)
	}
	return s.store, nil
}

// StorageInfo says where the settings live.
type StorageInfo struct {
	// DatabasePath is the greenlight.db in use.
	DatabasePath string `json:"databasePath"`
}

// GetStorageInfo returns where the settings database lives.
func (s *SettingsService) GetStorageInfo() (StorageInfo, error) {
	st, err := s.get()
	if err != nil {
		return StorageInfo{}, err
	}
	return StorageInfo{DatabasePath: st.Path()}, nil
}

// GetAppSettings returns the app settings with the app-wide ignore globs.
func (s *SettingsService) GetAppSettings(ctx context.Context) (store.AppSettings, error) {
	st, err := s.get()
	if err != nil {
		return store.AppSettings{}, err
	}
	return st.AppSettings(ctx)
}

// SaveAppSettings validates and stores the app settings and returns them as
// stored.
func (s *SettingsService) SaveAppSettings(ctx context.Context, in store.AppSettings) (store.AppSettings, error) {
	st, err := s.get()
	if err != nil {
		return store.AppSettings{}, err
	}
	return st.SaveAppSettings(ctx, in)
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
	st, err := s.get()
	if err != nil {
		return RestoreResult{}, err
	}
	settings, added, err := st.RestoreDefaultIgnoreGlobs(ctx)
	if err != nil {
		return RestoreResult{}, err
	}
	return RestoreResult{Settings: settings, Added: added}, nil
}

// ListDashboards returns every dashboard in sidebar order.
func (s *SettingsService) ListDashboards(ctx context.Context) ([]store.Dashboard, error) {
	st, err := s.get()
	if err != nil {
		return nil, err
	}
	return st.Dashboards(ctx)
}

// GetDashboard returns one dashboard.
func (s *SettingsService) GetDashboard(ctx context.Context, id int64) (store.Dashboard, error) {
	st, err := s.get()
	if err != nil {
		return store.Dashboard{}, err
	}
	return st.Dashboard(ctx, id)
}

// CreateDashboard adds a dashboard at the end of the sidebar. An empty
// default filter or sort, and a missing showDrafts, take the mode's defaults.
func (s *SettingsService) CreateDashboard(ctx context.Context, in store.DashboardInput) (store.Dashboard, error) {
	st, err := s.get()
	if err != nil {
		return store.Dashboard{}, err
	}
	return st.CreateDashboard(ctx, in)
}

// UpdateDashboard replaces a dashboard's settings, pinned repos and excluded
// authors.
func (s *SettingsService) UpdateDashboard(ctx context.Context, id int64, in store.DashboardInput) (store.Dashboard, error) {
	st, err := s.get()
	if err != nil {
		return store.Dashboard{}, err
	}
	return st.UpdateDashboard(ctx, id, in)
}

// DeleteDashboard removes a dashboard.
func (s *SettingsService) DeleteDashboard(ctx context.Context, id int64) error {
	st, err := s.get()
	if err != nil {
		return err
	}
	return st.DeleteDashboard(ctx, id)
}

// ReorderDashboards sets the sidebar order; ids lists every dashboard once.
func (s *SettingsService) ReorderDashboards(ctx context.Context, ids []int64) ([]store.Dashboard, error) {
	st, err := s.get()
	if err != nil {
		return nil, err
	}
	return st.ReorderDashboards(ctx, ids)
}

// GetRepoSettings returns one repo's settings, or the defaults when it has
// none stored.
func (s *SettingsService) GetRepoSettings(ctx context.Context, key store.RepoKey) (store.RepoSettings, error) {
	st, err := s.get()
	if err != nil {
		return store.RepoSettings{}, err
	}
	return st.RepoSettings(ctx, key)
}

// ListRepoSettings returns every repo with stored settings.
func (s *SettingsService) ListRepoSettings(ctx context.Context) ([]store.RepoSettings, error) {
	st, err := s.get()
	if err != nil {
		return nil, err
	}
	return st.ListRepoSettings(ctx)
}

// SaveRepoSettings stores one repo's settings and returns them as stored.
func (s *SettingsService) SaveRepoSettings(ctx context.Context, in store.RepoSettings) (store.RepoSettings, error) {
	st, err := s.get()
	if err != nil {
		return store.RepoSettings{}, err
	}
	return st.SaveRepoSettings(ctx, in)
}

// ListProviders returns the provider kinds with a stored row and whether
// each is enabled. Kinds without a row are enabled.
func (s *SettingsService) ListProviders(ctx context.Context) ([]store.Provider, error) {
	st, err := s.get()
	if err != nil {
		return nil, err
	}
	return st.Providers(ctx)
}

// IsProviderEnabled reports whether a provider kind is enabled.
func (s *SettingsService) IsProviderEnabled(ctx context.Context, kind string) (bool, error) {
	st, err := s.get()
	if err != nil {
		return false, err
	}
	return st.ProviderEnabled(ctx, kind)
}

// SetProviderEnabled switches a provider kind on or off.
func (s *SettingsService) SetProviderEnabled(ctx context.Context, kind string, enabled bool) (store.Provider, error) {
	st, err := s.get()
	if err != nil {
		return store.Provider{}, err
	}
	return st.SetProviderEnabled(ctx, kind, enabled)
}

// FileResult is the outcome of an export or import through a file dialog.
type FileResult struct {
	// Cancelled is true when the user closed the dialog without choosing a
	// file; nothing was written or changed then.
	Cancelled bool `json:"cancelled"`
	// Path is the file written or read.
	Path string `json:"path"`
}

// ExportSettings asks for a file with the native save dialog and writes every
// setting (not the cache) to it as YAML.
func (s *SettingsService) ExportSettings(ctx context.Context) (FileResult, error) {
	st, err := s.get()
	if err != nil {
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
	if err != nil {
		return FileResult{}, fmt.Errorf("showing the save dialog: %w", err)
	}
	if path == "" {
		return FileResult{Cancelled: true}, nil
	}
	var buf bytes.Buffer
	if err := st.ExportYAML(ctx, &buf); err != nil {
		return FileResult{}, err
	}
	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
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
// an invalid file changes nothing.
func (s *SettingsService) ImportSettings(ctx context.Context) (ImportResult, error) {
	st, err := s.get()
	if err != nil {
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
	if err != nil {
		return ImportResult{}, fmt.Errorf("showing the open dialog: %w", err)
	}
	if path == "" {
		return ImportResult{FileResult: FileResult{Cancelled: true}}, nil
	}
	data, err := readFileLimited(path, maxImportBytes)
	if err != nil {
		return ImportResult{}, err
	}
	snap, err := st.ImportYAML(ctx, bytes.NewReader(data))
	if err != nil {
		return ImportResult{}, err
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

// writeFileAtomic writes a temporary file next to path and renames it, so a
// crash never leaves a half-written export.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".greenlight-export-*.yaml")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}
