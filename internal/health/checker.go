// Package health runs active background health checks against every backend.
package health

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"loadbalancer/internal/backend"
	"loadbalancer/internal/pool"
)

type Config struct {
	Path               string
	Interval           time.Duration
	Timeout            time.Duration
	UnhealthyThreshold int // failed checks in a row before marking down
	HealthyThreshold   int // passed checks in a row before marking up
}

type Checker struct {
	pool   *pool.Pool
	cfg    Config
	client *http.Client
	log    *slog.Logger
}

func New(p *pool.Pool, cfg Config, log *slog.Logger) *Checker {
	return &Checker{
		pool: p,
		cfg:  cfg,
		// Per-check timeouts come from the request context, not the client.
		client: &http.Client{},
		log:    log,
	}
}

// Run checks every backend until ctx is cancelled. It blocks; start it in its
// own goroutine.
func (c *Checker) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, b := range c.pool.All() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.watch(ctx, b)
		}()
	}
	wg.Wait()
}

// watch checks one backend: once immediately, then every Interval.
//
// Failures are only counted while the backend is up, and successes only while
// it is down. That also covers backends the proxy marked down on its own after
// a connection error: they still need HealthyThreshold good checks to return.
func (c *Checker) watch(ctx context.Context, b *backend.Backend) {
	ticker := time.NewTicker(c.cfg.Interval)
	defer ticker.Stop()

	var fails, oks int
	for {
		ok := c.probe(ctx, b)
		if ctx.Err() != nil {
			return
		}

		if ok {
			fails = 0
			if !b.IsAlive() {
				oks++
				if oks >= c.cfg.HealthyThreshold {
					oks = 0
					if c.pool.SetHealth(b, true) {
						c.log.Info("backend is healthy again, added to pool", "backend", b)
					}
				}
			}
		} else {
			oks = 0
			if b.IsAlive() {
				fails++
				if fails >= c.cfg.UnhealthyThreshold {
					fails = 0
					if c.pool.SetHealth(b, false) {
						c.log.Warn("backend failed health checks, removed from pool", "backend", b)
					}
				}
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// probe sends one GET to the backend's health path. Any 2xx counts as healthy.
func (c *Checker) probe(ctx context.Context, b *backend.Backend) bool {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.URL.JoinPath(c.cfg.Path).String(), nil)
	if err != nil {
		c.log.Error("build health request", "backend", b, "err", err)
		return false
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.log.Debug("health check failed", "backend", b, "err", err)
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)) // lets the connection be reused

	healthy := resp.StatusCode >= 200 && resp.StatusCode < 300
	if !healthy {
		c.log.Debug("health check failed", "backend", b, "status", resp.StatusCode)
	}
	return healthy
}
