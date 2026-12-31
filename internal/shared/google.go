package shared

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* ─────────────────────────────────────────────────────────
 * CONTINUE WITH GOOGLE (sign in and sign up)
 *
 *   start     GET /api/signup/v1/google: to Google for openid, email and profile only (never
 *             Drive: that stays with "store a copy in Google Drive"), with state, nonce and PKCE
 *   back      Google returns to the one registered address, /oauth/google/callback, which the
 *             Drive flow shares: GoogleCallback answers only states it made
 *   who       a verified Google email: an existing account signs in (an authenticator app still
 *             asks for its code: the ticket goes to the page in a short cookie); a new email
 *             makes an account when sign-ups are open, or joins the waitlist when paused
 *   terms     continuing with Google agrees to the terms, as the button says
 * ───────────────────────────────────────────────────────── */

// GoogleLogin is the OAuth client "Continue with Google" uses (the instance's Google client)
type GoogleLogin struct {
	ClientID, ClientSecret string
	Issuer                 string // tests: a fake provider; empty is accounts.google.com
}

type googlePending struct {
	verifier, nonce string
	at              time.Time
	card            string // the share card that sent them, for its count
}

var (
	googleMu   sync.Mutex
	googleWait = map[string]googlePending{}
	googleProv *oidc.Provider
)

// TicketCookie carries an authenticator-app step from a redirect sign-in to the page (10 minutes)
const TicketCookie = "cl_mfa_ticket"

func (s *Service) googleOn() bool { return s.Google.ClientID != "" && s.Google.ClientSecret != "" }

func (s *Service) googleConfig(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	googleMu.Lock()
	p := googleProv
	googleMu.Unlock()
	if p == nil {
		issuer := s.Google.Issuer
		if issuer == "" {
			issuer = "https://accounts.google.com"
		}
		var err error
		if p, err = oidc.NewProvider(ctx, issuer); err != nil {
			return nil, nil, err
		}
		googleMu.Lock()
		googleProv = p
		googleMu.Unlock()
	}
	ep := p.Endpoint()
	if s.Google.Issuer == "" {
		ep = google.Endpoint
	}
	return p, &oauth2.Config{ClientID: s.Google.ClientID, ClientSecret: s.Google.ClientSecret, Endpoint: ep,
		RedirectURL: strings.TrimSuffix(s.BaseURL, "/") + "/oauth/google/callback", Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}, nil
}

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) home(q string) string {
	u := strings.TrimSuffix(s.BaseURL, "/") + "/"
	if q != "" {
		u += "?" + q
	}
	return u
}

// googleStart sends the person to Google
func (s *Service) googleStart(w http.ResponseWriter, r *http.Request) {
	if !s.googleOn() {
		http.Redirect(w, r, s.home("google=off"), http.StatusFound)
		return
	}
	_, cfg, err := s.googleConfig(r.Context())
	if err != nil {
		slog.Warn("google sign-in: provider", "err", err)
		http.Redirect(w, r, s.home("google=unreachable"), http.StatusFound)
		return
	}
	state, nonce, verifier := "g_"+random(24), random(24), oauth2.GenerateVerifier()
	googleMu.Lock()
	for k, v := range googleWait {
		if time.Since(v.at) > 10*time.Minute {
			delete(googleWait, k)
		}
	}
	googleWait[state] = googlePending{verifier: verifier, nonce: nonce, at: time.Now(), card: clip(r.URL.Query().Get("card"), 40)}
	googleMu.Unlock()
	http.Redirect(w, r, cfg.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "select_account")), http.StatusFound)
}

// GoogleCallback finishes "Continue with Google". It reports false for a state it didn't make
// (the Drive flow's), so that flow can answer instead.
func (s *Service) GoogleCallback(w http.ResponseWriter, r *http.Request) bool {
	state := r.URL.Query().Get("state")
	if !strings.HasPrefix(state, "g_") {
		return false
	}
	googleMu.Lock()
	saved, ok := googleWait[state]
	delete(googleWait, state)
	googleMu.Unlock()
	if !ok || time.Since(saved.at) > 10*time.Minute {
		http.Redirect(w, r, s.home("google=expired"), http.StatusFound)
		return true
	}
	ctx := r.Context()
	fail := func(why string, err error) {
		slog.Warn("google sign-in failed", "why", why, "err", err)
		http.Redirect(w, r, s.home("google="+why), http.StatusFound)
	}
	if e := r.URL.Query().Get("error"); e != "" {
		fail("cancelled", errors.New(e))
		return true
	}
	prov, cfg, err := s.googleConfig(ctx)
	if err != nil {
		fail("unreachable", err)
		return true
	}
	tok, err := cfg.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(saved.verifier))
	if err != nil {
		fail("failed", err)
		return true
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := prov.Verifier(&oidc.Config{ClientID: s.Google.ClientID}).Verify(ctx, raw)
	if err != nil || idt.Nonce != saved.nonce {
		fail("failed", err)
		return true
	}
	var c struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
		Name     string `json:"name"`
		Locale   string `json:"locale"`
	}
	idt.Claims(&c)
	email, okEmail := cleanEmail(c.Email)
	if !okEmail {
		fail("no_email", nil)
		return true
	}
	if !c.Verified {
		fail("unverified_email", nil)
		return true
	}

	var uid int64
	created := false
	if s.DB.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&uid) != nil {
		if !s.Shared {
			fail("no_account", nil) // a private server makes accounts by invitation only
			return true
		}
		if paused, _ := s.Paused(ctx); paused && !s.hasSlot(ctx, email) {
			s.DB.ExecContext(ctx, `INSERT INTO waitlist (email, name) VALUES (?, ?) ON CONFLICT (email) DO NOTHING`, email, nullable(clip(c.Name, 120)))
			http.Redirect(w, r, strings.TrimSuffix(s.BaseURL, "/")+"/signup?waitlisted="+url.QueryEscape(email), http.StatusFound)
			return true
		}
		if uid, err = s.makeAccount(ctx, email, clip(c.Name, 120), "", clip(c.Locale, 35)); err != nil {
			fail("failed", err)
			return true
		}
		created = true
		s.fromCard(ctx, saved.card)
	} else {
		var sso int64
		s.DB.QueryRowContext(ctx, `SELECT coalesce(max(o.enforce_sso), 0) FROM memberships m JOIN organisations o ON o.id = m.organisation_id WHERE m.user_id = ?`, uid).Scan(&sso)
		if sso == 1 {
			fail("sso_required", nil)
			return true
		}
		s.DB.ExecContext(ctx, `UPDATE users SET email_verified_at = coalesce(email_verified_at, ?) WHERE id = ?`, ts(s.clock()), uid)
	}
	// an authenticator app: Google is the first step, the app's code the second
	if !created && auth.NeedsSecondStep(ctx, s.DB, uid) {
		t, err := auth.Ticket(ctx, s.DB, uid, "google")
		if err != nil {
			fail("failed", err)
			return true
		}
		http.SetCookie(w, &http.Cookie{Name: TicketCookie, Value: t, Path: "/", Secure: s.Secure, SameSite: http.SameSiteLaxMode, MaxAge: auth.TicketMinutes * 60})
		http.Redirect(w, r, s.home("step=app"), http.StatusFound)
		return true
	}
	if err := auth.StartSession(ctx, s.DB, w, r, uid, "google", s.Secure); err != nil {
		fail("failed", err)
		return true
	}
	slog.Info("audit", "action", map[bool]string{true: "signup", false: "signin_google"}[created], "user_id", uid, "method", "google")
	http.Redirect(w, r, s.home(""), http.StatusFound)
	return true
}
