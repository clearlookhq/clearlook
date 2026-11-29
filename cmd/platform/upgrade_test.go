package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/incident"
	"github.com/clearlookhq/clearlook/internal/scripts"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

/* The upgrade path, end to end (security PRD 3.1): the server ships a newer script, and
 *   a site with an older pinned tag still gets that exact file and its events are still taken
 *   a site with the latest tag gets the newer file, cached for an hour so it arrives within one
 *   the off switch reaches every version: the empty script for all, and "off" for 0.2.0 and later */
func TestScriptUpgradePath(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	m, err := scripts.Load()
	if err != nil {
		t.Fatal(err)
	}
	vs := m.Versions()
	if len(vs) < 2 {
		t.Skip("needs an older version and a newer one in the archive")
	}
	oldest, latest := vs[0], m.Latest()
	ctx := context.Background()
	dir := t.TempDir()
	port := freePort(t)
	base := "http://127.0.0.1:" + port
	t.Setenv("PLATFORM_RATE_LIMITS", "off")

	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	db := meta.DB()
	r, _ := db.Exec(`INSERT INTO organisations (name, slug) VALUES ('Shop', 'shop')`)
	org, _ := r.LastInsertId()
	r, _ = db.Exec(`INSERT INTO projects (organisation_id, name) VALUES (?, 'shop.example')`, org)
	pid, _ := r.LastInsertId()
	key := "pk_live_upgradetestkey000000"
	db.Exec(`INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, name) VALUES (?, ?, 'write', ?, ?, 'w')`, pid, org, key[:12], auth.Sha(key))
	meta.Close()

	go serve([]string{"--dev", "--data-dir", dir, "--addr", "127.0.0.1:" + port, "--base-url", base})
	for i := 0; ; i++ {
		if res, err := http.Get(base + "/healthz"); err == nil && res.StatusCode == 200 {
			break
		}
		if i > 100 {
			t.Fatal("the server did not start")
		}
		time.Sleep(200 * time.Millisecond)
	}
	get := func(path string) (int, string, http.Header) {
		res, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}

	// a site pinned to the oldest version: the exact file, forever
	code, body, _ := get("/s/" + oldest + "/w.js")
	if code != 200 || scripts.SRI([]byte(body)) != m[oldest]["w.js"] {
		t.Fatalf("the %s tag no longer gets its file: %d", oldest, code)
	}
	// and what it sends is still taken
	batch := fmt.Sprintf(`{"api_key":%q,"sent_at":%q,"lib":{"name":"@platform/web","version":%q},"events":[{"id":"0190b5c2-7f3e-7c1a-9b2d-3e4f5a6b7c8d","event":"$pageview","properties":{"$current_url":"https://shop.example/"},"timestamp":%q}]}`,
		key, time.Now().UTC().Format(time.RFC3339), oldest, time.Now().UTC().Format(time.RFC3339))
	res, err := http.Post(base+"/v1/b?key="+key, "text/plain", strings.NewReader(batch))
	if err != nil || res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("events from the %s script were refused: %v %d %s", oldest, err, res.StatusCode, b)
	}

	// the latest tag: the newest file, re-fetched within the hour
	code, body, h := get("/s/latest/w.js")
	if code != 200 || scripts.SRI([]byte(body)) != m[latest]["w.js"] {
		t.Fatalf("latest isn't %s", latest)
	}
	if h.Get("Cache-Control") != "public, max-age=3600" {
		t.Fatalf("latest cache: %q", h.Get("Cache-Control"))
	}

	// the off switch, for every version
	meta, _, _ = tiny.OpenMeta(ctx, dir)
	defer meta.Close()
	incident.Set(ctx, meta.DB(), "script_off", true, "test")
	time.Sleep(6 * time.Second)
	for _, p := range []string{"/s/" + oldest + "/w.js", "/s/" + latest + "/w.js", "/s/latest/w.js"} {
		if _, body, _ := get(p); !strings.Contains(body, "paused") {
			t.Errorf("%s still serves the script while it's off", p)
		}
	}
	if _, body, _ := get("/v1/c?key=" + key); !strings.Contains(body, `"off":true`) {
		t.Errorf("newer scripts aren't told to stop: %s", body)
	}
	incident.Set(ctx, meta.DB(), "script_off", false, "test")
}
