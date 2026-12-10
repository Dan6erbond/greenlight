// Package core turns the raw pull request data from the providers into the
// view model the frontend renders. It applies the dashboard mode, the filter,
// the drafts rule, excluded authors and ignore globs, computes review progress
// and merge readiness at pull request, stack and dashboard level, flags author
// replies, re-reviews and needed actions, sorts the items and estimates the
// time left.
//
// The package is pure: it takes plain values and does no I/O, so it does not
// depend on Wails, the CLIs, the network or the config file format.
package core

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// DefaultReadingPace is used when DashboardInput.ReadingPace is not positive.
// It matches the shipped app setting.
const DefaultReadingPace = 300

// DashboardInput is everything BuildDashboard needs, as plain values.
type DashboardInput struct {
	Mode domain.DashboardMode
	// Filter applies in "Reviewing" mode only. An empty or unknown filter
	// means "All open".
	Filter domain.Filter
	// ShowDrafts is the dashboard's drafts setting and applies in both modes:
	// when it is false, drafts are dropped (or dimmed inside a kept stack). The
	// default for a new dashboard is the frontend's and the config's concern.
	ShowDrafts bool
	// Sort must fit the mode (see domain.Sort.FitsMode): "Quick wins" or
	// "Waiting longest" for "Reviewing"; "Needs my action", "Recently
	// updated", "Newest" or "Closest to merge" for "My PRs". Any other value
	// falls back to the mode's default.
	Sort domain.Sort
	// ExcludedAuthors are logins whose pull requests are dropped (bots such as
	// Dependabot). The comparison ignores case and a trailing "[bot]".
	ExcludedAuthors []string
	// Repos holds the review items of each pinned repo with the account that
	// fetched them and the repo's effective ignore globs.
	Repos []RepoInput
	// Categories are the app-wide file categories and DashboardCategories the
	// dashboard's own; RepoInput.Categories adds the repo's. See
	// NewCategoryMatcher for how the levels add up.
	Categories          []Category
	DashboardCategories []Category
	// ReadingPace is in lines per hour; see DefaultReadingPace.
	ReadingPace int
	// Now is the time the view is computed for.
	Now time.Time
}

// RepoInput is one pinned repo's data.
type RepoInput struct {
	Repo domain.RepoRef
	// Viewer is the login of the account that fetched Items; "you", "your
	// review" and "mine" are relative to it.
	Viewer string
	Items  []domain.ReviewItem
	// IgnoreGlobs are the repo's effective ignore globs, built by
	// MergeIgnoreGlobs from the app defaults and the repo settings.
	IgnoreGlobs []string
	// Generated are the linguist-generated lines of the repo's
	// .gitattributes, in file order, as the provider returned them. A file
	// is left out of the counts when IgnoreGlobs match it or these lines say
	// it is generated (see GeneratedMatcher).
	Generated []domain.GeneratedPattern
	// Capabilities are what the repo's server can report
	// (domain.Server.Capabilities). They are passed on to the view, and on a
	// server without thread resolution the core service ignores threads
	// altogether: no threads check, no threads awaiting anyone, no author
	// replies.
	Capabilities domain.Capabilities
	// URL is the repo's web page; empty when it is not known.
	URL string
	// Categories are the repo's own file categories, the most specific level.
	Categories []Category
	// RequiredApprovals is the repo's "Required approvals" setting: nil
	// follows the forge (each pull request's ApprovalRequirement), a number
	// (zero included) replaces it for every pull request of the repo.
	RequiredApprovals *int
}

// BuildDashboard computes the dashboard view for in.
func BuildDashboard(in DashboardInput) DashboardView {
	mode := in.Mode
	if !mode.Valid() {
		mode = domain.ModeReviewing
	}
	view := DashboardView{
		Mode:               mode,
		Sort:               effectiveSort(mode, in.Sort),
		ShowDrafts:         in.ShowDrafts,
		GeneratedAt:        in.Now,
		Items:              []ItemView{},
		InvalidIgnoreGlobs: map[string][]InvalidGlob{},

		InvalidCategoryGlobs: map[string][]InvalidGlob{},
	}
	if mode == domain.ModeReviewing {
		view.Filter = in.Filter
		if !view.Filter.Valid() {
			view.Filter = domain.FilterAllOpen
		}
	}

	excluded := map[string]bool{}
	for _, a := range in.ExcludedAuthors {
		excluded[normalizeLogin(a)] = true
	}

	inStack := stackedPRs(in.Repos)
	seen := map[string]bool{}
	for _, repo := range in.Repos {
		matcher := NewIgnoreMatcher(repo.IgnoreGlobs)
		if bad := matcher.Invalid(); len(bad) > 0 {
			view.InvalidIgnoreGlobs[repo.Repo.Key()] = bad
		}
		categories := NewCategoryMatcher(in.Categories, in.DashboardCategories, repo.Categories)
		if bad := categories.Invalid(); len(bad) > 0 {
			view.InvalidCategoryGlobs[repo.Repo.Key()] = bad
		}
		b := itemBuilder{
			categories: categories,
			mode:       mode,
			filter:     view.Filter,
			showDrafts: in.ShowDrafts,
			excluded:   excluded,
			viewer:     repo.Viewer,
			ignore:     matcher,
			generated:  NewGeneratedMatcher(repo.Generated),
			caps:       repo.Capabilities,
			required:   repo.RequiredApprovals,
			repoURL:    repo.URL,
		}
		for _, item := range repo.Items {
			if item.Stack == nil && len(item.PRs) > 0 && inStack[prKey(repo.Repo, item.PRs[0].Number)] {
				// The pull request is shown inside its stack; counting it again
				// as a single item would count it twice.
				continue
			}
			iv, ok := b.build(repo.Repo, item)
			if !ok || seen[iv.Key] {
				continue
			}
			seen[iv.Key] = true
			view.Items = append(view.Items, iv)
		}
	}

	switch mode {
	case domain.ModeReviewing:
		view.Reviewing = reviewingHeader(view.Items, in.ReadingPace)
	case domain.ModeMyPRs:
		view.MyPRs = myPRsHeader(view.Items)
	}
	sortItems(view.Items, view.Sort)
	return view
}

// prKey identifies a pull request across the dashboard: the number is unique
// within a repo, unlike the provider ID, which may be empty.
func prKey(repo domain.RepoRef, number int) string {
	return repo.Key() + "#" + strconv.Itoa(number)
}

// stackedPRs returns the keys of the pull requests that arrive inside a stack.
func stackedPRs(repos []RepoInput) map[string]bool {
	out := map[string]bool{}
	for _, repo := range repos {
		for _, item := range repo.Items {
			if item.Stack == nil {
				continue
			}
			for _, pr := range item.PRs {
				out[prKey(repo.Repo, pr.Number)] = true
			}
		}
	}
	return out
}

// effectiveSort is s when it is one of mode's sorts, and the mode's default
// otherwise: "Quick wins" for "Reviewing", "Needs my action" for "My PRs".
func effectiveSort(mode domain.DashboardMode, s domain.Sort) domain.Sort {
	if s.FitsMode(mode) {
		return s
	}
	if mode == domain.ModeMyPRs {
		return domain.SortNeedsMyAction
	}
	return domain.SortQuickWins
}

// itemBuilder holds what is constant for all items of one repo.
type itemBuilder struct {
	mode       domain.DashboardMode
	filter     domain.Filter
	showDrafts bool
	excluded   map[string]bool
	viewer     string
	ignore     *IgnoreMatcher
	generated  *GeneratedMatcher
	categories *CategoryMatcher
	caps       domain.Capabilities
	required   *int
	repoURL    string
}

// leftOut reports whether a changed file is left out of the counts: the
// ignore globs match it, or the repo's .gitattributes marks it generated.
func (b itemBuilder) leftOut(path string) bool {
	return b.ignore.Match(path) || b.generated.Match(path)
}

// build turns one review item into its view. It returns false when no pull
// request of the item passes, so the item is dropped.
func (b itemBuilder) build(repo domain.RepoRef, item domain.ReviewItem) (ItemView, bool) {
	if len(item.PRs) == 0 {
		return ItemView{}, false
	}
	iv := ItemView{
		Repo: RepoView{Key: repo.Key(), Provider: repo.Provider, Host: repo.Host, FullPath: repo.FullPath, URL: b.repoURL, Capabilities: b.caps},
		PRs:  make([]PRView, 0, len(item.PRs)),
	}
	if item.Stack != nil {
		s := item.Stack
		iv.Stack = &StackView{ID: s.ID, Native: s.Native, Number: s.Number, BaseBranch: s.BaseBranch, URL: s.URL}
		iv.Key = repo.Key() + "#stack:" + s.ID
	} else {
		iv.Key = prKey(repo, item.PRs[0].Number)
	}

	anyPasses := false
	for i, pr := range item.PRs {
		pv := basePRView(pr)
		pv.Dimmed = !b.passes(pr)
		if !pv.Dimmed {
			anyPasses = true
		}
		switch b.mode {
		case domain.ModeReviewing:
			pv.Review, pv.WaitingSince = b.reviewFigures(pr)
		case domain.ModeMyPRs:
			pv.WaitingSince = mineWaitingSince(pr)
			if !pv.Dimmed {
				// Every pull request of a stack except the bottom one has an
				// open pull request below it, because providers return open
				// ones only. Dimmed pull requests get no "My PRs" figures:
				// readiness and needed actions only make sense for your own.
				pv.Mine = b.mineFigures(pr, item.Stack != nil && i > 0)
			}
		}
		iv.PRs = append(iv.PRs, pv)
	}
	if !anyPasses {
		return ItemView{}, false
	}

	switch b.mode {
	case domain.ModeReviewing:
		iv.Review = sumReview(iv.PRs)
	case domain.ModeMyPRs:
		iv.Readiness = combineReadiness(iv.PRs)
	}
	for _, pv := range iv.PRs {
		if pv.Dimmed {
			continue
		}
		if iv.WaitingSince.IsZero() || pv.WaitingSince.Before(iv.WaitingSince) {
			iv.WaitingSince = pv.WaitingSince
		}
	}
	return iv, true
}

// passes applies the drafts rule, the excluded authors and the mode's filter.
func (b itemBuilder) passes(pr domain.PullRequest) bool {
	if pr.Draft && !b.showDrafts {
		return false
	}
	if b.excluded[normalizeLogin(pr.Author)] {
		return false
	}
	mine := b.authoredByViewer(pr)
	if b.mode == domain.ModeMyPRs {
		return mine
	}
	switch b.filter {
	case domain.FilterNeedsMyReview:
		return pr.ReviewRequested || pr.Assigned
	case domain.FilterNotMine:
		return !mine
	default:
		return true
	}
}

func (b itemBuilder) authoredByViewer(pr domain.PullRequest) bool {
	return pr.AuthoredByMe || (b.viewer != "" && sameLogin(pr.Author, b.viewer))
}

func basePRView(pr domain.PullRequest) PRView {
	return PRView{
		ID:          pr.ID,
		Number:      pr.Number,
		Title:       pr.Title,
		URL:         pr.URL,
		Author:      pr.Author,
		Draft:       pr.Draft,
		CreatedAt:   pr.CreatedAt,
		UpdatedAt:   pr.UpdatedAt,
		BaseBranch:  pr.BaseBranch,
		HeadBranch:  pr.HeadBranch,
		CheckStatus: pr.CheckStatus,

		AuthorURL:     pr.AuthorURL,
		BaseBranchURL: pr.BaseBranchURL,
		HeadBranchURL: pr.HeadBranchURL,
	}
}

func threadView(t domain.Thread) ThreadView {
	return ThreadView{ID: t.ID, URL: t.URL, LastCommentAuthor: t.LastCommentAuthor, LastCommentAt: t.LastCommentAt}
}

// normalizeLogin makes logins comparable: both forges treat them
// case-insensitively, and GitHub shows app accounts as "name[bot]".
func normalizeLogin(login string) string {
	l := strings.ToLower(strings.TrimSpace(login))
	return strings.TrimSuffix(l, "[bot]")
}

func sameLogin(a, b string) bool {
	return a != "" && normalizeLogin(a) == normalizeLogin(b)
}

// ratio returns done/total clamped to [0, 1], and 1 when total is zero.
func ratio(done, total int) float64 {
	if total <= 0 {
		return 1
	}
	return math.Min(1, math.Max(0, float64(done)/float64(total)))
}
