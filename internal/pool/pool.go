// Package pool holds the set of backends and a lock-free snapshot of the
// healthy ones.
//
// The healthy list is copy-on-write: it is never modified in place. When a
// backend's health changes, a brand-new slice is built and swapped in with a
// single atomic store. A request loads the pointer once and keeps using that
// slice, so it always sees a consistent view even while health checks run.
package pool

import (
	"sync"
	"sync/atomic"

	"loadbalancer/internal/backend"
)

type Pool struct {
	all     []*backend.Backend // fixed after New; safe to read concurrently
	healthy atomic.Pointer[[]*backend.Backend]
	mu      sync.Mutex // serialises rebuilds only; readers never take it
}

func New(backends []*backend.Backend) *Pool {
	p := &Pool{all: backends}
	p.rebuild()
	return p
}

// All returns every configured backend, healthy or not. Do not modify it.
func (p *Pool) All() []*backend.Backend { return p.all }

// Healthy returns the current snapshot of healthy backends. The slice is
// immutable: callers may hold on to it but must not modify it.
func (p *Pool) Healthy() []*backend.Backend { return *p.healthy.Load() }

// SetHealth marks b alive or dead and, if that changed anything, publishes a
// new healthy snapshot. It reports whether the state changed.
func (p *Pool) SetHealth(b *backend.Backend, alive bool) bool {
	if !b.SetAlive(alive) {
		return false
	}
	p.rebuild()
	return true
}

// rebuild reads every backend's current flag, so whichever rebuild runs last
// reflects the latest state even when two health changes race.
func (p *Pool) rebuild() {
	p.mu.Lock()
	defer p.mu.Unlock()

	healthy := make([]*backend.Backend, 0, len(p.all))
	for _, b := range p.all {
		if b.IsAlive() {
			healthy = append(healthy, b)
		}
	}
	p.healthy.Store(&healthy)
}
