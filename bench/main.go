// Command bench measures a running platform against PRD 32.16 (targets, not promises).
//
//	go run ./bench -events 1000000 -key pk_live_… -session <cookie> -pid <server pid>
//
// It sends a generated dataset through the real capture endpoint (fixed seed, 13 months, Zipf pages,
// 2% identify, a signup → activation path for funnels), then times the dashboard questions and samples
// the server's resident memory throughout. The report is JSON on stdout and a table on stderr.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	base     = flag.String("url", "http://127.0.0.1:8000", "the platform's address")
	key      = flag.String("key", "", "project write key (pk_live_…)")
	session  = flag.String("session", "", "pp_session cookie of a signed-in user, for the query tests")
	project  = flag.Int("project", 1, "project id")
	events   = flag.Int("events", 100000, "events to send")
	months   = flag.Int("months", 13, "how far back the dataset reaches")
	workers  = flag.Int("workers", 8, "concurrent senders")
	batch    = flag.Int("batch", 500, "events per request (at most 1000)")
	seed     = flag.Uint64("seed", 32016, "dataset seed (fixed, so runs compare)")
	pid      = flag.Int("pid", 0, "server process id, for memory samples")
	runs     = flag.Int("runs", 20, "times each question is asked")
	skipLoad = flag.Bool("skip-load", false, "only run the query tests")
	idleFor  = flag.Duration("idle", 10*time.Second, "how long to sample idle memory before loading")
	rate     = flag.Int("rate", 0, "steady events per second instead of as fast as possible (with -for)")
	runFor   = flag.Duration("for", 2*time.Minute, "how long a steady -rate run lasts")
)

/* ── memory ── */

// rss tracks resident memory two ways: RSS (what ps shows; includes the binary's code pages, which
// are file-backed, shared and droppable) and owned (anonymous memory on Linux: what the process
// itself allocated). The PRD's targets are about the second; both are reported.
type rss struct {
	mu        sync.Mutex
	max, last float64
	ownedMax  float64
}

// owned reads RssAnon from /proc on Linux; elsewhere it is 0 (not measured).
func owned(p int) float64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "RssAnon:") {
			f := strings.Fields(line)
			kb, _ := strconv.ParseFloat(f[1], 64)
			return kb / 1024
		}
	}
	return 0
}

func sampleRSS(p int) float64 {
	if p == 0 {
		return 0
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(p)).Output()
	if err != nil {
		return 0
	}
	kb, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return kb / 1024
}

func (m *rss) watch(stop <-chan struct{}) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			v, o := sampleRSS(*pid), owned(*pid)
			m.mu.Lock()
			m.last = v
			m.max = math.Max(m.max, v)
			m.ownedMax = math.Max(m.ownedMax, o)
			m.mu.Unlock()
		}
	}
}

func (m *rss) reset() { m.mu.Lock(); m.max = m.last; m.ownedMax = 0; m.mu.Unlock() }
func (m *rss) ownedPeak() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ownedMax
}

// mem prints both figures
func (m *rss) mem() string {
	if o := m.ownedPeak(); o > 0 {
		return fmt.Sprintf("%6.1f MB owned, %6.1f MB RSS", o, m.peak())
	}
	return fmt.Sprintf("%6.1f MB RSS", m.peak())
}
func (m *rss) peak() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.max
}

/* ── the dataset ── */

type gen struct {
	r     *rand.Rand
	zipf  *rand.Zipf
	start time.Time
	span  time.Duration
}

var (
	referrers = []string{"", "", "", "https://www.google.com/", "https://news.ycombinator.com/", "https://twitter.com/", "https://www.reddit.com/r/selfhosted/", "https://github.com/", "https://duckduckgo.com/"}
	countries = []string{"US", "US", "US", "GB", "DE", "NG", "IN", "FR", "CA", "BR", "NL", "KE", "JP"}
	agents    = []string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
		"Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0",
	}
	funnel = []string{"signup_started", "signup_completed", "project_created", "first_event_seen", "invite_sent"}
)

func newGen(worker int) *gen {
	r := rand.New(rand.NewPCG(*seed, uint64(worker)))
	span := time.Duration(*months) * 30 * 24 * time.Hour
	return &gen{r: r, zipf: rand.NewZipf(r, 1.2, 1, 9999), start: time.Now().Add(-span), span: span}
}

func uuidv4(r *rand.Rand) string {
	b := make([]byte, 16)
	for i := range b {
		b[i] = byte(r.IntN(256))
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// visit: one person's session, 1 to 12 events, a few of them identified and going down the funnel.
func (g *gen) visit() (events []map[string]any, ua, country string) {
	at := g.start.Add(time.Duration(g.r.Int64N(int64(g.span))))
	device := fmt.Sprintf("dev-%d", g.r.IntN(2_000_000))
	ua, country = agents[g.r.IntN(len(agents))], countries[g.r.IntN(len(countries))]
	ref := referrers[g.r.IntN(len(referrers))]
	user := ""
	if g.r.Float64() < 0.02*5 { // 2% of events are $identify; a visit holds ~5 events
		user = fmt.Sprintf("user-%d@bench.test", g.r.IntN(200_000))
	}
	n := 1 + g.r.IntN(12)
	for i := 0; i < n; i++ {
		path := fmt.Sprintf("/p/%d", g.zipf.Uint64())
		e := map[string]any{"id": uuidv4(g.r), "event": "$pageview", "timestamp": at.UTC().Format(time.RFC3339Nano), "device_id": device,
			"properties": map[string]any{"$current_url": "https://bench.test" + path, "$pathname": path, "$referrer": ref}}
		if i == 0 && user != "" {
			e["event"], e["user_id"] = "$identify", user
		} else if user != "" {
			e["user_id"] = user
			if step := i - 1; step < len(funnel) && g.r.Float64() < 0.7 {
				e["event"] = funnel[step]
			}
		}
		events = append(events, e)
		at = at.Add(time.Duration(5+g.r.IntN(120)) * time.Second)
	}
	return
}

/* ── load ── */

type loadResult struct {
	Sent, Accepted, Rejected, TooMany int64
	Seconds, PerSecond                float64
	PeakRSSMB                         float64
}

func load(m *rss) loadResult {
	var sent, accepted, rejected, tooMany atomic.Int64
	per := *events / *workers
	var pace time.Duration // steady mode: time between one worker's batches
	if *rate > 0 {
		per = *rate * int(runFor.Seconds()) / *workers
		pace = time.Duration(float64(time.Second) * float64(*batch) * float64(*workers) / float64(*rate))
	}
	started := time.Now()
	var wg sync.WaitGroup
	client := &http.Client{Timeout: 60 * time.Second}
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			g := newGen(w)
			var buf []map[string]any
			ua, country := "", ""
			flush := func() {
				if len(buf) == 0 {
					return
				}
				body, _ := json.Marshal(map[string]any{"sent_at": time.Now().UTC().Format(time.RFC3339Nano), "historical": true, "lib": map[string]string{"name": "bench", "version": "1"}, "events": buf})
				for attempt := 0; ; attempt++ {
					req, _ := http.NewRequest("POST", *base+"/v1/b?key="+*key, bytes.NewReader(body))
					req.Header.Set("Content-Type", "text/plain")
					req.Header.Set("User-Agent", ua)
					req.Header.Set("X-Country", country)
					res, err := client.Do(req)
					if err != nil {
						time.Sleep(time.Second)
						continue
					}
					var out struct {
						Accepted int `json:"accepted"`
						Rejected []any
					}
					json.NewDecoder(res.Body).Decode(&out)
					res.Body.Close()
					if res.StatusCode == 429 { // back off and send again: nothing may be lost
						tooMany.Add(1)
						time.Sleep(time.Duration(200*(attempt+1)) * time.Millisecond)
						continue
					}
					sent.Add(int64(len(buf)))
					accepted.Add(int64(out.Accepted))
					rejected.Add(int64(len(out.Rejected)))
					break
				}
				buf = buf[:0]
			}
			for done := 0; done < per; {
				ev, u, c := g.visit()
				ua, country = u, c
				buf = append(buf, ev...)
				done += len(ev)
				if len(buf) >= *batch {
					t0 := time.Now()
					flush()
					if pace > 0 {
						time.Sleep(pace - time.Since(t0))
					}
				}
			}
			flush()
		}(w)
	}
	wg.Wait()
	secs := time.Since(started).Seconds()
	return loadResult{Sent: sent.Load(), Accepted: accepted.Load(), Rejected: rejected.Load(), TooMany: tooMany.Load(), Seconds: secs, PerSecond: float64(sent.Load()) / secs, PeakRSSMB: m.peak()}
}

/* ── questions ── */

type timing struct {
	Name           string
	P50MS, P95MS   float64
	Runs, Failures int
	TargetMS       float64
}

func ask(name string, target float64, spec map[string]any) timing {
	client := &http.Client{Timeout: 60 * time.Second}
	body, _ := json.Marshal(spec)
	var ms []float64
	fails := 0
	for i := 0; i < *runs; i++ {
		req, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/projects/%d/query", *base, *project), bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", "pp_session="+*session)
		t := time.Now()
		res, err := client.Do(req)
		if err != nil {
			fails++
			continue
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			fails++
			if i == 0 {
				msg := strings.TrimSpace(string(b))
				fmt.Fprintf(os.Stderr, "  %s: %d %s\n", name, res.StatusCode, msg[:min(160, len(msg))])
			}
			continue
		}
		ms = append(ms, float64(time.Since(t).Microseconds())/1000)
	}
	sort.Float64s(ms)
	q := func(p float64) float64 {
		if len(ms) == 0 {
			return 0
		}
		return ms[int(math.Min(float64(len(ms)-1), math.Ceil(p*float64(len(ms)))-1))]
	}
	return timing{Name: name, P50MS: q(0.5), P95MS: q(0.95), Runs: len(ms), Failures: fails, TargetMS: target}
}

func rng(days int) map[string]any {
	return map[string]any{"from": time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339), "to": time.Now().UTC().Format(time.RFC3339), "timezone": "UTC"}
}

func main() {
	flag.Parse()
	m := &rss{}
	stop := make(chan struct{})
	go m.watch(stop)
	report := map[string]any{"events": *events, "seed": *seed, "months": *months, "started": time.Now().UTC().Format(time.RFC3339)}
	time.Sleep(*idleFor)
	report["idle_rss_mb"], report["idle_owned_mb"] = m.peak(), m.ownedPeak()
	fmt.Fprintf(os.Stderr, "idle memory         %s  (target 50)\n", m.mem())

	if !*skipLoad {
		if *key == "" {
			fmt.Fprintln(os.Stderr, "-key is needed to send events")
			os.Exit(2)
		}
		m.reset()
		fmt.Fprintf(os.Stderr, "sending %d events with %d workers…\n", *events, *workers)
		l := load(m)
		report["load"] = l
		fmt.Fprintf(os.Stderr, "ingest              %6.0f events/s over %.0f s, %d accepted, %d rejected, %d answered 429 (retried)\n", l.PerSecond, l.Seconds, l.Accepted, l.Rejected, l.TooMany)
		fmt.Fprintf(os.Stderr, "peak memory in load %s  (target 100 at small-site load)\n", m.mem())
		// capture answers before the worker stores: wait for the queue to empty, then the stored rate is real
		drainStart := time.Now()
		for {
			var st struct {
				QueueDepth int `json:"queue_depth"`
			}
			if res, err := http.Get(*base + "/readyz"); err == nil {
				json.NewDecoder(res.Body).Decode(&st)
				res.Body.Close()
				if st.QueueDepth == 0 {
					break
				}
			}
			time.Sleep(500 * time.Millisecond)
		}
		total := time.Since(drainStart).Seconds() + l.Seconds
		report["stored_per_second"] = float64(l.Accepted) / total
		report["drain_seconds"] = time.Since(drainStart).Seconds()
		report["load_peak_rss_mb"], report["load_peak_owned_mb"] = m.peak(), m.ownedPeak()
		fmt.Fprintf(os.Stderr, "stored              %6.0f events/s end to end (%.0f s to empty the queue after sending)\n", float64(l.Accepted)/total, time.Since(drainStart).Seconds())
		fmt.Fprintf(os.Stderr, "peak memory, stored %s\n", m.mem())
	}
	if *session != "" {
		m.reset()
		steps := []map[string]any{}
		for _, e := range funnel {
			steps = append(steps, map[string]any{"events": []string{e}})
		}
		qs := []timing{
			ask("web overview, 30 days", 1500, map[string]any{"kind": "web_overview", "range": rng(30)}),
			ask("web pages, 30 days", 1500, map[string]any{"kind": "web_breakdown", "range": rng(30), "dimension": "pathname", "limit": 10}),
			ask("trend by browser, 90 days", 2000, map[string]any{"kind": "trends", "range": rng(90), "interval": "day", "series": []any{map[string]any{"event": "$pageview", "math": "unique_users"}}, "breakdown": "browser"}),
			ask("funnel, 5 steps, 30 days", 5000, map[string]any{"kind": "funnel", "range": rng(30), "steps": steps, "window": 14 * 86400, "order": "sequential", "unit": "person"}),
			ask("retention, 8 weeks", 5000, map[string]any{"kind": "retention", "range": rng(56), "start": map[string]any{"events": []string{"$pageview"}}, "back": map[string]any{"events": []string{}}, "period": "week", "periods": 8, "entry": "first", "mode": "bounded"}),
			ask("people list", 2000, map[string]any{"kind": "persons"}),
		}
		report["queries"] = qs
		report["query_peak_rss_mb"], report["query_peak_owned_mb"] = m.peak(), m.ownedPeak()
		fmt.Fprintf(os.Stderr, "\n%-28s %9s %9s %9s\n", "question", "p50 ms", "p95 ms", "target")
		for _, q := range qs {
			mark := "ok"
			if q.P95MS > q.TargetMS || q.Failures > 0 {
				mark = "MISS"
			}
			fmt.Fprintf(os.Stderr, "%-28s %9.0f %9.0f %9.0f  %s\n", q.Name, q.P50MS, q.P95MS, q.TargetMS, mark)
		}
		fmt.Fprintf(os.Stderr, "peak memory, questions %s\n", m.mem())
	}
	close(stop)
	json.NewEncoder(os.Stdout).Encode(report)
}
