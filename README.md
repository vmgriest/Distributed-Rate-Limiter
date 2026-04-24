# Distributed Rate Limiter

A production-grade API gateway that enforces per-client rate limits using a Redis-backed token bucket algorithm. Multiple gateway replicas coordinate through Redis with zero race conditions — a Lua script executes each check atomically.

```
Client  →  Gateway (:8080)  →  Backend (optional)
                ↓
              Redis
                ↓
           Prometheus + Grafana
```

## Features

- **Token bucket** algorithm with configurable burst and refill rate
- **Atomic Redis Lua script** — safe across any number of gateway replicas
- **Local in-process fallback** — fails open gracefully when Redis is unavailable
- **Client identification** by API key, Bearer token, or IP address (in priority order)
- **Standard rate limit headers** on every response (`X-RateLimit-Limit`, `X-RateLimit-Remaining`, `Retry-After`)
- **Reverse proxy** mode — point it at any upstream with `BACKEND_URL`
- **Prometheus metrics** + Grafana dashboard stack included
- **Structured JSON logging** via Go's `slog`

## Tech Stack

| Component | Technology |
|---|---|
| Language | Go 1.22 |
| HTTP router | chi v5 |
| Rate limit store | Redis 7 (Lua scripting) |
| Metrics | Prometheus + Grafana |
| Container | Docker / Docker Compose |

## Project Structure

```
cmd/gateway/            ← server entry point
internal/
  config/               ← env-based configuration
  limiter/
    limiter.go          ← Limiter interface + Result type
    token_bucket.lua    ← atomic Redis Lua script
    redis_limiter.go    ← distributed implementation
    local_limiter.go    ← in-process fallback
  middleware/
    rate_limit.go       ← per-client HTTP middleware
    metrics.go          ← Prometheus instrumentation
    logging.go          ← structured request logging
deployments/
  Dockerfile            ← multi-stage, distroless image
  docker-compose.yml    ← full local stack
  prometheus.yml        ← scrape config
k6/load-test.js         ← load test (ramping arrival rate)
```

## Quick Start

**Prerequisites:** [Go 1.22+](https://go.dev/dl/), [Docker](https://docs.docker.com/get-docker/)

```powershell
# 1. Fetch dependencies
go mod tidy

# 2. Start Redis + gateway + Prometheus + Grafana
docker compose -f deployments/docker-compose.yml up -d --build

# 3. Smoke test
curl.exe http://localhost:8080/health
curl.exe -H "X-API-Key: alice" http://localhost:8080/test

# 4. Run tests
go test -count=1 -timeout 30s ./...
```

## Configuration

All config is via environment variables.

| Variable | Default | Description |
|---|---|---|
| `PORT` | `8080` | Port the gateway listens on |
| `REDIS_ADDR` | `localhost:6379` | Redis address |
| `REDIS_PASSWORD` | `` | Redis password (if any) |
| `MAX_TOKENS` | `100` | Bucket capacity (burst limit) |
| `REFILL_RATE` | `10` | Tokens added per second |
| `BACKEND_URL` | `` | Upstream to proxy to (optional) |

```powershell
# Example: proxy to a local service with tighter limits
$env:BACKEND_URL="http://localhost:3000"
$env:MAX_TOKENS="50"
$env:REFILL_RATE="5"
go run ./cmd/gateway
```

## How It Works

Each client gets a token bucket in Redis:

- A full bucket holds `MAX_TOKENS` tokens (the burst limit)
- Every request consumes 1 token
- Tokens refill continuously at `REFILL_RATE` per second
- When the bucket is empty the gateway returns `429 Too Many Requests`

The check runs inside a Redis Lua script so reading, calculating, and writing the bucket state is a single atomic operation — no distributed lock needed.

### Client Identification

The gateway resolves a client identifier in this order:

1. `X-API-Key` header → `apikey:<value>`
2. `Authorization: Bearer <token>` header → `bearer:<first 32 chars>`
3. Fallback → `ip:<real IP>` (respects `X-Forwarded-For`)

Each identifier gets its own independent bucket.

### Failure Handling

| Scenario | Behaviour |
|---|---|
| Redis available | Enforces distributed limit across all replicas |
| Redis down | Falls back to per-process in-memory limit |
| Both fail | Fails open — request is allowed, error is logged |

## API

### `GET /health`
Always returns 200. Never rate-limited. Use for load balancer health checks.

```json
{"status":"ok"}
```

### `GET /metrics`
Prometheus metrics endpoint. Never rate-limited.

### All other routes
Rate-limited. Every response includes:

```
X-RateLimit-Limit: 100
X-RateLimit-Remaining: 73
```

A blocked request also includes:
```
Retry-After: 2
HTTP 429 Too Many Requests
```

## Observability

| Service | URL | Credentials |
|---|---|---|
| Prometheus | http://localhost:9090 | — |
| Grafana | http://localhost:3000 | admin / admin |

### Key Metrics

| Metric | Type | Description |
|---|---|---|
| `gateway_http_requests_total` | Counter | Requests by method, path, status |
| `gateway_http_request_duration_seconds` | Histogram | End-to-end latency |
| `gateway_rate_limit_denials_total` | Counter | Total 429 responses |

In Grafana, add a Prometheus datasource at `http://prometheus:9090` then query these metrics directly.

## Load Testing

Requires [k6](https://k6.io/docs/get-started/installation/).

The script ramps from 10 → 500 req/s over 60 seconds. Two modes:

```powershell
# Shared key — all VUs share one bucket, tests that limits are enforced
k6 run -e SHARED_KEY=1 k6/load-test.js

# Per-VU key — each VU has its own bucket, tests client isolation
k6 run -e SHARED_KEY=0 k6/load-test.js
```

Thresholds: **p(99) < 50 ms**, **valid response rate > 99%** (200 or 429).

### Benchmark Results

Measured locally against a Dockerised Redis on the same machine (default config: 100 token burst, 10 tokens/s refill).

| | Shared key | Per-VU key |
|---|---|---|
| Total requests | 12,550 | 12,550 |
| Allowed | 698 (5.6%) | 12,550 (100%) |
| Rate limited (429) | 11,852 (94.4%) | 0 |
| Avg latency | 1.83 ms | 2.05 ms |
| p95 latency | 3.56 ms | 4.08 ms |
| **p99 latency** | **5.55 ms** | **7.28 ms** |
| Max latency | 24.01 ms | 20.09 ms |
| Throughput | 209 req/s | 209 req/s |

**Shared key** — 94.4% of requests were correctly rate limited once the shared bucket exhausted its initial 100-token burst. The ~5.6% that got through matches the expected steady-state throughput (10 tokens/s × 60 s + 100 burst ≈ 700 requests).

**Per-VU key** — 100% of requests were allowed, confirming that each client's bucket is fully isolated. One client's traffic has no effect on another's quota.

p99 latency is slightly higher in per-VU mode (7.28 ms vs 5.55 ms) because allowed requests do more work — Redis write, response body — while 429s short-circuit early.

## Other Commands

```powershell
# Build a binary
go build -ldflags="-w -s" -o bin/gateway.exe ./cmd/gateway

# Tail gateway logs
docker compose -f deployments/docker-compose.yml logs -f gateway

# Stop the stack
docker compose -f deployments/docker-compose.yml down
```

## Stretch Goals

- [ ] JWT validation — extract `sub` claim as client ID
- [ ] Dynamic per-key limits — different tiers stored in Redis
- [ ] Circuit breaker — `sony/gobreaker` around the Redis call
- [ ] Distributed tracing — OpenTelemetry + Jaeger
- [ ] Terraform — AWS ECS Fargate + ElastiCache deployment
