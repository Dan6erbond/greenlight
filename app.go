package main

import (
	"context"
	"errors"

	"github.com/Dan6erbond/greenlight/internal/auth"
	"github.com/Dan6erbond/greenlight/internal/config"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is bound to the frontend; its exported methods become TypeScript
// functions in frontend/wailsjs/go/main/App.
type App struct {
	ctx      context.Context
	auth     *auth.Discoverer
	store    *config.Store
	storeErr error
}

// NewApp creates the bound app. The config is opened in startup rather than
// here, because Wails also constructs the app when it generates bindings at
// build time, and that must not create a config file.
func NewApp() *App {
	return &App{auth: auth.New()}
}

// startup is called when the app starts. It opens the config; a config that
// cannot be opened does not stop the app, the config bindings report the
// error instead.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.store, a.storeErr = config.Open(config.OSEnv())
	if a.storeErr != nil {
		runtime.LogErrorf(ctx, "opening the config: %v", a.storeErr)
	}
}

func (a *App) context() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// ListAccounts returns every account gh and glab are logged in to, plus the
// problems that kept others from being listed (a missing CLI, a failed login,
// a CLI error), so the start screen can show both. It never fails as a whole:
// one broken login or CLI does not hide the rest.
func (a *App) ListAccounts() domain.AccountDiscovery {
	res := a.auth.Accounts(a.context())
	for _, p := range res.Problems {
		if a.ctx != nil {
			runtime.LogWarningf(a.ctx, "account discovery: %s %s: %s", p.Provider, p.Kind, p.Message)
		}
	}
	return res
}

// ConfigInfo is the config plus where it lives.
type ConfigInfo struct {
	Config config.Config `json:"config"`
	// Path is the config.yaml in use.
	Path string `json:"path"`
	// CachePath is cache.path resolved to an absolute path.
	CachePath string `json:"cachePath"`
}

func (a *App) configInfo(cfg config.Config) (ConfigInfo, error) {
	cachePath, err := a.store.CachePath()
	if err != nil {
		return ConfigInfo{}, err
	}
	return ConfigInfo{Config: cfg, Path: a.store.Path(), CachePath: cachePath}, nil
}

func (a *App) requireStore() error {
	if a.store == nil {
		return errors.Join(errors.New("the config could not be opened"), a.storeErr)
	}
	return nil
}

// GetConfig returns the current config.
func (a *App) GetConfig() (ConfigInfo, error) {
	if err := a.requireStore(); err != nil {
		return ConfigInfo{}, err
	}
	return a.configInfo(a.store.Config())
}

// SaveConfig validates and writes the config, and returns it as stored.
func (a *App) SaveConfig(cfg config.Config) (ConfigInfo, error) {
	if err := a.requireStore(); err != nil {
		return ConfigInfo{}, err
	}
	saved, err := a.store.Save(cfg)
	if err != nil {
		return ConfigInfo{}, err
	}
	return a.configInfo(saved)
}

// RestoreResult is the config after restoring the shipped ignore globs.
type RestoreResult struct {
	ConfigInfo
	// Added is how many shipped globs were missing and have been added.
	Added int `json:"added"`
}

// RestoreDefaultIgnoreGlobs merges any missing shipped default ignore globs
// back into the app settings and saves.
func (a *App) RestoreDefaultIgnoreGlobs() (RestoreResult, error) {
	if err := a.requireStore(); err != nil {
		return RestoreResult{}, err
	}
	saved, added, err := a.store.RestoreDefaultIgnoreGlobs()
	if err != nil {
		return RestoreResult{}, err
	}
	info, err := a.configInfo(saved)
	if err != nil {
		return RestoreResult{}, err
	}
	return RestoreResult{ConfigInfo: info, Added: added}, nil
}
