package store

import (
	"errors"
	"fmt"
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
)

// ErrNotFound is returned when a dashboard does not exist.
var ErrNotFound = errors.New("not found")

// ValidationError reports input the store refused before writing anything.
// Its message lists every problem found, in plain words.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "the settings are not valid: " + strings.Join(e.Problems, "; ")
}

// problems collects validation messages and turns them into one error.
type problems []string

func (p *problems) add(format string, args ...any) { *p = append(*p, fmt.Sprintf(format, args...)) }

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return &ValidationError{Problems: slices.Clone(p)}
}

// AppSettings are the app-wide settings.
type AppSettings struct {
	ReadingPaceLinesPerHour int `json:"readingPaceLinesPerHour" yaml:"readingPaceLinesPerHour"`
	// RefreshIntervalMinutes is the background refresh interval, at least
	// MinRefreshIntervalMinutes.
	RefreshIntervalMinutes int `json:"refreshIntervalMinutes" yaml:"refreshIntervalMinutes"`
	// IgnoreGlobs are the app-wide ignore globs, in order.
	IgnoreGlobs []string `json:"ignoreGlobs" yaml:"ignoreGlobs"`
}

// Provider is a provider kind and whether it is enabled. The kind is an open
// identifier such as "github" or "gitlab".
type Provider struct {
	Kind    string `json:"kind" yaml:"kind"`
	Enabled bool   `json:"enabled" yaml:"enabled"`
}

// PinnedRepo is one repo a dashboard pins, read through one account.
type PinnedRepo struct {
	ProviderKind string `json:"providerKind" yaml:"providerKind"`
	ServerHost   string `json:"serverHost" yaml:"serverHost"`
	AccountLogin string `json:"accountLogin" yaml:"accountLogin"`
	// RepoFullPath is "owner/name" on GitHub and the full project path on GitLab.
	RepoFullPath string `json:"repoFullPath" yaml:"repoFullPath"`
}

// Dashboard is one dashboard as stored.
type Dashboard struct {
	ID            int64                `json:"id" yaml:"id,omitempty"`
	Name          string               `json:"name" yaml:"name"`
	Mode          domain.DashboardMode `json:"mode" yaml:"mode"`
	DefaultFilter domain.Filter        `json:"defaultFilter" yaml:"defaultFilter"`
	DefaultSort   domain.Sort          `json:"defaultSort" yaml:"defaultSort"`
	ShowDrafts    bool                 `json:"showDrafts" yaml:"showDrafts"`
	// Position orders the dashboards in the sidebar, 0 first.
	Position        int          `json:"position" yaml:"-"`
	Repos           []PinnedRepo `json:"repos" yaml:"repos"`
	ExcludedAuthors []string     `json:"excludedAuthors" yaml:"excludedAuthors"`
}

// DashboardInput is what creating or updating a dashboard takes.
type DashboardInput struct {
	Name string               `json:"name"`
	Mode domain.DashboardMode `json:"mode"`
	// DefaultFilter defaults to "needs_my_review" when empty.
	DefaultFilter domain.Filter `json:"defaultFilter"`
	// DefaultSort defaults to the mode's default sort when empty.
	DefaultSort domain.Sort `json:"defaultSort"`
	// ShowDrafts defaults to the mode's default when nil: on for "My PRs",
	// off for "Reviewing".
	ShowDrafts      *bool        `json:"showDrafts"`
	Repos           []PinnedRepo `json:"repos"`
	ExcludedAuthors []string     `json:"excludedAuthors"`
}

// RepoKey identifies a repo for its settings. Host and path compare
// case-insensitively; the provider kind is stored lower-cased.
type RepoKey struct {
	ProviderKind string `json:"providerKind" yaml:"providerKind"`
	ServerHost   string `json:"serverHost" yaml:"serverHost"`
	RepoFullPath string `json:"repoFullPath" yaml:"repoFullPath"`
}

// RepoSettings apply to a repo on every dashboard that pins it.
type RepoSettings struct {
	RepoKey `yaml:",inline"`
	// IgnoreGlobs are the repo's own ignore globs, in order.
	IgnoreGlobs []string `json:"ignoreGlobs" yaml:"ignoreGlobs"`
	// RequiredApprovals is "Required approvals": nil means automatic (follow
	// the forge), a number (zero included) overrides it.
	RequiredApprovals *int `json:"requiredApprovals" yaml:"requiredApprovals"`
}

// isDefault reports whether the settings equal those of a repo without a row.
func (r RepoSettings) isDefault() bool {
	return len(r.IgnoreGlobs) == 0 && r.RequiredApprovals == nil
}

// DefaultSortFor is the default sort of a mode.
func DefaultSortFor(mode domain.DashboardMode) domain.Sort {
	if mode == domain.ModeMyPRs {
		return domain.SortNeedsMyAction
	}
	return domain.SortQuickWins
}

// DefaultShowDraftsFor is whether a new dashboard of a mode shows drafts: on
// for "My PRs", where drafts are your own work in progress, off for "Reviewing".
func DefaultShowDraftsFor(mode domain.DashboardMode) bool {
	return mode == domain.ModeMyPRs
}

// sortFitsMode reports whether a sort belongs to a mode: "Quick wins" and
// "Waiting longest" to "Reviewing", "Needs my action" to "My PRs".
func sortFitsMode(s domain.Sort, mode domain.DashboardMode) bool {
	switch mode {
	case domain.ModeReviewing:
		return s == domain.SortQuickWins || s == domain.SortWaitingLongest
	case domain.ModeMyPRs:
		return s == domain.SortNeedsMyAction
	}
	return false
}

// normalizeKind trims and lower-cases a provider kind.
func normalizeKind(kind string) string { return strings.ToLower(strings.TrimSpace(kind)) }

// normalizeGlobs trims every glob and reports empty and duplicate ones.
func normalizeGlobs(p *problems, globs []string, label string) []string {
	out := make([]string, 0, len(globs))
	for _, g := range globs {
		g = strings.TrimSpace(g)
		switch {
		case g == "":
			p.add("%s contain an empty glob", label)
		case slices.Contains(out, g):
			p.add("%s contain %q twice", label, g)
		default:
			out = append(out, g)
		}
	}
	return out
}

// normalizeAppSettings checks app settings and returns them trimmed.
func normalizeAppSettings(in AppSettings) (AppSettings, error) {
	var p problems
	if in.ReadingPaceLinesPerHour <= 0 {
		p.add("the reading pace must be more than 0 lines per hour, not %d", in.ReadingPaceLinesPerHour)
	}
	if in.RefreshIntervalMinutes < MinRefreshIntervalMinutes {
		p.add("the refresh interval must be at least %d minutes, not %d", MinRefreshIntervalMinutes, in.RefreshIntervalMinutes)
	}
	in.IgnoreGlobs = normalizeGlobs(&p, in.IgnoreGlobs, "the app-wide ignore globs")
	return in, p.err()
}

// normalizeDashboard checks a dashboard's input, fills the mode defaults and
// returns it trimmed. label names the dashboard in messages.
func normalizeDashboard(in DashboardInput) (DashboardInput, error) {
	var p problems
	in.Name = strings.TrimSpace(in.Name)
	label := fmt.Sprintf("the dashboard %q", in.Name)
	if in.Name == "" {
		p.add("a dashboard needs a name")
		label = "the dashboard without a name"
	}
	if !in.Mode.Valid() {
		p.add("%s has an unknown mode %q", label, in.Mode)
	}
	if in.DefaultFilter == "" {
		in.DefaultFilter = domain.FilterNeedsMyReview
	}
	if !in.DefaultFilter.Valid() {
		p.add("%s has an unknown default filter %q", label, in.DefaultFilter)
	}
	if in.DefaultSort == "" {
		in.DefaultSort = DefaultSortFor(in.Mode)
	}
	if !in.DefaultSort.Valid() {
		p.add("%s has an unknown default sort %q", label, in.DefaultSort)
	} else if in.Mode.Valid() && !sortFitsMode(in.DefaultSort, in.Mode) {
		p.add("%s cannot sort by %q in mode %q", label, in.DefaultSort, in.Mode)
	}
	if in.ShowDrafts == nil {
		v := DefaultShowDraftsFor(in.Mode)
		in.ShowDrafts = &v
	}

	repos := make([]PinnedRepo, 0, len(in.Repos))
	seen := map[string]bool{}
	for _, r := range in.Repos {
		r.ProviderKind = normalizeKind(r.ProviderKind)
		r.ServerHost = strings.TrimSpace(r.ServerHost)
		r.AccountLogin = strings.TrimSpace(r.AccountLogin)
		r.RepoFullPath = strings.Trim(strings.TrimSpace(r.RepoFullPath), "/")
		if r.ProviderKind == "" || r.ServerHost == "" || r.AccountLogin == "" || r.RepoFullPath == "" {
			p.add("%s pins a repo without provider, server, account or path (%s %s %s %s)",
				label, r.ProviderKind, r.ServerHost, r.AccountLogin, r.RepoFullPath)
			continue
		}
		key := strings.ToLower(r.ProviderKind + ":" + r.ServerHost + "/" + r.RepoFullPath)
		if seen[key] {
			p.add("%s pins %s on %s twice", label, r.RepoFullPath, r.ServerHost)
			continue
		}
		seen[key] = true
		repos = append(repos, r)
	}
	in.Repos = repos

	authors := make([]string, 0, len(in.ExcludedAuthors))
	for _, a := range in.ExcludedAuthors {
		a = strings.TrimSpace(a)
		switch {
		case a == "":
			p.add("%s excludes an empty author", label)
		case slices.ContainsFunc(authors, func(b string) bool { return strings.EqualFold(a, b) }):
			p.add("%s excludes %q twice", label, a)
		default:
			authors = append(authors, a)
		}
	}
	in.ExcludedAuthors = authors
	return in, p.err()
}

// normalizeRepoKey trims a repo key and lower-cases its provider kind.
func normalizeRepoKey(p *problems, k RepoKey) RepoKey {
	k.ProviderKind = normalizeKind(k.ProviderKind)
	k.ServerHost = strings.TrimSpace(k.ServerHost)
	k.RepoFullPath = strings.Trim(strings.TrimSpace(k.RepoFullPath), "/")
	if k.ProviderKind == "" || k.ServerHost == "" || k.RepoFullPath == "" {
		p.add("repo settings need a provider, a server and a repo path (got %q %q %q)", k.ProviderKind, k.ServerHost, k.RepoFullPath)
	}
	return k
}

// normalizeRepoSettings checks repo settings and returns them trimmed.
func normalizeRepoSettings(in RepoSettings) (RepoSettings, error) {
	var p problems
	in.RepoKey = normalizeRepoKey(&p, in.RepoKey)
	in.IgnoreGlobs = normalizeGlobs(&p, in.IgnoreGlobs, fmt.Sprintf("the ignore globs of %s", in.RepoFullPath))
	if in.RequiredApprovals != nil && *in.RequiredApprovals < 0 {
		p.add("the required approvals of %s cannot be negative", in.RepoFullPath)
	}
	return in, p.err()
}
