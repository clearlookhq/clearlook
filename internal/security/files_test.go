package security

import (
	"context"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"math/big"
	"net/http"
	"strings"
	"testing"
)

func run(c *Checker, host string) []Finding {
	var got []Finding
	c.Gap = 1
	c.checkFiles(context.Background(), host, func(f Finding) { got = append(got, f) })
	return got
}

func idList(fs []Finding) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.ID)
	}
	return strings.Join(out, ",")
}

func TestPathsList(t *testing.T) {
	if len(ExposedPaths) < 19 {
		t.Fatalf("only %d paths", len(ExposedPaths))
	}
	for _, p := range ExposedPaths {
		if p.Why == "" {
			t.Errorf("%s has no why", p.ID)
		}
	}
}

func TestExposedFiles(t *testing.T) {
	// a site that leaks three things and answers 404 to the rest
	leaky := tlsSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.env":
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte("DB_HOST=db\nDB_PASSWORD=hunter2\nSTRIPE_KEY=sk_live_x\n"))
		case "/.git/HEAD":
			w.Write([]byte("ref: refs/heads/main\n"))
		case "/backup.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Write([]byte("PK\x03\x04rest of the archive"))
		case "/.env.local": // the same text served as a page: a framework's error page, not the file
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("A=1\nB=2\n"))
		case "/.aws/credentials": // sent to sign in: not the file
			http.Redirect(w, r, "/login", 302)
		default:
			http.NotFound(w, r)
		}
	})
	got := run(leaky, "127.0.0.1")
	if idList(got) != "exposed_git_head,exposed_env,exposed_backup_zip" {
		t.Fatalf("leaky site: %s", idList(got))
	}
	for _, f := range got {
		if strings.Contains(f.Evidence, "hunter2") || f.Severity != "high" {
			t.Fatalf("evidence or severity wrong: %+v", f)
		}
	}

	// a site that answers 200 with the same page to everything, even text that looks like an env file
	catchAll := tlsSite(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("WELCOME=1\nTO_OUR=site\nDB_PASSWORD CREATE TABLE services: [core] ref: \n"))
	})
	if got := run(catchAll, "127.0.0.1"); idList(got) != "files_ok" {
		t.Fatalf("catch-all site alerted: %s", idList(got))
	}

	// an SPA that answers its index page to everything
	spa := tlsSite(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><div id="root"></div><script src="/app.js"></script>`))
	})
	if got := run(spa, "127.0.0.1"); idList(got) != "files_ok" {
		t.Fatalf("spa alerted: %s", idList(got))
	}
}

func dkimKey(t *testing.T, bits int) string {
	// built by hand: crypto/rsa will not make keys under 1024 bits, and only the size matters here
	n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	n.Add(n, big.NewInt(1))
	rsaDER, _ := asn1.Marshal(struct {
		N *big.Int
		E int
	}{n, 65537})
	spki, _ := asn1.Marshal(struct {
		Algo pkix.AlgorithmIdentifier
		Key  asn1.BitString
	}{pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 1}, Parameters: asn1.NullRawValue}, asn1.BitString{Bytes: rsaDER, BitLength: 8 * len(rsaDER)}})
	return "v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(spki)
}

func TestDKIM(t *testing.T) {
	long, short := dkimKey(t, 2048), dkimKey(t, 512)
	cases := []struct {
		name    string
		records map[string]string
		extra   []string
		want    string
	}{
		{"none found is unknown, never missing", map[string]string{}, nil, "dkim_unknown:info"},
		{"a usual selector", map[string]string{"google._domainkey.example.com": long}, nil, "dkim_ok:pass"},
		{"an owner's selector", map[string]string{"mandrill._domainkey.example.com": long}, []string{"Mandrill"}, "dkim_ok:pass"},
		{"a short key", map[string]string{"selector1._domainkey.example.com": short}, nil, "dkim_short:medium"},
		{"a retired key is ignored", map[string]string{"s1._domainkey.example.com": "v=DKIM1; p="}, nil, "dkim_unknown:info"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &Checker{TXT: func(_ context.Context, name string) ([]string, error) {
				if r, ok := tc.records[name]; ok {
					return []string{r[:len(r)/2], r[len(r)/2:]}, nil // long records arrive in pieces
				}
				return nil, &netErr{}
			}}
			var got []Finding
			c.checkDKIM(context.Background(), "example.com", tc.extra, func(f Finding) { got = append(got, f) })
			if len(got) != 1 || got[0].ID+":"+got[0].Severity != tc.want {
				t.Fatalf("got %+v", got)
			}
			if tc.want == "dkim_ok:pass" && !strings.Contains(got[0].Evidence, "2048-bit") {
				t.Fatalf("bits not read: %s", got[0].Evidence)
			}
		})
	}
}

type netErr struct{}

func (*netErr) Error() string { return "no such host" }
