package ask

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

/* Business context (Databuddy PRD DD-4): a short brief about the business in markdown, the
 * activation event (a new user got value) and the return event (they came back). People write or
 * edit it; the team's own model can draft it from the site's own pages and its events. Every Ask
 * answer reads it, and the retention preset starts from activation and return. */

// Context is a project's business context
type Context struct {
	Brief      string `json:"brief"`
	Activation string `json:"activation"`
	Return     string `json:"return"`
	Source     string `json:"source"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

func (s *Service) readContext(ctx context.Context, project int64) Context {
	var c Context
	s.Meta.QueryRowContext(ctx, `SELECT brief, activation, return_event, source, updated_at FROM business_context WHERE project_id = ?`, project).
		Scan(&c.Brief, &c.Activation, &c.Return, &c.Source, &c.UpdatedAt)
	return c
}

// promptPart is what the model reads about the business, before the events
func (c Context) promptPart() string {
	var b strings.Builder
	if strings.TrimSpace(c.Brief) != "" {
		b.WriteString("\nAbout this business (written by the team):\n" + strings.TrimSpace(c.Brief) + "\n")
	}
	if c.Activation != "" {
		fmt.Fprintf(&b, "\nActivation event: %s (a new user got real value). ", c.Activation)
	}
	if c.Return != "" {
		fmt.Fprintf(&b, "Return event: %s (the user came back).", c.Return)
	}
	if c.Activation != "" || c.Return != "" {
		b.WriteString("\nFor questions about activation, engagement or retention, start retention from the activation event and count the return event as coming back, unless the question names other events.\n")
	}
	return b.String()
}

func (s *Service) mountContext(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/context"
	mux.HandleFunc("GET "+p, guard("viewer", s.getContext))
	mux.HandleFunc("PUT "+p, guard("editor", s.putContext))
	mux.HandleFunc("POST "+p+"/draft", guard("editor", s.draftContext))
}

func pidOf(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func (s *Service) getContext(w http.ResponseWriter, r *http.Request) {
	c := s.readContext(r.Context(), pidOf(r))
	if c.Source == "" {
		c.Source = "you"
	}
	sc, _ := s.schema(r.Context(), pidOf(r))
	names := []string{}
	for _, e := range sc.Events {
		names = append(names, e.Name)
	}
	send(w, 200, map[string]any{"context": c, "events": names, "can_draft": s.Config(r.Context()).Ready()})
}

func (s *Service) putContext(w http.ResponseWriter, r *http.Request) {
	var in Context
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in) != nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	in.Brief = strings.TrimSpace(in.Brief)
	if utf8.RuneCountInString(in.Brief) > 4000 {
		send(w, 400, map[string]string{"code": "too_long", "field": "brief", "message": "Keep the brief under 4,000 characters: the AI reads it with every question."})
		return
	}
	sc, _ := s.schema(r.Context(), pidOf(r))
	for _, ev := range []struct{ v, field string }{{in.Activation, "activation"}, {in.Return, "return"}} {
		if ev.v != "" && !sc.known[ev.v] {
			send(w, 400, map[string]string{"code": "unknown_event", "field": ev.field, "message": "Pick an event this project has received."})
			return
		}
	}
	if in.Source != "ai" {
		in.Source = "you"
	}
	if _, err := s.Meta.ExecContext(r.Context(), `INSERT INTO business_context (project_id, brief, activation, return_event, source, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET brief = excluded.brief, activation = excluded.activation, return_event = excluded.return_event,
		  source = excluded.source, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		pidOf(r), in.Brief, in.Activation, in.Return, in.Source, s.UserID(r), time.Now().UTC().Format(time.RFC3339)); err != nil {
		send(w, 500, problem("internal", "The context could not be saved."))
		return
	}
	send(w, 200, map[string]any{"context": s.readContext(r.Context(), pidOf(r))})
}

var (
	tagRe   = regexp.MustCompile(`(?is)<(script|style|noscript|svg|template)[^>]*>.*?</(script|style|noscript|svg|template)>|<[^>]+>`)
	spaceRe = regexp.MustCompile(`\s+`)
	titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	descRe  = regexp.MustCompile(`(?is)<meta[^>]+name=["']description["'][^>]+content=["']([^"']*)["']`)
)

// pageText reads one public page as plain text (its title, description and the first words)
func pageText(ctx context.Context, c *http.Client, u string, max int) string {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "ClearlookContext/1.0 (+business brief)")
	req.Header.Set("Accept", "text/html")
	res, err := c.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "html") {
		return ""
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 400<<10))
	page := string(raw)
	var b strings.Builder
	if m := titleRe.FindStringSubmatch(page); m != nil {
		b.WriteString("Title: " + strings.TrimSpace(html.UnescapeString(m[1])) + "\n")
	}
	if m := descRe.FindStringSubmatch(page); m != nil {
		b.WriteString("Description: " + strings.TrimSpace(html.UnescapeString(m[1])) + "\n")
	}
	body := strings.TrimSpace(spaceRe.ReplaceAllString(html.UnescapeString(tagRe.ReplaceAllString(page, " ")), " "))
	if len(body) > max {
		body = body[:max]
	}
	b.WriteString(body)
	return b.String()
}

// draftContext asks the team's own model for a brief, from the site's own public pages and events.
// Nothing is saved: the person edits it and saves.
func (s *Service) draftContext(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := pidOf(r)
	c := s.Config(ctx)
	if !c.Ready() {
		send(w, 409, problem("ai_off", "AI is not set up on this server yet."))
		return
	}
	if !s.allow(s.UserID(r)) {
		send(w, 429, problem("rate_limited", "That is 40 questions this hour. Try again a little later."))
		return
	}
	sc, _ := s.schema(ctx, pid)
	// the site: its busiest host and pages, from this project's own visits
	var host string
	s.Events.QueryRowContext(ctx, `SELECT host FROM events WHERE project_id = ? AND environment = 'production' AND event = '$pageview' AND host <> '' AND host NOT LIKE 'localhost%' AND host NOT LIKE '127.%'
		GROUP BY host ORDER BY count(*) DESC LIMIT 1`, uint64(pid)).Scan(&host)
	pages := []string{"/"}
	if host != "" {
		if rows, err := s.Events.QueryContext(ctx, `SELECT pathname FROM events WHERE project_id = ? AND environment = 'production' AND event = '$pageview' AND host = ? AND pathname <> '/'
			AND NOT regexp_matches(pathname, '^/(app|account|settings|admin|dashboard|login|signin|sign-in|signup|sign-up|checkout|cart)(/|$)')
			GROUP BY pathname ORDER BY count(*) DESC LIMIT 4`, uint64(pid), host); err == nil {
			for rows.Next() {
				var p string
				rows.Scan(&p)
				pages = append(pages, p)
			}
			rows.Close()
		}
	}
	var site strings.Builder
	if host != "" {
		hc := safehttp.Client(safehttp.Options{Timeout: 8 * time.Second, WebPorts: true})
		if s.Client != nil {
			hc = s.Client
		}
		for _, p := range pages {
			if t := pageText(ctx, hc, "https://"+host+p, 2500); t != "" {
				fmt.Fprintf(&site, "\n--- %s%s ---\n%s\n", host, p, t)
			}
		}
	}
	var evs strings.Builder
	for i, e := range sc.Events {
		if i >= 60 {
			break
		}
		fmt.Fprintf(&evs, "- %s (%d)\n", e.Name, e.Total)
	}
	sys := `You write a short business brief for an analytics tool's AI, from a company's own public pages and the events its product sends. Reply with JSON only: {"brief": "<markdown>", "activation": "<event name or empty>", "return": "<event name or empty>"}.
The brief: under 180 words, markdown with these bold labels on their own lines: **What it is**, **Who it's for**, **How it makes money**, **What success looks like**. Use only what the pages and events show; where they don't say, write "Not clear from the site" rather than guess. No dashes, no hype.
activation: the ONE event from the list that best shows a new user got real value (not sign up or page view when something better exists). return: the ONE event that best shows a user came back and used the product (a core action). Use names exactly as listed, or empty when none fits.`
	user := fmt.Sprintf("Site: %s\n%s\nEvents (name, total):\n%s", orStr(host, "unknown"), orStr(site.String(), "\n(the site's pages could not be read)\n"), evs.String())
	reply, err := s.chat(ctx, c, []message{{Role: "system", Content: sys}, {Role: "user", Content: user}}, true)
	if err != nil {
		send(w, 502, problem("model_failed", err.Error()))
		return
	}
	var d Context
	if json.Unmarshal(jsonIn(reply), &d) != nil || strings.TrimSpace(d.Brief) == "" {
		send(w, 422, problem("not_understood", "The model's draft could not be read. Try again."))
		return
	}
	if !sc.known[d.Activation] {
		d.Activation = ""
	}
	if !sc.known[d.Return] {
		d.Return = ""
	}
	d.Source = "ai"
	send(w, 200, map[string]any{"draft": d, "read": pages, "host": host})
}

func orStr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
