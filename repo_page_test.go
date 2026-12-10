package main

import (
	"errors"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store"
)

var appRepo = store.RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "acme/app"}

func TestRepoPageSyncsAndBuildsOneRepoWithItsStoredChoices(t *testing.T) {
	f := newDashboardFixture(t)
	f.gh["me"] = &fakeClient{
		items:  map[string][]domain.ReviewItem{"acme/app": {pr(1, file("main.go", 10))}},
		viewed: map[string][]domain.ChangedFile{"PR_1": {{Path: "main.go", Additions: 10, Viewed: true}}},
	}
	svc := f.b.dashboards

	// A repo that is not in the sidebar has no page.
	if _, err := svc.RepoFromCache(f.ctx, appRepo, RepoViewOptions{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("RepoFromCache of a repo not in the sidebar: error = %v, want ErrNotFound", err)
	}
	if _, err := f.b.settings.AddSidebarRepo(f.ctx, pin("github", "github.com", "me", "acme/app")); err != nil {
		t.Fatal(err)
	}

	res, err := svc.SyncRepo(f.ctx, appRepo, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Repos) != 1 || res.Repos[0].Problem != nil || res.SyncedAt == nil {
		t.Fatalf("SyncRepo = %+v", res)
	}
	if len(f.events) != 2 || f.events[0].RepoKey != "github:github.com/acme/app" || f.events[0].DashboardID != 0 ||
		f.events[1].State != SyncSucceeded {
		t.Fatalf("events = %+v; want a start and a success for the repo page", f.events)
	}

	got, err := svc.RepoFromCache(f.ctx, appRepo, RepoViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Repo.Account != "me" || got.View.Mode != domain.ModeReviewing || len(got.View.Items) != 1 ||
		got.View.Reviewing.RemainingLines != 10 || got.View.Items[0].Repo.URL != "https://github.com/acme/app" {
		t.Fatalf("RepoFromCache = %+v", got)
	}

	// The page's override, then its stored choice, switch the mode.
	mine, err := svc.RepoFromCache(f.ctx, appRepo, RepoViewOptions{Mode: domain.ModeMyPRs})
	if err != nil {
		t.Fatal(err)
	}
	if mine.View.Mode != domain.ModeMyPRs || mine.View.Sort != domain.SortNeedsMyAction || !mine.View.ShowDrafts || len(mine.View.Items) != 0 {
		t.Fatalf("My PRs override = mode %s, sort %s, drafts %v, %d items", mine.View.Mode, mine.View.Sort, mine.View.ShowDrafts, len(mine.View.Items))
	}
	if _, err := f.b.settings.SaveRepoView(f.ctx, appRepo, store.RepoViewInput{Mode: domain.ModeMyPRs}); err != nil {
		t.Fatal(err)
	}
	if stored, _ := svc.RepoFromCache(f.ctx, appRepo, RepoViewOptions{}); stored.View.Mode != domain.ModeMyPRs {
		t.Fatalf("stored mode = %s; want My PRs", stored.View.Mode)
	}

	// "Viewed" states are refreshed only while the page is in "Reviewing".
	if err := svc.RefreshRepoViewed(f.ctx, appRepo); err != nil || f.gh["me"].viewedCalls != 0 {
		t.Fatalf("RefreshRepoViewed in My PRs: %v, %d viewed calls", err, f.gh["me"].viewedCalls)
	}
	if _, err := f.b.settings.SaveRepoView(f.ctx, appRepo, store.RepoViewInput{Mode: domain.ModeReviewing}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RefreshRepoViewed(f.ctx, appRepo); err != nil || f.gh["me"].viewedCalls != 1 {
		t.Fatalf("RefreshRepoViewed in Reviewing: %v, %d viewed calls", err, f.gh["me"].viewedCalls)
	}
	if after, _ := svc.RepoFromCache(f.ctx, appRepo, RepoViewOptions{}); after.View.Reviewing.RemainingLines != 0 {
		t.Fatalf("remaining lines = %d; want 0 after the viewed refresh", after.View.Reviewing.RemainingLines)
	}
}

func TestRepoPageReadsAPinnedRepoThroughTheDashboardsAccount(t *testing.T) {
	f := newDashboardFixture(t)
	f.gh["work"] = &fakeClient{errs: map[string]error{"acme/app": errors.New("the forge could not be reached")}}
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "work", "acme/app"))
	f.sync(t, d.ID, false)

	// The dashboard's failed sync shows on the repo page too, since both
	// read the repo through the same account.
	got, err := f.b.dashboards.RepoFromCache(f.ctx, appRepo, RepoViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Repo.Account != "work" || got.Repos[0].Problem == nil || got.Repos[0].Problem.Kind != RepoSyncFailed {
		t.Fatalf("RepoFromCache = %+v", got)
	}
	if _, err := f.b.dashboards.SyncRepo(f.ctx, appRepo, false); err != nil {
		t.Fatal(err)
	}
	if last := f.events[len(f.events)-1]; last.State != SyncFailed || last.Message != "The repo could not be synced. acme/app: The forge could not be reached." {
		t.Fatalf("last event = %+v", last)
	}
}

// A repo page and a dashboard that show the same repo share its lock: the
// repo page's sync waits until the dashboard's has fetched the repo, so the
// two never fetch it at the same time. An automatic repo page sync then
// reads the repo from the cache instead of fetching it again; a manual one
// fetches it again.
func TestRepoPageAndDashboardNeverSyncTheSameRepoAtOnce(t *testing.T) {
	for _, manual := range []bool{false, true} {
		name := "automatic"
		if manual {
			name = "manual"
		}
		t.Run(name, func(t *testing.T) {
			f := newDashboardFixture(t)
			c := &fakeClient{
				items:   map[string][]domain.ReviewItem{"acme/app": {pr(1, file("main.go", 10))}},
				started: make(chan struct{}, 2),
				gate:    make(chan struct{}),
			}
			f.gh["me"] = c
			d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
			svc := f.b.dashboards

			dashboard := make(chan error, 1)
			go func() {
				_, err := svc.SyncDashboard(f.ctx, d.ID, false)
				dashboard <- err
			}()
			<-c.started

			type result struct {
				res RepoPageSync
				err error
			}
			repo := make(chan result, 1)
			go func() {
				res, err := svc.SyncRepo(f.ctx, appRepo, manual)
				repo <- result{res, err}
			}()
			// Wait until the repo page's round runs, then give it time to
			// reach the client if nothing held it back.
			for {
				svc.mu.Lock()
				_, running := svc.rounds[repoTarget(appRepo).key()]
				svc.mu.Unlock()
				if running {
					break
				}
				time.Sleep(time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond)
			select {
			case <-c.started:
				t.Fatal("the repo page fetched the repo while the dashboard was fetching it")
			default:
			}

			close(c.gate)
			if err := <-dashboard; err != nil {
				t.Fatal(err)
			}
			r := <-repo
			if r.err != nil {
				t.Fatal(r.err)
			}
			if len(r.res.Repos) != 1 || r.res.Repos[0].Problem != nil || r.res.SyncedAt == nil {
				t.Fatalf("SyncRepo = %+v", r.res)
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			want := 1
			if manual {
				want = 2
			}
			if c.calls != want || c.maxInFlight != 1 || c.manual != manual {
				t.Fatalf("ReviewItems calls %d, at most %d at once, last manual %v; want %d one after the other",
					c.calls, c.maxInFlight, c.manual, want)
			}
			got, err := svc.RepoFromCache(f.ctx, appRepo, RepoViewOptions{})
			if err != nil || len(got.View.Items) != 1 {
				t.Fatalf("RepoFromCache = %+v, %v; want the dashboard's pull request", got, err)
			}
		})
	}
}
