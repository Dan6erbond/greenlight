package main

import (
	"context"
	"errors"

	"github.com/Dan6erbond/greenlight/internal/config"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ConfigService is bound to the frontend; its exported methods become
// TypeScript functions in frontend/bindings/github.com/Dan6erbond/greenlight/configservice.ts.
type ConfigService struct {
	store    *config.Store
	storeErr error
}

// NewConfigService creates the bound config service. The config is opened in
// ServiceStartup rather than here, so that constructing the service (for
// example in a test, or any tool that builds the service list) never creates
// a config file.
func NewConfigService() *ConfigService {
	return &ConfigService{}
}

// ServiceStartup is called by Wails when the app starts. It opens the config;
// a config that cannot be opened does not stop the app, the config bindings
// report the error instead.
func (s *ConfigService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	s.store, s.storeErr = config.Open(config.OSEnv())
	if s.storeErr != nil {
		if app := application.Get(); app != nil {
			app.Logger.Error("opening the config", "error", s.storeErr)
		}
	}
	return nil
}

// ConfigInfo is the config plus where it lives.
type ConfigInfo struct {
	Config config.Config `json:"config"`
	// Path is the config.yaml in use.
	Path string `json:"path"`
	// CachePath is cache.path resolved to an absolute path.
	CachePath string `json:"cachePath"`
}

func (s *ConfigService) configInfo(cfg config.Config) (ConfigInfo, error) {
	cachePath, err := s.store.CachePath()
	if err != nil {
		return ConfigInfo{}, err
	}
	return ConfigInfo{Config: cfg, Path: s.store.Path(), CachePath: cachePath}, nil
}

func (s *ConfigService) requireStore() error {
	if s.store == nil {
		return errors.Join(errors.New("the config could not be opened"), s.storeErr)
	}
	return nil
}

// GetConfig returns the current config.
func (s *ConfigService) GetConfig() (ConfigInfo, error) {
	if err := s.requireStore(); err != nil {
		return ConfigInfo{}, err
	}
	return s.configInfo(s.store.Config())
}

// SaveConfig validates and writes the config, and returns it as stored.
func (s *ConfigService) SaveConfig(cfg config.Config) (ConfigInfo, error) {
	if err := s.requireStore(); err != nil {
		return ConfigInfo{}, err
	}
	saved, err := s.store.Save(cfg)
	if err != nil {
		return ConfigInfo{}, err
	}
	return s.configInfo(saved)
}

// RestoreResult is the config after restoring the shipped ignore globs.
type RestoreResult struct {
	ConfigInfo
	// Added is how many shipped globs were missing and have been added.
	Added int `json:"added"`
}

// RestoreDefaultIgnoreGlobs merges any missing shipped default ignore globs
// back into the app settings and saves.
func (s *ConfigService) RestoreDefaultIgnoreGlobs() (RestoreResult, error) {
	if err := s.requireStore(); err != nil {
		return RestoreResult{}, err
	}
	saved, added, err := s.store.RestoreDefaultIgnoreGlobs()
	if err != nil {
		return RestoreResult{}, err
	}
	info, err := s.configInfo(saved)
	if err != nil {
		return RestoreResult{}, err
	}
	return RestoreResult{ConfigInfo: info, Added: added}, nil
}
