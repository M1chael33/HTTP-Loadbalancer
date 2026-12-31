package balancer

import (
	"sync/atomic"

	"loadbalancer/internal/backend"
)

// RoundRobin hands requests to each candidate in turn.
type RoundRobin struct {
	counter atomic.Uint64
}

func (r *RoundRobin) Name() string { return RoundRobinName }

func (r *RoundRobin) Next(candidates []*backend.Backend) *backend.Backend {
	if len(candidates) == 0 {
		return nil
	}
	n := r.counter.Add(1) - 1
	return candidates[n%uint64(len(candidates))]
}
