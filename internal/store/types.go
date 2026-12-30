package store

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

const (
	// MinRefreshIntervalMinutes is the lowest background refresh interval
	// allowed, to stay well inside the forges' rate limits.
	MinRefreshIntervalMinutes = 2
	// MaxRefreshIntervalMinutes is the highest background refresh interval
	// allowed: once a day.
	MaxRefreshIntervalMinutes = 1440
	// DefaultRefreshIntervalMinutes is the shipped background refresh interval.
	DefaultRefreshIntervalMinutes = 5
	// DefaultReadingPaceLinesPerHour feeds the time estimate.
	DefaultReadingPaceLinesPerHour = 300
	// MaxReadingPaceLinesPerHour is the highest reading pace allowed.
	MaxReadingPaceLinesPerHour = 100_000
)

// Upper limits on what the store accepts, so a hand-edited or wrong import
// file cannot make validation or the write take long.
const (
	// MaxGlobs is the most ignore globs in one list (the app-wide globs or
	// one repo's globs).
	MaxGlobs = 1000
	// MaxPinnedRepos is the most repos one dashboard pins.
	MaxPinnedRepos = 500
	// MaxDashboards is the most dashboards.
	MaxDashboards = 200
	// MaxExcludedAuthors is the most excluded authors on one dashboard.
	MaxExcludedAuthors = 200
	// MaxStringLength is the most characters in any one name, glob, host,
	// login or path.
	MaxStringLength = 1000
	// maxListedProblems is how many problems a ValidationError lists before
	// it only counts the rest.
	maxListedProblems = 20
)

// Theme is the app's colour theme.
type Theme string

const (
	// ThemeSystem follows the operating system's light or dark setting.
	ThemeSystem Theme = "system"
	// ThemeLight is always light.
	ThemeLight Theme = "light"
	// ThemeDark is always dark.
	ThemeDark Theme = "dark"
)

// Valid reports whether t is a known theme.
func (t Theme) Valid() bool {
	return t == ThemeSystem || t == ThemeLight || t == ThemeDark
}

// ErrNotFound is returned when a dashboard does not exist.
var ErrNotFound = errors.New("not found")

// ValidationError reports input the store refused before writing anything.
// Its message lists the problems found, in plain words: the first twenty of
// them, and how many more there are.
type ValidationError struct {
	// Problems are the problems listed, at most twenty.
	Problems []string
	// More is how many further problems were found but not listed.
	More int
}

func (e *ValidationError) Error() string {
	msg := "the settings are not valid: " + strings.Join(e.Problems, "; ")
	if e.More > 0 {
		msg += fmt.Sprintf("; and %d more", e.More)
	}
	return msg
}

// problems collects validation messages, up to maxListedProblems, counts the
// rest and turns them into one error.
type problems struct {
	list []string
	more int
}

func (p *problems) add(format string, args ...any) {
	if len(p.list) >= maxListedProblems {
		p.more++
		return
	}
	p.list = append(p.list, fmt.Sprintf(format, args...))
}

func (p *problems) err() error {
	if len(p.list) == 0 {
		return nil
	}
	return &ValidationError{Problems: p.list, More: p.more}
}

// addErr merges the problems of a ValidationError, or the text of any other
// error.
func (p *problems) addErr(err error) {
	if err == nil {
		return
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		p.add("%s", err.Error())
		return
	}
	for _, msg := range ve.Problems {
		p.add("%s", msg)
	}
	p.more += ve.More
}

// tooMany reports, and records as a problem, a list longer than limit. The
// caller then skips checking its entries one by one.
func (p *problems) tooMany(n, limit int, what string) bool {
	if n <= limit {
		return false
	}
	p.add("%s has %d entries, but at most %d are allowed", what, n, limit)
	return true
}

// tooLong reports, and records as a problem, a string longer than
// MaxStringLength characters.
func (p *problems) tooLong(s, what string) bool {
	if len(s) <= MaxStringLength || utf8.RuneCountInString(s) <= MaxStringLength {
		return false
	}
	p.add("%s is longer than %d characters", what, MaxStringLength)
	return true
}

// AppSettings are the app-wide settings.
type AppSettings struct {
	// ReadingPaceLinesPerHour feeds the time estimate, between 1 and
	// MaxReadingPaceLinesPerHour.
	ReadingPaceLinesPerHour int `json:"readingPaceLinesPerHour" yaml:"readingPaceLinesPerHour"`
	// RefreshIntervalMinutes is the background refresh interval, between
	// MinRefreshIntervalMinutes and MaxRefreshIntervalMinutes.
	RefreshIntervalMinutes int `json:"refreshIntervalMinutes" yaml:"refreshIntervalMinutes"`
	// Theme is the colour theme: "system" (the default), "light" or "dark".
	// An empty theme is saved as "system".
	Theme Theme `json:"theme" yaml:"theme"`
	// IgnoreGlobs are the app-wide ignore globs, in order.
	IgnoreGlobs []string `json:"ignoreGlobs" yaml:"ignoreGlobs"`
	// Categories are the app-wide file categories, in order.
	Categories []Category `json:"categories" yaml:"categories"`
}

// Provider is a provider kind and whether it is enabled. The kind is an open
// identifier such as "github" or "gitlab".
type Provider struct {
	Kind    string `json:"kind" yaml:"kind"`
	Enabled bool   `json:"enabled" yaml:"enabled"`
}

// Server is one server of a provider kind, such as github.com or a GitLab
// instance. Servers are discovered at runtime; the store records every server
// a pinned repo or a repo setting uses.
type Server struct {
	ProviderKind string `json:"providerKind" yaml:"providerKind"`
	Host         string `json:"host" yaml:"host"`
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
	// Categories are the dashboard's own file categories, added to the
	// app-wide ones.
	Categories []Category `json:"categories" yaml:"categories"`
	// OtherMode is what the dashboard opens with in the mode it is not in,
	// kept for when its mode changes.
	OtherMode ModeView `json:"otherMode" yaml:"otherMode"`
}

// ModeView is the filter, sort and drafts choice of one mode.
type ModeView struct {
	Filter     domain.Filter `json:"filter" yaml:"filter"`
	Sort       domain.Sort   `json:"sort" yaml:"sort"`
	ShowDrafts bool          `json:"showDrafts" yaml:"showDrafts"`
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
	Categories      []Category   `json:"categories"`
	// OtherMode is what the dashboard opens with in the mode it is not in;
	// without a sort it takes that mode's defaults.
	OtherMode ModeView `json:"otherMode"`
}

// DashboardView is the filter, sort and drafts setting a dashboard opens
// with, as the dashboard page saves them on each change. Empty values keep
// the stored ones.
type DashboardView struct {
	DefaultFilter domain.Filter `json:"defaultFilter"`
	DefaultSort   domain.Sort   `json:"defaultSort"`
	ShowDrafts    *bool         `json:"showDrafts"`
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
	// Categories are the repo's own file categories, added to the app-wide
	// and dashboard ones; the repo's win when a file matches several.
	Categories []Category `json:"categories" yaml:"categories"`
}

// isDefault reports whether the settings equal those of a repo without a row.
func (r RepoSettings) isDefault() bool {
	return len(r.IgnoreGlobs) == 0 && r.RequiredApprovals == nil && len(r.Categories) == 0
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

// otherMode is the mode a dashboard or repo page in mode is not in.
func otherMode(mode domain.DashboardMode) domain.DashboardMode {
	if mode == domain.ModeMyPRs {
		return domain.ModeReviewing
	}
	return domain.ModeMyPRs
}

// defaultModeView is what a mode opens with before anything was chosen.
func defaultModeView(mode domain.DashboardMode) ModeView {
	return ModeView{
		Filter: domain.FilterNeedsMyReview, Sort: DefaultSortFor(mode), ShowDrafts: DefaultShowDraftsFor(mode),
	}
}

// normalizeOtherMode checks the choices kept for the mode that label (in
// mode) is not in. Choices without a sort were never made (an older export
// file leaves them out), so they become that mode's defaults. In "My PRs"
// they take filter, the current one: only "Reviewing" has a filter, so an
// older file's was chosen there.
func normalizeOtherMode(p *problems, v ModeView, mode domain.DashboardMode, filter domain.Filter, label string) ModeView {
	if v.Sort == "" {
		v = defaultModeView(otherMode(mode))
		if mode == domain.ModeMyPRs {
			v.Filter = filter
		}
		return v
	}
	if !v.Filter.Valid() {
		p.add("%s has an unknown filter %q for its other mode", label, v.Filter)
	}
	if mode.Valid() && !sortFitsMode(v.Sort, otherMode(mode)) {
		p.add("%s cannot sort by %q in mode %q", label, v.Sort, otherMode(mode))
	}
	return v
}

// sortFitsMode reports whether a sort belongs to a mode (see
// domain.Sort.FitsMode).
func sortFitsMode(s domain.Sort, mode domain.DashboardMode) bool {
	return s.FitsMode(mode)
}

// normalizeKind trims and lower-cases a provider kind.
func normalizeKind(kind string) string { return strings.ToLower(strings.TrimSpace(kind)) }

// repoKeyString is a repo's identity for duplicate checks: provider kind,
// host and path, ignoring case like the database does.
func repoKeyString(kind, host, path string) string {
	return strings.ToLower(kind + "\x00" + host + "\x00" + path)
}

// normalizeGlobs trims every glob and reports empty, too long and duplicate
// ones, and a list longer than MaxGlobs.
func normalizeGlobs(p *problems, globs []string, label string) []string {
	if p.tooMany(len(globs), MaxGlobs, label) {
		return nil
	}
	out := make([]string, 0, len(globs))
	seen := make(map[string]bool, len(globs))
	for _, g := range globs {
		g = strings.TrimSpace(g)
		switch {
		case g == "":
			p.add("%s contain an empty glob", label)
		case p.tooLong(g, "a glob in "+label):
		case seen[g]:
			p.add("%s contain %q twice", label, g)
		default:
			seen[g] = true
			out = append(out, g)
		}
	}
	return out
}

// normalizeAppSettings checks app settings and returns them trimmed, with an
// empty theme set to "system".
func normalizeAppSettings(in AppSettings) (AppSettings, error) {
	var p problems
	if in.ReadingPaceLinesPerHour <= 0 {
		p.add("the reading pace must be more than 0 lines per hour, not %d", in.ReadingPaceLinesPerHour)
	} else if in.ReadingPaceLinesPerHour > MaxReadingPaceLinesPerHour {
		p.add("the reading pace must be at most %d lines per hour, not %d", MaxReadingPaceLinesPerHour, in.ReadingPaceLinesPerHour)
	}
	if in.RefreshIntervalMinutes < MinRefreshIntervalMinutes {
		p.add("the refresh interval must be at least %d minutes, not %d", MinRefreshIntervalMinutes, in.RefreshIntervalMinutes)
	} else if in.RefreshIntervalMinutes > MaxRefreshIntervalMinutes {
		p.add("the refresh interval must be at most %d minutes (one day), not %d", MaxRefreshIntervalMinutes, in.RefreshIntervalMinutes)
	}
	if in.Theme == "" {
		in.Theme = ThemeSystem
	}
	if !in.Theme.Valid() {
		p.add("the theme must be %q, %q or %q, not %q", ThemeSystem, ThemeLight, ThemeDark, in.Theme)
	}
	in.IgnoreGlobs = normalizeGlobs(&p, in.IgnoreGlobs, "the app-wide ignore globs")
	in.Categories = normalizeCategories(&p, in.Categories, "the app settings")
	return in, p.err()
}

// normalizeDashboard checks a dashboard's input, fills the mode defaults and
// returns it trimmed.
func normalizeDashboard(in DashboardInput) (DashboardInput, error) {
	var p problems
	in.Name = strings.TrimSpace(in.Name)
	label := fmt.Sprintf("the dashboard %q", in.Name)
	if in.Name == "" {
		p.add("a dashboard needs a name")
		label = "the dashboard without a name"
	} else if p.tooLong(in.Name, "a dashboard name") {
		label = "the dashboard with the too long name"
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
	in.Repos = normalizePinnedRepos(&p, in.Repos, label)
	in.ExcludedAuthors = normalizeAuthors(&p, in.ExcludedAuthors, label)
	in.Categories = normalizeCategories(&p, in.Categories, label)
	in.OtherMode = normalizeOtherMode(&p, in.OtherMode, in.Mode, in.DefaultFilter, label)
	return in, p.err()
}

// normalizePinnedRepos trims a dashboard's pinned repos and reports
// incomplete, too long and duplicate ones, and more than MaxPinnedRepos.
func normalizePinnedRepos(p *problems, in []PinnedRepo, label string) []PinnedRepo {
	if p.tooMany(len(in), MaxPinnedRepos, "the pinned repos of "+label) {
		return nil
	}
	repos := make([]PinnedRepo, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, r := range in {
		r.ProviderKind = normalizeKind(r.ProviderKind)
		r.ServerHost = strings.TrimSpace(r.ServerHost)
		r.AccountLogin = strings.TrimSpace(r.AccountLogin)
		r.RepoFullPath = strings.Trim(strings.TrimSpace(r.RepoFullPath), "/")
		if r.ProviderKind == "" || r.ServerHost == "" || r.AccountLogin == "" || r.RepoFullPath == "" {
			p.add("%s pins a repo without provider, server, account or path (%s %s %s %s)",
				label, r.ProviderKind, r.ServerHost, r.AccountLogin, r.RepoFullPath)
			continue
		}
		if p.tooLong(r.ProviderKind, "a pinned repo's provider kind on "+label) ||
			p.tooLong(r.ServerHost, "a pinned repo's server on "+label) ||
			p.tooLong(r.AccountLogin, "a pinned repo's account on "+label) ||
			p.tooLong(r.RepoFullPath, "a pinned repo's path on "+label) {
			continue
		}
		key := repoKeyString(r.ProviderKind, r.ServerHost, r.RepoFullPath)
		if seen[key] {
			p.add("%s pins %s on %s twice", label, r.RepoFullPath, r.ServerHost)
			continue
		}
		seen[key] = true
		repos = append(repos, r)
	}
	return repos
}

// normalizeAuthors trims a dashboard's excluded authors and reports empty,
// too long and duplicate ones (ignoring case), and more than
// MaxExcludedAuthors.
func normalizeAuthors(p *problems, in []string, label string) []string {
	if p.tooMany(len(in), MaxExcludedAuthors, "the excluded authors of "+label) {
		return nil
	}
	authors := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, a := range in {
		a = strings.TrimSpace(a)
		key := strings.ToLower(a)
		switch {
		case a == "":
			p.add("%s excludes an empty author", label)
		case p.tooLong(a, "an excluded author of "+label):
		case seen[key]:
			p.add("%s excludes %q twice", label, a)
		default:
			seen[key] = true
			authors = append(authors, a)
		}
	}
	return authors
}

// normalizeServer trims a server and lower-cases its provider kind.
func normalizeServer(p *problems, s Server) Server {
	s.ProviderKind = normalizeKind(s.ProviderKind)
	s.Host = strings.TrimSpace(s.Host)
	if s.ProviderKind == "" || s.Host == "" {
		p.add("a server needs a provider kind and a host (got %q %q)", s.ProviderKind, s.Host)
	} else if !p.tooLong(s.ProviderKind, "a server's provider kind") {
		p.tooLong(s.Host, "a server's host")
	}
	return s
}

// normalizeRepoKey trims a repo key and lower-cases its provider kind.
func normalizeRepoKey(p *problems, k RepoKey) RepoKey {
	k.ProviderKind = normalizeKind(k.ProviderKind)
	k.ServerHost = strings.TrimSpace(k.ServerHost)
	k.RepoFullPath = strings.Trim(strings.TrimSpace(k.RepoFullPath), "/")
	if k.ProviderKind == "" || k.ServerHost == "" || k.RepoFullPath == "" {
		p.add("repo settings need a provider, a server and a repo path (got %q %q %q)", k.ProviderKind, k.ServerHost, k.RepoFullPath)
	} else if !p.tooLong(k.ProviderKind, "a repo's provider kind") && !p.tooLong(k.ServerHost, "a repo's server") {
		p.tooLong(k.RepoFullPath, "a repo path")
	}
	return k
}

// normalizeRepoSettings checks repo settings and returns them trimmed.
func normalizeRepoSettings(in RepoSettings) (RepoSettings, error) {
	var p problems
	in.RepoKey = normalizeRepoKey(&p, in.RepoKey)
	in.IgnoreGlobs = normalizeGlobs(&p, in.IgnoreGlobs, fmt.Sprintf("the ignore globs of %s", in.RepoFullPath))
	in.Categories = normalizeCategories(&p, in.Categories, in.RepoFullPath)
	if in.RequiredApprovals != nil && *in.RequiredApprovals < 0 {
		p.add("the required approvals of %s cannot be negative", in.RepoFullPath)
	}
	return in, p.err()
}
