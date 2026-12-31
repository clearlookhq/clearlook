package notify

import (
	"encoding/json"
	"net/http"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * INBOX: the bell (in-app notifications)
 *   what     every alert from every project the person can see:
 *            Inbox holds the important ones (warning, critical),
 *            General the rest (info), Archived what they put away
 *   unread   no read mark, or one older than the alert's (re)start
 *   who      the same rules as project roles: org owners and admins
 *            see every project; members see those with a role of
 *            their own or a default role other than none
 *   email    still only for what reaches a channel's severity, so
 *            small things land here and nowhere else
 * ───────────────────────────────────────────────────────── */

const visible = `SELECT p.id FROM projects p
	JOIN memberships m ON m.organisation_id = p.organisation_id AND m.user_id = ?1
	JOIN roles r ON r.id = m.role_id
	LEFT JOIN project_roles pr ON pr.project_id = p.id AND pr.user_id = ?1
	WHERE r.name IN ('owner','admin') OR pr.role IS NOT NULL OR p.default_member_role <> 'none'`

// MountInbox adds the bell's routes; they act for the signed-in person across their projects.
// signedIn is the server's session check (it sets who the person is); who reads their id.
func (h *Hub) MountInbox(mux *http.ServeMux, signedIn func(http.HandlerFunc) http.HandlerFunc, who func(*http.Request) int64) {
	person := func(f func(w http.ResponseWriter, r *http.Request, uid int64)) http.HandlerFunc {
		return signedIn(func(w http.ResponseWriter, r *http.Request) {
			uid := who(r)
			if uid == 0 {
				send(w, 401, map[string]string{"code": "unauthenticated", "message": "Sign in to see notifications."})
				return
			}
			f(w, r, uid)
		})
	}
	mux.HandleFunc("GET /api/inbox", person(h.inboxList))
	mux.HandleFunc("POST /api/inbox/read", person(h.inboxRead))
	mux.HandleFunc("POST /api/inbox/archive", person(h.inboxArchive))
}

type inboxItem struct {
	ID        string `json:"id"`
	ProjectID int64  `json:"project_id"`
	Project   string `json:"project"`
	Source    string `json:"source"`
	Severity  string `json:"severity"`
	Status    string `json:"status"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
	Link      string `json:"link"`
	Count     int    `json:"count"`
	At        string `json:"at"`
	Unread    bool   `json:"unread"`
	Archived  bool   `json:"archived"`
}

// the alert's latest start: when it fired, or when it came back
const started = `coalesce((SELECT max(e.at) FROM alert_events e WHERE e.alert_id = a.id AND e.kind IN ('fired','reopened')), a.first_at)`

func (h *Hub) inboxList(w http.ResponseWriter, r *http.Request, uid int64) {
	tab := r.URL.Query().Get("tab")
	where := "s.archived_at IS NULL AND a.severity IN ('warning','critical')"
	switch tab {
	case "general":
		where = "s.archived_at IS NULL AND a.severity = 'info'"
	case "archived":
		where = "s.archived_at IS NOT NULL"
	}
	rows, err := h.db().QueryContext(r.Context(), `SELECT a.id, a.project_id, p.name, a.source, a.severity, a.status, a.title, coalesce(a.summary, ''), a.links_json, a.count, `+started+`,
		s.read_at IS NULL OR s.read_at < `+started+`, s.archived_at IS NOT NULL
		FROM alerts a JOIN projects p ON p.id = a.project_id
		LEFT JOIN inbox_state s ON s.alert_id = a.id AND s.user_id = ?1
		WHERE a.project_id IN (`+visible+`) AND `+where+`
		ORDER BY `+started+` DESC LIMIT 100`, uid)
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Notifications could not be read."})
		return
	}
	defer rows.Close()
	items := []inboxItem{}
	for rows.Next() {
		var it inboxItem
		var links string
		if rows.Scan(&it.ID, &it.ProjectID, &it.Project, &it.Source, &it.Severity, &it.Status, &it.Title, &it.Summary, &links, &it.Count, &it.At, &it.Unread, &it.Archived) != nil {
			continue
		}
		var l map[string]string
		json.Unmarshal([]byte(links), &l)
		it.Link = l["source"]
		items = append(items, it)
	}
	// the unread counts for the tabs and the bell
	counts := map[string]int{}
	cr, err := h.db().QueryContext(r.Context(), `SELECT CASE WHEN a.severity = 'info' THEN 'general' ELSE 'inbox' END, count(*)
		FROM alerts a LEFT JOIN inbox_state s ON s.alert_id = a.id AND s.user_id = ?1
		WHERE a.project_id IN (`+visible+`) AND s.archived_at IS NULL AND (s.read_at IS NULL OR s.read_at < `+started+`) GROUP BY 1`, uid)
	if err == nil {
		for cr.Next() {
			var k string
			var n int
			cr.Scan(&k, &n)
			counts[k] = n
		}
		cr.Close()
	}
	send(w, 200, map[string]any{"items": items, "unread": counts})
}

// inboxRead marks items read: the ids given, or every unread one in a tab ("all": true)
func (h *Hub) inboxRead(w http.ResponseWriter, r *http.Request, uid int64) {
	var in struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
		Tab string   `json:"tab"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		send(w, 400, map[string]string{"code": "bad_request", "message": "Say which notifications to mark read."})
		return
	}
	ids := in.IDs
	if in.All {
		sev := "a.severity IN ('warning','critical')"
		if in.Tab == "general" {
			sev = "a.severity = 'info'"
		}
		rows, err := h.db().QueryContext(r.Context(), `SELECT a.id FROM alerts a WHERE a.project_id IN (`+visible+`) AND `+sev, uid)
		if err == nil {
			for rows.Next() {
				var id string
				rows.Scan(&id)
				ids = append(ids, id)
			}
			rows.Close()
		}
	}
	h.mark(r, uid, ids, "read_at", true)
	send(w, 200, map[string]any{"ok": true, "marked": len(ids)})
}

// inboxArchive puts items away, or brings them back ("archived": false)
func (h *Hub) inboxArchive(w http.ResponseWriter, r *http.Request, uid int64) {
	var in struct {
		IDs      []string `json:"ids"`
		Archived bool     `json:"archived"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.IDs) == 0 {
		send(w, 400, map[string]string{"code": "bad_request", "message": "Say which notifications to archive."})
		return
	}
	h.mark(r, uid, in.IDs, "archived_at", in.Archived)
	if in.Archived {
		h.mark(r, uid, in.IDs, "read_at", true)
	}
	send(w, 200, map[string]any{"ok": true})
}

// mark sets (or clears) one column for alerts the person can see
func (h *Hub) mark(r *http.Request, uid int64, ids []string, col string, on bool) {
	if len(ids) == 0 || (col != "read_at" && col != "archived_at") {
		return
	}
	val := any(nil)
	if on {
		val = iso(now())
	}
	for i := 0; i < len(ids); i += 200 {
		part := ids[i:min(i+200, len(ids))]
		args := []any{uid, val}
		for _, id := range part {
			args = append(args, id)
		}
		h.db().ExecContext(r.Context(), `INSERT INTO inbox_state (user_id, alert_id, `+col+`)
			SELECT ?1, a.id, ?2 FROM alerts a WHERE a.id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`) AND a.project_id IN (`+visible+`)
			ON CONFLICT (user_id, alert_id) DO UPDATE SET `+col+` = excluded.`+col, args...)
	}
}
