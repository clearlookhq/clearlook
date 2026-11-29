// Package integrations is the hub's one read (Databuddy PRD DD-6): for a project, what is
// connected and when it last heard something, across deploys, alerts, revenue, search, imports
// and AI crawlers. Each row comes from its own feature's table; a missing table reads as "not set up".
package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
)

type API struct{ DB *sql.DB }

// Item is one integration's state
type Item struct {
	ID        string `json:"id"`
	Connected bool   `json:"connected"`
	Detail    string `json:"detail,omitempty"`
	Last      string `json:"last,omitempty"`
	Count     int    `json:"count,omitempty"`
	Failing   bool   `json:"failing,omitempty"`
}

func (a *API) Mount(mux *http.ServeMux, guard func(string, http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/projects/{id}/integrations", guard("viewer", a.list))
}

func (a *API) one(ctx context.Context, q string, args ...any) (n int, detail, last string) {
	var d, l sql.NullString
	if a.DB.QueryRowContext(ctx, q, args...).Scan(&n, &d, &l) != nil {
		return 0, "", ""
	}
	return n, d.String, l.String
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	items := []Item{}
	add := func(id string, n int, detail, last string) {
		items = append(items, Item{ID: id, Connected: n > 0, Count: n, Detail: detail, Last: last})
	}
	n, d, l := a.one(ctx, `SELECT count(*), max(repo), max(last_event_at) FROM github_hooks WHERE project_id = ?`, p)
	add("github", n, d, l)
	n, d, _ = a.one(ctx, `SELECT count(*), group_concat(vercel_project, ', '), '' FROM vercel_links WHERE project_id = ?`, p)
	add("vercel", n, d, "")
	n, d, l = a.one(ctx, `SELECT count(*), max(site_url), '' FROM gsc_connections WHERE project_id = ?`, p)
	add("search_console", n, d, l)
	n, d, l = a.one(ctx, `SELECT count(*), group_concat(DISTINCT provider), max(last_event_at) FROM revenue_connections WHERE project_id = ?`, p)
	add("revenue", n, d, l)
	n, d, l = a.one(ctx, `SELECT count(*), group_concat(DISTINCT source), max(created_at) FROM web_imports WHERE project_id = ? AND status = 'done'`, p)
	add("imports", n, d, l)
	n, _, l = a.one(ctx, `SELECT count(DISTINCT bot), '', max(last_at) FROM ai_reads WHERE project_id = ?`, p)
	add("crawlers", n, "", l)
	// alert channels, one row per kind
	rows, err := a.DB.QueryContext(ctx, `SELECT kind, count(*), max(last_sent_at), sum(status = 'failing') FROM notify_channels WHERE project_id = ? GROUP BY kind`, p)
	if err == nil {
		for rows.Next() {
			var kind string
			var c, failing int
			var last sql.NullString
			rows.Scan(&kind, &c, &last, &failing)
			items = append(items, Item{ID: "alerts:" + kind, Connected: true, Count: c, Last: last.String, Failing: failing > 0})
		}
		rows.Close()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"items": items})
}
