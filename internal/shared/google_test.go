package shared

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// a fake Google: discovery, keys, and a token endpoint that hands back a signed id_token for
// whichever email the test chooses
type fakeGoogle struct {
	srv   *httptest.Server
	key   *rsa.PrivateKey
	email string
	nonce string
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	f := &fakeGoogle{}
	f.key, _ = rsa.GenerateKey(rand.Reader, 2048)
	mux := http.NewServeMux()
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/auth", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		claims, _ := json.Marshal(map[string]any{"iss": f.srv.URL, "aud": "cid", "sub": "g-" + f.email, "email": f.email, "email_verified": true,
			"name": "Grace Hopper", "nonce": f.nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()})
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: f.key, KeyID: "k1"}}, nil)
		jws, _ := signer.Sign(claims)
		tok, _ := jws.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": tok, "expires_in": 3600})
	})
	return f
}

func TestContinueWithGoogle(t *testing.T) {
	g := newRig(t, true)
	f := newFakeGoogle(t)
	googleMu.Lock()
	googleProv = nil
	googleMu.Unlock()
	g.s.Google = GoogleLogin{ClientID: "cid", ClientSecret: "secret", Issuer: f.srv.URL}

	// start → the provider, asking for openid email profile only, with PKCE
	start := func() (state, nonce string) {
		rec := httptest.NewRecorder()
		g.mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/signup/v1/google", nil))
		u, err := url.Parse(rec.Header().Get("Location"))
		if rec.Code != 302 || err != nil || !strings.HasPrefix(u.String(), f.srv.URL+"/auth") {
			t.Fatalf("start: %d %s", rec.Code, rec.Header().Get("Location"))
		}
		q := u.Query()
		if q.Get("scope") != "openid email profile" || q.Get("code_challenge") == "" || !strings.HasPrefix(q.Get("state"), "g_") ||
			q.Get("redirect_uri") != "https://stats.example.test/oauth/google/callback" {
			t.Fatalf("auth request: %s", u.RawQuery)
		}
		return q.Get("state"), q.Get("nonce")
	}
	back := func(state string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		if !g.s.GoogleCallback(rec, httptest.NewRequest("GET", "/oauth/google/callback?code=c1&state="+url.QueryEscape(state), nil)) {
			t.Fatal("its own state was not taken")
		}
		return rec
	}
	session := func(rec *httptest.ResponseRecorder) bool {
		for _, c := range rec.Result().Cookies() {
			if c.Name != TicketCookie && c.Value != "" {
				return true
			}
		}
		return false
	}

	// a new email: an account, its own team, signed in
	state, nonce := start()
	f.email, f.nonce = "grace@example.test", nonce
	rec := back(state)
	if rec.Code != 302 || rec.Header().Get("Location") != "https://stats.example.test/" || !session(rec) {
		t.Fatalf("sign-up: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	var n int
	g.s.DB.QueryRow(`SELECT count(*) FROM users WHERE email = 'grace@example.test' AND name = 'Grace Hopper'`).Scan(&n)
	if n != 1 {
		t.Fatal("no account made")
	}
	// the same person again: signed in, no second account
	state, nonce = start()
	f.nonce = nonce
	if rec = back(state); !session(rec) {
		t.Fatalf("sign-in: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	g.s.DB.QueryRow(`SELECT count(*) FROM users WHERE email = 'grace@example.test'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d accounts", n)
	}
	// with an authenticator app: no session yet, the ticket goes to the page
	g.s.DB.Exec(`UPDATE users SET totp_on_at = '2026-01-01T00:00:00Z' WHERE email = 'grace@example.test'`)
	state, nonce = start()
	f.nonce = nonce
	rec = back(state)
	if session(rec) || !strings.Contains(rec.Header().Get("Set-Cookie"), TicketCookie) || !strings.HasSuffix(rec.Header().Get("Location"), "?step=app") {
		t.Fatalf("second step: %s %s", rec.Header().Get("Location"), rec.Header().Get("Set-Cookie"))
	}
	// a state it didn't make (the Drive flow's) is left alone; a stale one of its own is "expired"
	if g.s.GoogleCallback(httptest.NewRecorder(), httptest.NewRequest("GET", "/oauth/google/callback?code=c&state=drive123", nil)) {
		t.Error("took the Drive flow's state")
	}
	if rec = back("g_unknown"); !strings.Contains(rec.Header().Get("Location"), "google=expired") {
		t.Errorf("unknown state: %s", rec.Header().Get("Location"))
	}
	// the page learns Google is on
	if _, out, _ := g.call("GET", "/api/signup/v1/state", ""); out["google"] != true {
		t.Errorf("state: %v", out)
	}
}
