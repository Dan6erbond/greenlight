package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// MaxSidebarRepos is the most repos added to the sidebar directly.
const MaxSidebarRepos = 500

// DashboardRef names a dashboard, for saying which dashboards pin a repo.
type DashboardRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// SidebarRepo is one entry of the sidebar's "Repositories" group: a repo
// that a dashboard pins, that was added directly, or both.
type SidebarRepo struct {
	// Repo is the repo with the account its page reads it through: the
	// account it was added with directly, otherwise the account of the first
	// dashboard (in sidebar order) that pins it.
	Repo PinnedRepo `json:"repo"`
	// Direct is whether the repo was added to the sidebar directly. Only
	// such a repo can be removed from the sidebar, and it stays while a
	// dashboard pins it.
	Direct bool `json:"direct"`
	// Dashboards are the dashboards that pin the repo, in sidebar order.
	Dashboards []DashboardRef `json:"dashboards"`
}

// Key is the repo's settings key.
func (r SidebarRepo) Key() RepoKey {
	return RepoKey{ProviderKind: r.Repo.ProviderKind, ServerHost: r.Repo.ServerHost, RepoFullPath: r.Repo.RepoFullPath}
}

// RepoView is what a repo page opens with: its mode, filter, sort and
// drafts setting, as the page saves them on each change.
type RepoView struct {
	RepoKey    `yaml:",inline"`
	Mode       domain.DashboardMode `json:"mode" yaml:"mode"`
	Filter     domain.Filter        `json:"filter" yaml:"filter"`
	Sort       domain.Sort          `json:"sort" yaml:"sort"`
	ShowDrafts bool                 `json:"showDrafts" yaml:"showDrafts"`
	// OtherMode is what the page opens with in the mode it is not in.
	OtherMode ModeView `json:"otherMode" yaml:"otherMode"`
}

// InMode is the view in mode, with the filter, sort and drafts setting kept
// for it. An empty mode, or the one it is in, changes nothing.
func (v RepoView) InMode(mode domain.DashboardMode) RepoView {
	if mode == "" || mode == v.Mode {
		return v
	}
	kept := v.OtherMode
	v.OtherMode = ModeView{Filter: v.Filter, Sort: v.Sort, ShowDrafts: v.ShowDrafts}
	v.Mode, v.Filter, v.Sort, v.ShowDrafts = mode, kept.Filter, kept.Sort, kept.ShowDrafts
	return v
}

// RepoViewInput changes what a repo page opens with. Empty values, and a
// nil ShowDrafts, keep the stored ones. A new mode brings back the filter,
// sort and drafts setting it was left with, unless they are given too.
type RepoViewInput struct {
	Mode       domain.DashboardMode `json:"mode"`
	Filter     domain.Filter        `json:"filter"`
	Sort       domain.Sort          `json:"sort"`
	ShowDrafts *bool                `json:"showDrafts"`
}

// defaultRepoView is what a repo page without stored choices opens with:
// "Reviewing" with that mode's defaults.
func defaultRepoView(key RepoKey) RepoView {
	return RepoView{
		RepoKey:    key,
		Mode:       domain.ModeReviewing,
		Filter:     domain.FilterNeedsMyReview,
		Sort:       DefaultSortFor(domain.ModeReviewing),
		ShowDrafts: DefaultShowDraftsFor(domain.ModeReviewing),
		OtherMode:  defaultModeView(domain.ModeMyPRs),
	}
}

// SidebarRepos lists the sidebar's "Repositories" group: every repo a
// dashboard pins and every repo added directly, once each, sorted by path.
func (s *Store) SidebarRepos(ctx context.Context) ([]SidebarRepo, error) {
	var out []SidebarRepo
	err := s.readTx(ctx, func(q *db.Queries) error {
		dashboards, err := readDashboards(ctx, q)
		if err != nil {
			return err
		}
		direct, err := q.ListSidebarRepos(ctx)
		if err != nil {
			return fmt.Errorf("reading the sidebar's repos: %w", err)
		}
		at := map[string]int{}
		entry := func(r PinnedRepo) *SidebarRepo {
			k := repoKeyString(r.ProviderKind, r.ServerHost, r.RepoFullPath)
			i, ok := at[k]
			if !ok {
				i = len(out)
				at[k] = i
				out = append(out, SidebarRepo{Repo: r, Dashboards: []DashboardRef{}})
			}
			return &out[i]
		}
		for _, row := range direct {
			e := entry(sidebarRepoFromRow(row))
			e.Direct = true
		}
		for _, d := range dashboards {
			for _, r := range d.Repos {
				e := entry(r)
				e.Dashboards = append(e.Dashboards, DashboardRef{ID: d.ID, Name: d.Name})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b SidebarRepo) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(a.Repo.RepoFullPath), strings.ToLower(b.Repo.RepoFullPath)),
			strings.Compare(strings.ToLower(a.Repo.ServerHost), strings.ToLower(b.Repo.ServerHost)),
			strings.Compare(a.Repo.ProviderKind, b.Repo.ProviderKind),
		)
	})
	if out == nil {
		out = []SidebarRepo{}
	}
	return out, nil
}

// SidebarRepo returns the sidebar entry of one repo, or ErrNotFound when no
// dashboard pins it and it was not added directly.
func (s *Store) SidebarRepo(ctx context.Context, key RepoKey) (SidebarRepo, error) {
	var p problems
	key = normalizeRepoKey(&p, key)
	if err := p.err(); err != nil {
		return SidebarRepo{}, err
	}
	all, err := s.SidebarRepos(ctx)
	if err != nil {
		return SidebarRepo{}, err
	}
	want := repoKeyString(key.ProviderKind, key.ServerHost, key.RepoFullPath)
	for _, r := range all {
		if repoKeyString(r.Repo.ProviderKind, r.Repo.ServerHost, r.Repo.RepoFullPath) == want {
			return r, nil
		}
	}
	return SidebarRepo{}, fmt.Errorf("the repo %s on %s is not in the sidebar: %w", key.RepoFullPath, key.ServerHost, ErrNotFound)
}

func sidebarRepoFromRow(r db.SidebarRepo) PinnedRepo {
	return PinnedRepo{ProviderKind: r.ProviderKind, ServerHost: r.ServerHost, AccountLogin: r.AccountLogin, RepoFullPath: r.RepoFullPath}
}

// AddSidebarRepo adds a repo to the sidebar directly, read through the
// given account. Adding a repo that is already there changes its account.
// It returns the repo's sidebar entry.
func (s *Store) AddSidebarRepo(ctx context.Context, r PinnedRepo) (SidebarRepo, error) {
	var p problems
	repos := normalizePinnedRepos(&p, []PinnedRepo{r}, "the sidebar")
	if err := p.err(); err != nil {
		return SidebarRepo{}, err
	}
	r = repos[0]
	err := s.tx(ctx, func(q *db.Queries) error {
		n, err := q.CountSidebarRepos(ctx)
		if err != nil {
			return fmt.Errorf("counting the sidebar's repos: %w", err)
		}
		if n >= MaxSidebarRepos {
			if err := checkSidebarRoom(ctx, q, r); err != nil {
				return err
			}
		}
		return writeSidebarRepo(ctx, q, r)
	})
	if err != nil {
		return SidebarRepo{}, err
	}
	return s.SidebarRepo(ctx, RepoKey{ProviderKind: r.ProviderKind, ServerHost: r.ServerHost, RepoFullPath: r.RepoFullPath})
}

// checkSidebarRoom refuses a new repo once MaxSidebarRepos are added
// directly; a repo already added may still change its account.
func checkSidebarRoom(ctx context.Context, q *db.Queries, r PinnedRepo) error {
	rows, err := q.ListSidebarRepos(ctx)
	if err != nil {
		return fmt.Errorf("reading the sidebar's repos: %w", err)
	}
	want := repoKeyString(r.ProviderKind, r.ServerHost, r.RepoFullPath)
	for _, row := range rows {
		if repoKeyString(row.ProviderKind, row.ServerHost, row.RepoFullPath) == want {
			return nil
		}
	}
	return &ValidationError{Problems: []string{fmt.Sprintf("the sidebar already holds %d added repos, the most allowed", MaxSidebarRepos)}}
}

func writeSidebarRepo(ctx context.Context, q *db.Queries, r PinnedRepo) error {
	if err := ensureServer(ctx, q, r.ProviderKind, r.ServerHost); err != nil {
		return err
	}
	if err := q.UpsertSidebarRepo(ctx, db.UpsertSidebarRepoParams{
		ProviderKind: r.ProviderKind, ServerHost: r.ServerHost, AccountLogin: r.AccountLogin, RepoFullPath: r.RepoFullPath,
	}); err != nil {
		return fmt.Errorf("adding %s to the sidebar: %w", r.RepoFullPath, err)
	}
	return nil
}

// RemoveSidebarRepo takes a directly added repo off the sidebar. A
// dashboard that pins it keeps it listed. It returns ErrNotFound when the
// repo was not added directly. A repo that is no longer listed leaves every
// split view. The repo page's stored choices stay, so the
// page opens the same way when the repo comes back.
func (s *Store) RemoveSidebarRepo(ctx context.Context, key RepoKey) error {
	var p problems
	key = normalizeRepoKey(&p, key)
	if err := p.err(); err != nil {
		return err
	}
	return s.tx(ctx, func(q *db.Queries) error {
		n, err := q.DeleteSidebarRepo(ctx, db.DeleteSidebarRepoParams{
			ProviderKind: key.ProviderKind, ServerHost: key.ServerHost, RepoFullPath: key.RepoFullPath,
		})
		if err != nil {
			return fmt.Errorf("removing %s from the sidebar: %w", key.RepoFullPath, err)
		}
		if n == 0 {
			return fmt.Errorf("the repo %s on %s was not added to the sidebar: %w", key.RepoFullPath, key.ServerHost, ErrNotFound)
		}
		return dropUnlistedRepoPages(ctx, q)
	})
}

// RepoView returns what a repo page opens with; a repo without stored
// choices gets "Reviewing" with that mode's defaults.
func (s *Store) RepoView(ctx context.Context, key RepoKey) (RepoView, error) {
	var p problems
	key = normalizeRepoKey(&p, key)
	if err := p.err(); err != nil {
		return RepoView{}, err
	}
	var out RepoView
	err := s.readTx(ctx, func(q *db.Queries) error {
		var err error
		out, err = readRepoView(ctx, q, key)
		return err
	})
	return out, err
}

func readRepoView(ctx context.Context, q *db.Queries, key RepoKey) (RepoView, error) {
	row, err := q.GetRepoView(ctx, db.GetRepoViewParams{
		ProviderKind: key.ProviderKind, ServerHost: key.ServerHost, RepoFullPath: key.RepoFullPath,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return defaultRepoView(key), nil
	}
	if err != nil {
		return RepoView{}, fmt.Errorf("reading the page choices of %s: %w", key.RepoFullPath, err)
	}
	return repoViewFromRow(row), nil
}

func repoViewFromRow(r db.RepoView) RepoView {
	return RepoView{
		RepoKey: RepoKey{ProviderKind: r.ProviderKind, ServerHost: r.ServerHost, RepoFullPath: r.RepoFullPath},
		Mode:    domain.DashboardMode(r.Mode), Filter: domain.Filter(r.Filter), Sort: domain.Sort(r.Sort),
		ShowDrafts: r.ShowDrafts != 0,
		OtherMode:  modeViewFromRow(r.OtherFilter, r.OtherSort, r.OtherShowDrafts),
	}
}

// SaveRepoView changes what a repo page opens with (see RepoViewInput) and
// returns it as stored. The sort must fit the mode.
func (s *Store) SaveRepoView(ctx context.Context, key RepoKey, in RepoViewInput) (RepoView, error) {
	var p problems
	key = normalizeRepoKey(&p, key)
	if err := p.err(); err != nil {
		return RepoView{}, err
	}
	var out RepoView
	err := s.tx(ctx, func(q *db.Queries) error {
		cur, err := readRepoView(ctx, q, key)
		if err != nil {
			return err
		}
		next := cur.InMode(in.Mode)
		next.Filter = cmp.Or(in.Filter, next.Filter)
		next.Sort = cmp.Or(in.Sort, next.Sort)
		if in.ShowDrafts != nil {
			next.ShowDrafts = *in.ShowDrafts
		}
		var p problems
		next = normalizeRepoView(&p, next)
		if err := p.err(); err != nil {
			return err
		}
		if err := writeRepoView(ctx, q, next); err != nil {
			return err
		}
		out = next
		return nil
	})
	return out, err
}

func writeRepoView(ctx context.Context, q *db.Queries, v RepoView) error {
	if err := ensureServer(ctx, q, v.ProviderKind, v.ServerHost); err != nil {
		return err
	}
	if err := q.UpsertRepoView(ctx, db.UpsertRepoViewParams{
		ProviderKind: v.ProviderKind, ServerHost: v.ServerHost, RepoFullPath: v.RepoFullPath,
		Mode: string(v.Mode), Filter: string(v.Filter), Sort: string(v.Sort), ShowDrafts: boolInt(v.ShowDrafts),
		OtherFilter: string(v.OtherMode.Filter), OtherSort: string(v.OtherMode.Sort), OtherShowDrafts: boolInt(v.OtherMode.ShowDrafts),
	}); err != nil {
		return fmt.Errorf("saving the page choices of %s: %w", v.RepoFullPath, err)
	}
	return nil
}

// normalizeRepoView trims a repo page's choices and reports an unknown
// mode, filter or sort, and a sort that does not fit the mode.
func normalizeRepoView(p *problems, v RepoView) RepoView {
	v.RepoKey = normalizeRepoKey(p, v.RepoKey)
	label := "the page of " + v.RepoFullPath
	if !v.Mode.Valid() {
		p.add("%s has an unknown mode %q", label, v.Mode)
	}
	if !v.Filter.Valid() {
		p.add("%s has an unknown filter %q", label, v.Filter)
	}
	if !v.Sort.Valid() {
		p.add("%s has an unknown sort %q", label, v.Sort)
	} else if v.Mode.Valid() && !sortFitsMode(v.Sort, v.Mode) {
		p.add("%s cannot sort by %q in mode %q", label, v.Sort, v.Mode)
	}
	v.OtherMode = normalizeOtherMode(p, v.OtherMode, v.Mode, v.Filter, label)
	return v
}

// readAllSidebarRepos lists the directly added repos, for the export.
func readAllSidebarRepos(ctx context.Context, q *db.Queries) ([]PinnedRepo, error) {
	rows, err := q.ListSidebarRepos(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the sidebar's repos: %w", err)
	}
	out := make([]PinnedRepo, len(rows))
	for i, r := range rows {
		out[i] = sidebarRepoFromRow(r)
	}
	return out, nil
}

// readAllRepoViews lists the repo pages' stored choices, for the export.
func readAllRepoViews(ctx context.Context, q *db.Queries) ([]RepoView, error) {
	rows, err := q.ListRepoViews(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the repo pages' choices: %w", err)
	}
	out := make([]RepoView, len(rows))
	for i, r := range rows {
		out[i] = repoViewFromRow(r)
	}
	return out, nil
}
