// Command ratelimiter runs a small HTTP server whose /api/ping endpoint is
// protected by a rate limiter, plus a live dashboard at "/".
//
//	go run . -algo token -limit 10 -window 10s
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"math"
	"net"
	"net/http"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	_ "embed"

	"github.com/SandeshChopade2008/Rate-Limiter-service/limiter"
)

//go:embed web/index.html
var dashboard []byte

// stats counts decisions. atomic counters are safe to update from many requests at once.
type stats struct {
	allowed atomic.Int64
	blocked atomic.Int64
	started time.Time
}

func main() {
	addr := flag.String("addr", ":8080", "address to listen on")
	algo := flag.String("algo", "fixed", "algorithm: fixed or token")
	limit := flag.Int("limit", 5, "requests allowed per window (also the bucket size for token)")
	window := flag.Duration("window", 10*time.Second, "window length (token: time to refill a full bucket)")
	flag.Parse()

	if *limit <= 0 {
		log.Fatal("-limit must be greater than 0")
	}
	if *window <= 0 {
		log.Fatal("-window must be greater than 0")
	}

	var l limiter.Limiter
	switch *algo {
	case "fixed":
		l = limiter.NewFixedWindow(*limit, *window)
	case "token":
		l = limiter.NewTokenBucket(*limit, float64(*limit)/window.Seconds())
	default:
		log.Fatalf("unknown -algo %q (use fixed or token)", *algo)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	limiter.StartJanitor(ctx, l, time.Minute)

	st := &stats{started: time.Now()}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(dashboard)
	})
	// Only this endpoint is protected: the middleware wraps its handler.
	mux.Handle("/api/ping", rateLimit(l, st, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})))
	mux.HandleFunc("/api/stats", func(w http.ResponseWriter, r *http.Request) {
		a, b := st.allowed.Load(), st.blocked.Load()
		writeJSON(w, http.StatusOK, map[string]any{
			"algorithm":      *algo,
			"limit":          *limit,
			"window_seconds": window.Seconds(),
			"allowed":        a,
			"blocked":        b,
			"uptime_seconds": int(time.Since(st.started).Seconds()),
		})
	})

	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	go func() {
		<-ctx.Done() // Ctrl+C: stop accepting new requests, let running ones finish
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	log.Printf("%s limiter: %d requests / %v  ->  http://localhost%s", *algo, *limit, *window, *addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	log.Println("shut down cleanly")
}

// rateLimit is middleware: a function that takes a handler and returns a new
// handler which runs the limiter check before (maybe) calling the original one.
func rateLimit(l limiter.Limiter, st *stats, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := l.Allow(clientKey(r))

		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(res.Limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))

		if !res.Allowed {
			st.blocked.Add(1)
			secs := int(math.Ceil(res.RetryAfter.Seconds()))
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":               "rate limit exceeded",
				"retry_after_seconds": secs,
			})
			return
		}

		st.allowed.Add(1)
		next.ServeHTTP(w, r)
	})
}

// clientKey decides who "a client" is. The dashboard sends X-Client-ID so one
// browser can pretend to be several users. In production you must NOT trust a
// header the client controls (anyone could invent a new ID per request), so
// you would use only the IP, or an authenticated user ID.
func clientKey(r *http.Request) string {
	if id := r.Header.Get("X-Client-ID"); id != "" && len(id) <= 32 {
		return "id:" + id
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return "ip:" + host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
