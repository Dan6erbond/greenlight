package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// settleTime is how long after a merge request's updatedAt its snapshot must
// have been fetched to be trusted while updatedAt stays the same. GitLab does
// not move updatedAt again for a comment, a review or approvals reset by a
// push that follows the last change within a minute, so a snapshot fetched in
// that minute may lack them. The second minute leaves room for clocks that
// differ and for a long sync, which records its end as the fetch time.
const settleTime = 2 * time.Minute

// repoSync is one project's state during a ReviewItems call.
type repoSync struct {
	ref    domain.RepoRef
	listed []provider.Listed
	// info is the listing's data by number, for the fields that change
	// without changing updatedAt.
	info map[int]gqlListed
	// branches are the target branches whose heads the listing reads, and
	// heads their head commits.
	branches []string
	heads    map[string]string
	cached   map[int]store.CachedPullRequest

	mu sync.Mutex
	// prs holds the fresh or patched merge requests by number; listed ones
	// missing here fall back to their cached snapshot.
	prs map[int]domain.PullRequest
	// dirty marks the numbers in prs whose snapshot must be saved.
	dirty map[int]bool
	// defaultBranch is the project's default branch, from the listing.
	defaultBranch string
	// partial is set when the listing failed before reaching every open
	// merge request; truncated when it stopped at listPages.
	partial, truncated bool
	err                error
}

func (s *repoSync) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
}

// listFailed records a listing that failed part-way or not at all.
func (s *repoSync) listFailed(err error) {
	s.mu.Lock()
	s.partial = true
	s.mu.Unlock()
	s.fail(err)
}

func (s *repoSync) set(pr domain.PullRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prs[pr.Number] = pr
	s.dirty[pr.Number] = true
}

// ReviewItems implements provider.Client. One refresh costs:
//
//   - one GraphQL query per four projects or so (and per 100 more open merge
//     requests of a project) that lists the open merge requests with what
//     changes without changing their updatedAt (pipeline, conflicts, whether
//     they diverged from the target branch) and the heads of the target
//     branches;
//   - one GraphQL query per 10 changed merge requests of a project for
//     their details, discussions included; one fetched right after its last
//     change counts as changed once more (see settleTime), and so does one
//     whose pipeline started to fail or stopped at a manual job;
//   - for each merge request whose head moved and that has a file without
//     added lines: one REST request (per 100 files) that says which of its
//     files are deleted, and once more when that failed;
//   - for each changed merge request by someone else that the account
//     reviewed: one REST request for its diff versions and, when it changed
//     since that review, one to three for the changes between the two
//     versions (see changesSince), whose result the snapshot keeps;
//   - one REST request per merge request of the account's whose commits
//     behind the target branch went stale (it diverged, and it or its
//     target branch moved, or its target branch is not tracked and the
//     count is still 0);
//   - for each unchanged merge request whose last review could not be
//     mapped or counted on an earlier refresh, the same requests again.
//
// GitLab counts every request against its rate limit, 304 Not Modified
// included, so an unchanged refresh costs the listing queries and nothing
// else.
func (c *Client) ReviewItems(ctx context.Context, repos []domain.RepoRef) ([]domain.ReviewItem, error) {
	ctx = provider.WithTokenGuard(ctx)
	syncs := make([]*repoSync, len(repos))
	for i, r := range repos {
		if r.Account == "" {
			r.Account = c.account.Login
		}
		s := &repoSync{ref: r, info: map[int]gqlListed{}, heads: map[string]string{},
			cached: map[int]store.CachedPullRequest{}, prs: map[int]domain.PullRequest{}, dirty: map[int]bool{}}
		syncs[i] = s
		c.loadCache(ctx, s)
	}
	c.list(ctx, syncs)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var details, recount, undecided []target
	var behind []behindJob
	for _, s := range syncs {
		if s.err != nil {
			continue
		}
		unchanged, changed := provider.Changed(s.listed, s.cached)
		for _, l := range unchanged {
			t := target{s, l}
			if cp := s.cached[l.Number]; cp.FetchedAt.Before(cp.PullRequest.UpdatedAt.Add(settleTime)) {
				details = append(details, t)
				continue
			}
			again, job := c.patchVolatile(t)
			if again {
				details = append(details, t)
				continue
			}
			if job != nil {
				behind = append(behind, *job)
			}
			if cp := s.cached[l.Number].PullRequest; !cp.AuthoredByMe && incompleteReview(cp) {
				recount = append(recount, t)
			}
			if provider.UnknownDeletions(s.cached[l.Number].PullRequest) {
				undecided = append(undecided, t)
			}
		}
		for _, l := range changed {
			details = append(details, target{s, l})
		}
	}
	c.countBehind(ctx, behind)
	c.retryLastReviews(ctx, recount)
	c.retryDeleted(ctx, undecided)
	c.fetchAllDetails(ctx, details)

	now := c.deps.Clock.Now()
	var items []domain.ReviewItem
	var errs []error
	for _, s := range syncs {
		prs := make([]domain.PullRequest, 0, len(s.listed))
		open := make([]int, 0, len(s.listed))
		var save []domain.PullRequest
		if s.partial {
			// The listing failed part-way: show the cached merge requests
			// it did not reach.
			prs = append(prs, provider.Unlisted(s.listed, s.cached)...)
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
		items = append(items, provider.GroupStacks(s.ref, prs, s.defaultBranch)...)
		if len(save) > 0 {
			if err := c.deps.Cache.SaveCachedPullRequests(ctx, s.ref, save, now); err != nil {
				c.log.Warn("caching merge requests failed", "repo", s.ref.Key(), "error", err)
			}
		}
		if s.err != nil {
			errs = append(errs, &provider.RepoError{Repo: s.ref, Err: s.err})
			continue
		}
		// Past the page cap, the merge requests the listing did not reach
		// may still be open, so the cache keeps them.
		if !s.truncated {
			if err := c.deps.Cache.PruneCachedPullRequests(ctx, s.ref, open); err != nil {
				c.log.Warn("pruning cached merge requests failed", "repo", s.ref.Key(), "error", err)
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

// loadCache reads a project's cached snapshots and picks the target
// branches whose heads the listing reads: those of the cached merge
// requests, most used first.
func (c *Client) loadCache(ctx context.Context, s *repoSync) {
	cached, err := c.deps.Cache.CachedPullRequests(ctx, s.ref)
	if err != nil {
		c.log.Warn("reading cached merge requests failed", "repo", s.ref.Key(), "error", err)
		return
	}
	uses := map[string]int{}
	for _, cp := range cached {
		s.cached[cp.PullRequest.Number] = cp
		if b := cp.PullRequest.BaseBranch; b != "" {
			if uses[b] == 0 {
				s.branches = append(s.branches, b)
			}
			uses[b]++
		}
	}
	slices.SortStableFunc(s.branches, func(a, b string) int {
		if uses[a] != uses[b] {
			return uses[b] - uses[a]
		}
		if a < b {
			return -1
		}
		return 1
	})
	if len(s.branches) > maxBranches {
		s.branches = s.branches[:maxBranches]
	}
}

// list runs the listing queries, packing projects into each query up to
// the complexity budget. When GitLab rejects a query as a whole in a way
// two halves may pass (see splittable), for example as too complex, the
// projects are listed again in two halves.
func (c *Client) list(ctx context.Context, syncs []*repoSync) {
	var chunk []*repoSync
	cost := 0
	for _, s := range syncs {
		if s.ref.FullPath == "" {
			s.listFailed(fmt.Errorf("the repo has no path"))
			continue
		}
		sc := listCost + branchCost*len(s.branches)
		if len(chunk) > 0 && cost+sc > listBudget {
			c.listChunk(ctx, chunk)
			chunk, cost = nil, 0
		}
		chunk = append(chunk, s)
		cost += sc
	}
	if len(chunk) > 0 {
		c.listChunk(ctx, chunk)
	}
}

func (c *Client) listChunk(ctx context.Context, syncs []*repoSync) {
	projects := make([]listProject, len(syncs))
	for i, s := range syncs {
		projects[i] = listProject{path: s.ref.FullPath, branches: s.branches}
	}
	q, vars := listingQuery(projects)
	res, err := c.query(ctx, q, vars)
	var data map[string]json.RawMessage
	var msgs map[string]string
	if err == nil {
		data, msgs, err = aliasData(res)
	}
	if err != nil {
		if len(syncs) > 1 && ctx.Err() == nil && splittable(err) {
			half := len(syncs) / 2
			c.listChunk(ctx, syncs[:half])
			c.listChunk(ctx, syncs[half:])
			return
		}
		for _, s := range syncs {
			s.listFailed(fmt.Errorf("listing the open merge requests: %w", err))
		}
		return
	}
	for i, s := range syncs {
		alias := "r" + strconv.Itoa(i)
		raw := data[alias]
		var p gqlListProject
		if len(raw) == 0 || string(raw) == "null" {
			if m := msgs[alias]; m != "" {
				s.listFailed(fmt.Errorf("listing the open merge requests: %s", m))
			} else {
				s.listFailed(provider.ErrRepoNotFound)
			}
			continue
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			s.listFailed(fmt.Errorf("reading GitLab's listing: %w", err))
			continue
		}
		_ = json.Unmarshal(p.Repository["rootRef"], &s.defaultBranch)
		for j, b := range s.branches {
			var h *struct {
				SHA string `json:"sha"`
			}
			if json.Unmarshal(p.Repository["h"+strconv.Itoa(j)], &h) == nil && h != nil {
				s.heads[b] = h.SHA
			}
		}
		c.addListed(s, p.MergeRequests.Nodes)
		after := ""
		if p.MergeRequests.PageInfo.HasNextPage {
			after = p.MergeRequests.PageInfo.EndCursor
		}
		for page := 1; after != ""; page++ {
			if page == listPages {
				c.log.Warn("the project has more open merge requests than Greenlight lists; the rest are left out",
					"repo", s.ref.Key(), "listed", len(s.listed))
				s.truncated = true
				break
			}
			res, err := c.query(ctx, listingPageQuery, map[string]any{"p": s.ref.FullPath, "after": after})
			var d struct {
				Project *struct {
					MergeRequests mrConn[gqlListed] `json:"mergeRequests"`
				} `json:"project"`
			}
			if err == nil {
				err = json.Unmarshal(res.Data, &d)
			}
			if err == nil && d.Project == nil {
				err = provider.ErrRepoNotFound
			}
			if err != nil {
				s.listFailed(fmt.Errorf("listing more open merge requests: %w", err))
				break
			}
			c.addListed(s, d.Project.MergeRequests.Nodes)
			after = ""
			if d.Project.MergeRequests.PageInfo.HasNextPage {
				after = d.Project.MergeRequests.PageInfo.EndCursor
			}
		}
	}
}

func (c *Client) addListed(s *repoSync, nodes []gqlListed) {
	for _, n := range nodes {
		number, err := strconv.Atoi(n.IID)
		if err != nil {
			continue
		}
		s.info[number] = n
		s.listed = append(s.listed, provider.Listed{
			Number: number, ID: n.ID, UpdatedAt: parseTime(n.UpdatedAt).UnixMilli(), HeadSHA: n.DiffHeadSha,
		})
	}
}

// target is one merge request whose details to fetch.
type target struct {
	sync *repoSync
	l    provider.Listed
}

// behindJob is one merge request whose commits behind to count again.
type behindJob struct {
	sync *repoSync
	pr   domain.PullRequest
	head string
}

// patchVolatile brings an unchanged merge request's cached snapshot up to
// date with the listing: its pipeline, conflicts and commits behind. It
// reports whether the details must be fetched after all (a newly failing
// pipeline, whose failing job only the details name, one that stopped at a
// manual job, or a thread resolved or reopened, which need not change
// updatedAt), or returns the job that
// counts the commits behind again.
func (c *Client) patchVolatile(t target) (again bool, job *behindJob) {
	s := t.sync
	info := s.info[t.l.Number]
	pr := s.cached[t.l.Number].PullRequest
	if n := info.ResolvedDiscussionsCount; n != nil && *n != resolvedThreads(pr) {
		return true, nil
	}
	state := checkState(info.HeadPipeline)
	if state == domain.ChecksFailing && pr.CheckStatus.State != domain.ChecksFailing {
		return true, nil
	}
	before := pr
	switch {
	case state == domain.ChecksFailing:
		if c.webURL(info.HeadPipeline.Path) != pr.CheckStatus.URL {
			// Another failing pipeline (a retry): its failing job is unknown.
			return true, nil
		}
	case state == domain.ChecksManual:
		// The listing does not read the jobs, so only the details know
		// whether a required one failed before the pipeline stopped. They are
		// fetched once, when it stops.
		if known := pr.CheckStatus.State; known != domain.ChecksManual && known != domain.ChecksFailing || c.webURL(info.HeadPipeline.Path) != pr.CheckStatus.URL {
			return true, nil
		}
	default:
		pr.CheckStatus = c.checkStatus(info.HeadPipeline, false)
	}
	pr.MergeState = mergeState(info.Conflicts, info.DetailedMergeStatus)
	// Only "My PRs" shows the commits behind. A target branch the listing
	// does not track has no known head, so a count still at 0 is taken
	// without one.
	head := s.heads[pr.BaseBranch]
	switch {
	case !info.DivergedFromTargetBranch:
		pr.CommitsBehind = 0
	case !pr.AuthoredByMe:
	case head != "" && pr.BaseSHA != head, pr.CommitsBehind == 0:
		job = &behindJob{sync: s, pr: pr, head: head}
	}
	if pr.CheckStatus != before.CheckStatus || pr.MergeState != before.MergeState || pr.CommitsBehind != before.CommitsBehind {
		s.set(pr)
	} else {
		s.mu.Lock()
		s.prs[pr.Number] = pr
		s.mu.Unlock()
	}
	return false, job
}

// resolvedThreads counts a snapshot's resolved threads, which the listing's
// resolvedDiscussionsCount matches while no thread was resolved or reopened
// since.
func resolvedThreads(pr domain.PullRequest) int {
	n := 0
	for _, th := range pr.Threads {
		if th.Resolved {
			n++
		}
	}
	return n
}

// countBehind counts the commits behind of the given merge requests again,
// a few at a time.
func (c *Client) countBehind(ctx context.Context, jobs []behindJob) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for _, j := range jobs {
		g.Go(func() error {
			n, err := c.divergedCount(gctx, j.sync.ref.FullPath, j.pr.Number)
			if err != nil {
				c.log.Debug("counting the commits behind failed", "repo", j.sync.ref.Key(), "number", j.pr.Number, "error", err)
				return nil
			}
			pr := j.pr
			pr.CommitsBehind, pr.BaseSHA = n, j.head
			j.sync.set(pr)
			return nil
		})
	}
	_ = g.Wait()
}

// fetchAllDetails fetches the details of the targets, up to detailBatch of
// one project per query, and fewer when the heads of the target branches
// the listing did not read (see fetchDetails) would take the query past
// the complexity budget.
func (c *Client) fetchAllDetails(ctx context.Context, ts []target) {
	byRepo := map[*repoSync][]target{}
	var order []*repoSync
	for _, t := range ts {
		if _, ok := byRepo[t.sync]; !ok {
			order = append(order, t.sync)
		}
		byRepo[t.sync] = append(byRepo[t.sync], t)
	}
	for _, s := range order {
		var chunk []target
		var branches []string
		for _, t := range byRepo[s] {
			b := s.info[t.l.Number].TargetBranch
			_, known := s.heads[b]
			nb := len(branches)
			if b != "" && !known && !slices.Contains(branches, b) {
				nb++
			}
			if len(chunk) > 0 && (len(chunk) == detailBatch || detailCost*(len(chunk)+1)+branchCost*nb > detailBudget) {
				c.fetchDetails(ctx, s, chunk)
				chunk, branches = nil, nil
				if _, known = s.heads[b]; b != "" && !known {
					branches = append(branches, b)
				}
			} else if nb > len(branches) {
				branches = append(branches, b)
			}
			chunk = append(chunk, t)
		}
		if len(chunk) > 0 {
			c.fetchDetails(ctx, s, chunk)
		}
	}
}

// fetchDetails fetches the details of up to detailBatch merge requests of
// one project in one query, then their further discussions, diff versions
// and commits behind. When GitLab fails the whole query in a way two halves
// may pass (see splittable), it tries both halves on their own.
func (c *Client) fetchDetails(ctx context.Context, s *repoSync, ts []target) {
	iids := make([]string, len(ts))
	vars := map[string]any{"p": s.ref.FullPath}
	var branches []string
	for i, t := range ts {
		iids[i] = strconv.Itoa(t.l.Number)
		// The heads of target branches the listing did not read, so the
		// commits behind are counted against a known head.
		b := s.info[t.l.Number].TargetBranch
		if _, known := s.heads[b]; b != "" && !known && !slices.Contains(branches, b) {
			vars["b"+strconv.Itoa(len(branches))] = b
			branches = append(branches, b)
		}
	}
	vars["iids"] = iids
	res, err := c.query(ctx, detailQuery(len(ts), len(branches)), vars)
	var d struct {
		Project *struct {
			MergeRequests struct {
				Nodes []gqlMR `json:"nodes"`
			} `json:"mergeRequests"`
			Repository map[string]*struct {
				SHA string `json:"sha"`
			} `json:"repository"`
		} `json:"project"`
	}
	if err == nil {
		if err = json.Unmarshal(res.Data, &d); err == nil && d.Project == nil {
			err = provider.ErrRepoNotFound
		}
	}
	if err != nil {
		if len(ts) > 1 && ctx.Err() == nil && splittable(err) {
			half := len(ts) / 2
			c.fetchDetails(ctx, s, ts[:half])
			c.fetchDetails(ctx, s, ts[half:])
			return
		}
		s.fail(fmt.Errorf("fetching merge request details: %w", err))
		return
	}
	for j, b := range branches {
		if h := d.Project.Repository["h"+strconv.Itoa(j)]; h != nil {
			s.heads[b] = h.SHA
		}
	}
	// A field GitLab failed to resolve comes back null with an error whose
	// path names the merge request's node; saving it would lose, for
	// example, its files.
	failed := map[int]string{}
	for _, e := range res.Errors {
		if len(e.Path) > 3 && e.Path[0] == "project" && e.Path[1] == "mergeRequests" && e.Path[2] == "nodes" {
			if i, ok := e.Path[3].(float64); ok && failed[int(i)] == "" {
				failed[int(i)] = e.Message
			}
		}
	}
	byIID := map[string]*gqlMR{}
	fieldErr := map[string]string{}
	for i := range d.Project.MergeRequests.Nodes {
		g := &d.Project.MergeRequests.Nodes[i]
		byIID[g.IID] = g
		if m, ok := failed[i]; ok {
			fieldErr[g.IID] = m
		}
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for _, t := range ts {
		iid := strconv.Itoa(t.l.Number)
		mr := byIID[iid]
		if m, ok := fieldErr[iid]; ok {
			s.fail(fmt.Errorf("merge request !%d: %s", t.l.Number, m))
			continue
		}
		if mr == nil {
			msg := "GitLab returned nothing for it"
			if len(res.Errors) > 0 {
				msg = res.Errors[0].Message
			}
			s.fail(fmt.Errorf("merge request !%d: %s", t.l.Number, msg))
			continue
		}
		g.Go(func() error {
			pr, err := c.complete(gctx, s, mr)
			if err != nil {
				s.fail(fmt.Errorf("merge request !%d: %w", t.l.Number, err))
				return nil
			}
			s.set(pr)
			return nil
		})
	}
	_ = g.Wait()
}

// retryLastReviews maps or counts again the last reviews of unchanged merge
// requests whose mapping or count failed on an earlier refresh, a few at a
// time.
func (c *Client) retryLastReviews(ctx context.Context, ts []target) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for _, t := range ts {
		s := t.sync
		s.mu.Lock()
		pr := s.prs[t.l.Number]
		s.mu.Unlock()
		g.Go(func() error {
			before, since := *pr.LastReview, pr.ChangesSinceReview
			pr.Files = slices.Clone(pr.Files)
			// The snapshot does not keep the diff note's head commit, only
			// the version it was mapped to; without one the review is
			// mapped by time.
			c.fillLastReview(gctx, s, &pr, ownReview{At: before.At, SHA: before.CommitSHA}, nil)
			if !reflect.DeepEqual(*pr.LastReview, before) || pr.ChangesSinceReview != since {
				s.set(pr)
			}
			return nil
		})
	}
	_ = g.Wait()
}

// complete turns a merge request from the detail query into the domain type
// with its remaining discussions, its last review mapped to a diff version,
// the inferred viewed files and its commits behind.
func (c *Client) complete(ctx context.Context, s *repoSync, mr *gqlMR) (domain.PullRequest, error) {
	var discussions []gqlDiscussion
	if mr.Discussions != nil {
		discussions = mr.Discussions.Nodes
		after := ""
		if mr.Discussions.PageInfo.HasNextPage {
			after = mr.Discussions.PageInfo.EndCursor
		}
		for page := 0; after != "" && page < maxExtraPages; page++ {
			res, err := c.query(ctx, discussionsPageQuery, map[string]any{"p": s.ref.FullPath, "iid": mr.IID, "after": after})
			if err != nil {
				return domain.PullRequest{}, fmt.Errorf("fetching more discussions: %w", err)
			}
			var d struct {
				Project *struct {
					MergeRequest *struct {
						Discussions discussionsConn `json:"discussions"`
					} `json:"mergeRequest"`
				} `json:"project"`
			}
			if err := json.Unmarshal(res.Data, &d); err != nil || d.Project == nil || d.Project.MergeRequest == nil {
				return domain.PullRequest{}, fmt.Errorf("GitLab returned no more discussions")
			}
			conn := d.Project.MergeRequest.Discussions
			discussions = append(discussions, conn.Nodes...)
			after = ""
			if conn.PageInfo.HasNextPage {
				after = conn.PageInfo.EndCursor
			}
		}
		if after != "" {
			c.log.Warn("the merge request has more discussions than Greenlight reads; the rest are left out",
				"repo", s.ref.Key(), "number", mr.IID, "read", len(discussions))
		}
	}
	for _, d := range discussions {
		if d.Notes.PageInfo.HasNextPage {
			c.log.Warn("a discussion has more notes than Greenlight reads; its later notes are left out",
				"repo", s.ref.Key(), "number", mr.IID, "discussion", d.ID)
		}
	}
	pr, review := c.toPullRequest(mr, discussions)
	var old *domain.PullRequest
	if cp, ok := s.cached[pr.Number]; ok {
		old = &cp.PullRequest
	}
	c.fillDeleted(ctx, s, &pr, old)
	// Only the "Reviewing" view reads the last review and the viewed files,
	// and only "My PRs" the commits behind.
	if !pr.AuthoredByMe {
		c.fillLastReview(ctx, s, &pr, review, old)
	}

	head := s.heads[pr.BaseBranch]
	switch {
	case !mr.DivergedFromTargetBranch || !pr.AuthoredByMe:
		pr.CommitsBehind = 0
	case old != nil && old.BaseBranch == pr.BaseBranch && head != "" && old.BaseSHA == head && old.HeadSHA == pr.HeadSHA:
		// Neither side moved since the count.
		pr.CommitsBehind, pr.BaseSHA = old.CommitsBehind, old.BaseSHA
	default:
		n, err := c.divergedCount(ctx, s.ref.FullPath, pr.Number)
		if err != nil {
			c.log.Debug("counting the commits behind failed", "repo", s.ref.Key(), "number", pr.Number, "error", err)
		} else {
			pr.CommitsBehind, pr.BaseSHA = n, head
		}
	}
	return pr, nil
}
