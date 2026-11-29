package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

/* ─────────────────────────────────────────────────────────
 * platform demo-account: one shared login for testers
 *
 *   who       a demo person (default demo@example.com) who owns a
 *             team of their own, "Demo", and nothing else: no
 *             access to anyone's real sites, never an instance admin
 *   data      the running server makes the full sample project in
 *             that team, exactly as "Explore sample data" does
 *             (70 days of visits, replays, errors, a dashboard, an
 *             uptime monitor, links), and keeps it live
 *   password  a new one on every run (that is also how to reset it,
 *             and how to lock testers out: run it again)
 *   secret    written only to --out (mode 600), never printed
 * ───────────────────────────────────────────────────────── */

func demoAccount(args []string) error {
	email, out := "demo@example.com", ""
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--email" && i+1 < len(args):
			email, i = args[i+1], i+1
		case strings.HasPrefix(a, "--email="):
			email = strings.TrimPrefix(a, "--email=")
		case a == "--out" && i+1 < len(args):
			out, i = args[i+1], i+1
		case strings.HasPrefix(a, "--out="):
			out = strings.TrimPrefix(a, "--out=")
		default:
			rest = append(rest, a)
		}
	}
	if out == "" {
		return fmt.Errorf("say where to write the login: --out /path/to/file (it is never printed)")
	}
	o, err := flags("demo-account", rest)
	if err != nil {
		return err
	}
	if o.baseURL == "" {
		return fmt.Errorf("--base-url (or BASE_URL) is needed to ask the server for the sample project")
	}
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, o.dataDir)
	if err != nil {
		return err
	}
	defer meta.Close()
	db := meta.DB()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	pw := readablePassword()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var uid int64
	switch err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&uid); err {
	case nil:
		var admin int
		tx.QueryRowContext(ctx, `SELECT is_instance_admin FROM users WHERE id = ?`, uid).Scan(&admin)
		if admin == 1 {
			return fmt.Errorf("%s is an instance admin; pick another --email for testers", email)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, email_verified_at = coalesce(email_verified_at, ?), updated_at = ? WHERE id = ?`, auth.HashPassword(pw), now, now, uid); err != nil {
			return err
		}
		// a new password signs everyone out
		tx.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, now, uid)
	case sql.ErrNoRows:
		res, err := tx.ExecContext(ctx, `INSERT INTO users (email, name, password_hash, email_verified_at) VALUES (?, 'Demo tester', ?, ?)`, email, auth.HashPassword(pw), now)
		if err != nil {
			return err
		}
		uid, _ = res.LastInsertId()
	default:
		return err
	}
	// a team of their own, which they own
	var oid int64
	err = tx.QueryRowContext(ctx, `SELECT m.organisation_id FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = ? AND r.name = 'owner' ORDER BY m.organisation_id LIMIT 1`, uid).Scan(&oid)
	if err == sql.ErrNoRows {
		res, err := tx.ExecContext(ctx, `INSERT INTO organisations (name, slug) VALUES ('Demo', ?)`, fmt.Sprintf("demo-%d", time.Now().Unix()))
		if err != nil {
			return err
		}
		oid, _ = res.LastInsertId()
		if err := auth.JoinOrg(ctx, tx, uid, oid, "owner"); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	// a session for this run only, to ask the server for the sample project as them
	tok := auth.Token(32)
	exp := time.Now().UTC().Add(15 * time.Minute).Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO sessions (id, user_id, method, last_seen_at, expires_at) VALUES (?, ?, 'cli', ?, ?)`, auth.Sha(tok), uid, now, exp); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	defer db.ExecContext(context.Background(), `UPDATE sessions SET revoked_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339Nano), auth.Sha(tok))

	base := strings.TrimSuffix(o.baseURL, "/")
	req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s/api/orgs/%d/demo", base, oid), strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", auth.Cookie+"="+tok)
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("ask the server for the sample project (is it running at %s?): %w", base, err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("the server would not make the sample project: %s %s", resp.Status, strings.TrimSpace(string(body)))
	}

	// the dashboard, monitor and links are made as this person once the data is in, so keep their
	// session until the sample says ready (and ask once more, which makes any piece still missing)
	fmt.Println("Filling the sample project (a minute or two)…")
	status := func() string {
		var st struct {
			Status string `json:"status"`
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/api/orgs/%d/demo", base, oid), nil)
		req.Header.Set("Cookie", auth.Cookie+"="+tok)
		if r, err := http.DefaultClient.Do(req); err == nil {
			json.NewDecoder(r.Body).Decode(&st)
			r.Body.Close()
		}
		return st.Status
	}
	wait := func() {
		for i := 0; i < 120 && status() != "ready"; i++ {
			time.Sleep(5 * time.Second)
		}
	}
	wait()
	// ask once more: a sample whose dashboard, monitor or links are missing gets them now
	again, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s/api/orgs/%d/demo", base, oid), strings.NewReader("{}"))
	again.Header.Set("Content-Type", "application/json")
	again.Header.Set("Cookie", auth.Cookie+"="+tok)
	if r, err := http.DefaultClient.Do(again); err == nil {
		r.Body.Close()
		if r.StatusCode == 202 {
			wait()
		}
	}

	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fmt.Fprintf(f, "Demo login for testers\n\nSign in:  %s/login\nEmail:    %s\nPassword: %s\n\nThis account owns a team called Demo with its own sample project, and nothing else.\nRun platform demo-account again to reset the password (that also signs everyone out).\n", base, email, pw)
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Printf("Demo login ready for %s in team Demo, with the sample project.\nThe password is in %s (not printed).\n", email, out)
	return nil
}

// readablePassword: 4 groups of 4 from letters and digits that are hard to mix up, 19 characters
func readablePassword() string {
	const set = "abcdefghjkmnpqrstuvwxyz23456789"
	var b strings.Builder
	for i := 0; i < 16; i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		b.WriteByte(set[n.Int64()])
	}
	return b.String()
}
