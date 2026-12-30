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
	Backoffs     []time.Duration
	Budget       time.Duration
	DisableRetry bool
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

// chunkTracker tracks what was emitted during a streaming attempt.
// Visible output (TextDelta / ToolCallDelta) prevents retrying to avoid duplicated output,
// while thinking-only drops remain retryable with a ResetThinking signal before the next attempt.
type chunkTracker struct {
	onChunk        func(StreamChunk) error
	emittedVisible bool
	emittedThink   bool
	needThinkReset bool
}

func newChunkTracker(onChunk func(StreamChunk) error) *chunkTracker {
	return &chunkTracker{onChunk: onChunk}
}

func (ct *chunkTracker) beginAttempt() {
	if ct.emittedThink {
		ct.needThinkReset = true
	}
	ct.emittedVisible = false
	ct.emittedThink = false
}

func (ct *chunkTracker) callback() func(StreamChunk) error {
	if ct.onChunk == nil {
		return nil
	}
	return func(c StreamChunk) error {
		if c.TextDelta != "" || c.RefusalDelta != "" || c.ToolCallDelta != nil {
			ct.emittedVisible = true
		}
		if c.ThinkingDelta != "" {
			ct.emittedThink = true
			if ct.needThinkReset {
				ct.needThinkReset = false
				if err := ct.onChunk(StreamChunk{ResetThinking: true}); err != nil {
					return err
				}
			}
		} else if ct.needThinkReset && (c.TextDelta != "" || c.RefusalDelta != "") {
			ct.needThinkReset = false
			if err := ct.onChunk(StreamChunk{ResetThinking: true}); err != nil {
				return err
			}
		}
		return ct.onChunk(c)
	}
}

func (ct *chunkTracker) wrapErr(err error) error {
	if err == nil || !ct.emittedVisible {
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
	if policy.DisableRetry {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return attempt()
	}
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
