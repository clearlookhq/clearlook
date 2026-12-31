package diagnosis

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The cost of a check. The PRD asked for 1,000 an hour within 10% of one core, 360 ms each, when a check
// read 8 pages. It reads 25 now: 1,000 an hour take 15%, 540 ms each, on pages far heavier than most.
// Run: LOAD=200 go test ./internal/diagnosis -run TestPublicCost -v
func TestPublicCost(t *testing.T) {
	n := 0
	fmt.Sscan(os.Getenv("LOAD"), &n)
	if n == 0 {
		t.Skip("set LOAD to a number of checks")
	}
	p, _, _ := newPublic(t)
	p.Loose, p.Hourly = true, 1<<30
	p.Check.Fetch.Slots = 12
	body := "<html><head><title>Ada's Bakery: fresh bread in Yaba</title><meta name=viewport content='width=device-width'></head><body><h1>Bread</h1>" + strings.Repeat(`<div class="card x"><a href="/p/1">Sourdough</a><p>Baked every morning in Yaba, and gone by ten.</p><img src="/a.jpg" alt="bread"></div>`, 2000) + "</body></html>"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sitemap.xml" {
			fmt.Fprint(w, "<urlset>")
			for i := 0; i < 400; i++ {
				fmt.Fprintf(w, "<url><loc>http://%s/p/%d</loc></url>", r.Host, i)
			}
			fmt.Fprint(w, "</urlset>")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, body)
	}))
	defer site.Close()
	p.origin = func(string) string { return site.URL }
	cpu := func() time.Duration {
		var u syscall.Rusage
		syscall.Getrusage(syscall.RUSAGE_SELF, &u)
		return time.Duration(u.Utime.Nano() + u.Stime.Nano())
	}
	var peak uint64
	c0, t0 := cpu(), time.Now()
	for i := 0; i < n; i++ {
		for p.start(context.Background(), fmt.Sprintf("s%d.dev", i), "1.1.1.1", "", false) != nil {
			time.Sleep(2 * time.Millisecond)
		}
		if i%10 == 0 {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			peak = max(peak, m.HeapInuse)
		}
	}
	for i := 0; i < n; i++ {
		if v := settle(t, p, fmt.Sprintf("s%d.dev", i)); v.State != "ok" {
			t.Fatal(v)
		}
	}
	each := (cpu() - c0) / time.Duration(n)
	t.Logf("%d checks of pages of %d KB: %v of CPU each (the pretend site included), heap %d MB, %v in all", n, len(body)>>10, each, peak>>20, time.Since(t0))
	if each > 540*time.Millisecond {
		t.Errorf("over the target of 540ms a check")
	}
}
