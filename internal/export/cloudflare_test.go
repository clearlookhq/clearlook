package export

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/minio/minio-go/v7"
)

// a small fake of the Cloudflare API: accounts, bucket create, permission groups, tokens
type fakeCF struct {
	mu       sync.Mutex
	accounts []cfAccount
	buckets  []string
	tokens   map[string]map[string]any // id → body
	deleted  []string
	setupTok string
	onBucket func(name string) // make it in the fake S3 too
}

func (f *fakeCF) server(t *testing.T) *httptest.Server {
	ok := func(w http.ResponseWriter, v any) {
		b, _ := json.Marshal(v)
		w.Write([]byte(`{"success":true,"errors":[],"result":` + string(b) + `}`))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+f.setupTok {
			w.WriteHeader(403)
			w.Write([]byte(`{"success":false,"errors":[{"code":9109,"message":"Invalid access token"}]}`))
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		p := r.URL.Path
		switch {
		case r.Method == "GET" && p == "/accounts":
			ok(w, f.accounts)
		case r.Method == "POST" && strings.HasSuffix(p, "/r2/buckets"):
			var b struct{ Name string }
			json.NewDecoder(r.Body).Decode(&b)
			f.buckets = append(f.buckets, b.Name)
			if f.onBucket != nil {
				f.onBucket(b.Name)
			}
			ok(w, map[string]string{"name": b.Name})
		case r.Method == "GET" && strings.HasSuffix(p, "/tokens/permission_groups"):
			ok(w, []map[string]string{{"id": "w1", "name": "Workers R2 Storage Bucket Item Write"}, {"id": "r1", "name": "Workers R2 Storage Bucket Item Read"}, {"id": "x", "name": "Workers R2 Storage Write"}})
		case r.Method == "GET" && strings.HasSuffix(p, "/tokens/verify"):
			ok(w, map[string]string{"id": "setup-token-id", "status": "active"})
		case r.Method == "POST" && strings.HasSuffix(p, "/tokens"):
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			f.tokens["k"+string(rune('0'+len(f.tokens)))] = b
			// the S3 key id is "k" (the fake S3 accepts any key)
			ok(w, map[string]string{"id": "k", "value": "bucket-token-value"})
		case r.Method == "DELETE" && strings.Contains(p, "/tokens/"):
			f.deleted = append(f.deleted, p[strings.LastIndex(p, "/")+1:])
			ok(w, map[string]string{"id": "x"})
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"success":false,"errors":[{"code":7003,"message":"no route"}]}`))
		}
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func TestCloudflareOneToken(t *testing.T) {
	en := setup(t)
	f := &fakeCF{accounts: []cfAccount{{ID: "acc1", Name: "Ada's account"}}, tokens: map[string]map[string]any{}, setupTok: "setup-token"}
	api := f.server(t)
	en.e.Cloudflare = Cloudflare{API: api.URL}
	// R2 is the fake S3; a bucket the fake API creates is made there too
	en.e.r2Endpoint = func(string) string { return en.s3.URL }
	f.onBucket = func(n string) { en.s3cl.MakeBucket(en.ctx, n, minio.MakeBucketOptions{}) }

	// a wrong token is refused with the reason
	if code, out := en.call("POST", "/api/projects/1/destinations/cloudflare/token", map[string]any{"token": "nope"}); code != 422 || !strings.Contains(out["message"].(string), "did not accept") {
		t.Fatalf("bad token: %d %v", code, out)
	}

	code, out := en.callCF("setup-token", "")
	if code != 201 || out["setup_token_deleted"] != true {
		t.Fatalf("connect: %d %v", code, out)
	}
	if len(f.buckets) != 1 || !strings.HasPrefix(f.buckets[0], "clearlook-shop-example-com-") {
		t.Fatalf("bucket: %v", f.buckets)
	}
	// the key we keep reaches only that bucket
	var body map[string]any
	for _, b := range f.tokens {
		body = b
	}
	pol, _ := json.Marshal(body["policies"])
	if !strings.Contains(string(pol), "com.cloudflare.edge.r2.bucket.acc1_default_"+f.buckets[0]) || strings.Contains(string(pol), `"x"`) {
		t.Fatalf("policy: %s", pol)
	}
	// and its S3 secret is the SHA-256 of the token value, stored sealed
	var sealed []byte
	var cfg string
	en.meta.QueryRow(`SELECT secret_ciphertext, config FROM export_destinations WHERE provider = 'r2'`).Scan(&sealed, &cfg)
	secret, err := openSecret(plainSealer{}, 1, "s3_key", sealed)
	sum := sha256.Sum256([]byte("bucket-token-value"))
	if err != nil || secret != hex.EncodeToString(sum[:]) || !strings.Contains(cfg, f.buckets[0]) {
		t.Fatalf("stored: %v %s %s", err, secret, cfg)
	}
	// the setup token, which reaches every bucket, is deleted
	if len(f.deleted) != 1 || f.deleted[0] != "setup-token-id" {
		t.Fatalf("setup token not deleted: %v", f.deleted)
	}
}

func TestCloudflarePickAccount(t *testing.T) {
	en := setup(t)
	f := &fakeCF{accounts: []cfAccount{{ID: "a1", Name: "Personal"}, {ID: "a2", Name: "Work"}}, tokens: map[string]map[string]any{}, setupTok: "t"}
	api := f.server(t)
	en.e.Cloudflare = Cloudflare{API: api.URL}
	en.e.r2Endpoint = func(string) string { return en.s3.URL }
	f.onBucket = func(n string) { en.s3cl.MakeBucket(en.ctx, n, minio.MakeBucketOptions{}) }
	code, out := en.callCF("t", "")
	if code != 409 || out["code"] != "pick_account" || len(out["accounts"].([]any)) != 2 || len(f.buckets) != 0 {
		t.Fatalf("pick: %d %v", code, out)
	}
	if code, _ := en.callCF("t", "a2"); code != 201 {
		t.Fatalf("after picking: %d", code)
	}
}

func (en *env) callCF(token, account string) (int, map[string]any) {
	defer en.e.Idle(en.ctx)
	return en.call("POST", "/api/projects/1/destinations/cloudflare/token", map[string]any{"token": token, "account_id": account})
}
