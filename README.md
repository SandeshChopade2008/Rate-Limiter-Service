# Rate-Limiter-service
=======
# Rate Limiter Service

A rate limiter written in Go, with two algorithms behind one interface, HTTP middleware, and a live dashboard.

## Features
- **Fixed window** and **token bucket** algorithms (`limiter/`), swappable through one `Limiter` interface
- Per-client limits (by IP, or by `X-Client-ID` header for demos)
- Thread-safe: protected by a mutex and checked with `go test -race`
- Standard HTTP behaviour: `429 Too Many Requests`, `Retry-After`, `X-RateLimit-Limit`, `X-RateLimit-Remaining`
- Background cleanup of idle clients, graceful shutdown
- Live dashboard at `/` showing every request as allowed or blocked

## Run it
```bash
go run . -algo fixed -limit 5 -window 10s     # fixed window
go run . -algo token -limit 10 -window 10s    # token bucket: 10 tokens, refills in 10s
```
Open http://localhost:8080

## Test and benchmark
```bash
go test -race ./...
go test -bench . -benchmem ./limiter
```

## Benchmark results
Fill in from your own machine (CPU, OS, Go version):

| Algorithm    | ns/op | allocs/op | ops/sec |
|--------------|-------|-----------|---------|
| Fixed window |       |           |         |
| Token bucket |       |           |         |

## Fixed window vs token bucket
- Fixed window is simple and cheap, but allows up to 2x the limit across a window boundary (see `TestFixedWindowBoundaryBurst`).
- Token bucket allows controlled bursts and enforces a steady average rate.

## Project layout
```
main.go                  server, middleware, flags
limiter/limiter.go       interface + cleanup janitor
limiter/fixed_window.go  fixed window algorithm
limiter/token_bucket.go  token bucket algorithm
limiter/limiter_test.go  tests (fake clock) + benchmarks
web/index.html           dashboard
```
