package admin

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* The audit log in the app (Databuddy parity): what happened in an organisation, newest first, for
 * its owners and admins. The log itself is one hash-chained table for the whole install (security
 * PRD 9.1); an organisation sees the entries about its projects, about itself, and its own members'
 * account events (sign-ins, passkeys, two-step), never another organisation's. */

func (a *API) auditLog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	org := intPath(r, "oid")
	switch auth.OrgRole(ctx, a.db(), a.who(r), org) {
	case "owner", "admin":
	case "":
		send(w, 404, bad("not_found", "That organisation does not exist."))
		return
	default:
		send(w, 403, bad("forbidden", "Only owners and admins can read the audit log."))
		return
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	pj := `CAST(json_extract(a.detail, '$.project_id') AS INTEGER)`
	og := func(k string) string { return `CAST(json_extract(a.detail, '$.` + k + `') AS INTEGER)` }
	rows, err := a.db().QueryContext(ctx, `SELECT a.id, a.at, a.action, coalesce(u.email, ''), coalesce(u.name, ''), a.detail FROM audit_log a LEFT JOIN users u ON u.id = a.user_id
		WHERE (`+pj+` IN (SELECT id FROM projects WHERE organisation_id = ?)
		    OR `+og("organisation_id")+` = ? OR `+og("from_org")+` = ? OR `+og("to_org")+` = ?
		    OR (a.user_id IN (SELECT user_id FROM memberships WHERE organisation_id = ?) AND json_extract(a.detail, '$.project_id') IS NULL
		        AND json_extract(a.detail, '$.organisation_id') IS NULL AND json_extract(a.detail, '$.from_org') IS NULL))
		  AND (? = 0 OR a.id < ?)
		ORDER BY a.id DESC LIMIT 101`, org, org, org, org, org, before, before)
	if err != nil {
		send(w, 500, bad("internal", "The audit log could not be read."))
		return
	}
	defer rows.Close()
	type entry struct {
		ID     int64          `json:"id"`
		At     string         `json:"at"`
		Action string         `json:"action"`
		Email  string         `json:"email,omitempty"`
		Name   string         `json:"name,omitempty"`
		Detail map[string]any `json:"detail"`
	}
	list := []entry{}
	for rows.Next() {
		var e entry
		var raw sql.NullString
		rows.Scan(&e.ID, &e.At, &e.Action, &e.Email, &e.Name, &raw)
		json.Unmarshal([]byte(raw.String), &e.Detail)
		delete(e.Detail, "user_id")
		list = append(list, e)
	}
	more := len(list) > 100
	if more {
		list = list[:100]
	}
	send(w, 200, map[string]any{"entries": list, "more": more})
}
