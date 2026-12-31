// Package insights serves saved insights, dashboards (with templates) and scheduled reports
// (PRD 10.11), ported from the Node server with the same JSON shapes. An insight keeps the
// question as the Insights page's own settings ("def"), never SQL; a dashboard keeps its tiles
// as one ordered JSON list in `layout`. Deletes are soft, so a tile can say who removed its insight.
package insights

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// API answers /api/projects/{id}/insights, /dashboards, /dashboard-templates, /subscriptions and
// /report-preview.
type API struct {
	DB      *sql.DB
	BaseURL string // links in emails and Slack messages
	// Who names the signed-in user (owner of new dashboards, who deleted an insight); 0 = unknown
	Who func(*http.Request) int64
	// Run answers one query spec (the Node QuerySpec JSON, e.g. {"kind":"trends",...}) and returns
	// its result sets in the order Node's compile() produced them: a list of row lists.
	Run func(ctx context.Context, projectID int64, spec json.RawMessage) (any, error)
	// Mail sends an email; nil or EmailReady false means email is not set up
	Mail       func(ctx context.Context, to []string, subject, text, html string) error
	EmailReady bool
	// HTTP posts to Slack; defaults to a client with a 15 s timeout
	HTTP *http.Client
	// Cards is the address of this week's share card, and a round number just passed; empty when off
	Cards func(ctx context.Context, project int64) (button, line, lineURL string)
}

const stamp = "2006-01-02T15:04:05.000Z"

func now() time.Time         { return time.Now().UTC() }
func iso(t time.Time) string { return t.UTC().Format(stamp) }

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string, field ...string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if len(field) > 0 {
		m["field"] = field[0]
	}
	return m
}

func pid(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

func num(r *http.Request, name string) int64 {
	v, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return v
}

func body(r *http.Request) map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&m)
	return m
}

func str(m map[string]json.RawMessage, k string) (string, bool) {
	raw, ok := m[k]
	if !ok {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var a any
		json.Unmarshal(raw, &a)
		if a == nil {
			return "", true
		}
		b, _ := json.Marshal(a)
		s = string(b)
	}
	return s, true
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func (a *API) who(r *http.Request) string {
	if a.Who != nil {
		if id := a.Who(r); id != 0 {
			var n string
			if a.DB.QueryRowContext(r.Context(), `SELECT coalesce(nullif(name,''), email) FROM users WHERE id = ?`, id).Scan(&n) == nil && n != "" {
				return n
			}
		}
	}
	return "you"
}

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}"
	mux.HandleFunc("GET "+p+"/insights", guard("viewer", a.listInsights))
	mux.HandleFunc("POST "+p+"/insights", guard("editor", a.createInsight))
	mux.HandleFunc("GET "+p+"/insights/{iid}", guard("viewer", a.getInsight))
	mux.HandleFunc("PATCH "+p+"/insights/{iid}", guard("editor", a.editInsight))
	mux.HandleFunc("DELETE "+p+"/insights/{iid}", guard("editor", a.deleteInsight))

	mux.HandleFunc("GET "+p+"/dashboards", guard("viewer", a.listDashboards))
	mux.HandleFunc("POST "+p+"/dashboards", guard("editor", a.createDashboard))
	mux.HandleFunc("POST "+p+"/dashboards/from-template", guard("editor", a.fromTemplate))
	mux.HandleFunc("GET "+p+"/dashboards/{did}", guard("viewer", a.getDashboard))
	mux.HandleFunc("PATCH "+p+"/dashboards/{did}", guard("editor", a.editDashboard))
	mux.HandleFunc("DELETE "+p+"/dashboards/{did}", guard("editor", a.deleteDashboard))
	mux.HandleFunc("POST "+p+"/dashboards/{did}/tiles", guard("editor", a.addTile))
	mux.HandleFunc("GET "+p+"/dashboards/{did}/report", guard("viewer", a.report))
	mux.HandleFunc("GET "+p+"/dashboard-templates", guard("viewer", a.listTemplates))

	mux.HandleFunc("GET "+p+"/subscriptions", guard("viewer", a.listSubs))
	mux.HandleFunc("POST "+p+"/subscriptions", guard("editor", a.createSub))
	mux.HandleFunc("DELETE "+p+"/subscriptions/{sid}", guard("editor", a.deleteSub))
	mux.HandleFunc("POST "+p+"/subscriptions/{sid}/test", guard("editor", a.testSub))
	mux.HandleFunc("GET "+p+"/report-preview", guard("viewer", a.preview))
}

/* ── tiles ── */

var (
	kinds     = map[string]bool{"trends": true, "funnels": true, "retention": true, "paths": true}
	presets   = map[string]bool{"today": true, "yesterday": true, "7d": true, "30d": true, "90d": true, "mtd": true, "12mo": true}
	tileTypes = map[string]bool{"insight": true, "text": true, "heading": true, "web": true}
	// a web analytics card on a dashboard (PRD 9.12, WA-36): which card, and its tab
	webCards = map[string]bool{"overview": true, "breakdown": true, "goals": true, "funnel": true}
	webDims  = map[string]bool{"": true, "pathname": true, "entry_page": true, "exit_page": true, "channel": true, "referrer_domain": true, "utm_source": true,
		"utm_medium": true, "utm_campaign": true, "country_code": true, "region_code": true, "city": true, "device_type": true, "browser": true, "os": true, "event": true}
)

type Tile struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	InsightID *int64   `json:"insight_id,omitempty"`
	Text      *string  `json:"text,omitempty"`
	W         int      `json:"w"`
	Preset    string   `json:"preset,omitempty"`
	Web       *WebCard `json:"web,omitempty"`
}

// cleanTiles: known types, sane sizes, short text, at most 60 tiles; nil when unreadable
// WebCard: the web analytics card a "web" tile shows; it follows the dashboard's date range.
type WebCard struct {
	Card      string `json:"card"`                // overview | breakdown | goals | funnel
	Dimension string `json:"dimension,omitempty"` // breakdown: which tab
	FunnelID  string `json:"funnel_id,omitempty"`
	Title     string `json:"title,omitempty"`
}

func cleanTiles(raw json.RawMessage) []Tile {
	var in []map[string]any
	if json.Unmarshal(raw, &in) != nil || len(in) > 60 {
		return nil
	}
	out := []Tile{}
	for _, t := range in {
		if t == nil {
			return nil
		}
		typ, _ := t["type"].(string)
		if !tileTypes[typ] {
			return nil
		}
		w := 1.0
		if typ == "heading" {
			w = 3
		}
		if v, ok := t["w"].(float64); ok {
			w = v
		}
		tile := Tile{Type: typ, W: 1}
		if w >= 1 && w <= 3 {
			tile.W = int(w + 0.5)
		}
		if id, ok := t["id"].(string); ok && len(id) <= 40 && id != "" {
			tile.ID = id
		} else {
			tile.ID = uuid()
		}
		if typ == "web" {
			b, _ := json.Marshal(t["web"])
			var wc WebCard
			if json.Unmarshal(b, &wc) != nil || !webCards[wc.Card] || !webDims[wc.Dimension] || len(wc.FunnelID) > 40 {
				return nil
			}
			if wc.Card == "breakdown" && wc.Dimension == "" {
				return nil
			}
			wc.Title = cut(strings.TrimSpace(wc.Title), 80)
			tile.Web = &wc
			out = append(out, tile)
			continue
		}
		if typ == "insight" {
			var n float64
			switch v := t["insight_id"].(type) {
			case float64:
				n = v
			case string:
				n, _ = strconv.ParseFloat(v, 64)
				if v == "" {
					return nil
				}
			default:
				return nil
			}
			if n != float64(int64(n)) {
				return nil
			}
			id := int64(n)
			tile.InsightID = &id
			if p, ok := t["preset"]; ok && p != nil {
				ps, _ := p.(string)
				if !presets[ps] {
					return nil
				}
				tile.Preset = ps
			}
		} else {
			s := ""
			if v, ok := t["text"]; ok && v != nil {
				if vs, ok := v.(string); ok {
					s = vs
				} else {
					b, _ := json.Marshal(v)
					s = string(b)
				}
			}
			s = cut(s, 8000)
			tile.Text = &s
		}
		out = append(out, tile)
	}
	return out
}

/* ── insights ── */

const insightCols = `id, name, kind, description, query_spec, updated_at, deleted_at, deleted_by`

type scanner interface{ Scan(...any) error }

func insightRow(s scanner) (map[string]any, error) {
	var id int64
	var name, kind, desc, spec, upd string
	var del, delBy sql.NullString
	if err := s.Scan(&id, &name, &kind, &desc, &spec, &upd, &del, &delBy); err != nil {
		return nil, err
	}
	m := map[string]any{"id": id, "name": name, "kind": kind, "description": desc, "def": json.RawMessage(spec), "updated_at": upd, "deleted_at": nil, "deleted_by": nil}
	if del.Valid {
		m["deleted_at"] = del.String
	}
	if delBy.Valid {
		m["deleted_by"] = delBy.String
	}
	return m, nil
}

func (a *API) listInsights(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := a.DB.QueryContext(ctx, `SELECT `+insightCols+` FROM insights WHERE project_id = ? AND deleted_at IS NULL ORDER BY updated_at DESC LIMIT 500`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Insights could not be read."))
		return
	}
	list := []map[string]any{}
	idx := map[int64]map[string]any{}
	for rows.Next() {
		m, err := insightRow(rows)
		if err != nil {
			continue
		}
		m["dashboards"] = []string{}
		list = append(list, m)
		idx[m["id"].(int64)] = m
	}
	rows.Close()
	// which dashboards show each insight
	dr, err := a.DB.QueryContext(ctx, `SELECT d.name, json_extract(j.value, '$.insight_id') FROM dashboards d, json_each(d.layout) j
		WHERE d.project_id = ? AND d.deleted_at IS NULL AND json_extract(j.value, '$.insight_id') IS NOT NULL`, pid(r))
	if err == nil {
		for dr.Next() {
			var n string
			var id int64
			if dr.Scan(&n, &id) == nil && idx[id] != nil {
				names := idx[id]["dashboards"].([]string)
				if !contains(names, n) {
					idx[id]["dashboards"] = append(names, n)
				}
			}
		}
		dr.Close()
	}
	for _, m := range list {
		sort.Strings(m["dashboards"].([]string))
	}
	send(w, 200, map[string]any{"insights": list})
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (a *API) getInsight(w http.ResponseWriter, r *http.Request) {
	m, err := insightRow(a.DB.QueryRowContext(r.Context(), `SELECT `+insightCols+` FROM insights WHERE project_id = ? AND id = ?`, pid(r), num(r, "iid")))
	if err != nil {
		send(w, 404, problem("not_found", "That insight does not exist."))
		return
	}
	send(w, 200, m)
}

func validDef(raw json.RawMessage) bool {
	var m map[string]any
	return len(raw) <= 20000 && json.Unmarshal(raw, &m) == nil && m != nil
}

func (a *API) createInsight(w http.ResponseWriter, r *http.Request) {
	b := body(r)
	name, _ := str(b, "name")
	name = cut(strings.TrimSpace(name), 200)
	if name == "" {
		send(w, 400, problem("missing_name", "Give the insight a name.", "name"))
		return
	}
	kind, _ := str(b, "kind")
	if !kinds[kind] {
		send(w, 400, problem("invalid_kind", "An insight is a trend, a funnel or a retention table."))
		return
	}
	if !validDef(b["def"]) {
		send(w, 400, problem("invalid_def", "The question could not be saved."))
		return
	}
	desc, _ := str(b, "description")
	var dash int64
	json.Unmarshal(b["dashboard_id"], &dash)
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, problem("internal", "The insight could not be saved."))
		return
	}
	defer tx.Rollback()
	t := iso(now())
	res, err := tx.ExecContext(ctx, `INSERT INTO insights (project_id, name, kind, description, query_spec, spec_version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
		pid(r), name, kind, cut(desc, 2000), string(b["def"]), t, t)
	if err != nil {
		send(w, 500, problem("internal", "The insight could not be saved."))
		return
	}
	id, _ := res.LastInsertId()
	if dash != 0 {
		tile, _ := json.Marshal(Tile{ID: uuid(), Type: "insight", InsightID: &id, W: 1})
		u, _ := tx.ExecContext(ctx, `UPDATE dashboards SET layout = json_insert(layout, '$[#]', json(?)), updated_at = ? WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, string(tile), t, pid(r), dash)
		if n, _ := u.RowsAffected(); n == 0 {
			send(w, 404, problem("not_found", "That dashboard does not exist."))
			return
		}
	}
	tx.Commit()
	send(w, 200, map[string]any{"id": id})
}

func (a *API) editInsight(w http.ResponseWriter, r *http.Request) {
	b := body(r)
	sets := []string{}
	vals := []any{}
	if v, ok := str(b, "name"); ok {
		n := cut(strings.TrimSpace(v), 200)
		if n == "" {
			send(w, 400, problem("missing_name", "Give the insight a name.", "name"))
			return
		}
		sets, vals = append(sets, "name = ?"), append(vals, n)
	}
	if v, ok := str(b, "description"); ok {
		sets, vals = append(sets, "description = ?"), append(vals, cut(v, 2000))
	}
	if raw, ok := b["def"]; ok {
		if !validDef(raw) {
			send(w, 400, problem("invalid_def", "The question could not be saved."))
			return
		}
		sets, vals = append(sets, "query_spec = ?"), append(vals, string(raw))
	}
	if len(sets) == 0 {
		send(w, 200, map[string]bool{"ok": true})
		return
	}
	vals = append(vals, iso(now()), pid(r), num(r, "iid"))
	res, err := a.DB.ExecContext(r.Context(), `UPDATE insights SET `+strings.Join(sets, ", ")+`, updated_at = ? WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, vals...)
	if n, _ := rowsOf(res, err); n == 0 {
		send(w, 404, problem("not_found", "That insight does not exist."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func rowsOf(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (a *API) deleteInsight(w http.ResponseWriter, r *http.Request) {
	res, err := a.DB.ExecContext(r.Context(), `UPDATE insights SET deleted_at = ?, deleted_by = ? WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, iso(now()), a.who(r), pid(r), num(r, "iid"))
	if n, _ := rowsOf(res, err); n == 0 {
		send(w, 404, problem("not_found", "That insight does not exist or was already deleted."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

/* ── dashboards ── */

const dashCols = `id, name, description, tags, certified, owner_name, layout, filters, timezone, template, updated_at`

func dashRow(s scanner) (map[string]any, error) {
	var id int64
	var name, desc, tags, layout, filters, upd string
	var cert bool
	var owner, tz, tpl sql.NullString
	if err := s.Scan(&id, &name, &desc, &tags, &cert, &owner, &layout, &filters, &tz, &tpl, &upd); err != nil {
		return nil, err
	}
	m := map[string]any{"id": id, "name": name, "description": desc, "tags": json.RawMessage(tags), "certified": cert, "owner": "you",
		"layout": json.RawMessage(layout), "filters": json.RawMessage(filters), "timezone": nil, "template": nil, "updated_at": upd}
	if owner.Valid {
		m["owner"] = owner.String
	}
	if tz.Valid {
		m["timezone"] = tz.String
	}
	if tpl.Valid {
		m["template"] = tpl.String
	}
	return m, nil
}

func (a *API) listDashboards(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT `+dashCols+` FROM dashboards WHERE project_id = ? AND deleted_at IS NULL ORDER BY certified DESC, updated_at DESC LIMIT 500`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Dashboards could not be read."))
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		if m, err := dashRow(rows); err == nil {
			list = append(list, m)
		}
	}
	send(w, 200, map[string]any{"dashboards": list})
}

func (a *API) getDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, err := dashRow(a.DB.QueryRowContext(ctx, `SELECT `+dashCols+` FROM dashboards WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, pid(r), num(r, "did")))
	if err != nil {
		send(w, 404, problem("not_found", "That dashboard does not exist."))
		return
	}
	// deleted insights come back too, so their tiles can say so
	ins := []map[string]any{}
	rows, err := a.DB.QueryContext(ctx, `SELECT `+insightCols+` FROM insights WHERE project_id = ? AND id IN
		(SELECT json_extract(j.value, '$.insight_id') FROM dashboards d, json_each(d.layout) j WHERE d.id = ?)`, pid(r), num(r, "did"))
	if err == nil {
		for rows.Next() {
			if m, err := insightRow(rows); err == nil {
				ins = append(ins, m)
			}
		}
		rows.Close()
	}
	d["insights"] = ins
	send(w, 200, d)
}

func (a *API) createDashboard(w http.ResponseWriter, r *http.Request) {
	b := body(r)
	name, _ := str(b, "name")
	name = cut(strings.TrimSpace(name), 200)
	if name == "" {
		send(w, 400, problem("missing_name", "Give the dashboard a name.", "name"))
		return
	}
	tiles := []Tile{}
	if raw, ok := b["tiles"]; ok && string(raw) != "null" {
		if tiles = cleanTiles(raw); tiles == nil {
			send(w, 400, problem("invalid_tiles", "The tiles could not be read."))
			return
		}
	}
	desc, _ := str(b, "description")
	var tpl any
	if v, _ := str(b, "template"); v != "" {
		tpl = cut(v, 60)
	}
	layout, _ := json.Marshal(tiles)
	t := iso(now())
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO dashboards (project_id, name, description, layout, template, owner_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		pid(r), name, cut(desc, 2000), string(layout), tpl, a.who(r), t, t)
	if err != nil {
		send(w, 500, problem("internal", "The dashboard could not be saved."))
		return
	}
	id, _ := res.LastInsertId()
	send(w, 200, map[string]any{"id": id})
}

func (a *API) editDashboard(w http.ResponseWriter, r *http.Request) {
	b := body(r)
	sets := []string{}
	vals := []any{}
	set := func(col string, v any) { sets, vals = append(sets, col+" = ?"), append(vals, v) }
	if v, ok := str(b, "name"); ok {
		n := cut(strings.TrimSpace(v), 200)
		if n == "" {
			send(w, 400, problem("missing_name", "Give the dashboard a name.", "name"))
			return
		}
		set("name", n)
	}
	if v, ok := str(b, "description"); ok {
		set("description", cut(v, 2000))
	}
	if raw, ok := b["tags"]; ok {
		var in []any
		if json.Unmarshal(raw, &in) != nil || len(in) > 20 {
			send(w, 400, problem("invalid_tags", "Use at most 20 tags."))
			return
		}
		out := []string{}
		for _, t := range in {
			s, ok := t.(string)
			if !ok {
				bb, _ := json.Marshal(t)
				s = string(bb)
			}
			s = cut(strings.TrimSpace(s), 40)
			if s != "" && !contains(out, s) {
				out = append(out, s)
			}
		}
		j, _ := json.Marshal(out)
		set("tags", string(j))
	}
	if raw, ok := b["certified"]; ok {
		var v any
		json.Unmarshal(raw, &v)
		set("certified", truthy(v))
	}
	if raw, ok := b["layout"]; ok {
		tiles := cleanTiles(raw)
		if tiles == nil {
			send(w, 400, problem("invalid_tiles", "The tiles could not be read."))
			return
		}
		j, _ := json.Marshal(tiles)
		set("layout", string(j))
	}
	if raw, ok := b["filters"]; ok {
		var f map[string]any
		json.Unmarshal(raw, &f)
		out := map[string]any{}
		if p, ok := f["preset"]; ok && p != nil {
			ps, _ := p.(string)
			if !presets[ps] {
				send(w, 400, problem("invalid_range", "That date range is not supported."))
				return
			}
			out["preset"] = ps
		}
		j, _ := json.Marshal(out)
		set("filters", string(j))
	}
	if raw, ok := b["timezone"]; ok {
		var tz *string
		json.Unmarshal(raw, &tz)
		if tz == nil || *tz == "" {
			set("timezone", nil)
		} else {
			if _, err := time.LoadLocation(*tz); err != nil || *tz == "Local" {
				send(w, 400, problem("invalid_timezone", "That timezone is not known."))
				return
			}
			set("timezone", *tz)
		}
	}
	if len(sets) == 0 {
		send(w, 200, map[string]bool{"ok": true})
		return
	}
	vals = append(vals, iso(now()), pid(r), num(r, "did"))
	res, err := a.DB.ExecContext(r.Context(), `UPDATE dashboards SET `+strings.Join(sets, ", ")+`, updated_at = ? WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, vals...)
	if n, _ := rowsOf(res, err); n == 0 {
		send(w, 404, problem("not_found", "That dashboard does not exist."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case nil:
		return false
	}
	return true
}

func (a *API) deleteDashboard(w http.ResponseWriter, r *http.Request) {
	res, err := a.DB.ExecContext(r.Context(), `UPDATE dashboards SET deleted_at = ? WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, iso(now()), pid(r), num(r, "did"))
	if n, _ := rowsOf(res, err); n == 0 {
		send(w, 404, problem("not_found", "That dashboard does not exist or was already deleted."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// addTile puts one tile at the end
func (a *API) addTile(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	tiles := cleanTiles(json.RawMessage("[" + string(raw) + "]"))
	if len(raw) == 0 || tiles == nil {
		send(w, 400, problem("invalid_tile", "The tile could not be read."))
		return
	}
	j, _ := json.Marshal(tiles[0])
	res, err := a.DB.ExecContext(r.Context(), `UPDATE dashboards SET layout = json_insert(layout, '$[#]', json(?)), updated_at = ?
		WHERE project_id = ? AND id = ? AND deleted_at IS NULL AND json_array_length(layout) < 60`, string(j), iso(now()), pid(r), num(r, "did"))
	if n, _ := rowsOf(res, err); n == 0 {
		send(w, 404, problem("not_found", "That dashboard does not exist or is full (60 tiles)."))
		return
	}
	send(w, 200, map[string]any{"tile": tiles[0]})
}
