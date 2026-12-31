package pool

import (
	"fmt"
	"sync"
	"testing"

	"loadbalancer/internal/backend"
)

func newPool(t *testing.T, n int) (*Pool, []*backend.Backend) {
	t.Helper()
	bs := make([]*backend.Backend, n)
	for i := range bs {
		b, err := backend.New(fmt.Sprintf("http://127.0.0.1:%d", 9000+i))
		if err != nil {
			t.Fatal(err)
		}
		bs[i] = b
	}
	return New(bs), bs
}

func TestSetHealthRemovesAndRestores(t *testing.T) {
	p, bs := newPool(t, 3)
	if got := len(p.Healthy()); got != 3 {
		t.Fatalf("start: %d healthy, want 3", got)
	}

	if !p.SetHealth(bs[1], false) {
		t.Fatal("SetHealth(false) reported no change")
	}
	if p.SetHealth(bs[1], false) {
		t.Fatal("second SetHealth(false) reported a change")
	}
	h := p.Healthy()
	if len(h) != 2 || h[0] != bs[0] || h[1] != bs[2] {
		t.Fatalf("after removal: %v", h)
	}

	p.SetHealth(bs[1], true)
	if got := len(p.Healthy()); got != 3 {
		t.Fatalf("after restore: %d healthy, want 3", got)
	}
}

func TestSnapshotIsImmutable(t *testing.T) {
	p, bs := newPool(t, 3)
	snap := p.Healthy()
	p.SetHealth(bs[0], false)
	if len(snap) != 3 || snap[0] != bs[0] {
		t.Fatal("an earlier snapshot changed after a health update")
	}
}

// Run with -race to check readers and writers don't conflict.
func TestConcurrentReadsAndUpdates(t *testing.T) {
	p, bs := newPool(t, 4)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				p.SetHealth(bs[i%len(bs)], i%2 == 0)
			}
		}()
	}
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				for _, b := range p.Healthy() {
					_ = b.URL.Host
				}
			}
		}()
	}
	wg.Wait()

	// After the dust settles the snapshot must match the flags exactly.
	want := 0
	for _, b := range bs {
		if b.IsAlive() {
			want++
		}
	}
	if got := len(p.Healthy()); got != want {
		t.Fatalf("snapshot has %d backends, flags say %d", got, want)
	}
}
