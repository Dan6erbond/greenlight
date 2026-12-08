// Package config reads and writes Greenlight's config.yaml: the dashboards,
// the per-repo settings and the app settings.
//
// Viper reads the file. Writing goes through yaml directly instead of Viper's
// WriteConfig, because Viper lower-cases every key it writes, which would turn
// "defaultFilter" into "defaultfilter" in a file the user is meant to read.
package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

const (
	// MinRefreshIntervalMinutes is the lowest background refresh interval
	// allowed, to stay well inside the forges' rate limits.
	MinRefreshIntervalMinutes = 2
	// DefaultRefreshIntervalMinutes is the shipped background refresh interval.
	DefaultRefreshIntervalMinutes = 5
	// DefaultReadingPaceLinesPerHour feeds the time estimate.
	DefaultReadingPaceLinesPerHour = 300
	// DefaultCachePath is relative, so it resolves next to config.yaml.
	DefaultCachePath = "cache.db"
)

// DefaultIgnoreGlobs are the shipped ignore globs: files that inflate review
// counts without needing a human read. They are seeded into a new config and
// merged back by "restore shipped defaults".
//
// They use the .gitignore-style rules of core.IgnoreMatcher: a name without a
// slash matches at any depth, and a trailing "/" means a directory, so
// "dist/" ignores every dist directory in the repo, nested ones included.
// "dist/**" would instead be anchored at the repo root, because it contains a
// slash.
var DefaultIgnoreGlobs = []string{
	// Lockfiles.
	"package-lock.json",
	"npm-shrinkwrap.json",
	"pnpm-lock.yaml",
	"yarn.lock",
	"bun.lock",
	"bun.lockb",
	"deno.lock",
	"go.sum",
	"go.work.sum",
	"Cargo.lock",
	"poetry.lock",
	"uv.lock",
	"Pipfile.lock",
	"pdm.lock",
	"composer.lock",
	"Gemfile.lock",
	"Podfile.lock",
	"pubspec.lock",
	"mix.lock",
	"flake.lock",
	"packages.lock.json",
	"gradle.lockfile",
	// Minified, bundled and mapped output.
	"*.min.js",
	"*.min.css",
	"*.map",
	"dist/",
	"build/",
	"vendor/",
	// Snapshots and generated code.
	"*.snap",
	"__snapshots__/",
	"*.gen.go",
	"*.pb.go",
	"*_pb2.py",
	"*.pb.ts",
	"*.generated.*",
	"*.g.dart",
	"*.freezed.dart",
	"__generated__/",
	"generated/",
	"*.designer.cs",
}

// Config is the whole config.yaml.
type Config struct {
	Dashboards []Dashboard `json:"dashboards" mapstructure:"dashboards" yaml:"dashboards"`
	// Repos holds per-repo settings keyed by domain.RepoRef.Key(), for example
	// "github:github.com/owner/name".
	Repos    map[string]RepoSettings `json:"repos" mapstructure:"repos" yaml:"repos"`
	Settings Settings                `json:"settings" mapstructure:"settings" yaml:"settings"`
	Cache    CacheConfig             `json:"cache" mapstructure:"cache" yaml:"cache"`
}

// Dashboard is one pinned set of repos shown in one mode.
type Dashboard struct {
	ID              string               `json:"id" mapstructure:"id" yaml:"id"`
	Name            string               `json:"name" mapstructure:"name" yaml:"name"`
	Mode            domain.DashboardMode `json:"mode" mapstructure:"mode" yaml:"mode"`
	Repos           []domain.RepoRef     `json:"repos" mapstructure:"repos" yaml:"repos"`
	DefaultFilter   domain.Filter        `json:"defaultFilter" mapstructure:"defaultFilter" yaml:"defaultFilter"`
	ShowDrafts      bool                 `json:"showDrafts" mapstructure:"showDrafts" yaml:"showDrafts"`
	ExcludedAuthors []string             `json:"excludedAuthors" mapstructure:"excludedAuthors" yaml:"excludedAuthors"`
}

// RepoSettings applies to a repo on every dashboard that pins it.
type RepoSettings struct {
	IgnoreGlobs []string `json:"ignoreGlobs" mapstructure:"ignoreGlobs" yaml:"ignoreGlobs"`
}

// Settings are the app-wide settings.
type Settings struct {
	IgnoreGlobs             []string `json:"ignoreGlobs" mapstructure:"ignoreGlobs" yaml:"ignoreGlobs"`
	ReadingPaceLinesPerHour int      `json:"readingPaceLinesPerHour" mapstructure:"readingPaceLinesPerHour" yaml:"readingPaceLinesPerHour"`
	RefreshIntervalMinutes  int      `json:"refreshIntervalMinutes" mapstructure:"refreshIntervalMinutes" yaml:"refreshIntervalMinutes"`
}

// CacheConfig locates the SQLite cache.
type CacheConfig struct {
	// Path is resolved by ResolveCachePath: relative to the config file's
	// folder, "~" expanded to the home folder, absolute as it is.
	Path string `json:"path" mapstructure:"path" yaml:"path"`
}

// Defaults returns the config written on first run.
func Defaults() Config {
	return Config{
		Dashboards: []Dashboard{},
		Repos:      map[string]RepoSettings{},
		Settings: Settings{
			IgnoreGlobs:             slices.Clone(DefaultIgnoreGlobs),
			ReadingPaceLinesPerHour: DefaultReadingPaceLinesPerHour,
			RefreshIntervalMinutes:  DefaultRefreshIntervalMinutes,
		},
		Cache: CacheConfig{Path: DefaultCachePath},
	}
}

// MergeDefaultIgnoreGlobs appends every shipped default glob missing from
// globs, keeping the user's order and additions. It returns the merged list
// and how many globs were added.
func MergeDefaultIgnoreGlobs(globs []string) ([]string, int) {
	merged := slices.Clone(globs)
	if merged == nil {
		merged = []string{}
	}
	added := 0
	for _, g := range DefaultIgnoreGlobs {
		if !slices.Contains(merged, g) {
			merged = append(merged, g)
			added++
		}
	}
	return merged, added
}

// Normalize fills missing values with defaults, clamps the refresh interval
// to its minimum, lower-cases repo keys and turns nil slices and maps into
// empty ones, so the frontend never sees null where it expects a list.
func (c *Config) Normalize() {
	if c.Dashboards == nil {
		c.Dashboards = []Dashboard{}
	}
	for i := range c.Dashboards {
		d := &c.Dashboards[i]
		if d.Mode == "" {
			d.Mode = domain.ModeReviewing
		}
		if d.DefaultFilter == "" {
			d.DefaultFilter = domain.FilterNeedsMyReview
		}
		if d.Repos == nil {
			d.Repos = []domain.RepoRef{}
		}
		if d.ExcludedAuthors == nil {
			d.ExcludedAuthors = []string{}
		}
	}
	repos := make(map[string]RepoSettings, len(c.Repos))
	for k, v := range c.Repos {
		if v.IgnoreGlobs == nil {
			v.IgnoreGlobs = []string{}
		}
		repos[strings.ToLower(k)] = v
	}
	c.Repos = repos
	if c.Settings.IgnoreGlobs == nil {
		c.Settings.IgnoreGlobs = []string{}
	}
	if c.Settings.ReadingPaceLinesPerHour <= 0 {
		c.Settings.ReadingPaceLinesPerHour = DefaultReadingPaceLinesPerHour
	}
	if c.Settings.RefreshIntervalMinutes < MinRefreshIntervalMinutes {
		c.Settings.RefreshIntervalMinutes = MinRefreshIntervalMinutes
	}
	if strings.TrimSpace(c.Cache.Path) == "" {
		c.Cache.Path = DefaultCachePath
	}
}

// Validate reports the problems Normalize cannot fix: unknown enum values,
// missing or duplicate dashboard ids, and incomplete repo references.
func (c Config) Validate() error {
	var errs []error
	seen := map[string]bool{}
	for i, d := range c.Dashboards {
		label := fmt.Sprintf("dashboard %q", d.Name)
		if d.ID == "" {
			errs = append(errs, fmt.Errorf("dashboard number %d has no id", i+1))
		} else if seen[d.ID] {
			errs = append(errs, fmt.Errorf("dashboard id %q is used twice", d.ID))
		}
		seen[d.ID] = true
		if strings.TrimSpace(d.Name) == "" {
			errs = append(errs, fmt.Errorf("dashboard %q has no name", d.ID))
		}
		if !d.Mode.Valid() {
			errs = append(errs, fmt.Errorf("%s has an unknown mode %q", label, d.Mode))
		}
		if !d.DefaultFilter.Valid() {
			errs = append(errs, fmt.Errorf("%s has an unknown default filter %q", label, d.DefaultFilter))
		}
		for _, r := range d.Repos {
			if !r.Provider.Valid() || r.Host == "" || r.Account == "" || r.FullPath == "" {
				errs = append(errs, fmt.Errorf("%s pins an incomplete repo %+v", label, r))
			}
		}
	}
	return errors.Join(errs...)
}

// Clone returns a deep copy, so callers cannot mutate a store's state.
func (c Config) Clone() Config {
	out := c
	out.Dashboards = make([]Dashboard, len(c.Dashboards))
	for i, d := range c.Dashboards {
		d.Repos = slices.Clone(d.Repos)
		d.ExcludedAuthors = slices.Clone(d.ExcludedAuthors)
		out.Dashboards[i] = d
	}
	out.Repos = make(map[string]RepoSettings, len(c.Repos))
	for k, v := range maps.All(c.Repos) {
		out.Repos[k] = RepoSettings{IgnoreGlobs: slices.Clone(v.IgnoreGlobs)}
	}
	out.Settings.IgnoreGlobs = slices.Clone(c.Settings.IgnoreGlobs)
	return out
}
