package backend

import "testing"

func TestNewRejectsBadURLs(t *testing.T) {
	for _, raw := range []string{"", "127.0.0.1:8081", "ftp://host", "http://", "://bad"} {
		if _, err := New(raw); err == nil {
			t.Errorf("New(%q): expected an error", raw)
		}
	}
}

func TestNewStartsAlive(t *testing.T) {
	b, err := New("http://127.0.0.1:8081")
	if err != nil {
		t.Fatal(err)
	}
	if !b.IsAlive() {
		t.Fatal("new backend should start alive")
	}
	if b.String() != "http://127.0.0.1:8081" {
		t.Errorf("String() = %q", b.String())
	}
}

func TestSetAliveReportsChange(t *testing.T) {
	b, _ := New("http://127.0.0.1:8081")
	if b.SetAlive(true) {
		t.Error("SetAlive(true) on alive backend reported a change")
	}
	if !b.SetAlive(false) {
		t.Error("SetAlive(false) on alive backend reported no change")
	}
	if b.IsAlive() {
		t.Error("backend still alive after SetAlive(false)")
	}
}

func TestCounters(t *testing.T) {
	b, _ := New("http://127.0.0.1:8081")
	b.Acquire()
	b.Acquire()
	b.Release()
	b.RecordFailure()

	s := b.Stats()
	if s.ActiveConnections != 1 || s.TotalRequests != 2 || s.Failures != 1 || !s.Alive {
		t.Fatalf("stats = %+v", s)
	}
}
