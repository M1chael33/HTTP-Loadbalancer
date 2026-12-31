# HTTP Load Balancer

A small, dependency-free HTTP load balancer in Go (standard library only).
It spreads requests across several backend servers, stops using the ones that
are down, and brings them back once they recover.

```
                 +--------------------+
                 |   load balancer    |---> backend :8081
client --------->|       :8080        |---> backend :8082
                 |                    |---> backend :8083
you (stats) ---->|       :9090        |
                 +--------------------+
```

## Features

- **Strategies:** `round-robin` and `least-connections`
- **Active health checks:** every backend is polled on `health_check.path`; it
  is removed after `unhealthy_threshold` failed checks in a row and re-added
  after `healthy_threshold` passed checks in a row
- **Passive ejection:** a backend that refuses a connection is removed at once,
  then has to pass the health checks before it gets traffic again
- **Retries:** a `GET`/`HEAD` with no body is retried on a different backend (up
  to `max_retries` times) when its backend can't be reached. Other requests are
  never replayed
- **Lock-free routing:** the healthy set is a copy-on-write snapshot swapped in
  atomically, so request goroutines never take a lock
- **Admin API** on a separate port: `GET /stats` (JSON) and `GET /healthz`
- **Graceful shutdown** on Ctrl+C / SIGTERM: in-flight requests get up to 10s to finish
- Each response carries an `X-Backend` header naming the backend that served it

## Layout

```
cmd/lb        the load balancer
cmd/backend   a fake upstream server for experiments
cmd/loadgen   a concurrent load generator that reports the traffic split and latency
internal/
  backend     one upstream: URL, reverse proxy, atomic counters
  balancer    routing strategies
  config      JSON config loading, defaults, validation
  health      background health checker
  pool        all backends plus the healthy snapshot
  proxy       the front-door handler (selection, retries, ejection)
  admin       /stats and /healthz
```

## Quick start

You need [Go](https://go.dev/dl/) 1.22 or newer.

```sh
git clone https://github.com/M1chael33/HTTP-Loadbalancer.git
cd HTTP-Loadbalancer
```

Run each command in its own terminal:

```sh
go run ./cmd/backend -port 8081
go run ./cmd/backend -port 8082 -delay 200ms
go run ./cmd/backend -port 8083 -fail-rate 0.2

go run ./cmd/lb -config config.json
```

Then:

```sh
curl -i http://127.0.0.1:8080/hello          # look at X-Backend
go run ./cmd/loadgen -n 2000 -c 50           # traffic split + latency percentiles
curl http://127.0.0.1:9090/stats             # live counters
curl -X POST http://127.0.0.1:8082/health/toggle   # watch 8082 leave and rejoin the pool
```

Pass `-debug` to `cmd/lb` to log every failed health check.

### Windows: "An Application Control policy has blocked this file"

Smart App Control can block programs you have just compiled. If you have WSL,
build for Linux and run the programs there instead (PowerShell):

```powershell
$env:GOOS = "linux"
go build -o ./bin/ ./cmd/...
Remove-Item Env:GOOS

wsl ./bin/backend -port 8081     # each in its own terminal
wsl ./bin/backend -port 8082
wsl ./bin/lb
wsl curl -i http://127.0.0.1:8080/hello
```

Rebuild after every code change.

## Try breaking it

With two backends and the load balancer running:

1. **Failover:** stop one backend with Ctrl+C and keep sending requests. `GET`s
   still succeed because they are retried on the other backend.
2. **Recovery:** start it again. It rejoins after two passing health checks.
3. **Total outage:** stop both. You get a `502` when a backend was tried and
   could not be reached, then `503` once none are left in the pool.

## Configuration

`config.json` (every field except `backends` is optional; the defaults are shown):

```json
{
  "listen": ":8080",
  "admin_listen": ":9090",
  "strategy": "round-robin",
  "max_retries": 1,
  "backends": ["http://127.0.0.1:8081", "http://127.0.0.1:8082"],
  "health_check": {
    "path": "/health",
    "interval": "5s",
    "timeout": "2s",
    "unhealthy_threshold": 3,
    "healthy_threshold": 2
  }
}
```

Unknown fields, duplicate backends, bad durations and similar mistakes are
rejected at startup with a message naming the problem.

## Admin API

| Endpoint       | Response                                                         |
| -------------- | ---------------------------------------------------------------- |
| `GET /stats`   | Strategy, healthy/total backends, request counts, and per-backend alive flag, active connections, total requests and failures |
| `GET /healthz` | `200 ok` while at least one backend is healthy, otherwise `503`  |

## Tests

```sh
go test ./...
go test -race ./...   # needs cgo (CGO_ENABLED=1 and a C compiler)
```

`internal/admin` has an end-to-end test that wires the pool, proxy, health
checker and admin API together and drives real HTTP traffic through them.
