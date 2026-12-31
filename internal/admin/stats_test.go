package admin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"loadbalancer/internal/backend"
	"loadbalancer/internal/balancer"
	"loadbalancer/internal/health"
	"loadbalancer/internal/pool"
	"loadbalancer/internal/proxy"
)

var quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))

func getStats(t *testing.T, mux http.Handler) statsResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/stats status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var s statsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		t.Fatalf("decode /stats: %v\n%s", err, rec.Body)
	}
	return s
}

func healthzCode(mux http.Handler) int {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	return rec.Code
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", what)
}

// TestEndToEnd wires the pool, proxy, health checker and admin API together
// the same way cmd/lb does, and drives real HTTP traffic through them.
func TestEndToEnd(t *testing.T) {
	var bHealthy atomic.Bool
	bHealthy.Store(true)
	newSrv := func(name string, healthy *atomic.Bool) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/health" {
				if healthy != nil && !healthy.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
				return
			}
			io.WriteString(w, name)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	a, b := newSrv("a", nil), newSrv("b", &bHealthy)

	ba, _ := backend.New(a.URL)
	bb, _ := backend.New(b.URL)
	p := pool.New([]*backend.Backend{ba, bb})
	h := proxy.New(p, &balancer.RoundRobin{}, 1, quietLog)
	mux := NewMux(p, h, balancer.RoundRobinName)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go health.New(p, health.Config{
		Path: "/health", Interval: 10 * time.Millisecond, Timeout: time.Second,
		UnhealthyThreshold: 1, HealthyThreshold: 1,
	}, quietLog).Run(ctx)

	front := httptest.NewServer(h)
	defer front.Close()

	get := func() string {
		resp, err := http.Get(front.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}

	seen := map[string]int{}
	for i := 0; i < 10; i++ {
		seen[get()]++
	}
	if seen["a"] != 5 || seen["b"] != 5 {
		t.Fatalf("distribution %v, want 5/5", seen)
	}

	s := getStats(t, mux)
	if s.Strategy != "round-robin" || s.TotalBackends != 2 || s.HealthyBackends != 2 || s.TotalRequests != 10 {
		t.Fatalf("stats = %+v", s)
	}

	// b fails its health checks: all traffic should move to a.
	bHealthy.Store(false)
	waitFor(t, "b removed", func() bool { return len(p.Healthy()) == 1 })
	for i := 0; i < 4; i++ {
		if got := get(); got != "a" {
			t.Fatalf("got %q while b is down, want a", got)
		}
	}
	if s := getStats(t, mux); s.HealthyBackends != 1 || s.Backends[1].Alive {
		t.Fatalf("stats after b down = %+v", s)
	}
	if code := healthzCode(mux); code != http.StatusOK {
		t.Fatalf("/healthz = %d with one backend up, want 200", code)
	}

	bHealthy.Store(true)
	waitFor(t, "b restored", func() bool { return len(p.Healthy()) == 2 })
}

func TestHealthzWithNoBackends(t *testing.T) {
	b, _ := backend.New("http://127.0.0.1:1")
	p := pool.New([]*backend.Backend{b})
	mux := NewMux(p, proxy.New(p, &balancer.RoundRobin{}, 0, quietLog), "round-robin")

	if code := healthzCode(mux); code != http.StatusOK {
		t.Fatalf("/healthz = %d, want 200", code)
	}
	p.SetHealth(b, false)
	if code := healthzCode(mux); code != http.StatusServiceUnavailable {
		t.Fatalf("/healthz = %d, want 503", code)
	}
	if s := getStats(t, mux); s.HealthyBackends != 0 || len(s.Backends) != 1 {
		t.Fatalf("stats = %+v", s)
	}
}
