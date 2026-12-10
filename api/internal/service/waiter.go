package service

import (
	"context"
	"sync"
	"time"

	"github.com/davcs86/webhooks-mcp/api/internal/store"
)

// waiter wakes waits: Changed's channel closes at the next non-duplicate insert (notify) or at Close.
type waiter struct {
	mu     sync.Mutex
	ch     chan struct{}
	closed bool
}

func newWaiter() *waiter { return &waiter{ch: make(chan struct{})} }

// Changed returns a channel closed at the next notify or at Close; after Close, a closed one.
func (w *waiter) Changed() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ch
}

func (w *waiter) notify() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	close(w.ch)
	w.ch = make(chan struct{})
}

// Close wakes every wait for good: each lists once more and returns.
func (w *waiter) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		w.closed = true
		close(w.ch)
	}
}

func (w *waiter) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

// wait lists until list finds events, timeout passes, ctx ends or the waiter closes; it returns none at the timeout.
// Changed is taken before each list, so an insert committed after the list still wakes it.
func (w *waiter) wait(ctx context.Context, timeout time.Duration, list func() ([]store.Event, error)) ([]store.Event, error) {
	deadline := time.Now().Add(timeout)
	for {
		changed := w.Changed()
		found, err := list()
		if err != nil || len(found) > 0 {
			return found, err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 || w.isClosed() {
			return nil, nil
		}
		timer := time.NewTimer(remaining)
		select {
		case <-changed:
			timer.Stop()
		case <-timer.C:
			return nil, nil
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		}
	}
}
