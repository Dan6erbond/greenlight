package github

import (
	"context"
	"encoding/json"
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

// TestLiveSchemaProbe checks, against github.com and read-only, the schema
// fields and REST behaviour the client relies on: the native stack fields,
// whether REST's comparison accepts a two-dot range, and which commit a
// reply-only review carries. It runs with TestLiveReviewItems.
func TestLiveSchemaProbe(t *testing.T) {
	list := os.Getenv("GREENLIGHT_LIVE_GITHUB")
	if list == "" {
		t.Skip("set GREENLIGHT_LIVE_GITHUB=owner/name[,owner/name] to run against github.com")
	}
	ctx := context.Background()
	src := NewGHSource(cli.ExecRunner{}, 30*time.Second)
	servers, _ := src.Discover(ctx)
	var srv domain.Server
	var acc domain.Account
	for _, s := range servers {
		if s.Host == "github.com" {
			srv = s
			for _, a := range s.Accounts {
				if a.Active {
					acc = a
				}
			}
		}
	}
	if acc.Login == "" {
		t.Fatal("no active github.com account")
	}
	fc := fetch.NewClient(fetch.Options{})
	c := NewClient(srv, acc, tokenFunc(func(ctx context.Context) (string, error) { return src.Token(ctx, acc) }), provider.Deps{HTTP: fc.HTTP})

	for _, p := range strings.Split(list, ",") {
		owner, name, _ := strings.Cut(strings.TrimSpace(p), "/")
		res, err := c.query(ctx, `query($o: String!, $n: String!) {
  repository(owner: $o, name: $n) {
    open: pullRequests(last: 5, states: [OPEN]) { nodes { number stackEntry { position stack { id number baseRefName size } } } }
    prs: pullRequests(last: 25, states: [OPEN, MERGED]) { nodes { number headRefOid
      commits(last: 100) { nodes { commit { oid } } }
      reviews(last: 40) { nodes { state body submittedAt author { login } commit { oid }
        comments(first: 5) { nodes { replyTo { originalCommit { oid } commit { oid } } originalCommit { oid } commit { oid } } } } } } }
  }
}`, map[string]any{"o": owner, "n": name})
		if err != nil {
			t.Errorf("%s: probe query: %v", p, err)
			continue
		}
		for _, e := range res.Errors {
			t.Logf("%s: field error %v: %s", p, e.Path, e.Message)
		}
		var d struct {
			Repository struct {
				Open struct {
					Nodes []struct {
						Number     int             `json:"number"`
						StackEntry json.RawMessage `json:"stackEntry"`
					} `json:"nodes"`
				} `json:"open"`
				PRs struct {
					Nodes []struct {
						Number     int    `json:"number"`
						HeadRefOid string `json:"headRefOid"`
						Commits    struct {
							Nodes []struct {
								Commit struct{ Oid string } `json:"commit"`
							} `json:"nodes"`
						} `json:"commits"`
						Reviews struct {
							Nodes []struct {
								State       string                `json:"state"`
								Body        string                `json:"body"`
								SubmittedAt string                `json:"submittedAt"`
								Author      *login                `json:"author"`
								Commit      *struct{ Oid string } `json:"commit"`
								Comments    struct {
									Nodes []struct {
										ReplyTo *struct {
											OriginalCommit *struct{ Oid string } `json:"originalCommit"`
											Commit         *struct{ Oid string } `json:"commit"`
										} `json:"replyTo"`
										OriginalCommit *struct{ Oid string } `json:"originalCommit"`
									} `json:"nodes"`
								} `json:"comments"`
							} `json:"nodes"`
						} `json:"reviews"`
					} `json:"nodes"`
				} `json:"prs"`
			} `json:"repository"`
		}
		if err := json.Unmarshal(res.Data, &d); err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		for _, n := range d.Repository.Open.Nodes {
			t.Logf("%s: open #%d stackEntry = %s", p, n.Number, n.StackEntry)
		}
		oid := func(o *struct{ Oid string }) string {
			if o == nil {
				return "-"
			}
			return o.Oid[:min(7, len(o.Oid))]
		}
		compared := 0
		for _, pr := range d.Repository.PRs.Nodes {
			idx := map[string]int{}
			for i, cm := range pr.Commits.Nodes {
				idx[cm.Commit.Oid[:7]] = i
			}
			for _, rv := range pr.Reviews.Nodes {
				replyOnly := rv.State == "COMMENTED" && rv.Body == "" && len(rv.Comments.Nodes) > 0
				for _, cm := range rv.Comments.Nodes {
					if cm.ReplyTo == nil {
						replyOnly = false
					}
				}
				if !replyOnly {
					continue
				}
				cm := rv.Comments.Nodes[0]
				rc, root := oid(rv.Commit), oid(cm.ReplyTo.OriginalCommit)
				t.Logf("%s #%d reply-only review by %s at %s: review commit %s (index %d of %d), replied thread's original commit %s (index %d), reply's own original commit %s",
					p, pr.Number, loginOf(rv.Author), rv.SubmittedAt, rc, idx[rc], len(pr.Commits.Nodes), root, idx[root], oid(cm.OriginalCommit))
			}
			// Compare an older reviewed commit with the head, both ways.
			for _, rv := range pr.Reviews.Nodes {
				if compared >= 2 || rv.Commit == nil || rv.Commit.Oid == pr.HeadRefOid {
					continue
				}
				compared++
				for _, sep := range []string{"..", "..."} {
					var cmp struct {
						Status       string `json:"status"`
						AheadBy      int    `json:"ahead_by"`
						BehindBy     int    `json:"behind_by"`
						TotalCommits int    `json:"total_commits"`
						Files        []struct {
							Additions int `json:"additions"`
							Deletions int `json:"deletions"`
						} `json:"files"`
					}
					u := c.restURL(nil, "repos", owner, name, "compare", rv.Commit.Oid+sep+pr.HeadRefOid)
					_, err := c.getJSON(ctx, u, &cmp)
					lines := 0
					for _, f := range cmp.Files {
						lines += f.Additions + f.Deletions
					}
					t.Logf("%s #%d compare %s%s%s: err %v, status %q, ahead %d, behind %d, commits %d, files %d, lines %d",
						p, pr.Number, oid(rv.Commit), sep, pr.HeadRefOid[:7], err, cmp.Status, cmp.AheadBy, cmp.BehindBy, cmp.TotalCommits, len(cmp.Files), lines)
				}
				break
			}
		}
	}
}
