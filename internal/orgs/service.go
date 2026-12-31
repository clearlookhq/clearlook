package orgs

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// Prop is the event property that holds the organisation's name
const Prop = "$org"

// Service answers capture ("which organisation, if any?") and the company view's API
type Service struct {
	DB     *sql.DB
	Events store.EventStore
	File   *File

	cache sync.Map // project → setting
}

type setting struct {
	On, EU bool
	at     time.Time
}

func (s *Service) settings(ctx context.Context, project int64) setting {
	if v, ok := s.cache.Load(project); ok && time.Since(v.(setting).at) < time.Minute {
		return v.(setting)
	}
	var on, eu int
	s.DB.QueryRowContext(ctx, `SELECT company_view, company_view_eu FROM projects WHERE id = ?`, project).Scan(&on, &eu)
	st := setting{On: on == 1, EU: eu == 1, at: time.Now()}
	s.cache.Store(project, st)
	return st
}

// Name is the organisation to keep on this site's events from ip, or "" (the site hasn't turned
// the company view on, the visitor is in Europe and the site hasn't turned that on, or the network
// is a home, mobile or hosting one). The ip itself is never kept.
func (s *Service) Name(ctx context.Context, project int64, ip, country string) string {
	if s == nil || s.File == nil {
		return ""
	}
	st := s.settings(ctx, project)
	if !st.On || (Europe(country) && !st.EU) {
		return ""
	}
	return s.File.Table().Name(ip)
}

// Wanted says whether any site has the company view on (the file is only fetched then)
func (s *Service) Wanted(ctx context.Context) bool {
	var one int
	s.DB.QueryRowContext(ctx, `SELECT 1 FROM projects WHERE company_view = 1 LIMIT 1`).Scan(&one)
	return one == 1
}

// Guard wraps a handler in a role check ("viewer", "editor", "admin")
type Guard func(role string, h http.HandlerFunc) http.HandlerFunc

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/companies"
	mux.HandleFunc("GET "+p, guard("viewer", s.list))
	mux.HandleFunc("GET "+p+"/settings", guard("viewer", s.getSettings))
	mux.HandleFunc("PUT "+p+"/settings", guard("admin", s.putSettings))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func pid(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

type settingsBody struct {
	On     bool   `json:"on"`
	EU     bool   `json:"eu"`
	Ready  bool   `json:"ready"` // the network file is loaded
	Credit string `json:"credit"`
}

func (s *Service) getSettings(w http.ResponseWriter, r *http.Request) {
	s.cache.Delete(pid(r))
	st := s.settings(r.Context(), pid(r))
	send(w, 200, settingsBody{On: st.On, EU: st.EU, Ready: s.File.Table() != nil, Credit: Credit})
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) {
	var b struct {
		On *bool `json:"on"`
		EU *bool `json:"eu"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b); err != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "Send on and eu as true or false."})
		return
	}
	ctx := r.Context()
	st := s.settings(ctx, pid(r))
	if b.On != nil {
		st.On = *b.On
	}
	if b.EU != nil {
		st.EU = *b.EU
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE projects SET company_view = ?, company_view_eu = ? WHERE id = ?`, bit(st.On), bit(st.EU), pid(r)); err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "The setting could not be saved."})
		return
	}
	s.cache.Delete(pid(r))
	slog.InfoContext(ctx, "company view changed", "project", pid(r), "on", st.On, "eu", st.EU)
	if st.On && s.File.Table() == nil {
		s.File.Kick()
	}
	send(w, 200, settingsBody{On: st.On, EU: st.EU, Ready: s.File.Table() != nil, Credit: Credit})
}

func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Org is one organisation that visited
type Org struct {
	Name     string   `json:"name"`
	Visitors int64    `json:"visitors"`
	Visits   int64    `json:"visits"`
	Pages    int64    `json:"pages"`
	Country  string   `json:"country"`
	Source   string   `json:"source"` // where its first visit came from
	Last     string   `json:"last"`
	Top      []string `json:"top"` // most-read pages
}

func (s *Service) q(ctx context.Context, sqlText string, args ...any) []store.Row {
	res, err := s.Events.Query(ctx, []store.Plan{{SQL: sqlText, Args: args}}, store.Limits{Timeout: 15 * time.Second, MaxRows: 5000})
	if err != nil {
		slog.Warn("orgs: query", "err", err)
		return nil
	}
	if len(res) == 0 {
		return nil
	}
	return res[0]
}

const orgCol = `json_extract_string(properties, '$."$org"')`

// list is "Organisations that visited": GET /api/projects/{id}/companies?days=30
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days != 7 && days != 90 {
		days = 30
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	project := uint64(pid(r))
	rows := s.q(ctx, `SELECT org, count(DISTINCT device_id) AS visitors, count(DISTINCT session_id) AS visits,
		count(*) FILTER (WHERE event = '$pageview') AS pages, max(timestamp) AS last, arg_max(country_code, timestamp) AS country,
		arg_min(utm_source, timestamp) AS utm, arg_min(referrer_domain, timestamp) AS ref, arg_min(channel, timestamp) AS ch
		FROM (SELECT *, `+orgCol+` AS org FROM events WHERE project_id = ? AND timestamp >= ? AND NOT is_bot)
		WHERE org IS NOT NULL AND org <> '' GROUP BY 1 ORDER BY pages DESC, visitors DESC LIMIT 200`, project, since)
	out := []*Org{}
	by := map[string]*Org{}
	var names []string
	for _, x := range rows {
		o := &Org{Name: str(x["org"]), Visitors: num(x["visitors"]), Visits: num(x["visits"]), Pages: num(x["pages"]),
			Country: str(x["country"]), Source: sourceOf(str(x["utm"]), str(x["ref"]), str(x["ch"])), Top: []string{}}
		if t, ok := x["last"].(time.Time); ok {
			o.Last = t.UTC().Format(time.RFC3339)
		}
		out = append(out, o)
		by[o.Name] = o
		names = append(names, o.Name)
	}
	if len(names) > 0 {
		pages := s.q(ctx, `SELECT org, pathname, count(*) AS n
			FROM (SELECT `+orgCol+` AS org, pathname FROM events WHERE project_id = ? AND timestamp >= ? AND NOT is_bot AND event = '$pageview')
			WHERE list_contains(?, org) GROUP BY 1, 2`, project, since, names)
		sort.SliceStable(pages, func(i, j int) bool { return num(pages[i]["n"]) > num(pages[j]["n"]) })
		for _, x := range pages {
			if o := by[str(x["org"])]; o != nil && len(o.Top) < 3 && str(x["pathname"]) != "" {
				o.Top = append(o.Top, str(x["pathname"]))
			}
		}
	}
	st := s.settings(ctx, pid(r))
	send(w, 200, map[string]any{"organisations": out, "days": days, "on": st.On, "eu": st.EU, "ready": s.File.Table() != nil, "credit": Credit})
}

func sourceOf(utm, ref, ch string) string {
	switch {
	case utm != "":
		return utm
	case ref != "":
		return ref
	case ch != "":
		return ch
	}
	return "Direct"
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func num(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case uint64:
		return int64(x)
	case uint32:
		return int64(x)
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}
