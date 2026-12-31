package gitlab

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// fakeProject is one project of the fake GitLab.
type fakeProject struct {
	// mrs are the open merge requests as the detail query selects them, by
	// iid.
	mrs map[string]map[string]any
	// order is the iids in listing order.
	order []string
	// heads are the branch heads by name; defaultHead is the default
	// branch's head.
	heads       map[string]string
	defaultHead string
	attributes  *string
	// versions are the diff versions by iid, newest first.
	versions map[string][]map[string]any
	// versionDiffs are the diffs stored with a version by its id.
	versionDiffs map[string][]map[string]any
	// diverged are the commits behind by iid.
	diverged map[string]int
	// compares are the diffs of a straight comparison by "from..to".
	compares map[string][]map[string]any
	// discussionPages are further pages of discussions by iid and cursor.
	discussionPages map[string]map[string]any
	// diffs are the merge request diffs of the REST list by iid, one per
	// page.
	diffs map[string][]map[string]any
}

// fakeGitLab answers the GraphQL and REST requests the client sends.
type fakeGitLab struct {
	// details are the projects that the popovers' and sheets' queries
	// return, by query name.
	details map[string]map[string]any
	// approvalState is the answer to approval_state; nil answers 404.
	approvalState map[string]any
	t             *testing.T
	mu            sync.Mutex
	projects      map[string]*fakeProject
	// token is the only token accepted; empty accepts any.
	token string
	// failDetailsOver makes a detail query for more merge requests fail
	// as a whole, as GitLab does when a query is too complex.
	failDetailsOver int
	// invalidListing fails every listing query validation.
	invalidListing bool
	// compareStatus answers every comparison with this status when set.
	compareStatus int
	// compareTimeout answers every comparison as timed out.
	compareTimeout bool
	// detailErrors are field errors added to every detail query's answer.
	detailErrors []any
	// failDiffs answers every list of a merge request's diffs with 500.
	failDiffs bool
	// unauthorized counts the requests answered 401.
	unauthorized int

	rest    []string // "GET <decoded path>" of every REST request
	queries []string // the kind of every GraphQL query
}

func newFake(t *testing.T) *fakeGitLab {
	return &fakeGitLab{t: t, projects: map[string]*fakeProject{}}
}

func (f *fakeGitLab) project(path string) *fakeProject {
	p := f.projects[path]
	if p == nil {
		p = &fakeProject{mrs: map[string]map[string]any{}, heads: map[string]string{"main": "main1"},
			versions: map[string][]map[string]any{}, diverged: map[string]int{},
			compares: map[string][]map[string]any{}, discussionPages: map[string]map[string]any{}}
		f.projects[path] = p
	}
	return p
}

func (f *fakeGitLab) add(path string, mr map[string]any) {
	p := f.project(path)
	iid := mr["iid"].(string)
	if _, ok := p.mrs[iid]; !ok {
		p.order = append(p.order, iid)
	}
	p.mrs[iid] = mr
}

func (f *fakeGitLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("PRIVATE-TOKEN") != "" {
		f.t.Errorf("a PRIVATE-TOKEN header reached the server")
	}
	if f.token != "" && r.Header.Get("Authorization") != "Bearer "+f.token {
		f.unauthorized++
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"message":"401 Unauthorized"}`)
		return
	}
	if r.Header.Get(fetch.AccountHeader) != "" {
		f.t.Errorf("the account header reached the server")
	}
	if r.URL.Path == "/api/graphql" {
		f.graphql(w, r)
		return
	}
	segs := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/api/v4/"), "/")
	for i, s := range segs {
		segs[i], _ = url.PathUnescape(s)
	}
	f.rest = append(f.rest, r.Method+" "+strings.Join(segs, "/"))
	if len(segs) == 1 && segs[0] == "projects" {
		f.writeJSON(w, r, []map[string]any{
			{"id": 1, "name": "r", "path_with_namespace": "g/sub/r", "description": "d", "web_url": "https://gl/g/sub/r",
				"default_branch": "main", "visibility": "internal", "archived": false},
		})
		return
	}
	if len(segs) < 3 || segs[0] != "projects" {
		http.NotFound(w, r)
		return
	}
	p := f.projects[segs[1]]
	if p == nil {
		http.NotFound(w, r)
		return
	}
	rest := segs[2:]
	switch {
	case len(rest) == 2 && rest[0] == "merge_requests":
		if r.URL.Query().Get("include_diverged_commits_count") != "true" {
			f.t.Errorf("a merge request was read without include_diverged_commits_count")
		}
		f.writeJSON(w, r, map[string]any{"diverged_commits_count": p.diverged[rest[1]]})
	case len(rest) == 3 && rest[0] == "merge_requests" && rest[2] == "approval_state" && f.approvalState != nil:
		f.writeJSON(w, r, f.approvalState)
	case len(rest) == 3 && rest[0] == "merge_requests" && rest[2] == "versions":
		f.writeJSON(w, r, p.versions[rest[1]])
	case len(rest) == 4 && rest[0] == "merge_requests" && rest[2] == "versions":
		f.writeJSON(w, r, map[string]any{"diffs": p.versionDiffs[rest[3]]})
	case len(rest) == 3 && rest[0] == "merge_requests" && rest[2] == "diffs":
		if f.failDiffs {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		diffs := p.diffs[rest[1]]
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		if page < len(diffs) {
			w.Header().Set("X-Next-Page", strconv.Itoa(page+1))
		}
		f.writeJSON(w, r, diffs[min(page-1, len(diffs)):min(page, len(diffs))])
	case len(rest) == 2 && rest[0] == "repository" && rest[1] == "compare":
		q := r.URL.Query()
		if q.Get("straight") != "true" {
			f.t.Errorf("compare without straight=true")
		}
		if f.compareStatus != 0 {
			w.WriteHeader(f.compareStatus)
			io.WriteString(w, `{"message":"failed"}`)
			return
		}
		diffs, ok := p.compares[q.Get("from")+".."+q.Get("to")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if f.compareTimeout {
			f.writeJSON(w, r, map[string]any{"diffs": []any{}, "compare_timeout": true})
			return
		}
		f.writeJSON(w, r, map[string]any{"diffs": diffs})
	case len(rest) == 4 && rest[0] == "repository" && rest[1] == "files" && rest[3] == "raw":
		if p.attributes == nil || r.URL.Query().Get("ref") != p.defaultHead {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, *p.attributes)
	default:
		http.NotFound(w, r)
	}
}

// writeJSON writes v with an ETag, or 304 when it matches.
func (f *fakeGitLab) writeJSON(w http.ResponseWriter, r *http.Request, v any) {
	body, _ := json.Marshal(v)
	sum := sha256.Sum256(body)
	tag := `W/"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "max-age=0, private, must-revalidate")
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

var listAliasRe = regexp.MustCompile(`r(\d+): project\(fullPath: \$p(\d+)\)`)

func (f *fakeGitLab) graphql(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.t.Errorf("decoding a GraphQL request: %v", err)
		return
	}
	q, vars := req.Query, req.Variables
	data := map[string]any{}
	var kind string
	name, _, _ := strings.Cut(strings.TrimPrefix(q, "query "), "(")
	switch {
	case f.details[name] != nil:
		kind = name
		data["project"] = f.details[name]
	case strings.Contains(q, "fragment Listed") && strings.Contains(q, "after: $after"):
		kind = "listing-page"
		data["project"] = nil
	case strings.Contains(q, "fragment Listed"):
		kind = "listing"
		if f.invalidListing {
			f.queries = append(f.queries, "invalid")
			json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{
				"message":    "Field 'someField' doesn't exist on type 'MergeRequest'",
				"locations":  []any{map[string]any{"line": 2, "column": 3}},
				"extensions": map[string]any{"code": "undefinedField"},
			}}})
			return
		}
		for _, m := range listAliasRe.FindAllStringSubmatch(q, -1) {
			i := m[2]
			path, _ := vars["p"+i].(string)
			p := f.projects[path]
			if p == nil {
				data["r"+m[1]] = nil
				continue
			}
			var nodes []any
			for _, iid := range p.order {
				mr := p.mrs[iid]
				var pipe any
				if hp, ok := mr["headPipeline"].(map[string]any); ok {
					pipe = map[string]any{"status": hp["status"], "path": hp["path"]}
				}
				nodes = append(nodes, map[string]any{
					"id": mr["id"], "iid": iid, "updatedAt": mr["updatedAt"], "diffHeadSha": mr["diffHeadSha"], "targetBranch": mr["targetBranch"],
					"detailedMergeStatus": mr["detailedMergeStatus"], "conflicts": mr["conflicts"],
					"divergedFromTargetBranch": mr["divergedFromTargetBranch"], "headPipeline": pipe,
					"resolvedDiscussionsCount": mr["resolvedDiscussionsCount"], "blockingMergeRequests": mr["blockingMergeRequests"],
				})
			}
			proj := map[string]any{"mergeRequests": map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": nodes}}
			repo := map[string]any{"rootRef": "main", "lastCommit": nil}
			if p.defaultHead != "" {
				repo["lastCommit"] = map[string]any{"sha": p.defaultHead}
			}
			for j := 0; ; j++ {
				b, ok := vars["b"+i+"_"+strconv.Itoa(j)].(string)
				if !ok {
					break
				}
				if h, ok := p.heads[b]; ok {
					repo["h"+strconv.Itoa(j)] = map[string]any{"sha": h}
				} else {
					repo["h"+strconv.Itoa(j)] = nil
				}
			}
			if len(repo) > 0 {
				proj["repository"] = repo
			}
			data["r"+m[1]] = proj
		}
	case strings.Contains(q, "fragment Detail"):
		kind = "details"
		iids, _ := vars["iids"].([]any)
		if f.failDetailsOver > 0 && len(iids) > f.failDetailsOver {
			f.queries = append(f.queries, "failed")
			json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"message": "Query has complexity of 300, which exceeds max complexity of 250"}}})
			return
		}
		if !strings.Contains(q, "first: "+strconv.Itoa(len(iids))+")") {
			f.t.Errorf("the detail query's page size does not match its %d merge requests", len(iids))
		}
		p := f.projects[vars["p"].(string)]
		if p == nil {
			data["project"] = nil
			break
		}
		var nodes []any
		for _, iid := range iids {
			if mr, ok := p.mrs[iid.(string)]; ok {
				nodes = append(nodes, withoutRetriedJobs(mr, q))
			}
		}
		proj := map[string]any{"mergeRequests": map[string]any{"nodes": nodes}}
		repo := map[string]any{}
		for j := 0; ; j++ {
			b, ok := vars["b"+strconv.Itoa(j)].(string)
			if !ok {
				break
			}
			if h, ok := p.heads[b]; ok {
				repo["h"+strconv.Itoa(j)] = map[string]any{"sha": h}
			} else {
				repo["h"+strconv.Itoa(j)] = nil
			}
		}
		if len(repo) > 0 {
			proj["repository"] = repo
		}
		data["project"] = proj
	case strings.Contains(q, "mergeRequest(iid: $iid)"):
		kind = "discussions"
		p := f.projects[vars["p"].(string)]
		page := p.discussionPages[vars["iid"].(string)+"/"+vars["after"].(string)]
		data["project"] = map[string]any{"mergeRequest": map[string]any{"discussions": page}}
	case strings.Contains(q, "repository { lastCommit"):
		kind = "head"
		p := f.projects[vars["p"].(string)]
		if p == nil {
			data["project"] = nil
			break
		}
		data["project"] = map[string]any{"repository": map[string]any{"rootRef": "main", "lastCommit": map[string]any{"sha": p.defaultHead}}}
	default:
		f.t.Errorf("unexpected query: %s", q)
	}
	f.queries = append(f.queries, kind)
	body := map[string]any{"data": data}
	if kind == "details" && len(f.detailErrors) > 0 {
		body["errors"] = f.detailErrors
	}
	json.NewEncoder(w).Encode(body)
}

// withoutRetriedJobs drops the head pipeline's retried jobs ("retried":
// true) when the query asks only for jobs that were not retried, as GitLab
// does.
func withoutRetriedJobs(mr map[string]any, q string) map[string]any {
	hp, ok := mr["headPipeline"].(map[string]any)
	if !ok || !strings.Contains(q, "retried: false") {
		return mr
	}
	jobs, ok := hp["jobs"].(map[string]any)
	if !ok {
		return mr
	}
	kept := []any{}
	for _, j := range jobs["nodes"].([]any) {
		if r, _ := j.(map[string]any)["retried"].(bool); !r {
			kept = append(kept, j)
		}
	}
	out, pipe := maps.Clone(mr), maps.Clone(hp)
	pipe["jobs"] = map[string]any{"nodes": kept}
	out["headPipeline"] = pipe
	return out
}

func (f *fakeGitLab) count(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, q := range f.queries {
		if q == kind {
			n++
		}
	}
	return n
}

func (f *fakeGitLab) restCount(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.rest {
		if strings.HasPrefix(r, "GET "+prefix) {
			n++
		}
	}
	return n
}

func (f *fakeGitLab) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rest, f.queries = nil, nil
}

// mrJSON builds a merge request as the detail query selects it.
func mrJSON(iid int, head, updated string) map[string]any {
	n := strconv.Itoa(iid)
	return map[string]any{
		"id": "gid://gitlab/MergeRequest/" + n + "00", "iid": n, "title": "MR " + n,
		"webUrl": "https://gl.example.com/g/r/-/merge_requests/" + n, "draft": false,
		"createdAt": "2026-12-01T10:00:00Z", "updatedAt": updated,
		"sourceBranch": "branch-" + n, "targetBranch": "main", "diffHeadSha": head,
		"sourceProjectId": 1, "targetProjectId": 1,
		"author": map[string]any{"username": "alice"}, "assignees": map[string]any{"nodes": []any{}},
		"reviewers": map[string]any{"nodes": []any{}},
		"approved":  true, "approvalsLeft": 0, "approvalsRequired": 0, "approvedBy": map[string]any{"nodes": []any{}},
		"detailedMergeStatus": "MERGEABLE", "conflicts": false, "divergedFromTargetBranch": false,
		"headPipeline": nil,
		"diffStats":    []any{map[string]any{"path": "main.go", "additions": 10, "deletions": 2}},
		"discussions":  map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": []any{}},
	}
}

func note(author, at string, system bool, action string) map[string]any {
	n := map[string]any{"author": map[string]any{"username": author}, "createdAt": at,
		"url": "https://gl.example.com/g/r/-/merge_requests/1#note_" + at, "system": system, "systemNoteMetadata": nil}
	if action != "" {
		n["systemNoteMetadata"] = map[string]any{"action": action}
	}
	return n
}

// botNote is a comment by a bot account.
func botNote(author, at string) map[string]any {
	n := note(author, at, false, "")
	n["author"] = map[string]any{"username": author, "bot": true}
	return n
}

// diffNote is a comment on a line of the version whose head commit is head.
func diffNote(author, at, head string) map[string]any {
	n := note(author, at, false, "")
	n["position"] = map[string]any{"diffRefs": map[string]any{"headSha": head}}
	return n
}

func discussion(id string, resolvable, resolved bool, notes ...map[string]any) map[string]any {
	ns := make([]any, len(notes))
	for i, n := range notes {
		ns[i] = n
	}
	return map[string]any{"id": id, "resolvable": resolvable, "resolved": resolved, "notes": map[string]any{"nodes": ns}}
}

func version(id int, head, created string) map[string]any {
	return map[string]any{"id": id, "head_commit_sha": head, "created_at": created, "state": "collected"}
}

// rebased is a version that starts from the given commit of the target
// branch.
func rebased(v map[string]any, base string) map[string]any {
	v["base_commit_sha"] = base
	return v
}

func fileDiffJSON(oldPath, newPath, diff string) map[string]any {
	return map[string]any{"old_path": oldPath, "new_path": newPath, "diff": diff}
}

type staticTokens struct {
	mu     sync.Mutex
	tokens []string
	forgot int
}

func (s *staticTokens) Token(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tokens[min(s.forgot, len(s.tokens)-1)], nil
}

func (s *staticTokens) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgot++
}

type harness struct {
	fake   *fakeGitLab
	store  *store.Store
	client *Client
	tokens *staticTokens
	repo   domain.RepoRef
	srvURL string
}

func newHarness(t *testing.T, fake *fakeGitLab) *harness {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fc := fetch.NewClient(fetch.Options{Cache: st, Rate: rate.Inf, Burst: 100})
	server := domain.Server{Provider: domain.ProviderGitLab, Host: "gl.example.com", WebURL: "https://gl.example.com",
		APIBaseURL: srv.URL + "/api/v4", GraphQLURL: srv.URL + "/api/graphql", Capabilities: (&Provider{}).Capabilities()}
	acc := domain.Account{Provider: domain.ProviderGitLab, Host: "gl.example.com", Login: "me"}
	tokens := &staticTokens{tokens: []string{"token"}}
	c, err := NewClient(server, acc, tokens, provider.Deps{HTTP: fc.HTTP, Cache: st})
	if err != nil {
		t.Fatal(err)
	}
	return &harness{
		fake: fake, store: st, tokens: tokens, client: c, srvURL: srv.URL,
		repo: domain.RepoRef{Provider: domain.ProviderGitLab, Host: "gl.example.com", Account: "me", FullPath: "g/r"},
	}
}

func findPR(t *testing.T, items []domain.ReviewItem, n int) domain.PullRequest {
	t.Helper()
	for _, it := range items {
		for _, pr := range it.PRs {
			if pr.Number == n {
				return pr
			}
		}
	}
	t.Fatalf("merge request !%d not in %d items", n, len(items))
	return domain.PullRequest{}
}

func TestReviewItemsFillsEveryField(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "head3", "2026-12-08T10:00:00Z")
	m["assignees"] = map[string]any{"nodes": []any{map[string]any{"username": "Me"}}}
	m["reviewers"] = map[string]any{"nodes": []any{
		map[string]any{"username": "me", "name": "Me", "mergeRequestInteraction": map[string]any{"reviewState": "UNREVIEWED", "updatedAt": "2026-12-05T09:00:00Z"}},
		map[string]any{"username": "bob", "name": "Bob", "mergeRequestInteraction": map[string]any{"reviewState": "REVIEWED", "updatedAt": "2026-12-03T10:00:00Z"}},
		map[string]any{"username": "carol", "name": "Carol", "mergeRequestInteraction": map[string]any{"reviewState": "REQUESTED_CHANGES", "updatedAt": "2026-12-04T10:00:00Z"}},
	}}
	m["approvedBy"] = map[string]any{"nodes": []any{
		map[string]any{"username": "bob", "name": "Bob"},
		map[string]any{"username": "dave", "name": "Dave"},
	}}
	m["approved"], m["approvalsLeft"], m["approvalsRequired"] = false, 1, 3
	m["headPipeline"] = map[string]any{"status": "FAILED", "path": "/g/r/-/pipelines/7", "jobs": map[string]any{"nodes": []any{
		map[string]any{"webPath": "/g/r/-/jobs/1", "allowFailure": true},
		map[string]any{"webPath": "/g/r/-/jobs/2", "allowFailure": false},
	}}}
	m["conflicts"], m["detailedMergeStatus"], m["divergedFromTargetBranch"] = true, "CONFLICT", true
	m["diffStats"] = []any{
		map[string]any{"path": "a.go", "additions": 10, "deletions": 5},
		map[string]any{"path": "b.go", "additions": 1, "deletions": 0},
		map[string]any{"path": "c.go", "additions": 3, "deletions": 3},
	}
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": true, "endCursor": "d1"}, "nodes": []any{
		// My thread, answered by the author, then outdated by a push: the
		// system note GitLab adds is not the last comment.
		discussion("D1", true, false, note("me", "2026-12-03T08:00:00Z", false, ""), note("alice", "2026-12-08T09:00:00Z", false, ""),
			note("bob", "2026-12-08T09:30:00Z", true, "outdated")),
		// Bob's approval as a system note.
		discussion("D2", false, false, note("bob", "2026-12-03T10:00:00Z", true, "approved")),
		// A push by the author: not review activity.
		discussion("D3", false, false, note("alice", "2026-12-07T10:00:00Z", true, "commit")),
		// My submitted review ("left review comments"): my last review.
		discussion("D5", false, false, note("me", "2026-12-06T12:00:00Z", true, "reviewed")),
		// A bot's comment is no reviewer activity.
		discussion("D6", false, false, botNote("renovate", "2026-12-07T11:00:00Z")),
	}}
	p := fake.project("g/r")
	p.discussionPages["1/d1"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": []any{
		// Resolved, started by carol; my reply in the middle is no review.
		discussion("D4", true, true, note("carol", "2026-12-04T08:00:00Z", false, ""), note("me", "2026-12-06T12:30:00Z", false, ""), note("carol", "2026-12-06T13:00:00Z", false, "")),
	}}
	fake.add("g/r", m)
	p.diverged["1"] = 4
	p.versions["1"] = []map[string]any{
		version(30, "head3", "2026-12-07T10:00:00Z"),
		version(20, "head2", "2026-12-05T10:00:00Z"),
		version(10, "head1", "2026-12-02T10:00:00Z"),
	}
	p.compares["head2..head3"] = []map[string]any{
		{"old_path": "b.go", "new_path": "b.go", "diff": "@@ -1 +1,2 @@\n-x\n+y\n+z\n"},
		{"old_path": "old.go", "new_path": "c.go", "diff": "@@ -1 +1 @@\n--- a dashed line\n+++ a plus line\n"},
		// The target branch's own change, after a rebase: not the merge
		// request's, so it does not count.
		{"old_path": "upstream.go", "new_path": "upstream.go", "diff": "@@ -1 +1 @@\n-u\n+v\n"},
	}

	h := newHarness(t, fake)
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	pr := findPR(t, items, 1)

	if pr.ID != "gid://gitlab/MergeRequest/100" || pr.Author != "alice" || pr.AuthoredByMe || !pr.Assigned || !pr.ReviewRequested {
		t.Errorf("identity and relation = %+v", pr)
	}
	if pr.ReviewRequestedAt == nil || pr.ReviewRequestedAt.Format("01-02") != "12-05" {
		t.Errorf("ReviewRequestedAt = %v", pr.ReviewRequestedAt)
	}
	if pr.CheckStatus != (domain.CheckStatus{State: domain.ChecksFailing, URL: "https://gl.example.com/g/r/-/pipelines/7", FailingURL: "https://gl.example.com/g/r/-/jobs/2"}) {
		t.Errorf("checks = %+v", pr.CheckStatus)
	}
	if pr.MergeState != domain.MergeConflicts || pr.CommitsBehind != 0 || pr.BaseSHA != "" {
		t.Errorf("merge = %s, behind = %d, base = %q; only your own merge requests count the commits behind", pr.MergeState, pr.CommitsBehind, pr.BaseSHA)
	}
	if pr.Approvals != 2 || pr.ApprovalRequirement != (domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 3, Met: false}) {
		t.Errorf("approvals = %d, requirement = %+v", pr.Approvals, pr.ApprovalRequirement)
	}

	lr := pr.LastReview
	if lr == nil || lr.At.Format("01-02 15") != "12-06 12" || lr.CommitSHA != "head2" || lr.LinesChangedSince == nil || *lr.LinesChangedSince != 5 ||
		lr.ChangesSinceURL != "https://gl.example.com/g/r/-/merge_requests/1/diffs?diff_id=30&start_sha=head2" {
		t.Errorf("last review = %+v", lr)
	}
	viewed := map[string]bool{}
	for _, f := range pr.Files {
		viewed[f.Path] = f.Viewed
	}
	if !viewed["a.go"] || viewed["b.go"] || viewed["c.go"] {
		t.Errorf("viewed = %v; only a.go is unchanged since version 20", viewed)
	}

	states := map[string]domain.ReviewerState{}
	for _, r := range pr.Reviewers {
		states[r.Login] = r.State
	}
	want := map[string]domain.ReviewerState{
		"me":    domain.ReviewerPending,
		"bob":   domain.ReviewerApproved, // approvedBy outranks "reviewed"
		"carol": domain.ReviewerChangesRequested,
		"dave":  domain.ReviewerApproved, // an approver who is not a reviewer
	}
	if len(states) != len(want) {
		t.Errorf("reviewers = %+v", pr.Reviewers)
	}
	for k, v := range want {
		if states[k] != v {
			t.Errorf("reviewer %s = %q, want %q", k, states[k], v)
		}
	}
	for _, r := range pr.Reviewers {
		if r.Login == "bob" && (r.LastActivityAt == nil || r.LastActivityAt.Format("01-02 15") != "12-03 10") {
			t.Errorf("bob's last activity = %v, want his approval", r.LastActivityAt)
		}
	}
	if pr.LastReviewerActivityAt == nil || pr.LastReviewerActivityAt.Format("01-02 15") != "12-06 13" {
		t.Errorf("LastReviewerActivityAt = %v, want carol's reply; the author's push does not count", pr.LastReviewerActivityAt)
	}

	if len(pr.Threads) != 2 {
		t.Fatalf("threads = %+v; only resolvable discussions count", pr.Threads)
	}
	t1, t4 := pr.Threads[0], pr.Threads[1]
	if t1.ID != "D1" || !t1.StartedByMe || t1.LastCommentByMe || t1.LastCommentAuthor != "alice" || t1.Resolved || t1.URL == "" {
		t.Errorf("thread D1 = %+v", t1)
	}
	if t4.ID != "D4" || !t4.Resolved || t4.StartedByMe || t4.LastCommentAuthor != "carol" {
		t.Errorf("thread D4 = %+v", t4)
	}

	if fake.count("listing") != 1 || fake.count("details") != 1 || fake.count("discussions") != 1 {
		t.Errorf("queries = %v", fake.queries)
	}
	if h.client.Requests() != 5 {
		t.Errorf("requests = %d, want 3 GraphQL plus versions and compare", h.client.Requests())
	}
}

func TestUnchangedRefreshCostsOneListingQuery(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", true, false, diffNote("me", "2026-12-08T09:00:00Z", "h1")),
	}}
	fake.add("g/r", m)
	fake.add("g/r", mrJSON(2, "h2", "2026-12-08T10:00:00Z"))
	p := fake.project("g/r")
	p.versions["1"] = []map[string]any{version(5, "h1", "2026-12-08T08:00:00Z")}

	h := newHarness(t, fake)
	ctx := context.Background()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	first := h.client.Requests()
	if first != 3 {
		t.Errorf("first sync requests = %d, want listing, details and the versions of the reviewed one", first)
	}
	fake.reset()
	items, err := h.client.ReviewItems(provider.WithManualRefresh(ctx), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.client.Requests() - first; got != 1 || fake.count("listing") != 1 || len(fake.rest) != 0 {
		t.Errorf("unchanged refresh: %d requests, queries %v, REST %v; want only the listing", got, fake.queries, fake.rest)
	}
	pr := findPR(t, items, 1)
	if pr.LastReview == nil || !pr.Files[0].Viewed || pr.LastReview.ChangesSinceURL != "" {
		t.Errorf("cached review = %+v, files %+v; the reviewed version is the latest", pr.LastReview, pr.Files)
	}
	if n := len(items); n != 2 {
		t.Errorf("items = %d", n)
	}

	// A new comment by someone else changes updatedAt: only that one is
	// fetched again, and the unchanged review is not mapped again.
	m2 := mrJSON(1, "h1", "2026-12-08T11:00:00Z")
	m2["discussions"] = m["discussions"]
	fake.add("g/r", m2)
	fake.reset()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	if fake.count("details") != 1 || len(fake.rest) != 0 {
		t.Errorf("queries %v, REST %v; want one detail query and no versions", fake.queries, fake.rest)
	}
}

func TestReviewItemsPatchesWhatChangesSilently(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["headPipeline"] = map[string]any{"status": "RUNNING", "path": "/g/r/-/pipelines/1", "jobs": map[string]any{"nodes": []any{}}}
	m["divergedFromTargetBranch"] = true
	m["author"] = map[string]any{"username": "me"}
	fake.add("g/r", m)
	p := fake.project("g/r")
	p.diverged["1"] = 2

	h := newHarness(t, fake)
	ctx := context.Background()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	// The detail query read main's head, so the count stays settled.
	fake.reset()
	items, _ := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if pr := findPR(t, items, 1); pr.BaseSHA != "main1" || pr.CommitsBehind != 2 || len(fake.rest) != 0 {
		t.Fatalf("behind = %d at %q, REST %v; want the count settled", pr.CommitsBehind, pr.BaseSHA, fake.rest)
	}

	// The pipeline passes and main moves: patched without details, with one
	// recount.
	m["headPipeline"] = map[string]any{"status": "SUCCESS", "path": "/g/r/-/pipelines/1", "jobs": map[string]any{"nodes": []any{}}}
	p.heads["main"] = "main2"
	p.diverged["1"] = 5
	fake.reset()
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	pr := findPR(t, items, 1)
	if pr.CheckStatus.State != domain.ChecksPassing || pr.CommitsBehind != 5 || pr.BaseSHA != "main2" {
		t.Errorf("patched = %+v, behind %d at %q", pr.CheckStatus, pr.CommitsBehind, pr.BaseSHA)
	}
	if fake.count("details") != 0 || fake.restCount("projects/g/r/merge_requests/1") != 1 {
		t.Errorf("queries %v, REST %v", fake.queries, fake.rest)
	}
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	if len(cached) != 1 || cached[0].PullRequest.CommitsBehind != 5 {
		t.Errorf("the patch was not cached: %+v", cached)
	}

	// The pipeline fails: the details are fetched for the failing job.
	m["headPipeline"] = map[string]any{"status": "FAILED", "path": "/g/r/-/pipelines/2", "jobs": map[string]any{"nodes": []any{
		map[string]any{"webPath": "/g/r/-/jobs/9", "allowFailure": false}}}}
	fake.reset()
	items, _ = h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if pr := findPR(t, items, 1); pr.CheckStatus.FailingURL != "https://gl.example.com/g/r/-/jobs/9" || fake.count("details") != 1 {
		t.Errorf("checks = %+v, queries %v", pr.CheckStatus, fake.queries)
	}
	if fake.restCount("projects/g/r/merge_requests/1") != 0 {
		t.Errorf("REST %v; neither side moved, so the count is kept", fake.rest)
	}
}

func TestReviewItemsKeepsOtherReposWhenOneIsMissing(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake)
	gone := h.repo
	gone.FullPath = "g/gone"
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{gone, h.repo})
	var re *provider.RepoError
	if !errors.As(err, &re) || re.Repo.FullPath != "g/gone" || !errors.Is(err, provider.ErrRepoNotFound) {
		t.Fatalf("err = %v", err)
	}
	if len(items) != 1 || items[0].Repo.FullPath != "g/r" {
		t.Errorf("items = %+v", items)
	}
	if fake.count("listing") != 1 {
		t.Errorf("queries = %v; both projects fit one listing query", fake.queries)
	}
}

func TestReviewItemsInfersStacksAndPrunes(t *testing.T) {
	fake := newFake(t)
	at := "2026-12-08T10:00:00Z"
	m1, m2, m3 := mrJSON(1, "h1", at), mrJSON(2, "h2", at), mrJSON(3, "h3", at)
	m2["targetBranch"] = "branch-1"
	m3["targetBranch"] = "branch-2"
	for _, m := range []map[string]any{m1, m2, m3} {
		fake.add("g/r", m)
	}
	h := newHarness(t, fake)
	ctx := context.Background()
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Stack == nil || len(items[0].PRs) != 3 || items[0].PRs[2].Number != 3 {
		t.Fatalf("items = %+v", items)
	}
	p := fake.project("g/r")
	delete(p.mrs, "3")
	p.order = p.order[:2]
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	if len(cached) != 2 {
		t.Errorf("cached = %d, want the merged one pruned", len(cached))
	}
}

func TestReviewItemsSplitsDetailBatchesGitLabRejects(t *testing.T) {
	fake := newFake(t)
	for i := 1; i <= 12; i++ {
		fake.add("g/r", mrJSON(i, "h"+strconv.Itoa(i), "2026-12-08T10:00:00Z"))
	}
	fake.failDetailsOver = 3
	h := newHarness(t, fake)
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range items {
		n += len(it.PRs)
	}
	if n != 12 {
		t.Errorf("merge requests = %d, want 12", n)
	}
	if fake.count("failed") == 0 {
		t.Errorf("queries = %v", fake.queries)
	}
}

func TestReviewItemsRetriesWithAFreshToken(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	fake.token = "fresh"
	h := newHarness(t, fake)
	h.tokens.tokens = []string{"stale", "fresh"}
	if _, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	if h.tokens.forgot != 1 {
		t.Errorf("forgot = %d, want 1", h.tokens.forgot)
	}

	fake2 := newFake(t)
	fake2.token = "other"
	h2 := newHarness(t, fake2)
	_, err := h2.client.ReviewItems(context.Background(), []domain.RepoRef{h2.repo})
	if !errors.Is(err, errUnauthorized) {
		t.Errorf("err = %v, want errUnauthorized", err)
	}
}

func TestSearchReposAndGeneratedPatterns(t *testing.T) {
	fake := newFake(t)
	attrs := "gen/** linguist-generated\n*.pb.go linguist-generated=true\n"
	p := fake.project("g/r")
	p.defaultHead, p.attributes = "d1", &attrs
	h := newHarness(t, fake)
	ctx := context.Background()

	repos, err := h.client.SearchRepos(ctx, "sub/r")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].Ref.FullPath != "g/sub/r" || repos[0].Ref.Provider != domain.ProviderGitLab ||
		repos[0].Ref.Account != "me" || !repos[0].Private || repos[0].DefaultBranch != "main" {
		t.Errorf("repos = %+v", repos)
	}

	for range 2 {
		gp, err := h.client.GeneratedPatterns(ctx, h.repo)
		if err != nil {
			t.Fatal(err)
		}
		if len(gp) != 2 || gp[0].Pattern != "gen/**" || !gp[1].Generated {
			t.Errorf("patterns = %+v", gp)
		}
	}
	if n := fake.restCount("projects/g/r/repository/files"); n != 1 {
		t.Errorf("raw file reads = %d, want 1 while the head is unchanged", n)
	}
	p.defaultHead = "d2"
	p.attributes = nil
	gp, err := h.client.GeneratedPatterns(ctx, h.repo)
	if err != nil || len(gp) != 0 {
		t.Errorf("after the file was removed: %+v, %v", gp, err)
	}
}

// The listing reads the default branch's head, so after a sync the
// .gitattributes cost a request only when that branch moved.
func TestGeneratedPatternsUseTheHeadFromTheListing(t *testing.T) {
	fake := newFake(t)
	attrs := "gen/** linguist-generated\n"
	fake.add("g/r", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	p := fake.project("g/r")
	p.attributes = &attrs
	h := newHarness(t, fake)
	ctx := context.Background()
	for _, step := range []struct {
		head  string
		reads int
	}{{"d1", 1}, {"d1", 0}, {"d2", 1}} {
		p.defaultHead = step.head
		fake.reset()
		if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
			t.Fatal(err)
		}
		gp, err := h.client.GeneratedPatterns(ctx, h.repo)
		if err != nil || len(gp) != 1 {
			t.Errorf("patterns = %+v, %v", gp, err)
		}
		if fake.count("head") != 0 || fake.restCount("projects/g/r/repository/files") != step.reads {
			t.Errorf("head %s: queries %v, REST %v; want %d reads of the file and no query for the head", step.head, fake.queries, fake.rest, step.reads)
		}
	}
}

func TestViewedStatesComeFromTheCache(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake)
	ctx := context.Background()
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	pr := findPR(t, items, 1)
	before := h.client.Requests()
	got, err := h.client.ViewedStates(ctx, []domain.PRRef{{Repo: h.repo, Number: 1, ID: pr.ID}})
	if err != nil || len(got[pr.ID]) != 1 || got[pr.ID][0].Path != "main.go" {
		t.Errorf("viewed = %+v, %v", got, err)
	}
	if h.client.Requests() != before {
		t.Errorf("ViewedStates sent requests")
	}
}

func TestListingQueryPacksProjectsByComplexity(t *testing.T) {
	q, vars := listingQuery([]listProject{{path: "a/b", branches: []string{"main", "dev"}}, {path: "c/d"}})
	for _, want := range []string{"r0: project(fullPath: $p0)", "h1: lastCommit(ref: $b0_1)", "r1: project(fullPath: $p1)", "$b0_0: String!"} {
		if !strings.Contains(q, want) {
			t.Errorf("query lacks %q:\n%s", want, q)
		}
	}
	if vars["p1"] != "c/d" || vars["b0_1"] != "dev" {
		t.Errorf("vars = %v", vars)
	}
	if !strings.Contains(q, "r1: project(fullPath: $p1) {\n    mergeRequests(state: opened, first: 100) { pageInfo { hasNextPage endCursor } nodes { ...Listed } }\n    repository { rootRef lastCommit { sha } }\n") {
		t.Errorf("a project without branches must read only the default branch:\n%s", q)
	}
}

func TestCountDiffLines(t *testing.T) {
	d := fileDiff{Diff: "@@ -1,2 +1,2 @@\n context\n-old\n+new\n--- removed dashes\n"}
	if add, del := d.countLines(); add != 1 || del != 2 {
		t.Errorf("countLines = %d added, %d deleted, want 1 and 2", add, del)
	}
}

func TestReviewItemsFailsFastOnARejectedToken(t *testing.T) {
	fake := newFake(t)
	fake.token = "other"
	fake.add("g/r", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	fake.add("g/s", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake)
	other := h.repo
	other.FullPath = "g/s"
	_, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo, other})
	if !errors.Is(err, errUnauthorized) {
		t.Errorf("err = %v, want errUnauthorized", err)
	}
	// The listing of both projects tries the token and a fresh one; it is
	// not split into one query per project.
	if fake.unauthorized != 2 {
		t.Errorf("rejected requests = %d, want 2", fake.unauthorized)
	}
}

func TestReviewItemsDoesNotSplitAnInvalidListing(t *testing.T) {
	fake := newFake(t)
	fake.invalidListing = true
	fake.add("g/r", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	fake.add("g/s", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake)
	other := h.repo
	other.FullPath = "g/s"
	if _, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo, other}); err == nil {
		t.Error("err = nil, want the validation error")
	}
	if n := fake.count("invalid"); n != 1 {
		t.Errorf("listing queries = %d (%v), want 1 without splitting", n, fake.queries)
	}
}

func TestSplittable(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"too complex", &queryError{Messages: []string{"Query has complexity of 300, which exceeds max complexity of 250"}}, true},
		{"timeout", &queryError{Messages: []string{"Request timed out"}}, true},
		{"validation", &queryError{Messages: []string{"Field 'x' doesn't exist"}, Validation: true}, false},
		{"rejected token", errUnauthorized, false},
		{"repo missing", provider.ErrRepoNotFound, false},
	} {
		if got := splittable(tc.err); got != tc.want {
			t.Errorf("%s: splittable = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestReviewItemsDoesNotStackOnTheDefaultBranch(t *testing.T) {
	fake := newFake(t)
	at := "2026-12-08T10:00:00Z"
	release := mrJSON(1, "h1", at)
	release["sourceBranch"], release["targetBranch"] = "main", "production"
	fake.add("g/r", release)
	for i := 2; i <= 4; i++ {
		fake.add("g/r", mrJSON(i, "h"+strconv.Itoa(i), at)) // into main
	}
	h := newHarness(t, fake)
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Errorf("items = %d, want 4 single merge requests; the release into production is not a stack bottom", len(items))
	}
}

func TestLinesSinceReviewStaysUnknownUntilCounted(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "head2", "2026-12-08T10:00:00Z")
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", false, false, note("me", "2026-12-06T09:00:00Z", true, "approved")),
	}}
	fake.add("g/r", m)
	p := fake.project("g/r")
	p.versions["1"] = []map[string]any{version(20, "head2", "2026-12-07T10:00:00Z"), version(10, "head1", "2026-12-05T10:00:00Z")}
	p.compares["head1..head2"] = []map[string]any{{"old_path": "main.go", "new_path": "main.go", "diff": "@@ -1 +1 @@\n-a\n+b\n"}}
	fake.compareStatus = http.StatusInternalServerError
	h := newHarness(t, fake)
	ctx := context.Background()
	lastReview := func() *domain.LastReview {
		t.Helper()
		items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
		if err != nil {
			t.Fatal(err)
		}
		return findPR(t, items, 1).LastReview
	}
	if lr := lastReview(); lr.LinesChangedSince != nil || lr.ChangesSinceURL == "" {
		t.Fatalf("after a failed comparison: %+v, want an unknown count with the link", lr)
	}
	// The merge request is unchanged, but the next refresh compares again
	// and saves the count.
	fake.compareStatus = 0
	fake.reset()
	if lr := lastReview(); lr.LinesChangedSince == nil || *lr.LinesChangedSince != 2 {
		t.Fatalf("after the retry: %+v, want 2", lr)
	}
	if fake.count("details") != 0 {
		t.Errorf("queries = %v; the retry needs no details", fake.queries)
	}
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	if c := cached[0].PullRequest.LastReview.LinesChangedSince; c == nil || *c != 2 {
		t.Errorf("cached count = %v, want 2", c)
	}
	// Counted, it is not asked for again.
	fake.reset()
	lastReview()
	if n := fake.restCount("projects/g/r/repository/compare"); n != 0 {
		t.Errorf("comparisons = %d, want 0 once counted", n)
	}
}

func TestDeletedFilesComeFromTheDiffsList(t *testing.T) {
	fake := newFake(t)
	stat := func(path string, add, del int) map[string]any {
		return map[string]any{"path": path, "additions": add, "deletions": del}
	}
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["diffStats"] = []any{stat("main.go", 10, 2), stat("old.go", 0, 40), stat("trimmed.go", 0, 3), stat("new/name.go", 0, 0)}
	fake.add("g/r", m)
	// Every file of this one has added lines, so none can be deleted.
	fake.add("g/r", mrJSON(2, "h2", "2026-12-08T10:00:00Z"))
	p := fake.project("g/r")
	p.diffs = map[string][]map[string]any{"1": {
		{"old_path": "name.go", "new_path": "new/name.go", "renamed_file": true},
		{"old_path": "old.go", "new_path": "old.go", "deleted_file": true},
	}}
	fake.failDiffs = true
	h := newHarness(t, fake)
	ctx := context.Background()
	// As in the app, every refresh gets a client of its own.
	p1 := &Provider{}
	sync := func() []domain.ReviewItem {
		t.Helper()
		fake.reset()
		client, err := p1.Client(h.client.server, h.client.account, h.tokens, h.client.deps)
		if err != nil {
			t.Fatal(err)
		}
		items, err := client.ReviewItems(ctx, []domain.RepoRef{h.repo})
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	const diffs = "projects/g/r/merge_requests/1/diffs"

	// While GitLab fails to answer, the files stay unknown.
	if pr := findPR(t, sync(), 1); pr.Files[1].Deleted != nil {
		t.Errorf("files = %+v, want unknown", pr.Files)
	}
	// It is tried once more on its own, then only on a manual refresh or for
	// a new head commit; the details are not fetched again.
	asked := func(want bool) {
		t.Helper()
		if fake.count("details") != 0 || (fake.restCount(diffs) > 0) != want {
			t.Errorf("queries %v, REST %v; want no details and diffs asked: %v", fake.queries, fake.rest, want)
		}
	}
	sync()
	asked(true)
	sync()
	asked(false)
	fake.failDiffs = false
	sync()
	asked(false)
	automatic := ctx
	ctx = provider.WithManualRefresh(ctx)
	pr := findPR(t, sync(), 1)
	ctx = automatic
	asked(true)
	for i, want := range []bool{false, true, false, false} {
		if d := pr.Files[i].Deleted; d == nil || *d != want {
			t.Errorf("%s deleted = %v, want %v", pr.Files[i].Path, d, want)
		}
	}
	if fake.restCount(diffs) != 2 || fake.restCount("projects/g/r/merge_requests/2/diffs") != 0 {
		t.Errorf("REST = %v, want both pages of the first merge request only", fake.rest)
	}
	// Known now: neither an unchanged refresh nor a new comment asks again.
	sync()
	if fake.count("details") != 0 || len(fake.rest) != 0 {
		t.Errorf("unchanged refresh: queries %v, REST %v", fake.queries, fake.rest)
	}
	commented := mrJSON(1, "h1", "2026-12-08T11:00:00Z")
	commented["diffStats"] = m["diffStats"]
	fake.add("g/r", commented)
	if pr := findPR(t, sync(), 1); !pr.Files[1].IsDeleted() || len(fake.rest) != 0 {
		t.Errorf("after a comment: files %+v, REST %v", pr.Files, fake.rest)
	}
}

func TestSnapshotsWithoutDeletionsAreCompleted(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake)
	ctx := context.Background()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	// A snapshot as an older Greenlight saved it.
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	old := cached[0].PullRequest
	old.Files[0].Deleted = nil
	if err := h.store.SaveCachedPullRequests(ctx, h.repo, []domain.PullRequest{old}, old.UpdatedAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	fake.reset()
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	// Its only file has added lines, so no request is needed to know.
	if d := findPR(t, items, 1).Files[0].Deleted; d == nil || *d || fake.count("details") != 0 || len(fake.rest) != 0 {
		t.Errorf("deleted = %v, queries %v, REST %v", d, fake.queries, fake.rest)
	}
	if cached, _ = h.store.CachedPullRequests(ctx, h.repo); cached[0].PullRequest.Files[0].Deleted == nil {
		t.Error("the completed snapshot was not saved")
	}
}

// GitLab's diffStats list a file that was moved and largely rewritten as one
// deleted and one added file, while its list of changes shows one rename.
func TestRewrittenRenamesCountOnce(t *testing.T) {
	fake := newFake(t)
	stat := func(path string, add, del int) map[string]any {
		return map[string]any{"path": path, "additions": add, "deletions": del}
	}
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["diffStats"] = []any{stat("main.go", 10, 2), stat("old/list.go", 0, 40), stat("new/list.go", 50, 0),
		stat("old/big.go", 0, 900), stat("new/big.go", 800, 0), stat("moved.go", 1, 1)}
	fake.add("g/r", m)
	fake.project("g/r").diffs = map[string][]map[string]any{"1": {
		{"old_path": "old/list.go", "new_path": "new/list.go", "renamed_file": true, "diff": "@@ -1,3 +1,4 @@\n a\n-b\n+c\n+d\n"},
		{"old_path": "old/big.go", "new_path": "new/big.go", "renamed_file": true, "too_large": true},
		{"old_path": "was.go", "new_path": "moved.go", "renamed_file": true, "diff": "@@ -1 +1 @@\n-a\n+b\n"},
	}}
	h := newHarness(t, fake)
	check := func() {
		t.Helper()
		items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
		if err != nil {
			t.Fatal(err)
		}
		type file struct {
			path     string
			add, del int
		}
		var got []file
		for _, f := range findPR(t, items, 1).Files {
			if f.Deleted == nil || *f.Deleted {
				t.Errorf("%s deleted = %v, want false", f.Path, f.Deleted)
			}
			got = append(got, file{f.Path, f.Additions, f.Deletions})
		}
		want := []file{{"main.go", 10, 2}, {"new/list.go", 2, 1}, {"new/big.go", 800, 900}, {"moved.go", 1, 1}}
		if !slices.Equal(got, want) {
			t.Errorf("files = %v, want %v", got, want)
		}
	}
	check()
	// A comment fetches the details again; the renames stay joined.
	m["updatedAt"] = "2026-12-08T11:00:00Z"
	check()
}
