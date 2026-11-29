package admin

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fakeIdP: discovery, keys and a token endpoint that hands out a signed ID token for one code.
type fakeIdP struct {
	srv                *httptest.Server
	key                *rsa.PrivateKey
	claims             map[string]any
	nonce              string
	gotPKCE, gotSecret string
}

func newIdP(t *testing.T) *fakeIdP {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &fakeIdP{key: k}
	mux := http.NewServeMux()
	f.srv = httptest.NewServer(mux)
	iss := f.srv.URL
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": iss, "authorization_endpoint": iss + "/auth", "token_endpoint": iss + "/token", "jwks_uri": iss + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		b64 := base64.RawURLEncoding.EncodeToString
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
			"n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes())}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f.gotPKCE, f.gotSecret = r.Form.Get("code_verifier"), r.Form.Get("client_secret")
		c := map[string]any{"iss": iss, "aud": "client-1", "sub": "sub-42", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": f.nonce}
		for k, v := range f.claims {
			c[k] = v
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": f.sign(c)})
	})
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) sign(claims map[string]any) string {
	b64 := base64.RawURLEncoding.EncodeToString
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	p, _ := json.Marshal(claims)
	in := b64(h) + "." + b64(p)
	sum := sha256.Sum256([]byte(in))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, sum[:])
	return in + "." + b64(sig)
}

type testSealer struct{}

func (testSealer) Seal(s string) []byte { return []byte("sealed:" + s) }
func (testSealer) Open(b []byte) (string, error) {
	return strings.TrimPrefix(string(b), "sealed:"), nil
}

func TestSSOSignIn(t *testing.T) {
	e := setup(t)
	idp := newIdP(t)
	e.api.Sealer = testSealer{}
	db := e.api.db()
	if _, err := db.Exec(`INSERT INTO oidc_providers (id, organisation_id, name, issuer, client_id, client_secret_enc, domains, default_role, role_rules)
		VALUES (7, 1, 'Okta', ?, 'client-1', ?, '["acme.test"]', 'member', '[{"claim":"groups","value":"platform-admins","role":"admin"}]')`, idp.srv.URL, []byte("sealed:s3cret")); err != nil {
		t.Fatal(err)
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	front := httptest.NewServer(e.mux)
	defer front.Close()

	signIn := func(claims map[string]any) (*http.Response, string) {
		idp.claims = claims
		res, err := noRedirect.Get(front.URL + "/api/auth/sso/start?domain=ACME.test")
		if err != nil {
			t.Fatal(err)
		}
		loc, _ := url.Parse(res.Header.Get("Location"))
		if !strings.HasPrefix(loc.String(), idp.srv.URL+"/auth") {
			t.Fatalf("start went to %s", loc)
		}
		q := loc.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != "https://stats.example.test/api/auth/sso/callback" {
			t.Fatalf("auth request: %v", q)
		}
		idp.nonce = q.Get("nonce")
		res, err = noRedirect.Get(front.URL + "/api/auth/sso/callback?code=abc&state=" + url.QueryEscape(q.Get("state")))
		if err != nil {
			t.Fatal(err)
		}
		return res, res.Header.Get("Location")
	}

	// a new person is made, joins with the role the group rule gives, and gets a session
	res, loc := signIn(map[string]any{"email": "New.Person@acme.test", "email_verified": true, "name": "New Person", "groups": []any{"eng", "platform-admins"}})
	if loc != "https://stats.example.test/" || len(res.Cookies()) == 0 {
		t.Fatalf("callback: %s cookies=%d", loc, len(res.Cookies()))
	}
	if idp.gotPKCE == "" || idp.gotSecret != "s3cret" {
		t.Fatalf("token request: verifier=%q secret=%q", idp.gotPKCE, idp.gotSecret)
	}
	var uid int64
	var role string
	db.QueryRow(`SELECT u.id, r.name FROM users u JOIN memberships m ON m.user_id = u.id JOIN roles r ON r.id = m.role_id WHERE u.email = 'new.person@acme.test'`).Scan(&uid, &role)
	if uid == 0 || role != "admin" {
		t.Fatalf("user %d role %q", uid, role)
	}
	// the same subject signs in again: same person, found by identity
	signIn(map[string]any{"email": "new.person@acme.test"})
	var n int
	db.QueryRow(`SELECT count(*) FROM users WHERE email = 'new.person@acme.test'`).Scan(&n)
	if n != 1 {
		t.Fatalf("users: %d", n)
	}
	// unverified email and replayed state are refused
	if _, loc := signIn(map[string]any{"email": "x@acme.test", "email_verified": false}); !strings.Contains(loc, "sso=unverified_email") {
		t.Fatalf("unverified: %s", loc)
	}
	res2, _ := noRedirect.Get(front.URL + "/api/auth/sso/callback?code=abc&state=never-issued")
	if !strings.Contains(res2.Header.Get("Location"), "sso=expired") {
		t.Fatalf("unknown state: %s", res2.Header.Get("Location"))
	}
	// a wrong nonce fails verification
	idp.claims = map[string]any{"email": "y@acme.test"}
	r1, _ := noRedirect.Get(front.URL + "/api/auth/sso/start?provider=7")
	l1, _ := url.Parse(r1.Header.Get("Location"))
	idp.nonce = "not-the-one"
	r2, _ := noRedirect.Get(front.URL + "/api/auth/sso/callback?code=abc&state=" + url.QueryEscape(l1.Query().Get("state")))
	if !strings.Contains(r2.Header.Get("Location"), "sso=failed") {
		t.Fatalf("bad nonce: %s", r2.Header.Get("Location"))
	}
	// unknown domain
	r3, _ := noRedirect.Get(front.URL + "/api/auth/sso/start?domain=other.test")
	if !strings.Contains(r3.Header.Get("Location"), "sso=none") {
		t.Fatalf("unknown domain: %s", r3.Header.Get("Location"))
	}
}
