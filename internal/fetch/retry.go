package fetch

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/cenkalti/backoff/v5"
)

// RetryPolicy configures the retries of transient failures. Zero fields take
// the values of DefaultRetry.
type RetryPolicy struct {
	// InitialInterval is the first wait; each next one grows by half, with
	// jitter, up to MaxInterval.
	InitialInterval time.Duration
	MaxInterval     time.Duration
	// MaxElapsed is how long one request may keep retrying.
	MaxElapsed time.Duration
	// MaxTries counts the first attempt too.
	MaxTries uint
}

// DefaultRetry is the policy NewClient uses when none is given.
var DefaultRetry = RetryPolicy{
	InitialInterval: 500 * time.Millisecond,
	MaxInterval:     30 * time.Second,
	MaxElapsed:      2 * time.Minute,
	MaxTries:        4,
}

func (p RetryPolicy) withDefaults() RetryPolicy {
	if p.InitialInterval <= 0 {
		p.InitialInterval = DefaultRetry.InitialInterval
	}
	if p.MaxInterval <= 0 {
		p.MaxInterval = DefaultRetry.MaxInterval
	}
	if p.MaxElapsed <= 0 {
		p.MaxElapsed = DefaultRetry.MaxElapsed
	}
	if p.MaxTries == 0 {
		p.MaxTries = DefaultRetry.MaxTries
	}
	return p
}

// retryTransport retries idempotent requests (see WithIdempotent) on network
// errors, on 502, 503 and 504, and on responses the tracker judged a
// rate-limit refusal, with exponential backoff from
// github.com/cenkalti/backoff/v5. A rate-limit retry also waits for the
// tracker's backoff in the layer below, which honours Retry-After. When the
// retries run out on an error status, the last response is returned as it
// is, so the caller sees the forge's answer.
type retryTransport struct {
	next   http.RoundTripper
	policy RetryPolicy
}

// statusError makes a retryable response an error for the backoff loop.
type statusError struct{ status int }

func (e *statusError) Error() string { return fmt.Sprintf("the server answered %d", e.status) }

// maxRetainedBody bounds how much of a failed response's body is kept for
// the case that it becomes the final answer.
const maxRetainedBody = 1 << 20

func retryableStatus(resp *http.Response) bool {
	switch resp.StatusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return resp.Header.Get(rateLimitedHeader) == "1"
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	replayable := req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
	if !idempotent(req) || !replayable {
		return t.next.RoundTrip(req)
	}
	p := t.policy.withDefaults()
	ctx := req.Context()
	attempt := 0
	op := func() (*http.Response, error) {
		r := req
		if attempt > 0 && req.Body != nil && req.Body != http.NoBody {
			body, err := req.GetBody()
			if err != nil {
				return nil, backoff.Permanent(err)
			}
			r = req.Clone(ctx)
			r.Body = body
		}
		attempt++
		resp, err := t.next.RoundTrip(r)
		if err != nil {
			var rle *RateLimitError
			if errors.As(err, &rle) || ctx.Err() != nil {
				return nil, backoff.Permanent(err)
			}
			return nil, err
		}
		if !retryableStatus(resp) {
			return resp, nil
		}
		// Keep the body in memory (and free the connection and the
		// scheduler slot) in case this is the final answer.
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRetainedBody))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		resp.Body = io.NopCloser(bytes.NewReader(data))
		return resp, &statusError{status: resp.StatusCode}
	}
	exp := backoff.NewExponentialBackOff()
	exp.InitialInterval, exp.MaxInterval = p.InitialInterval, p.MaxInterval
	resp, err := backoff.Retry(ctx, op,
		backoff.WithBackOff(exp),
		backoff.WithMaxTries(p.MaxTries),
		backoff.WithMaxElapsedTime(p.MaxElapsed))
	var se *statusError
	if errors.As(err, &se) && resp != nil {
		return resp, nil
	}
	if err != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return nil, err
	}
	return resp, nil
}
