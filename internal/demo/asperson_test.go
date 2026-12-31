package demo

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// TestAsPerson: the sample's own sign-in works as the person, keeps their second step only if they
// had it, and stops working once done; nobody to act as gives no cookie
func TestAsPerson(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	if _, err := db.Exec(`INSERT INTO users (id, email, name) VALUES (7, 'p@shop.io', 'P')`); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: db}
	who := func(cookie string) *auth.Who {
		r := httptest.NewRequest("GET", "/api/auth/me", nil)
		r.Header.Set("Cookie", cookie)
		w, err := auth.FromRequest(ctx, db, r)
		if err != nil {
			return nil
		}
		return w
	}
	cookie, done := s.asPerson(ctx, 7)
	w := who(cookie)
	if w == nil || w.UserID != 7 || w.MFA {
		t.Fatalf("as the person: %+v", w)
	}
	done()
	if who(cookie) != nil {
		t.Fatal("still works after done")
	}
	if c, done := s.asPerson(ctx, 0); c != "" {
		t.Fatal("a cookie for nobody")
	} else {
		done()
	}
}
