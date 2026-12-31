// Package balancer contains the routing strategies that pick a backend.
package balancer

import (
	"fmt"

	"loadbalancer/internal/backend"
)

// Strategy picks one backend from candidates. candidates is a read-only
// snapshot; Next returns nil only when it is empty. Implementations must be
// safe for concurrent use.
type Strategy interface {
	Name() string
	Next(candidates []*backend.Backend) *backend.Backend
}

const (
	RoundRobinName       = "round-robin"
	LeastConnectionsName = "least-connections"
)

// New returns the strategy with the given config name.
func New(name string) (Strategy, error) {
	switch name {
	case RoundRobinName:
		return &RoundRobin{}, nil
	case LeastConnectionsName:
		return &LeastConnections{}, nil
	default:
		return nil, fmt.Errorf("unknown strategy %q (want %q or %q)", name, RoundRobinName, LeastConnectionsName)
	}
}
