package shares

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestShort(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1k", 1234: "1.2k", 12345: "12k", 1_260_000: "1.3M", 2_000_000: "2M"} {
		if got := Short(n); got != want {
			t.Errorf("Short(%d) = %s, want %s", n, got, want)
		}
	}
}

// a link with a password, a turned-off link and an unknown token all look the same: not found
func TestBadgeOnlyForPublicLinks(t *testing.T) {
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	d := meta.DB()
	d.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop')`)
	d.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (1, 1, 'Shop', 'UTC')`)
	d.Exec(`INSERT INTO web_shares (id, project_id, token, name, password_hash) VALUES ('shr_a', 1, 'locked0000000000000000', 'Client', 'argon2-hash')`)
	d.Exec(`INSERT INTO web_shares (id, project_id, token, name, revoked_at) VALUES ('shr_b', 1, 'revoked000000000000000', 'Old', '2026-01-01')`)
	a := &API{DB: d}
	mux := http.NewServeMux()
	a.mountBadges(mux)
	for _, path := range []string{"/badge/locked0000000000000000.svg", "/widget/locked0000000000000000", "/api/share/locked0000000000000000/live",
		"/badge/revoked000000000000000.svg", "/badge/unknown000000000000000.svg", "/badge/locked0000000000000000.png"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 404 {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}
