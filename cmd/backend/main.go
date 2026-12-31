// Command backend is a fake upstream server for trying out the load balancer.
//
//	go run ./cmd/backend -port 8081
//	go run ./cmd/backend -port 8082 -delay 200ms
//	go run ./cmd/backend -port 8083 -fail-rate 0.2
//
// POST /health/toggle flips its health endpoint between 200 and 503, so you
// can watch the load balancer remove and re-add it without killing it.
package main

import (
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"sync/atomic"
	"time"
)

func main() {
	port := flag.Int("port", 8081, "port to listen on")
	name := flag.String("name", "", "name shown in responses (default backend-<port>)")
	delay := flag.Duration("delay", 0, "time to wait before answering each request")
	failRate := flag.Float64("fail-rate", 0, "fraction of requests (0-1) answered with 500")
	flag.Parse()

	if *name == "" {
		*name = fmt.Sprintf("backend-%d", *port)
	}

	var healthy atomic.Bool
	healthy.Store(true)
	var served atomic.Uint64

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if !healthy.Load() {
			http.Error(w, "unhealthy", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})

	mux.HandleFunc("POST /health/toggle", func(w http.ResponseWriter, r *http.Request) {
		for {
			old := healthy.Load()
			if healthy.CompareAndSwap(old, !old) {
				log.Printf("%s: healthy=%v", *name, !old)
				fmt.Fprintf(w, "%s healthy=%v\n", *name, !old)
				return
			}
		}
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		n := served.Add(1)
		if *delay > 0 {
			select {
			case <-time.After(*delay):
			case <-r.Context().Done():
				return
			}
		}
		if *failRate > 0 && rand.Float64() < *failRate {
			http.Error(w, "simulated failure", http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, "%s handled %s %s (request #%d)\n", *name, r.Method, r.URL.Path, n)
	})

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("%s listening on %s", *name, addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
