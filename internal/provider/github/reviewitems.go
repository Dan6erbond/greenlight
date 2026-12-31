package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Dan6erbond/greenlight/internal/domain"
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
	// dirty marks the numbers in prs whose snapshot must be saved; patched
	// marks those of them that are a cached snapshot with only the volatile
	// fields (and the count of lines since the last review) brought up to
	// date, as opposed to fetched in full.
	dirty, patched map[int]bool
	// defaultBranch is the repo's default branch, from the listing.
	defaultBranch string
	// partial is set when the listing failed before reaching every open
	// pull request; truncated when it stopped at listPages.
	partial, truncated bool
	err                error
}

func (s *repoSync) fail(err error) {
	if s.err == nil {
		s.err = err
	}
}

// listFailed records a listing that failed part-way or not at all.
func (s *repoSync) listFailed(err error) {
	s.partial = true
	s.fail(err)
}

// target is one pull request to fetch with GraphQL.
type target struct {
	sync *repoSync
	l    provider.Listed
}

// ReviewItems implements provider.Client. One refresh costs:
//
//   - on GitHub Enterprise Server, once per server, one GraphQL query that
//     reads which optional fields the schema has (see schema);
//   - one REST request per repo (and per 100 open pull requests) to list the
//     open pull requests, which GitHub answers with a free 304 Not Modified
//     while the list is unchanged;
//   - one GraphQL query per 50 unchanged pull requests for what changes
//     without changing a pull request's updatedAt (checks, mergeability,
//     commits behind, stack), about one point each;
//   - one GraphQL query per 20 changed pull requests for their details,
//     about one point per pull request;
//   - one REST comparison per changed pull request the account reviewed at
//     an older commit, for the lines changed since, and per unchanged one
//     whose count failed on an earlier refresh.
//
// Once GitHub rejected the token twice, the sync's other requests fail
// right away (see withToken).
func (c *Client) ReviewItems(ctx context.Context, repos []domain.RepoRef) ([]domain.ReviewItem, error) {
	ctx = provider.WithTokenGuard(ctx)
	sc, schemaErr := c.schema(ctx)
	syncs := make([]*repoSync, len(repos))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for i, r := range repos {
		if r.Account == "" {
			r.Account = c.account.Login
		}
		s := &repoSync{ref: r, prs: map[int]domain.PullRequest{}, dirty: map[int]bool{}, patched: map[int]bool{},
			cached: map[int]store.CachedPullRequest{}}
		syncs[i] = s
		if schemaErr != nil {
			s.listFailed(schemaErr)
		}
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
			if provider.UnknownDeletions(s.cached[l.Number].PullRequest) {
				details = append(details, target{s, l})
				continue
			}
			s.prs[l.Number] = s.cached[l.Number].PullRequest
			volatile = append(volatile, target{s, l})
		}
		for _, l := range changed {
			details = append(details, target{s, l})
		}
	}
	for chunk := range slices.Chunk(volatile, volatileBatch) {
		details = append(details, c.fetchVolatile(ctx, sc, chunk, true)...)
	}
	full := map[*repoSync]map[int]bool{}
	for _, t := range details {
		if full[t.sync] == nil {
			full[t.sync] = map[int]bool{}
		}
		full[t.sync][t.l.Number] = true
	}
	for chunk := range slices.Chunk(details, detailBatch) {
		c.fetchDetails(ctx, sc, chunk)
	}
	// A count of lines since the last review that failed on an earlier
	// refresh is tried again; the rest of the snapshot is current.
	for _, t := range volatile {
		s, n := t.sync, t.l.Number
		pr := s.prs[n]
		if full[s][n] || !needsCount(pr) {
			continue
		}
		lr := *pr.LastReview
		pr.LastReview = &lr
		c.countSince(ctx, s, &pr)
		if !reflect.DeepEqual(pr.LastReview, s.prs[n].LastReview) {
			s.prs[n] = pr
			s.dirty[n], s.patched[n] = true, true
		}
	}

	now := c.deps.Clock.Now()
	var items []domain.ReviewItem
	var errs []error
	for _, s := range syncs {
		prs := make([]domain.PullRequest, 0, len(s.listed))
		open := make([]int, 0, len(s.listed))
		var save []domain.PullRequest
		if s.partial {
			// The listing failed part-way: show the cached pull requests
			// it did not reach.
			prs = append(prs, provider.Unlisted(s.listed, s.cached)...)
		}
		c.rebasePatches(ctx, s)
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
		items = append(items, provider.GroupStacks(s.ref, prs, s.defaultBranch)...)
		if len(save) > 0 {
			if err := c.deps.Cache.SaveCachedPullRequests(ctx, s.ref, save, now); err != nil {
				c.log.Warn("caching pull requests failed", "repo", s.ref.Key(), "error", err)
			}
		}
		if s.err != nil {
			errs = append(errs, &provider.RepoError{Repo: s.ref, Err: s.err})
			continue
		}
		// Past the page cap, the pull requests the listing did not reach
		// may still be open, so the cache keeps them.
		if !s.truncated {
			if err := c.deps.Cache.PruneCachedPullRequests(ctx, s.ref, open); err != nil {
				c.log.Warn("pruning cached pull requests failed", "repo", s.ref.Key(), "error", err)
			}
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

// rebasePatches applies the patched pull requests of a repo to their
// snapshots as stored now, just before they are saved: a viewed-state
// refresh (ViewedStates) may have saved newer files since this sync read
// the cache, which saving the whole older snapshot would undo. Only the
// fields a patch changes are taken over: checks, mergeability, commits
// behind, stack and the last review's count.
func (c *Client) rebasePatches(ctx context.Context, s *repoSync) {
	if len(s.patched) == 0 {
		return
	}
	stored, err := c.deps.Cache.CachedPullRequests(ctx, s.ref)
	if err != nil {
		c.log.Warn("reading cached pull requests failed", "repo", s.ref.Key(), "error", err)
		return
	}
	for _, cp := range stored {
		cur := cp.PullRequest
		n := cur.Number
		pr, ok := s.prs[n]
		if !ok || !s.patched[n] || !cur.UpdatedAt.Equal(pr.UpdatedAt) || cur.HeadSHA != pr.HeadSHA {
			continue
		}
		cur.CheckStatus, cur.MergeState, cur.CommitsBehind, cur.NativeStack = pr.CheckStatus, pr.MergeState, pr.CommitsBehind, pr.NativeStack
		cur.LastReview = pr.LastReview
		s.prs[n] = cur
	}
}

// restPull is what change detection reads from the REST list of open pull
// requests, plus the repo's default branch.
type restPull struct {
	NodeID    string    `json:"node_id"`
	Number    int       `json:"number"`
	UpdatedAt time.Time `json:"updated_at"`
	Head      struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Repo struct {
			DefaultBranch string `json:"default_branch"`
		} `json:"repo"`
	} `json:"base"`
}

// listRepo reads the repo's cached snapshots and lists its open pull
// requests through REST, page by page. The HTTP cache sends each page's
// ETag, so an unchanged page costs a free 304. A repo that already failed
// (the schema could not be read) only reads its cache.
func (c *Client) listRepo(ctx context.Context, s *repoSync) {
	owner, name, err := splitPath(s.ref.FullPath)
	if err != nil {
		s.listFailed(err)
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
	if s.err != nil {
		return
	}
	next := c.restURL(url.Values{"state": {"open"}, "per_page": {"100"}}, "repos", owner, name, "pulls")
	for page := 0; next != ""; page++ {
		if page == listPages {
			c.log.Warn("the repo has more open pull requests than Greenlight lists; the rest are left out",
				"repo", s.ref.Key(), "listed", len(s.listed))
			s.truncated = true
			return
		}
		var pulls []restPull
		resp, err := c.getJSON(ctx, next, &pulls)
		if isStatus(err, http.StatusNotFound, http.StatusGone) {
			s.listFailed(provider.ErrRepoNotFound)
			return
		}
		if err != nil {
			s.listFailed(fmt.Errorf("listing the open pull requests: %w", err))
			return
		}
		for _, p := range pulls {
			if s.defaultBranch == "" {
				s.defaultBranch = p.Base.Repo.DefaultBranch
			}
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
// When GitHub times out on the batch (see transient) and split is set, it
// tries both halves once on their own.
func (c *Client) fetchVolatile(ctx context.Context, sc schema, ts []target, split bool) []target {
	q := aliasedQuery("v", "Volatile", len(ts), "", volatileFragment(sc))
	res, err := c.query(ctx, q, compareVars(ts))
	var data map[string]json.RawMessage
	if err == nil {
		data, _, err = aliasData(res)
	}
	if err != nil && split && len(ts) > 1 && ctx.Err() == nil && transient(err) {
		half := len(ts) / 2
		return append(c.fetchVolatile(ctx, sc, ts[:half], false), c.fetchVolatile(ctx, sc, ts[half:], false)...)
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
		state := pr.CheckStatus.State
		if sc.checks {
			state = checkState("")
			if g.StatusCheckRollup != nil {
				state = checkState(g.StatusCheckRollup.State)
			}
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
		if sc.stacks {
			pr.NativeStack = nativeStack(g.StackEntry)
		}
		if volatileChanged(before, pr) {
			t.sync.prs[t.l.Number] = pr
			t.sync.dirty[t.l.Number], t.sync.patched[t.l.Number] = true, true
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
// threads. When GitHub fails the whole query in a way a smaller batch may
// pass (a timeout on a heavy batch, see transient), it tries both halves on
// their own.
func (c *Client) fetchDetails(ctx context.Context, sc schema, ts []target) {
	q := aliasedQuery("p", "PR", len(ts), "$login: String!", prFragment(sc))
	vars := compareVars(ts)
	vars["login"] = c.viewer()
	res, err := c.query(ctx, q, vars)
	var data map[string]json.RawMessage
	var msgs map[string]string
	if err == nil {
		data, msgs, err = aliasData(res)
	}
	if err != nil {
		if len(ts) > 1 && ctx.Err() == nil && transient(err) {
			half := len(ts) / 2
			c.fetchDetails(ctx, sc, ts[:half])
			c.fetchDetails(ctx, sc, ts[half:])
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
		if needsCount(pr) {
			c.countSince(ctx, t.sync, &pr)
		}
		t.sync.prs[pr.Number] = pr
		t.sync.dirty[pr.Number] = true
		delete(t.sync.patched, pr.Number)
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

// needsCount reports whether pr's last review lacks its count of lines
// changed since while the comparison may still answer.
func needsCount(pr domain.PullRequest) bool {
	lr := pr.LastReview
	return lr != nil && lr.ChangesSinceURL != "" && lr.LinesChangedSince == nil
}

// countSince fills in the lines changed since pr's last review. When GitHub
// cannot compare the two commits any more (404 or 422, for example after
// the reviewed commit was force-pushed away), the "changes since" link is
// dropped as dead and the count stays unknown. On any other failure the
// count stays unknown with the link kept, so the next refresh tries again.
func (c *Client) countSince(ctx context.Context, s *repoSync, pr *domain.PullRequest) {
	lr := pr.LastReview
	since, err := c.filesSince(ctx, s.ref, lr.CommitSHA, pr.HeadSHA, pr.Files)
	switch {
	case err == nil:
		n := since.Lines()
		lr.LinesChangedSince = &n
	case isStatus(err, http.StatusNotFound, http.StatusUnprocessableEntity):
		lr.ChangesSinceURL = ""
	default:
		c.log.Debug("comparing the reviewed commit with the head failed", "repo", s.ref.Key(), "error", err)
	}
}

// compareLimit is how many files GitHub lists in a comparison.
const compareLimit = 300

// filesSince lists what changed between the commit the account reviewed and
// the head, through REST's comparison of the two commits, which GitHub
// answers from the HTTP cache once fetched (the result of two commits never
// changes).
//
// REST compares three-dot only: from...to diffs the head against the merge
// base of the two commits, and GitHub answers a two-dot range with 404. So
// after the author merged or rebased onto a moved base branch, the lines
// can differ from the two-dot /changes/<from>..<to> page the link opens,
// and the comparison also holds what the base branch gained in between.
// So only the pull request's own files count. GitHub lists at most
// compareLimit files in a comparison, so a larger one is cut there.
func (c *Client) filesSince(ctx context.Context, repo domain.RepoRef, from, to string, files []domain.ChangedFile) (domain.FileRange, error) {
	owner, name, err := splitPath(repo.FullPath)
	if err != nil {
		return domain.FileRange{}, err
	}
	var cmp struct {
		Files []struct {
			Filename         string `json:"filename"`
			PreviousFilename string `json:"previous_filename"`
			Additions        int    `json:"additions"`
			Deletions        int    `json:"deletions"`
		} `json:"files"`
	}
	u := c.restURL(nil, "repos", owner, name, "compare", from+"..."+to)
	if _, err := c.getJSON(ctx, u, &cmp); err != nil {
		return domain.FileRange{}, err
	}
	own := make(map[string]bool, len(files))
	for _, f := range files {
		own[f.Path] = true
	}
	out := domain.FileRange{Files: []domain.RangeFile{}, Truncated: len(cmp.Files) >= compareLimit}
	for _, f := range cmp.Files {
		path := f.Filename
		if !own[path] {
			path = f.PreviousFilename
		}
		if path != "" && own[path] {
			out.Files = append(out.Files, domain.RangeFile{Path: path, Additions: f.Additions, Deletions: f.Deletions})
		}
	}
	return out, nil
}
