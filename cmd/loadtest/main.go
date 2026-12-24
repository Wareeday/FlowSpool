// Load-test only the local demo, verifying every job result.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type result struct {
	ID, State string
	Result    struct {
		Text     string
		Attempts int
	}
}

var client = http.Client{Timeout: 10 * time.Second}

func request(path string) (result, error) {
	var v result
	req, _ := http.NewRequest("GET", "http://127.0.0.1:8080"+path, nil)
	if path == "/hooks/support" {
		req, _ = http.NewRequest("POST", req.URL.String(), strings.NewReader(`{"text":"hello"}`))
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("API_TOKEN"))
	res, e := client.Do(req)
	if e != nil {
		return v, e
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return v, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return v, json.NewDecoder(res.Body).Decode(&v)
}
func run() error {
	v, e := request("/hooks/support")
	if e != nil {
		return e
	}
	for range 60 {
		time.Sleep(250 * time.Millisecond)
		job, e := request("/jobs/" + v.ID)
		if e != nil {
			return e
		}
		if job.State == "completed" && job.Result.Text == "Demo reply: hello" && job.Result.Attempts == 2 {
			return nil
		}
	}
	return fmt.Errorf("timeout or invalid response")
}
func main() {
	n := flag.Int("n", 100, "jobs")
	c := flag.Int("c", 10, "concurrency")
	flag.Parse()
	if *n < 1 || *c < 1 || *c > 32 || os.Getenv("API_TOKEN") == "" {
		log.Fatal("set API_TOKEN, n>0 and c=1..32")
	}
	start := time.Now()
	durations := make([]time.Duration, *n)
	var wg sync.WaitGroup
	slots := make(chan bool, *c)
	for i := range durations {
		slots <- true
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			s := time.Now()
			if e := run(); e != nil {
				log.Print(e)
				return
			}
			durations[i] = time.Since(s)
		}()
	}
	wg.Wait()
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	failed := 0
	for _, d := range durations {
		if d == 0 {
			failed++
		}
	}
	fmt.Printf("jobs=%d concurrency=%d failed=%d duration=%s\n", *n, *c, failed, time.Since(start))
	if failed > 0 {
		os.Exit(1)
	}
	fmt.Printf("p50=%s p95=%s\n", durations[(*n-1)/2], durations[(95**n+99)/100-1])
}
