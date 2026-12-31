// Package aiagents is the AI agents page (Databuddy PRD DD-1): which AI crawlers read the site
// (training, search, or fetching for a person's question), the people AI assistants send, what
// those visitors are worth, pages AI reads that people don't, and llms.txt / robots.txt drafts.
package aiagents

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/revenue"
)

// Bot is one known AI crawler
type Bot struct {
	Name, Operator, Kind string // Kind: training | search | answers
	ua                   string
}

// Bots, matched case-insensitively in the user agent; the more specific first
var Bots = []Bot{
	{"ChatGPT-User", "OpenAI", "answers", "chatgpt-user"},
	{"OAI-SearchBot", "OpenAI", "search", "oai-searchbot"},
	{"GPTBot", "OpenAI", "training", "gptbot"},
	{"Claude-User", "Anthropic", "answers", "claude-user"},
	{"Claude-SearchBot", "Anthropic", "search", "claude-searchbot"},
	{"ClaudeBot", "Anthropic", "training", "claudebot"},
	{"anthropic-ai", "Anthropic", "training", "anthropic-ai"},
	{"Perplexity-User", "Perplexity", "answers", "perplexity-user"},
	{"PerplexityBot", "Perplexity", "search", "perplexitybot"},
	{"GoogleOther", "Google", "training", "googleother"},
	{"Google-CloudVertexBot", "Google", "training", "google-cloudvertexbot"},
	{"Applebot", "Apple", "search", "applebot"},
	{"Meta-ExternalFetcher", "Meta", "answers", "meta-externalfetcher"},
	{"Meta-ExternalAgent", "Meta", "training", "meta-externalagent"},
	{"Amazonbot", "Amazon", "search", "amazonbot"},
	{"Bytespider", "ByteDance", "training", "bytespider"},
	{"CCBot", "Common Crawl", "training", "ccbot"},
	{"cohere-ai", "Cohere", "training", "cohere-ai"},
	{"DuckAssistBot", "DuckDuckGo", "answers", "duckassistbot"},
	{"MistralAI-User", "Mistral", "answers", "mistralai-user"},
	{"YouBot", "You.com", "search", "youbot"},
	{"Diffbot", "Diffbot", "training", "diffbot"},
}

// Match names the AI crawler in a user agent, if any
func Match(ua string) *Bot {
	l := strings.ToLower(ua)
	for i := range Bots {
		if strings.Contains(l, Bots[i].ua) {
			return &Bots[i]
		}
	}
	return nil
}

type API struct {
	DB *sql.DB
	// Project turns a public write key into its project (0 when unknown)
	Project func(r *http.Request, key string) (int64, error)
	// Run asks the event store a question (the app's own query compiler)
	Run func(ctx context.Context, projectID int64, spec json.RawMessage) (any, error)
	Now func() time.Time
	// Verify says whether an address is one the crawler's operator publishes; nil never verifies.
	// The address is only compared, never kept.
	Verify func(bot, ip string) bool
}

func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Mount: POST /v1/crawl (a site's server reports crawler requests) and the page's numbers
func (a *API) Mount(mux *http.ServeMux, guard func(string, http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /v1/crawl", a.crawl)
	mux.HandleFunc("OPTIONS /v1/crawl", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /api/projects/{id}/ai", guard("viewer", a.overview))
}

// Hit is one request a site's server or host saw. IP is optional: with it, a visit from the
// operator's published addresses counts as verified (Diagnosis PRD R2.6).
type Hit struct {
	UA   string `json:"ua"`
	Path string `json:"path"`
	URL  string `json:"url"`
	IP   string `json:"ip"`
}

// Record keeps the AI crawlers among the hits, as daily counts; it returns how many it kept
func (a *API) Record(ctx context.Context, project int64, hits []Hit) int {
	now := a.now().UTC()
	kept := 0
	for _, h := range hits {
		b := Match(h.UA)
		if b == nil || strings.Contains(h.UA, "Clearlook-Check") { // our own access test is no visit
			continue
		}
		p := h.Path
		if p == "" && h.URL != "" {
			if u, err := url.Parse(h.URL); err == nil {
				p = u.Path
			}
		}
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		if p == "" || p[0] != '/' || len(p) > 300 {
			continue
		}
		verified := 0
		if h.IP != "" && a.Verify != nil && a.Verify(b.Name, h.IP) {
			verified = 1
		}
		a.DB.ExecContext(ctx, `INSERT INTO ai_reads (project_id, day, bot, path, reads, last_at, verified) VALUES (?, ?, ?, ?, 1, ?, ?)
			ON CONFLICT (project_id, day, bot, path) DO UPDATE SET reads = reads + 1, last_at = excluded.last_at, verified = verified + excluded.verified`,
			project, now.Format("2006-01-02"), b.Name, p, now.Format(time.RFC3339), verified)
		kept++
	}
	return kept
}

// crawl takes one request or a batch: {key, ua, path, ip} or {key, hits: [{ua, path, ip}]}. Only AI
// crawlers are kept (anything else is dropped quietly); paths lose their query strings.
func (a *API) crawl(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key  string `json:"key"`
		Hits []Hit  `json:"hits"`
		Hit
	}
	if json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&in) != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "Send {key, ua, path} or {key, hits: [{ua, path}]}."})
		return
	}
	key := in.Key
	if key == "" {
		key = r.URL.Query().Get("key")
	}
	project, err := a.Project(r, key)
	if err != nil {
		send(w, 503, map[string]string{"code": "unavailable", "message": "Try again shortly."})
		return
	}
	if project == 0 {
		send(w, 401, map[string]string{"code": "invalid_key", "message": "This write key is not valid."})
		return
	}
	hits := in.Hits
	if in.UA != "" {
		hits = append(hits, in.Hit)
	}
	if len(hits) > 500 {
		hits = hits[:500]
	}
	kept := a.Record(r.Context(), project, hits)
	send(w, 200, map[string]any{"ok": true, "kept": kept})
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		var f float64
		fmt.Sscan(x, &f)
		return f
	}
	return 0
}

func (a *API) ask(ctx context.Context, project int64, spec map[string]any) []map[string]any {
	if a.Run == nil {
		return nil
	}
	b, _ := json.Marshal(spec)
	v, err := a.Run(ctx, project, b)
	if err != nil {
		return nil
	}
	raw, _ := json.Marshal(v)
	var out [][]map[string]any
	json.Unmarshal(raw, &out)
	if len(out) == 0 {
		return nil
	}
	return out[0]
}

// assistant names an AI assistant's referrer
var assistants = []struct{ name, host string }{
	{"ChatGPT", "chatgpt.com"}, {"ChatGPT", "chat.openai.com"}, {"Claude", "claude.ai"}, {"Perplexity", "perplexity.ai"},
	{"Gemini", "gemini.google.com"}, {"Copilot", "copilot.microsoft.com"}, {"Copilot", "copilot.com"}, {"Meta AI", "meta.ai"},
	{"DeepSeek", "deepseek.com"}, {"Grok", "grok.com"}, {"Mistral", "chat.mistral.ai"}, {"Kimi", "kimi.com"}, {"Poe", "poe.com"}, {"You.com", "you.com"},
}

// AssistantOf names the AI assistant a referrer host or utm_source belongs to, or ""
// (link taps use it too: Deep Links DL-45)
func AssistantOf(host string) string { return assistantOf(host) }

func assistantOf(host string) string {
	h := strings.TrimPrefix(strings.ToLower(host), "www.")
	for _, x := range assistants {
		if h == x.host || strings.HasSuffix(h, "."+x.host) {
			return x.name
		}
	}
	return ""
}

type row struct {
	Name     string  `json:"name"`
	Visitors int     `json:"visitors"`
	Revenue  float64 `json:"revenue,omitempty"`
}

func (a *API) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var project int64
	fmt.Sscan(r.PathValue("id"), &project)
	now := a.now().UTC()
	from, to := now.AddDate(0, 0, -30), now
	if d, err := time.Parse("2006-01-02", r.URL.Query().Get("from")); err == nil {
		from = d
	}
	if d, err := time.Parse("2006-01-02", r.URL.Query().Get("to")); err == nil {
		to = d.Add(24*time.Hour - time.Nanosecond)
	}
	rng := map[string]any{"from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339), "timezone": "UTC"}
	aiFilter := []map[string]any{{"dimension": "channel", "op": "is", "value": "AI Assistants"}}

	// people AI assistants sent, by assistant
	by := map[string]int{}
	untagged := 0
	for _, x := range a.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": rng, "dimension": "referrer_domain", "filters": aiFilter, "limit": 50}) {
		key := fmt.Sprint(x["key"])
		if key == "" || key == "(direct)" {
			untagged += int(num(x["visitors"]))
			continue
		}
		name := assistantOf(key)
		if name == "" {
			name = key
		}
		by[name] += int(num(x["visitors"]))
	}
	// AI links tagged utm_source=chatgpt.com arrive with no referrer: named by their tag
	if untagged > 0 {
		noRef := append(append([]map[string]any{}, aiFilter...), map[string]any{"dimension": "referrer_domain", "op": "is", "value": ""})
		named := 0
		for _, x := range a.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": rng, "dimension": "utm_source", "filters": noRef, "limit": 50}) {
			name := assistantOf(fmt.Sprint(x["key"]))
			if name == "" {
				continue
			}
			n := int(num(x["visitors"]))
			by[name] += n
			named += n
		}
		if rest := untagged - named; rest > 0 {
			by["Other AI"] += rest
		}
	}
	people := []row{}
	total := 0
	for k, v := range by {
		people = append(people, row{Name: k, Visitors: v})
		total += v
	}
	// what those visitors brought (revenue by named source, first touch)
	if rep, err := revenue.BuildReport(ctx, &revenue.API{DB: a.DB}, project, revenue.ReportQuery{From: from, To: to, Net: true}); err == nil {
		for _, s := range rep.Sources {
			for i := range people {
				if people[i].Name == s.Source {
					people[i].Revenue = s.Revenue
				}
			}
		}
	}
	sort.Slice(people, func(i, j int) bool { return people[i].Visitors > people[j].Visitors })
	landing := []row{}
	for _, x := range a.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": rng, "dimension": "entry_page", "filters": aiFilter, "limit": 10}) {
		landing = append(landing, row{Name: fmt.Sprint(x["key"]), Visitors: int(num(x["visitors"]))})
	}

	// what AI crawlers read
	type botRow struct {
		Name     string `json:"name"`
		Operator string `json:"operator"`
		Kind     string `json:"kind"`
		Reads    int    `json:"reads"`
		Pages    int    `json:"pages"`
		Last     string `json:"last"`
	}
	bots := []botRow{}
	rows, err := a.DB.QueryContext(ctx, `SELECT bot, sum(reads), count(DISTINCT path), max(last_at) FROM ai_reads WHERE project_id = ? AND day >= ? AND day <= ? GROUP BY bot ORDER BY 2 DESC`,
		project, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err == nil {
		for rows.Next() {
			var b botRow
			rows.Scan(&b.Name, &b.Reads, &b.Pages, &b.Last)
			for _, k := range Bots {
				if k.Name == b.Name {
					b.Operator, b.Kind = k.Operator, k.Kind
				}
			}
			bots = append(bots, b)
		}
		rows.Close()
	}
	// pages AI reads most, and whether people visit them
	humans := map[string]int{}
	for _, x := range a.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": rng, "dimension": "pathname", "limit": 200}) {
		humans[fmt.Sprint(x["key"])] = int(num(x["visitors"]))
	}
	type pageRow struct {
		Path   string `json:"path"`
		Reads  int    `json:"reads"`
		Bots   int    `json:"bots"`
		People int    `json:"people"`
	}
	pages := []pageRow{}
	pr, err := a.DB.QueryContext(ctx, `SELECT path, sum(reads), count(DISTINCT bot) FROM ai_reads WHERE project_id = ? AND day >= ? AND day <= ? GROUP BY path ORDER BY 2 DESC LIMIT 30`,
		project, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err == nil {
		for pr.Next() {
			var p pageRow
			pr.Scan(&p.Path, &p.Reads, &p.Bots)
			p.People = humans[p.Path]
			pages = append(pages, p)
		}
		pr.Close()
	}
	// the site's top pages, for an llms.txt draft
	top := []string{}
	for _, x := range a.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": rng, "dimension": "pathname", "limit": 12}) {
		top = append(top, fmt.Sprint(x["key"]))
	}
	send(w, 200, map[string]any{"visitors": total, "assistants": people, "landing": landing, "bots": bots, "pages": pages, "top_pages": top, "known_bots": Bots})
}
