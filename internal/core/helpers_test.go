package core

import (
	"fmt"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// The tests build domain values by hand; these helpers keep them short.

const viewer = "me"

var (
	t0       = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	now      = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	testRepo = domain.RepoRef{Provider: domain.ProviderGitHub, Host: "github.com", Account: viewer, FullPath: "acme/app"}
)

// allCaps is a forge that reports everything.
var allCaps = domain.Capabilities{
	ViewedFiles:      domain.ViewedFilesNative,
	NativeStacks:     true,
	ApprovalCount:    true,
	ApprovalVerdict:  true,
	ThreadResolution: true,
	CommitsBehind:    true,
	Blockers:         true,
}

func at(hours int) time.Time { return t0.Add(time.Duration(hours) * time.Hour) }

func atPtr(hours int) *time.Time { t := at(hours); return &t }

type prOpt func(*domain.PullRequest)

func newPR(number int, opts ...prOpt) domain.PullRequest {
	pr := domain.PullRequest{
		ID:          fmt.Sprintf("PR_%d", number),
		Number:      number,
		Title:       fmt.Sprintf("Pull request %d", number),
		URL:         fmt.Sprintf("https://github.com/acme/app/pull/%d", number),
		Author:      "alice",
		CreatedAt:   at(0),
		UpdatedAt:   at(0),
		CheckStatus: domain.CheckStatus{State: domain.ChecksPassing},
		MergeState:  domain.MergeClean,
		// The tests' repo requires one approval unless a test says otherwise.
		ApprovalRequirement: domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 1},
	}
	for _, o := range opts {
		o(&pr)
	}
	return pr
}

func author(login string) prOpt { return func(p *domain.PullRequest) { p.Author = login } }
func mine() prOpt               { return func(p *domain.PullRequest) { p.Author = viewer; p.AuthoredByMe = true } }
func draft() prOpt              { return func(p *domain.PullRequest) { p.Draft = true } }
func requested() prOpt          { return func(p *domain.PullRequest) { p.ReviewRequested = true } }
func assigned() prOpt           { return func(p *domain.PullRequest) { p.Assigned = true } }
func created(h int) prOpt       { return func(p *domain.PullRequest) { p.CreatedAt = at(h) } }
func requestedAt(h int) prOpt {
	return func(p *domain.PullRequest) { p.ReviewRequested = true; p.ReviewRequestedAt = atPtr(h) }
}
func reviewerActivity(h int) prOpt {
	return func(p *domain.PullRequest) { p.LastReviewerActivityAt = atPtr(h) }
}

// file adds a changed file with the given additions and deletions.
func file(path string, add, del int, viewed bool) prOpt {
	return func(p *domain.PullRequest) {
		p.Files = append(p.Files, domain.ChangedFile{Path: path, Additions: add, Deletions: del, Viewed: viewed})
	}
}

// deletedFile adds an unviewed file the pull request deletes.
func deletedFile(path string, del int) prOpt {
	return func(p *domain.PullRequest) {
		deleted := true
		p.Files = append(p.Files, domain.ChangedFile{Path: path, Deletions: del, Deleted: &deleted})
	}
}

// lines adds one unviewed file with n added lines.
func lines(n int) prOpt { return file(fmt.Sprintf("src/f%d.go", n), n, 0, false) }

func lastReview(linesSince int) prOpt {
	return func(p *domain.PullRequest) {
		p.LastReview = &domain.LastReview{At: at(1), CommitSHA: "abc", ChangesSinceURL: "https://x/changes", LinesChangedSince: &linesSince}
	}
}

// lastReviewUncounted sets a last review at a commit other than the head
// whose lines changed since are unknown.
func lastReviewUncounted() prOpt {
	return func(p *domain.PullRequest) {
		p.HeadSHA = "def"
		p.LastReview = &domain.LastReview{At: at(1), CommitSHA: "abc", ChangesSinceURL: "https://x/changes"}
	}
}

func thread(t domain.Thread) prOpt {
	return func(p *domain.PullRequest) { p.Threads = append(p.Threads, t) }
}

func reviewer(login string, state domain.ReviewerState) prOpt {
	return func(p *domain.PullRequest) {
		p.Reviewers = append(p.Reviewers, domain.Reviewer{Login: login, State: state})
	}
}

// approvals sets the approvals given and the forge's required count, with
// the forge's verdict following the count; a required count of zero means
// the forge requires none.
func approvals(got, needed int) prOpt {
	return func(p *domain.PullRequest) {
		p.Approvals = got
		p.ApprovalRequirement = domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: needed, Met: got >= needed}
		if needed == 0 {
			p.ApprovalRequirement = domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}
		}
	}
}

// verdict sets the approvals given and a forge verdict without a count.
func verdict(got int, met bool) prOpt {
	return func(p *domain.PullRequest) {
		p.Approvals = got
		p.ApprovalRequirement = domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict, Met: met}
	}
}

func ci(s domain.CheckState) prOpt { return func(p *domain.PullRequest) { p.CheckStatus.State = s } }

func mergeable(s domain.MergeState) prOpt { return func(p *domain.PullRequest) { p.MergeState = s } }

func single(pr domain.PullRequest) domain.ReviewItem {
	return domain.ReviewItem{Repo: testRepo, PRs: []domain.PullRequest{pr}}
}

func stack(id string, prs ...domain.PullRequest) domain.ReviewItem {
	return domain.ReviewItem{Repo: testRepo, Stack: &domain.Stack{ID: id, Size: len(prs)}, PRs: prs}
}

func input(mode domain.DashboardMode, items ...domain.ReviewItem) DashboardInput {
	return DashboardInput{
		Mode:        mode,
		Filter:      domain.FilterAllOpen,
		ReadingPace: 300,
		Now:         now,
		Repos:       []RepoInput{{Repo: testRepo, Viewer: viewer, Items: items, Capabilities: allCaps}},
	}
}

// numbers lists the pull request numbers of the items, in order; a stack is
// written as its numbers joined by "+".
func numbers(v DashboardView) []string {
	var out []string
	for _, iv := range v.Items {
		s := ""
		for i, pv := range iv.PRs {
			if i > 0 {
				s += "+"
			}
			s += fmt.Sprint(pv.Number)
		}
		out = append(out, s)
	}
	return out
}
