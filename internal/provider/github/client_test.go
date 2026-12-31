package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/time/rate"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// fakeGitHub answers the REST and GraphQL requests the client sends, from
// hand-built pull requests.
type fakeGitHub struct {
	// details are the nodes that the popovers' and sheets' queries return,
	// by query name.
	details map[string]map[string]any
	t       *testing.T
	mu      sync.Mutex
	// repos maps "owner/name" to the GraphQL ids of its open pull requests.
	repos map[string][]string
	// prs are the pull requests as prFragment selects them, by id.
	prs map[string]map[string]any
	// behind is each pull request's commits behind, by id.
	behind map[string]int
	// pages are follow-up pages by id, field and cursor.
	pages map[string]map[string]any
	// compares are REST comparisons by "base...head".
	compares map[string][]map[string]any
	// heads and attributes are the default branch head and .gitattributes
	// by repo.
	heads, attributes map[string]string
	// failBatchesOver makes a detail query with more pull requests fail as
	// a whole, as GitHub does when a heavy query times out.
	failBatchesOver int
	// token is the only token accepted; empty accepts any.
	token string
	// missing are schema fields (or "... on Bot") the server lacks, as on
	// an older GitHub Enterprise Server: a query asking for one fails
	// validation.
	missing []string
	// rejectGraphQL answers every GraphQL request with 401.
	rejectGraphQL bool
	// invalidDetails fails every detail query validation.
	invalidDetails bool
	// failVolatileOver makes a volatile query with more pull requests time
	// out.
	failVolatileOver int
	// compareStatus answers every comparison with this status when set.
	compareStatus int
	// perPage paginates the list of open pull requests; failPage answers
	// that page (counted from 1) with 500.
	perPage, failPage int
	// onVolatile runs while a volatile query is answered.
	onVolatile func()
	// refuse are paths markFileAsViewed fails on; failMarksAfter answers
	// every marking request after that many with 403 and a rate-limit hold.
	refuse         []string
	failMarksAfter int

	rest    []string // "GET path" of every REST request that reached the server
	queries []string // the kind of every GraphQL query
	notMod  int      // 304 answers
}

func newFake(t *testing.T) *fakeGitHub {
	return &fakeGitHub{
		t: t, repos: map[string][]string{}, prs: map[string]map[string]any{}, behind: map[string]int{},
		pages: map[string]map[string]any{}, compares: map[string][]map[string]any{},
		heads: map[string]string{}, attributes: map[string]string{},
	}
}

func (f *fakeGitHub) add(repo string, pr map[string]any) {
	f.repos[repo] = append(f.repos[repo], pr["id"].(string))
	f.prs[pr["id"].(string)] = pr
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.token != "" && r.Header.Get("Authorization") != "Bearer "+f.token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get(fetch.AccountHeader) != "" {
		f.t.Errorf("the account header reached the server")
	}
	if r.URL.Path == "/graphql" {
		if f.rejectGraphQL {
			f.queries = append(f.queries, "unauthorized")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.graphql(w, r)
		return
	}
	f.rest = append(f.rest, r.Method+" "+r.URL.Path)
	path := strings.TrimPrefix(r.URL.Path, "/repos/")
	parts := strings.SplitN(path, "/", 3)
	if len(parts) < 3 {
		http.NotFound(w, r)
		return
	}
	repo := parts[0] + "/" + parts[1]
	switch rest := parts[2]; {
	case rest == "pulls":
		ids, ok := f.repos[repo]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if f.perPage > 0 {
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			page = max(page, 1)
			if page == f.failPage {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			from := (page - 1) * f.perPage
			if from+f.perPage < len(ids) {
				w.Header().Set("Link", fmt.Sprintf(`<http://%s/repos/%s/pulls?page=%d>; rel="next"`, r.Host, repo, page+1))
			}
			ids = ids[min(from, len(ids)):min(from+f.perPage, len(ids))]
		}
		var list []map[string]any
		for _, id := range ids {
			p := f.prs[id]
			list = append(list, map[string]any{
				"node_id": id, "number": p["number"], "updated_at": p["updatedAt"],
				"head": map[string]any{"sha": p["headRefOid"]},
				"base": map[string]any{"repo": map[string]any{"default_branch": "main"}},
			})
		}
		w.Header().Set("Cache-Control", "private, max-age=60, s-maxage=60")
		f.writeTagged(w, r, list)
	case rest == "commits/HEAD":
		head, ok := f.heads[repo]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"`+head+`"`)
		if r.Header.Get("If-None-Match") == `"`+head+`"` {
			f.notMod++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		io.WriteString(w, head)
	case rest == "contents/.gitattributes":
		a, ok := f.attributes[repo]
		if !ok || r.URL.Query().Get("ref") != f.heads[repo] {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, a)
	case strings.HasPrefix(rest, "compare/"):
		if f.compareStatus != 0 {
			w.WriteHeader(f.compareStatus)
			return
		}
		files, ok := f.compares[strings.TrimPrefix(rest, "compare/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		f.writeTagged(w, r, map[string]any{"files": files})
	default:
		http.NotFound(w, r)
	}
}

// writeTagged writes v as JSON with an ETag, or 304 when it matches.
func (f *fakeGitHub) writeTagged(w http.ResponseWriter, r *http.Request, v any) {
	body, _ := json.Marshal(v)
	sum := sha256.Sum256(body)
	tag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		f.notMod++
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

var aliasRe = regexp.MustCompile(`\b([pv])(\d+): node\(id: \$i(\d+)\)`)

func (f *fakeGitHub) graphql(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.t.Errorf("decoding a GraphQL request: %v", err)
		return
	}
	invalid := func(what string) {
		f.queries = append(f.queries, "invalid")
		json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{
			"message":    what + " doesn't exist on type 'PullRequest'",
			"locations":  []any{map[string]any{"line": 3, "column": 5}},
			"extensions": map[string]any{"code": "undefinedField"},
		}}})
	}
	for _, m := range f.missing {
		if strings.Contains(req.Query, m) {
			invalid(m)
			return
		}
	}
	if f.invalidDetails && strings.Contains(req.Query, "fragment PR on PullRequest") {
		invalid("someField")
		return
	}
	data := map[string]any{"rateLimit": map[string]any{"cost": 1, "remaining": 4999, "resetAt": "2026-12-09T12:00:00Z"}}
	var kind string
	name, _, _ := strings.Cut(strings.TrimPrefix(req.Query, "query "), "(")
	switch q := req.Query; {
	case f.details[name] != nil:
		kind = name
		data["node"] = f.details[name]
	case strings.Contains(q, "after: $after"):
		kind = "page"
		id, after := req.Variables["id"].(string), req.Variables["after"].(string)
		field := "files"
		if strings.Contains(q, "reviewThreads(") {
			field = "reviewThreads"
		}
		data["node"] = map[string]any{field: f.pages[id+"/"+field+"/"+after]}
	case strings.Contains(q, "fragment PR on PullRequest"), strings.Contains(q, "fragment Volatile on PullRequest"):
		kind = "details"
		if strings.Contains(q, "fragment Volatile") {
			kind = "volatile"
		}
		matches := aliasRe.FindAllStringSubmatch(q, -1)
		if kind == "volatile" && f.onVolatile != nil {
			f.onVolatile()
		}
		if kind == "volatile" && f.failVolatileOver > 0 && len(matches) > f.failVolatileOver {
			f.queries = append(f.queries, "failed")
			json.NewEncoder(w).Encode(map[string]any{"data": nil, "errors": []any{map[string]any{"message": "Something went wrong while executing your query. This may be the result of a timeout."}}})
			return
		}
		if kind == "details" && f.failBatchesOver > 0 && len(matches) > f.failBatchesOver {
			f.queries = append(f.queries, "failed")
			json.NewEncoder(w).Encode(map[string]any{"data": nil, "errors": []any{map[string]any{"message": "Something went wrong while executing your query. This may be the result of a timeout."}}})
			return
		}
		if kind == "details" && req.Variables["login"] != "me" {
			f.t.Errorf("login = %v, want me", req.Variables["login"])
		}
		for _, m := range matches {
			id, _ := req.Variables["i"+m[3]].(string)
			p, ok := f.prs[id]
			if !ok {
				data[m[1]+m[2]] = nil
				continue
			}
			c := map[string]any{}
			for k, v := range p {
				c[k] = v
			}
			base, _ := c["baseRef"].(map[string]any)
			nb := map[string]any{}
			for k, v := range base {
				nb[k] = v
			}
			nb["compare"] = map[string]any{"behindBy": f.behind[id]}
			c["baseRef"] = nb
			data[m[1]+m[2]] = c
		}
	case strings.Contains(q, "markFileAsViewed"):
		kind = "mark"
		marks := 0
		for _, k := range f.queries {
			if k == "mark" {
				marks++
			}
		}
		if f.failMarksAfter > 0 && marks >= f.failMarksAfter {
			f.queries = append(f.queries, "held")
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"message":"You have exceeded a secondary rate limit."}`)
			return
		}
		delete(data, "rateLimit") // the Mutation type has no such field
		var errs []any
		for i := range strings.Count(q, "markFileAsViewed") {
			n, alias := strconv.Itoa(i), "m"+strconv.Itoa(i)
			id, path := req.Variables["i"+n].(string), req.Variables["f"+n].(string)
			if slices.Contains(f.refuse, path) {
				data[alias] = nil
				errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []any{alias}, "message": "Could not resolve to a file"})
				continue
			}
			for _, n := range f.prs[id]["files"].(map[string]any)["nodes"].([]any) {
				if file := n.(map[string]any); file["path"] == path {
					file["viewerViewedState"] = "VIEWED"
				}
			}
			data[alias] = map[string]any{"clientMutationId": nil}
		}
		f.queries = append(f.queries, kind)
		json.NewEncoder(w).Encode(map[string]any{"data": data, "errors": errs})
		return
	case strings.Contains(q, "__type("):
		kind = "schema"
		names := func(all ...string) []any {
			var out []any
			for _, n := range all {
				if !slices.ContainsFunc(f.missing, func(m string) bool { return strings.Contains(m, n) }) {
					out = append(out, map[string]any{"name": n})
				}
			}
			return out
		}
		data["pr"] = map[string]any{"fields": names("id", "statusCheckRollup", "checksUrl", "viewerLatestReviewRequest", "stackEntry")}
		data["ref"] = map[string]any{"fields": names("name", "rules")}
		data["reviewer"] = map[string]any{"possibleTypes": names("User", "Bot", "Mannequin", "Team")}
	case strings.Contains(q, "nodes(ids: $ids)"):
		kind = "viewed"
		var nodes []any
		for _, id := range req.Variables["ids"].([]any) {
			p, ok := f.prs[id.(string)]
			if !ok {
				nodes = append(nodes, nil)
				continue
			}
			nodes = append(nodes, map[string]any{"id": p["id"], "files": p["files"]})
		}
		data["nodes"] = nodes
	case strings.Contains(q, "search("):
		kind = "search:" + req.Variables["q"].(string)
		data["search"] = map[string]any{"nodes": []any{
			map[string]any{"nameWithOwner": "o/r", "name": "r", "description": "d", "url": "https://github.com/o/r",
				"isPrivate": true, "isArchived": false, "defaultBranchRef": map[string]any{"name": "main"}},
			map[string]any{}, // a result the account cannot see
		}}
	default:
		f.t.Errorf("unexpected query: %s", q)
	}
	f.queries = append(f.queries, kind)
	json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (f *fakeGitHub) count(kind string) int {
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

func (f *fakeGitHub) restCount(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.rest {
		if r == "GET "+path {
			n++
		}
	}
	return n
}

func (f *fakeGitHub) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rest, f.queries, f.notMod = nil, nil, 0
}

// prJSON builds a pull request as prFragment selects it.
func prJSON(id string, n int, head, updated string) map[string]any {
	u := "https://github.com/o/r/pull/" + strconv.Itoa(n)
	return map[string]any{
		"id": id, "number": n, "title": "PR " + strconv.Itoa(n), "url": u, "isDraft": false,
		"createdAt": "2026-12-01T10:00:00Z", "updatedAt": updated,
		"baseRefName": "main", "headRefName": "branch-" + strconv.Itoa(n), "headRefOid": head, "isCrossRepository": false,
		"author": map[string]any{"login": "alice"}, "viewerDidAuthor": false, "checksUrl": u + "/checks",
		"mergeable": "MERGEABLE", "reviewDecision": nil,
		"assignees": map[string]any{"nodes": []any{}}, "viewerLatestReviewRequest": nil,
		"reviewRequests": map[string]any{"nodes": []any{}}, "timelineItems": map[string]any{"nodes": []any{}},
		"latestOpinionatedReviews": map[string]any{"nodes": []any{}}, "approvals": map[string]any{"nodes": []any{}},
		"latestReviews": map[string]any{"nodes": []any{}}, "viewerReviews": map[string]any{"nodes": []any{}},
		"files": map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": []any{
			map[string]any{"path": "main.go", "additions": 10, "deletions": 2, "viewerViewedState": "UNVIEWED"},
		}},
		"reviewThreads":     map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": []any{}},
		"statusCheckRollup": nil,
		"baseRef":           map[string]any{"rules": map[string]any{"nodes": []any{}}, "branchProtectionRule": nil},
		"stackEntry":        nil,
	}
}

func review(loginName, state, at string) map[string]any {
	return map[string]any{"state": state, "submittedAt": at, "author": map[string]any{"login": loginName, "name": strings.ToUpper(loginName)}}
}

func comment(author, at string) map[string]any {
	return map[string]any{"nodes": []any{map[string]any{"author": map[string]any{"login": author}, "url": "https://github.com/o/r/pull/1#c-" + at, "createdAt": at}}}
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
	fake   *fakeGitHub
	store  *store.Store
	client *Client
	tokens *staticTokens
	repo   domain.RepoRef
}

func newHarness(t *testing.T, fake *fakeGitHub, caps domain.Capabilities) *harness {
	t.Helper()
	return newHarnessOn(t, fake, "github.com", caps)
}

// newHarnessOn is newHarness for a server with the given host name, for
// example a GitHub Enterprise Server.
func newHarnessOn(t *testing.T, fake *fakeGitHub, host string, caps domain.Capabilities) *harness {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fc := fetch.NewClient(fetch.Options{Cache: st, Rate: rate.Inf, Burst: 100})
	server := domain.Server{Provider: domain.ProviderGitHub, Host: host, WebURL: "https://" + host,
		APIBaseURL: srv.URL, GraphQLURL: srv.URL + "/graphql", Capabilities: caps}
	acc := domain.Account{Provider: domain.ProviderGitHub, Host: host, Login: "me"}
	tokens := &staticTokens{tokens: []string{"token"}}
	return &harness{
		fake: fake, store: st, tokens: tokens,
		client: NewClient(server, acc, tokens, provider.Deps{HTTP: fc.HTTP, Cache: st}),
		repo:   domain.RepoRef{Provider: domain.ProviderGitHub, Host: host, Account: "me", FullPath: "o/r"},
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
	t.Fatalf("pull request #%d not in %d items", n, len(items))
	return domain.PullRequest{}
}

func TestReviewItemsFillsEveryField(t *testing.T) {
	fake := newFake(t)
	p1 := prJSON("PR_1", 1, "head1", "2026-12-08T10:00:00Z")
	p1["assignees"] = map[string]any{"nodes": []any{map[string]any{"login": "Me"}}}
	p1["reviewRequests"] = map[string]any{"nodes": []any{
		map[string]any{"requestedReviewer": map[string]any{"__typename": "User", "login": "me", "name": "Me"}},
		map[string]any{"requestedReviewer": map[string]any{"__typename": "Team", "combinedSlug": "o/core", "name": "Core"}},
		map[string]any{"requestedReviewer": map[string]any{"__typename": "User", "login": "carol", "name": "Carol"}},
	}}
	p1["timelineItems"] = map[string]any{"nodes": []any{
		map[string]any{"createdAt": "2026-12-02T09:00:00Z", "requestedReviewer": map[string]any{"__typename": "User", "login": "me"}},
		map[string]any{"createdAt": "2026-12-05T09:00:00Z", "requestedReviewer": map[string]any{"__typename": "User", "login": "me"}},
		map[string]any{"createdAt": "2026-12-06T09:00:00Z", "requestedReviewer": map[string]any{"__typename": "User", "login": "bob"}},
	}}
	p1["latestOpinionatedReviews"] = map[string]any{"nodes": []any{
		review("bob", "APPROVED", "2026-12-03T10:00:00Z"),
		review("carol", "CHANGES_REQUESTED", "2026-12-04T10:00:00Z"),
	}}
	p1["approvals"] = map[string]any{"nodes": []any{map[string]any{"state": "APPROVED"}, map[string]any{"state": "CHANGES_REQUESTED"}}}
	p1["latestReviews"] = map[string]any{"nodes": []any{
		review("bob", "COMMENTED", "2026-12-07T10:00:00Z"),
		review("dave", "COMMENTED", "2026-12-04T11:00:00Z"),
		review("alice", "COMMENTED", "2026-12-07T12:00:00Z"), // the author's own reply
	}}
	p1["viewerReviews"] = map[string]any{"nodes": []any{map[string]any{"submittedAt": "2026-12-03T08:00:00Z", "commit": map[string]any{"oid": "old1"}}}}
	p1["reviewDecision"] = "CHANGES_REQUESTED"
	p1["baseRef"] = map[string]any{
		"rules": map[string]any{"nodes": []any{
			map[string]any{"type": "PULL_REQUEST", "parameters": map[string]any{"requiredApprovingReviewCount": 2}},
			map[string]any{"type": "DELETION", "parameters": nil},
		}},
		"branchProtectionRule": nil,
	}
	p1["statusCheckRollup"] = map[string]any{"state": "FAILURE", "contexts": map[string]any{"nodes": []any{
		map[string]any{"__typename": "CheckRun", "conclusion": "SUCCESS", "detailsUrl": "https://ci/ok", "url": "https://github.com/run/1"},
		map[string]any{"__typename": "StatusContext", "state": "PENDING", "targetUrl": "https://ci/pending"},
		map[string]any{"__typename": "CheckRun", "conclusion": "TIMED_OUT", "detailsUrl": "", "url": "https://github.com/run/3"},
	}}}
	p1["mergeable"] = "CONFLICTING"
	p1["files"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": true, "endCursor": "f1"}, "nodes": []any{
		map[string]any{"path": "a.go", "additions": 10, "deletions": 5, "viewerViewedState": "VIEWED"},
		map[string]any{"path": "b.go", "additions": 1, "deletions": 0, "viewerViewedState": "DISMISSED"},
	}}
	fake.pages["PR_1/files/f1"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": true, "endCursor": "f2"}, "nodes": []any{
		map[string]any{"path": "c.go", "additions": 3, "deletions": 3, "viewerViewedState": "UNVIEWED"},
	}}
	fake.pages["PR_1/files/f2"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": []any{
		map[string]any{"path": "d.go", "additions": 0, "deletions": 9, "viewerViewedState": "VIEWED"},
	}}
	p1["reviewThreads"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": true, "endCursor": "t1"}, "nodes": []any{
		map[string]any{"id": "T1", "isResolved": false, "first": comment("me", "2026-12-03T08:00:00Z"), "last": comment("alice", "2026-12-08T09:00:00Z")},
		map[string]any{"id": "T2", "isResolved": true, "first": comment("bob", "2026-12-03T08:00:00Z"), "last": comment("bob", "2026-12-03T08:00:00Z")},
	}}
	fake.pages["PR_1/reviewThreads/t1"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": []any{
		map[string]any{"id": "T3", "isResolved": false, "first": comment("dave", "2026-12-04T08:00:00Z"), "last": comment("dave", "2026-12-08T11:00:00Z")},
	}}
	fake.behind["PR_1"] = 4
	// A rebase onto a moved base branch between the review and the head:
	// upstream.go is not the pull request's, so it does not count.
	fake.compares["old1...head1"] = []map[string]any{
		{"filename": "a.go", "additions": 30, "deletions": 5},
		{"filename": "b2.go", "previous_filename": "b.go", "additions": 2, "deletions": 0},
		{"filename": "upstream.go", "additions": 400, "deletions": 90},
	}
	fake.add("o/r", p1)

	h := newHarness(t, fake, capabilities("github.com"))
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	pr := findPR(t, items, 1)

	if pr.ID != "PR_1" || pr.Author != "alice" || pr.AuthoredByMe || !pr.Assigned || !pr.ReviewRequested {
		t.Errorf("identity and relation = %+v", pr)
	}
	if pr.ReviewRequestedAt == nil || pr.ReviewRequestedAt.Format("01-02") != "12-05" {
		t.Errorf("ReviewRequestedAt = %v, want the latest request of me", pr.ReviewRequestedAt)
	}
	if got := len(pr.Files); got != 4 {
		t.Fatalf("files = %d, want 4 across three pages", got)
	}
	if !pr.Files[0].Viewed || pr.Files[1].Viewed || !pr.Files[3].Viewed {
		t.Errorf("viewed = %+v; DISMISSED must count as not viewed", pr.Files)
	}
	if pr.CheckStatus != (domain.CheckStatus{State: domain.ChecksFailing, URL: pr.URL + "/checks", FailingURL: "https://github.com/run/3"}) {
		t.Errorf("checks = %+v", pr.CheckStatus)
	}
	if pr.MergeState != domain.MergeConflicts || pr.CommitsBehind != 4 {
		t.Errorf("merge = %s, behind = %d", pr.MergeState, pr.CommitsBehind)
	}
	if pr.Approvals != 1 || pr.ApprovalRequirement != (domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2, Met: false}) {
		t.Errorf("approvals = %d, requirement = %+v", pr.Approvals, pr.ApprovalRequirement)
	}
	lr := pr.LastReview
	if lr == nil || lr.CommitSHA != "old1" || lr.LinesChangedSince == nil || *lr.LinesChangedSince != 37 ||
		lr.ChangesSinceURL != "https://github.com/o/r/pull/1/changes/old1..head1" {
		t.Errorf("last review = %+v", lr)
	}

	states := map[string]domain.ReviewerState{}
	for _, r := range pr.Reviewers {
		states[r.Login] = r.State
	}
	want := map[string]domain.ReviewerState{
		"me":     domain.ReviewerPending,
		"o/core": domain.ReviewerPending,
		// Re-requested, but the change request still stands.
		"carol": domain.ReviewerChangesRequested,
		// A later comment does not undo the approval.
		"bob":  domain.ReviewerApproved,
		"dave": domain.ReviewerCommented,
	}
	if len(states) != len(want) {
		t.Errorf("reviewers = %+v; the author must not be listed", pr.Reviewers)
	}
	for k, v := range want {
		if states[k] != v {
			t.Errorf("reviewer %s = %q, want %q", k, states[k], v)
		}
	}
	if pr.LastReviewerActivityAt == nil || pr.LastReviewerActivityAt.Format("01-02 15") != "12-08 11" {
		t.Errorf("LastReviewerActivityAt = %v, want dave's thread comment on the second page", pr.LastReviewerActivityAt)
	}

	if len(pr.Threads) != 3 {
		t.Fatalf("threads = %+v", pr.Threads)
	}
	t1 := pr.Threads[0]
	if !t1.StartedByMe || t1.LastCommentByMe || t1.LastCommentAuthor != "alice" || t1.Resolved || t1.URL == "" {
		t.Errorf("thread T1 = %+v", t1)
	}
	if !pr.Threads[1].Resolved || pr.Threads[1].StartedByMe {
		t.Errorf("thread T2 = %+v", pr.Threads[1])
	}

	if n := fake.count("details"); n != 1 {
		t.Errorf("detail queries = %d, want 1", n)
	}
	if n := fake.count("page"); n != 3 {
		t.Errorf("page queries = %d, want 2 file pages and 1 thread page", n)
	}
	if h.client.GraphQLCost() != 4 {
		t.Errorf("cost = %d, want the sum of the four queries' rateLimit.cost", h.client.GraphQLCost())
	}
}

func TestReviewItemsGroupsNativeAndInferredStacks(t *testing.T) {
	fake := newFake(t)
	at := "2026-12-08T10:00:00Z"
	// 1 <- 2 inferred by branch; 3 and 4 in a native stack, 4 at the bottom.
	p1 := prJSON("PR_1", 1, "h1", at)
	p2 := prJSON("PR_2", 2, "h2", at)
	p2["baseRefName"] = "branch-1"
	p3 := prJSON("PR_3", 3, "h3", at)
	p4 := prJSON("PR_4", 4, "h4", at)
	stack := map[string]any{"id": "STACK_1", "number": 9, "baseRefName": "main", "size": 3}
	p3["stackEntry"] = map[string]any{"position": 2, "stack": stack}
	p4["stackEntry"] = map[string]any{"position": 1, "stack": stack}
	p3["baseRefName"] = "branch-4"
	for _, p := range []map[string]any{p1, p2, p3, p4} {
		fake.add("o/r", p)
	}
	h := newHarness(t, fake, capabilities("github.com"))
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want two stacks", len(items))
	}
	inferred, native := items[0], items[1]
	if inferred.Stack == nil || inferred.Stack.Native || inferred.PRs[0].Number != 1 || inferred.PRs[1].Number != 2 {
		t.Errorf("inferred = %+v", inferred)
	}
	if native.Stack == nil || !native.Stack.Native || native.Stack.Number != 9 || native.Stack.Size != 3 ||
		native.PRs[0].Number != 4 || native.PRs[1].Number != 3 {
		t.Errorf("native = %+v", native)
	}
}

func TestReviewItemsOmitsStackFieldsWithoutNativeStacks(t *testing.T) {
	fake := newFake(t)
	fake.missing = []string{"stackEntry"}
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarnessOn(t, fake, "ghe.example.com", capabilities("ghe.example.com"))
	ctx := provider.WithManualRefresh(context.Background())
	for range 2 { // the details, then the volatile fields
		if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
			t.Fatal(err)
		}
	}
	if fake.count("volatile") != 1 {
		t.Errorf("queries = %v", fake.queries)
	}
}

func TestReviewItemsRefreshesCheaply(t *testing.T) {
	fake := newFake(t)
	at := "2026-12-08T10:00:00Z"
	fake.add("o/r", prJSON("PR_1", 1, "h1", at))
	fake.add("o/r", prJSON("PR_2", 2, "h2", at))
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := context.Background()
	repos := []domain.RepoRef{h.repo}
	if _, err := h.client.ReviewItems(ctx, repos); err != nil {
		t.Fatal(err)
	}

	// Within GitHub's max-age the list comes from the HTTP cache without a
	// request; nothing changed, so only the volatile query runs.
	fake.reset()
	if _, err := h.client.ReviewItems(ctx, repos); err != nil {
		t.Fatal(err)
	}
	if n := fake.restCount("/repos/o/r/pulls"); n != 0 {
		t.Errorf("list requests = %d, want 0 within max-age", n)
	}
	if fake.count("details") != 0 || fake.count("volatile") != 1 {
		t.Errorf("queries = %v, want one volatile query", fake.queries)
	}

	// A manual refresh revalidates: one request, answered 304.
	fake.reset()
	fake.mu.Lock()
	fake.prs["PR_1"]["mergeable"] = "CONFLICTING" // does not change updatedAt
	fake.behind["PR_1"] = 3
	fake.prs["PR_2"]["statusCheckRollup"] = map[string]any{"state": "FAILURE", "contexts": map[string]any{"nodes": []any{
		map[string]any{"__typename": "StatusContext", "state": "ERROR", "targetUrl": "https://ci/2"},
	}}}
	fake.mu.Unlock()
	items, err := h.client.ReviewItems(provider.WithManualRefresh(ctx), repos)
	if err != nil {
		t.Fatal(err)
	}
	if fake.restCount("/repos/o/r/pulls") != 1 || fake.notMod != 1 {
		t.Errorf("list requests = %d with %d answered 304, want one 304", fake.restCount("/repos/o/r/pulls"), fake.notMod)
	}
	// The newly failing checks need the details for the failing job.
	if fake.count("volatile") != 1 || fake.count("details") != 1 {
		t.Errorf("queries = %v, want a volatile and one detail query", fake.queries)
	}
	if pr := findPR(t, items, 1); pr.MergeState != domain.MergeConflicts || pr.CommitsBehind != 3 {
		t.Errorf("patched #1 = %s behind %d", pr.MergeState, pr.CommitsBehind)
	}
	if pr := findPR(t, items, 2); pr.CheckStatus.FailingURL != "https://ci/2" {
		t.Errorf("#2 checks = %+v", pr.CheckStatus)
	}
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	for _, cp := range cached {
		if cp.PullRequest.Number == 1 && cp.PullRequest.MergeState != domain.MergeConflicts {
			t.Error("the patched snapshot was not saved")
		}
	}

	// A pull request that was updated is fetched in full; a closed one
	// leaves the cache.
	fake.reset()
	fake.mu.Lock()
	fake.prs["PR_1"]["updatedAt"] = "2026-12-09T08:00:00Z"
	fake.prs["PR_1"]["title"] = "Renamed"
	fake.repos["o/r"] = []string{"PR_1"}
	fake.mu.Unlock()
	items, err = h.client.ReviewItems(provider.WithManualRefresh(ctx), repos)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].PRs[0].Title != "Renamed" {
		t.Errorf("items = %+v", items)
	}
	if fake.count("volatile") != 0 || fake.count("details") != 1 {
		t.Errorf("queries = %v, want only one detail query", fake.queries)
	}
	cached, _ = h.store.CachedPullRequests(ctx, h.repo)
	if len(cached) != 1 {
		t.Errorf("cached = %d pull requests, want the closed one pruned", len(cached))
	}
	if _, ok, _ := h.store.RepoSyncedAt(ctx, h.repo); !ok {
		t.Error("the sync was not recorded")
	}
}

func TestReviewItemsKeepsGoingWhenARepoFails(t *testing.T) {
	fake := newFake(t)
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake, capabilities("github.com"))
	gone := h.repo
	gone.FullPath = "o/gone"
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{gone, h.repo})
	if len(items) != 1 {
		t.Errorf("items = %d, want the readable repo's pull request", len(items))
	}
	var re *provider.RepoError
	if !errors.As(err, &re) || re.Repo.FullPath != "o/gone" || !errors.Is(err, provider.ErrRepoNotFound) {
		t.Errorf("err = %v, want a RepoError for o/gone with ErrRepoNotFound", err)
	}
}

func TestFetchDetailsSplitsAFailingBatch(t *testing.T) {
	fake := newFake(t)
	fake.failBatchesOver = 1
	for i := 1; i <= 3; i++ {
		fake.add("o/r", prJSON(fmt.Sprintf("PR_%d", i), i, fmt.Sprintf("h%d", i), "2026-12-08T10:00:00Z"))
	}
	h := newHarness(t, fake, capabilities("github.com"))
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Errorf("items = %d, want 3 after splitting", len(items))
	}
	if fake.count("details") != 3 || fake.count("failed") != 2 {
		t.Errorf("queries = %v", fake.queries)
	}
}

func TestRetriesOnceWithAFreshToken(t *testing.T) {
	fake := newFake(t)
	fake.token = "fresh"
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake, capabilities("github.com"))
	h.tokens.tokens = []string{"stale", "fresh"}
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %d, err = %v", len(items), err)
	}
	if h.tokens.forgot != 1 {
		t.Errorf("Forget called %d times, want 1", h.tokens.forgot)
	}

	h.tokens.tokens = []string{"bad"}
	h.tokens.forgot = 0
	_, err = h.client.SearchRepos(context.Background(), "x")
	if !errors.Is(err, errUnauthorized) {
		t.Errorf("err = %v, want errUnauthorized after two rejections", err)
	}
}

func TestGeneratedPatternsRefetchesOnlyWhenTheHeadMoves(t *testing.T) {
	fake := newFake(t)
	fake.heads["o/r"] = "c1"
	fake.attributes["o/r"] = "*.pb.go linguist-generated\napi/** -linguist-generated\n"
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := context.Background()
	got, err := h.client.GeneratedPatterns(ctx, h.repo)
	if err != nil || len(got) != 2 || !got[0].Generated || got[1].Generated {
		t.Fatalf("patterns = %+v, %v", got, err)
	}
	fake.reset()
	if _, err := h.client.GeneratedPatterns(ctx, h.repo); err != nil {
		t.Fatal(err)
	}
	if fake.restCount("/repos/o/r/contents/.gitattributes") != 0 || fake.notMod != 1 {
		t.Errorf("rest = %v, 304s = %d; want only the head check, answered 304", fake.rest, fake.notMod)
	}
	fake.reset()
	fake.heads["o/r"] = "c2"
	fake.attributes["o/r"] = "gen/** linguist-generated=true\n"
	got, err = h.client.GeneratedPatterns(ctx, h.repo)
	if err != nil || len(got) != 1 || got[0].Pattern != "gen/**" {
		t.Errorf("patterns after the head moved = %+v, %v", got, err)
	}
	ga, ok, _ := h.store.CachedGitAttributes(ctx, h.repo)
	if !ok || ga.HeadSHA != "c2" {
		t.Errorf("cached = %+v", ga)
	}

	// A repo without .gitattributes is cached as empty.
	fake.heads["o/plain"] = "p1"
	plain := h.repo
	plain.FullPath = "o/plain"
	got, err = h.client.GeneratedPatterns(ctx, plain)
	if err != nil || len(got) != 0 {
		t.Errorf("patterns without .gitattributes = %+v, %v", got, err)
	}
}

func TestViewedStatesUpdatesTheCache(t *testing.T) {
	fake := newFake(t)
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := context.Background()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.prs["PR_1"]["files"].(map[string]any)["nodes"].([]any)[0].(map[string]any)["viewerViewedState"] = "VIEWED"
	fake.mu.Unlock()
	got, err := h.client.ViewedStates(ctx, []domain.PRRef{{Repo: h.repo, Number: 1, ID: "PR_1"}, {Repo: h.repo, Number: 9, ID: "PR_GONE"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got["PR_1"][0].Viewed {
		t.Errorf("viewed = %+v", got)
	}
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	if len(cached) != 1 || !cached[0].PullRequest.Files[0].Viewed {
		t.Errorf("cached files = %+v", cached)
	}
	// The snapshot is still current for change detection.
	fake.reset()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	if fake.count("details") != 0 {
		t.Errorf("queries = %v, want no detail query", fake.queries)
	}
}

func TestSearchRepos(t *testing.T) {
	fake := newFake(t)
	h := newHarness(t, fake, capabilities("github.com"))
	repos, err := h.client.SearchRepos(context.Background(), "octo/hel")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].Ref.FullPath != "o/r" || repos[0].Ref.Account != "me" || !repos[0].Private || repos[0].DefaultBranch != "main" {
		t.Errorf("repos = %+v", repos)
	}
	if fake.queries[0] != "search:hel in:name user:octo fork:true" {
		t.Errorf("query = %q", fake.queries[0])
	}
}

func TestSearchQuery(t *testing.T) {
	for in, want := range map[string]string{
		"greenlight":         "greenlight in:name fork:true",
		" Dan6erbond/green ": "green in:name user:Dan6erbond fork:true",
		"Dan6erbond/":        "user:Dan6erbond fork:true",
		"stars:>5 go":        "stars:>5 go in:name fork:true",
	} {
		if got := searchQuery(in); got != want {
			t.Errorf("searchQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestApprovalRequirement(t *testing.T) {
	str := func(s string) *string { return &s }
	count := func(n int) *gqlBaseRef {
		b := &gqlBaseRef{}
		b.BranchProtectionRule = &struct {
			RequiredApprovingReviewCount *int `json:"requiredApprovingReviewCount"`
		}{&n}
		return b
	}
	for _, tc := range []struct {
		name      string
		base      *gqlBaseRef
		decision  *string
		approvals int
		want      domain.ApprovalRequirement
	}{
		{"nothing required", nil, nil, 0, domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired, Met: true}},
		{"verdict only", nil, str("REVIEW_REQUIRED"), 1, domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict}},
		{"verdict approved", nil, str("APPROVED"), 1, domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict, Met: true}},
		{"count follows the verdict", count(2), str("REVIEW_REQUIRED"), 2, domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2}},
		{"count approved", count(1), str("APPROVED"), 1, domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 1, Met: true}},
		{"zero count with a verdict", count(0), str("REVIEW_REQUIRED"), 0, domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict}},
	} {
		got := approvalRequirement(&gqlPR{BaseRef: tc.base, ReviewDecision: tc.decision}, tc.approvals)
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestNextLink(t *testing.T) {
	h := `<https://api.github.com/repositories/1/pulls?page=2>; rel="next", <https://api.github.com/repositories/1/pulls?page=5>; rel="last"`
	if got := nextLink(h); got != "https://api.github.com/repositories/1/pulls?page=2" {
		t.Errorf("nextLink = %q", got)
	}
	if nextLink(`<x>; rel="prev"`) != "" {
		t.Error("nextLink found a next page in a prev-only header")
	}
}
