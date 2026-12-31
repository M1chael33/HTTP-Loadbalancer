// Command loadgen sends many concurrent requests to the load balancer and
// reports how they were spread across backends.
//
//	go run ./cmd/loadgen -n 2000 -c 50
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

type result struct {
	backend string
	status  int
	err     error
	latency time.Duration
}

func main() {
	target := flag.String("url", "http://127.0.0.1:8080/", "URL to send requests to")
	total := flag.Int("n", 1000, "total number of requests")
	conc := flag.Int("c", 50, "number of concurrent workers")
	flag.Parse()

	if *total < 1 || *conc < 1 {
		fmt.Fprintln(os.Stderr, "-n and -c must be >= 1")
		os.Exit(2)
	}

	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{MaxIdleConnsPerHost: *conc},
	}

	jobs := make(chan struct{})
	results := make(chan result, *total)
	var wg sync.WaitGroup

	start := time.Now()
	for i := 0; i < *conc; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				results <- send(client, *target)
			}
		}()
	}
	for i := 0; i < *total; i++ {
		jobs <- struct{}{}
	}
	close(jobs)
	wg.Wait()
	close(results)
	elapsed := time.Since(start)

	byBackend := map[string]int{}
	byStatus := map[string]int{}
	var latencies []time.Duration
	var firstErr error
	for r := range results {
		latencies = append(latencies, r.latency)
		if r.err != nil {
			byStatus["error"]++
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		byStatus[fmt.Sprint(r.status)]++
		name := r.backend
		if name == "" {
			name = "(none)"
		}
		byBackend[name]++
	}

	fmt.Printf("%d requests in %v (%.0f req/s), concurrency %d\n\n",
		*total, elapsed.Round(time.Millisecond), float64(*total)/elapsed.Seconds(), *conc)
	printCounts("By backend (X-Backend header)", byBackend, *total)
	printCounts("By status", byStatus, *total)
	if firstErr != nil {
		fmt.Printf("First error: %v\n\n", firstErr)
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	fmt.Println("Latency")
	for _, p := range []float64{0.50, 0.95, 0.99} {
		fmt.Printf("  p%-3.0f %v\n", p*100, percentile(latencies, p).Round(time.Microsecond))
	}
	fmt.Printf("  max  %v\n", latencies[len(latencies)-1].Round(time.Microsecond))
}

func send(client *http.Client, url string) result {
	start := time.Now()
	resp, err := client.Get(url)
	if err != nil {
		return result{err: err, latency: time.Since(start)}
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return result{
		backend: resp.Header.Get("X-Backend"),
		status:  resp.StatusCode,
		latency: time.Since(start),
	}
}

func printCounts(title string, counts map[string]int, total int) {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Println(title)
	for _, k := range keys {
		fmt.Printf("  %-22s %6d  (%5.1f%%)\n", k, counts[k], 100*float64(counts[k])/float64(total))
	}
	fmt.Println()
}

func percentile(sorted []time.Duration, p float64) time.Duration {
	idx := int(p * float64(len(sorted)-1))
	return sorted[idx]
}
