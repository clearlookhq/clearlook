// seed: a team, a person with a password and a full-access key, for local screenshots only
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"github.com/johntony1/product-platform/internal/auth"
	"github.com/johntony1/product-platform/internal/store/tiny"
)

func main() {
	dir, email := os.Args[1], os.Args[2]
	name, team := "Ada Okafor", "Clearlook Coffee"
	if len(os.Args) > 4 {
		name, team = os.Args[3], os.Args[4]
	}
	pw, key := secret(12), "pat_shots_"+secret(16)
	meta, _, err := tiny.OpenMeta(context.Background(), dir)
	if err != nil {
		panic(err)
	}
	db := meta.DB()
	var owner int64
	db.QueryRow(`SELECT id FROM roles WHERE name = 'owner' AND organisation_id IS NULL`).Scan(&owner)
	r, _ := db.Exec(`INSERT INTO organisations (name, slug) VALUES (?, lower(replace(?, ' ', '-')))`, team, team)
	org, _ := r.LastInsertId()
	r, _ = db.Exec(`INSERT INTO users (email, name, password_hash, email_verified_at) VALUES (?, ?, ?, ?)`, email, name, auth.HashPassword(pw), time.Now().UTC().Format(time.RFC3339))
	uid, _ := r.LastInsertId()
	db.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (?, ?, ?)`, uid, org, owner)
	db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', 'shots', ?, ?, '["*"]', ?)`, org, key[:12], auth.Sha(key), uid)
	meta.Close()
	// kept on disk next to the data, never printed in the transcript
	os.WriteFile(dir+"/.seed", []byte(fmt.Sprintf("ORG=%d\nKEY=%s\nPW=%s\n", org, key, pw)), 0o600)
}

func secret(n int) string { b := make([]byte, n); rand.Read(b); return hex.EncodeToString(b) }
