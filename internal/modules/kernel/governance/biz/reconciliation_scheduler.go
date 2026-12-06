package governance

import (
	"context"
	"errors"
	"sync"
	"time"
)

type reconcileBackoffEntry struct {
	failures    int
	nextAttempt time.Time
}

type reconcileBackoffTracker struct {
	mu      sync.Mutex
	entries map[string]reconcileBackoffEntry
}

func reconcileBackoffDuration(failures int, baseInterval, maxBackoff time.Duration) time.Duration {
	if failures <= 0 {
		return 0
	}
	delay := baseInterval
	for i := 1; i < failures && delay < maxBackoff; i++ {
		delay *= 2
	}
	if delay > maxBackoff {
		return maxBackoff
	}
	return delay
}

func (t *reconcileBackoffTracker) due(key string, now time.Time) bool {
	if t == nil || key == "" {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.entries[key]
	if !ok || entry.failures <= 0 {
		return true
	}
	return !now.Before(entry.nextAttempt)
}

func (t *reconcileBackoffTracker) recordFailure(key string, now time.Time, baseInterval, maxBackoff time.Duration) {
	if t == nil || key == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = map[string]reconcileBackoffEntry{}
	}
	entry := t.entries[key]
	entry.failures++
	entry.nextAttempt = now.Add(reconcileBackoffDuration(entry.failures, baseInterval, maxBackoff))
	t.entries[key] = entry
}

func (t *reconcileBackoffTracker) clear(key string) {
	if t == nil || key == "" {
		return
	}
	t.mu.Lock()
	delete(t.entries, key)
	t.mu.Unlock()
}

func (m *Biz) startReconciliationLoop(
	mu *sync.Mutex,
	cancelSlot *context.CancelFunc,
	doneSlot *chan struct{},
	interval time.Duration,
	tick func(context.Context),
) error {
	if m == nil || m.BackgroundRoutine() == nil {
		return nil
	}
	mu.Lock()
	if *cancelSlot != nil {
		mu.Unlock()
		return nil
	}
	leave, err := m.enterOwner(false)
	if err != nil {
		mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	*cancelSlot, *doneSlot = cancel, done
	mu.Unlock()
	m.mu.Lock()
	closing := m.closing
	m.mu.Unlock()
	if closing {
		cancel()
	}
	if err := m.AsyncTask(func() {
		defer close(done)
		defer leave()
		reconcile := func() {
			reconcileLeave, enterErr := m.enterOwner(true)
			if enterErr != nil {
				return
			}
			defer reconcileLeave()
			tick(ctx)
		}
		reconcile()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				reconcile()
			}
		}
	}); err != nil {
		cancel()
		leave()
		close(done)
		return err
	}
	return nil
}

func stopReconciliationLoop(mu *sync.Mutex, cancelSlot *context.CancelFunc) {
	mu.Lock()
	cancel := *cancelSlot
	mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func runReconciliationPass[T any](
	ctx context.Context,
	tracker *reconcileBackoffTracker,
	useBackoff bool,
	baseInterval time.Duration,
	maxBackoff time.Duration,
	items []*T,
	keyFn func(*T) string,
	reconcileFn func(context.Context, *T) error,
) error {
	now := time.Now()
	var errs []error
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if item == nil {
			continue
		}
		key := keyFn(item)
		if useBackoff && !tracker.due(key, now) {
			continue
		}
		if err := reconcileFn(ctx, item); err != nil {
			if useBackoff {
				tracker.recordFailure(key, time.Now(), baseInterval, maxBackoff)
			}
			errs = append(errs, err)
			continue
		}
		tracker.clear(key)
	}
	return errors.Join(errs...)
}
