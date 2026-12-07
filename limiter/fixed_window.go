package limiter

import (
	"sync"
	"time"
)

// FixedWindow allows at most `limit` requests per key in each time window.
// A key's window starts at its first request and lasts `window`; when it
// ends, the counter resets to zero.
//
// Weakness: a client can use the whole limit at the end of one window and
// again at the start of the next, so a short burst can reach 2x the limit.
type FixedWindow struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	now     func() time.Time // replaceable clock, so tests don't need time.Sleep
	clients map[string]*windowState
}

type windowState struct {
	count int       // requests used in the current window
	start time.Time // when the current window began
}

// NewFixedWindow creates a limiter allowing `limit` requests per `window`.
func NewFixedWindow(limit int, window time.Duration) *FixedWindow {
	return &FixedWindow{
		limit:   limit,
		window:  window,
		now:     time.Now,
		clients: make(map[string]*windowState),
	}
}

func (f *FixedWindow) Allow(key string) Result {
	f.mu.Lock() // the map is shared by many goroutines, so only one may touch it at a time
	defer f.mu.Unlock()

	now := f.now()
	st, ok := f.clients[key]

	// New client, or the old window is over: start a fresh window.
	if !ok || now.Sub(st.start) >= f.window {
		st = &windowState{start: now}
		f.clients[key] = st
	}

	if st.count < f.limit {
		st.count++
		return Result{Allowed: true, Limit: f.limit, Remaining: f.limit - st.count}
	}

	return Result{
		Allowed:    false,
		Limit:      f.limit,
		Remaining:  0,
		RetryAfter: st.start.Add(f.window).Sub(now), // time until the window ends
	}
}

// Cleanup forgets clients whose window has already ended.
func (f *FixedWindow) Cleanup() {
	f.mu.Lock()
	defer f.mu.Unlock()

	now := f.now()
	for key, st := range f.clients {
		if now.Sub(st.start) >= f.window {
			delete(f.clients, key)
		}
	}
}
