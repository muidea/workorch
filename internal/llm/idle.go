package llm

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

var errStreamIdleTimeout = errors.New("llm stream idle timeout")

// idleGuard cancels the underlying HTTP request context when no response headers
// or body bytes arrive for idleTimeout, while allowing arbitrarily long active streams.
type idleGuard struct {
	mu      sync.Mutex
	timeout time.Duration
	last    time.Time
	timer   *time.Timer
	cancel  context.CancelCauseFunc
	stopped bool
}

func newIdleGuard(parent context.Context, timeout time.Duration) (context.Context, *idleGuard) {
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	ctx, cancel := context.WithCancelCause(parent)
	g := &idleGuard{
		timeout: timeout,
		last:    time.Now(),
		cancel:  cancel,
	}
	g.timer = time.AfterFunc(timeout, g.expire)
	return ctx, g
}

func (g *idleGuard) touch() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return
	}
	g.last = time.Now()
	g.timer.Reset(g.timeout)
}

func (g *idleGuard) expire() {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	remaining := g.timeout - time.Since(g.last)
	if remaining > 0 {
		g.timer.Reset(remaining)
		g.mu.Unlock()
		return
	}
	g.stopped = true
	cancel := g.cancel
	g.mu.Unlock()
	cancel(errStreamIdleTimeout)
}

func (g *idleGuard) stop() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	g.stopped = true
	g.timer.Stop()
	cancel := g.cancel
	g.mu.Unlock()
	cancel(nil)
}

type idleReader struct {
	r     io.Reader
	ctx   context.Context
	guard *idleGuard
}

func (ir *idleReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.guard.touch()
	}
	if err != nil && errors.Is(context.Cause(ir.ctx), errStreamIdleTimeout) {
		return n, &StreamDropError{Cause: errStreamIdleTimeout}
	}
	return n, err
}

func wrapIdleError(ctx context.Context, err error) error {
	if err != nil && errors.Is(context.Cause(ctx), errStreamIdleTimeout) {
		return &StreamDropError{Cause: errStreamIdleTimeout}
	}
	return err
}
