package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// FileName is the config file's name in every search folder.
	FileName = "config.yaml"
	homeDir  = ".greenlight"
	appDir   = "greenlight"
)

// Env abstracts the operating system lookups the search needs, so tests can
// point them at temporary folders and never touch the real home folder.
type Env struct {
	HomeDir       func() (string, error)
	UserConfigDir func() (string, error)
	Getenv        func(string) string
}

// OSEnv uses the real operating system.
func OSEnv() Env {
	return Env{HomeDir: os.UserHomeDir, UserConfigDir: os.UserConfigDir, Getenv: os.Getenv}
}

// SearchDirs returns the folders searched for config.yaml, in order:
// ~/.greenlight, $XDG_CONFIG_HOME/greenlight (only when the variable is set to
// an absolute path; the XDG Base Directory specification says a relative
// value is invalid and must be ignored),
// then os.UserConfigDir()/greenlight (%APPDATA%\greenlight on Windows).
// Folders that cannot be determined are skipped; duplicates are dropped.
func (e Env) SearchDirs() []string {
	var dirs []string
	if home, err := e.HomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, homeDir))
	}
	if xdg := e.Getenv("XDG_CONFIG_HOME"); xdg != "" && filepath.IsAbs(xdg) {
		dirs = append(dirs, filepath.Join(xdg, appDir))
	}
	if ucd, err := e.UserConfigDir(); err == nil && ucd != "" {
		dirs = append(dirs, filepath.Join(ucd, appDir))
	}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		d = filepath.Clean(d)
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// Find returns the first existing config.yaml in the search folders.
func (e Env) Find() (path string, found bool, err error) {
	for _, dir := range e.SearchDirs() {
		p := filepath.Join(dir, FileName)
		info, statErr := os.Stat(p)
		switch {
		case statErr == nil && info.Mode().IsRegular():
			return p, true, nil
		case statErr == nil, errors.Is(statErr, fs.ErrNotExist):
			continue
		default:
			return "", false, fmt.Errorf("checking %s: %w", p, statErr)
		}
	}
	return "", false, nil
}

// DefaultPath is where a new config is created: ~/.greenlight/config.yaml.
func (e Env) DefaultPath() (string, error) {
	home, err := e.HomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home folder: %w", err)
	}
	if home == "" {
		return "", errors.New("finding the home folder: it is empty")
	}
	return filepath.Join(home, homeDir, FileName), nil
}

// ExpandHome replaces a leading "~" (alone or followed by a path separator)
// with the home folder. Other paths, including "~user", are returned as they are.
func ExpandHome(p string, home func() (string, error)) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p, nil
	}
	h, err := home()
	if err != nil {
		return "", fmt.Errorf("expanding %q: %w", p, err)
	}
	if p == "~" {
		return h, nil
	}
	return filepath.Join(h, p[2:]), nil
}

// ResolveCachePath turns the config's cache.path into an absolute path: "~"
// expands to the home folder, an absolute path is used as it is, and a
// relative path resolves against the folder of the config file in use.
func ResolveCachePath(configPath, cachePath string, home func() (string, error)) (string, error) {
	if strings.TrimSpace(cachePath) == "" {
		cachePath = DefaultCachePath
	}
	p, err := ExpandHome(cachePath, home)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	return filepath.Join(filepath.Dir(configPath), p), nil
}
