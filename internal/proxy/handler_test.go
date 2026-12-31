package proxy

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"loadbalancer/internal/backend"
	"loadbalancer/internal/balancer"
	"loadbalancer/internal/pool"
)

var quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))

func okServer(t *testing.T, name string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, name)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// deadURL returns the address of a server that has already been shut down.
func deadURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	u := srv.URL
	srv.Close()
	return u
}

func setup(t *testing.T, urls ...string) (*Handler, *pool.Pool) {
	t.Helper()
	var bs []*backend.Backend
	for _, u := range urls {
		b, err := backend.New(u)
		if err != nil {
			t.Fatal(err)
		}
		bs = append(bs, b)
	}
	p := pool.New(bs)
	return New(p, &balancer.RoundRobin{}, 1, quietLog), p
}

func do(h http.Handler, method string, body io.Reader) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, "/", body))
	return rec
}

func TestRoutesAcrossBackends(t *testing.T) {
	a, b := okServer(t, "a"), okServer(t, "b")
	h, _ := setup(t, a.URL, b.URL)

	var got []string
	for i := 0; i < 4; i++ {
		rec := do(h, http.MethodGet, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
		got = append(got, rec.Body.String())
	}
	if strings.Join(got, "") != "abab" {
		t.Fatalf("got %v, want round-robin a,b,a,b", got)
	}
}

func TestRetriesAndEjectsDeadBackend(t *testing.T) {
	dead := deadURL(t)
	live := okServer(t, "live")
	h, p := setup(t, dead, live.URL)

	// Round-robin sends the first request to the dead backend; it must be
	// retried on the live one transparently.
	rec := do(h, http.MethodGet, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "live" {
		t.Fatalf("got %d %q, want 200 \"live\"", rec.Code, rec.Body.String())
	}
	if hb := rec.Header().Get("X-Backend"); !strings.Contains(live.URL, hb) {
		t.Errorf("X-Backend = %q, want live backend", hb)
	}
	if got := len(p.Healthy()); got != 1 {
		t.Fatalf("%d healthy backends, want 1 (dead one ejected)", got)
	}
	if f := p.All()[0].Stats().Failures; f != 1 {
		t.Errorf("dead backend failures = %d, want 1", f)
	}
}

func TestPostIsNotRetried(t *testing.T) {
	dead := deadURL(t)
	live := okServer(t, "live")
	h, _ := setup(t, dead, live.URL)

	rec := do(h, http.MethodPost, strings.NewReader("payload"))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("got %d, want 502 (POST with a body must not be replayed)", rec.Code)
	}
}

func TestNoHealthyBackends(t *testing.T) {
	h, p := setup(t, deadURL(t), deadURL(t))

	if rec := do(h, http.MethodGet, nil); rec.Code != http.StatusBadGateway {
		t.Fatalf("first request: got %d, want 502", rec.Code)
	}
	if got := len(p.Healthy()); got != 0 {
		t.Fatalf("%d healthy, want 0", got)
	}
	if rec := do(h, http.MethodGet, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("second request: got %d, want 503", rec.Code)
	}
	if s := h.Stats(); s.TotalRequests != 2 || s.FailedRequests != 2 {
		t.Errorf("stats = %+v, want 2 total / 2 failed", s)
	}
}

func TestActiveConnsReturnToZero(t *testing.T) {
	a := okServer(t, "a")
	h, p := setup(t, a.URL)
	for i := 0; i < 5; i++ {
		do(h, http.MethodGet, nil)
	}
	s := p.All()[0].Stats()
	if s.ActiveConnections != 0 || s.TotalRequests != 5 {
		t.Fatalf("stats = %+v, want 0 active / 5 total", s)
	}
}
