package links

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// DL-17 load (P5): a burst of 1,000 redirects a second, answered from memory, p95 under 50 ms.
// Off by default. CLEARLOOK_LOAD=1 runs it in process; add CLEARLOOK_LOAD_URL (and
// CLEARLOOK_LOAD_HOST for a link domain) to aim it at a running server instead:
//
//	CLEARLOOK_LOAD=1 CLEARLOOK_LOAD_URL=http://127.0.0.1:8211/drop CLEARLOOK_LOAD_HOST=tandem.localhost \
//	  go test ./internal/links -run TestLoad -v
func TestLoad(t *testing.T) {
	if os.Getenv("CLEARLOOK_LOAD") == "" {
		t.Skip("set CLEARLOOK_LOAD=1")
	}
	rate, _ := strconv.Atoi(os.Getenv("CLEARLOOK_LOAD_RATE"))
	if rate <= 0 {
		rate = 1000
	}
	secs, _ := strconv.Atoi(os.Getenv("CLEARLOOK_LOAD_SECONDS"))
	if secs <= 0 {
		secs = 10
	}
	target, host := os.Getenv("CLEARLOOK_LOAD_URL"), os.Getenv("CLEARLOOK_LOAD_HOST")
	if target == "" {
		e := appSetup(t)
		app := e.makeApp()
		e.makeAppLink(app, ``)
		srv := httptest.NewServer(e.s.Redirect(http.NotFoundHandler()))
		defer srv.Close()
		target, host = srv.URL+"/shoes", "go.shop.example"
		go func() { // the click writer, as the server runs it
			for range e.s.clicks {
			}
		}()
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{MaxIdleConnsPerHost: 512, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}}
	agents := []string{android, iphone, desktop, insta}
	var mu sync.Mutex
	var lat []time.Duration
	var errs, bad atomic.Int64
	var wg sync.WaitGroup
	tick := time.NewTicker(time.Second / time.Duration(rate))
	defer tick.Stop()
	end := time.Now().Add(time.Duration(secs) * time.Second)
	var ms0 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	for i := 0; time.Now().Before(end); i++ {
		<-tick.C
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req, _ := http.NewRequest("GET", target, nil)
			if host != "" {
				req.Host = host
			}
			req.Header.Set("User-Agent", agents[i%len(agents)])
			start := time.Now()
			res, err := client.Do(req)
			d := time.Since(start)
			if err != nil {
				errs.Add(1)
				return
			}
			res.Body.Close()
			if res.StatusCode >= 400 {
				bad.Add(1)
			}
			mu.Lock()
			lat = append(lat, d)
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	pct := func(p float64) time.Duration {
		if len(lat) == 0 {
			return 0
		}
		return lat[min(len(lat)-1, int(float64(len(lat))*p))]
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	report := fmt.Sprintf("%d requests in %ds at %d/s: p50 %v, p95 %v, p99 %v, max %v; %d errors, %d 4xx/5xx", len(lat), secs, rate, pct(.5), pct(.95), pct(.99), pct(1), errs.Load(), bad.Load())
	if os.Getenv("CLEARLOOK_LOAD_URL") == "" {
		report += fmt.Sprintf("; in-process heap %d MB", ms.HeapInuse>>20)
	}
	t.Log(report)
	if pct(.95) > 50*time.Millisecond || errs.Load() > 0 || bad.Load() > 0 {
		t.Fatal("over budget: p95 must stay under 50 ms with no errors")
	}
}
