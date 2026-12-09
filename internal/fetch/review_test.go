package fetch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"golang.org/x/time/rate"
)

func TestResourceFromPath(t *testing.T) {
	for path, want := range map[string]string{
		"/graphql":                ResourceGraphQL,
		"/api/graphql":            ResourceGraphQL,
		"/search/issues":          ResourceSearch,
		"/api/v3/search/issues":   ResourceSearch,
		"/repos/o/r/pulls":        ResourceCore,
		"/api/v4/projects/1/jobs": ResourceCore,
		"/repos/o/search/pulls":   ResourceCore,
	} {
		if got := Resource(path); got != want {
			t.Errorf("Resource(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestLowBudgetHoldsOnlyItsResource(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	clock := clockwork.NewFakeClockAt(now)
	reset := now.Add(30 * time.Second)
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		res, limit, remaining := Resource(r.URL.Path), 5000, 4000
		if res == ResourceSearch {
			limit, remaining = 30, 0
		}
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		w.Header().Set("X-RateLimit-Resource", res)
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	host := mustHost(t, srv.URL)
	var events atomic.Int32
	tracker := NewTracker(TrackerOptions{Clock: clock, OnChange: func(RateLimitStatus) { events.Add(1) }})
	c := NewClient(Options{Clock: clock, Rate: rate.Inf, Retry: fastRetry, Tracker: tracker})
	sent := func() int { mu.Lock(); defer mu.Unlock(); return len(paths) }

	// The search budget runs out: a hold on search, one event.
	get(t, c.HTTP, srv.URL+"/search/issues", &alice)
	if events.Load() != 1 {
		t.Fatalf("%d events after the search budget ran out, want 1", events.Load())
	}

	// Core and GraphQL requests of the same account still go out at once,
	// and their budgets send no events.
	get(t, c.HTTP, srv.URL+"/repos/o/r/pulls", &alice)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/graphql", strings.NewReader(`{}`))
	SetAccount(req, alice)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if sent() != 3 || events.Load() != 1 {
		t.Fatalf("after core and GraphQL requests: %d sent, %d events; want 3 and 1", sent(), events.Load())
	}

	// Another search request waits for the reset.
	done := make(chan struct{})
	go func() {
		get(t, c.HTTP, srv.URL+"/search/issues", &alice)
		close(done)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := clock.BlockUntilContext(ctx, 1); err != nil {
		t.Fatalf("the search request did not wait: %v", err)
	}
	if sent() != 3 {
		t.Fatal("the search request was sent before the reset")
	}
	clock.Advance(30 * time.Second)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("the search request did not go out after the reset")
	}

	// A refusal holds the whole account, whatever resource it came from.
	h := http.Header{}
	h.Set("Retry-After", "600")
	tracker.Observe(host, alice.Key(), ResourceSearch, http.StatusTooManyRequests, h, nil)
	var rle *RateLimitError
	if err := tracker.Wait(context.Background(), host, alice.Key(), ResourceCore); !errors.As(err, &rle) {
		t.Fatalf("Wait(core) after a 429 on search = %v, want a RateLimitError", err)
	}
	if err := tracker.Wait(context.Background(), host, bob.Key(), ResourceCore); err != nil {
		t.Fatalf("Wait(bob) after alice's 429 = %v", err)
	}
}

func TestEventsOnlyWhenAHoldStartsOrEnds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	clock := clockwork.NewFakeClockAt(now)
	var events atomic.Int32
	tracker := NewTracker(TrackerOptions{Clock: clock, OnChange: func(RateLimitStatus) { events.Add(1) }})
	budget := func(remaining int) http.Header {
		h := http.Header{}
		h.Set("RateLimit-Limit", "100")
		h.Set("RateLimit-Remaining", strconv.Itoa(remaining))
		h.Set("RateLimit-Reset", strconv.FormatInt(clock.Now().Add(time.Minute).Unix(), 10))
		return h
	}
	tracker.Observe("h", "a", ResourceCore, 200, budget(50), nil)
	tracker.Observe("h", "a", ResourceCore, 200, budget(40), nil)
	if events.Load() != 0 {
		t.Fatalf("%d events for plain budgets, want 0", events.Load())
	}
	low := budget(1)
	tracker.Observe("h", "a", ResourceCore, 200, low, nil)
	tracker.Observe("h", "a", ResourceCore, 200, low, nil) // the same hold, not extended
	if events.Load() != 1 {
		t.Fatalf("%d events after a hold started, want 1", events.Load())
	}
	clock.Advance(2 * time.Minute)
	tracker.Observe("h", "a", ResourceCore, 200, budget(100), nil)
	tracker.Observe("h", "a", ResourceCore, 200, budget(99), nil)
	if events.Load() != 2 {
		t.Fatalf("%d events after the hold ended, want 2", events.Load())
	}
	if st := tracker.Status(); st[0].Budgets[0].Remaining != 99 {
		t.Fatalf("Status() does not have the latest budget: %+v", st)
	}
}

func TestCredentialsDoNotFollowARedirectToAnotherHost(t *testing.T) {
	var mu sync.Mutex
	got := map[string]http.Header{}
	record := func(r *http.Request) {
		mu.Lock()
		got[r.URL.Path] = r.Header.Clone()
		mu.Unlock()
	}
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(r)
		io.WriteString(w, "file")
	}))
	defer storage.Close()
	// The same server under another host name, as object storage would be.
	elsewhere := strings.Replace(storage.URL, "127.0.0.1", "localhost", 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, elsewhere+"/blob", http.StatusFound)
		case "/here":
			http.Redirect(w, r, "/same", http.StatusFound)
		default:
			record(r)
			io.WriteString(w, "same")
		}
	}))
	defer api.Close()
	c := NewClient(Options{Rate: rate.Inf, Retry: fastRetry}).HTTP

	send := func(path string) {
		req, _ := http.NewRequest(http.MethodGet, api.URL+path, nil)
		req.Header.Set("PRIVATE-TOKEN", "glpat-secret")
		req.Header.Set("JOB-TOKEN", "job-secret")
		req.Header.Set("Authorization", "Bearer secret")
		req.Header.Set("Proxy-Authorization", "Basic secret")
		req.Header.Set("Accept", "application/json")
		SetAccount(req, alice)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	send("/away")
	h := got["/blob"]
	if h == nil {
		t.Fatal("the redirect was not followed")
	}
	for _, name := range []string{"Private-Token", "Job-Token", "Authorization", "Proxy-Authorization"} {
		if v := h.Get(name); v != "" {
			t.Errorf("the other host received %s: %q", name, v)
		}
	}
	if h.Get("Accept") != "application/json" {
		t.Errorf("a harmless header was dropped too: %v", h)
	}

	send("/here")
	if h := got["/same"]; h.Get("Private-Token") != "glpat-secret" || h.Get("Authorization") != "Bearer secret" {
		t.Fatalf("a redirect on the same host lost the credentials: %v", h)
	}
}

func TestSlotsAreFreeWhileResponseBodiesStayOpen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Write(body)
	}))
	defer srv.Close()
	c := NewClient(Options{Rate: rate.Inf, Retry: fastRetry}).HTTP
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// A GraphQL pagination loop that defers every Close: three pages on a
	// host with two slots.
	var bodies []io.ReadCloser
	defer func() {
		for _, b := range bodies {
			b.Close()
		}
	}()
	for page := range 3 {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/graphql", strings.NewReader("page "+strconv.Itoa(page)))
		SetAccount(req, alice)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("page %d: %v (the slots stayed taken)", page, err)
		}
		bodies = append(bodies, resp.Body)
	}
	for page, b := range bodies {
		data, _ := io.ReadAll(b)
		if string(data) != "page "+strconv.Itoa(page) {
			t.Fatalf("page %d body = %q", page, data)
		}
	}
}

func TestSchedulerStreamsBodiesAboveTheLimit(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 100)
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(big)), Request: r}, nil
	})
	s := NewScheduler(base, SchedulerOptions{PerHost: 1, Rate: rate.Inf, MaxBuffered: 10})
	req, _ := http.NewRequest(http.MethodGet, "http://h/big", nil)
	resp, err := s.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	// The slot is still taken while the large body is open.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req2, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://h/second", nil)
	if _, err := s.RoundTrip(req2); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a second request got the slot of an open large body: %v", err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(data, big) {
		t.Fatalf("the streamed body lost data: %d bytes", len(data))
	}
	req3, _ := http.NewRequest(http.MethodGet, "http://h/third", nil)
	resp, err = s.RoundTrip(req3)
	if err != nil {
		t.Fatalf("the slot was not freed after the large body was read: %v", err)
	}
	resp.Body.Close()
}

// TestFreshResponsesAnswerFromTheCacheUntilRevalidate pins the contract a
// manual refresh relies on: GitHub's max-age=60 makes a repeat request
// within a minute answer from the cache without reaching GitHub, and only
// Revalidate asks the forge (with the stored ETag, so it costs a 304).
func TestFreshResponsesAnswerFromTheCacheUntilRevalidate(t *testing.T) {
	var mu sync.Mutex
	var seen []string // the If-None-Match of each request that reached the server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("If-None-Match"))
		mu.Unlock()
		// Like GitHub.
		w.Header().Set("Cache-Control", "private, max-age=60, s-maxage=60")
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Set-Cookie", "session=secret-cookie")
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		io.WriteString(w, `{"n":1}`)
	}))
	defer srv.Close()
	st := openStore(t)
	clock := clockwork.NewFakeClockAt(time.Unix(1_800_000_000, 0))
	c := NewClient(Options{Cache: st, Clock: clock, Rate: rate.Inf, Retry: fastRetry}).HTTP
	reached := func() int { mu.Lock(); defer mu.Unlock(); return len(seen) }
	url := srv.URL + "/repos/o/r/pulls"
	key := url + CacheKeySuffix(alice)

	resp, body := get(t, c, url, &alice)
	if FromCache(resp) || body != `{"n":1}` || reached() != 1 {
		t.Fatalf("first: from cache %v, %q, %d requests", FromCache(resp), body, reached())
	}

	// Within max-age: answered from the cache, the forge is not asked.
	resp, body = get(t, c, url, &alice)
	if !FromCache(resp) || Revalidated(resp) || body != `{"n":1}` || reached() != 1 {
		t.Fatalf("fresh hit: from cache %v, revalidated %v, %q, %d requests", FromCache(resp), Revalidated(resp), body, reached())
	}

	// A manual refresh revalidates: the forge is asked with the ETag and
	// answers 304. The entry's fetched_at moves to now, so the 30-day prune
	// keeps entries that are only ever revalidated.
	clock.Advance(time.Hour)
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	SetAccount(req, alice)
	Revalidate(req)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !FromCache(resp) || !Revalidated(resp) || string(data) != `{"n":1}` || reached() != 2 || seen[1] != `"v1"` {
		t.Fatalf("revalidate: from cache %v, revalidated %v, %q, %d requests, If-None-Match %v",
			FromCache(resp), Revalidated(resp), data, reached(), seen)
	}
	e, ok, err := st.HTTPCacheEntry(context.Background(), key)
	if err != nil || !ok || !e.FetchedAt.Equal(clock.Now()) {
		t.Fatalf("after the 304 the entry's fetched_at = %v (ok %v, %v), want %v", e.FetchedAt, ok, err, clock.Now())
	}

	// The next plain request is a fresh hit again, and does not claim a
	// revalidation that did not happen.
	resp, _ = get(t, c, url, &alice)
	if !FromCache(resp) || Revalidated(resp) || reached() != 2 {
		t.Fatalf("after the refresh: from cache %v, revalidated %v, %d requests", FromCache(resp), Revalidated(resp), reached())
	}

	e, _, _ = st.HTTPCacheEntry(context.Background(), key)
	for _, leak := range []string{"secret-cookie", "X-From-Cache", "X-Revalidated", "X-Cache-Freshness"} {
		if bytes.Contains(e.Response, []byte(leak)) {
			t.Errorf("the stored response contains %q:\n%s", leak, e.Response)
		}
	}
}

func mustHost(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Hostname()
}
