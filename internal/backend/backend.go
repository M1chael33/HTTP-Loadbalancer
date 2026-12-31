// Package backend describes one upstream server and its live counters.
package backend

import (
	"fmt"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
)

// Backend is one upstream server. Every mutable field is atomic, so request
// goroutines and the health checker can read and update it without locks.
type Backend struct {
	URL   *url.URL
	Proxy *httputil.ReverseProxy

	alive       atomic.Bool
	activeConns atomic.Int64
	totalReqs   atomic.Uint64
	failures    atomic.Uint64
}

// New creates a backend for rawURL. It starts out marked alive so traffic can
// flow immediately; the health checker corrects that within a few intervals.
func New(rawURL string) (*Backend, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse backend url %q: %w", rawURL, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("backend url %q must be an absolute http(s) URL", rawURL)
	}

	b := &Backend{URL: u}
	b.Proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			pr.SetXForwarded() // X-Forwarded-For / -Host / -Proto
		},
	}
	b.alive.Store(true)
	return b, nil
}

func (b *Backend) String() string { return b.URL.String() }

func (b *Backend) IsAlive() bool { return b.alive.Load() }

// SetAlive stores the health flag and reports whether it actually changed.
func (b *Backend) SetAlive(alive bool) (changed bool) {
	return b.alive.Swap(alive) != alive
}

// Acquire records the start of a proxied request.
func (b *Backend) Acquire() {
	b.activeConns.Add(1)
	b.totalReqs.Add(1)
}

// Release records the end of a proxied request.
func (b *Backend) Release() { b.activeConns.Add(-1) }

func (b *Backend) ActiveConns() int64 { return b.activeConns.Load() }

// RecordFailure counts a request that could not reach this backend.
func (b *Backend) RecordFailure() { b.failures.Add(1) }

type Stats struct {
	URL               string `json:"url"`
	Alive             bool   `json:"alive"`
	ActiveConnections int64  `json:"active_connections"`
	TotalRequests     uint64 `json:"total_requests"`
	Failures          uint64 `json:"failures"`
}

func (b *Backend) Stats() Stats {
	return Stats{
		URL:               b.URL.String(),
		Alive:             b.alive.Load(),
		ActiveConnections: b.activeConns.Load(),
		TotalRequests:     b.totalReqs.Load(),
		Failures:          b.failures.Load(),
	}
}
