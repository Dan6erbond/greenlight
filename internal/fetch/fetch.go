// Package fetch is the HTTP layer every forge API client goes through. It
// builds one shared *http.Client whose transport, from the caller inwards:
//
//  1. answers from the SQLite HTTP cache (github.com/sandrolain/httpcache, an
//     RFC 9111 private cache, over the store's http_cache table): a stored
//     response is sent along as If-None-Match / If-Modified-Since, and a 304
//     Not Modified comes back to the caller as the stored 200 response,
//     marked with FromCache;
//  2. buffers the body of a cacheable response, so it is stored once and
//     whole, marks responses that must not be stored, and removes
//     credential headers (Authorization and the like) from Vary, so the
//     cache never writes a token into the database;
//  3. retries transient failures (network errors, 502, 503, 504 and rate
//     limit responses) with exponential backoff (github.com/cenkalti/backoff/v5);
//  4. tracks the rate-limit headers per host, account and resource, and
//     holds requests back while the budget is low or the forge asked to back
//     off (Tracker);
//  5. schedules the requests per host: at most two in flight, served in
//     arrival order, plus a token-bucket rate limit (golang.org/x/time/rate);
//     each response body is read into memory before the slot is freed;
//  6. removes Greenlight's own account header and sends the request.
//
// The client follows redirects, but drops every credential header
// (Authorization, PRIVATE-TOKEN, JOB-TOKEN and the like) when a redirect
// leaves the original host.
//
// # Fresh responses and manual refreshes
//
// A stored response the forge marked fresh (GitHub sends max-age=60) answers
// a repeat request on its own, without reaching the forge. A refresh the
// user asked for must therefore mark its requests with Revalidate, which
// still sends the stored ETag, so an unchanged resource costs only a 304.
//
// # The account of a request
//
// The forges' ETags vary with the token, and rate limits are per account, so
// a client marks every request with the account it is sent for (SetAccount).
// The header is part of the cache key and of the rate-limit bookkeeping and
// never leaves the machine. Requests without it are sent but not cached.
package fetch

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sandrolain/httpcache"
	"golang.org/x/time/rate"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// AccountHeader carries the key of the account a request is sent for
// (domain.Account.Key) through the transport. It is removed before the
// request leaves the machine.
const AccountHeader = "X-Greenlight-Account"

// SetAccount marks req as sent for acc. Every forge API client calls it on
// every request.
func SetAccount(req *http.Request, acc domain.Account) {
	req.Header.Set(AccountHeader, acc.Key())
}

// CacheKeySuffix is how the HTTP cache keys of acc's requests end, for
// Store.ClearAccountCache when the account is removed.
func CacheKeySuffix(acc domain.Account) string {
	return "|" + AccountHeader + ":" + acc.Key()
}

// Revalidate asks the cache to check a stored response with the forge even
// if the response's own max-age says it is still fresh (for example on a
// manual refresh). The request still sends the stored ETag, so an unchanged
// resource still costs only a 304.
func Revalidate(req *http.Request) {
	req.Header.Set("Cache-Control", "max-age=0")
}

// FromCache reports whether resp came from the HTTP cache: either served
// as stored while still fresh, or confirmed by the forge with a 304 Not
// Modified (then Revalidated is true as well).
func FromCache(resp *http.Response) bool {
	return resp != nil && resp.Header.Get(httpcache.XFromCache) == "1"
}

// Revalidated reports whether resp is a stored response the forge confirmed
// with a 304 Not Modified.
func Revalidated(resp *http.Response) bool {
	return resp != nil && resp.Header.Get(httpcache.XRevalidated) == "1"
}

type idempotentKey struct{}

// WithIdempotent marks requests made with ctx as safe to send twice, so the
// transport retries them on transient failures even when their method is not
// (for example a GraphQL query sent as POST). GET, HEAD and OPTIONS requests
// are always retried. A request is only retried when its body can be sent
// again (http.NewRequest sets GetBody for the usual body types).
func WithIdempotent(ctx context.Context) context.Context {
	return context.WithValue(ctx, idempotentKey{}, true)
}

func idempotent(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	on, _ := req.Context().Value(idempotentKey{}).(bool)
	return on
}

// Options configure NewClient. The zero value is usable except for Cache.
type Options struct {
	// Cache stores the HTTP responses. Nil turns the HTTP cache off.
	Cache CacheStore
	// Clock is the clock for rate-limit waits and cache times; nil means the
	// real clock.
	Clock clockwork.Clock
	// Base sends the requests; nil means a clone of http.DefaultTransport.
	Base http.RoundTripper
	// PerHost is how many requests to one host may be in flight at once;
	// zero means 2.
	PerHost int
	// Rate and Burst are the token-bucket limit per host; zero means
	// DefaultRate and DefaultBurst.
	Rate  rate.Limit
	Burst int
	// Retry configures the retries of transient failures; the zero value
	// means DefaultRetry.
	Retry RetryPolicy
	// Tracker receives the rate-limit headers; nil creates one with
	// TrackerOptions{Clock: Clock}.
	Tracker *Tracker
	// Logger gets the cache's storage errors; nil means slog.Default.
	Logger *slog.Logger
	// Timeout is the http.Client's overall timeout per request, retries
	// and waits included; zero means 5 minutes.
	Timeout time.Duration
}

// The default per-host request rate: four requests a second, two at once.
const (
	DefaultRate  = rate.Limit(4)
	DefaultBurst = 2
)

// Client is the shared HTTP client with the parts callers may need.
type Client struct {
	// HTTP is the client every forge API client sends its requests with.
	HTTP *http.Client
	// Tracker holds the latest rate-limit budgets per host.
	Tracker *Tracker
}

// NewClient builds the shared HTTP client described in the package comment.
func NewClient(o Options) *Client {
	if o.Clock == nil {
		o.Clock = clockwork.NewRealClock()
	}
	if o.Base == nil {
		o.Base = http.DefaultTransport.(*http.Transport).Clone()
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Tracker == nil {
		o.Tracker = NewTracker(TrackerOptions{Clock: o.Clock})
	}
	if o.Timeout == 0 {
		o.Timeout = 5 * time.Minute
	}

	var rt http.RoundTripper = stripAccount{next: o.Base}
	rt = NewScheduler(rt, SchedulerOptions{PerHost: o.PerHost, Rate: o.Rate, Burst: o.Burst, Clock: o.Clock})
	rt = &rateLimitTransport{next: rt, tracker: o.Tracker}
	rt = &retryTransport{next: rt, policy: o.Retry}
	if o.Cache != nil {
		rt = &bufferTransport{next: rt, limit: maxStoredResponse}
		rt = &httpcache.Transport{
			Transport:            rt,
			Cache:                &sqliteCache{store: o.Cache, clock: o.Clock, logger: o.Logger},
			MarkCachedResponses:  true,
			CacheKeyHeaders:      []string{AccountHeader},
			DisableWarningHeader: true,
		}
	}
	return &Client{
		HTTP:    &http.Client{Transport: rt, Timeout: o.Timeout, CheckRedirect: dropCredentialsOnRedirect},
		Tracker: o.Tracker,
	}
}

// dropCredentialsOnRedirect is the shared client's CheckRedirect. Go's
// client already drops Authorization, Www-Authenticate and Cookie when a
// redirect leaves the original host, but it copies every other header, so
// GitLab's PRIVATE-TOKEN would reach the object storage a file download
// redirects to. This drops every credential header (credentialHeaders)
// whenever the redirect target's host differs from the original request's,
// and otherwise keeps Go's default limit of 10 redirects.
func dropCredentialsOnRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		for name := range credentialHeaders {
			req.Header.Del(name)
		}
	}
	return nil
}

// stripAccount removes AccountHeader before the request is sent.
type stripAccount struct{ next http.RoundTripper }

func (s stripAccount) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get(AccountHeader) == "" {
		return s.next.RoundTrip(req)
	}
	out := req.Clone(req.Context())
	out.Header.Del(AccountHeader)
	return s.next.RoundTrip(out)
}
