package health

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"loadbalancer/internal/backend"
	"loadbalancer/internal/pool"
)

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

func TestBackendRemovedAndRestored(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" || !healthy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	b, err := backend.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	p := pool.New([]*backend.Backend{b})

	c := New(p, Config{
		Path:               "/health",
		Interval:           10 * time.Millisecond,
		Timeout:            time.Second,
		UnhealthyThreshold: 2,
		HealthyThreshold:   2,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()

	healthy.Store(false)
	waitFor(t, "backend removed", func() bool { return len(p.Healthy()) == 0 })

	healthy.Store(true)
	waitFor(t, "backend restored", func() bool { return len(p.Healthy()) == 1 })

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestPassivelyEjectedBackendNeedsHealthyChecks(t *testing.T) {
	var checks atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checks.Add(1)
	}))
	defer srv.Close()

	b, _ := backend.New(srv.URL)
	p := pool.New([]*backend.Backend{b})
	p.SetHealth(b, false) // as the proxy would after a connection error

	c := New(p, Config{
		Path: "/health", Interval: 10 * time.Millisecond, Timeout: time.Second,
		UnhealthyThreshold: 1, HealthyThreshold: 3,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)

	waitFor(t, "backend restored", func() bool { return b.IsAlive() })
	if n := checks.Load(); n < 3 {
		t.Fatalf("restored after %d checks, want at least 3", n)
	}
}
