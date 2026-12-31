package balancer

import (
	"fmt"
	"testing"

	"loadbalancer/internal/backend"
)

func makeBackends(t *testing.T, n int) []*backend.Backend {
	t.Helper()
	bs := make([]*backend.Backend, n)
	for i := range bs {
		b, err := backend.New(fmt.Sprintf("http://127.0.0.1:%d", 9000+i))
		if err != nil {
			t.Fatal(err)
		}
		bs[i] = b
	}
	return bs
}

func TestRoundRobinSpreadsEvenly(t *testing.T) {
	bs := makeBackends(t, 3)
	rr := &RoundRobin{}
	counts := map[*backend.Backend]int{}
	for i := 0; i < 300; i++ {
		counts[rr.Next(bs)]++
	}
	for _, b := range bs {
		if counts[b] != 100 {
			t.Errorf("%s got %d requests, want 100", b, counts[b])
		}
	}
}

func TestRoundRobinOrder(t *testing.T) {
	bs := makeBackends(t, 3)
	rr := &RoundRobin{}
	for i := 0; i < 6; i++ {
		if got, want := rr.Next(bs), bs[i%3]; got != want {
			t.Fatalf("call %d: got %s, want %s", i, got, want)
		}
	}
}

func TestEmptyCandidates(t *testing.T) {
	for _, s := range []Strategy{&RoundRobin{}, &LeastConnections{}} {
		if b := s.Next(nil); b != nil {
			t.Errorf("%s: got %s from empty list, want nil", s.Name(), b)
		}
	}
}

func TestLeastConnectionsPicksFewest(t *testing.T) {
	bs := makeBackends(t, 3)
	bs[0].Acquire()
	bs[0].Acquire()
	bs[1].Acquire()
	// bs[2] has zero in flight.

	lc := &LeastConnections{}
	for i := 0; i < 10; i++ {
		if got := lc.Next(bs); got != bs[2] {
			t.Fatalf("got %s, want %s", got, bs[2])
		}
	}
}

func TestLeastConnectionsSpreadsTies(t *testing.T) {
	bs := makeBackends(t, 3)
	lc := &LeastConnections{}
	seen := map[*backend.Backend]bool{}
	for i := 0; i < 3; i++ {
		seen[lc.Next(bs)] = true
	}
	if len(seen) != 3 {
		t.Errorf("ties went to %d distinct backends, want 3", len(seen))
	}
}

func TestNewUnknownStrategy(t *testing.T) {
	if _, err := New("random"); err == nil {
		t.Fatal("expected an error for an unknown strategy")
	}
}
