package service

import (
	"context"
	"testing"
	"time"

	"github.com/davcs86/webhooks-mcp/api/internal/store"
)

// TestWaitLosesNoWakeup: an insert that commits after a wait's list, before it blocks, still ends the wait at once.
func TestWaitLosesNoWakeup(t *testing.T) {
	w := newWaiter()
	for i := range 1000 {
		lists := 0
		start := time.Now()
		found, err := w.wait(context.Background(), 5*time.Second, func() ([]store.Event, error) {
			lists++
			if lists == 1 {
				w.notify()
				return nil, nil
			}
			return []store.Event{{Seq: 1}}, nil
		})
		if err != nil || len(found) != 1 || time.Since(start) > time.Second {
			t.Fatalf("iteration %d: found %v err %v after %v", i, found, err, time.Since(start))
		}
	}
}
