package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

// keyDelimiter replaces Viper's default "." so repo keys such as
// "github:github.com/owner/name" are not split into nested maps.
const keyDelimiter = "::"

const fileHeader = "# Greenlight configuration. The app rewrites this file when you change\n" +
	"# settings in it, so comments here are not kept.\n"

// Store owns the config file in use and its parsed contents. It is safe for
// concurrent use.
type Store struct {
	mu      sync.RWMutex
	env     Env
	path    string
	created bool
	cfg     Config
}

// Open finds config.yaml in the search folders, creates
// ~/.greenlight/config.yaml with the defaults when none exists, and loads it.
func Open(env Env) (*Store, error) {
	path, found, err := env.Find()
	if err != nil {
		return nil, err
	}
	created := false
	if !found {
		if path, err = env.DefaultPath(); err != nil {
			return nil, err
		}
		if err := Write(path, Defaults()); err != nil {
			return nil, err
		}
		created = true
	}
	cfg, err := Load(path)
	if err != nil {
		return nil, err
	}
	return &Store{env: env, path: path, created: created, cfg: cfg}, nil
}

// Load reads and normalizes a config file through Viper. Values missing from
// the file fall back to Defaults.
func Load(path string) (Config, error) {
	v := viper.NewWithOptions(viper.KeyDelimiter(keyDelimiter))
	v.SetConfigFile(path)
	v.SetConfigType("yaml")
	if err := v.ReadInConfig(); err != nil {
		return Config{}, fmt.Errorf("reading %s: %w", path, err)
	}
	// Decode into an empty config rather than into Defaults(): mapstructure
	// reuses a non-nil slice and would keep trailing default entries when the
	// file's list is shorter.
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return Config{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	def := Defaults()
	if !v.IsSet("settings" + keyDelimiter + "ignoreGlobs") {
		cfg.Settings.IgnoreGlobs = def.Settings.IgnoreGlobs
	}
	if !v.IsSet("settings" + keyDelimiter + "readingPaceLinesPerHour") {
		cfg.Settings.ReadingPaceLinesPerHour = def.Settings.ReadingPaceLinesPerHour
	}
	if !v.IsSet("settings" + keyDelimiter + "refreshIntervalMinutes") {
		cfg.Settings.RefreshIntervalMinutes = def.Settings.RefreshIntervalMinutes
	}
	cfg.Normalize()
	return cfg, nil
}

// Write stores cfg at path as YAML with camelCase keys, creating the folder
// if needed. It writes a temporary file and renames it, so a crash never
// leaves a half-written config. When path is a symlink, the file it points
// to is written and the link is kept.
func Write(path string, cfg Config) error {
	cfg.Normalize()
	var buf bytes.Buffer
	buf.WriteString(fileHeader)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return fmt.Errorf("encoding the config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("encoding the config: %w", err)
	}
	path, err := resolveSymlinks(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return fmt.Errorf("writing the config: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return fmt.Errorf("writing the config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing the config: %w", err)
	}
	if err := renameWithRetry(tmp.Name(), path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

// resolveSymlinks follows path to the file it finally points to, so the
// atomic rename replaces that file instead of the link. A path that does not
// exist yet is returned as it is.
func resolveSymlinks(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	switch {
	case err == nil:
		return resolved, nil
	case errors.Is(err, fs.ErrNotExist):
		return path, nil
	default:
		return "", fmt.Errorf("resolving %s: %w", path, err)
	}
}

// Path is the config file in use.
func (s *Store) Path() string { return s.path }

// Created reports whether Open created the file because none existed.
func (s *Store) Created() bool { return s.created }

// Config returns a copy of the current config.
func (s *Store) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Clone()
}

// Settings returns a copy of the app settings.
func (s *Store) Settings() Settings { return s.Config().Settings }

// Dashboards returns a copy of the dashboards.
func (s *Store) Dashboards() []Dashboard { return s.Config().Dashboards }

// Dashboard returns the dashboard with the given id.
func (s *Store) Dashboard(id string) (Dashboard, bool) {
	for _, d := range s.Dashboards() {
		if d.ID == id {
			return d, true
		}
	}
	return Dashboard{}, false
}

// RepoSettings returns the settings for a repo key; the zero value if none.
func (s *Store) RepoSettings(key string) RepoSettings {
	return s.Config().Repos[key]
}

// Save validates cfg, writes it to the file in use and makes it current. It
// returns the normalized config as stored.
func (s *Store) Save(cfg Config) (Config, error) {
	cfg = cfg.Clone()
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("the config is not valid: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := Write(s.path, cfg); err != nil {
		return Config{}, err
	}
	s.cfg = cfg
	return cfg.Clone(), nil
}

// RestoreDefaultIgnoreGlobs merges the shipped default globs missing from the
// app settings back in and saves. It returns the saved config and how many
// globs were added.
func (s *Store) RestoreDefaultIgnoreGlobs() (Config, int, error) {
	cfg := s.Config()
	var added int
	cfg.Settings.IgnoreGlobs, added = MergeDefaultIgnoreGlobs(cfg.Settings.IgnoreGlobs)
	saved, err := s.Save(cfg)
	return saved, added, err
}

// CachePath resolves cache.path against the config file in use.
func (s *Store) CachePath() (string, error) {
	return ResolveCachePath(s.path, s.Config().Cache.Path, s.env.HomeDir)
}
