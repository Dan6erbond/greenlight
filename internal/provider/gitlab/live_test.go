package gitlab

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// TestLiveReviewItems reads real projects through the glab CLI's login. It
// only runs when GREENLIGHT_LIVE_GITLAB lists the projects as
// host/group/project, comma-separated, all on one host, and it only reads.
func TestLiveReviewItems(t *testing.T) {
	list := os.Getenv("GREENLIGHT_LIVE_GITLAB")
	if list == "" {
		t.Skip("set GREENLIGHT_LIVE_GITLAB=host/group/project[,host/group/project] to run against a GitLab server")
	}
	var host string
	var paths []string
	for _, e := range strings.Split(list, ",") {
		h, p, ok := strings.Cut(strings.TrimSpace(e), "/")
		if !ok || (host != "" && h != host) {
			t.Fatalf("%q is not host/group/project on one host", e)
		}
		host = h
		paths = append(paths, p)
	}
	ctx := context.Background()
	src := NewGlabSource(cli.ExecRunner{}, 30*time.Second)
	servers, problems := src.Discover(ctx)
	var srv domain.Server
	for _, s := range servers {
		if s.Host == host {
			srv = s
		}
	}
	if len(srv.Accounts) == 0 {
		t.Fatalf("glab has no login on %s: %+v", host, problems)
	}
	acc := srv.Accounts[0]
	acc.Provider, srv.Provider = domain.ProviderGitLab, domain.ProviderGitLab
	srv.Capabilities = (&Provider{}).Capabilities()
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
	for _, p := range paths {
		repos = append(repos, domain.RepoRef{Provider: domain.ProviderGitLab, Host: host, Account: acc.Login, FullPath: p})
	}
	t.Logf("account %s", acc.Login)
	for run, label := range []string{"first sync", "unchanged refresh", "manual refresh"} {
		c, err := NewClient(srv, acc, tokens, deps)
		if err != nil {
			t.Fatal(err)
		}
		rctx := ctx
		if run == 2 {
			rctx = provider.WithManualRefresh(ctx)
		}
		start := time.Now()
		items, err := c.ReviewItems(rctx, repos)
		if err != nil {
			t.Errorf("%s: %v", label, err)
		}
		prs, files, viewed, threads, stacks, reviewers, reviewed := 0, 0, 0, 0, 0, 0, 0
		for _, it := range items {
			if it.Stack != nil {
				stacks++
			}
			for _, pr := range it.PRs {
				prs++
				files += len(pr.Files)
				threads += len(pr.Threads)
				reviewers += len(pr.Reviewers)
				for _, f := range pr.Files {
					if f.Viewed {
						viewed++
					}
				}
				if pr.LastReview != nil {
					reviewed++
				}
				if run == 0 {
					lr := "none"
					if pr.LastReview != nil {
						lines := "?"
						if n := pr.LastReview.LinesChangedSince; n != nil {
							lines = strconv.Itoa(*n)
						}
						lr = pr.LastReview.At.Format(time.DateTime) + " +" + lines + " " + pr.LastReview.ChangesSinceURL
					}
					t.Logf("  !%d %q by %s: %d files, checks %s, merge %s, behind %d, approvals %d (%+v), threads %d, last review %s",
						pr.Number, pr.Title, pr.Author, len(pr.Files), pr.CheckStatus.State, pr.MergeState, pr.CommitsBehind,
						pr.Approvals, pr.ApprovalRequirement, len(pr.Threads), lr)
				}
			}
		}
		t.Logf("%s: %d items, %d stacks, %d merge requests, %d files (%d viewed), %d threads, %d reviewers, %d reviewed by me; %d requests; %s",
			label, len(items), stacks, prs, files, viewed, threads, reviewers, reviewed, c.Requests(), time.Since(start).Round(time.Millisecond))
		for _, s := range tracker.Status() {
			for _, b := range s.Budgets {
				t.Logf("  budget %s %s: %d of %d left", s.Host, b.Resource, b.Remaining, b.Limit)
			}
		}
	}

	c, err := NewClient(srv, acc, tokens, deps)
	if err != nil {
		t.Fatal(err)
	}
	gp, err := c.GeneratedPatterns(ctx, repos[0])
	t.Logf("generated patterns of %s: %v (err %v)", repos[0].FullPath, gp, err)
	found, err := c.SearchRepos(ctx, repos[0].FullPath)
	t.Logf("search %q: %d projects (err %v)", repos[0].FullPath, len(found), err)
	t.Logf("search and attributes: %d requests", c.Requests())
}

type tokenFunc func(ctx context.Context) (string, error)

func (f tokenFunc) Token(ctx context.Context) (string, error) { return f(ctx) }
func (tokenFunc) Forget()                                     {}
