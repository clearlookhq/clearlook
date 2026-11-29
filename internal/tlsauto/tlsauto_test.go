package tlsauto

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"reflect"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func testDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/m.db?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE tls_store (key TEXT PRIMARY KEY, value BLOB NOT NULL, modified TEXT NOT NULL)`,
		`CREATE TABLE tls_locks (name TEXT PRIMARY KEY, expires TEXT NOT NULL)`,
		`CREATE TABLE tls_status (hostname TEXT PRIMARY KEY, state TEXT NOT NULL, error TEXT, updated_at TEXT NOT NULL)`,
		`CREATE TABLE link_domains (hostname TEXT PRIMARY KEY, state TEXT)`,
		`CREATE TABLE status_page_domains (hostname TEXT PRIMARY KEY, state TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestStorage(t *testing.T) {
	ctx := context.Background()
	s := &Storage{DB: testDB(t)}
	if _, err := s.Load(ctx, "certs/a/a.crt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing key: %v", err)
	}
	for _, k := range []string{"certs/acme/a.com/a.com.crt", "certs/acme/a.com/a.com.key", "certs/acme/b_c.com/b_c.com.crt", "certs/acmex/z.crt", "acme/user.json"} {
		if err := s.Store(ctx, k, []byte(k)); err != nil {
			t.Fatal(err)
		}
	}
	s.Store(ctx, "acme/user.json", []byte("v2"))
	if v, _ := s.Load(ctx, "acme/user.json"); string(v) != "v2" {
		t.Fatalf("overwrite: %s", v)
	}
	if !s.Exists(ctx, "certs/acme") || s.Exists(ctx, "certs/acm") {
		t.Fatal("Exists must work per path component")
	}
	got, _ := s.List(ctx, "certs/acme", false)
	if !reflect.DeepEqual(got, []string{"certs/acme/a.com", "certs/acme/b_c.com"}) {
		t.Fatalf("List shallow: %v", got)
	}
	got, _ = s.List(ctx, "certs/acme", true)
	if len(got) != 3 {
		t.Fatalf("List recursive: %v", got)
	}
	// "_" in a key must not act as a LIKE wildcard
	if s.Exists(ctx, "certs/acme/bxc.com") {
		t.Fatal("underscore matched as wildcard")
	}
	if ki, err := s.Stat(ctx, "certs/acme/a.com"); err != nil || ki.IsTerminal {
		t.Fatalf("Stat dir: %+v %v", ki, err)
	}
	if ki, err := s.Stat(ctx, "acme/user.json"); err != nil || !ki.IsTerminal || ki.Size != 2 {
		t.Fatalf("Stat file: %+v %v", ki, err)
	}
	s.Delete(ctx, "certs/acme/a.com")
	if s.Exists(ctx, "certs/acme/a.com/a.com.crt") || !s.Exists(ctx, "certs/acme/b_c.com/b_c.com.crt") {
		t.Fatal("Delete of a directory")
	}
	if err := s.Delete(ctx, "nope"); err != nil {
		t.Fatal("missing delete must be nil")
	}
}

func TestLock(t *testing.T) {
	ctx := context.Background()
	s := &Storage{DB: testDB(t)}
	if err := s.Lock(ctx, "issue_a"); err != nil {
		t.Fatal(err)
	}
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	if err := s.Lock(c, "issue_a"); err == nil {
		t.Fatal("second lock must wait")
	}
	done := make(chan error)
	go func() { done <- s.Lock(ctx, "issue_a") }()
	time.Sleep(200 * time.Millisecond)
	s.Unlock(ctx, "issue_a")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("lock not handed over after unlock")
	}
	// a crashed holder's lock expires
	s.DB.Exec(`UPDATE tls_locks SET expires = '2000-01-01T00:00:00.000Z'`)
	c2, cancel2 := context.WithTimeout(ctx, 2*time.Second)
	defer cancel2()
	if err := s.Lock(c2, "issue_a"); err != nil {
		t.Fatal("stale lock not taken over")
	}
}

func TestAllowed(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	db.Exec(`INSERT INTO link_domains VALUES ('go.shop.com','live'), ('pending.shop.com','pending')`)
	db.Exec(`INSERT INTO status_page_domains VALUES ('status.shop.com','verified')`)
	m := &Manager{Domain: "stats.shop.com", DB: db}
	for name, want := range map[string]bool{"stats.shop.com": true, "STATS.shop.com.": true, "go.shop.com": true, "status.shop.com": true, "pending.shop.com": false, "evil.example": false, "": false} {
		if got := m.allowed(ctx, name) == nil; got != want {
			t.Errorf("allowed(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		`acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A`:                                                                      "does not point",
		`urn:ietf:params:acme:error:connection :: Timeout during connect (likely firewall problem)`:                                                                     "ports 80 and 443",
		`registering account [] with server: provisioning client: performing request: Get "https://127.0.0.1:9/dir": dial tcp 127.0.0.1:9: connect: connection refused`: "could not reach the certificate authority",
		`urn:ietf:params:acme:error:rateLimited :: too many certificates`:                                                                                               "limit",
	} {
		if got := Plain(in); !contains(got, want) {
			t.Errorf("Plain(%q) = %q", in, got)
		}
	}
}

func contains(a, b string) bool {
	return len(a) >= len(b) && (a == b || len(b) == 0 || indexOf(a, b) >= 0)
}
func indexOf(a, b string) int {
	for i := 0; i+len(b) <= len(a); i++ {
		if a[i:i+len(b)] == b {
			return i
		}
	}
	return -1
}
