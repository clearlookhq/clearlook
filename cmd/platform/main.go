// platform: one binary, two modes (PRD 32).
//
//	platform serve        tiny mode: one process, embedded stores, everything under --data-dir
//	platform setup-link   a one-time link for the first owner (24 hours)
//	platform version
//
// Scale mode (--role over Postgres, ClickHouse and S3) arrives with internal/store/scale.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/abuse"
	"github.com/clearlookhq/clearlook/internal/aiactions"
	"github.com/clearlookhq/clearlook/internal/aiagents"
	"github.com/clearlookhq/clearlook/internal/anomaly"
	"github.com/clearlookhq/clearlook/internal/ask"
	"github.com/clearlookhq/clearlook/internal/audit"
	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/backup"
	"github.com/clearlookhq/clearlook/internal/catalog"
	"github.com/clearlookhq/clearlook/internal/checkup"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"github.com/clearlookhq/clearlook/internal/cohorts"
	"github.com/clearlookhq/clearlook/internal/demo"
	"github.com/clearlookhq/clearlook/internal/errpage"
	featureflags "github.com/clearlookhq/clearlook/internal/flags"
	"github.com/clearlookhq/clearlook/internal/geo"
	"github.com/clearlookhq/clearlook/internal/gsc"
	"github.com/clearlookhq/clearlook/internal/incident"
	"github.com/clearlookhq/clearlook/internal/integrations"
	"github.com/clearlookhq/clearlook/internal/mcp"
	"github.com/clearlookhq/clearlook/internal/mfa"
	"github.com/clearlookhq/clearlook/internal/notes"
	"github.com/clearlookhq/clearlook/internal/oauth"
	"github.com/clearlookhq/clearlook/internal/ratelimit"
	"github.com/clearlookhq/clearlook/internal/releases"
	"github.com/clearlookhq/clearlook/internal/retention"
	"github.com/clearlookhq/clearlook/internal/revenue"
	"github.com/clearlookhq/clearlook/internal/rules"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"github.com/clearlookhq/clearlook/internal/scripts"
	"github.com/clearlookhq/clearlook/internal/shields"
	"github.com/clearlookhq/clearlook/internal/sqlq"
	"github.com/clearlookhq/clearlook/internal/transfer"
	"github.com/clearlookhq/clearlook/internal/vercel"
	"log"
	"log/slog"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/clearlookhq/clearlook/internal/admin"
	"github.com/clearlookhq/clearlook/internal/capture"
	"github.com/clearlookhq/clearlook/internal/cli"
	"github.com/clearlookhq/clearlook/internal/collector"
	"github.com/clearlookhq/clearlook/internal/costs"
	"github.com/clearlookhq/clearlook/internal/diskguard"
	errtrack "github.com/clearlookhq/clearlook/internal/errors"
	"github.com/clearlookhq/clearlook/internal/export"
	"github.com/clearlookhq/clearlook/internal/imports"
	"github.com/clearlookhq/clearlook/internal/ingest"
	"github.com/clearlookhq/clearlook/internal/insights"
	"github.com/clearlookhq/clearlook/internal/instance"
	"github.com/clearlookhq/clearlook/internal/links"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/passkey"
	"github.com/clearlookhq/clearlook/internal/push"
	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/replay"
	"github.com/clearlookhq/clearlook/internal/security"
	"github.com/clearlookhq/clearlook/internal/server"
	"github.com/clearlookhq/clearlook/internal/shared"
	"github.com/clearlookhq/clearlook/internal/shares"
	"github.com/clearlookhq/clearlook/internal/status"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
	"github.com/clearlookhq/clearlook/internal/telemetry"
	"github.com/clearlookhq/clearlook/internal/tlsauto"
	"github.com/clearlookhq/clearlook/internal/uptime"
	"github.com/clearlookhq/clearlook/internal/webgoals"
	"github.com/clearlookhq/clearlook/web"
	"github.com/google/uuid"
)

// set at release: -ldflags "-X main.version=0.1.0 -X main.commit=<sha> -X main.built=<date>"
var (
	version = "0.1.0-dev"
	commit  = "unknown"
	built   = "unknown"
)

func main() {
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(args)
		if err == nil && restartRequested.Load() {
			err = reexec()
		}
	case "setup-link":
		err = setupLink(args)
	case "health":
		err = health(args)
	case "repair":
		err = repair(args)
	case "demo-account":
		err = demoAccount(args)
	case "incident":
		err = incidentCmd(args)
	case "backup-key":
		err = backupKey(args)
	case "restore":
		err = restore(args)
	case "ingest":
		err = ingestCmd(args)
	case "doctor":
		err = doctor(args)
	// the command line for people setting up a site (PRD 41.4.2)
	case "login":
		err = cli.Login(args)
	case "logout":
		err = cli.Logout(args)
	case "profiles":
		err = cli.Profiles(args)
	case "init":
		err = cli.Init(args, version)
	case "verify":
		err = cli.Verify(args, version)
	case "scan":
		err = cli.Scan(args, version)
	case "release":
		err = cli.Release(args)
	case "version":
		fmt.Printf("platform %s\ncommit   %s\nbuilt    %s\ngo       %s %s/%s\n", version, commit, built, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	default:
		fmt.Fprintf(os.Stderr, "Setting up a site:  platform login | init | verify | scan | profiles | logout\nFrom CI:            platform release (CLEARLOOK_API_KEY, CLEARLOOK_PROJECT) | scan --check\nRunning a server:   platform serve | setup-link | repair | demo-account | backup-key | restore | incident | ingest replay | doctor | version\n")
		os.Exit(2)
	}
	if cli.ErrFailed(err) || errors.Is(err, errDoctor) {
		os.Exit(1) // a check failed and already said why
	}
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "platform:", err)
		os.Exit(1)
	}
}

type opts struct {
	dataDir, addr, baseURL, geoHeader string
	dev                               bool
	nodeAuth, smtpURL, smtpFrom       string
	duckMemoryMB, duckThreads         int
	goMemoryMB                        int
	queueBound                        int
	domain, tlsMode, tlsCert, tlsKey  string
	acmeCA, acmeEmail                 string
	httpAddr, httpsAddr               string
	fixedDomain, fixedTLS, fixedSMTP  bool
	shared                            bool // the founder's shared free instance (PRD 34.4)
	trustedProxies                    string
	emailPerDay                       int
	operator, contact, region         string // named on the legal pages
	backup                            backup.Config
}

func flags(name string, args []string) (opts, error) {
	var o opts
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.StringVar(&o.dataDir, "data-dir", envOr("PLATFORM_DATA_DIR", "./platform-data"), "where everything is kept")
	fs.StringVar(&o.addr, "addr", envOr("PLATFORM_ADDR", portAddr()), "address to listen on (a host's PORT is used when set: Railway, Render, Heroku-style hosts)")
	fs.StringVar(&o.baseURL, "base-url", envOr("BASE_URL", hostedURL()), "where people reach this install, e.g. https://analytics.example.com (found on its own on Railway, Render and Fly)")
	fs.StringVar(&o.trustedProxies, "trusted-proxies", envOr("PLATFORM_TRUSTED_PROXIES", ""), "proxies whose forwarding headers are believed: none (default), cloudflare, or CIDRs/IPs of your own proxies")
	fs.StringVar(&o.geoHeader, "geo-header", envOr("TRUST_GEO_HEADER", ""), "read the visitor's country from this proxy header, e.g. CF-IPCountry")
	fs.BoolVar(&o.dev, "dev", false, "development: no setup link needed, cookies over plain HTTP")
	fs.StringVar(&o.nodeAuth, "node-auth", "", "development: take sign-in from the Node server at this URL while the port is under way")
	fs.StringVar(&o.smtpURL, "smtp-url", envOr("SMTP_URL", ""), "outgoing email, smtp://user:pass@host:587 or smtps://user:pass@host:465")
	fs.StringVar(&o.smtpFrom, "smtp-from", envOr("SMTP_FROM", ""), "From address for email, e.g. Alerts <alerts@example.com>")
	fs.IntVar(&o.duckMemoryMB, "duck-memory", 64, "event store memory budget in MB (64 keeps a small site under 100 MB; raise it for big projects)")
	fs.IntVar(&o.duckThreads, "duck-threads", 2, "event store threads")
	fs.IntVar(&o.goMemoryMB, "go-memory", 96, "soft limit for Go's own memory in MB (the event store has --duck-memory); GOMEMLIMIT overrides")
	fs.IntVar(&o.queueBound, "queue-bound", 10000, "batches waiting before capture answers 429")
	fs.StringVar(&o.domain, "domain", envOr("PLATFORM_DOMAIN", ""), "the name people use, e.g. stats.example.com; turns on automatic HTTPS")
	fs.StringVar(&o.tlsMode, "tls", envOr("TLS_MODE", ""), "auto (default with --domain), manual, or off (behind your own proxy)")
	fs.StringVar(&o.tlsCert, "tls-cert", envOr("TLS_CERT", ""), "manual mode: certificate file (PEM)")
	fs.StringVar(&o.tlsKey, "tls-key", envOr("TLS_KEY", ""), "manual mode: private key file (PEM)")
	fs.StringVar(&o.acmeCA, "acme-ca", envOr("TLS_ACME_CA", ""), "ACME directory URL (default Let's Encrypt)")
	fs.StringVar(&o.acmeEmail, "acme-email", envOr("ACME_EMAIL", ""), "email the certificate authority may write to about expiry")
	fs.StringVar(&o.httpAddr, "http-addr", envOr("PLATFORM_HTTP_ADDR", ":80"), "with HTTPS on: plain HTTP listener (challenges and redirects)")
	fs.StringVar(&o.httpsAddr, "https-addr", envOr("PLATFORM_HTTPS_ADDR", ":443"), "with HTTPS on: HTTPS listener")
	fs.BoolVar(&o.shared, "shared-instance", envOr("PLATFORM_SHARED_INSTANCE", "") == "1", "run as the shared free instance: open sign-ups with email codes, quotas, the waitlist")
	fs.StringVar(&o.operator, "operator", envOr("PLATFORM_OPERATOR", ""), "who runs this install, named on the terms and privacy notice")
	fs.StringVar(&o.contact, "contact-email", envOr("PLATFORM_CONTACT_EMAIL", ""), "where people write about privacy, abuse and security")
	fs.StringVar(&o.region, "data-region", envOr("PLATFORM_DATA_REGION", ""), "where the data is stored, e.g. Oracle Cloud, Frankfurt (Germany)")
	backupFlags(fs, &o.backup)
	fs.IntVar(&o.emailPerDay, "email-per-day", envInt("PLATFORM_EMAIL_PER_DAY", 0), "emails a day the providers allow (shared instance default 400; 0 = no budget)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	// URLs people type (monitors, webhooks, models) may reach private addresses only on a
	// self-hosted server, never on the shared one; cloud metadata is refused either way
	// whose forwarding headers count (security PRD 3.2): nobody unless the operator says so
	clientip.Trust(o.trustedProxies)
	if clientip.TrustsCloudflare() {
		go clientip.Refresh(context.Background(), safehttp.Client(safehttp.Options{Timeout: 15 * time.Second}))
	}
	safehttp.AllowPrivate = !o.shared && envOr("PLATFORM_ALLOW_PRIVATE_TARGETS", "1") != "0"
	if o.shared && o.emailPerDay == 0 {
		o.emailPerDay = 400 // Resend free 100 a day plus Brevo free 300 (34.4.1)
	}
	// what the setup wizard saved (platform.yaml); a flag or environment variable wins
	o.fixedDomain, o.fixedTLS, o.fixedSMTP = o.domain != "", o.tlsMode != "", o.smtpURL != ""
	saved := instance.Load(o.dataDir)
	if o.domain == "" && !o.dev {
		o.domain = saved.Domain
		if o.tlsMode == "" && saved.TLS != "" {
			o.tlsMode = saved.TLS
		}
		// the wizard's address replaces a base URL that only named this machine
		if o.domain != "" && (strings.Contains(o.baseURL, "localhost") || strings.Contains(o.baseURL, "127.0.0.1")) && saved.TLS == "off" {
			o.baseURL = "http://" + o.domain
		}
	}
	if o.duckMemoryMB < 64 {
		return o, fmt.Errorf("--duck-memory must be at least 64 (MB); below that some questions cannot be answered")
	}
	o.domain = strings.ToLower(strings.TrimSpace(o.domain))
	switch o.tlsMode {
	case "":
		o.tlsMode = "off"
		if o.domain != "" {
			o.tlsMode = "auto"
		}
	case "external":
		o.tlsMode = "off"
	case "auto", "manual", "off":
	default:
		return o, fmt.Errorf("--tls must be auto, manual or off, not %q", o.tlsMode)
	}
	if o.tlsMode == "auto" && o.domain == "" {
		return o, errors.New("--tls=auto needs --domain, the name people will use")
	}
	if o.tlsMode == "manual" && (o.tlsCert == "" || o.tlsKey == "") {
		return o, errors.New("--tls=manual needs --tls-cert and --tls-key")
	}
	if o.baseURL == "" && o.tlsMode != "off" && o.domain != "" {
		o.baseURL = "https://" + o.domain
		if p := o.httpsAddr[strings.LastIndex(o.httpsAddr, ":")+1:]; p != "443" {
			o.baseURL += ":" + p
		}
	}
	if o.baseURL == "" {
		host := o.addr
		if strings.HasPrefix(host, ":") {
			host = "localhost" + host
		}
		o.baseURL = "http://" + host
	}
	return o, nil
}

// portAddr: the PORT a hosting platform gives (Railway, Render, Fly, Heroku-style), else :8000
func portAddr() string {
	if p := os.Getenv("PORT"); p != "" {
		return ":" + p
	}
	return ":8000"
}

// hostedURL: the public address a hosting platform gives this service, when it says so
func hostedURL() string {
	if d := os.Getenv("RAILWAY_PUBLIC_DOMAIN"); d != "" {
		return "https://" + d
	}
	if u := os.Getenv("RENDER_EXTERNAL_URL"); u != "" {
		return u
	}
	if a := os.Getenv("FLY_APP_NAME"); a != "" {
		return "https://" + a + ".fly.dev"
	}
	return ""
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type stores struct {
	meta   *tiny.Meta
	events *tiny.Events
	log    *tiny.BatchLog
	queue  *tiny.Queue
}

func open(ctx context.Context, o opts) (*stores, error) {
	if err := os.MkdirAll(filepath.Join(o.dataDir, "events"), 0o750); err != nil {
		return nil, fmt.Errorf("data directory %s: %w", o.dataDir, err)
	}
	// one process per data directory (PRD 32.18): a second one would corrupt the event store
	lock, err := os.OpenFile(filepath.Join(o.dataDir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", o.dataDir, err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("another platform process is already using %s; stop it first, or pick another --data-dir", mustAbs(o.dataDir))
	}
	// the lock is held until the process exits (re-exec keeps it: the descriptor stays open across exec,
	// so it is closed first; the new process takes it again)
	dataLock = lock
	meta, applied, err := tiny.OpenMeta(ctx, o.dataDir)
	for _, a := range applied {
		slog.Info("migrated", "file", a)
	}
	if err != nil {
		return nil, err
	}
	events, applied, err := tiny.OpenEvents(ctx, o.dataDir, o.duckMemoryMB, o.duckThreads)
	for _, a := range applied {
		slog.Info("migrated", "file", a)
	}
	if err != nil {
		meta.Close()
		return nil, err
	}
	log, err := tiny.OpenBatchLog(o.dataDir)
	if err != nil {
		return nil, err
	}
	return &stores{meta: meta, events: events, log: log, queue: tiny.NewQueue(o.queueBound)}, nil
}

func serve(args []string) error {
	o, err := flags("serve", args)
	if err != nil {
		return err
	}
	// Go collects garbage before its heap passes this, instead of doubling first (keeps RSS small)
	if os.Getenv("GOMEMLIMIT") == "" && o.goMemoryMB > 0 {
		debug.SetMemoryLimit(int64(o.goMemoryMB) << 20)
	}
	// PLATFORM_DEBUG_ADDR=127.0.0.1:6060 serves Go profiles (memory, CPU) for the benchmark; off by default
	if a := os.Getenv("PLATFORM_DEBUG_ADDR"); a != "" {
		go http.ListenAndServe(a, http.DefaultServeMux)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := open(ctx, o)
	if err != nil {
		return err
	}
	defer st.meta.Close()
	// every tracking script tag ever handed out must keep working: no start without the full archive
	if err := scripts.Check(); err != nil {
		return err
	}
	// the audit log is kept (security PRD 9.1): every slog "audit" record also lands in audit_log,
	// append-only and hash-chained, and is copied off the server every hour when backups are set up
	slog.SetDefault(slog.New(audit.NewHandler(slog.NewTextHandler(os.Stderr, nil), st.meta.DB())))
	defer st.events.Close()
	defer st.log.Close()

	srv := &server.Server{
		Meta: st.meta, Events: st.events, Queue: st.queue, UI: web.UI(), BaseURL: o.baseURL,
		Secure: strings.HasPrefix(o.baseURL, "https://"), NeedsSetupLink: !o.dev, SetupCode: os.Getenv("PLATFORM_SETUP_CODE"), Version: version, Started: time.Now(), NodeAuth: o.nodeAuth,
	}
	shield := &shields.Service{DB: st.meta.DB(), UserID: server.UserID}
	go shield.Run(ctx)
	cap := &capture.Handler{Meta: st.meta, Log: st.log, Queue: st.queue, Salts: capture.NewSalts(st.meta.DB()), GeoHeader: o.geoHeader, QueueBound: o.queueBound, Shields: shield, Geo: geo.Default()}
	if g := geo.Default(); g != nil {
		slog.Info("geo: countries from " + g.Source)
	}
	// states, provinces and cities for the Map: the monthly DB-IP city file, when asked for
	if v := os.Getenv("PLATFORM_GEO_CITY"); v == "1" || v == "on" || v == "true" {
		go geo.RunCity(ctx, filepath.Join(o.dataDir, "geo"), nil)
	}
	mux := http.NewServeMux()
	cap.Register(mux)
	cap.RegisterCompat(mux) // PostHog and Plausible clients, by changing one URL
	// server logs and traces: Vercel drains and OpenTelemetry (go-to-market PRD 7.2)
	tel := &telemetry.Service{Events: st.events.DB(), Project: cap.ProjectForKey, Quota: cap.Quota,
		Secret: func(ctx context.Context, pid int64) string {
			var sec string
			st.meta.DB().QueryRowContext(ctx, `SELECT drain_secret FROM vercel_links WHERE project_id = ? AND drain_secret <> '' LIMIT 1`, pid).Scan(&sec)
			return sec
		}}
	tel.Register(mux)
	tel.Mount(mux, telemetry.Guard(srv.Guard))
	go tel.Run(ctx)
	// session replay (PRD 11): chunks on disk under <data-dir>/replays, rows in the event store
	var duck *sql.DB = st.events.DB()
	rep := &replay.Service{Meta: st.meta.DB(), Events: duck, Dir: filepath.Join(o.dataDir, "replays"), Project: cap.ProjectForKey}
	if o.shared { // recordings are the big files: the free server starts 1,000 a month per project and keeps them 14 days
		rep.MonthlyCap, rep.MaxRetentionDays = 1000, 14
	}
	if duck != nil {
		rep.Register(mux)
	}
	sealer, err := notify.OpenSealer(o.dataDir)
	if err != nil {
		return err
	}
	if o.smtpURL == "" { // the wizard's email settings
		o.smtpURL, o.smtpFrom = instance.Mail(ctx, st.meta.DB(), sealer)
	}
	hub := &notify.Hub{Meta: st.meta, Sealer: sealer, BaseURL: o.baseURL, Mail: notify.SMTP{URL: o.smtpURL, From: o.smtpFrom},
		Slack: notify.SlackApp{ClientID: os.Getenv("SLACK_CLIENT_ID"), Secret: os.Getenv("SLACK_CLIENT_SECRET")}}
	// phone push through the web app; a "push" channel reaches the phones of whoever added it
	ph := &push.Service{DB: st.meta.DB(), Sealer: sealer, BaseURL: o.baseURL, Secure: strings.HasPrefix(o.baseURL, "https://"), Who: server.UserID}
	ph.Mount(mux, srv.Person)
	hub.Push = func(ctx context.Context, ids []int64, title, body, link, tag, ack string, critical bool) (int, error) {
		return ph.Send(ctx, ids, push.Message{Title: title, Body: body, URL: link, Tag: tag, AckURL: ack, Critical: critical})
	}
	hub.Mount(mux, srv.Guard, server.UserID)
	hub.MountSlack(mux, srv.Person)
	// the Vercel integration (go-to-market PRD 8.1): off until the integration's client id and secret are set
	(&vercel.API{DB: st.meta.DB(), ClientID: os.Getenv("PLATFORM_VERCEL_CLIENT_ID"), ClientSecret: os.Getenv("PLATFORM_VERCEL_CLIENT_SECRET"), BaseURL: o.baseURL,
		App: mux, Seal: sealer.Seal, Open: sealer.Open, Who: server.UserID}).Mount(mux, srv.Person)
	// "Clearlook Logs": the drains-only integration for Vercel Pro, so the main one installs on Hobby
	(&vercel.API{DB: st.meta.DB(), ClientID: os.Getenv("PLATFORM_VERCEL_LOGS_CLIENT_ID"), ClientSecret: os.Getenv("PLATFORM_VERCEL_LOGS_CLIENT_SECRET"), BaseURL: o.baseURL,
		Slug: "vercel-logs", Logs: true, App: mux, Seal: sealer.Seal, Open: sealer.Open, Who: server.UserID}).Mount(mux, srv.Person)
	go hub.Run(ctx)
	// unusual hours flagged before anyone asks (AI agents PRD 2.5)
	anomalies := &anomaly.Service{Meta: st.meta.DB(), Events: st.events.DB(), Emit: hub.Emit}
	anomalies.Mount(mux, srv.Guard)
	go anomalies.Run(ctx)
	// the tracking script on other people's sites: checked at start and every 5 minutes as visitors get it
	go srv.WatchScript(ctx, o.baseURL, func(problem string) {
		if o.contact == "" {
			return
		}
		body := "Clearlook found a problem with the tracking script: " + problem + ".\n\nIf you didn't release a new version, treat this as an incident: turn the script off in Settings, Security, then check the server and the CDN in front of it."
		notify.SendMail(ctx, hub.Mail, []string{o.contact}, "Tracking script mismatch", body, "", nil)
	})
	// "Tell me when": which signals reach the hub, and the detectors no product runs by itself
	tell := &rules.Service{Meta: st.meta.DB(), Events: st.events.DB(), Emit: hub.Emit, Who: server.UserID}
	tell.Mount(mux, rules.Guard(srv.Guard))
	sqlSvc := &sqlq.Service{Meta: st.meta.DB(), Events: st.events.DB(), Who: server.UserID}
	sqlSvc.Mount(mux, sqlq.Guard(srv.Guard))
	// AI apps over MCP (PRD 41): read-only, through the same handlers as the dashboard; PLATFORM_AI=off turns it off
	aiOn := !strings.EqualFold(os.Getenv("PLATFORM_AI"), "off")
	mcpSvc := &mcp.Service{Meta: st.meta.DB(), Events: st.events.DB(), App: mux, BaseURL: o.baseURL, SQL: sqlSvc, Version: version, MAC: sealer.MAC,
		Enabled: func(context.Context) bool { return aiOn }}
	mcpSvc.Mount(mux)
	(&oauth.Server{DB: st.meta.DB(), BaseURL: o.baseURL, Who: server.WhoOf, Person: srv.Person, AllowLocalCIMD: o.dev,
		Enabled: func(context.Context) bool { return aiOn }}).Mount(mux)
	go func() {
		for {
			mcpSvc.Prune(context.Background())
			time.Sleep(24 * time.Hour)
		}
	}()
	cohortSvc := &cohorts.Service{Meta: st.meta.DB(), Events: st.events.DB(), Who: server.UserID}
	cohortSvc.Mount(mux, cohorts.Guard(srv.Guard))
	go cohortSvc.Run(ctx)
	// retention rules and bulk deletion (PRD 7.6, 7.7): rules run nightly at 03:00 project time
	// deletions reach the teams' own copies; the engine is made further down
	var expRef *export.Engine
	copyErase := func(ctx context.Context, project int64, what, cond string, args []any, kinds []string) error {
		if expRef == nil {
			return nil
		}
		return expRef.Erase(ctx, project, what, cond, args, kinds)
	}
	keep := &retention.Service{CopyErase: copyErase, Meta: st.meta.DB(), Events: st.events.DB(),
		Who: func(r *http.Request) (int64, string) {
			w := server.WhoOf(r)
			if w == nil {
				return 0, ""
			}
			return w.UserID, orName(w)
		},
		Replays: func(ctx context.Context, pid int64) int { r, _ := rep.RulesFor(ctx, pid); return r.RetentionDays },
		SetReplays: func(ctx context.Context, pid int64, days int) error {
			r, err := rep.RulesFor(ctx, pid)
			if err != nil {
				return err
			}
			r.RetentionDays = days
			b, _ := json.Marshal(r)
			_, err = st.meta.DB().ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.replay', json(?)) WHERE id = ?`, string(b), pid)
			return err
		}}
	keep.Mount(mux, retention.Guard(srv.Guard))
	shield.Mount(mux, shields.Guard(srv.Guard))
	go keep.Run(ctx)
	(&catalog.API{Meta: st.meta.DB(), Events: st.events.DB(), Who: server.UserID}).Mount(mux, catalog.Guard(srv.Guard))
	go tell.Run(ctx)
	pages := &status.Service{Meta: st.meta, Sealer: sealer, Mail: hub.Mail, BaseURL: o.baseURL, Shared: o.shared,
		UserID: server.UserID, Evidence: incidentEvidence(st.meta.DB(), duck)}
	pages.Mount(mux, srv.Guard)
	go pages.Run(ctx)
	up := &uptime.Service{Meta: st.meta, Events: st.events,
		Notify: func(ctx context.Context, a uptime.Alert) {
			sig := uptimeSignal(a)
			kind := "site_down"
			if a.Event == "monitor.ssl_expiring" || a.Event == "monitor.domain_expiring" {
				kind = "renewal"
			}
			tell.Gate(ctx, kind, sig)
			switch a.Event {
			case "monitor.down", "heartbeat.late", "heartbeat.failed":
				pages.MonitorChanged(ctx, a.ProjectID, a.MonitorID, true)
			case "monitor.up":
				pages.MonitorChanged(ctx, a.ProjectID, a.MonitorID, false)
			default:
				pages.Touch(a.ProjectID)
			}
		},
		Created: func(ctx context.Context, projectID int64, monitorID, name string) {
			pages.EnsureDefault(ctx, projectID, monitorID, name)
		},
	}
	up.Mount(mux, srv.Guard, o.baseURL)
	srv.Register(mux)
	if os.Getenv("PLATFORM_UPTIME_OFF") != "1" { // a press or screenshot server with made-up checks
		go up.Run(ctx)
	}

	maps := &errtrack.Maps{Meta: st.meta, Dir: o.dataDir}
	errs := &errtrack.Processor{Meta: st.meta, Events: st.events, Maps: maps, Alert: func(ctx context.Context, a errtrack.Alert) {
		// one alert per new or regressed issue and environment (14.8), through the hub
		what, sev := "New issue", "warning"
		if a.Regressed {
			what = "Came back"
		}
		tell.Gate(ctx, "new_error", notify.Signal{ProjectID: a.ProjectID, Source: "errors", SourceRef: a.IssueID, DedupKey: "error:" + a.IssueID + ":" + a.Environment + map[bool]string{true: ":regressed:" + a.Release, false: ":new"}[a.Regressed],
			Severity: sev, Firing: true, Title: fmt.Sprintf("%s in %s: %s", what, a.Environment, a.Title),
			Summary: strings.TrimSpace(fmt.Sprintf("%s %s", a.Culprit, map[bool]string{true: "(release " + a.Release + ")", false: ""}[a.Release != ""])),
			Link:    fmt.Sprintf("/p/%d/errors/%s?env=%s", a.ProjectID, a.IssueID, a.Environment)})
	}}
	errCap := &errtrack.Capture{Meta: st.meta, Log: st.log, Queue: st.queue,
		Visitor: func(ctx context.Context, pid int64, page string, r *http.Request, at time.Time) string {
			v, _ := cap.Salts.VisitorHash(ctx, pid, page, clientip.Of(r), r.UserAgent(), at)
			return v
		}}
	errCap.Register(mux)
	errAPI := &errtrack.API{Meta: st.meta, Events: st.events, BaseURL: o.baseURL, Who: server.UserID, Maps: maps}
	errAPI.Mount(mux, srv.Guard)
	w := &ingest.Worker{Meta: st.meta, Events: st.events, Log: st.log, Queue: st.queue,
		Blocked: func(ctx context.Context, pid int64, ids []string) map[string]bool {
			return admin.Blocked(ctx, st.meta.DB(), pid, ids)
		},
		Handlers: map[string]func(context.Context, store.QueueMessage, []byte) error{"errors": errs.Process}}
	go w.Run(ctx)
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				st.log.Sweep(7)
				// once a day: recordings past their project's retention, and orphaned folders
				if duck != nil && time.Now().Hour() == 3 {
					rep.Sweep(ctx)
				}
			}
		}
	}()

	// saved insights, dashboards and scheduled reports run their questions through the same compiler
	runQuery := func(ctx context.Context, projectID int64, raw json.RawMessage) (any, error) {
		spec, err := query.Parse(raw)
		if err != nil {
			return nil, err
		}
		spec.PathRules = webgoals.PathRules(st.meta.DB(), projectID)
		spec.RolledUntil, spec.RolledTZ = query.Rolled(st.meta.DB(), projectID, "production")
		plans, err := query.Compile(spec, store.Scope{ProjectID: projectID, Environment: "production"})
		if err != nil {
			return nil, err
		}
		return st.events.Query(ctx, plans, store.Limits{Timeout: 30 * time.Second, MaxRows: 50000})
	}
	// asking in a sentence (PRD 17.11): off until an admin sets an OpenAI-compatible model
	askSvc := &ask.Service{Meta: st.meta.DB(), Events: st.events.DB(), Sealer: sealer, Run: runQuery,
		Admin:  func(r *http.Request) bool { w := server.WhoOf(r); return w != nil && w.Admin },
		UserID: server.UserID}
	askSvc.Mount(mux, ask.Guard(srv.Guard), srv.Person)
	ins := &insights.API{DB: st.meta.DB(), BaseURL: o.baseURL, Who: server.UserID, Run: runQuery, EmailReady: o.smtpURL != "",
		Mail: func(ctx context.Context, to []string, subject, text, html string) error {
			_, err := notify.SendMail(ctx, hub.Mail, to, subject, text, html, nil)
			return err
		}}
	ins.Mount(mux, srv.Guard)
	ins.Start(ctx)
	// the weekly check-up and "something big" emails (Databuddy PRD PI-1 to PI-3, PI-6)
	cu := &checkup.Service{DB: st.meta.DB(), BaseURL: o.baseURL, Run: runQuery}
	// plain wording from the server's own model, when it has one (no team keys); checked for new numbers
	cu.Words = func(ctx context.Context, system, user string) (string, error) { return askSvc.Words(ctx, system, user) }
	if o.smtpURL != "" {
		cu.Mail = func(ctx context.Context, to []string, subject, text, html string) error {
			_, err := notify.SendMail(ctx, hub.Mail, to, subject, text, html, nil)
			return err
		}
	}
	cu.Mount(mux, server.UserID, srv.Guard)
	cu.MountHealth(mux, srv.Guard)
	cap.Refused = cu.Refused
	cu.Start(ctx)
	// AI agents (Databuddy PRD DD-1): crawler reads reported by a site's server, and the page
	(&aiagents.API{DB: st.meta.DB(), Project: cap.ProjectForKey, Run: runQuery}).Mount(mux, srv.Guard)
	pk := &passkey.Service{DB: st.meta.DB(), BaseURL: o.baseURL, Secure: strings.HasPrefix(o.baseURL, "https://"), Who: server.UserID}
	srv.Passkeys = pk
	pk.Mount(mux, srv.Person)
	incidents := &incident.Service{DB: st.meta.DB()}
	if man, err := scripts.Load(); err == nil {
		mux.Handle("GET /s/", scripts.Handler(man, nil)) // the incident middleware serves the empty script when it's off
	}
	incidents.Mount(mux, srv.Person, server.WhoOf)
	// a second step at sign-in (security PRD 4.1, B11): authenticator apps and recovery codes;
	// admins of real data must have one; a sign-in from a new device or country is emailed
	second := &mfa.Service{DB: st.meta.DB(), Sealer: sealer, Issuer: "Clearlook", Secure: strings.HasPrefix(o.baseURL, "https://"), Who: server.WhoOf,
		Required: nil} // a second step is optional: asked at sign-in only once someone sets one up
	second.Mount(mux, srv.Person)
	insights.Seal, insights.Open = sealer.Seal, sealer.Open
	if sealer.Outside {
		slog.Info("secrets: sealed with a key kept outside the data directory")
	}
	second.MountLock(mux)
	srv.MFARequired = second.Required
	if g := geo.Default(); g != nil {
		auth.Country = g.Country
	}
	auth.OnNewSignIn = func(ctx context.Context, uid int64, device, country string) {
		var email string
		if st.meta.DB().QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, uid).Scan(&email) != nil || hub.Mail.URL == "" {
			return
		}
		where := country
		if where == "" {
			where = "an unknown place"
		}
		e := mailtpl.Email{Preheader: "If this was you, there's nothing to do.", Label: "Security", Title: "New sign-in to Clearlook", Art: "lock",
			Body:     []string{"Someone signed in to your account from a browser or a country you haven't used before. If it was you, there's nothing to do."},
			Rows:     []mailtpl.Row{{Label: "When", Value: time.Now().UTC().Format("2 Jan 2006, 15:04 UTC")}, {Label: "Where", Value: where}, {Label: "Browser", Value: browserName(device)}},
			Button:   &mailtpl.Button{Label: "This wasn't me", URL: second.LockLink(ctx, strings.TrimSuffix(o.baseURL, "/"), uid)},
			Footnote: "We send this for every sign-in from a new device or country, so nobody can get in quietly."}
		html, text := mailtpl.Render(o.baseURL, e)
		if _, err := notify.SendMail(ctx, hub.Mail, []string{email}, "New sign-in to Clearlook", text, html, nil); err != nil {
			slog.Warn("new sign-in email not sent", "err", err)
		}
	}
	inst := &instance.API{DB: st.meta.DB(), DataDir: o.dataDir, BaseURL: o.baseURL, Sealer: sealer, Who: server.WhoOf, Dev: o.dev,
		// restart through a clean shutdown (stores closed and checkpointed), then main runs the binary again
		Restart: func() {
			go func() {
				time.Sleep(700 * time.Millisecond) // let the answer reach the browser
				restartRequested.Store(true)
				stop()
			}()
		}}
	inst.Fixed.Domain, inst.Fixed.TLS, inst.Fixed.SMTP = o.fixedDomain, o.fixedTLS, o.fixedSMTP
	inst.Mount(mux, srv.Person)
	srv.Wizard.Address = !o.dev && !o.fixedDomain && o.domain == "" && !strings.HasPrefix(o.baseURL, "https://")
	srv.Wizard.Email = !o.dev && o.smtpURL == ""
	srv.Legal.Shared, srv.Legal.Operator, srv.Legal.Contact, srv.Legal.Region = o.shared, o.operator, o.contact, o.region

	(&webgoals.API{DB: st.meta.DB(), Who: server.UserID}).Mount(mux, srv.Guard)
	(&notes.API{DB: st.meta.DB(), Who: server.UserID}).Mount(mux, srv.Guard)
	(&releases.API{DB: st.meta.DB()}).Mount(mux, srv.Guard)
	(&releases.GitHub{API: releases.API{DB: st.meta.DB()}, BaseURL: o.baseURL, Seal: sealer.Seal, Open: sealer.Open}).Mount(mux, srv.Guard)
	// revenue by source: payment providers connect by webhook and signing secret, never their API key
	geo.Places(st.meta.DB(), srv.Guard, mux)
	(&revenue.API{DB: st.meta.DB(), BaseURL: o.baseURL, Seal: sealer.Seal, Open: sealer.Open, Salt: func(p int64) string { return revenue.ProjectSalt(context.Background(), st.meta.DB(), p) },
		Visitors: revenueVisitors(duck)}).Mount(mux, revenue.Guard(srv.Guard))
	// a confirmed payment with a visitor is a $payment event, so funnels can end in a payment
	revenue.OnPaid = func(ctx context.Context, e revenue.PaidEvent) {
		at := e.PaidAt.UnixMilli()
		ev := store.Event{ID: uuid.Must(uuid.NewV7()).String(), Event: "$payment", Timestamp: at, ClientTimestamp: at, ReceivedAt: time.Now().UnixMilli(), TsStatus: "ok",
			DeviceID: e.VisitorID, UserID: e.UserID, SessionID: lastVisit(ctx, duck, e.ProjectID, e.VisitorID, e.PaidAt), TrackingMode: "consent_free", AccountIDs: map[string]string{}, Lib: "revenue",
			Properties: map[string]any{"$amount": revenue.Major(e.AmountMinor, e.Currency), "$currency": e.Currency, "$provider": e.Provider}}
		if _, err := st.events.Append(ctx, uuid.NewString(), store.Scope{ProjectID: e.ProjectID, Environment: e.Environment}, []store.Event{ev}); err != nil {
			slog.Warn("payment event", "project_id", e.ProjectID, "err", err)
		}
	}
	go func() {
		if n, err := revenue.BackfillPaidEvents(ctx, st.meta.DB()); err != nil {
			slog.Warn("payment events backfill", "err", err)
		} else if n > 0 {
			slog.Info("payment events backfilled", "payments", n)
		}
	}()
	(&aiactions.API{DB: st.meta.DB(), App: mux}).Mount(mux, srv.Guard)
	(&imports.API{CopyErase: copyErase, DB: st.meta.DB(), Events: st.events, Who: server.UserID, App: mux, LinkBase: strings.TrimSuffix(o.baseURL, "/") + "/l/"}).Mount(mux, srv.Guard)
	if duck != nil {
		rep.Mount(mux, srv.Guard, server.UserID, server.RoleOf)
		srv.ReplayLink = rep.LiveLink
	}
	(&shares.API{DB: st.meta.DB(), Events: st.events, BaseURL: o.baseURL, MAC: sealer.MAC, Who: server.UserID}).Mount(mux, srv.Guard)
	adm := &admin.API{Shared: o.shared, CopyErase: copyErase, Meta: st.meta, Events: st.events, BaseURL: o.baseURL, Mail: hub.Mail, Sealer: sealer, Person: srv.Person, Who: server.WhoOf, DataDir: o.dataDir,
		AIEnabled: func(context.Context) bool { return aiOn }, DSNKey: errAPI.DSNKey}
	adm.ReplayDelete = rep.Delete // an erasure removes the person's recordings too
	// the safety switch ("Your own Cloudflare" PRD 7.5): disk over 80% or ingest queue over half
	// full for 15 minutes puts new hosted sites on a waitlist
	siteGate := &shared.SiteGate{DB: st.meta.DB(), Shared: o.shared, DataDir: o.dataDir, Admit: adm.AdmitSite,
		Busy: func() bool { return st.queue.Depth() > o.queueBound/2 }}
	adm.SiteGate = siteGate
	go siteGate.Run(ctx)
	// the operator's cost page (PRD 7.7), and finished recordings packed into our own R2 bucket,
	// one object each (PRD 7.6); without PLATFORM_R2_* recordings stay on disk
	costPage := &costs.Service{Meta: st.meta.DB(), Admin: func(r *http.Request) bool { w := server.WhoOf(r); return w != nil && w.Admin }}
	if o.shared {
		costPage.Gate = func(ctx context.Context) (bool, []string, int) {
			closed, why := siteGate.Closed()
			return closed, why, siteGate.Waiting(ctx)
		}
	}
	costPage.Mount(mux, srv.Person)
	// "Your own Cloudflare": a site's collector, paired with a code; its key signs questions and
	// lets capture believe the visitor details on events it passes on
	coll := &collector.Service{DB: st.meta.DB(), BaseURL: o.baseURL, Seal: sealer.Seal, Open: sealer.Open, WriteKey: adm.SnippetKeyFor, UserID: server.UserID, Local: o.dev}
	coll.Mount(mux, collector.Guard(srv.Guard))
	cap.CollectorKey = coll.KeyFor
	srv.WebRemote = coll.WebQuery
	if ep, bkt := os.Getenv("PLATFORM_R2_ENDPOINT"), os.Getenv("PLATFORM_R2_BUCKET"); ep != "" && bkt != "" && duck != nil {
		b, err := replay.NewS3Bucket(ep, bkt, os.Getenv("PLATFORM_R2_ACCESS_KEY_ID"), os.Getenv("PLATFORM_R2_SECRET_ACCESS_KEY"))
		if err != nil {
			slog.Error("replay bucket", "err", err)
		} else {
			rep.Archive = &replay.Archive{Bucket: b, Ops: costPage.CountR2}
			go rep.RunArchive(ctx)
		}
	}
	// "Am I safe?" (PRD 31): passive checks once a day and on demand; a new serious problem alerts
	sec := &security.Service{DB: st.meta.DB(), Events: st.events.DB(), UserID: server.UserID, Checker: &security.Checker{AllowLocal: o.dev},
		Changed: func(ctx context.Context, projectID int64, r security.Report, fresh []security.Finding) {
			tell.Gate(ctx, "security", notify.Signal{ProjectID: projectID, Source: "security", SourceRef: fresh[0].ID, DedupKey: "security:" + fresh[0].ID,
				Severity: "warning", Firing: true, Title: r.Host + ": " + fresh[0].Title, Summary: fresh[0].Why + " " + fresh[0].Fix, Link: fmt.Sprintf("/p/%d/security", projectID)})
		},
		// a domain lapsed (3 failed daily re-checks) opens an alert; verifying it again resolves it (PRD 31.5)
		Notice: func(ctx context.Context, projectID int64, key, severity, title, summary string) {
			tell.Gate(ctx, "security", notify.Signal{ProjectID: projectID, Source: "security", SourceRef: key, DedupKey: "security:" + key,
				Severity: severity, Firing: severity != "info", Title: title, Summary: summary, Link: fmt.Sprintf("/p/%d/security", projectID)})
		}}
	sec.Mount(mux, security.Guard(srv.Guard))
	go sec.Run(ctx)
	go sec.RunInventory(ctx)
	// "Store a copy in your own space" (PRD 39): every 6 hours to the team's bucket, AWS or Drive
	// full detail: self-hosting keeps 90 days here (older windows leave for a copy if there is one);
	// the shared instance keeps 30 days of raw events for everyone and daily totals for 13 months.
	// Storage is cheap (about 13 bytes an event); receiving and answering traffic is the cost.
	hotDays, freeDays, rollupMonths := 90, 0, 0
	if o.shared {
		hotDays, freeDays, rollupMonths = 30, 30, 13
		if v, err := strconv.Atoi(os.Getenv("PLATFORM_FREE_DAYS")); err == nil && v >= 1 {
			freeDays = v
		}
	}
	if v, err := strconv.Atoi(os.Getenv("PLATFORM_HOT_DAYS")); err == nil && v >= 1 {
		hotDays = v
	}
	exp := &export.Engine{Meta: st.meta.DB(), Events: st.events.DB(), Sealer: sealer, DataDir: o.dataDir, AllowLocal: o.dev, HotDays: hotDays, FreeDays: freeDays, RollupMonths: rollupMonths,
		AWS:    export.AWS{AccessKeyID: os.Getenv("PLATFORM_AWS_ACCESS_KEY_ID"), SecretAccessKey: os.Getenv("PLATFORM_AWS_SECRET_ACCESS_KEY"), AccountID: os.Getenv("PLATFORM_AWS_ACCOUNT_ID")},
		Google: export.Google{ClientID: os.Getenv("PLATFORM_GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("PLATFORM_GOOGLE_CLIENT_SECRET"), RedirectURL: strings.TrimSuffix(o.baseURL, "/") + "/oauth/google/callback"},
		Cloudflare: export.Cloudflare{ClientID: os.Getenv("PLATFORM_CLOUDFLARE_CLIENT_ID"), ClientSecret: os.Getenv("PLATFORM_CLOUDFLARE_CLIENT_SECRET"),
			RedirectURL: strings.TrimSuffix(o.baseURL, "/") + "/oauth/cloudflare/callback", Scopes: os.Getenv("PLATFORM_CLOUDFLARE_SCOPES")},
		Notice: func(ctx context.Context, projectID int64, key, severity, title, summary string) {
			tell.Gate(ctx, "export", notify.Signal{ProjectID: projectID, Source: "export", SourceRef: key, DedupKey: key,
				Severity: severity, Firing: severity != "info", Title: title, Summary: summary, Link: fmt.Sprintf("/p/%d/settings?tab=copy", projectID)})
		}}
	(&export.API{E: exp, BaseURL: o.baseURL, Shared: o.shared, TemplateURL: os.Getenv("PLATFORM_AWS_TEMPLATE_URL"), Person: srv.Person, UserID: server.UserID,
		Operator: func(r *http.Request) bool { w := server.WhoOf(r); return w != nil && w.Admin }}).Mount(mux, export.Guard(srv.Guard))
	expRef = exp
	st.events.ReadBack = exp.ReadBack // questions over days moved to a team's own copy read its files
	go exp.Run(ctx)
	adm.NewSite = func(ctx context.Context, projectID int64, site string, userID int64) {
		up.WatchSite(ctx, projectID, site)
		sec.Run1(ctx, projectID, site)
		var email string
		if st.meta.DB().QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, userID).Scan(&email) == nil {
			hub.AddEmailChannel(ctx, projectID, email)
		}
	}
	adm.Mount(mux, srv.Guard)
	// sign-up and sign-in by email code, the waitlist and the automatic pause (PRD 34.4, 34.5)
	signups := &shared.Service{DB: st.meta.DB(), Mail: hub.Mail, BaseURL: o.baseURL, Secure: strings.HasPrefix(o.baseURL, "https://"),
		Shared: o.shared, Dev: o.dev, PerDay: o.emailPerDay, DataDir: o.dataDir,
		ActiveTenants: func(ctx context.Context) (int, error) { return activeTenants(ctx, st) },
		Google:        shared.GoogleLogin{ClientID: os.Getenv("PLATFORM_GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("PLATFORM_GOOGLE_CLIENT_SECRET")}}
	export.SignInCallback = signups.GoogleCallback
	// Search Console (Databuddy PRD DD-2): read-only, on the same Google client and callback address
	gscAPI := &gsc.API{DB: st.meta.DB(), Events: duck, BaseURL: o.baseURL, ClientID: os.Getenv("PLATFORM_GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("PLATFORM_GOOGLE_CLIENT_SECRET"),
		Seal: sealer.Seal, Open: sealer.Open, UserID: server.UserID}
	gscAPI.Mount(mux, srv.Guard)
	export.MoreCallbacks = append(export.MoreCallbacks, gscAPI.Callback)
	// the integrations hub (Databuddy PRD DD-6): what is connected, in one read
	(&integrations.API{DB: st.meta.DB()}).Mount(mux, srv.Guard)
	// feature flags (feature flags PRD FX-1 to FX-3): stored in SQLite, published in the save, served from memory
	flagStore := &featureflags.Store{DB: st.meta.DB(), Events: st.events.DB(), Members: func(ctx context.Context, project, cohort int64, limit int) ([]string, error) {
		rows, err := st.events.DB().QueryContext(ctx, `SELECT person FROM cohort_members WHERE project_id = ? AND cohort_id = ? LIMIT ?`, uint64(project), cohort, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var p string
			rows.Scan(&p)
			out = append(out, p)
		}
		return out, rows.Err()
	}}
	go flagStore.RunGroups(ctx)
	(&featureflags.API{Store: flagStore, UserID: server.UserID, Project: cap.ProjectForKey, Country: func(r *http.Request) string {
		// the same answer capture gives: a trusted proxy's header, else the built-in lookup
		if o.geoHeader != "" && clientip.FromTrustedProxy(r) {
			if c := strings.ToUpper(strings.TrimSpace(r.Header.Get(o.geoHeader))); len(c) == 2 {
				return c
			}
		}
		return geo.Default().Country(clientip.Of(r))
	}}).Mount(mux, srv.Guard)
	// PostHog SDKs pointed at Clearlook get the real flags from /decide/ and /flags/ (FX-5)
	cap.Flags = func(ctx context.Context, project int64, ask capture.FlagAsk) []capture.FlagAnswer {
		pub, err := flagStore.Ruleset(ctx, project)
		if err != nil {
			return nil
		}
		c := featureflags.Context{DeviceID: ask.DeviceID, UserID: ask.UserID, AccountID: ask.AccountID, Properties: ask.Properties, Now: time.Now(), Groups: flagStore.GroupsFor(project, ask.UserID, ask.DeviceID)}
		out := make([]capture.FlagAnswer, 0, len(pub.Ruleset.Flags))
		for k, f := range pub.Ruleset.Flags {
			r := featureflags.Evaluate(pub.Ruleset, k, c)
			out = append(out, capture.FlagAnswer{Key: k, Variant: r.Variant, Reason: r.Reason, Kind: f.Kind, On: featureflags.On(f, r), Payload: r.Payload, Version: pub.Ruleset.Version})
		}
		return out
	}
	// moving a site to another organisation with all its data (Databuddy PRD DD-9)
	(&transfer.API{DB: st.meta.DB(), BaseURL: o.baseURL, UserID: server.UserID,
		Admin: func(r *http.Request) bool { w := server.WhoOf(r); return w != nil && w.Admin }}).Mount(mux, srv.Guard, srv.Person)
	signups.Mount(mux, srv.Person, func(r *http.Request) bool { w := server.WhoOf(r); return w != nil && w.Admin })
	go signups.Run(ctx)
	// revenue by source: daily exchange rates, so payments show in one currency (PLATFORM_FX_OFF=1 stops the fetch)
	if os.Getenv("PLATFORM_FX_OFF") != "1" {
		go revenue.RunRates(ctx, st.meta.DB())
	}
	// the shared instance's per-team limits (PRD 34.4.3); off on a self-hosted install
	quota.Enabled = o.shared
	meter := &quota.Meter{DB: st.meta.DB(), Mail: hub.Mail, BaseURL: o.baseURL, AllowMail: signups.AllowAlertEmail}
	meter.Mount(mux, srv.Person, server.WhoOf)
	cap.Quota, errCap.Quota, rep.Quota, tel.Quota = meter, meter, meter, meter
	go meter.Run(ctx)
	// nightly encrypted backups (PRD 34.4.5); off until --backup-url is set
	bk := &backup.Service{Cfg: o.backup, DataDir: o.dataDir, Meta: st.meta.DB(), Events: duck,
		Mail: func(ctx context.Context, to []string, subject, body string) error {
			if hub.Mail.URL == "" {
				return nil
			}
			html, text := mailtpl.Render(o.baseURL, mailtpl.Email{Label: "Your server", Title: subject, Body: strings.Split(body, "\n\n"), Art: "activity",
				Button: &mailtpl.Button{Label: "Open server settings", URL: strings.TrimSuffix(o.baseURL, "/") + "/settings?tab=server"}})
			_, err := notify.SendMail(ctx, hub.Mail, to, subject, text, html, nil)
			return err
		}}
	if bk.Cfg.Ready() && bk.Cfg.Recipient != "" {
		go audit.Ship(ctx, st.meta.DB(), bk.PutEncrypted)
	}
	mountBackups(mux, srv, bk)
	go bk.Run(ctx)
	sample := &demo.Service{DB: st.meta.DB(), Handler: mux, Events: st.events, BaseURL: o.baseURL, Who: server.WhoOf, Clean: os.Getenv("PLATFORM_SAMPLE_CLEAN") == "1"}
	sample.Mount(mux, srv.Person)
	go func() {
		time.Sleep(5 * time.Second) // let the ingest worker start first
		sample.Resume(ctx)
		sample.Run(ctx) // keeps the sample's charts running up to now
	}()
	adm.SyncAllAliases(ctx)
	if err := adm.ReplayLedger(ctx); err != nil {
		slog.Warn("erasure ledger replay", "err", err)
	}

	short := &links.Service{Meta: st.meta, Capture: cap, Salts: cap.Salts, BaseURL: o.baseURL, SafeKey: os.Getenv("SAFE_BROWSING_API_KEY")}
	short.PageFor = pages.PageFor
	short.Start(ctx)
	// the operator's abuse queue (PRD 34.4.7)
	(&abuse.Service{DB: st.meta.DB(), Mail: hub.Mail, BaseURL: o.baseURL, Who: server.WhoOf,
		LinkChanged: func(context.Context, string) { short.ForgetAll() },
		PageChanged: func(ctx context.Context, projectID int64) { pages.Rerender(ctx, projectID) },
		TeamChanged: func(ctx context.Context, orgID int64) {
			cap.Forget()
			short.ForgetAll()
			rows, err := st.meta.DB().QueryContext(ctx, `SELECT id FROM projects WHERE organisation_id = ?`, orgID)
			if err != nil {
				return
			}
			var ids []int64
			for rows.Next() {
				var id int64
				rows.Scan(&id)
				ids = append(ids, id)
			}
			rows.Close()
			for _, id := range ids {
				pages.Rerender(ctx, id)
			}
		}}).Mount(mux, srv.Person)
	(&links.API{S: short, Events: st.events, Who: server.UserID}).Mount(mux, srv.Guard)
	// short links answer first (link domains and /l/), then status pages, then the app
	// a full disk (PRD SH-23): email the install's admins at 80% and 90%, refuse capture at 95%
	guard := &diskguard.Guard{DataDir: mustAbs(o.dataDir), Meta: st.meta.DB(), Events: st.events.DB(),
		Mail: func(ctx context.Context, to []string, subject, body string) error {
			if hub.Mail.URL == "" {
				return nil
			}
			parts := strings.Split(body, "\n\n")
			html, text := mailtpl.Render(o.baseURL, mailtpl.Email{Label: "Your server", Title: subject, Body: parts, Art: "activity",
				Button: &mailtpl.Button{Label: "Open server settings", URL: strings.TrimSuffix(o.baseURL, "/") + "/settings?tab=server"}})
			_, err := notify.SendMail(ctx, hub.Mail, to, subject, text, html, nil)
			return err
		}}
	go guard.Run(ctx)
	mux.HandleFunc("GET /api/instance/limits", srv.Person(func(w http.ResponseWriter, r *http.Request) {
		if who := server.WhoOf(r); who == nil || !who.Admin {
			http.Error(w, `{"code":"forbidden","message":"Only the owner of this install can see this."}`, http.StatusForbidden)
			return
		}
		guard.Limits(w, r)
	}))
	// /metrics and the doctor's view of this install (PRD SH-32)
	ops := &opsInfo{version: version, commit: commit, o: o, meta: st.meta.DB(), mailOn: func() bool { return hub.Mail.URL != "" }, queueDepth: st.queue.Depth, diskLevel: guard.Status,
		waiting: func(ctx context.Context) (int, time.Time) {
			var n int
			var oldest sql.NullString
			st.meta.DB().QueryRowContext(ctx, `SELECT count(*), min(received_at) FROM batch_log_index WHERE processed_at IS NULL`).Scan(&n, &oldest)
			t, _ := time.Parse(time.RFC3339Nano, oldest.String)
			return n, t
		}}
	mux.HandleFunc("GET /metrics", ops.metrics)
	mux.HandleFunc("GET /api/instance/doctor", ops.doctorInfo)
	// a crash in any page shows the Kit error page (an API answer stays JSON)
	handler := countRequests(server.SafeHeaders(incidents.Middleware(ratelimit.Middleware(errpage.Recover(short.Redirect(pages.Public(guard.Gate(mux))))))))
	sample.Outer = handler
	if o.tlsMode != "off" {
		fmt.Printf("\n  platform %s, tiny mode\n  data     %s\n  open     %s (HTTPS %s, %s)\n", version, mustAbs(o.dataDir), o.baseURL, o.tlsMode, o.httpsAddr)
		printSetupLink(ctx, srv, o)
		tm := &tlsauto.Manager{Mode: o.tlsMode, Domain: o.domain, Email: o.acmeEmail, CA: o.acmeCA, CertFile: o.tlsCert, KeyFile: o.tlsKey,
			HTTPAddr: o.httpAddr, HTTPSAddr: o.httpsAddr, DB: st.meta.DB()}
		err := tm.Serve(ctx, handler)
		if err == nil || !strings.Contains(err.Error(), "listen on") {
			return err
		}
		// ports 80/443 could not be opened (permissions, or something else holds them): keep the
		// install reachable over plain HTTP so the owner can fix it, instead of exiting
		slog.Error("HTTPS could not start; serving plain HTTP instead", "err", err, "addr", o.addr)
		fmt.Printf("\n  HTTPS could not start (%v).\n  Serving plain HTTP on %s so you can fix it.\n\n", err, o.addr)
	}
	ln, err := net.Listen("tcp", o.addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", o.addr, err)
	}
	hs := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, ErrorLog: quietServerLog()}
	go func() {
		<-ctx.Done()
		sc, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hs.Shutdown(sc)
	}()

	fmt.Printf("\n  platform %s, tiny mode\n  data     %s\n  open     %s\n", version, mustAbs(o.dataDir), o.baseURL)
	printSetupLink(ctx, srv, o)
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func printSetupLink(ctx context.Context, srv *server.Server, o opts) {
	if !o.dev {
		if link, err := srv.MakeSetupLink(ctx); err == nil && link != "" {
			fmt.Printf("\n  Make the owner account with this link. It works once, for 24 hours:\n  %s\n", link)
		}
	}
	fmt.Println()
}

// health asks the running server whether it is ready (for container health checks; the image has
// no curl). Plain HTTP on --addr, or the HTTP listener when built-in HTTPS is on (a redirect counts).
func health(args []string) error {
	o, err := flags("health", args)
	if err != nil {
		return err
	}
	c := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	addrs := []string{o.addr}
	if o.tlsMode != "off" {
		addrs = append([]string{o.httpAddr}, addrs...)
	}
	for _, a := range addrs {
		if strings.HasPrefix(a, ":") {
			a = "127.0.0.1" + a
		}
		res, err := c.Get("http://" + a + "/readyz")
		if err != nil {
			continue
		}
		res.Body.Close()
		if res.StatusCode < 400 {
			return nil
		}
	}
	return errors.New("not ready")
}

// dataLock holds the data directory's .lock for the life of the process
var dataLock *os.File

// restartRequested: the setup wizard changed settings the listeners depend on
var restartRequested atomic.Bool

// reexec runs the same binary with the same arguments in this process's place.
func reexec() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Println("\n  restarting with the new settings")
	if dataLock != nil {
		syscall.Flock(int(dataLock.Fd()), syscall.LOCK_UN)
		dataLock.Close()
	}
	return syscall.Exec(exe, os.Args, os.Environ())
}

// repair removes events stored twice (same project, environment and id; the earliest arrival
// stays). Run it with the server stopped: the event store has one writer.
func repair(args []string) error {
	o, err := flags("repair", args)
	if err != nil {
		return err
	}
	ctx := context.Background()
	events, _, err := tiny.OpenEvents(ctx, o.dataDir, o.duckMemoryMB, o.duckThreads)
	if err != nil {
		return fmt.Errorf("open the event store (is the server still running?): %w", err)
	}
	defer events.Close()
	for _, t := range []struct{ table, order string }{{"events", "received_at"}, {"error_events", "received_at"}} {
		res, err := events.DB().ExecContext(ctx, `DELETE FROM `+t.table+` WHERE rowid IN (
			SELECT rowid FROM (SELECT rowid, row_number() OVER (PARTITION BY project_id, environment, id ORDER BY `+t.order+`, rowid) AS n FROM `+t.table+`) WHERE n > 1)`)
		if err != nil {
			return fmt.Errorf("%s: %w", t.table, err)
		}
		n, _ := res.RowsAffected()
		fmt.Printf("  %s: removed %d stored twice\n", t.table, n)
	}
	_, err = events.DB().ExecContext(ctx, `CHECKPOINT`)
	return err
}

func setupLink(args []string) error {
	o, err := flags("setup-link", args)
	if err != nil {
		return err
	}
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, o.dataDir)
	if err != nil {
		return err
	}
	defer meta.Close()
	srv := &server.Server{Meta: meta, BaseURL: o.baseURL, NeedsSetupLink: true}
	link, err := srv.MakeSetupLink(ctx)
	if err != nil {
		return err
	}
	if link == "" {
		fmt.Println("This install already has an owner. Sign in, or ask an owner for an invitation.")
		return nil
	}
	fmt.Printf("Open this link to make the owner account. It works once, for 24 hours:\n\n  %s\n\n", link)
	return nil
}

func mustAbs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// uptimeSignal turns an uptime state change into a hub signal (PRD 28.5: down and heartbeat are
// critical; certificate and domain warnings are warnings; recovery resolves the same alert).
func uptimeSignal(a uptime.Alert) notify.Signal {
	s := notify.Signal{ProjectID: a.ProjectID, Source: "uptime", SourceRef: a.MonitorID, DedupKey: "uptime:" + a.MonitorID,
		Severity: "critical", Firing: true, Summary: a.Summary, Link: fmt.Sprintf("/p/%d/uptime/%s", a.ProjectID, a.MonitorID)}
	switch a.Event {
	case "monitor.up":
		s.Firing = false
	case "monitor.ssl_expiring", "monitor.domain_expiring":
		s.DedupKey, s.Severity = "uptime:"+a.MonitorID+":"+a.Event, "warning"
		s.Title = a.Name + ": renewal due"
	case "heartbeat.late":
		s.Title = a.Name + " did not check in"
	case "heartbeat.failed":
		s.Title = a.Name + " failed"
	default:
		s.Title = a.Name + " is down"
	}
	return s
}

// orName is how a person shows in history: their name, or their email
func orName(w *auth.Who) string {
	if w.Name != "" {
		return w.Name
	}
	return w.Email
}

// activeTenants: organisations with a project that received an event in the last 30 days
func activeTenants(ctx context.Context, st *stores) (int, error) {
	rows, err := st.events.Query(ctx, []store.Plan{{SQL: `SELECT DISTINCT project_id FROM events WHERE timestamp > now() - INTERVAL 30 DAY`}}, store.Limits{Timeout: 30 * time.Second, MaxRows: 100000})
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	orgs := map[int64]bool{}
	for _, r := range rows[0] {
		var oid int64
		if st.meta.DB().QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, r["project_id"]).Scan(&oid) == nil {
			orgs[oid] = true
		}
	}
	return len(orgs), nil
}

// envInt reads a whole number from the environment, or gives def when it is unset or not a number.
func envInt(k string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(k))); err == nil {
		return n
	}
	return def
}

// browserName turns a user agent into words like "Chrome on macOS".
func browserName(ua string) string {
	b, osName := "A browser", ""
	for _, x := range [][2]string{{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, x[0]) {
			b = x[1]
			break
		}
	}
	for _, x := range [][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Mac OS X", "macOS"}, {"Windows", "Windows"}, {"Linux", "Linux"}} {
		if strings.Contains(ua, x[0]) {
			osName = x[1]
			break
		}
	}
	if osName == "" {
		return b
	}
	return b + " on " + osName
}

// revenueVisitors: each paying visitor's value for an event dimension, from their first event
// (the Web page's Revenue metric splits countries, devices and browsers by it)
// lastVisit: the payer's latest visit at or before the payment, so a funnel (steps within one
// visit) can end in the payment. Empty when the visitor has none.
func lastVisit(ctx context.Context, duck *sql.DB, project int64, device string, at time.Time) string {
	if duck == nil || device == "" {
		return ""
	}
	var id sql.NullString
	duck.QueryRowContext(ctx, `SELECT session_id FROM events WHERE project_id = ? AND device_id = ? AND session_id != '' AND event != '$payment' AND timestamp <= ? ORDER BY timestamp DESC LIMIT 1`,
		uint64(project), device, at.UTC()).Scan(&id)
	return id.String
}

func revenueVisitors(duck *sql.DB) func(ctx context.Context, project int64, ids []string, dim string) (map[string]string, error) {
	return func(ctx context.Context, project int64, ids []string, dim string) (map[string]string, error) {
		out := map[string]string{}
		expr := query.DimensionSQL(dim)
		if duck == nil || expr == "" {
			return out, nil
		}
		for i := 0; i < len(ids); i += 400 {
			part := ids[i:min(i+400, len(ids))]
			args := []any{uint64(project)}
			for _, id := range part {
				args = append(args, id)
			}
			rows, err := duck.QueryContext(ctx, `SELECT device_id, arg_min(`+expr+`, timestamp) FROM events WHERE project_id = ? AND NOT is_bot AND device_id IN (`+
				strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`) GROUP BY 1`, args...)
			if err != nil {
				return out, err
			}
			for rows.Next() {
				var d string
				var v sql.NullString
				rows.Scan(&d, &v)
				out[d] = v.String
			}
			rows.Close()
		}
		return out, nil
	}
}

// incidentEvidence is a status incident's private side (Databuddy PRD IN-5): releases first seen
// in the 6 hours before it or during it, the errors that fired inside it (new ones marked),
// visitors on the site against the same hours a week before, and visitors who hit an error.
func incidentEvidence(meta, duck *sql.DB) func(ctx context.Context, project int64, from, to time.Time) (any, error) {
	type release struct {
		Version   string `json:"version"`
		FirstSeen string `json:"first_seen"`
	}
	type issue struct {
		ID       string `json:"id"`
		ShortID  int    `json:"short_id"`
		Title    string `json:"title"`
		Events   int    `json:"events"`
		Visitors int    `json:"visitors"`
		New      bool   `json:"new"`
	}
	type out struct {
		From            string    `json:"from"`
		To              string    `json:"to"`
		Releases        []release `json:"releases"`
		Errors          []issue   `json:"errors"`
		Visitors        int       `json:"visitors"`
		VisitorsWeekAgo int       `json:"visitors_week_ago"`
		HitError        int       `json:"visitors_with_errors"`
	}
	return func(ctx context.Context, project int64, from, to time.Time) (any, error) {
		from, to = from.UTC(), to.UTC()
		o := out{From: from.Format(time.RFC3339), To: to.Format(time.RFC3339), Releases: []release{}, Errors: []issue{}}
		rows, err := meta.QueryContext(ctx, `SELECT version, first_seen FROM releases WHERE project_id = ? AND first_seen >= ? AND first_seen <= ? ORDER BY first_seen DESC LIMIT 3`,
			project, from.Add(-6*time.Hour).Format(time.RFC3339Nano), to.Format(time.RFC3339Nano))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var r release
			rows.Scan(&r.Version, &r.FirstSeen)
			o.Releases = append(o.Releases, r)
		}
		rows.Close()
		if duck == nil {
			return o, nil
		}
		er, err := duck.QueryContext(ctx, `SELECT issue_id, count(*), count(DISTINCT nullif(device_id, '')) FROM error_events WHERE project_id = ? AND timestamp >= ? AND timestamp < ? GROUP BY 1 ORDER BY 2 DESC LIMIT 5`,
			uint64(project), from, to)
		if err != nil {
			return nil, err
		}
		for er.Next() {
			var i issue
			er.Scan(&i.ID, &i.Events, &i.Visitors)
			o.Errors = append(o.Errors, i)
		}
		er.Close()
		for k := range o.Errors {
			var first string
			meta.QueryRowContext(ctx, `SELECT short_id, title, first_seen FROM issues WHERE id = ?`, o.Errors[k].ID).Scan(&o.Errors[k].ShortID, &o.Errors[k].Title, &first)
			o.Errors[k].New = first >= from.Format(time.RFC3339Nano)
		}
		count := func(q string, a, b time.Time) int {
			var n int
			duck.QueryRowContext(ctx, q, uint64(project), a, b).Scan(&n)
			return n
		}
		seen := `SELECT count(DISTINCT device_id) FROM events WHERE project_id = ? AND NOT is_bot AND timestamp >= ? AND timestamp < ?`
		o.Visitors = count(seen, from, to)
		o.VisitorsWeekAgo = count(seen, from.AddDate(0, 0, -7), to.AddDate(0, 0, -7))
		o.HitError = count(`SELECT count(DISTINCT device_id) FROM error_events WHERE project_id = ? AND device_id <> '' AND timestamp >= ? AND timestamp < ?`, from, to)
		return o, nil
	}
}

// quietServerLog: the web server's own error lines, minus "TLS handshake error from <address>",
// which a proxy or scanner closing a connection early writes thousands of times a day and which
// would put connecting addresses in the log for nothing. Everything else is kept.
func quietServerLog() *log.Logger {
	return log.New(writerFunc(func(p []byte) (int, error) {
		if bytes.Contains(p, []byte("TLS handshake error")) {
			return len(p), nil
		}
		slog.Warn("http", "err", strings.TrimSpace(string(p)))
		return len(p), nil
	}), "", 0)
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
