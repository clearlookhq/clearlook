package cli

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// the device flow's client id: the server remembers it by name, no registration needed
const deviceClient = "Clearlook CLI"

// what the CLI asks for: what init and verify need, read only
const cliScopes = "mcp:read analytics:read errors:read uptime:read"

var httpc = &http.Client{Timeout: 30 * time.Second}

type tokenResp struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int    `json:"expires_in"`
	Error   string `json:"error"`
	Desc    string `json:"error_description"`
}

func (t tokenResp) err() error {
	if t.Error == "" {
		return nil
	}
	if t.Desc != "" {
		return errors.New(t.Desc)
	}
	return errors.New(t.Error)
}

func postForm(ctx context.Context, u string, v url.Values) (tokenResp, error) {
	var t tokenResp
	req, _ := http.NewRequestWithContext(ctx, "POST", u, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := httpc.Do(req)
	if err != nil {
		return t, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == 404 {
		return t, errors.New("this server has AI and the command line turned off (PLATFORM_AI=off)")
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return t, fmt.Errorf("the server answered %d", res.StatusCode)
	}
	return t, nil
}

func (p *Profile) take(t tokenResp) {
	p.Access, p.Refresh = t.Access, t.Refresh
	p.Expires = time.Now().Add(time.Duration(t.Expires) * time.Second)
}

// Login: platform login [--host h] [--device]
func Login(args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	host := fs.String("host", "", "the server, like stats.example.com")
	device := fs.Bool("device", false, "sign in with a code on another device (for SSH and machines with no browser)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s, err := load()
	if err != nil {
		return err
	}
	h, err := pickHost(s, *host)
	if err != nil {
		return err
	}
	p, err := login(context.Background(), s, h, *device || noBrowser())
	if err != nil {
		return err
	}
	fmt.Printf("Signed in to %s.\n", p.Host)
	return nil
}

// login signs in to h and keeps the tokens as the current profile
func login(ctx context.Context, s *store, h string, device bool) (*Profile, error) {
	p := s.Profiles[h]
	if p == nil {
		p = &Profile{Host: h}
	}
	var err error
	if device {
		err = deviceLogin(ctx, p)
	} else {
		err = browserLogin(ctx, p)
	}
	if err != nil {
		return nil, err
	}
	s.Profiles[h], s.Current = p, h
	return p, s.save()
}

func noBrowser() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return true
	}
	return runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

func openBrowser(u string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", u).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	default:
		return exec.Command("xdg-open", u).Start()
	}
}

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// browserLogin: OAuth with PKCE, the browser sending the code back to a port on this machine
func browserLogin(ctx context.Context, p *Profile) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", ln.Addr().(*net.TCPAddr).Port)
	if p.ClientID == "" || strings.HasPrefix(p.ClientID, deviceClient) {
		id, err := register(ctx, p.Host)
		if err != nil {
			return err
		}
		p.ClientID = id
	}
	verifier, state := random(48), random(16)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type": {"code"}, "client_id": {p.ClientID}, "redirect_uri": {redirect},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"state": {state}, "scope": {cliScopes}, "resource": {p.Host + "/mcp"},
	}
	authURL := p.Host + "/oauth/authorize?" + q.Encode()

	type result struct {
		code string
		err  error
	}
	got := make(chan result, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		v := r.URL.Query()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		res := result{code: v.Get("code")}
		switch {
		case v.Get("state") != state:
			res = result{err: errors.New("the sign-in answer did not match this request; run platform login again")}
		case v.Get("iss") != "" && strings.TrimSuffix(v.Get("iss"), "/") != p.Host:
			res = result{err: errors.New("the sign-in answer came from another server")}
		case v.Get("error") != "":
			res = result{err: fmt.Errorf("sign-in stopped: %s", orStr(v.Get("error_description"), v.Get("error")))}
		}
		if res.err != nil {
			fmt.Fprint(w, page("Sign-in did not finish", "Go back to your terminal for what happened."))
		} else {
			fmt.Fprint(w, page("You're signed in", "You can close this tab and go back to your terminal."))
		}
		select {
		case got <- res:
		default:
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()

	fmt.Printf("Opening your browser to sign in to %s.\nIf it does not open, go to:\n\n  %s\n\n", p.Host, authURL)
	if openBrowser(authURL) != nil {
		fmt.Println("(The browser could not be opened. Use the link above, or run platform login --device.)")
	}
	var res result
	select {
	case res = <-got:
	case <-time.After(10 * time.Minute):
		return errors.New("no sign-in after 10 minutes; run platform login again")
	case <-ctx.Done():
		return ctx.Err()
	}
	if res.err != nil {
		return res.err
	}
	t, err := postForm(ctx, p.Host+"/oauth/token", url.Values{
		"grant_type": {"authorization_code"}, "code": {res.code}, "client_id": {p.ClientID},
		"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {p.Host + "/mcp"},
	})
	if err == nil {
		err = t.err()
	}
	if err != nil {
		return fmt.Errorf("sign-in could not finish: %w", err)
	}
	p.take(t)
	return nil
}

func page(title, body string) string {
	return `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>` + title +
		`</title><body style="font:16px/1.5 system-ui,sans-serif;display:grid;place-items:center;min-height:90vh;margin:0;color:#1a1a1a"><div style="max-width:360px;padding:16px"><h1 style="font-size:20px;font-weight:600;margin:0 0 4px">` +
		title + `</h1><p style="margin:0;color:#666">` + body + `</p></div>`
}

// register: dynamic client registration with a loopback redirect, which any port then matches
func register(ctx context.Context, host string) (string, error) {
	body, _ := json.Marshal(map[string]any{"client_name": "Clearlook CLI", "redirect_uris": []string{"http://127.0.0.1/callback"}, "application_type": "native", "token_endpoint_auth_method": "none"})
	req, _ := http.NewRequestWithContext(ctx, "POST", host+"/oauth/register", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	res, err := httpc.Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach %s: %w", host, err)
	}
	defer res.Body.Close()
	var out struct {
		ID   string `json:"client_id"`
		Desc string `json:"error_description"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	if res.StatusCode == 404 {
		return "", errors.New("this server has AI and the command line turned off (PLATFORM_AI=off), or it is not a Clearlook server")
	}
	if out.ID == "" {
		return "", fmt.Errorf("the server would not register the CLI: %s", orStr(out.Desc, res.Status))
	}
	return out.ID, nil
}

// deviceLogin: RFC 8628; the person approves a short code at <host>/device from any device
func deviceLogin(ctx context.Context, p *Profile) error {
	p.ClientID = deviceClient
	req, _ := http.NewRequestWithContext(ctx, "POST", p.Host+"/oauth/device_authorization", strings.NewReader(url.Values{"client_id": {deviceClient}, "scope": {cliScopes}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := httpc.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", p.Host, err)
	}
	var d struct {
		Device   string `json:"device_code"`
		User     string `json:"user_code"`
		URI      string `json:"verification_uri"`
		Complete string `json:"verification_uri_complete"`
		Expires  int    `json:"expires_in"`
		Interval int    `json:"interval"`
		Desc     string `json:"error_description"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&d)
	res.Body.Close()
	if d.Device == "" {
		if res.StatusCode == 404 {
			return errors.New("this server has AI and the command line turned off (PLATFORM_AI=off)")
		}
		return fmt.Errorf("the server gave no code: %s", orStr(d.Desc, res.Status))
	}
	fmt.Printf("On any device, open:\n\n  %s\n\nand enter the code %s\n\nWaiting for you to approve.\n", d.URI, d.User)
	interval := time.Duration(max(d.Interval, 5)) * time.Second
	deadline := time.Now().Add(time.Duration(d.Expires) * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-time.After(interval):
		case <-ctx.Done():
			return ctx.Err()
		}
		t, err := postForm(ctx, p.Host+"/oauth/token", url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {d.Device}, "client_id": {deviceClient}})
		if err != nil {
			continue // a dropped connection; try again on the next tick
		}
		switch t.Error {
		case "":
			p.take(t)
			return nil
		case "authorization_pending":
		case "slow_down":
			interval += 5 * time.Second
		default:
			return t.err()
		}
	}
	return errors.New("the code expired before it was approved; run platform login --device again")
}

// token returns a live access token for p, refreshing it when it is about to expire
func (p *Profile) token(ctx context.Context, s *store) (string, error) {
	if p.Access != "" && time.Until(p.Expires) > time.Minute {
		return p.Access, nil
	}
	if p.Refresh == "" {
		return "", errSignedOut
	}
	t, err := postForm(ctx, p.Host+"/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {p.Refresh}, "client_id": {p.ClientID}})
	if err != nil {
		return "", err
	}
	if t.Error != "" {
		p.Access, p.Refresh = "", ""
		s.save()
		return "", errSignedOut
	}
	p.take(t)
	return p.Access, s.save()
}

var errSignedOut = errors.New("signed out")

// pickHost: the flag, then PLATFORM_HOST, then the current profile, then the only profile, then ask
func pickHost(s *store, flagHost string) (string, error) {
	for _, h := range []string{flagHost, os.Getenv("PLATFORM_HOST")} {
		if h != "" {
			return normHost(h)
		}
	}
	if s.Current != "" {
		return s.Current, nil
	}
	if hs := s.hosts(); len(hs) == 1 {
		return hs[0], nil
	}
	if !interactive() {
		return "", errors.New("say which server with --host stats.example.com, or set PLATFORM_HOST")
	}
	return normHost(ask("Your Clearlook server's address (like stats.example.com): "))
}

func interactive() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

var stdin = bufio.NewReader(os.Stdin)

func ask(q string) string {
	fmt.Print(q)
	line, _ := stdin.ReadString('\n')
	return strings.TrimSpace(line)
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Logout: platform logout [--host h] revokes the refresh token and forgets the profile
func Logout(args []string) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	host := fs.String("host", "", "the server to sign out of (default: the current one)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s, err := load()
	if err != nil {
		return err
	}
	h := *host
	if h != "" {
		if h, err = normHost(h); err != nil {
			return err
		}
	} else {
		h = s.Current
	}
	p := s.Profiles[h]
	if p == nil {
		fmt.Println("Not signed in.")
		return nil
	}
	if p.Refresh != "" {
		postForm(context.Background(), p.Host+"/oauth/revoke", url.Values{"token": {p.Refresh}, "client_id": {p.ClientID}})
	}
	delete(s.Profiles, h)
	if s.Current == h {
		s.Current = ""
		if hs := s.hosts(); len(hs) == 1 {
			s.Current = hs[0]
		}
	}
	if err := s.save(); err != nil {
		return err
	}
	fmt.Printf("Signed out of %s.\n", h)
	return nil
}

// Profiles: platform profiles [--use host]
func Profiles(args []string) error {
	fs := flag.NewFlagSet("profiles", flag.ContinueOnError)
	use := fs.String("use", "", "make this server the current one")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s, err := load()
	if err != nil {
		return err
	}
	if *use != "" {
		h, err := normHost(*use)
		if err != nil {
			return err
		}
		if s.Profiles[h] == nil {
			return fmt.Errorf("not signed in to %s; run platform login --host %s", h, *use)
		}
		s.Current = h
		if err := s.save(); err != nil {
			return err
		}
	}
	if len(s.Profiles) == 0 {
		fmt.Println("Not signed in anywhere. Run platform login --host stats.example.com")
		return nil
	}
	for _, h := range s.hosts() {
		p := s.Profiles[h]
		mark := "  "
		if h == s.Current {
			mark = "* "
		}
		line := mark + h
		if p.Project != "" {
			line += "  project " + p.Project
		}
		if p.Refresh == "" {
			line += "  (signed out)"
		}
		fmt.Println(line)
	}
	return nil
}
