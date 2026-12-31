package main

// Running it (PRD SH-32 and the operations table): /metrics for Prometheus, a loopback-only view
// of the server's own setup, and `platform doctor`, which reads that view and checks the install
// from the machine itself.

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/clearlookhq/clearlook/internal/backup"
	"github.com/clearlookhq/clearlook/internal/ingest"
)

/* ── request counts by kind of route and status class ── */

type reqCounts struct {
	mu sync.Mutex
	n  map[[2]string]*atomic.Int64
}

var requests = &reqCounts{n: map[[2]string]*atomic.Int64{}}

// timings: this minute's response times by kind of route, for admin's p50 and p95 (AD-4); at most
// 4,000 a minute per kind are kept, enough for the percentiles, never a growing list
var timings = struct {
	mu   sync.Mutex
	ms   map[string][]float64
	all  map[string]int
	five map[string]int
}{ms: map[string][]float64{}, all: map[string]int{}, five: map[string]int{}}

func recordTiming(kind string, d time.Duration, code int) {
	timings.mu.Lock()
	if len(timings.ms[kind]) < 4000 {
		timings.ms[kind] = append(timings.ms[kind], float64(d.Microseconds())/1000)
	}
	timings.all[kind]++
	if code >= 500 {
		timings.five[kind]++
	}
	timings.mu.Unlock()
}

// takeTimings returns the minute's p50 and p95 (ms), request counts and 5xx share per kind, and starts a new minute
func takeTimings() map[string]float64 {
	timings.mu.Lock()
	ms, all, five := timings.ms, timings.all, timings.five
	timings.ms, timings.all, timings.five = map[string][]float64{}, map[string]int{}, map[string]int{}
	timings.mu.Unlock()
	out := map[string]float64{}
	for kind, n := range all {
		out["requests_"+kind] = float64(n)
		out["errors5xx_pct_"+kind] = 100 * float64(five[kind]) / float64(n)
		if v := ms[kind]; len(v) > 0 {
			sort.Float64s(v)
			out["p50_ms_"+kind] = v[len(v)/2]
			out["p95_ms_"+kind] = v[int(0.95*float64(len(v)-1))]
		}
	}
	return out
}

func routeKind(p string) string {
	switch {
	case strings.HasPrefix(p, "/v1/"), strings.HasPrefix(p, "/hb/"), strings.Contains(p, "/envelope/"), strings.Contains(p, "/store/"):
		return "capture"
	case strings.HasPrefix(p, "/mcp"), strings.HasPrefix(p, "/oauth/"):
		return "ai"
	case strings.HasPrefix(p, "/api/"):
		return "api"
	case strings.HasPrefix(p, "/l/"):
		return "links"
	case strings.HasPrefix(p, "/status/"):
		return "status"
	}
	return "pages"
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int)           { s.code = c; s.ResponseWriter.WriteHeader(c) }
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func countRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, code: 200}
		began := time.Now()
		next.ServeHTTP(sw, r)
		recordTiming(routeKind(r.URL.Path), time.Since(began), sw.code)
		k := [2]string{routeKind(r.URL.Path), fmt.Sprintf("%dxx", sw.code/100)}
		requests.mu.Lock()
		c := requests.n[k]
		if c == nil {
			c = &atomic.Int64{}
			requests.n[k] = c
		}
		requests.mu.Unlock()
		c.Add(1)
	})
}

// fromHere: a request from this machine (doctor, a local Prometheus), not through a proxy
func fromHere(r *http.Request) bool {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == ""
}

type opsInfo struct {
	version, commit string
	o               opts
	mailOn          func() bool
	queueDepth      func() int
	diskLevel       func() (level string, pct int)
	waiting         func(ctx context.Context) (n int, oldest time.Time)
	meta            *sql.DB
}

var started = time.Now()

// metrics: GET /metrics, Prometheus text; this machine, or a bearer PLATFORM_METRICS_TOKEN
func (x *opsInfo) metrics(w http.ResponseWriter, r *http.Request) {
	tok := os.Getenv("PLATFORM_METRICS_TOKEN")
	if !fromHere(r) && (tok == "" || r.Header.Get("Authorization") != "Bearer "+tok) {
		http.NotFound(w, r)
		return
	}
	var b strings.Builder
	g := func(name, help string, v any, labels ...string) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n%s%s %v\n", name, help, name, name, strings.Join(labels, ""), v)
	}
	c := func(name, help string, v int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s counter\n%s %d\n", name, help, name, name, v)
	}
	g("platform_build_info", "Version and commit of this binary.", 1, fmt.Sprintf(`{version=%q,commit=%q,go=%q}`, x.version, x.commit, runtime.Version()))
	g("platform_uptime_seconds", "Seconds since the server started.", int64(time.Since(started).Seconds()))
	g("platform_ingest_queue_depth", "Batches waiting in the in-memory queue.", x.queueDepth())
	n, oldest := x.waiting(r.Context())
	g("platform_ingest_batches_waiting", "Stored batches not yet processed.", n)
	if !oldest.IsZero() {
		g("platform_ingest_oldest_waiting_seconds", "Age of the oldest unprocessed batch.", int64(time.Since(oldest).Seconds()))
	}
	c("platform_ingest_batches_total", "Batches stored in the event store since start.", ingest.Stats.Batches.Load())
	c("platform_ingest_events_total", "Events stored since start.", ingest.Stats.Events.Load())
	c("platform_ingest_failures_total", "Batch attempts that failed and will retry.", ingest.Stats.Failed.Load())
	level, pct := x.diskLevel()
	g("platform_disk_used_ratio", "Share of the data volume in use.", float64(pct)/100)
	lv := map[string]int{"ok": 0, "warning": 1, "critical": 2, "blocking capture": 3}[level]
	g("platform_disk_guard_level", "0 ok, 1 warning (80%), 2 critical (90%), 3 capture refused (95%).", lv)
	b.WriteString("# HELP platform_http_requests_total Requests by kind of route and status class.\n# TYPE platform_http_requests_total counter\n")
	requests.mu.Lock()
	keys := make([][2]string, 0, len(requests.n))
	for k := range requests.n {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i][0]+keys[i][1] < keys[j][0]+keys[j][1] })
	for _, k := range keys {
		fmt.Fprintf(&b, "platform_http_requests_total{route=%q,code=%q} %d\n", k[0], k[1], requests.n[k].Load())
	}
	requests.mu.Unlock()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	g("platform_go_heap_bytes", "Go heap in use.", ms.HeapInuse)
	g("platform_go_goroutines", "Goroutines.", runtime.NumGoroutine())
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Write([]byte(b.String()))
}

type doctorView struct {
	Version         string             `json:"version"`
	Commit          string             `json:"commit"`
	BaseURL         string             `json:"base_url"`
	TLS             string             `json:"tls"`
	Domain          string             `json:"domain,omitempty"`
	Shared          bool               `json:"shared"`
	Mail            bool               `json:"mail"`
	Backups         bool               `json:"backups"`
	BackupLast      *backup.Result     `json:"backup_last,omitempty"`
	BackupHourly    *backup.Result     `json:"backup_hourly,omitempty"`
	RestoreTest     *backup.TestResult `json:"restore_test,omitempty"`
	QueueDepth      int                `json:"queue_depth"`
	BatchesWaiting  int                `json:"batches_waiting"`
	OldestWaitingS  int64              `json:"oldest_waiting_s"`
	DiskLevel       string             `json:"disk_level"`
	DiskPct         int                `json:"disk_pct"`
	DataDir         string             `json:"data_dir"`
	UptimeS         int64              `json:"uptime_s"`
	EventsSinceBoot int64              `json:"events_since_boot"`
	AI              bool               `json:"ai"`
}

// doctorInfo: GET /api/instance/doctor, from this machine only
func (x *opsInfo) doctorInfo(w http.ResponseWriter, r *http.Request) {
	if !fromHere(r) {
		http.NotFound(w, r)
		return
	}
	n, oldest := x.waiting(r.Context())
	level, pct := x.diskLevel()
	v := doctorView{Version: x.version, Commit: x.commit, BaseURL: x.o.baseURL, TLS: x.o.tlsMode, Domain: x.o.domain, Shared: x.o.shared,
		Mail: x.mailOn(), Backups: x.o.backup.Ready(), QueueDepth: x.queueDepth(), BatchesWaiting: n, DiskLevel: level, DiskPct: pct,
		DataDir: mustAbs(x.o.dataDir), UptimeS: int64(time.Since(started).Seconds()), EventsSinceBoot: ingest.Stats.Events.Load(),
		AI: !strings.EqualFold(os.Getenv("PLATFORM_AI"), "off")}
	if x.meta != nil {
		if r, ok := backup.Last(r.Context(), x.meta); ok {
			v.BackupLast = &r
		}
		if r, ok := backup.LastHourly(r.Context(), x.meta); ok {
			v.BackupHourly = &r
		}
		if t, ok := backup.LastTest(r.Context(), x.meta); ok {
			v.RestoreTest = &t
		}
	}
	if !oldest.IsZero() {
		v.OldestWaitingS = int64(time.Since(oldest).Seconds())
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

/* ── platform doctor ── */

func doctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	addr := fs.String("addr", envOr("PLATFORM_ADDR", ":8000"), "where the server listens on this machine")
	dataDir := fs.String("data-dir", envOr("PLATFORM_DATA_DIR", ""), "the data folder (default: the one the server reports)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	bad := 0
	ok := func(s string) { fmt.Println("  ✓ " + s) }
	warn := func(s, fix string) {
		fmt.Println("  ! " + s)
		if fix != "" {
			fmt.Println("      " + fix)
		}
	}
	fail := func(s, fix string) {
		bad++
		fmt.Println("  ✗ " + s)
		if fix != "" {
			fmt.Println("      " + fix)
		}
	}
	a := *addr
	if strings.HasPrefix(a, ":") {
		a = "127.0.0.1" + a
	}
	hc := &http.Client{Timeout: 5 * time.Second}
	fmt.Println("Checking this install:")
	var v doctorView
	res, err := hc.Get("http://" + a + "/api/instance/doctor")
	if err != nil {
		// with built-in HTTPS the plain port only redirects; try 80 too
		if res2, err2 := hc.Get("http://127.0.0.1:80/api/instance/doctor"); err2 == nil {
			res, err = res2, nil
		}
	}
	if err != nil {
		fail("The server is not answering on "+a+".", "Start it (sudo systemctl start platform) and look at its log (journalctl -u platform -n 50).")
		return doctorEnd(bad)
	}
	json.NewDecoder(res.Body).Decode(&v)
	res.Body.Close()
	if v.Version == "" {
		fail("Something answers on "+a+", but it is not this platform (or is older than doctor).", "Check --addr.")
		return doctorEnd(bad)
	}
	ok(fmt.Sprintf("The server is running: version %s, up %s.", v.Version, (time.Duration(v.UptimeS) * time.Second).String()))
	if v.Version != version && version != "0.1.0-dev" {
		warn(fmt.Sprintf("This command is version %s; the server is %s.", version, v.Version), "Restart the server after an upgrade: sudo systemctl restart platform.")
	}

	// the address people use, from this machine: DNS, the proxy or HTTPS, and the server behind it
	if v.BaseURL == "" || strings.Contains(v.BaseURL, "localhost") {
		warn("No public address is set, so links in emails point at localhost.", "Set it under Settings › Server, or start with --base-url or --domain.")
	} else {
		u, _ := url.Parse(v.BaseURL)
		r2, err := (&http.Client{Timeout: 10 * time.Second}).Get(strings.TrimSuffix(v.BaseURL, "/") + "/healthz")
		switch {
		case err != nil:
			var ce *tls.CertificateVerificationError
			if errors.As(err, &ce) {
				fail(v.BaseURL+" has a certificate browsers will not trust.", "With --domain, ports 80 and 443 must reach this machine for Let's Encrypt. Behind a proxy, fix the proxy's certificate.")
			} else {
				fail(v.BaseURL+" cannot be reached from this machine: "+shortNet(err), "Check that the DNS record points here and the firewall allows ports 80 and 443 (or your proxy's).")
			}
		case r2.StatusCode != 200:
			fail(fmt.Sprintf("%s answers %d to /healthz.", v.BaseURL, r2.StatusCode), "A proxy in front may be sending requests somewhere else.")
		default:
			ok(v.BaseURL + " answers.")
		}
		if r2 != nil {
			r2.Body.Close()
		}
		if u != nil && u.Scheme == "https" {
			if days, err := certDays(u.Hostname(), u.Port()); err == nil {
				if days < 14 {
					fail(fmt.Sprintf("The certificate for %s expires in %d days.", u.Hostname(), days), "Built-in HTTPS renews on its own when port 80 reaches this machine; check the log for ACME errors.")
				} else {
					ok(fmt.Sprintf("The certificate for %s is good for %d more days.", u.Hostname(), days))
				}
			}
		}
	}

	if v.Mail {
		ok("Email is set up.")
	} else {
		warn("Email is not set up, so invites, alerts and sign-in codes cannot be emailed.", "Settings › Server › Email, or start with --smtp-url.")
	}
	if v.Backups {
		ok("Nightly backups are set up.")
		ago := func(at string) string {
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				return at
			}
			return time.Since(t).Round(time.Minute).String() + " ago"
		}
		if l := v.BackupLast; l == nil {
			warn("No full backup has run yet.", "The first runs at 03:00 UTC, or start one in Settings › Server › Backups.")
		} else if l.Error != "" {
			fail("The last full backup failed: "+l.Error, "Check the bucket and its key in /etc/platform/env.")
		} else if t, err := time.Parse(time.RFC3339, l.At); err == nil && time.Since(t) > 26*time.Hour {
			warn("The last full backup was "+ago(l.At)+".", "It should run every night at 03:00 UTC: journalctl -u platform | grep backup.")
		} else {
			ok(fmt.Sprintf("Last full backup %s (%.1f MB).", ago(l.At), float64(l.Bytes)/1e6))
		}
		if h := v.BackupHourly; h != nil && h.Error != "" {
			warn("The last hourly settings backup failed: "+h.Error, "journalctl -u platform | grep backup")
		} else if h != nil {
			ok("Last hourly settings backup " + ago(h.At) + ".")
		}
		switch t := v.RestoreTest; {
		case t == nil:
			warn("The weekly restore test hasn't run yet.", "It runs on Mondays at 04:30 UTC.")
		case !t.OK:
			fail("The last restore test failed: "+t.Error, "The backups may not bring the data back. Fix this first.")
		default:
			ok(fmt.Sprintf("The last restore test passed %s: %d sites, %d events.", ago(t.At), t.Projects, t.Events))
		}
	} else {
		warn("Backups are not set up. If this disk is lost, the data is lost.", "See docs/backups.md: platform backup-key, then --backup-url, --backup-endpoint and --backup-public-key.")
	}

	switch {
	case v.BatchesWaiting > 0 && v.OldestWaitingS > 300:
		fail(fmt.Sprintf("%d batches of events are waiting, the oldest for %d minutes.", v.BatchesWaiting, v.OldestWaitingS/60), "The event store may be failing to write. Look at the log: journalctl -u platform | grep ingest.")
	default:
		ok(fmt.Sprintf("Events are being stored (%d waiting).", v.BatchesWaiting))
	}

	switch v.DiskLevel {
	case "ok":
		ok(fmt.Sprintf("The disk is %d%% full.", v.DiskPct))
	case "warning", "critical":
		warn(fmt.Sprintf("The disk is %d%% full.", v.DiskPct), "At 95% new events wait until there is room. Make the disk bigger or keep data for less time.")
	default:
		fail(fmt.Sprintf("The disk is %d%% full: new events are on hold.", v.DiskPct), "Free space now: make the disk bigger, or shorten data retention.")
	}

	dir := *dataDir
	if dir == "" {
		dir = v.DataDir
	}
	if dir != "" {
		var st syscall.Statfs_t
		if fi, err := os.Stat(dir); err != nil {
			warn("Cannot look at "+dir+" from this user.", "Run doctor with sudo to check the data folder.")
		} else if fi.Mode().Perm()&0o007 != 0 {
			fail(dir+" can be read by every user on this machine.", fmt.Sprintf("sudo chmod 750 %q", dir))
		} else if syscall.Statfs(dir, &st) == nil {
			ok(dir + " is private to the server.")
		}
	}
	return doctorEnd(bad)
}

func doctorEnd(bad int) error {
	fmt.Println()
	if bad > 0 {
		fmt.Printf("%d %s to fix.\n", bad, map[bool]string{true: "thing", false: "things"}[bad == 1])
		return errDoctor
	}
	fmt.Println("All good.")
	return nil
}

var errDoctor = errors.New("")

func shortNet(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i > 0 {
		return s[i+2:]
	}
	return s
}

func certDays(host, port string) (int, error) {
	if port == "" {
		port = "443"
	}
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", net.JoinHostPort(host, port), &tls.Config{ServerName: host})
	if err != nil {
		return 0, err
	}
	defer c.Close()
	certs := c.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return 0, errors.New("no certificate")
	}
	return int(time.Until(certs[0].NotAfter).Hours() / 24), nil
}
