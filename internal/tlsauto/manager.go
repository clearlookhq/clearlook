// Package tlsauto serves HTTPS itself (32.11.4): certificates from any ACME CA through CertMagic,
// stored in meta.db, for the instance's --domain and, on demand, for custom domains that were
// verified for short links or status pages. Never for any other name a stranger points here.
package tlsauto

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/errpage"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
	"go.uber.org/zap"
)

type Manager struct {
	Mode      string   // auto | manual | off
	Domain    string   // the instance's own name, e.g. stats.example.com
	Also      []string // other names this server always answers for (the bare free app domain, clearlook.link)
	Email, CA string   // ACME account email (optional) and directory URL (default Let's Encrypt)
	CertFile  string   // manual mode
	KeyFile   string
	HTTPAddr  string // :80
	HTTPSAddr string // :443
	DB        *sql.DB

	cfg    *certmagic.Config // handshakes: on demand, limited by allowed()
	eager  *certmagic.Config // names we know about: issued and renewed up front
	cache  *certmagic.Cache
	issuer *certmagic.ACMEIssuer

	mu      sync.RWMutex
	managed map[string]bool
	manual  *tls.Certificate
}

const letsEncrypt = "https://acme-v02.api.letsencrypt.org/directory"

func iso(t time.Time) string { return t.UTC().Format(stamp) }

// allowed: the instance's domain, a live short-link domain, or a verified status-page domain.
func (m *Manager) allowed(ctx context.Context, name string) error {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if name != "" && name == m.Domain {
		return nil
	}
	for _, a := range m.Also {
		if name == a {
			return nil
		}
	}
	var one int
	if m.DB.QueryRowContext(ctx, `SELECT 1 FROM link_domains WHERE hostname = ? AND state = 'live'
		UNION ALL SELECT 1 FROM status_page_domains WHERE hostname = ? AND state IN ('verified','active') LIMIT 1`, name, name).Scan(&one) == nil {
		return nil
	}
	return fmt.Errorf("%s is not a verified domain here", name)
}

func (m *Manager) note(host, state, msg string) {
	m.DB.Exec(`INSERT INTO tls_status (hostname, state, error, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(hostname) DO UPDATE SET state = excluded.state, error = excluded.error, updated_at = excluded.updated_at`,
		host, state, nullIf(msg), iso(time.Now()))
}

func nullIf(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Plain turns an ACME failure into the cause and the fix, in plain words.
func Plain(err string) string {
	e := strings.ToLower(err)
	switch {
	case strings.Contains(e, "provisioning client") || strings.Contains(e, "registering account") && strings.Contains(e, "performing request"):
		return "This server could not reach the certificate authority. Check its internet connection, or the --acme-ca address."
	case strings.Contains(e, "ratelimit") || strings.Contains(e, "rate limit") || strings.Contains(e, "too many"):
		return "The certificate authority's limit was reached. It retries by itself; this can take up to a week."
	case strings.Contains(e, "nxdomain") || strings.Contains(e, "no valid a records") || strings.Contains(e, "dns problem") || strings.Contains(e, "no such host"):
		return "The domain does not point to this server yet. Check its DNS record, then wait a few minutes."
	case strings.Contains(e, "connection refused") || strings.Contains(e, "timeout") || strings.Contains(e, "connect") || strings.Contains(e, "firewall"):
		return "The certificate authority could not reach this server on ports 80 and 443. Open both ports in your firewall."
	case strings.Contains(e, "caa"):
		return "A CAA record on the domain does not allow this certificate authority."
	}
	if len(err) > 200 {
		err = err[:200] + "…"
	}
	return "Issuing a certificate failed: " + err
}

func (m *Manager) setup(ctx context.Context) error {
	certmagic.DefaultACME.Agreed = true
	storage := &Storage{DB: m.DB}
	quiet := zap.NewNop()
	if os.Getenv("TLS_DEBUG") != "" {
		quiet, _ = zap.NewDevelopment()
	}
	m.cache = certmagic.NewCache(certmagic.CacheOptions{
		GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return m.eager, nil },
		Logger:           quiet,
	})
	onEvent := func(ctx context.Context, event string, data map[string]any) error {
		id, _ := data["identifier"].(string)
		switch event {
		case "cert_obtaining":
			m.note(id, "issuing", "")
		case "cert_obtained":
			m.note(id, "ready", "")
			slog.Info("certificate ready", "domain", id)
		case "cert_failed":
			msg := fmt.Sprint(data["error"])
			m.note(id, "failed", Plain(msg))
			slog.Warn("certificate failed", "domain", id, "error", msg)
		case "cached_managed_cert":
			if sans, ok := data["sans"].([]string); ok {
				for _, s := range sans {
					m.note(s, "ready", "")
				}
			}
		}
		return nil
	}
	// CertMagic defers every name to the first handshake when OnDemand is set, so the names we
	// already know go through a second config without it; both share the cache and storage.
	m.eager = certmagic.New(m.cache, certmagic.Config{Storage: storage, Logger: quiet, OnEvent: onEvent})
	m.cfg = certmagic.New(m.cache, certmagic.Config{Storage: storage, Logger: quiet, OnEvent: onEvent,
		OnDemand: &certmagic.OnDemandConfig{DecisionFunc: m.allowed}})
	ca := m.CA
	if ca == "" {
		ca = letsEncrypt
	}
	tpl := certmagic.ACMEIssuer{CA: ca, Email: m.Email, Agreed: true, Logger: quiet}
	// when the listeners are not on 80 and 443 (port forwarding), solve on the ports we own
	if p := port(m.HTTPAddr); p != 0 && p != 80 {
		tpl.AltHTTPPort = p
	}
	if p := port(m.HTTPSAddr); p != 0 && p != 443 {
		tpl.AltTLSALPNPort = p
	}
	m.issuer = certmagic.NewACMEIssuer(m.eager, tpl)
	m.eager.Issuers = []certmagic.Issuer{&noting{ACMEIssuer: m.issuer, m: m}}
	m.cfg.Issuers = m.eager.Issuers
	m.managed = map[string]bool{}
	if m.Domain != "" {
		m.managed[m.Domain] = true
		m.note(m.Domain, "issuing", "")
		if err := m.eager.ManageAsync(ctx, []string{m.Domain}); err != nil {
			return err
		}
	}
	go m.watch(ctx)
	return nil
}

// noting records every failed attempt as it happens: CertMagic itself only reports a failure
// after it has stopped retrying, which can be 30 days later.
type noting struct {
	*certmagic.ACMEIssuer
	m *Manager
}

func (n *noting) Issue(ctx context.Context, csr *x509.CertificateRequest) (*certmagic.IssuedCertificate, error) {
	c, err := n.ACMEIssuer.Issue(ctx, csr)
	if err != nil && ctx.Err() == nil {
		for _, name := range csr.DNSNames {
			n.m.note(name, "failed", Plain(err.Error()))
			slog.Warn("certificate attempt failed", "domain", name, "error", err)
		}
	}
	return c, err
}

func port(addr string) int {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

// watch: a domain that just became verified gets its certificate at once, not at its first visit.
func (m *Manager) watch(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		rows, err := m.DB.QueryContext(ctx, `SELECT hostname FROM link_domains WHERE state = 'live'
			UNION SELECT hostname FROM status_page_domains WHERE state IN ('verified','active')`)
		if err == nil {
			var fresh []string
			for rows.Next() {
				var h string
				rows.Scan(&h)
				m.mu.Lock()
				if !m.managed[h] {
					m.managed[h] = true
					fresh = append(fresh, h)
				}
				m.mu.Unlock()
			}
			rows.Close()
			if len(fresh) > 0 {
				for _, h := range fresh {
					m.note(h, "issuing", "")
				}
				m.eager.ManageAsync(ctx, fresh)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) ready(name string) bool {
	if m.Mode == "manual" {
		return true
	}
	return len(m.cache.AllMatchingCertificates(name)) > 0
}

// manual mode: the operator's own files, read again when they change
func (m *Manager) loadManual() error {
	c, err := tls.LoadX509KeyPair(m.CertFile, m.KeyFile)
	if err != nil {
		return fmt.Errorf("read --tls-cert and --tls-key: %w", err)
	}
	m.mu.Lock()
	m.manual = &c
	m.mu.Unlock()
	return nil
}

func (m *Manager) reloadManual(ctx context.Context) {
	last := func() time.Time {
		a, _ := os.Stat(m.CertFile)
		b, _ := os.Stat(m.KeyFile)
		if a == nil || b == nil {
			return time.Time{}
		}
		if a.ModTime().After(b.ModTime()) {
			return a.ModTime()
		}
		return b.ModTime()
	}
	seen := last()
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if now := last(); now.After(seen) {
			if err := m.loadManual(); err != nil {
				slog.Warn("certificate files changed but could not be read; keeping the old ones", "error", err)
				continue
			}
			seen = now
			slog.Info("certificate files reloaded")
		}
	}
}

// Serve runs HTTPS on HTTPSAddr and HTTP on HTTPAddr until ctx ends. Port 80 answers ACME
// challenges, sends people to HTTPS once a certificate exists, and otherwise explains what is
// wrong (the main domain) or keeps serving plain HTTP (a custom domain still being issued).
func (m *Manager) Serve(ctx context.Context, h http.Handler) error {
	var tc *tls.Config
	switch m.Mode {
	case "manual":
		if err := m.loadManual(); err != nil {
			return err
		}
		go m.reloadManual(ctx)
		tc = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			m.mu.RLock()
			defer m.mu.RUnlock()
			return m.manual, nil
		}}
	case "auto":
		if err := m.setup(ctx); err != nil {
			return err
		}
		tc = m.cfg.TLSConfig()
	default:
		return errors.New("tls mode " + m.Mode + " does not serve HTTPS")
	}
	tc.MinVersion = tls.VersionTLS12
	tc.NextProtos = append([]string{"h2", "http/1.1"}, tc.NextProtos...)

	secure := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		h.ServeHTTP(w, r)
	})
	plain := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if hh, _, err := net.SplitHostPort(host); err == nil {
			host = hh
		}
		if m.ready(host) {
			target := "https://" + host
			if p := port(m.HTTPSAddr); p != 0 && p != 443 {
				target += ":" + strconv.Itoa(p)
			}
			http.Redirect(w, r, target+r.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		if host == m.Domain || m.Domain == "" {
			m.banner(w, host)
			return
		}
		h.ServeHTTP(w, r) // a custom domain keeps working over HTTP until its certificate arrives
	})
	var httpH http.Handler = plain
	if m.issuer != nil {
		httpH = m.issuer.HTTPChallengeHandler(plain)
	}

	hs := &http.Server{Addr: m.HTTPSAddr, Handler: secure, TLSConfig: tc, ReadHeaderTimeout: 10 * time.Second}
	hp := &http.Server{Addr: m.HTTPAddr, Handler: httpH, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 2)
	go func() {
		ln, err := tls.Listen("tcp", m.HTTPSAddr, tc)
		if err != nil {
			errc <- fmt.Errorf("listen on %s for HTTPS: %w", m.HTTPSAddr, err)
			return
		}
		errc <- hs.Serve(ln)
	}()
	go func() {
		ln, err := net.Listen("tcp", m.HTTPAddr)
		if err != nil {
			errc <- fmt.Errorf("listen on %s for HTTP: %w", m.HTTPAddr, err)
			return
		}
		errc <- hp.Serve(ln)
	}()
	go func() {
		<-ctx.Done()
		sc, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hs.Shutdown(sc)
		hp.Shutdown(sc)
		if m.cache != nil {
			m.cache.Stop()
		}
	}()
	err := <-errc
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Status: what happened last for one name (for the domains screens).
func Status(ctx context.Context, db *sql.DB, host string) (state, msg string) {
	var e sql.NullString
	if db.QueryRowContext(ctx, `SELECT state, error FROM tls_status WHERE hostname = ?`, host).Scan(&state, &e) != nil {
		return "", ""
	}
	return state, e.String
}

func (m *Manager) banner(w http.ResponseWriter, host string) {
	state, msg := Status(context.Background(), m.DB, host)
	if msg == "" {
		msg = "Getting a certificate for " + host + ". This usually takes under a minute. Reload this page."
	}
	title := "Setting up a secure connection"
	if state == "failed" {
		title = "The secure connection is not ready"
	}
	w.Header().Set("Retry-After", "30")
	art := errpage.Offline
	if state == "failed" {
		art = errpage.Lock
	}
	errpage.Write(w, http.StatusServiceUnavailable, errpage.Page{Art: art, Title: title, Body: msg + " To run behind your own proxy instead, start with --tls=off."})
}
