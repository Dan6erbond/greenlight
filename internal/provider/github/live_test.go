package github

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// TestLiveReviewItems reads real repos through the gh CLI's active
// github.com account. It only runs when GREENLIGHT_LIVE_GITHUB lists the
// repos (comma-separated owner/name), and it only reads.
func TestLiveReviewItems(t *testing.T) {
	list := os.Getenv("GREENLIGHT_LIVE_GITHUB")
	if list == "" {
		t.Skip("set GREENLIGHT_LIVE_GITHUB=owner/name[,owner/name] to run against github.com")
	}
	ctx := context.Background()
	src := NewGHSource(cli.ExecRunner{}, 30*time.Second)
	servers, problems := src.Discover(ctx)
	var srv domain.Server
	var acc domain.Account
	for _, s := range servers {
		if s.Host != "github.com" {
			continue
		}
		srv = s
		for _, a := range s.Accounts {
			if a.Active {
				acc = a
			}
		}
	}
	if acc.Login == "" {
		t.Fatalf("no active github.com account: %+v", problems)
	}
	acc.Provider, srv.Provider = domain.ProviderGitHub, domain.ProviderGitHub
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tracker := fetch.NewTracker(fetch.TrackerOptions{})
	fc := fetch.NewClient(fetch.Options{Cache: st, Tracker: tracker})
	deps := provider.Deps{HTTP: fc.HTTP, Cache: st}
	tokens := tokenFunc(func(ctx context.Context) (string, error) { return src.Token(ctx, acc) })

	var repos []domain.RepoRef
	for _, p := range strings.Split(list, ",") {
		repos = append(repos, domain.RepoRef{Provider: domain.ProviderGitHub, Host: "github.com", Account: acc.Login, FullPath: strings.TrimSpace(p)})
	}
	t.Logf("account %s", acc.Login)
	for run, label := range []string{"first sync", "unchanged refresh", "manual refresh"} {
		c := NewClient(srv, acc, tokens, deps)
		rctx := ctx
		if run == 2 {
			rctx = provider.WithManualRefresh(ctx)
		}
		start := time.Now()
		items, err := c.ReviewItems(rctx, repos)
		if err != nil {
			t.Errorf("%s: %v", label, err)
		}
		prs, files, threads, stacks, reviewers := 0, 0, 0, 0, 0
		for _, it := range items {
			if it.Stack != nil {
				stacks++
			}
			for _, pr := range it.PRs {
				prs++
				files += len(pr.Files)
				threads += len(pr.Threads)
				reviewers += len(pr.Reviewers)
				if run == 0 {
					t.Logf("  #%d %q by %s: %d files, checks %s, merge %s, behind %d, approvals %d (%+v), last review %v",
						pr.Number, pr.Title, pr.Author, len(pr.Files), pr.CheckStatus.State, pr.MergeState, pr.CommitsBehind,
						pr.Approvals, pr.ApprovalRequirement, pr.LastReview != nil)
				}
			}
		}
		t.Logf("%s: %d items, %d stacks, %d pull requests, %d files, %d threads, %d reviewers; GraphQL cost %d; %s",
			label, len(items), stacks, prs, files, threads, reviewers, c.GraphQLCost(), time.Since(start).Round(time.Millisecond))
		for _, s := range tracker.Status() {
			for _, b := range s.Budgets {
				t.Logf("  budget %s %s: %d of %d left", s.Host, b.Resource, b.Remaining, b.Limit)
			}
		}
	}

	c := NewClient(srv, acc, tokens, deps)
	gp, err := c.GeneratedPatterns(ctx, repos[0])
	t.Logf("generated patterns of %s: %v (err %v)", repos[0].FullPath, gp, err)
	found, err := c.SearchRepos(ctx, repos[0].FullPath)
	t.Logf("search %q: %d repos (err %v)", repos[0].FullPath, len(found), err)
	t.Logf("search and attributes GraphQL cost %d", c.GraphQLCost())
}

type tokenFunc func(ctx context.Context) (string, error)

func (f tokenFunc) Token(ctx context.Context) (string, error) { return f(ctx) }
func (tokenFunc) Forget()                                     {}
