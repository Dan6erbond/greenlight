package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	retryablehttp "github.com/hashicorp/go-retryablehttp"
	gl "gitlab.com/gitlab-org/api/client-go"
	"golang.org/x/time/rate"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// Client reads one GitLab server through one account. GraphQL serves the
// bulk reads (the open merge requests of several projects with what changes
// silently in one query, then the details of the changed ones in batches);
// REST serves what GraphQL lacks: the diff versions, the commits behind the
// target branch and the comparison between two versions.
//
// Both go through the official Go client (gitlab.com/gitlab-org/api/client-go)
// on top of the shared HTTP client in Deps: the library's own retries and
// rate limiter are switched off, because the shared client already retries,
// schedules and tracks the rate limit per account; its token comes from the
// account's TokenSource as "Authorization: Bearer".
type Client struct {
	server  domain.Server
	account domain.Account
	tokens  provider.TokenSource
	deps    provider.Deps
	api     *gl.Client
	log     *slog.Logger

	// requests counts the requests that reached GitLab (answers from the
	// HTTP cache that GitLab was not asked about are not counted).
	requests atomic.Int64

	deletedFailures *failureCounts

	// defaultHeads are the head commits (string) of the default branches the
	// last listing read, by repo key, until GeneratedPatterns uses them.
	defaultHeads sync.Map
}

// failureCounts counts the failed attempts to read which files a merge
// request deletes, per merge request and for its latest head commit only
// (see fillDeleted). The Provider holds one for all its clients, because a
// client lives for one call.
type failureCounts struct {
	mu sync.Mutex
	m  map[string]headFailures
}

type headFailures struct {
	head string
	n    int
}

func (f *failureCounts) get(mr, head string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if h := f.m[mr]; h.head == head {
		return h.n
	}
	return 0
}

func (f *failureCounts) add(mr, head string) {
	n := f.get(mr, head) + 1
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string]headFailures{}
	}
	f.m[mr] = headFailures{head, n}
}

var _ provider.Client = (*Client)(nil)

// NewClient returns the client for account on server.
func NewClient(server domain.Server, account domain.Account, tokens provider.TokenSource, deps provider.Deps) (*Client, error) {
	deps = deps.WithDefaults()
	api, err := gl.NewAuthSourceClient(bearer{tokens},
		gl.WithBaseURL(server.APIBaseURL),
		gl.WithHTTPClient(deps.HTTP),
		gl.WithoutRetries(),
		gl.WithCustomLimiter(rate.NewLimiter(rate.Inf, 0)),
	)
	if err != nil {
		return nil, fmt.Errorf("setting up the GitLab client for %s: %w", server.Host, err)
	}
	return &Client{
		server:          server,
		account:         account,
		tokens:          tokens,
		deps:            deps,
		api:             api,
		deletedFailures: &failureCounts{},
		log:             slog.Default().With("provider", "gitlab", "host", server.Host),
	}, nil
}

// Requests returns how many requests this client sent that reached GitLab.
func (c *Client) Requests() int64 { return c.requests.Load() }

// bearer hands the library the account's token as "Authorization: Bearer".
type bearer struct{ tokens provider.TokenSource }

func (bearer) Init(context.Context, *gl.Client) error { return nil }

func (b bearer) Header(ctx context.Context) (string, string, error) {
	tok, err := b.tokens.Token(ctx)
	if err != nil {
		return "", "", fmt.Errorf("getting the account's token: %w", err)
	}
	return "Authorization", "Bearer " + tok, nil
}

func (c *Client) isViewer(login string) bool {
	return login != "" && strings.EqualFold(login, c.account.Login)
}

// opts are the request options of every call: the context, the account for
// the shared HTTP client and, on a manual refresh, revalidation.
func (c *Client) opts(ctx context.Context) []gl.RequestOptionFunc {
	return []gl.RequestOptionFunc{
		gl.WithContext(ctx),
		func(r *retryablehttp.Request) error {
			provider.PrepareRequest(r.Request, c.account, "")
			return nil
		},
	}
}

// errUnauthorized is returned when GitLab rejected the token twice.
var errUnauthorized = errors.New("GitLab rejected the account's token; log in again with glab auth login")

// call runs one library call with the account's token and, when GitLab
// answers 401, once more with a freshly fetched token. It counts the
// requests that reached GitLab. Once the token was rejected twice in a sync
// (see provider.WithTokenGuard), the sync's other calls fail right away.
func (c *Client) call(ctx context.Context, do func(opts []gl.RequestOptionFunc) (*gl.Response, error)) error {
	if provider.TokenRejected(ctx) {
		return errUnauthorized
	}
	for attempt := 0; ; attempt++ {
		resp, err := do(c.opts(ctx))
		if resp != nil && resp.Response != nil && !(fetch.FromCache(resp.Response) && !fetch.Revalidated(resp.Response)) {
			c.requests.Add(1)
		}
		if resp == nil || resp.StatusCode != http.StatusUnauthorized {
			return err
		}
		c.tokens.Forget()
		if attempt > 0 {
			provider.RejectToken(ctx)
			return errUnauthorized
		}
	}
}

// notFound reports whether a REST call failed with 404.
func notFound(err error) bool { return errors.Is(err, gl.ErrNotFound) }

// gqlError is one entry of a GraphQL response's errors.
type gqlError struct {
	Message    string         `json:"message"`
	Path       []any          `json:"path"`
	Locations  []any          `json:"locations"`
	Extensions map[string]any `json:"extensions"`
}

func (e gqlError) alias() string {
	if len(e.Path) == 0 {
		return ""
	}
	s, _ := e.Path[0].(string)
	return s
}

// gqlResult is a GraphQL response: the data, and the errors GitLab reported
// next to it, which concern single fields when data is present.
type gqlResult struct {
	Data   json.RawMessage `json:"data"`
	Errors []gqlError      `json:"errors"`
}

// query runs a GraphQL query and returns the data with the per-field
// errors. It fails as a whole when GitLab returned no data, for example
// when the query is too complex. Queries are safe to send twice, so the
// shared client retries them on transient failures.
func (c *Client) query(ctx context.Context, q string, vars map[string]any) (gqlResult, error) {
	ctx = fetch.WithIdempotent(ctx)
	var res gqlResult
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		res = gqlResult{}
		return c.api.GraphQL.Do(gl.GraphQLQuery{Query: q, Variables: vars}, &res, opts...)
	})
	if err != nil {
		return gqlResult{}, fmt.Errorf("GitLab's GraphQL API: %w", err)
	}
	if len(res.Data) == 0 || string(res.Data) == "null" {
		qe := &queryError{}
		for _, e := range res.Errors {
			qe.Messages = append(qe.Messages, e.Message)
			if len(e.Locations) > 0 || e.Extensions["code"] != nil {
				qe.Validation = true
			}
		}
		if len(qe.Messages) == 0 {
			qe.Messages = append(qe.Messages, "no data")
		}
		return gqlResult{}, qe
	}
	return res, nil
}

// queryError is a GraphQL query GitLab answered without data.
type queryError struct {
	Messages []string
	// Validation is set when an error carries locations or
	// extensions.code, as validation errors (an unknown field, a wrong
	// argument) always do: the same query fails every time.
	Validation bool
}

func (e *queryError) Error() string {
	return "GitLab's GraphQL API: " + strings.Join(e.Messages, "; ")
}

// splittable reports whether a failed query may pass when sent again in
// two halves: GitLab answered 502, 503 or 504, reported a timeout, or
// rejected the query as too complex, which scores by batch size. A rejected
// token, a failure to get the token, a held-back request or a validation
// error fails the same way every time.
func splittable(err error) bool {
	var er *gl.ErrorResponse
	if errors.As(err, &er) && er.Response != nil {
		switch er.Response.StatusCode {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var qe *queryError
	if !errors.As(err, &qe) || qe.Validation {
		return false
	}
	for _, m := range qe.Messages {
		m = strings.ToLower(m)
		if strings.Contains(m, "timeout") || strings.Contains(m, "timed out") || strings.Contains(m, "complexity") {
			return true
		}
	}
	return false
}

// aliasData splits the data of an aliased query by alias and collects the
// errors that concern a whole alias.
func aliasData(res gqlResult) (map[string]json.RawMessage, map[string]string, error) {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(res.Data, &data); err != nil {
		return nil, nil, fmt.Errorf("reading GitLab's GraphQL answer: %w", err)
	}
	msgs := map[string]string{}
	for _, e := range res.Errors {
		if a := e.alias(); a != "" && msgs[a] == "" {
			msgs[a] = e.Message
		}
	}
	return data, msgs, nil
}

// webURL turns a path GitLab returns (webPath, a pipeline's path) into a
// link on the server's web UI.
func (c *Client) webURL(path string) string {
	if path == "" {
		return ""
	}
	return strings.TrimRight(c.server.WebURL, "/") + path
}
