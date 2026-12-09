package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// repoSync is one repo's state during a ReviewItems call.
type repoSync struct {
	ref         domain.RepoRef
	owner, name string
	listed      []provider.Listed
	cached      map[int]store.CachedPullRequest
	// prs holds the fresh or patched pull requests by number; listed pull
	// requests missing here fall back to their cached snapshot.
	prs map[int]domain.PullRequest
	// dirty marks the numbers in prs whose snapshot must be saved.
	dirty map[int]bool
	err   error
}

func (s *repoSync) fail(err error) {
	if s.err == nil {
		s.err = err
	}
}

// target is one pull request to fetch with GraphQL.
type target struct {
	sync *repoSync
	l    provider.Listed
}

// ReviewItems implements provider.Client. One refresh costs:
//
//   - one REST request per repo (and per 100 open pull requests) to list the
//     open pull requests, which GitHub answers with a free 304 Not Modified
//     while the list is unchanged;
//   - one GraphQL query per 100 unchanged pull requests for what changes
//     without changing a pull request's updatedAt (checks, mergeability,
//     commits behind, stack), about one point each;
//   - one GraphQL query per 20 changed pull requests for their details,
//     about one point per pull request;
//   - one REST comparison per changed pull request the account reviewed at
//     an older commit, for the lines changed since.
func (c *Client) ReviewItems(ctx context.Context, repos []domain.RepoRef) ([]domain.ReviewItem, error) {
	syncs := make([]*repoSync, len(repos))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for i, r := range repos {
		if r.Account == "" {
			r.Account = c.account.Login
		}
		s := &repoSync{ref: r, prs: map[int]domain.PullRequest{}, dirty: map[int]bool{}, cached: map[int]store.CachedPullRequest{}}
		syncs[i] = s
		g.Go(func() error {
			c.listRepo(gctx, s)
			return nil
		})
	}
	_ = g.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var volatile, details []target
	for _, s := range syncs {
		if s.err != nil {
			continue
		}
		unchanged, changed := provider.Changed(s.listed, s.cached)
		for _, l := range unchanged {
			s.prs[l.Number] = s.cached[l.Number].PullRequest
			volatile = append(volatile, target{s, l})
		}
		for _, l := range changed {
			details = append(details, target{s, l})
		}
	}
	for chunk := range slices.Chunk(volatile, volatileBatch) {
		details = append(details, c.fetchVolatile(ctx, chunk)...)
	}
	for chunk := range slices.Chunk(details, detailBatch) {
		c.fetchDetails(ctx, chunk)
	}

	now := c.deps.Clock.Now()
	var items []domain.ReviewItem
	var errs []error
	for _, s := range syncs {
		prs := make([]domain.PullRequest, 0, len(s.listed))
		open := make([]int, 0, len(s.listed))
		var save []domain.PullRequest
		if s.err != nil && len(s.listed) == 0 {
			// The list itself failed: show what the cache has.
			for _, cp := range s.cached {
				prs = append(prs, cp.PullRequest)
			}
		}
		for _, l := range s.listed {
			open = append(open, l.Number)
			pr, ok := s.prs[l.Number]
			if !ok {
				cp, cached := s.cached[l.Number]
				if !cached {
					continue
				}
				pr = cp.PullRequest
			}
			prs = append(prs, pr)
			if s.dirty[l.Number] {
				save = append(save, pr)
			}
		}
		items = append(items, provider.GroupStacks(s.ref, prs)...)
		if len(save) > 0 {
			if err := c.deps.Cache.SaveCachedPullRequests(ctx, s.ref, save, now); err != nil {
				c.log.Warn("caching pull requests failed", "repo", s.ref.Key(), "error", err)
			}
		}
		if s.err != nil {
			errs = append(errs, &provider.RepoError{Repo: s.ref, Err: s.err})
			continue
		}
		if err := c.deps.Cache.PruneCachedPullRequests(ctx, s.ref, open); err != nil {
			c.log.Warn("pruning cached pull requests failed", "repo", s.ref.Key(), "error", err)
		}
		if err := c.deps.Cache.MarkRepoSynced(ctx, s.ref, now); err != nil {
			c.log.Warn("recording the sync failed", "repo", s.ref.Key(), "error", err)
		}
	}
	if items == nil {
		items = []domain.ReviewItem{}
	}
	return items, errors.Join(errs...)
}

// restPull is what change detection reads from the REST list of open pull
// requests.
type restPull struct {
	NodeID    string    `json:"node_id"`
	Number    int       `json:"number"`
	UpdatedAt time.Time `json:"updated_at"`
	Head      struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

// listRepo reads the repo's cached snapshots and lists its open pull
// requests through REST, page by page. The HTTP cache sends each page's
// ETag, so an unchanged page costs a free 304.
func (c *Client) listRepo(ctx context.Context, s *repoSync) {
	owner, name, err := splitPath(s.ref.FullPath)
	if err != nil {
		s.fail(err)
		return
	}
	s.owner, s.name = owner, name
	if cached, err := c.deps.Cache.CachedPullRequests(ctx, s.ref); err != nil {
		c.log.Warn("reading cached pull requests failed", "repo", s.ref.Key(), "error", err)
	} else {
		for _, cp := range cached {
			s.cached[cp.PullRequest.Number] = cp
		}
	}
	next := c.restURL(url.Values{"state": {"open"}, "per_page": {"100"}}, "repos", owner, name, "pulls")
	for page := 0; next != "" && page < listPages; page++ {
		var pulls []restPull
		resp, err := c.getJSON(ctx, next, &pulls)
		if isStatus(err, http.StatusNotFound, http.StatusGone) {
			s.fail(provider.ErrRepoNotFound)
			return
		}
		if err != nil {
			s.fail(fmt.Errorf("listing the open pull requests: %w", err))
			return
		}
		for _, p := range pulls {
			s.listed = append(s.listed, provider.Listed{
				Number: p.Number, ID: p.NodeID, UpdatedAt: p.UpdatedAt.UnixMilli(), HeadSHA: p.Head.SHA,
			})
		}
		next = nextLink(resp.Header.Get("Link"))
	}
}

var linkNext = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// nextLink returns the rel="next" URL of a Link header, or "".
func nextLink(h string) string {
	if m := linkNext.FindStringSubmatch(h); m != nil {
		return m[1]
	}
	return ""
}

// compareVars are the per-pull-request variables of an aliased query.
func compareVars(ts []target) map[string]any {
	vars := make(map[string]any, 2*len(ts)+1)
	for i, t := range ts {
		vars["i"+strconv.Itoa(i)] = t.l.ID
		vars["h"+strconv.Itoa(i)] = t.l.HeadSHA
	}
	return vars
}

// aliasData splits the data of an aliased query by alias and collects the
// errors that concern a whole alias (its node is null).
func aliasData(res gqlResult) (map[string]json.RawMessage, map[string]string, error) {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(res.Data, &data); err != nil {
		return nil, nil, fmt.Errorf("reading GitHub's GraphQL answer: %w", err)
	}
	msgs := map[string]string{}
	for _, e := range res.Errors {
		if len(e.Path) == 1 {
			msgs[e.alias()] = e.Message
		}
	}
	return data, msgs, nil
}

// fetchVolatile refreshes what changes without changing updatedAt for
// pull requests whose snapshot is otherwise current, and returns those that
// need their details fetched again after all: updated since the list was
// read, or newly failing checks, whose failing job only the details name.
func (c *Client) fetchVolatile(ctx context.Context, ts []target) []target {
	q := aliasedQuery("v", "Volatile", len(ts), "", volatileFragment(c.server.Capabilities.NativeStacks))
	res, err := c.query(ctx, q, compareVars(ts))
	var data map[string]json.RawMessage
	if err == nil {
		data, _, err = aliasData(res)
	}
	if err != nil {
		// The cached snapshots stay; the repos report the failure.
		for _, t := range ts {
			t.sync.fail(fmt.Errorf("refreshing checks and mergeability: %w", err))
		}
		return nil
	}
	var again []target
	for i, t := range ts {
		var g gqlPR
		raw := data["v"+strconv.Itoa(i)]
		if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &g) != nil || g.ID == "" {
			// Gone between the list and this query (or unreadable): fetch
			// it once more in full, which reports the reason.
			again = append(again, t)
			continue
		}
		pr := t.sync.prs[t.l.Number]
		if g.HeadRefOid != pr.HeadSHA || !parseTime(g.UpdatedAt).Equal(pr.UpdatedAt) {
			t.l.HeadSHA = g.HeadRefOid
			again = append(again, t)
			continue
		}
		state := checkState("")
		if g.StatusCheckRollup != nil {
			state = checkState(g.StatusCheckRollup.State)
		}
		if state == domain.ChecksFailing && pr.CheckStatus.State != domain.ChecksFailing {
			again = append(again, t)
			continue
		}
		before := pr
		if state != pr.CheckStatus.State {
			pr.CheckStatus.State = state
			if state != domain.ChecksFailing {
				pr.CheckStatus.FailingURL = ""
			}
			if state == domain.ChecksNone {
				pr.CheckStatus.URL = ""
			} else if pr.CheckStatus.URL == "" {
				pr.CheckStatus.URL = pr.URL + "/checks"
			}
		}
		pr.MergeState = mergeState(g.Mergeable)
		if g.BaseRef != nil && g.BaseRef.Compare != nil {
			pr.CommitsBehind = g.BaseRef.Compare.BehindBy
		}
		if c.server.Capabilities.NativeStacks {
			pr.NativeStack = nativeStack(g.StackEntry)
		}
		if volatileChanged(before, pr) {
			t.sync.prs[t.l.Number] = pr
			t.sync.dirty[t.l.Number] = true
		}
	}
	return again
}

func volatileChanged(a, b domain.PullRequest) bool {
	if a.CheckStatus != b.CheckStatus || a.MergeState != b.MergeState || a.CommitsBehind != b.CommitsBehind {
		return true
	}
	if (a.NativeStack == nil) != (b.NativeStack == nil) {
		return true
	}
	return a.NativeStack != nil && *a.NativeStack != *b.NativeStack
}

// fetchDetails fetches the full details of up to detailBatch pull requests
// in one query, with follow-up queries for long file lists and many
// threads. When GitHub fails the whole query (for example a timeout on a
// heavy batch), it tries both halves on their own.
func (c *Client) fetchDetails(ctx context.Context, ts []target) {
	q := aliasedQuery("p", "PR", len(ts), "$login: String!", prFragment(c.server.Capabilities.NativeStacks))
	vars := compareVars(ts)
	vars["login"] = c.viewer()
	res, err := c.query(ctx, q, vars)
	var data map[string]json.RawMessage
	var msgs map[string]string
	if err == nil {
		data, msgs, err = aliasData(res)
	}
	if err != nil {
		var rl *fetch.RateLimitError
		if len(ts) > 1 && ctx.Err() == nil && !errors.As(err, &rl) {
			half := len(ts) / 2
			c.fetchDetails(ctx, ts[:half])
			c.fetchDetails(ctx, ts[half:])
			return
		}
		for _, t := range ts {
			t.sync.fail(fmt.Errorf("fetching pull request details: %w", err))
		}
		return
	}
	for i, t := range ts {
		alias := "p" + strconv.Itoa(i)
		var g gqlPR
		raw := data[alias]
		if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &g) != nil || g.ID == "" {
			msg := msgs[alias]
			if msg == "" {
				msg = "GitHub returned nothing for it"
			}
			t.sync.fail(fmt.Errorf("pull request #%d: %s", t.l.Number, msg))
			continue
		}
		pr := c.toPullRequest(&g)
		if g.Files != nil && g.Files.PageInfo.HasNextPage {
			more, err := fetchPages[gqlFile](ctx, c, g.ID, "files", filesPage, "Files", filesFragment, g.Files.PageInfo.EndCursor)
			if err != nil {
				t.sync.fail(fmt.Errorf("pull request #%d: fetching more files: %w", pr.Number, err))
				continue
			}
			pr.Files = appendFiles(pr.Files, more)
		}
		if g.ReviewThreads != nil && g.ReviewThreads.PageInfo.HasNextPage {
			more, err := fetchPages[gqlThread](ctx, c, g.ID, "reviewThreads", threadsPage, "Threads", threadsFragment, g.ReviewThreads.PageInfo.EndCursor)
			if err != nil {
				t.sync.fail(fmt.Errorf("pull request #%d: fetching more threads: %w", pr.Number, err))
				continue
			}
			pr.Threads = c.appendThreads(pr.Threads, more)
		}
		noteThreadActivity(&pr)
		if lr := pr.LastReview; lr != nil && lr.CommitSHA != "" && lr.CommitSHA != pr.HeadSHA {
			lr.LinesChangedSince = c.linesSince(ctx, t.sync, lr.CommitSHA, pr.HeadSHA)
		}
		t.sync.prs[pr.Number] = pr
		t.sync.dirty[pr.Number] = true
	}
}

// fetchPages fetches the remaining pages of a pull request's connection
// (files or review threads), starting after the cursor.
func fetchPages[T any](ctx context.Context, c *Client, id, field string, first int, frag, fragment, after string) ([]T, error) {
	q := pageQuery(field, first, frag, fragment)
	var out []T
	for page := 0; after != "" && page < maxExtraPages; page++ {
		res, err := c.query(ctx, q, map[string]any{"id": id, "after": after})
		if err != nil {
			return nil, err
		}
		var d struct {
			Node map[string]*struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []T      `json:"nodes"`
			} `json:"node"`
		}
		if err := json.Unmarshal(res.Data, &d); err != nil {
			return nil, fmt.Errorf("reading GitHub's GraphQL answer: %w", err)
		}
		conn := d.Node[field]
		if conn == nil {
			return nil, fmt.Errorf("GitHub returned no %s", field)
		}
		out = append(out, conn.Nodes...)
		after = ""
		if conn.PageInfo.HasNextPage {
			after = conn.PageInfo.EndCursor
		}
	}
	return out, nil
}

// linesSince counts the lines added and deleted between the commit the
// account reviewed and the head, through REST's comparison of the two
// commits, which GitHub answers from the HTTP cache once fetched (the
// result of two commits never changes). It returns 0 when GitHub cannot
// compare them, for example after the reviewed commit was force-pushed
// away.
func (c *Client) linesSince(ctx context.Context, s *repoSync, from, to string) int {
	var cmp struct {
		Files []struct {
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"files"`
	}
	u := c.restURL(nil, "repos", s.owner, s.name, "compare", from+"..."+to)
	if _, err := c.getJSON(ctx, u, &cmp); err != nil {
		c.log.Debug("comparing the reviewed commit with the head failed", "repo", s.ref.Key(), "error", err)
		return 0
	}
	n := 0
	for _, f := range cmp.Files {
		n += f.Additions + f.Deletions
	}
	return n
}
