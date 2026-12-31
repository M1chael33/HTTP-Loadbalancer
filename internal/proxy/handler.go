// Package proxy is the load balancer's front door: it picks a backend for each
// request, forwards it, and retries on another backend when one can't be reached.
package proxy

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"loadbalancer/internal/backend"
	"loadbalancer/internal/balancer"
	"loadbalancer/internal/pool"
)

// attempt carries the error from ReverseProxy's ErrorHandler back to ServeHTTP.
// ErrorHandler only runs when the backend could not be reached (nothing has
// been written to the client yet), so a non-nil err means it is safe to retry.
type attempt struct{ err error }

type attemptKey struct{}

type Handler struct {
	pool       *pool.Pool
	strategy   balancer.Strategy
	maxRetries int
	log        *slog.Logger

	totalReqs  atomic.Uint64
	failedReqs atomic.Uint64
}

// New wires every backend's ReverseProxy to a shared transport and to the
// handler's error handling. Call it before serving any traffic.
func New(p *pool.Pool, s balancer.Strategy, maxRetries int, log *slog.Logger) *Handler {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   3 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	for _, b := range p.All() {
		b.Proxy.Transport = transport
		b.Proxy.ErrorHandler = errorHandler
	}
	return &Handler{pool: p, strategy: s, maxRetries: maxRetries, log: log}
}

func errorHandler(w http.ResponseWriter, r *http.Request, err error) {
	if a, ok := r.Context().Value(attemptKey{}).(*attempt); ok {
		a.err = err
		return
	}
	w.WriteHeader(http.StatusBadGateway)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.totalReqs.Add(1)

	// One snapshot for the whole request: a consistent view of the pool.
	healthy := h.pool.Healthy()

	attempts := 1
	if canRetry(r) {
		attempts += h.maxRetries
	}

	var tried []*backend.Backend
	for i := 0; i < attempts; i++ {
		candidates := without(healthy, tried)
		b := h.strategy.Next(candidates)
		if b == nil {
			break
		}
		tried = append(tried, b)

		err := h.forward(w, r, b)
		if err == nil {
			return
		}
		if r.Context().Err() != nil {
			// The client went away; that's not the backend's fault.
			return
		}

		b.RecordFailure()
		if h.pool.SetHealth(b, false) {
			h.log.Warn("backend unreachable, removed from pool", "backend", b, "err", err)
		}
	}

	h.failedReqs.Add(1)
	w.Header().Del("X-Backend")
	if len(tried) == 0 {
		http.Error(w, "no healthy backends available", http.StatusServiceUnavailable)
		return
	}
	http.Error(w, "bad gateway: backend unreachable", http.StatusBadGateway)
}

// forward proxies r to b and returns the connection error, if any.
func (h *Handler) forward(w http.ResponseWriter, r *http.Request, b *backend.Backend) error {
	a := &attempt{}
	ctx := context.WithValue(r.Context(), attemptKey{}, a)

	b.Acquire()
	defer b.Release()

	w.Header().Set("X-Backend", b.URL.Host)
	b.Proxy.ServeHTTP(w, r.WithContext(ctx))
	return a.err
}

// canRetry reports whether r can safely be sent a second time: an idempotent
// method with no body, so nothing has been consumed by the failed attempt.
func canRetry(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.ContentLength == 0
}

// without returns list minus the entries in skip, without modifying list.
func without(list, skip []*backend.Backend) []*backend.Backend {
	if len(skip) == 0 {
		return list
	}
	out := make([]*backend.Backend, 0, len(list))
outer:
	for _, b := range list {
		for _, s := range skip {
			if b == s {
				continue outer
			}
		}
		out = append(out, b)
	}
	return out
}

type Stats struct {
	TotalRequests  uint64 `json:"total_requests"`
	FailedRequests uint64 `json:"failed_requests"`
}

func (h *Handler) Stats() Stats {
	return Stats{
		TotalRequests:  h.totalReqs.Load(),
		FailedRequests: h.failedReqs.Load(),
	}
}
