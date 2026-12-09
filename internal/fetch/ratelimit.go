package fetch

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"
)

// Budget is the latest rate-limit budget one account has on a host, as the
// forge's response headers reported it.
type Budget struct {
	// Account is the account's key (domain.Account.Key); empty for requests
	// sent without an account.
	Account string `json:"account"`
	// Resource names the budget when the forge keeps several per account,
	// for example GitHub's "core", "graphql" and "search"; empty otherwise.
	Resource string `json:"resource"`
	// Limit is the size of the budget per window.
	Limit int `json:"limit"`
	// Remaining is what is left of it.
	Remaining int `json:"remaining"`
	// ResetAt is when the budget fills up again; nil when the forge did not
	// say.
	ResetAt *time.Time `json:"resetAt"`
	// UpdatedAt is when the response carrying these numbers arrived.
	UpdatedAt time.Time `json:"updatedAt"`
}

// RateLimitStatus is the rate-limit state of one host: every account's
// budgets and whether Greenlight is holding requests back.
type RateLimitStatus struct {
	// Host is the API host, for example "api.github.com".
	Host string `json:"host"`
	// Budgets are sorted by account and resource.
	Budgets []Budget `json:"budgets"`
	// BackoffUntil is the latest time any account on the host is held back
	// until; nil when none ever was. A time in the past means the backoff is
	// over.
	BackoffUntil *time.Time `json:"backoffUntil"`
	// BackoffReason says in plain words why, for the status bar.
	BackoffReason string `json:"backoffReason"`
}

// RateLimitError is returned instead of sending a request when the host
// asked Greenlight to back off for longer than the tracker's MaxWait, so a
// sync fails at once with a message rather than hanging.
type RateLimitError struct {
	Host   string
	Until  time.Time
	Reason string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("Greenlight is holding back requests to %s until %s: %s.",
		e.Host, e.Until.Local().Format("15:04:05"), e.Reason)
}

// TrackerOptions configure NewTracker; zero values take the defaults.
type TrackerOptions struct {
	// Clock is the clock for backoff times and waits; nil means the real
	// clock.
	Clock clockwork.Clock
	// MaxWait is the longest a request waits for a backoff to end; a longer
	// backoff fails the request with a *RateLimitError. Zero means 2 minutes.
	MaxWait time.Duration
	// DefaultBackoff is how long to back off after a rate-limit response
	// that says neither Retry-After nor when the budget resets. Zero means
	// one minute, which GitHub's documentation asks for.
	DefaultBackoff time.Duration
	// OnChange, when set, is called with a host's status, outside the
	// tracker's lock, when a hold starts or is extended and on the first
	// response after the host's latest hold has ended (so the budgets shown
	// are fresh again). It is not called for every response: the budgets
	// between those moments are available from Status.
	OnChange func(RateLimitStatus)
}

// Tracker reads the rate-limit headers of every response, per host and
// account, keeps the latest budgets in memory and holds requests back:
//
//   - after a 429, or a 403 that GitHub's secondary limits send, until the
//     Retry-After time, else until the budget resets, else for
//     DefaultBackoff;
//   - after any response with a Retry-After header (a 503, for example);
//   - while the remaining budget is low (at most a fiftieth of the limit, and
//     at least one request), until it resets.
//
// Holds are per host and account, because the forges' limits are per token.
// A low budget holds back only the requests that draw on it: when the forge
// names the budget's resource (GitHub's X-RateLimit-Resource), the hold
// applies to the account's requests for the same resource, which the
// tracker derives from the request path (see Resource). A budget without a
// resource (GitLab's) and every refusal (a 429, a secondary-limit 403, a
// Retry-After) hold the whole account. It understands GitHub's X-RateLimit-* headers (with
// X-RateLimit-Reset in Unix seconds) and GitLab's RateLimit-* headers
// (RateLimit-Reset in Unix seconds, or in seconds from now as the IETF draft
// has it). It is safe for concurrent use.
type Tracker struct {
	opts  TrackerOptions
	mu    sync.Mutex
	hosts map[string]*hostLimits
}

type hostLimits struct {
	budgets map[string]Budget // by account + "\x00" + resource
	holds   map[string]hold   // by holdKey
	last    hold              // the latest backoff of any account, for the status
	// endReported is true once OnChange was called after last ended.
	endReported bool
}

// holdKey keys a hold: the account alone for an account-wide hold, the
// account and the resource for a hold on one resource.
func holdKey(account, resource string) string {
	if resource == "" {
		return account
	}
	return account + "\x00" + resource
}

// The resources Resource derives from a request path. They match GitHub's
// X-RateLimit-Resource names.
const (
	ResourceCore    = "core"
	ResourceGraphQL = "graphql"
	ResourceSearch  = "search"
)

// Resource names the rate-limit budget a request to path draws on: graphql
// for a GraphQL endpoint (/graphql, /api/graphql), search for a search API
// path (/search/..., /api/v3/search/... on GitHub Enterprise Server) and
// core for everything else.
func Resource(path string) string {
	p := strings.ToLower(strings.TrimSuffix(path, "/"))
	switch {
	case strings.HasSuffix(p, "/graphql"):
		return ResourceGraphQL
	case strings.HasPrefix(p, "/search/") || strings.HasPrefix(p, "/api/v3/search/"):
		return ResourceSearch
	}
	return ResourceCore
}

type hold struct {
	until  time.Time
	reason string
}

// NewTracker creates a tracker.
func NewTracker(o TrackerOptions) *Tracker {
	if o.Clock == nil {
		o.Clock = clockwork.NewRealClock()
	}
	if o.MaxWait <= 0 {
		o.MaxWait = 2 * time.Minute
	}
	if o.DefaultBackoff <= 0 {
		o.DefaultBackoff = time.Minute
	}
	return &Tracker{opts: o, hosts: map[string]*hostLimits{}}
}

func (t *Tracker) host(name string) *hostLimits {
	h, ok := t.hosts[name]
	if !ok {
		h = &hostLimits{budgets: map[string]Budget{}, holds: map[string]hold{}}
		t.hosts[name] = h
	}
	return h
}

// Wait blocks while the account is held back on host, as a whole or for
// resource (see Resource). It returns a *RateLimitError at once when the
// backoff lasts longer than MaxWait, and ctx's error when ctx ends first.
func (t *Tracker) Wait(ctx context.Context, host, account, resource string) error {
	host = strings.ToLower(host)
	t.mu.Lock()
	hl := t.host(host)
	b := hl.holds[holdKey(account, "")]
	if r := hl.holds[holdKey(account, resource)]; resource != "" && r.until.After(b.until) {
		b = r
	}
	t.mu.Unlock()
	d := b.until.Sub(t.opts.Clock.Now())
	if d <= 0 {
		return nil
	}
	if d > t.opts.MaxWait {
		return &RateLimitError{Host: host, Until: b.until, Reason: b.reason}
	}
	select {
	case <-t.opts.Clock.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Observe records a response's rate-limit headers. resource is the
// request's resource (see Resource): a low budget the forge names a resource
// for holds only that resource. body is the start of the response body when
// the status is 403, where GitHub explains a secondary rate limit; it may be
// nil. It reports whether the response was a rate-limit refusal that is
// worth retrying once the backoff is over.
func (t *Tracker) Observe(host, account, resource string, status int, h http.Header, body []byte) (rateLimited bool) {
	host = strings.ToLower(host)
	now := t.opts.Clock.Now()
	budget, hasBudget := parseBudget(h, now)
	retryAfter, hasRetryAfter := parseRetryAfter(h.Get("Retry-After"), now)

	var until time.Time
	var reason string
	key := holdKey(account, "")
	switch {
	case status == http.StatusTooManyRequests ||
		(status == http.StatusForbidden && (hasRetryAfter || (hasBudget && budget.Remaining == 0) ||
			bytes.Contains(bytes.ToLower(body), []byte("rate limit")))):
		rateLimited = true
		reason = "the server reported a rate limit"
		switch {
		case hasRetryAfter:
			until = retryAfter
		case hasBudget && budget.Remaining == 0 && budget.ResetAt != nil:
			until = *budget.ResetAt
		default:
			until = now.Add(t.opts.DefaultBackoff)
		}
	case hasRetryAfter:
		until, reason = retryAfter, "the server asked to retry later"
	case hasBudget && budget.Limit > 0 && budget.ResetAt != nil &&
		budget.Remaining <= max(1, budget.Limit/50) && budget.ResetAt.After(now):
		until, reason = *budget.ResetAt, "the API budget is nearly used up"
		if budget.Resource != "" {
			key = holdKey(account, resource)
			reason = "the " + resource + " API budget is nearly used up"
		}
	}

	t.mu.Lock()
	hl := t.host(host)
	if hasBudget {
		budget.Account = account
		budget.UpdatedAt = now
		hl.budgets[account+"\x00"+budget.Resource] = budget
	}
	changed := false
	if until.After(now) && until.After(hl.holds[key].until) {
		hl.holds[key] = hold{until: until, reason: reason}
		if until.After(hl.last.until) {
			hl.last = hl.holds[key]
			hl.endReported = false
		}
		changed = true
	} else if !hl.last.until.IsZero() && !hl.last.until.After(now) && !hl.endReported {
		hl.endReported = true
		changed = true
	}
	var st RateLimitStatus
	if changed {
		st = hl.status(host)
	}
	t.mu.Unlock()

	if changed && t.opts.OnChange != nil {
		t.opts.OnChange(st)
	}
	return rateLimited
}

func (hl *hostLimits) status(host string) RateLimitStatus {
	st := RateLimitStatus{Host: host, Budgets: make([]Budget, 0, len(hl.budgets))}
	for _, b := range hl.budgets {
		st.Budgets = append(st.Budgets, b)
	}
	slices.SortFunc(st.Budgets, func(a, b Budget) int {
		return cmp.Or(cmp.Compare(a.Account, b.Account), cmp.Compare(a.Resource, b.Resource))
	})
	if !hl.last.until.IsZero() {
		until := hl.last.until
		st.BackoffUntil, st.BackoffReason = &until, hl.last.reason
	}
	return st
}

// Status returns every host's latest rate-limit status, by host.
func (t *Tracker) Status() []RateLimitStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]RateLimitStatus, 0, len(t.hosts))
	for name, hl := range t.hosts {
		out = append(out, hl.status(name))
	}
	slices.SortFunc(out, func(a, b RateLimitStatus) int { return cmp.Compare(a.Host, b.Host) })
	return out
}

// parseBudget reads GitHub's X-RateLimit-* or GitLab's RateLimit-* headers.
func parseBudget(h http.Header, now time.Time) (Budget, bool) {
	for _, prefix := range []string{"X-RateLimit-", "RateLimit-"} {
		remaining, err := strconv.Atoi(strings.TrimSpace(h.Get(prefix + "Remaining")))
		if err != nil {
			continue
		}
		b := Budget{Remaining: remaining}
		b.Limit, _ = strconv.Atoi(strings.TrimSpace(h.Get(prefix + "Limit")))
		b.Resource = h.Get(prefix + "Resource")
		if reset, err := strconv.ParseInt(strings.TrimSpace(h.Get(prefix+"Reset")), 10, 64); err == nil {
			// Unix seconds (GitHub, GitLab) or, for small values, seconds
			// from now (the IETF RateLimit header draft).
			at := time.Unix(reset, 0)
			if reset < 1_000_000_000 {
				at = now.Add(time.Duration(reset) * time.Second)
			}
			b.ResetAt = &at
		} else if at, err := http.ParseTime(h.Get(prefix + "ResetTime")); err == nil {
			b.ResetAt = &at
		}
		return b, true
	}
	return Budget{}, false
}

// parseRetryAfter reads a Retry-After value: seconds or an HTTP date.
func parseRetryAfter(v string, now time.Time) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, false
	}
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return now.Add(time.Duration(secs) * time.Second), true
	}
	if at, err := http.ParseTime(v); err == nil {
		return at, true
	}
	return time.Time{}, false
}

// rateLimitedHeader marks a response the tracker judged a rate-limit
// refusal, for the retry layer.
const rateLimitedHeader = "X-Greenlight-Rate-Limited"

// maxPeek is how much of a 403 body the tracker reads to recognise a
// secondary rate limit.
const maxPeek = 64 << 10

// rateLimitTransport waits for the account's backoff on the host before
// sending and feeds every response's headers to the tracker.
type rateLimitTransport struct {
	next    http.RoundTripper
	tracker *Tracker
}

func (t *rateLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Hostname()
	account := req.Header.Get(AccountHeader)
	resource := Resource(req.URL.Path)
	if err := t.tracker.Wait(req.Context(), host, account, resource); err != nil {
		return nil, err
	}
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	var peek []byte
	if resp.StatusCode == http.StatusForbidden && resp.Body != nil {
		peek, err = io.ReadAll(io.LimitReader(resp.Body, maxPeek))
		if err != nil {
			resp.Body.Close()
			return nil, err
		}
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(peek), resp.Body), resp.Body}
	}
	if t.tracker.Observe(host, account, resource, resp.StatusCode, resp.Header, peek) {
		resp.Header.Set(rateLimitedHeader, "1")
	}
	return resp, nil
}
