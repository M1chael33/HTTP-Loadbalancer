// Package admin serves the load balancer's stats on a separate port.
package admin

import (
	"encoding/json"
	"fmt"
	"net/http"

	"loadbalancer/internal/backend"
	"loadbalancer/internal/pool"
	"loadbalancer/internal/proxy"
)

type statsResponse struct {
	Strategy        string          `json:"strategy"`
	HealthyBackends int             `json:"healthy_backends"`
	TotalBackends   int             `json:"total_backends"`
	TotalRequests   uint64          `json:"total_requests"`
	FailedRequests  uint64          `json:"failed_requests"`
	Backends        []backend.Stats `json:"backends"`
}

// NewMux returns the admin API:
//
//	GET /stats    JSON counters for the load balancer and every backend
//	GET /healthz  200 while at least one backend is healthy, 503 otherwise
func NewMux(p *pool.Pool, h *proxy.Handler, strategy string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if len(p.Healthy()) == 0 {
			http.Error(w, "no healthy backends", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		hs := h.Stats()
		resp := statsResponse{
			Strategy:        strategy,
			HealthyBackends: len(p.Healthy()),
			TotalBackends:   len(p.All()),
			TotalRequests:   hs.TotalRequests,
			FailedRequests:  hs.FailedRequests,
			Backends:        []backend.Stats{},
		}
		for _, b := range p.All() {
			resp.Backends = append(resp.Backends, b.Stats())
		}

		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(resp)
	})
	return mux
}
