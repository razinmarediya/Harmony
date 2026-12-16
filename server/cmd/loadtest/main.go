// Command loadtest is a minimal, dependency-free HTTP load generator used to
// produce the throughput/latency numbers in the README. It fires -n GET
// requests at -url from -c concurrent workers and reports requests/sec and
// latency percentiles (same idea as `hey -n N -c C URL`).
//
//	go run ./cmd/loadtest -url "http://localhost:8080/similar?track_id=<ID>&k=10" -n 5000 -c 50
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	url := flag.String("url", "", "URL to request (required)")
	n := flag.Int("n", 5000, "total number of requests")
	c := flag.Int("c", 50, "number of concurrent workers")
	flag.Parse()
	if *url == "" || *n <= 0 || *c <= 0 {
		flag.Usage()
		os.Exit(2)
	}

	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{MaxIdleConnsPerHost: *c},
	}

	latencies := make([]time.Duration, *n)
	var next, failures int64 = -1, 0
	var wg sync.WaitGroup

	start := time.Now()
	for w := 0; w < *c; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := atomic.AddInt64(&next, 1)
				if i >= int64(*n) {
					return
				}
				t0 := time.Now()
				resp, err := client.Get(*url)
				if err == nil {
					io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						err = fmt.Errorf("status %d", resp.StatusCode)
					}
				}
				latencies[i] = time.Since(t0)
				if err != nil {
					atomic.AddInt64(&failures, 1)
				}
			}
		}()
	}
	wg.Wait()
	total := time.Since(start)

	sort.Slice(latencies, func(a, b int) bool { return latencies[a] < latencies[b] })
	pct := func(p float64) time.Duration { return latencies[int(p*float64(len(latencies)-1))] }
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

	fmt.Printf("requests:     %d (%d failed)\n", *n, failures)
	fmt.Printf("concurrency:  %d\n", *c)
	fmt.Printf("total time:   %.2fs\n", total.Seconds())
	fmt.Printf("requests/sec: %.2f\n", float64(*n)/total.Seconds())
	fmt.Printf("latency p50:  %.1fms\n", ms(pct(0.50)))
	fmt.Printf("latency p95:  %.1fms\n", ms(pct(0.95)))
	fmt.Printf("latency p99:  %.1fms\n", ms(pct(0.99)))
	if failures > 0 {
		os.Exit(1)
	}
}
