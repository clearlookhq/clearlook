// Package instance: the settings the first-run wizard writes (PRD 32.11.5).
//
//	platform.yaml   in the data directory: domain and tls. Read at start; a flag given on the
//	                command line still wins.
//	meta.db         the outgoing email address, sealed (it holds a password).
//
// Saving a new address or email restarts the server in place (same binary, same arguments), so
// the HTTPS listeners and mail settings change without anyone touching a terminal.
package instance

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
)

/* ── platform.yaml ── */

type File struct {
	Domain string
	TLS    string
}

// Load reads platform.yaml (simple "key: value" lines); a missing file is empty settings.
func Load(dataDir string) File {
	var f File
	fh, err := os.Open(filepath.Join(dataDir, "platform.yaml"))
	if err != nil {
		return f
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "domain":
			f.Domain = strings.ToLower(v)
		case "tls":
			f.TLS = v
		}
	}
	return f
}

func save(dataDir string, f File) error {
	body := "# Written by the setup wizard. Flags and environment variables override these.\n"
	if f.Domain != "" {
		body += "domain: " + f.Domain + "\n"
	}
	if f.TLS != "" {
		body += "tls: " + f.TLS + "\n"
	}
	tmp := filepath.Join(dataDir, "platform.yaml.tmp")
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dataDir, "platform.yaml"))
}

/* ── email, sealed in meta.db ── */

type Sealer interface {
	Seal(string) []byte
	Open([]byte) (string, error)
}

// Mail returns the saved SMTP settings, if any.
func Mail(ctx context.Context, db *sql.DB, s Sealer) (url, from string) {
	var sealed []byte
	if db.QueryRowContext(ctx, `SELECT value FROM instance_settings WHERE key = 'smtp_url'`).Scan(&sealed) == nil {
		url, _ = s.Open(sealed)
	}
	db.QueryRowContext(ctx, `SELECT value FROM instance_settings WHERE key = 'smtp_from'`).Scan(&from)
	return
}

/* ── API ── */

type API struct {
	DB      *sql.DB
	DataDir string
	BaseURL string
	Sealer  Sealer
	Who     func(*http.Request) *auth.Who
	// Fixed: settings the command line already decides (shown, not editable here)
	Fixed struct{ Domain, TLS, SMTP bool }
	Dev   bool
	// Restart replaces the running process; nil uses syscall.Exec of the same binary
	Restart func()
	// probe fetches a URL (tests replace it)
	probe func(ctx context.Context, url string) (string, error)
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string, field ...string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if len(field) > 0 {
		m["field"] = field[0]
	}
	return m
}

func (a *API) Mount(mux *http.ServeMux, signedIn func(http.HandlerFunc) http.HandlerFunc) {
	admin := func(h http.HandlerFunc) http.HandlerFunc {
		return signedIn(func(w http.ResponseWriter, r *http.Request) {
			if who := a.Who(r); who == nil || !who.Admin {
				send(w, 403, problem("forbidden", "Only the owner of this install can change this."))
				return
			}
			h(w, r)
		})
	}
	mux.HandleFunc("GET /api/instance", admin(a.get))
	mux.HandleFunc("POST /api/instance/address/check", admin(a.check))
	mux.HandleFunc("POST /api/instance/address", admin(a.saveAddress))
	mux.HandleFunc("POST /api/instance/email/test", admin(a.testEmail))
	mux.HandleFunc("POST /api/instance/email", admin(a.saveEmail))
	mux.HandleFunc("POST /api/auth/handoff", a.handoff)
	// the address check fetches this from the server itself, through the name being checked
	mux.HandleFunc("GET /.well-known/platform-check/{token}", a.answer)
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	f := Load(a.DataDir)
	url, from := Mail(r.Context(), a.DB, a.Sealer)
	send(w, 200, map[string]any{
		"base_url": a.BaseURL, "https": strings.HasPrefix(a.BaseURL, "https://"), "domain": f.Domain, "tls": f.TLS,
		"email": url != "" || a.Fixed.SMTP, "email_from": from, "fixed": map[string]bool{"domain": a.Fixed.Domain, "tls": a.Fixed.TLS, "email": a.Fixed.SMTP},
		"dev": a.Dev,
	})
}

var (
	hostRe   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	answers  = map[string]time.Time{}
	answerMu = make(chan struct{}, 1)
)

func clean(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	if i := strings.IndexAny(d, "/:"); i >= 0 {
		d = d[:i]
	}
	return d
}

func (a *API) answer(w http.ResponseWriter, r *http.Request) {
	answerMu <- struct{}{}
	at, ok := answers[r.PathValue("token")]
	<-answerMu
	if !ok || time.Since(at) > time.Minute {
		http.NotFound(w, r)
		return
	}
	io.WriteString(w, "platform:"+r.PathValue("token"))
}

// localIPs: addresses this machine answers on (public ones when it has them).
func localIPs() map[string]bool {
	out := map[string]bool{}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			out[n.IP.String()] = true
		}
	}
	return out
}

func portFree(p int) bool {
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(p))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

func (a *API) fetch(ctx context.Context, url string) (string, error) {
	if a.probe != nil {
		return a.probe(ctx, url)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	c := safehttp.Client(safehttp.Options{Timeout: 5 * time.Second, MaxRedirects: -1})
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 256))
	return string(b), nil
}

// check: does this name reach this server? DNS first, then a request through the name itself.
func (a *API) check(w http.ResponseWriter, r *http.Request) {
	var b struct{ Domain string }
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&b)
	d := clean(b.Domain)
	if !hostRe.MatchString(d) {
		send(w, 400, problem("invalid_domain", "Type the name people will use, like stats.example.com.", "domain"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(ctx, d)
	if err != nil || len(ips) == 0 {
		send(w, 200, map[string]any{"domain": d, "points_here": false, "ips": []string{},
			"message": d + " has no DNS record yet. Add an A record pointing here, then check again."})
		return
	}
	// a token served only by this process, fetched through the name: proves it reaches us on port 80
	tok := strconv.FormatInt(time.Now().UnixNano(), 36)
	answerMu <- struct{}{}
	answers[tok] = time.Now()
	<-answerMu
	body, ferr := a.fetch(ctx, "http://"+d+"/.well-known/platform-check/"+tok)
	reaches := ferr == nil && body == "platform:"+tok
	mine := localIPs()
	direct := false
	for _, ip := range ips {
		direct = direct || mine[ip]
	}
	p80, p443 := portFree(80) || reaches, portFree(443)
	out := map[string]any{"domain": d, "ips": ips, "points_here": reaches || direct, "reaches": reaches, "ports_free": p80 && p443}
	switch {
	case reaches || direct:
		if p80 && p443 {
			out["message"] = d + " points to this server. A certificate is issued automatically when you continue."
			out["https"] = "automatic"
		} else {
			out["message"] = d + " points here, but ports 80 and 443 are in use by something else. Run behind your own proxy with --tls=off, or free those ports."
			out["https"] = "proxy"
		}
	default:
		shown := ips[0]
		for _, ip := range ips { // an IPv4 address is the one people recognise
			if strings.Contains(ip, ".") {
				shown = ip
				break
			}
		}
		out["message"] = fmt.Sprintf("%s points to %s, not this server. Update its A record, then check again.", d, shown)
	}
	send(w, 200, out)
}

func (a *API) restart() {
	if a.Restart != nil {
		a.Restart()
		return
	}
	go func() {
		time.Sleep(700 * time.Millisecond) // let the answer reach the browser
		exe, err := os.Executable()
		if err != nil {
			slog.Error("restart: cannot find the binary", "err", err)
			return
		}
		slog.Info("restarting with the new settings")
		if err := syscall.Exec(exe, os.Args, os.Environ()); err != nil {
			slog.Error("restart failed; start the server again by hand", "err", err)
		}
	}()
}

func (a *API) saveAddress(w http.ResponseWriter, r *http.Request) {
	if a.Fixed.Domain {
		send(w, 409, problem("fixed", "The address is set on the command line (--domain), so it is changed there."))
		return
	}
	var b struct {
		Domain string
		TLS    string          `json:"tls"`   // auto | off
		Carry  json.RawMessage `json:"carry"` // what the wizard needs after the move (project, write key)
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&b)
	d := clean(b.Domain)
	if !hostRe.MatchString(d) {
		send(w, 400, problem("invalid_domain", "Type the name people will use, like stats.example.com.", "domain"))
		return
	}
	mode := "auto"
	if b.TLS == "off" {
		mode = "off"
	}
	if err := save(a.DataDir, File{Domain: d, TLS: mode}); err != nil {
		send(w, 500, problem("internal", "The settings file could not be written: "+err.Error()))
		return
	}
	next := "https://" + d
	if mode == "off" {
		next = "http://" + d
	}
	// the new address is another site to the browser: a one-time link signs the owner in there
	tok := auth.Token(24)
	if len(b.Carry) > 2048 {
		b.Carry = nil
	}
	sealed, _ := json.Marshal(map[string]any{"user": a.Who(r).UserID, "carry": b.Carry, "until": time.Now().Add(15 * time.Minute).Unix()})
	a.DB.ExecContext(r.Context(), `INSERT INTO instance_settings (key, value) VALUES (?, ?)`, "handoff:"+fmt.Sprintf("%x", auth.Sha(tok)), a.Sealer.Seal(string(sealed)))
	send(w, 200, map[string]any{"ok": true, "restarting": !a.Dev, "next": next + "/setup/continue?t=" + tok})
	if !a.Dev {
		a.restart()
	}
}

type emailBody struct {
	Host, User, Password, From, To string
	Port                           int
}

func (b emailBody) url() (string, error) {
	h := strings.TrimSpace(b.Host)
	if h == "" || strings.ContainsAny(h, "/@ ") {
		return "", errors.New("Type the mail server's name, like smtp.example.com.")
	}
	port := b.Port
	if port == 0 {
		port = 587
	}
	scheme := "smtp"
	if port == 465 {
		scheme = "smtps"
	}
	cred := ""
	if b.User != "" {
		cred = urlEscape(b.User) + ":" + urlEscape(b.Password) + "@"
	}
	return fmt.Sprintf("%s://%s%s:%d", scheme, cred, h, port), nil
}

func urlEscape(s string) string {
	r := strings.NewReplacer("%", "%25", ":", "%3A", "@", "%40", "/", "%2F", "?", "%3F", "#", "%23", " ", "%20")
	return r.Replace(s)
}

func (a *API) testEmail(w http.ResponseWriter, r *http.Request) {
	var b emailBody
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&b)
	u, err := b.url()
	if err != nil {
		send(w, 400, problem("invalid_email_settings", err.Error(), "host"))
		return
	}
	to := strings.TrimSpace(b.To)
	if to == "" {
		to = a.Who(r).Email
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	testHTML, testText := mailtpl.Render(a.BaseURL, mailtpl.Email{Label: "Set up", Title: "Email works", Art: "envelope",
		Body: []string{"Clearlook can send email now: sign-in codes, alerts and invitations will arrive like this one."}})
	if _, err := notify.SendMail(ctx, notify.SMTP{URL: u, From: b.From}, []string{to}, "Email works", testText, testHTML, nil); err != nil {
		send(w, 400, problem("email_failed", "The test email could not be sent: "+err.Error()))
		return
	}
	send(w, 200, map[string]any{"ok": true, "to": to})
}

func (a *API) saveEmail(w http.ResponseWriter, r *http.Request) {
	if a.Fixed.SMTP {
		send(w, 409, problem("fixed", "Email is set on the command line (--smtp-url), so it is changed there."))
		return
	}
	var b emailBody
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&b)
	u, err := b.url()
	if err != nil {
		send(w, 400, problem("invalid_email_settings", err.Error(), "host"))
		return
	}
	ctx := r.Context()
	a.DB.ExecContext(ctx, `INSERT INTO instance_settings (key, value) VALUES ('smtp_url', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, a.Sealer.Seal(u))
	a.DB.ExecContext(ctx, `INSERT INTO instance_settings (key, value) VALUES ('smtp_from', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strings.TrimSpace(b.From))
	send(w, 200, map[string]any{"ok": true, "restarting": !a.Dev})
	if !a.Dev {
		a.restart()
	}
}

// handoff signs the owner in on the new address with the one-time token from saveAddress.
func (a *API) handoff(w http.ResponseWriter, r *http.Request) {
	var b struct{ T string }
	json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&b)
	key := "handoff:" + fmt.Sprintf("%x", auth.Sha(b.T))
	var sealed []byte
	if b.T == "" || a.DB.QueryRowContext(r.Context(), `DELETE FROM instance_settings WHERE key = ? RETURNING value`, key).Scan(&sealed) != nil {
		send(w, 400, problem("handoff_expired", "This link was used or has expired. Sign in instead."))
		return
	}
	plain, err := a.Sealer.Open(sealed)
	var h struct {
		User  int64           `json:"user"`
		Carry json.RawMessage `json:"carry"`
		Until int64           `json:"until"`
	}
	if err != nil || json.Unmarshal([]byte(plain), &h) != nil || time.Now().Unix() > h.Until {
		send(w, 400, problem("handoff_expired", "This link was used or has expired. Sign in instead."))
		return
	}
	if err := auth.StartSession(r.Context(), a.DB, w, r, h.User, "handoff", strings.HasPrefix(a.BaseURL, "https://")); err != nil {
		send(w, 500, problem("internal", "Signing in failed."))
		return
	}
	send(w, 200, map[string]any{"ok": true, "carry": h.Carry})
}
