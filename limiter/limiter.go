// Package limiter contains rate-limiting algorithms that all share one
// small interface, so they can be swapped, tested and benchmarked the same way.
package limiter

import (
	"context"
	"time"
)

// Result is the answer to "may this request go through?".
type Result struct {
	Allowed    bool          // true = let the request in
	Limit      int           // the maximum the client may use
	Remaining  int           // how much quota the client has left
	RetryAfter time.Duration // when blocked: how long until it is worth trying again
}

// Limiter decides, per key (an IP address, user id, API key...), whether a
// request is allowed.
type Limiter interface {
	// Allow records one request for key and returns the decision.
	// It is safe to call from many goroutines at once.
	Allow(key string) Result
	// Cleanup removes keys that no longer need to be remembered,
	// so memory does not grow forever.
	Cleanup()
}

// StartJanitor calls l.Cleanup() every `every` until ctx is cancelled.
func StartJanitor(ctx context.Context, l Limiter, every time.Duration) {
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				l.Cleanup()
			}
		}
	}()
}
