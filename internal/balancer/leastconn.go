package balancer

import (
	"math"
	"sync/atomic"

	"loadbalancer/internal/backend"
)

// LeastConnections picks the candidate with the fewest in-flight requests.
//
// The scan starts at a rotating offset so ties are spread across backends
// instead of always going to the first one. Picking and incrementing are two
// separate steps, so two simultaneous requests can choose the same backend;
// that small imprecision is the usual trade for staying lock-free.
type LeastConnections struct {
	offset atomic.Uint64
}

func (l *LeastConnections) Name() string { return LeastConnectionsName }

func (l *LeastConnections) Next(candidates []*backend.Backend) *backend.Backend {
	n := len(candidates)
	if n == 0 {
		return nil
	}
	start := int(l.offset.Add(1) % uint64(n))

	var best *backend.Backend
	bestConns := int64(math.MaxInt64)
	for i := 0; i < n; i++ {
		b := candidates[(start+i)%n]
		if c := b.ActiveConns(); c < bestConns {
			best, bestConns = b, c
		}
	}
	return best
}
