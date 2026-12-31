package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Dan6erbond/greenlight/internal/defaults"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// SnapshotVersion is the version of the export file format.
const SnapshotVersion = 1

const exportHeader = "# Greenlight settings, exported for a backup or another machine.\n" +
	"# Importing this file replaces all settings in the app.\n"

// Snapshot is every setting (not the cache): what export writes and import
// replaces.
type Snapshot struct {
	Version   int         `json:"version" yaml:"version"`
	Settings  AppSettings `json:"settings" yaml:"settings"`
	Providers []Provider  `json:"providers" yaml:"providers"`
	// Servers are the known servers. Import also records every server a
	// pinned repo or a repo setting uses, so a file may leave them out.
	Servers    []Server       `json:"servers" yaml:"servers"`
	Dashboards []Dashboard    `json:"dashboards" yaml:"dashboards"`
	Repos      []RepoSettings `json:"repos" yaml:"repos"`
	// SidebarRepos are the repos added to the sidebar directly, with the
	// account each is read through.
	SidebarRepos []PinnedRepo `json:"sidebarRepos" yaml:"sidebarRepos"`
	// RepoViews are the choices each repo page opens with.
	RepoViews []RepoView `json:"repoViews" yaml:"repoViews"`
}

// snapshotFile is the export file as read. It differs from Snapshot only in
// its dashboards, whose showDrafts may be missing.
type snapshotFile struct {
	Version    int             `yaml:"version"`
	Settings   AppSettings     `yaml:"settings"`
	Providers  []Provider      `yaml:"providers"`
	Servers    []Server        `yaml:"servers"`
	Dashboards []dashboardFile `yaml:"dashboards"`
	Repos      []RepoSettings  `yaml:"repos"`
	// SidebarRepos and RepoViews came with the repo pages; older files
	// leave them out.
	SidebarRepos []PinnedRepo `yaml:"sidebarRepos"`
	RepoViews    []RepoView   `yaml:"repoViews"`
}

// dashboardFile is a dashboard as read from an export file. ShowDrafts is a
// pointer so that a missing key takes the mode's default (on for "My PRs")
// instead of false.
type dashboardFile struct {
	ID              int64                `yaml:"id"`
	Name            string               `yaml:"name"`
	Mode            domain.DashboardMode `yaml:"mode"`
	DefaultFilter   domain.Filter        `yaml:"defaultFilter"`
	DefaultSort     domain.Sort          `yaml:"defaultSort"`
	ShowDrafts      *bool                `yaml:"showDrafts"`
	Repos           []PinnedRepo         `yaml:"repos"`
	ExcludedAuthors []string             `yaml:"excludedAuthors"`
	Categories      []Category           `yaml:"categories"`
	OtherMode       ModeView             `yaml:"otherMode"`
}

// Export reads every setting in one consistent read transaction. Dashboards
// come in sidebar order.
func (s *Store) Export(ctx context.Context) (Snapshot, error) {
	snap := Snapshot{Version: SnapshotVersion}
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		if snap.Settings, err = readAppSettings(ctx, q); err != nil {
			return err
		}
		if snap.Providers, err = readProviders(ctx, q); err != nil {
			return err
		}
		if snap.Servers, err = readServers(ctx, q); err != nil {
			return err
		}
		if snap.Dashboards, err = readDashboards(ctx, q); err != nil {
			return err
		}
		if snap.Repos, err = readAllRepoSettings(ctx, q); err != nil {
			return err
		}
		if snap.SidebarRepos, err = readAllSidebarRepos(ctx, q); err != nil {
			return err
		}
		snap.RepoViews, err = readAllRepoViews(ctx, q)
		return err
	})
	return snap, err
}

// ExportYAML writes every setting as YAML.
func (s *Store) ExportYAML(ctx context.Context, w io.Writer) error {
	snap, err := s.Export(ctx)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString(exportHeader)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(snap); err != nil {
		return fmt.Errorf("encoding the settings: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("encoding the settings: %w", err)
	}
	_, err = w.Write(buf.Bytes())
	return err
}

// ParseSnapshot decodes an export file. Unknown keys are an error, so a typo
// does not silently drop a setting. App settings missing from the file take
// the shipped defaults, and a dashboard without showDrafts takes its mode's
// default.
func ParseSnapshot(r io.Reader) (Snapshot, error) {
	file := snapshotFile{Settings: AppSettings{
		ReadingPaceLinesPerHour: DefaultReadingPaceLinesPerHour,
		RefreshIntervalMinutes:  DefaultRefreshIntervalMinutes,
		Theme:                   ThemeSystem,
		IgnoreGlobs:             slices.Clone(defaults.IgnoreGlobs),
		Categories:              shippedCategories(),
	}}
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil {
		if errors.Is(err, io.EOF) {
			return Snapshot{}, &ValidationError{Problems: []string{"the file is empty"}}
		}
		return Snapshot{}, &ValidationError{Problems: []string{"the file is not a Greenlight settings file: " + err.Error()}}
	}
	snap := Snapshot{
		Version: file.Version, Settings: file.Settings, Providers: file.Providers,
		Servers: file.Servers, Repos: file.Repos, SidebarRepos: file.SidebarRepos, RepoViews: file.RepoViews,
		Dashboards: make([]Dashboard, len(file.Dashboards)),
	}
	for i, d := range file.Dashboards {
		showDrafts := DefaultShowDraftsFor(d.Mode)
		if d.ShowDrafts != nil {
			showDrafts = *d.ShowDrafts
		}
		snap.Dashboards[i] = Dashboard{
			ID: d.ID, Name: d.Name, Mode: d.Mode, DefaultFilter: d.DefaultFilter, DefaultSort: d.DefaultSort,
			ShowDrafts: showDrafts, Position: i, Repos: d.Repos, ExcludedAuthors: d.ExcludedAuthors,
			Categories: d.Categories, OtherMode: d.OtherMode,
		}
	}
	return snap, nil
}

// ImportYAML parses an export file and replaces every setting with it. See
// Import.
func (s *Store) ImportYAML(ctx context.Context, r io.Reader) (Snapshot, error) {
	snap, err := ParseSnapshot(r)
	if err != nil {
		return Snapshot{}, err
	}
	return s.Import(ctx, snap)
}

// Import replaces every setting with the snapshot: app settings, providers,
// servers, dashboards and repo settings. It validates the whole snapshot
// first and writes it in one transaction, so an invalid snapshot changes
// nothing. The split views and open windows stay for the pages the snapshot
// still has. It returns the settings as stored.
func (s *Store) Import(ctx context.Context, snap Snapshot) (Snapshot, error) {
	snap, err := normalizeSnapshot(snap)
	if err != nil {
		return Snapshot{}, err
	}
	err = s.tx(ctx, func(q *db.Queries) error {
		// The split views and open windows are not in the file, and go with
		// the dashboards and servers deleted here.
		splits, err := readAllSplits(ctx, q)
		if err != nil {
			return err
		}
		windows, err := listPageWindows(ctx, q)
		if err != nil {
			return err
		}
		// Children before parents, so no foreign key blocks a delete.
		if err := q.DeleteAllSidebarRepos(ctx); err != nil {
			return fmt.Errorf("clearing the sidebar's repos: %w", err)
		}
		if err := q.DeleteAllRepoViews(ctx); err != nil {
			return fmt.Errorf("clearing the repo pages' choices: %w", err)
		}
		if err := q.DeleteAllRepoSettings(ctx); err != nil {
			return fmt.Errorf("clearing the repo settings: %w", err)
		}
		if err := q.DeleteAllDashboards(ctx); err != nil {
			return fmt.Errorf("clearing the dashboards: %w", err)
		}
		if err := q.DeleteServers(ctx); err != nil {
			return fmt.Errorf("clearing the servers: %w", err)
		}
		if err := q.DeleteProviders(ctx); err != nil {
			return fmt.Errorf("clearing the providers: %w", err)
		}
		if err := writeAppSettings(ctx, q, snap.Settings); err != nil {
			return err
		}
		// An imported file holds the user's globs, so the shipped defaults must
		// not be seeded on top of them later.
		if err := q.MarkIgnoreDefaultsSeeded(ctx); err != nil {
			return err
		}
		if err := q.MarkCategoryDefaultsSeeded(ctx); err != nil {
			return err
		}
		for _, p := range snap.Providers {
			if err := q.UpsertProvider(ctx, db.UpsertProviderParams{Kind: p.Kind, Enabled: boolInt(p.Enabled)}); err != nil {
				return fmt.Errorf("saving the provider %q: %w", p.Kind, err)
			}
		}
		for _, sv := range snap.Servers {
			if err := ensureServer(ctx, q, sv.ProviderKind, sv.Host); err != nil {
				return err
			}
		}
		// Dashboards with an id keep it, so links to them still work; the
		// others get a new one after those (the ids are AUTOINCREMENT, so
		// they also come after every id used before the import).
		for pass := range 2 {
			for i, d := range snap.Dashboards {
				if (pass == 0) != (d.ID != 0) {
					continue
				}
				in := DashboardInput{
					Name: d.Name, Mode: d.Mode, DefaultFilter: d.DefaultFilter, DefaultSort: d.DefaultSort,
					ShowDrafts: &d.ShowDrafts, Repos: d.Repos, ExcludedAuthors: d.ExcludedAuthors,
					Categories: d.Categories,
				}
				id := d.ID
				params := db.InsertDashboardParams{
					Name: d.Name, Mode: string(d.Mode), DefaultFilter: string(d.DefaultFilter),
					DefaultSort: string(d.DefaultSort), ShowDrafts: boolInt(d.ShowDrafts), Position: int64(i),
					OtherFilter: string(d.OtherMode.Filter), OtherSort: string(d.OtherMode.Sort), OtherShowDrafts: boolInt(d.OtherMode.ShowDrafts),
				}
				var err error
				if id != 0 {
					err = q.InsertDashboardWithID(ctx, db.InsertDashboardWithIDParams{
						ID: id, Name: params.Name, Mode: params.Mode, DefaultFilter: params.DefaultFilter,
						DefaultSort: params.DefaultSort, ShowDrafts: params.ShowDrafts, Position: params.Position,
						OtherFilter: params.OtherFilter, OtherSort: params.OtherSort, OtherShowDrafts: params.OtherShowDrafts,
					})
				} else {
					id, err = q.InsertDashboard(ctx, params)
				}
				if err != nil {
					return fmt.Errorf("saving the dashboard %q: %w", d.Name, err)
				}
				if err := writeDashboardChildren(ctx, q, id, in); err != nil {
					return err
				}
			}
		}
		for _, r := range snap.Repos {
			if err := writeRepoSettings(ctx, q, r); err != nil {
				return err
			}
		}
		for _, r := range snap.SidebarRepos {
			if err := writeSidebarRepo(ctx, q, r); err != nil {
				return err
			}
		}
		for _, v := range snap.RepoViews {
			if err := writeRepoView(ctx, q, v); err != nil {
				return err
			}
		}
		exists := pagesIn(snap)
		if err := restoreSplits(ctx, q, splits, exists); err != nil {
			return err
		}
		for _, w := range windows {
			if exists[w.Page.key()] {
				if _, err := writePageWindow(ctx, q, w); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return Snapshot{}, err
	}
	return s.Export(ctx)
}

// normalizeSnapshot validates a whole snapshot and returns it normalized,
// collecting the problems rather than stopping at the first. Duplicate
// checks use maps, so the work grows linearly with the file.
func normalizeSnapshot(snap Snapshot) (Snapshot, error) {
	var p problems
	if snap.Version != SnapshotVersion {
		p.add("the file has format version %d, but this version of Greenlight reads version %d", snap.Version, SnapshotVersion)
	}
	settings, err := normalizeAppSettings(snap.Settings)
	p.addErr(err)
	snap.Settings = settings

	providers := make([]Provider, 0, len(snap.Providers))
	kinds := make(map[string]bool, len(snap.Providers))
	for _, pr := range snap.Providers {
		pr.Kind = normalizeKind(pr.Kind)
		switch {
		case pr.Kind == "":
			p.add("a provider has no kind")
		case p.tooLong(pr.Kind, "a provider kind"):
		case kinds[pr.Kind]:
			p.add("the provider %q is listed twice", pr.Kind)
		default:
			kinds[pr.Kind] = true
			providers = append(providers, pr)
		}
	}
	snap.Providers = providers

	servers := make([]Server, 0, len(snap.Servers))
	serverKeys := make(map[string]bool, len(snap.Servers))
	for _, sv := range snap.Servers {
		sv = normalizeServer(&p, sv)
		key := strings.ToLower(sv.ProviderKind + "\x00" + sv.Host)
		if serverKeys[key] {
			p.add("the server %s of %q is listed twice", sv.Host, sv.ProviderKind)
			continue
		}
		serverKeys[key] = true
		servers = append(servers, sv)
	}
	snap.Servers = servers

	if p.tooMany(len(snap.Dashboards), MaxDashboards, "the list of dashboards") {
		snap.Dashboards = nil
	}
	ids := make(map[int64]bool, len(snap.Dashboards))
	dashboards := make([]Dashboard, len(snap.Dashboards))
	for i, d := range snap.Dashboards {
		if d.ID < 0 {
			p.add("the dashboard %q has a negative id", d.Name)
		} else if d.ID != 0 {
			if ids[d.ID] {
				p.add("the dashboard id %d is used twice", d.ID)
			}
			ids[d.ID] = true
		}
		in, err := normalizeDashboard(DashboardInput{
			Name: d.Name, Mode: d.Mode, DefaultFilter: d.DefaultFilter, DefaultSort: d.DefaultSort,
			ShowDrafts: &d.ShowDrafts, Repos: d.Repos, ExcludedAuthors: d.ExcludedAuthors,
			Categories: d.Categories, OtherMode: d.OtherMode,
		})
		p.addErr(err)
		dashboards[i] = Dashboard{
			ID: d.ID, Name: in.Name, Mode: in.Mode, DefaultFilter: in.DefaultFilter, DefaultSort: in.DefaultSort,
			ShowDrafts: d.ShowDrafts, Position: i, Repos: in.Repos, ExcludedAuthors: in.ExcludedAuthors,
			Categories: in.Categories, OtherMode: in.OtherMode,
		}
	}
	snap.Dashboards = dashboards

	keys := make(map[string]bool, len(snap.Repos))
	repos := make([]RepoSettings, 0, len(snap.Repos))
	for _, r := range snap.Repos {
		r, err := normalizeRepoSettings(r)
		p.addErr(err)
		key := repoKeyString(r.ProviderKind, r.ServerHost, r.RepoFullPath)
		if keys[key] {
			p.add("the repo %s on %s has settings twice", r.RepoFullPath, r.ServerHost)
		}
		keys[key] = true
		repos = append(repos, r)
	}
	snap.Repos = repos

	// The sidebar's limit, MaxSidebarRepos, equals MaxPinnedRepos, which
	// normalizePinnedRepos checks.
	snap.SidebarRepos = normalizePinnedRepos(&p, snap.SidebarRepos, "the sidebar")
	viewKeys := make(map[string]bool, len(snap.RepoViews))
	views := make([]RepoView, 0, len(snap.RepoViews))
	for _, v := range snap.RepoViews {
		v = normalizeRepoView(&p, v)
		key := repoKeyString(v.ProviderKind, v.ServerHost, v.RepoFullPath)
		if viewKeys[key] {
			p.add("the page of %s on %s has its choices twice", v.RepoFullPath, v.ServerHost)
			continue
		}
		viewKeys[key] = true
		views = append(views, v)
	}
	snap.RepoViews = views
	return snap, p.err()
}
