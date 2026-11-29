package mfa

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestSecondStepFlow(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	sealer, err := notify.OpenSealer(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := db.ExecContext(ctx, `INSERT INTO users (email, password_hash) VALUES ('ada@example.com', ?)`, auth.HashPassword("a long enough password"))
	uid, _ := res.LastInsertId()
	s := &Service{DB: db, Sealer: sealer, Issuer: "Clearlook", Who: func(r *http.Request) *auth.Who {
		return &auth.Who{UserID: uid, Email: "ada@example.com", SessionID: []byte("s")}
	}}
	mux := http.NewServeMux()
	s.Mount(mux, func(h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(path string, in any) (int, map[string]any) {
		b, _ := json.Marshal(in)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(b)))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	_, st := call("/api/auth/mfa/totp/start", nil)
	secret := st["secret"].(string)
	now := time.Now()
	c0, _ := code(secret, uint64(now.Unix()/30)-1)
	if code, _ := call("/api/auth/mfa/totp/confirm", map[string]string{"code": "000000"}); code != 400 {
		t.Fatalf("a wrong first code turned it on: %d", code)
	}
	codeNo, out := call("/api/auth/mfa/totp/confirm", map[string]string{"code": c0})
	if codeNo != 200 {
		t.Fatalf("confirm: %d %v", codeNo, out)
	}
	recovery := out["recovery_codes"].([]any)
	if len(recovery) != 10 || !auth.NeedsSecondStep(ctx, db, uid) {
		t.Fatalf("not on: %v", out)
	}

	ticket, _ := auth.Ticket(ctx, db, uid, "password")
	if code, _ := call("/api/auth/mfa/verify", map[string]string{"ticket": ticket, "code": "123456"}); code != 401 {
		t.Fatalf("wrong code signed in: %d", code)
	}
	// the code used to turn it on can't be used again
	if code, _ := call("/api/auth/mfa/verify", map[string]string{"ticket": ticket, "code": c0}); code != 401 {
		t.Fatalf("a used code signed in again: %d", code)
	}
	c1, _ := code(secret, uint64(now.Unix()/30))
	if code, out := call("/api/auth/mfa/verify", map[string]string{"ticket": ticket, "code": c1}); code != 200 {
		t.Fatalf("right code: %d %v", code, out)
	}
	var method string
	var mfa int
	db.QueryRowContext(ctx, `SELECT method, mfa FROM sessions WHERE user_id = ?`, uid).Scan(&method, &mfa)
	if method != "password+totp" || mfa != 1 {
		t.Fatalf("session: %s %d", method, mfa)
	}
	// a recovery code works once
	t2, _ := auth.Ticket(ctx, db, uid, "email_code")
	if code, _ := call("/api/auth/mfa/verify", map[string]string{"ticket": t2, "code": recovery[0].(string)}); code != 200 {
		t.Fatalf("recovery code refused: %d", code)
	}
	t3, _ := auth.Ticket(ctx, db, uid, "email_code")
	if code, _ := call("/api/auth/mfa/verify", map[string]string{"ticket": t3, "code": recovery[0].(string)}); code != 401 {
		t.Fatalf("recovery code used twice: %d", code)
	}
}
