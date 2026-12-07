package limiter

import (
	"sync"
	"time"
)

// TokenBucket gives every key a bucket that holds up to `capacity` tokens and
// refills at `refillPerSecond`. Each request costs one token. Quiet clients
// build up tokens, so short bursts are allowed while the long-term average
// stays under the refill rate.
//
// Tokens are not added by a timer. When a request arrives we work out how much
// time has passed since the last one and add the tokens that "would have
// dropped in" during that time.
type TokenBucket struct {
	mu       sync.Mutex
	capacity float64
	rate     float64 // tokens added per second
	now      func() time.Time
	clients  map[string]*bucketState
}

type bucketState struct {
	tokens float64   // tokens available as of `last`
	last   time.Time // when tokens was last updated
}

// NewTokenBucket creates a limiter with the given bucket size and refill rate.
func NewTokenBucket(capacity int, refillPerSecond float64) *TokenBucket {
	return &TokenBucket{
		capacity: float64(capacity),
		rate:     refillPerSecond,
		now:      time.Now,
		clients:  make(map[string]*bucketState),
	}
}

func (t *TokenBucket) Allow(key string) Result {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	b, ok := t.clients[key]
	if !ok {
		b = &bucketState{tokens: t.capacity, last: now} // new clients start with a full bucket
		t.clients[key] = b
	}

	// Refill for the time that has passed, but never beyond capacity.
	elapsed := now.Sub(b.last).Seconds()
	b.tokens = min(t.capacity, b.tokens+elapsed*t.rate)
	b.last = now

	limit := int(t.capacity)

	if b.tokens >= 1 {
		b.tokens--
		return Result{Allowed: true, Limit: limit, Remaining: int(b.tokens)}
	}

	missing := 1 - b.tokens // how much of a token we are short
	wait := time.Duration(missing / t.rate * float64(time.Second))
	return Result{Allowed: false, Limit: limit, Remaining: 0, RetryAfter: wait}
}

// Cleanup forgets clients whose bucket would be completely full by now,
// because a brand-new client looks exactly the same.
func (t *TokenBucket) Cleanup() {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	for key, b := range t.clients {
		refilled := b.tokens + now.Sub(b.last).Seconds()*t.rate
		if refilled >= t.capacity {
			delete(t.clients, key)
		}
	}
}
