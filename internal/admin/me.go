package admin

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* ── joining by invitation ── */

func (a *API) inviteInfo(w http.ResponseWriter, r *http.Request) {
	var email, org string
	var inviter, inviterEmail sql.NullString
	var has int
	err := a.db().QueryRowContext(r.Context(), `
		SELECT t.email, o.name, u.name, u.email, (SELECT count(*) FROM users x WHERE x.email = t.email)
		  FROM auth_tokens t JOIN organisations o ON o.id = t.organisation_id LEFT JOIN users u ON u.id = t.invited_by
		 WHERE t.token_hash = ? AND t.kind = 'invite' AND t.used_at IS NULL AND t.expires_at > ?`, auth.Sha(r.URL.Query().Get("token")), now()).
		Scan(&email, &org, &inviter, &inviterEmail, &has)
	if err != nil {
		send(w, 404, bad("invite_expired", "This invitation has expired or was used. Ask for a new one."))
		return
	}
	by := inviter.String
	if by == "" {
		by = inviterEmail.String
	}
	send(w, 200, map[string]any{"email": email, "org": org, "inviter": by, "has_account": has > 0})
}

// signup: only with an invitation (the first account is made by setup).
func (a *API) signup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b struct {
		Invite   string `json:"invite"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	read(r, &b)
	if p := auth.PasswordProblem(b.Password); p != "" {
		send(w, 400, bad("weak_password", p, "password"))
		return
	}
	hash := auth.Sha(b.Invite)
	var email, role, pr string
	var orgID int64
	if a.db().QueryRowContext(ctx, `SELECT email, organisation_id, coalesce(org_role, 'member'), project_roles FROM auth_tokens
		WHERE token_hash = ? AND kind = 'invite' AND used_at IS NULL AND expires_at > ?`, hash, now()).Scan(&email, &orgID, &role, &pr) != nil {
		send(w, 400, bad("invite_expired", "This invitation has expired or was used. Ask for a new one."))
		return
	}
	name := strings.TrimSpace(b.Name)
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	var uid int64
	err := a.Meta.Tx(ctx, func(tx *sql.Tx) error {
		// the token is spent inside the same transaction, so one link makes one account
		res, err := tx.ExecContext(ctx, `UPDATE auth_tokens SET used_at = ? WHERE token_hash = ? AND used_at IS NULL`, now(), hash)
		if err != nil {
			return err
		}
		if affected(res) == 0 {
			return sql.ErrNoRows
		}
		if tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&uid) != nil {
			var n any
			if name != "" {
				n = name
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO users (email, name, password_hash, email_verified_at) VALUES (?, ?, ?, ?)`, email, n, auth.HashPassword(b.Password), now())
			if err != nil {
				return err
			}
			uid, _ = res.LastInsertId()
		}
		if err := auth.JoinOrg(ctx, tx, uid, orgID, role); err != nil {
			return err
		}
		roles := map[string]string{}
		json.Unmarshal([]byte(pr), &roles)
		for p, rl := range roles {
			if projectRoles[rl] {
				if _, err := tx.ExecContext(ctx, `INSERT INTO project_roles (project_id, user_id, role) VALUES (?, ?, ?) ON CONFLICT (project_id, user_id) DO UPDATE SET role = excluded.role`, p, uid, rl); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == sql.ErrNoRows {
		send(w, 400, bad("invite_expired", "This invitation has expired or was used. Ask for a new one."))
		return
	}
	if err != nil {
		send(w, 500, bad("internal", "Your account could not be made. Try again."))
		return
	}
	audit("member_joined", "user_id", uid, "organisation_id", orgID, "role", role)
	if err := auth.StartSession(ctx, a.db(), w, r, uid, "password", a.secure()); err != nil {
		send(w, 500, bad("internal", "You joined, but signing in failed. Sign in with your new password."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

/* ── you ── */

func (a *API) changeMe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := a.who(r)
	if who.UserID == 0 {
		send(w, 400, bad("not_a_person", "Service keys have no profile."))
		return
	}
	var b struct {
		Name     *string `json:"name"`
		Password *string `json:"password"`
		Current  string  `json:"current"`
	}
	read(r, &b)
	if b.Password != nil {
		if p := auth.PasswordProblem(*b.Password); p != "" {
			send(w, 400, bad("weak_password", p, "password"))
			return
		}
		var old sql.NullString
		a.db().QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, who.UserID).Scan(&old)
		if old.Valid && !auth.VerifyPassword(old.String, b.Current) {
			send(w, 400, bad("wrong_password", "Your current password is not right.", "current"))
			return
		}
	}
	if b.Name != nil {
		name := strings.TrimSpace(*b.Name)
		if len([]rune(name)) > 120 {
			name = string([]rune(name)[:120])
		}
		var n any
		if name != "" {
			n = name
		}
		a.db().ExecContext(ctx, `UPDATE users SET name = ?, updated_at = ? WHERE id = ?`, n, now(), who.UserID)
	}
	if b.Password != nil {
		a.db().ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, auth.HashPassword(*b.Password), now(), who.UserID)
		// a new password signs every other session out
		cur := who.SessionID
		if cur == nil {
			cur = []byte{}
		}
		a.db().ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL AND id <> ?`, now(), who.UserID, cur)
		audit("password_changed", "user_id", who.UserID)
	}
	send(w, 200, map[string]bool{"ok": true})
}

func (a *API) sessions(w http.ResponseWriter, r *http.Request) {
	who := a.who(r)
	rows, err := a.db().QueryContext(r.Context(), `SELECT id, ip, user_agent, method, last_seen_at, created_at FROM sessions
		WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ? ORDER BY last_seen_at DESC`, who.UserID, now())
	if err != nil {
		send(w, 500, bad("internal", "Sessions could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id []byte
		var ip, ua sql.NullString
		var method, seen, created string
		rows.Scan(&id, &ip, &ua, &method, &seen, &created)
		out = append(out, map[string]any{"id": hex.EncodeToString(id), "ip": nullStr(ip), "user_agent": nullStr(ua), "method": method,
			"last_seen_at": seen, "created_at": created, "current": who.SessionID != nil && string(id) == string(who.SessionID)})
	}
	send(w, 200, map[string]any{"sessions": out})
}

func (a *API) endSession(w http.ResponseWriter, r *http.Request) {
	who := a.who(r)
	id := r.PathValue("sid")
	if !hexID.MatchString(id) {
		send(w, 404, bad("not_found", "That session does not exist."))
		return
	}
	h, _ := hex.DecodeString(id)
	res, err := a.db().ExecContext(r.Context(), `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND id = ? AND revoked_at IS NULL`, now(), who.UserID, h)
	if err != nil || affected(res) == 0 {
		send(w, 404, bad("not_found", "That session does not exist."))
		return
	}
	audit("session_revoked", "user_id", who.UserID)
	send(w, 200, map[string]bool{"ok": true})
}
