package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	graphql "github.com/hasura/go-graphql-client"
	"github.com/jonboulle/clockwork"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// Client reads one GitHub server through one account. REST serves the cheap
// requests that GitHub answers with ETags (the open pull request lists, the
// default branch's head, .gitattributes, comparisons), so an unchanged one
// costs a free 304; GraphQL serves the details in bulk. Every request goes
// through the shared HTTP client in Deps.
type Client struct {
	server  domain.Server
	account domain.Account
	tokens  provider.TokenSource
	deps    provider.Deps
	gql     *graphql.Client
	log     *slog.Logger

	// cost adds up the GraphQL rate-limit points this client spent.
	cost atomic.Int64
}

var _ provider.Client = (*Client)(nil)

// NewClient returns the client for account on server.
func NewClient(server domain.Server, account domain.Account, tokens provider.TokenSource, deps provider.Deps) *Client {
	if deps.HTTP == nil {
		deps.HTTP = http.DefaultClient
	}
	if deps.Cache == nil {
		deps.Cache = provider.NoCache{}
	}
	if deps.Clock == nil {
		deps.Clock = clockwork.NewRealClock()
	}
	return &Client{
		server:  server,
		account: account,
		tokens:  tokens,
		deps:    deps,
		gql:     graphql.NewClient(server.GraphQLURL, deps.HTTP),
		log:     slog.Default().With("provider", "github", "host", server.Host),
	}
}

// GraphQLCost returns the GraphQL rate-limit points this client has spent,
// as GitHub reported them in rateLimit.cost.
func (c *Client) GraphQLCost() int64 { return c.cost.Load() }

func (c *Client) viewer() string { return c.account.Login }

func (c *Client) isViewer(login string) bool {
	return login != "" && strings.EqualFold(login, c.account.Login)
}

// errUnauthorized is returned when GitHub rejected the token twice.
var errUnauthorized = errors.New("GitHub rejected the account's token; log in again with gh auth login")

// withToken runs do with the account's token and, when GitHub answers 401,
// once more with a freshly fetched one. Once the token was rejected twice
// in a sync (see provider.WithTokenGuard), the sync's other requests fail
// right away.
func (c *Client) withToken(ctx context.Context, do func(token string) (unauthorized bool, err error)) error {
	if provider.TokenRejected(ctx) {
		return errUnauthorized
	}
	for attempt := 0; ; attempt++ {
		tok, err := c.tokens.Token(ctx)
		if err != nil {
			return fmt.Errorf("getting the token of %s: %w", c.account.Key(), err)
		}
		unauthorized, err := do(tok)
		if !unauthorized {
			return err
		}
		c.tokens.Forget()
		if attempt > 0 {
			provider.RejectToken(ctx)
			return errUnauthorized
		}
	}
}

// statusError is a REST response GitHub answered with an error status.
type statusError struct {
	Status int
	URL    string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("GitHub answered %d for %s", e.Status, e.URL)
}

func isStatus(err error, codes ...int) bool {
	var se *statusError
	if !errors.As(err, &se) {
		return false
	}
	for _, c := range codes {
		if se.Status == c {
			return true
		}
	}
	return false
}

// restURL joins the REST API root with path segments, escaping each.
func (c *Client) restURL(query url.Values, segments ...string) string {
	esc := make([]string, len(segments))
	for i, s := range segments {
		esc[i] = url.PathEscape(s)
	}
	u := strings.TrimRight(c.server.APIBaseURL, "/") + "/" + strings.Join(esc, "/")
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

// get sends a GET to a REST URL and returns the response with its body read.
// accept defaults to GitHub's JSON media type. Statuses from 300 up are
// returned as *statusError.
func (c *Client) get(ctx context.Context, rawURL, accept string) (*http.Response, []byte, error) {
	if accept == "" {
		accept = "application/vnd.github+json"
	}
	var resp *http.Response
	var body []byte
	err := c.withToken(ctx, func(tok string) (bool, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return false, err
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		provider.PrepareRequest(req, c.account, tok)
		r, err := c.deps.HTTP.Do(req)
		if err != nil {
			return false, err
		}
		defer r.Body.Close()
		if r.StatusCode == http.StatusUnauthorized {
			return true, nil
		}
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return false, err
		}
		if r.StatusCode >= 300 {
			return false, &statusError{Status: r.StatusCode, URL: rawURL}
		}
		resp, body = r, b
		return false, nil
	})
	return resp, body, err
}

// getJSON GETs a REST URL and decodes the JSON body into out.
func (c *Client) getJSON(ctx context.Context, rawURL string, out any) (*http.Response, error) {
	resp, body, err := c.get(ctx, rawURL, "")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return nil, fmt.Errorf("reading GitHub's answer for %s: %w", rawURL, err)
	}
	return resp, nil
}

// rateLimit is the rateLimit field every query asks for.
type rateLimit struct {
	Cost      int    `json:"cost"`
	Remaining int    `json:"remaining"`
	ResetAt   string `json:"resetAt"`
}

const rateLimitField = "rateLimit { cost remaining resetAt }"

// gqlError is one entry of a GraphQL response's errors.
type gqlError struct {
	Type    string
	Message string
	Path    []any
}

// gqlResult is a GraphQL response: the data, and the errors GitHub reported
// next to it, which concern single fields (a node that is gone, a ref that
// cannot be compared) when data is present.
type gqlResult struct {
	Data   json.RawMessage
	Errors []gqlError
}

// alias returns the first path element of an error, which is the top-level
// alias it concerns.
func (e gqlError) alias() string {
	if len(e.Path) == 0 {
		return ""
	}
	s, _ := e.Path[0].(string)
	return s
}

// query runs a GraphQL query, adds its cost to the client's total and
// returns the data with the per-field errors. It fails as a whole when
// GitHub returned no data. Queries are safe to send twice, so the shared
// client retries them on transient failures.
func (c *Client) query(ctx context.Context, q string, vars map[string]any) (gqlResult, error) {
	ctx = fetch.WithIdempotent(ctx)
	var data []byte
	var gerrs graphql.Errors
	err := c.withToken(ctx, func(tok string) (bool, error) {
		cl := c.gql.WithRequestModifier(func(req *http.Request) {
			provider.PrepareRequest(req, c.account, tok)
		})
		d, err := cl.ExecRaw(ctx, q, vars)
		if err == nil {
			data, gerrs = d, nil
			return false, nil
		}
		var ne graphql.NetworkError
		if errors.As(err, &ne) && ne.StatusCode() == http.StatusUnauthorized {
			return true, nil
		}
		if !errors.As(err, &gerrs) || len(d) == 0 || string(d) == "null" {
			return false, graphQLFailure(err)
		}
		data = d
		return false, nil
	})
	if err != nil {
		return gqlResult{}, err
	}
	res := gqlResult{Data: data}
	for _, e := range gerrs {
		t, _ := e.Extensions["type"].(string)
		res.Errors = append(res.Errors, gqlError{Type: t, Message: e.Message, Path: e.Path})
	}
	var rl struct {
		RateLimit *rateLimit `json:"rateLimit"`
	}
	if json.Unmarshal(data, &rl) == nil && rl.RateLimit != nil {
		c.cost.Add(int64(rl.RateLimit.Cost))
		c.log.Debug("GraphQL query", "cost", rl.RateLimit.Cost, "remaining", rl.RateLimit.Remaining)
	}
	return res, nil
}

// queryError is a GraphQL query GitHub failed as a whole.
type queryError struct {
	// Status is the HTTP status when GitHub answered with an error status.
	Status   int
	Messages []string
	// Validation is set when an error carries locations or
	// extensions.code, as GitHub's validation errors (an unknown field, a
	// wrong argument) always do: the same query fails every time.
	Validation bool
	cause      error
}

func (e *queryError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("GitHub's GraphQL API: %v", e.cause)
	}
	if e.Status != 0 {
		return fmt.Sprintf("GitHub's GraphQL API answered %d", e.Status)
	}
	return "GitHub's GraphQL API: " + strings.Join(e.Messages, "; ")
}

func (e *queryError) Unwrap() error { return e.cause }

// transient reports whether a failed query may succeed when sent again in
// smaller parts: GitHub answered 502, 503 or 504, or reported its timeout
// ("Something went wrong while executing your query. This may be the
// result of a timeout"). A rejected token, a failure to get the token, a
// held-back request or a validation error fails the same way every time.
func transient(err error) bool {
	var qe *queryError
	if !errors.As(err, &qe) || qe.cause != nil || qe.Validation {
		return false
	}
	switch qe.Status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	for _, m := range qe.Messages {
		m = strings.ToLower(m)
		if strings.Contains(m, "timeout") || strings.Contains(m, "timed out") || strings.Contains(m, "something went wrong") {
			return true
		}
	}
	return false
}

// graphQLFailure turns the library's error into a *queryError. GitHub's
// messages never contain the token.
func graphQLFailure(err error) error {
	var ne graphql.NetworkError
	if errors.As(err, &ne) {
		return &queryError{Status: ne.StatusCode()}
	}
	var gerrs graphql.Errors
	if errors.As(err, &gerrs) && len(gerrs) > 0 {
		qe := &queryError{}
		for _, e := range gerrs {
			if cause := e.Unwrap(); cause != nil {
				// A request that never got a GraphQL answer, for example
				// one held back by the rate-limit tracker: keep the cause.
				return &queryError{cause: cause}
			}
			qe.Messages = append(qe.Messages, e.Message)
			if len(e.Locations) > 0 || e.Extensions["code"] != nil {
				qe.Validation = true
			}
		}
		return qe
	}
	return &queryError{cause: err}
}

// splitPath returns the owner and name of a GitHub repo path.
func splitPath(fullPath string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(strings.Trim(fullPath, "/"), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("%q is not a GitHub repo path of the form owner/name", fullPath)
	}
	return owner, name, nil
}
