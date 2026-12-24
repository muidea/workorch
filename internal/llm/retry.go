package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	// DefaultRetryBackoffs defines the 3 retry delays: 1s -> 3s -> 8s.
	DefaultRetryBackoffs = []time.Duration{
		1 * time.Second,
		3 * time.Second,
		8 * time.Second,
	}
	// DefaultRetryBudget caps total retry wait time per physical Stream call.
	DefaultRetryBudget = 60 * time.Second
)

// RetryPolicy configures bounded exponential backoff retries.
type RetryPolicy struct {
	Backoffs []time.Duration
	Budget   time.Duration
}

// HTTPStatusError records an upstream non-2xx HTTP status and diagnostic file path.
type HTTPStatusError struct {
	StatusCode     int
	RetryAfter     time.Duration
	Summary        string
	DiagnosticPath string
}

func (e *HTTPStatusError) Error() string {
	if e == nil {
		return "llm http error"
	}
	msg := fmt.Sprintf("llm provider returned HTTP %d", e.StatusCode)
	if e.Summary != "" {
		msg += ": " + e.Summary
	}
	if e.DiagnosticPath != "" {
		msg += fmt.Sprintf(" (diagnostic: %s)", e.DiagnosticPath)
	}
	return msg
}

// StreamDropError signals a transient network or SSE framing interruption.
type StreamDropError struct {
	Cause error
}

func (e *StreamDropError) Error() string {
	if e == nil || e.Cause == nil {
		return "llm stream interrupted"
	}
	return "llm stream interrupted: " + e.Cause.Error()
}

func (e *StreamDropError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// nonRetryableError marks an error that must not trigger another retry attempt
// (e.g. a stream drop after visible chunks were already delivered to onChunk).
type nonRetryableError struct {
	err error
}

func (e nonRetryableError) Error() string { return e.err.Error() }
func (e nonRetryableError) Unwrap() error { return e.err }

func trackChunkEmitter(onChunk func(StreamChunk) error) (func(StreamChunk) error, *bool) {
	var emitted bool
	if onChunk == nil {
		return nil, &emitted
	}
	return func(c StreamChunk) error {
		if c.TextDelta != "" || c.ThinkingDelta != "" || c.ToolCallDelta != nil {
			emitted = true
		}
		return onChunk(c)
	}, &emitted
}

func wrapIfEmitted(err error, emitted bool) error {
	if err == nil || !emitted {
		return err
	}
	return nonRetryableError{err: err}
}

func effectivePolicy(p RetryPolicy) RetryPolicy {
	if len(p.Backoffs) == 0 {
		p.Backoffs = DefaultRetryBackoffs
	}
	if p.Budget <= 0 {
		p.Budget = DefaultRetryBudget
	}
	return p
}

// isRetryableError returns (retryable, retryAfter).
func isRetryableError(err error) (bool, time.Duration) {
	if err == nil {
		return false, 0
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false, 0
	}
	var nr nonRetryableError
	if errors.As(err, &nr) {
		return false, 0
	}
	var statusErr *HTTPStatusError
	if errors.As(err, &statusErr) && statusErr != nil {
		if statusErr.StatusCode == http.StatusTooManyRequests || (statusErr.StatusCode >= 500 && statusErr.StatusCode <= 599) {
			return true, statusErr.RetryAfter
		}
		return false, 0
	}
	var dropErr *StreamDropError
	if errors.As(err, &dropErr) {
		return true, 0
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true, 0
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true, 0
	}
	return false, 0
}

// runWithRetry executes attempt up to 1 + len(Backoffs) times within Budget.
func runWithRetry(ctx context.Context, policy RetryPolicy, attempt func() error) error {
	policy = effectivePolicy(policy)
	started := time.Now()
	var lastErr error

	for i := 0; i <= len(policy.Backoffs); i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := attempt()
		if err == nil {
			return nil
		}
		lastErr = err
		if i == len(policy.Backoffs) {
			return err
		}
		retryable, retryAfter := isRetryableError(err)
		if !retryable {
			return err
		}
		delay := policy.Backoffs[i]
		if retryAfter > delay {
			delay = retryAfter
		}
		remaining := policy.Budget - time.Since(started)
		if remaining <= 0 {
			return err
		}
		if delay > remaining {
			delay = remaining
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

// parseRetryAfter parses HTTP Retry-After header (seconds or HTTP-date).
func parseRetryAfter(header string) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if secs, err := strconv.Atoi(header); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(header); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}
