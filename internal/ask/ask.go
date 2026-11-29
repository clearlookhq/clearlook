// Package ask answers a question in a sentence (PRD 17.11, 41): the question becomes a saved-insight
// setup (a trend, a funnel or a retention grid, in the same shape the builder saves), the server
// checks it against the project's real events, runs it, and the model describes the totals.
//
//	what leaves the server   event names with their totals and the team's descriptions, goal names,
//	                         the dimensions a chart can break down by, today's date; then the
//	                         aggregated result (totals, a few buckets, top breakdown keys). Never a
//	                         person's rows, properties or recordings.
//	where it goes            what the instance admin sets (Settings, AI, or the environment): Claude
//	                         through Anthropic's own API (AI_PROVIDER=anthropic, AI_API_KEY), or one
//	                         OpenAI-compatible address (AI_BASE_URL, AI_API_KEY, AI_MODEL), which
//	                         covers OpenAI, Ollama, vLLM and LiteLLM. Off until set.
//	what it may do           nothing without a click: the answer carries the setup and the exact
//	                         query; opening and saving the chart is the person's.
package ask

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Sealer interface {
	Seal(plain string) []byte
	Open(sealed []byte) (string, error)
}

type Service struct {
	Meta   *sql.DB
	Events *sql.DB
	Sealer Sealer
	// Run answers a query spec (the same compiler the app uses)
	Run func(ctx context.Context, projectID int64, raw json.RawMessage) (any, error)
	// Admin says whether the person asking is an instance admin; UserID who they are
	Admin  func(*http.Request) bool
	UserID func(*http.Request) int64
	Client *http.Client // tests

	mu    sync.Mutex
	asked map[int64][]time.Time // user → recent questions, for the hourly limit
}

/* ── configuration ─────────────────────────────────────── */

const anthropicURL = "https://api.anthropic.com"

type Config struct {
	Provider string `json:"provider"` // anthropic | openai (any OpenAI-compatible address)
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	Key      string `json:"-"`
	HasKey   bool   `json:"has_key"`
	FromEnv  bool   `json:"from_env"`
}

func (c Config) Ready() bool {
	if c.Provider == "anthropic" {
		return c.Model != "" && c.Key != ""
	}
	return c.BaseURL != "" && c.Model != ""
}

// Config reads the settings: the environment wins (a server set up by file stays that way).
func (s *Service) Config(ctx context.Context) Config {
	if p, u := os.Getenv("AI_PROVIDER"), os.Getenv("AI_BASE_URL"); p == "anthropic" || u != "" {
		k := os.Getenv("AI_API_KEY")
		c := Config{Provider: "openai", BaseURL: strings.TrimRight(u, "/"), Model: os.Getenv("AI_MODEL"), Key: k, HasKey: k != "", FromEnv: true}
		if p == "anthropic" {
			c.Provider = "anthropic"
			if c.Model == "" {
				c.Model = ClaudeModel
			}
		}
		return c
	}
	var c Config
	var pv, u, m []byte
	s.Meta.QueryRowContext(ctx, `SELECT value FROM instance_settings WHERE key = 'ai_provider'`).Scan(&pv)
	s.Meta.QueryRowContext(ctx, `SELECT value FROM instance_settings WHERE key = 'ai_base_url'`).Scan(&u)
	s.Meta.QueryRowContext(ctx, `SELECT value FROM instance_settings WHERE key = 'ai_model'`).Scan(&m)
	c.Provider, c.BaseURL, c.Model = string(pv), string(u), string(m)
	if c.Provider == "" {
		c.Provider = "openai"
	}
	var sealed []byte
	if s.Meta.QueryRowContext(ctx, `SELECT value FROM instance_settings WHERE key = 'ai_api_key'`).Scan(&sealed) == nil && s.Sealer != nil {
		if k, err := s.Sealer.Open(sealed); err == nil {
			c.Key, c.HasKey = k, k != ""
		}
	}
	return c
}

func (s *Service) save(ctx context.Context, provider, base, model string, key *string) error {
	set := func(k string, v []byte) error {
		_, err := s.Meta.ExecContext(ctx, `INSERT INTO instance_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v)
		return err
	}
	if provider == "" {
		s.Meta.ExecContext(ctx, `DELETE FROM instance_settings WHERE key IN ('ai_provider','ai_base_url','ai_model','ai_api_key')`)
		return nil
	}
	if err := set("ai_provider", []byte(provider)); err != nil {
		return err
	}
	if err := set("ai_base_url", []byte(base)); err != nil {
		return err
	}
	if err := set("ai_model", []byte(model)); err != nil {
		return err
	}
	if key != nil {
		if *key == "" {
			s.Meta.ExecContext(ctx, `DELETE FROM instance_settings WHERE key = 'ai_api_key'`)
		} else if err := set("ai_api_key", s.Sealer.Seal(*key)); err != nil {
			return err
		}
	}
	return nil
}

/* ── the model ─────────────────────────────────────────── */

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

var errNotReady = errors.New("AI is not set up on this server")

// chat sends one conversation and returns the reply text.
func (s *Service) chat(ctx context.Context, c Config, msgs []message, jsonOut bool) (string, error) {
	if !c.Ready() {
		return "", errNotReady
	}
	if c.Provider == "anthropic" {
		return s.claude(ctx, c, msgs)
	}
	body := map[string]any{"model": c.Model, "messages": msgs, "temperature": 0, "max_tokens": 1200}
	if jsonOut {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/chat/completions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	client := s.Client
	if client == nil {
		// the model's address is typed by a person: through the address guard, no redirects
		client = safehttp.Client(safehttp.Options{Timeout: 65 * time.Second, MaxRedirects: -1})
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("the model could not be reached: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(raw, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
			if len(msg) > 200 {
				msg = msg[:200]
			}
		}
		return "", fmt.Errorf("the model answered %d: %s", resp.StatusCode, msg)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("the model's reply could not be read")
	}
	return out.Choices[0].Message.Content, nil
}

// jsonIn finds the JSON object in a reply that may wrap it in prose or a code fence.
func jsonIn(s string) []byte {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return nil
	}
	return []byte(s[i : j+1])
}

/* ── what the model is told ────────────────────────────── */

type eventInfo struct {
	Name  string `json:"name"`
	Total int64  `json:"total"`
	Means string `json:"means,omitempty"`
}

type schema struct {
	Events   []eventInfo
	Goals    []string
	Timezone string
	Today    string
	known    map[string]bool
}

func (s *Service) schema(ctx context.Context, pid int64) (schema, error) {
	sc := schema{Timezone: "UTC", known: map[string]bool{}}
	s.Meta.QueryRowContext(ctx, `SELECT timezone FROM projects WHERE id = ?`, pid).Scan(&sc.Timezone)
	loc, err := time.LoadLocation(sc.Timezone)
	if err != nil {
		loc = time.UTC
	}
	sc.Today = time.Now().In(loc).Format("2006-01-02 (Monday)")
	rows, err := s.Events.QueryContext(ctx, `SELECT event, count(*) FROM events WHERE project_id = ? AND environment = 'production' GROUP BY 1 ORDER BY 2 DESC LIMIT 150`, uint64(pid))
	if err != nil {
		return sc, err
	}
	for rows.Next() {
		var e eventInfo
		rows.Scan(&e.Name, &e.Total)
		sc.Events = append(sc.Events, e)
		sc.known[e.Name] = true
	}
	rows.Close()
	means := map[string]string{}
	if dr, err := s.Meta.QueryContext(ctx, `SELECT event, description FROM event_definitions WHERE project_id = ? AND description != ''`, pid); err == nil {
		for dr.Next() {
			var e, d string
			dr.Scan(&e, &d)
			means[e] = d
		}
		dr.Close()
	}
	for i := range sc.Events {
		sc.Events[i].Means = means[sc.Events[i].Name]
	}
	if gr, err := s.Meta.QueryContext(ctx, `SELECT name, kind, match FROM web_goals WHERE project_id = ?`, pid); err == nil {
		for gr.Next() {
			var n, k, m string
			gr.Scan(&n, &k, &m)
			sc.Goals = append(sc.Goals, fmt.Sprintf("%s (%s %s)", n, k, m))
		}
		gr.Close()
	}
	return sc, nil
}

var builtIns = map[string]string{"$pageview": "a page view", "$pageleave": "leaving a page", "$identify": "someone signs in (identified)", "$groupidentify": "company details updated", "$link_click": "a short link was clicked", "$autocapture": "an automatic click"}

func (sc schema) prompt() string {
	var b strings.Builder
	b.WriteString(`You turn a question about a website's or app's analytics into ONE chart setup, as JSON. Reply with JSON only.

Reply shape:
{"kind": "trends" | "funnels" | "retention" | "none", "title": "<short chart title>", "def": {...}, "reply": "<only when kind is none: one sentence on why, and what can be asked instead>"}

kind "trends" (counts over time; also "top X" questions, using a breakdown):
  def = {"series": [{"event": "<event>", "math": "total" | "unique_users" | "unique_sessions"}], "preset": <preset>, "interval": "hour" | "day" | "week" | "month", "breakdown": "none" | <dimension>}
  1 to 5 series. "people"/"visitors"/"users" means unique_users; "visits"/"sessions" unique_sessions; "how many times" total.
kind "funnels" (people moving through steps, conversion between them):
  def = {"steps": [{"events": ["<event>"]}, ...], "preset": <preset>, "win": "1h" | "1d" | "7d" | "14d" | "30d", "order": "sequential", "unit": "person", "breakdown": "none" | <dimension>, "view": "steps", "exclusions": [], "conversions": "first"}
  2 to 6 steps.
kind "retention" (do people come back after a first action):
  def = {"start": "<event>", "back": "<event>" | "__any__", "entry": "first", "period": "day" | "week" | "month", "count": "8", "mode": "bounded", "breakdown": "none" | <dimension>, "preset": <preset>, "view": "grid", "unit": "person"}
kind "none": the question is not about this data, or cannot be charted with these events.

<preset>: "today", "yesterday", "7d", "30d", "90d", "mtd" (month to date), "12mo", or "custom:YYYY-MM-DD:YYYY-MM-DD" (both days included, in the project's time zone). Default "30d". For a comparison ("why did X drop on Tuesday"), pick a range that shows the change with some days around it, and use interval "day".
<dimension>: pathname (page), channel, referrer_domain, utm_source, utm_medium, utm_campaign, country_code, region_code, city, device_type, browser, os, host.

Rules: use ONLY event names from the list below, spelled exactly. Prefer "$pageview" for visits and pages. Keep the title under 60 characters, in plain words, no event codes.
`)
	fmt.Fprintf(&b, "\nToday is %s, time zone %s.\n\nEvents (name, total received, what it means):\n", sc.Today, sc.Timezone)
	for _, e := range sc.Events {
		means := e.Means
		if means == "" {
			means = builtIns[e.Name]
		}
		if means != "" {
			fmt.Fprintf(&b, "- %s (%d): %s\n", e.Name, e.Total, means)
		} else {
			fmt.Fprintf(&b, "- %s (%d)\n", e.Name, e.Total)
		}
	}
	if len(sc.Goals) > 0 {
		b.WriteString("\nGoals the team set on pages and events: " + strings.Join(sc.Goals, "; ") + "\n")
	}
	return b.String()
}

/* ── checking what the model wrote ─────────────────────── */

var (
	dims      = set("none", "pathname", "channel", "referrer_domain", "utm_source", "utm_medium", "utm_campaign", "country_code", "region_code", "city", "device_type", "browser", "os", "host")
	presets   = set("today", "yesterday", "7d", "30d", "90d", "mtd", "12mo")
	customRe  = regexp.MustCompile(`^custom:(\d{4}-\d{2}-\d{2}):(\d{4}-\d{2}-\d{2})$`)
	maths     = set("total", "unique_users", "unique_sessions")
	intervals = set("hour", "day", "week", "month")
	windows   = map[string]int{"1h": 3600, "1d": 86400, "7d": 7 * 86400, "14d": 14 * 86400, "30d": 30 * 86400, "90d": 90 * 86400}
	periods   = set("day", "week", "month")
)

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

type Answer struct {
	Kind   string         `json:"kind"`
	Title  string         `json:"title"`
	Def    map[string]any `json:"def,omitempty"`
	Reply  string         `json:"reply,omitempty"`
	Spec   map[string]any `json:"spec,omitempty"`
	Answer string         `json:"answer"`
	Model  string         `json:"model"`
}

func str(v any) string { s, _ := v.(string); return s }

func (sc schema) event(v any) (string, error) {
	e := str(v)
	if e == "__any__" {
		return e, nil
	}
	if !sc.known[e] {
		return "", fmt.Errorf("the event %q is not one this project has received", e)
	}
	return e, nil
}

func preset(v any) (string, error) {
	p := str(v)
	if p == "" {
		return "30d", nil
	}
	if presets[p] {
		return p, nil
	}
	if m := customRe.FindStringSubmatch(p); m != nil && m[1] <= m[2] {
		return p, nil
	}
	return "", fmt.Errorf("the range %q is not one of the presets", p)
}

func pick(v any, ok map[string]bool, def string) string {
	if s := str(v); ok[s] {
		return s
	}
	return def
}

// check turns the model's setup into a clean one, or says what is wrong with it.
func (sc schema) check(a *Answer) error {
	d := a.Def
	if d == nil {
		return errors.New("def is missing")
	}
	p, err := preset(d["preset"])
	if err != nil {
		return err
	}
	bd := pick(d["breakdown"], dims, "none")
	switch a.Kind {
	case "trends":
		list, _ := d["series"].([]any)
		if len(list) == 0 || len(list) > 5 {
			return errors.New("trends need 1 to 5 series")
		}
		var series []map[string]any
		for _, x := range list {
			m, _ := x.(map[string]any)
			e, err := sc.event(m["event"])
			if err != nil || e == "__any__" {
				if err == nil {
					err = errors.New("a series needs one event")
				}
				return err
			}
			series = append(series, map[string]any{"event": e, "math": pick(m["math"], maths, "unique_users")})
		}
		iv := pick(d["interval"], intervals, "day")
		if iv == "hour" && !(p == "today" || p == "yesterday" || p == "7d" || strings.HasPrefix(p, "custom:")) {
			iv = "day"
		}
		a.Def = map[string]any{"series": series, "preset": p, "interval": iv, "breakdown": bd}
	case "funnels":
		list, _ := d["steps"].([]any)
		if len(list) < 2 || len(list) > 6 {
			return errors.New("a funnel needs 2 to 6 steps")
		}
		var steps []map[string]any
		for _, x := range list {
			m, _ := x.(map[string]any)
			evs, _ := m["events"].([]any)
			if len(evs) == 0 || len(evs) > 3 {
				return errors.New("each funnel step needs 1 to 3 events")
			}
			var names []string
			for _, e := range evs {
				n, err := sc.event(e)
				if err != nil || n == "__any__" {
					if err == nil {
						err = errors.New("a step needs a real event")
					}
					return err
				}
				names = append(names, n)
			}
			steps = append(steps, map[string]any{"events": names})
		}
		win := str(d["win"])
		if _, ok := windows[win]; !ok {
			win = "14d"
		}
		a.Def = map[string]any{"steps": steps, "preset": p, "win": win, "order": "sequential", "unit": "person", "breakdown": bd, "view": "steps", "exclusions": []any{}, "conversions": "first"}
	case "retention":
		start, err := sc.event(d["start"])
		if err != nil || start == "__any__" {
			if err == nil {
				err = errors.New("retention needs a start event")
			}
			return err
		}
		back := "__any__"
		if str(d["back"]) != "" {
			if back, err = sc.event(d["back"]); err != nil {
				return err
			}
		}
		count := str(d["count"])
		if n, err := strconv.Atoi(count); err != nil || n < 2 || n > 12 {
			count = "8"
		}
		if p == "today" || p == "yesterday" || p == "7d" {
			p = "90d"
		}
		a.Def = map[string]any{"start": start, "back": back, "entry": "first", "period": pick(d["period"], periods, "week"), "count": count, "mode": "bounded", "breakdown": bd, "preset": p, "view": "grid", "unit": "person"}
	default:
		return fmt.Errorf("kind %q is not one of trends, funnels, retention or none", a.Kind)
	}
	if strings.TrimSpace(a.Title) == "" {
		a.Title = "Your answer"
	}
	if len([]rune(a.Title)) > 80 {
		a.Title = string([]rune(a.Title)[:80])
	}
	return nil
}

/* ── the setup as a query (the same as packages/query's *Spec functions) ── */

func dayStart(t time.Time, loc *time.Location, add int) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day()+add, 0, 0, 0, 0, loc)
}

func rangeFor(p, tz string, now time.Time) map[string]any {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc, tz = time.UTC, "UTC"
	}
	iso := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
	r := func(from, to time.Time) map[string]any {
		return map[string]any{"from": iso(from), "to": iso(to), "timezone": tz}
	}
	if m := customRe.FindStringSubmatch(p); m != nil {
		f, _ := time.ParseInLocation("2006-01-02", m[1], loc)
		t, _ := time.ParseInLocation("2006-01-02", m[2], loc)
		return r(f, t.AddDate(0, 0, 1))
	}
	switch p {
	case "today":
		return r(dayStart(now, loc, 0), dayStart(now, loc, 1))
	case "yesterday":
		return r(dayStart(now, loc, -1), dayStart(now, loc, 0))
	case "7d":
		return r(dayStart(now, loc, -6), dayStart(now, loc, 1))
	case "90d":
		return r(dayStart(now, loc, -89), dayStart(now, loc, 1))
	case "mtd":
		return r(dayStart(now, loc, 1-now.In(loc).Day()), dayStart(now, loc, 1))
	case "12mo":
		return r(dayStart(now, loc, -364), dayStart(now, loc, 1))
	default:
		return r(dayStart(now, loc, -29), dayStart(now, loc, 1))
	}
}

func specFor(a Answer, tz string, now time.Time) map[string]any {
	d := a.Def
	rng := rangeFor(str(d["preset"]), tz, now)
	bd := any(nil)
	if b := str(d["breakdown"]); b != "none" && b != "" {
		bd = b
	}
	switch a.Kind {
	case "trends":
		return map[string]any{"kind": "trends", "range": rng, "interval": d["interval"], "series": d["series"], "breakdown": bd}
	case "funnels":
		return map[string]any{"kind": "funnel", "range": rng, "steps": d["steps"], "window": windows[str(d["win"])], "order": "sequential", "unit": "person",
			"breakdown": bd, "exclusions": []any{}, "conversions": "first"}
	default:
		back := []any{}
		if b := str(d["back"]); b != "__any__" {
			back = []any{b}
		}
		n, _ := strconv.Atoi(str(d["count"]))
		return map[string]any{"kind": "retention", "range": rng, "start": map[string]any{"events": []any{d["start"]}}, "back": map[string]any{"events": back},
			"period": d["period"], "periods": n, "entry": "first", "mode": "bounded", "breakdown": bd, "unit": "person"}
	}
}

/* ── the totals the model may read ─────────────────────── */

// digest shrinks a result to what a sentence needs: per series (and breakdown key) the total, the
// peak and the first and last buckets; funnels and retention are small already.
func digest(kind string, res any) string {
	b, _ := json.Marshal(res)
	var sets [][]map[string]any
	json.Unmarshal(b, &sets)
	if kind != "trends" {
		s := string(b)
		if len(s) > 6000 {
			s = s[:6000]
		}
		return s
	}
	type agg struct {
		Total       float64 `json:"total"`
		Peak        float64 `json:"peak"`
		PeakAt      string  `json:"peak_at"`
		First, Last float64
		FirstAt     string `json:"first_at"`
		LastAt      string `json:"last_at"`
		Buckets     int    `json:"buckets"`
	}
	out := []map[string]any{}
	for i, rows := range sets {
		by := map[string]*agg{}
		var keys []string
		for _, r := range rows {
			k := fmt.Sprint(r["key"])
			if r["key"] == nil {
				k = "all"
			}
			a := by[k]
			if a == nil {
				a = &agg{}
				by[k] = a
				keys = append(keys, k)
			}
			v, _ := strconv.ParseFloat(fmt.Sprint(r["value"]), 64)
			t := fmt.Sprint(r["t"])
			a.Total += v
			if a.Buckets == 0 {
				a.First, a.FirstAt = v, t
			}
			a.Last, a.LastAt = v, t
			if v > a.Peak {
				a.Peak, a.PeakAt = v, t
			}
			a.Buckets++
		}
		sort.SliceStable(keys, func(x, y int) bool { return by[keys[x]].Total > by[keys[y]].Total })
		if len(keys) > 8 {
			keys = keys[:8]
		}
		for _, k := range keys {
			out = append(out, map[string]any{"series": i + 1, "key": k, "summary": by[k]})
		}
	}
	j, _ := json.Marshal(out)
	return string(j)
}

// Words sends one instruction and one message to the server's own model (PLATFORM_AI or Admin ›
// AI); used for the check-up's plain wording. Errors when the server has no model.
func (s *Service) Words(ctx context.Context, system, user string) (string, error) {
	return s.chat(ctx, s.Config(ctx), []message{{Role: "system", Content: system}, {Role: "user", Content: user}}, true)
}
