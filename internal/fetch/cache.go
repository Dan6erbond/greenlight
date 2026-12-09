package fetch

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/Dan6erbond/greenlight/internal/store"
)

// CacheStore is where the HTTP cache keeps its responses: the store's
// http_cache table (*store.Store implements it).
type CacheStore interface {
	HTTPCacheEntry(ctx context.Context, key string) (store.HTTPCacheEntry, bool, error)
	SaveHTTPCacheEntry(ctx context.Context, e store.HTTPCacheEntry) error
}

// maxStoredResponse is the largest response the cache stores, headers
// included; larger ones are passed through but not stored.
const maxStoredResponse = store.MaxHTTPCacheResponseBytes

// storeTimeout bounds one cache read or write. The caching library's Cache
// interface has no context, so the adapter brings its own.
const storeTimeout = 5 * time.Second

// sqliteCache adapts CacheStore to the caching library's Cache interface.
type sqliteCache struct {
	store  CacheStore
	clock  clockwork.Clock
	logger *slog.Logger
}

func (c *sqliteCache) Get(key string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	e, ok, err := c.store.HTTPCacheEntry(ctx, key)
	if err != nil {
		c.logger.Warn("reading the HTTP cache", "error", err)
		return nil, false
	}
	if !ok || len(e.Response) == 0 {
		return nil, false
	}
	return e.Response, true
}

func (c *sqliteCache) Set(key string, response []byte) {
	e := store.HTTPCacheEntry{Key: key, Response: response, FetchedAt: c.clock.Now()}
	if resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(response)), nil); err == nil {
		resp.Body.Close()
		e.Status = resp.StatusCode
		e.ETag = resp.Header.Get("ETag")
		e.LastModified = resp.Header.Get("Last-Modified")
	} else {
		c.logger.Warn("storing in the HTTP cache: the response does not parse", "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := c.store.SaveHTTPCacheEntry(ctx, e); err != nil {
		c.logger.Warn("storing in the HTTP cache", "error", err)
	}
}

// Delete is deliberately a no-op. The library deletes an entry whenever a
// revalidation fails (a cancelled request, a rate-limit refusal, a 5xx),
// which would throw away the ETag exactly when the budget is short and turn
// the next refresh into a full, counted fetch. Keeping a stale entry is safe:
// it only ever answers after the forge confirmed it with a 304 for the same
// validator, and a new 200 replaces it. Entries never revalidated again are
// removed by Store.PruneHTTPCache.
func (c *sqliteCache) Delete(string) {}

// bufferTransport reads the body of every response to a cacheable request
// into memory before handing it to the cache layer, sets its exact length,
// and returns it through a reader that reports io.EOF together with the last
// bytes. The caching library stores a response whenever a read returns fewer
// bytes than asked for, so a network body (which arrives in pieces) would be
// written to the database several times, partly; a buffered body is stored
// once and whole. A response larger than limit, or one to a request without
// AccountHeader, is passed on as it is and marked no-store.
type bufferTransport struct {
	next  http.RoundTripper
	limit int64
}

func (b *bufferTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := b.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	dropCredentialVary(resp.Header)
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return resp, nil
	}
	if req.Header.Get(AccountHeader) == "" {
		resp.Header.Set("Cache-Control", "no-store")
		return resp, nil
	}
	if resp.StatusCode == http.StatusNotModified || resp.Body == nil || resp.Body == http.NoBody {
		return resp, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, b.limit+1))
	if err != nil {
		resp.Body.Close()
		return nil, err
	}
	if int64(len(data)) > b.limit {
		resp.Header.Set("Cache-Control", "no-store")
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(data), resp.Body), resp.Body}
		return resp, nil
	}
	resp.Body.Close()
	resp.ContentLength = int64(len(data))
	resp.Header.Set("Content-Length", strconv.Itoa(len(data)))
	resp.Body = &eofReader{data: data}
	return resp, nil
}

// credentialHeaders are request headers that carry secrets. The caching
// library keeps the request's value of every header the response's Vary
// names in the stored response (as X-Varied-<name>), which for GitHub's
// "Vary: Authorization" would write the token into the database. They are
// therefore dropped from Vary; the cache key already holds the account.
var credentialHeaders = map[string]bool{
	"Authorization": true, "Cookie": true, "Private-Token": true, "X-Github-Otp": true,
}

func dropCredentialVary(h http.Header) {
	values := h.Values("Vary")
	if len(values) == 0 {
		return
	}
	var keep []string
	for _, v := range values {
		for _, name := range strings.Split(v, ",") {
			name = strings.TrimSpace(name)
			if name != "" && !credentialHeaders[http.CanonicalHeaderKey(name)] {
				keep = append(keep, name)
			}
		}
	}
	h.Del("Vary")
	if len(keep) > 0 {
		h.Set("Vary", strings.Join(keep, ", "))
	}
}

// eofReader returns io.EOF together with its last bytes, which io.Reader
// allows, so the caching library sees exactly one short read: the last one.
type eofReader struct{ data []byte }

func (r *eofReader) Read(p []byte) (int, error) {
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func (r *eofReader) Close() error { return nil }
