package limiter

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock lets tests move time forward instantly instead of calling time.Sleep.
type fakeClock struct{ t time.Time }

func newClock() *fakeClock          { return &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)} }
func (c *fakeClock) Now() time.Time { return c.t }
func (c *fakeClock) Advance(d time.Duration) {
	c.t = c.t.Add(d)
}

func TestFixedWindowBlocksAfterLimit(t *testing.T) {
	fw := NewFixedWindow(5, time.Minute)
	fw.now = newClock().Now

	for i := 1; i <= 5; i++ {
		if !fw.Allow("a").Allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	res := fw.Allow("a")
	if res.Allowed {
		t.Fatal("request 6 should be blocked")
	}
	if res.RetryAfter <= 0 {
		t.Fatalf("blocked request should say when to retry, got %v", res.RetryAfter)
	}
}

func TestFixedWindowResetsAfterWindow(t *testing.T) {
	clock := newClock()
	fw := NewFixedWindow(2, time.Minute)
	fw.now = clock.Now

	fw.Allow("a")
	fw.Allow("a")
	if fw.Allow("a").Allowed {
		t.Fatal("third request should be blocked")
	}
	clock.Advance(time.Minute)
	if !fw.Allow("a").Allowed {
		t.Fatal("a new window should allow requests again")
	}
}

// Shows the known weakness: 10 requests in 0.2 seconds with a limit of 5 per 10s.
func TestFixedWindowBoundaryBurst(t *testing.T) {
	clock := newClock()
	fw := NewFixedWindow(5, 10*time.Second)
	fw.now = clock.Now

	allowed := 0
	fw.Allow("a") // window starts here
	allowed++
	clock.Advance(9900 * time.Millisecond)
	for i := 0; i < 4; i++ { // fill the end of window 1
		if fw.Allow("a").Allowed {
			allowed++
		}
	}
	clock.Advance(200 * time.Millisecond) // window 2 starts
	for i := 0; i < 5; i++ {
		if fw.Allow("a").Allowed {
			allowed++
		}
	}
	if allowed != 10 {
		t.Fatalf("expected the boundary burst to let 10 through, got %d", allowed)
	}
}

// Your hand simulation: capacity 3, refill 1 token/second.
func TestTokenBucketSimulation(t *testing.T) {
	clock := newClock()
	tb := NewTokenBucket(3, 1)
	tb.now = clock.Now

	for i := 1; i <= 3; i++ {
		if !tb.Allow("a").Allowed {
			t.Fatalf("request %d at t=0 should be allowed", i)
		}
	}
	if tb.Allow("a").Allowed {
		t.Fatal("4th request at t=0 should be blocked (bucket empty)")
	}

	clock.Advance(2 * time.Second) // 2 tokens refilled
	first := tb.Allow("a")
	second := tb.Allow("a")

	if !first.Allowed || !second.Allowed {
		t.Fatal("two requests at t=2s should be allowed")
	}
	if tb.Allow("a").Allowed {
		t.Fatal("third request at t=2s should be blocked")
	}
}

func TestTokenBucketNeverExceedsCapacity(t *testing.T) {
	clock := newClock()
	tb := NewTokenBucket(3, 1)
	tb.now = clock.Now

	tb.Allow("a")
	clock.Advance(time.Hour) // far longer than needed to refill
	allowed := 0
	for i := 0; i < 10; i++ {
		if tb.Allow("a").Allowed {
			allowed++
		}
	}
	if allowed != 3 {
		t.Fatalf("a long pause should allow a burst of exactly 3, got %d", allowed)
	}
}

func TestKeysAreIndependent(t *testing.T) {
	for name, l := range map[string]Limiter{
		"fixed": NewFixedWindow(1, time.Minute),
		"token": NewTokenBucket(1, 0.01),
	} {
		l.Allow("alice")
		if l.Allow("alice").Allowed {
			t.Errorf("%s: alice's second request should be blocked", name)
		}
		if !l.Allow("bob").Allowed {
			t.Errorf("%s: bob should not be affected by alice", name)
		}
	}
}

func TestCleanupRemovesIdleClients(t *testing.T) {
	clock := newClock()
	fw := NewFixedWindow(5, time.Minute)
	fw.now = clock.Now
	tb := NewTokenBucket(5, 1)
	tb.now = clock.Now

	for _, k := range []string{"a", "b", "c"} {
		fw.Allow(k)
		tb.Allow(k)
	}
	clock.Advance(time.Hour)
	fw.Cleanup()
	tb.Cleanup()
	if len(fw.clients) != 0 || len(tb.clients) != 0 {
		t.Fatalf("expected empty maps, got fixed=%d token=%d", len(fw.clients), len(tb.clients))
	}
}

// Run with: go test -race
// 100 goroutines x 100 calls = 10,000 requests; the limit is 1,000,
// so exactly 1,000 must be allowed, no matter how they interleave.
func TestConcurrentAccess(t *testing.T) {
	fw := NewFixedWindow(1000, time.Hour)

	var allowed atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < 100; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if fw.Allow("shared").Allowed {
					allowed.Add(1)
				}
			}
		}()
	}
	wg.Wait()

	if got := allowed.Load(); got != 1000 {
		t.Fatalf("expected exactly 1000 allowed, got %d", got)
	}
}

func BenchmarkFixedWindow(b *testing.B) {
	benchmark(b, NewFixedWindow(1<<30, time.Hour))
}

func BenchmarkTokenBucket(b *testing.B) {
	benchmark(b, NewTokenBucket(1<<30, 1000))
}

// Many goroutines hit the limiter at once, using a spread of different keys.
func benchmark(b *testing.B, l Limiter) {
	keys := make([]string, 1000)
	for i := range keys {
		keys[i] = "client-" + string(rune('A'+i%26)) + string(rune('a'+i/26%26))
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			l.Allow(keys[i%len(keys)])
			i++
		}
	})
}
