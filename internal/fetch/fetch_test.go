package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"golang.org/x/time/rate"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store"
)

var (
	alice = domain.Account{Provider: "github", Host: "github.com", Login: "alice"}
	bob   = domain.Account{Provider: "github", Host: "github.com", Login: "bob"}
)

// fastRetry keeps the tests quick.
var fastRetry = RetryPolicy{InitialInterval: time.Millisecond, MaxInterval: 5 * time.Millisecond, MaxElapsed: 10 * time.Second, MaxTries: 3}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func get(t *testing.T, c *http.Client, url string, acc *domain.Account) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if acc != nil {
		SetAccount(req, *acc)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

// etagServer answers with an ETag per account and 304 when the request
// carries it. It records each request's If-None-Match and account header.
type etagServer struct {
	mu          sync.Mutex
	ifNoneMatch []string
	accountSeen []string
	full        int
}

func (s *etagServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	etag := `"v1-` + auth + `"`
	s.mu.Lock()
	s.ifNoneMatch = append(s.ifNoneMatch, r.Header.Get("If-None-Match"))
	s.accountSeen = append(s.accountSeen, r.Header.Get(AccountHeader))
	s.mu.Unlock()
	w.Header().Set("ETag", etag)
	// Like GitLab: always revalidate.
	w.Header().Set("Cache-Control", "max-age=0, private, must-revalidate")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	s.mu.Lock()
	s.full++
	s.mu.Unlock()
	fmt.Fprintf(w, `{"for":%q}`, auth)
}

func TestSecondRequestSendsTheStoredETagAnd304YieldsTheCachedBody(t *testing.T) {
	es := &etagServer{}
	srv := httptest.NewServer(es)
	defer srv.Close()
	st := openStore(t)
	c := NewClient(Options{Cache: st, Retry: fastRetry}).HTTP

	resp, body := get(t, c, srv.URL+"/repos/o/r/pulls", &alice)
	if resp.StatusCode != 200 || FromCache(resp) || body != `{"for":""}` {
		t.Fatalf("first response = %d, from cache %v, %q", resp.StatusCode, FromCache(resp), body)
	}
	resp, body = get(t, c, srv.URL+"/repos/o/r/pulls", &alice)
	if es.ifNoneMatch[1] != `"v1-"` {
		t.Fatalf("second request sent If-None-Match %q, want the stored ETag", es.ifNoneMatch[1])
	}
	if resp.StatusCode != 200 || !FromCache(resp) || !Revalidated(resp) || body != `{"for":""}` {
		t.Fatalf("second response = %d, from cache %v, revalidated %v, %q", resp.StatusCode, FromCache(resp), Revalidated(resp), body)
	}
	if es.full != 1 {
		t.Fatalf("the server sent %d full responses, want 1", es.full)
	}
	for i, a := range es.accountSeen {
		if a != "" {
			t.Fatalf("request %d reached the server with %s %q", i, AccountHeader, a)
		}
	}

	// The entry survives a restart: a new client on the same store still
	// sends the ETag.
	c2 := NewClient(Options{Cache: st, Retry: fastRetry}).HTTP
	resp, _ = get(t, c2, srv.URL+"/repos/o/r/pulls", &alice)
	if !FromCache(resp) || es.ifNoneMatch[2] != `"v1-"` {
		t.Fatalf("after a restart: from cache %v, If-None-Match %q", FromCache(resp), es.ifNoneMatch[2])
	}
}

func TestTokensNeverReachTheCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Like GitHub.
		w.Header().Set("Vary", "Accept, Authorization, Cookie, X-GitHub-OTP")
		w.Header().Set("ETag", `"e"`)
		w.Header().Set("Cache-Control", "private, max-age=0")
		if r.Header.Get("If-None-Match") == `"e"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	st := openStore(t)
	c := NewClient(Options{Cache: st, Retry: fastRetry}).HTTP
	for range 2 {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/x", nil)
		req.Header.Set("Authorization", "Bearer secret-token-123")
		SetAccount(req, alice)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	key := srv.URL + "/x" + CacheKeySuffix(alice)
	e, ok, err := st.HTTPCacheEntry(context.Background(), key)
	if err != nil || !ok {
		t.Fatalf("no cache entry under %q: %v", key, err)
	}
	if strings.Contains(string(e.Response), "secret-token-123") {
		t.Fatalf("the stored response contains the token:\n%s", e.Response)
	}
	if e.ETag != `"e"` || e.Status != 200 {
		t.Fatalf("entry = etag %q, status %d", e.ETag, e.Status)
	}
}

func TestCacheKeySeparatesAccounts(t *testing.T) {
	es := &etagServer{}
	srv := httptest.NewServer(es)
	defer srv.Close()
	c := NewClient(Options{Cache: openStore(t), Retry: fastRetry}).HTTP

	get(t, c, srv.URL+"/x", &alice)
	resp, _ := get(t, c, srv.URL+"/x", &bob)
	if es.ifNoneMatch[1] != "" || FromCache(resp) {
		t.Fatalf("bob's first request sent If-None-Match %q (from cache %v); alice's entry leaked", es.ifNoneMatch[1], FromCache(resp))
	}
	resp, _ = get(t, c, srv.URL+"/x", &alice)
	if !FromCache(resp) {
		t.Fatal("alice's entry was lost after bob's request")
	}

	// Requests without an account are sent but never cached.
	get(t, c, srv.URL+"/y", nil)
	get(t, c, srv.URL+"/y", nil)
	if got := es.ifNoneMatch[len(es.ifNoneMatch)-1]; got != "" {
		t.Fatalf("a request without an account sent If-None-Match %q", got)
	}
}

func TestPerHostConcurrencyNeverExceedsTwo(t *testing.T) {
	var inFlight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		inFlight.Add(-1)
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	c := NewClient(Options{Rate: rate.Inf, Retry: fastRetry}).HTTP

	var wg sync.WaitGroup
	for i := range 10 {
		acc := alice
		if i%2 == 1 {
			acc = bob
		}
		wg.Go(func() {
			resp, _ := get(t, c, srv.URL+"/n/"+strconv.Itoa(i), &acc)
			if resp.StatusCode != 200 {
				t.Errorf("status %d", resp.StatusCode)
			}
		})
	}
	wg.Wait()
	if p := peak.Load(); p > 2 || p < 1 {
		t.Fatalf("peak concurrency = %d, want at most 2", p)
	}
}

func TestSchedulerServesWaitersInArrivalOrder(t *testing.T) {
	release := make(chan struct{})
	var order []string
	var mu sync.Mutex
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		order = append(order, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/hold" {
			<-release
		}
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}, Request: r}, nil
	})
	s := NewScheduler(base, SchedulerOptions{PerHost: 1, Rate: rate.Inf})
	send := func(path string) {
		req, _ := http.NewRequest(http.MethodGet, "http://h"+path, nil)
		resp, err := s.RoundTrip(req)
		if err == nil {
			resp.Body.Close()
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() { send("/hold") })
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 1 })
	for _, p := range []string{"/a", "/b", "/c"} {
		wg.Go(func() { send(p) })
		time.Sleep(10 * time.Millisecond) // queue them in this order
	}
	close(release)
	wg.Wait()
	if fmt.Sprint(order) != "[/hold /a /b /c]" {
		t.Fatalf("order = %v", order)
	}
}

func TestRetryAfterDelaysTheRetry(t *testing.T) {
	clock := clockwork.NewFakeClockAt(time.Unix(1_800_000_000, 0))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	c := NewClient(Options{Clock: clock, Rate: rate.Inf, Retry: fastRetry})

	done := make(chan *http.Response, 1)
	go func() {
		resp, _ := get(t, c.HTTP, srv.URL+"/x", &alice)
		done <- resp
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := clock.BlockUntilContext(ctx, 1); err != nil {
		t.Fatalf("the retry never waited on the clock: %v", err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("the server got %d requests before Retry-After passed, want 1", n)
	}
	clock.Advance(30 * time.Second)
	select {
	case resp := <-done:
		if resp.StatusCode != 200 || calls.Load() != 2 {
			t.Fatalf("after Retry-After: status %d, %d requests", resp.StatusCode, calls.Load())
		}
	case <-ctx.Done():
		t.Fatal("the request did not finish after Retry-After passed")
	}
	st := c.Tracker.Status()
	if len(st) != 1 || st[0].BackoffUntil == nil || !st[0].BackoffUntil.Equal(time.Unix(1_800_000_030, 0)) {
		t.Fatalf("status = %+v", st)
	}
}

func TestLowRemainingBudgetDelaysRequests(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	clock := clockwork.NewFakeClockAt(now)
	var calls atomic.Int32
	reset := now.Add(20 * time.Second).Unix()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-RateLimit-Limit", "100")
		w.Header().Set("X-RateLimit-Remaining", "1")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset, 10))
		w.Header().Set("X-RateLimit-Resource", "core")
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	var events atomic.Int32
	tracker := NewTracker(TrackerOptions{Clock: clock, OnChange: func(RateLimitStatus) { events.Add(1) }})
	c := NewClient(Options{Clock: clock, Rate: rate.Inf, Retry: fastRetry, Tracker: tracker})

	get(t, c.HTTP, srv.URL+"/one", &alice)
	st := tracker.Status()
	if len(st) != 1 || len(st[0].Budgets) != 1 || st[0].Budgets[0].Remaining != 1 || st[0].Budgets[0].Resource != "core" ||
		st[0].Budgets[0].Account != alice.Key() || st[0].BackoffUntil == nil || events.Load() != 1 {
		t.Fatalf("status after a low budget = %+v, %d events", st, events.Load())
	}

	// Another account on the same host is not held back.
	get(t, c.HTTP, srv.URL+"/bob", &bob)
	if calls.Load() != 2 {
		t.Fatalf("bob's request was held back by alice's budget")
	}

	done := make(chan struct{})
	go func() {
		get(t, c.HTTP, srv.URL+"/two", &alice)
		close(done)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := clock.BlockUntilContext(ctx, 1); err != nil {
		t.Fatalf("the request did not wait for the reset: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatal("the request was sent before the budget reset")
	}
	clock.Advance(20 * time.Second)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("the request did not go out after the reset")
	}
}

func TestLongBackoffFailsAtOnce(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	clock := clockwork.NewFakeClockAt(now)
	tracker := NewTracker(TrackerOptions{Clock: clock})
	h := http.Header{}
	// GitLab's headers: Unix seconds in RateLimit-Reset.
	h.Set("RateLimit-Limit", "2000")
	h.Set("RateLimit-Remaining", "0")
	h.Set("RateLimit-Reset", strconv.FormatInt(now.Add(time.Hour).Unix(), 10))
	if !tracker.Observe("gitlab.example.com", "k", ResourceCore, http.StatusTooManyRequests, h, nil) {
		t.Fatal("a 429 was not judged a rate-limit refusal")
	}
	err := tracker.Wait(context.Background(), "GitLab.example.com", "k", ResourceGraphQL)
	var rle *RateLimitError
	if !errors.As(err, &rle) || !rle.Until.Equal(now.Add(time.Hour)) {
		t.Fatalf("Wait() = %v, want a RateLimitError until the reset", err)
	}
	st := tracker.Status()
	if st[0].Budgets[0].Limit != 2000 || st[0].Budgets[0].Resource != "" {
		t.Fatalf("GitLab budget = %+v", st[0].Budgets[0])
	}
}

func TestSecondaryRateLimit403(t *testing.T) {
	tracker := NewTracker(TrackerOptions{Clock: clockwork.NewFakeClock()})
	h := http.Header{}
	h.Set("X-RateLimit-Remaining", "4000")
	if !tracker.Observe("api.github.com", "k", ResourceCore, http.StatusForbidden, h, []byte(`{"message":"You have exceeded a secondary rate limit"}`)) {
		t.Fatal("a secondary-limit 403 was not recognised")
	}
	if tracker.Observe("api.github.com", "k2", ResourceCore, http.StatusForbidden, h, []byte(`{"message":"Resource not accessible"}`)) {
		t.Fatal("a permission 403 was taken for a rate limit")
	}
}

func TestTransientErrorsRetryWithBackoffAndGiveUp(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.Path == "/flaky" && n >= 3 {
			io.WriteString(w, "ok")
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "down")
	}))
	defer srv.Close()
	c := NewClient(Options{Rate: rate.Inf, Retry: fastRetry}).HTTP

	resp, body := get(t, c, srv.URL+"/flaky", &alice)
	if resp.StatusCode != 200 || body != "ok" || calls.Load() != 3 {
		t.Fatalf("flaky: status %d, %q after %d calls", resp.StatusCode, body, calls.Load())
	}

	calls.Store(0)
	resp, body = get(t, c, srv.URL+"/down", &alice)
	if resp.StatusCode != http.StatusServiceUnavailable || body != "down" || calls.Load() != int32(fastRetry.MaxTries) {
		t.Fatalf("down: status %d, %q after %d calls, want 503 after %d", resp.StatusCode, body, calls.Load(), fastRetry.MaxTries)
	}

	// Network errors are retried too, then returned.
	var tries atomic.Int32
	broken := roundTripFunc(func(*http.Request) (*http.Response, error) {
		tries.Add(1)
		return nil, errors.New("connection reset")
	})
	c = NewClient(Options{Base: broken, Rate: rate.Inf, Retry: fastRetry}).HTTP
	req, _ := http.NewRequest(http.MethodGet, "http://example.invalid/x", nil)
	if _, err := c.Do(req); err == nil || tries.Load() != int32(fastRetry.MaxTries) {
		t.Fatalf("network error: %v after %d tries", err, tries.Load())
	}

	// A POST is not retried unless marked idempotent.
	tries.Store(0)
	req, _ = http.NewRequest(http.MethodPost, "http://example.invalid/graphql", nil)
	c.Do(req) //nolint:errcheck
	if tries.Load() != 1 {
		t.Fatalf("a POST was tried %d times", tries.Load())
	}
	tries.Store(0)
	req, _ = http.NewRequestWithContext(WithIdempotent(context.Background()), http.MethodPost, "http://example.invalid/graphql", nil)
	c.Do(req) //nolint:errcheck
	if tries.Load() != int32(fastRetry.MaxTries) {
		t.Fatalf("an idempotent POST was tried %d times", tries.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(time.Millisecond)
	}
}
