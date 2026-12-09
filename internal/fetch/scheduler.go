package fetch

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/jonboulle/clockwork"
	"golang.org/x/sync/semaphore"
	"golang.org/x/time/rate"
)

// SchedulerOptions configure NewScheduler; zero values take the defaults.
type SchedulerOptions struct {
	// PerHost is how many requests to one host may be in flight at once;
	// zero means 2.
	PerHost int
	// Rate and Burst are the token-bucket limit per host; zero means
	// DefaultRate and DefaultBurst.
	Rate  rate.Limit
	Burst int
	// Clock times the rate limit; nil means the real clock.
	Clock clockwork.Clock
	// MaxBuffered is the largest response body the scheduler reads into
	// memory before returning, so the request's slot is free when
	// RoundTrip returns; zero means the HTTP cache's limit per response
	// (store.MaxHTTPCacheResponseBytes).
	MaxBuffered int64
}

// Scheduler is an http.RoundTripper that lets at most PerHost requests to
// one host be in flight at once and paces them with a token bucket per
// host. Waiting requests are served in arrival order: the slots are a
// golang.org/x/sync/semaphore.Weighted, which queues its waiters first in,
// first out. The scheduler reads each response body into memory (up to
// MaxBuffered) before it returns, so a request's slot is free as soon as
// RoundTrip returns, however long the caller keeps the body open: a
// pagination loop that defers every Close cannot take all of a host's slots
// and stall itself. Only a larger body is streamed, and its request keeps
// the slot until that body is read to the end or closed. Every account
// on a host shares the host's slots, because the forges' secondary limits
// punish bursts from one machine.
type Scheduler struct {
	next  http.RoundTripper
	opts  SchedulerOptions
	mu    sync.Mutex
	hosts map[string]*hostQueue
}

type hostQueue struct {
	slots   *semaphore.Weighted
	limiter *rate.Limiter
}

// NewScheduler wraps next.
func NewScheduler(next http.RoundTripper, o SchedulerOptions) *Scheduler {
	if o.PerHost <= 0 {
		o.PerHost = 2
	}
	if o.Rate == 0 {
		o.Rate = DefaultRate
	}
	if o.Burst <= 0 {
		o.Burst = DefaultBurst
	}
	if o.Clock == nil {
		o.Clock = clockwork.NewRealClock()
	}
	if o.MaxBuffered <= 0 {
		o.MaxBuffered = maxStoredResponse
	}
	return &Scheduler{next: next, opts: o, hosts: map[string]*hostQueue{}}
}

func (s *Scheduler) host(name string) *hostQueue {
	name = strings.ToLower(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	q, ok := s.hosts[name]
	if !ok {
		q = &hostQueue{
			slots:   semaphore.NewWeighted(int64(s.opts.PerHost)),
			limiter: rate.NewLimiter(s.opts.Rate, s.opts.Burst),
		}
		s.hosts[name] = q
	}
	return q
}

func (s *Scheduler) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	q := s.host(req.URL.Hostname())
	if err := q.slots.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	release := sync.OnceFunc(func() { q.slots.Release(1) })

	// The token is taken after the slot, so the pace holds for the requests
	// actually sent. The wait runs on the scheduler's clock.
	r := q.limiter.ReserveN(s.opts.Clock.Now(), 1)
	if delay := r.DelayFrom(s.opts.Clock.Now()); delay > 0 {
		select {
		case <-s.opts.Clock.After(delay):
		case <-ctx.Done():
			r.CancelAt(s.opts.Clock.Now())
			release()
			return nil, ctx.Err()
		}
	}

	resp, err := s.next.RoundTrip(req)
	if err != nil {
		release()
		return nil, err
	}
	if resp.Body == nil || resp.Body == http.NoBody {
		release()
		return resp, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, s.opts.MaxBuffered+1))
	if err != nil {
		resp.Body.Close()
		release()
		return nil, err
	}
	if int64(len(data)) > s.opts.MaxBuffered {
		// Too large to hold in memory: stream the rest and keep the slot
		// until the body is read or closed.
		resp.Body = &releasingBody{ReadCloser: struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(data), resp.Body), resp.Body}, release: release}
		return resp, nil
	}
	resp.Body.Close()
	release()
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

// releasingBody frees the request's slot at the end of the body or when it
// is closed, whichever comes first.
type releasingBody struct {
	io.ReadCloser
	release func()
}

func (b *releasingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.release()
	}
	return n, err
}

func (b *releasingBody) Close() error {
	err := b.ReadCloser.Close()
	b.release()
	return err
}
