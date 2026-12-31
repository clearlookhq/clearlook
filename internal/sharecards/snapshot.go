package sharecards

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/webgoals"
)

/* ─────────────────────────────────────────────────────────
 * THE NUMBERS ON A CARD, frozen when it is made
 *   Every number is an answer from the same function that answers the dashboard (Service.Ask is
 *   the app's own /query, Service.Revenue the Web page's revenue), so a card can't say something
 *   the page doesn't. Then the honesty rules:
 *     change    only when the period before had 30 or more; never against nothing
 *     missing   counting that began part way through starts the period that day, and says so
 *     hidden    a number that can't be right is left out, with the reason for the editor
 * ───────────────────────────────────────────────────────── */

// Version is the layout's: a kept card always draws as it did
const Version = "2"

const (
	unitCount = "count"
	unitMoney = "money"
)

// enough: the fewest in the period before that a change may be worked out from
const enough = 30

type Stat struct {
	Label string  `json:"label"`
	V     float64 `json:"v"`
	Unit  string  `json:"unit"`
}

type Point struct {
	Label string  `json:"label"`
	V     float64 `json:"v"`
}

type Share struct {
	Name string  `json:"name"`
	Pct  float64 `json:"pct"`
}

// Note tells the owner why something is left out, or what to check first. Level warn asks them to look.
type Note struct {
	Code  string `json:"code"`
	Level string `json:"level,omitempty"`
	Text  string `json:"text"`
}

type Snapshot struct {
	Type       string    `json:"type"`
	Metric     string    `json:"metric"`
	Label      string    `json:"label"`
	Definition string    `json:"definition"`
	Unit       string    `json:"unit"`
	Currency   string    `json:"currency,omitempty"`
	Converted  bool      `json:"converted,omitempty"`
	Lang       string    `json:"lang"`
	Period     Period    `json:"period"`
	Value      float64   `json:"value"`
	Prev       *float64  `json:"prev,omitempty"`
	Change     *float64  `json:"change,omitempty"` // percent
	Points     []Point   `json:"points,omitempty"`
	PrevPoints []Point   `json:"prev_points,omitempty"`
	Supports   []Stat    `json:"supports,omitempty"`
	Shares     []Share   `json:"shares,omitempty"`
	Line       string    `json:"line,omitempty"`
	Reached    string    `json:"reached,omitempty"` // a milestone: the day, and how many it took
	Days       int       `json:"days,omitempty"`
	Site       string    `json:"site"`
	Sample     bool      `json:"sample,omitempty"`
	Gap        bool      `json:"gap,omitempty"`
	Estimated  bool      `json:"estimated,omitempty"` // visitors over days kept as daily totals: within about 1%
	MadeAt     time.Time `json:"made_at"`
	Notes      []Note    `json:"notes,omitempty"`
	Amount     float64   `json:"amount,omitempty"` // a first sale's money, shown only when a person asks
	Slides     []Slide   `json:"slides,omitempty"` // a set's pictures, in order

	offered []string            // every picture the set could have
	names   map[string][]string // and every name its lists could show
}

// Ask is what a card is made from
type Ask struct {
	Type     string `json:"type"`
	Metric   string `json:"metric"`
	Period   string `json:"period"`
	From     string `json:"from"`
	To       string `json:"to"`
	Currency string `json:"currency"`
	Lang     string `json:"lang"`
	// Set asks for a carousel: several pictures. Without is what the owner took out of it
	Set     bool     `json:"set"`
	Without []string `json:"without"`
}

// Refusal is a card that can't be made as asked, in words for the owner
type Refusal struct {
	Code, Message, Field string
	Status               int
}

func (r *Refusal) Error() string { return r.Message }

func refuse(code, msg string) error { return &Refusal{Code: code, Message: msg, Status: 422} }

var periodsFor = map[string][]string{
	"weekly":         {"7d", "last_week", "this_week"},
	"milestone":      {"all"},
	"single":         {"7d", "today", "28d", "30d", "this_month", "last_month", "this_year", "last_year", "custom"},
	"growth":         {"last_month", "this_month", "last_quarter", "this_quarter", "last_year", "this_year"},
	"revenue":        {"last_month", "this_month", "last_quarter", "this_quarter", "last_year", "this_year"},
	"customer_proof": {"7d", "last_week", "this_week", "last_month", "this_month"},
	"launch":         {"custom"},
	"first_sale":     {"all"},
	"uptime":         {"this_quarter", "last_quarter", "30d", "this_month", "last_month", "this_year", "last_year"},
	"app":            {"30d", "7d", "28d", "this_month", "last_month", "this_quarter", "last_quarter", "this_year"},
	"year":           {"this_year", "last_year"},
}

// Types in the order the editor lists them
var Types = []string{"weekly", "milestone", "single", "growth", "revenue", "customer_proof", "launch", "first_sale", "uptime", "app", "year"}

func has(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

type project struct {
	id     int64
	name   string
	site   string
	loc    *time.Location
	sample bool
	off    bool
	goals  []webgoals.Goal
}

func (s *Service) project(ctx context.Context, id int64) (project, error) {
	p := project{id: id, loc: time.UTC}
	var tz, url string
	if err := s.DB.QueryRowContext(ctx, `SELECT name, timezone, coalesce(json_extract(settings, '$.site_url'), ''), json_extract(settings, '$.demo') IS NOT NULL, coalesce(json_extract(settings, '$.share_cards_off'), 0) FROM projects WHERE id = ?`, id).
		Scan(&p.name, &tz, &url, &p.sample, &p.off); err != nil {
		return p, err
	}
	if l, err := time.LoadLocation(tz); err == nil {
		p.loc = l
	}
	p.site = strings.TrimPrefix(hostOf(url), "www.")
	if p.site == "" {
		p.site = safeName(p.name)
	}
	p.goals, _ = webgoals.List(s.DB, id)
	return p, nil
}

/* ── one metric over any days ── */

type reader struct {
	s      *Service
	p      project
	cur    string // the money's currency; "" = the one most sales came in
	w      *words
	mu     sync.Mutex
	approx bool
	mixed  bool
}

func (r *reader) ask(ctx context.Context, spec map[string]any) ([][]map[string]any, error) {
	raw, _ := json.Marshal(spec)
	status, body := r.s.Ask(ctx, r.p.id, raw)
	b, _ := json.Marshal(body)
	if status != 200 {
		var e struct{ Message string }
		json.Unmarshal(b, &e)
		return nil, &Refusal{Code: "not_available", Message: first(e.Message, "This number can’t be read right now. Try again in a minute."), Status: 422}
	}
	var out struct {
		Results [][]map[string]any `json:"results"`
	}
	err := json.Unmarshal(b, &out)
	return out.Results, err
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func num(v any) float64 { f, _ := v.(float64); return f }

func (r *reader) rng(from, to time.Time) map[string]any {
	const iso = "2006-01-02T15:04:05.000Z" // as the browser writes it
	return map[string]any{"from": from.UTC().Format(iso), "to": to.UTC().Format(iso), "timezone": r.p.loc.String()}
}

var aiOnly = []map[string]any{{"dimension": "channel", "op": "is", "value": "AI Assistants"}}

func (r *reader) goal(id string) (webgoals.Goal, bool) {
	for _, g := range r.p.goals {
		if g.ID == id {
			return g, true
		}
	}
	return webgoals.Goal{}, false
}

func unitOf(metric string) string {
	switch {
	case metric == "revenue":
		return unitMoney
	case metric == "crash_free", strings.HasPrefix(metric, "uptime"):
		return unitPct
	}
	return unitCount
}

// rawOnly: counted from the events themselves, which a shared server keeps 30 days; visitors,
// visits, pageviews and countries also have daily totals from before
func rawOnly(metric string) bool {
	switch metric {
	case "ai", "contacts", "whatsapp", "installs", "crash_free":
		return true
	}
	return strings.HasPrefix(metric, "goal:")
}

// value is the metric over [from, to), as the dashboard says it
func (r *reader) value(ctx context.Context, metric string, from, to time.Time) (float64, error) {
	if !to.After(from) {
		return 0, nil
	}
	rng := r.rng(from, to)
	switch metric {
	case "visitors", "visits", "pageviews", "ai":
		spec := map[string]any{"kind": "web_overview", "range": rng}
		col := metric
		if metric == "ai" {
			spec["filters"], col = aiOnly, "visitors"
		}
		res, err := r.ask(ctx, spec)
		if err != nil || len(res) == 0 || len(res[0]) == 0 {
			return 0, err
		}
		if a, _ := res[0][0]["approx"].(bool); a && metric == "visitors" {
			r.mu.Lock()
			r.approx = true
			r.mu.Unlock()
		}
		return num(res[0][0][col]), nil
	case "contacts", "whatsapp":
		res, err := r.ask(ctx, map[string]any{"kind": "web_contacts", "range": rng})
		if err != nil || len(res) < 2 || len(res[0]) == 0 {
			return 0, err
		}
		if metric == "contacts" {
			return num(res[0][0]["contacts"]), nil
		}
		for _, x := range res[1] {
			if x["key"] == "whatsapp" {
				return num(x["contacts"]), nil
			}
		}
		return 0, nil
	case "countries", "regions":
		dim := map[string]string{"countries": "country_code", "regions": "region_code"}[metric]
		res, err := r.ask(ctx, map[string]any{"kind": "web_breakdown", "range": rng, "dimension": dim, "limit": 200})
		if err != nil || len(res) == 0 {
			return 0, err
		}
		return float64(len(res[0])), nil
	case "installs":
		v, err := r.converted(ctx, []webgoals.Goal{{ID: "i", Name: "Installs", Kind: "event", Match: "$install"}}, rng)
		return v["i"].total, err
	case "crash_free":
		v, _, err := r.calm(ctx, from, to)
		return v, err
	case "revenue", "customers", "payments":
		rep, err := r.s.Revenue(ctx, r.p.id, "day", r.cur, from, to, r.p.loc)
		if err != nil {
			return 0, err
		}
		return map[string]float64{"revenue": rep.Revenue, "customers": float64(rep.Customers), "payments": float64(rep.Payments)}[metric], nil
	}
	if id, ok := strings.CutPrefix(metric, "goal:"); ok {
		g, ok := r.goal(id)
		if !ok {
			return 0, &Refusal{Code: "unknown_metric", Message: "That goal is gone. Pick another number.", Field: "metric", Status: 400}
		}
		v, err := r.converted(ctx, []webgoals.Goal{g}, rng)
		return v[id].uniques, err
	}
	return 0, &Refusal{Code: "unknown_metric", Message: "Pick a number to show.", Field: "metric", Status: 400}
}

type hit struct{ uniques, total float64 }

func (r *reader) converted(ctx context.Context, goals []webgoals.Goal, rng map[string]any) (map[string]hit, error) {
	out := map[string]hit{}
	res, err := r.ask(ctx, map[string]any{"kind": "web_goals", "range": rng, "goals": goals})
	if err != nil || len(res) == 0 {
		return out, err
	}
	for _, x := range res[0] {
		id, _ := x["id"].(string)
		out[id] = hit{num(x["uniques"]), num(x["total"])}
	}
	return out, nil
}

// series is the metric at each step of the chart. Days of visitors, visits and pageviews come in one
// question; the rest are asked step by step, three at a time
func (r *reader) series(ctx context.Context, metric string, p Period, from, to time.Time) ([]float64, []step, error) {
	st := p.steps(from, to, r.p.loc, r.s.now())
	out := make([]float64, len(st))
	if (metric == "visitors" || metric == "visits" || metric == "pageviews") && (p.every == "day" || p.every == "hour") {
		res, err := r.ask(ctx, map[string]any{"kind": "web_series", "range": r.rng(from, to), "metric": metric, "interval": p.every})
		if err != nil || len(res) == 0 {
			return nil, nil, err
		}
		at := map[string]float64{}
		for _, x := range res[0] {
			t, _ := x["t"].(string)
			at[strings.Replace(strings.TrimSuffix(t, "Z"), "T", " ", 1)[:min(13, len(t))]] = num(x["value"])
		}
		for i, s := range st {
			l := s.from.In(r.p.loc)
			if v, ok := at[l.Format("2006-01-02 15")]; ok {
				out[i] = v
			}
		}
		return out, st, nil
	}
	if metric == "revenue" {
		rep, err := r.s.Revenue(ctx, r.p.id, "day", r.cur, from, to, r.p.loc)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range rep.Rows {
			t, err := time.ParseInLocation("2006-01-02", d.Key, r.p.loc)
			if err != nil {
				continue
			}
			for i, s := range st {
				if !t.Before(midnight(s.from, r.p.loc, 0)) && t.Before(s.to) {
					out[i] += d.Revenue
					break
				}
			}
		}
		return out, st, nil
	}
	var wg sync.WaitGroup
	var fail error
	sem := make(chan struct{}, 3)
	for i, s := range st {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			v, err := r.value(ctx, metric, s.from, s.to)
			r.mu.Lock()
			defer r.mu.Unlock()
			if err != nil && fail == nil {
				fail = err
			}
			out[i] = v
		}()
	}
	wg.Wait()
	return out, st, fail
}

/* ── names and meanings ── */

func (r *reader) label(metric string) string {
	if id, ok := strings.CutPrefix(metric, "goal:"); ok {
		g, _ := r.goal(id)
		return first(safeName(g.Name), r.w.t("goal"))
	}
	return r.w.t(metric)
}

// definition is what the check page says the number counts
func (r *reader) definition(metric string) string {
	switch metric {
	case "visitors":
		return "Visitors: different people who opened the site, each counted once. Bots are left out."
	case "ai":
		return "Visitors from AI: different people who came from an AI assistant such as ChatGPT. Bots are left out."
	case "visits":
		return "Visits: times someone came to the site. A visit ends after 30 minutes without activity. Bots are left out."
	case "pageviews":
		return "Pageviews: pages opened on the site. Bots are left out."
	case "contacts":
		return "Contact taps: times someone tapped to call, email or message the owner. Bots are left out."
	case "whatsapp":
		return "WhatsApp taps: times someone tapped to open a WhatsApp chat with the owner. Bots are left out."
	case "countries", "regions", "states":
		return "Countries: how many countries visitors were in. Bots are left out."
	case "revenue":
		return "Revenue: confirmed payments, after refunds, counted on the day they were paid."
	case "customers":
		return "Paying customers: different customers with a confirmed payment."
	case "payments":
		return "Sales: confirmed payments."
	case "installs":
		return "App installs: first opens of the app on a phone."
	case "crash_free":
		return "Crash-free users: people who used the app on a day and didn’t have it crash, out of all who used it. It is rounded down."
	}
	return "Goals: different people who did this on the site, each counted once. Bots are left out."
}

/* ── the milestones Clearlook knows ── */

// milestones up to v for a metric, smallest first
func milestones(metric, cur string) []float64 {
	switch metric {
	case "countries":
		return []float64{10, 50, 100}
	case "revenue":
		base := 1_000.0
		switch strings.ToUpper(cur) {
		case "NGN", "UGX", "TZS", "RWF", "XOF", "XAF", "KRW", "VND":
			base = 1_000_000
		case "KES", "JPY", "INR", "PHP", "EGP":
			base = 100_000
		case "GHS", "ZAR", "MXN", "BRL", "TRY", "UAH", "CNY":
			base = 10_000
		}
		return []float64{base, base * 10, base * 100, base * 1000, base * 10000}
	case "payments", "customers", "ai":
		return []float64{1, 10, 100, 500, 1_000, 5_000, 10_000, 50_000, 100_000, 500_000, 1_000_000}
	}
	return []float64{100, 500, 1_000, 5_000, 10_000, 50_000, 100_000, 500_000, 1_000_000, 5_000_000, 10_000_000}
}

/* ── building ── */

// Build works out a card's numbers now
func (s *Service) Build(ctx context.Context, id int64, a Ask) (*Snapshot, error) {
	p, err := s.project(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.build(ctx, p, a)
}

func (s *Service) build(ctx context.Context, p project, a Ask) (*Snapshot, error) {
	if !has(Types, a.Type) {
		return nil, &Refusal{Code: "unknown_type", Message: "Pick a kind of card.", Field: "type", Status: 400}
	}
	if a.Type == "revenue" {
		a.Metric = "revenue"
	}
	switch {
	case a.Type == "first_sale":
		a.Metric = "payments"
	case a.Type == "year":
		a.Metric = "visitors"
	case a.Type == "uptime" && !strings.HasPrefix(a.Metric, "uptime"):
		a.Metric = "uptime"
	case a.Type == "app" && a.Metric != "crash_free":
		a.Metric = "installs"
	case a.Type != "uptime" && strings.HasPrefix(a.Metric, "uptime"), a.Type != "app" && a.Metric == "crash_free":
		return nil, &Refusal{Code: "unknown_metric", Message: "This card can’t show that number. Pick another one.", Field: "metric", Status: 400}
	}
	if a.Metric == "" {
		a.Metric = "visitors"
	}
	if a.Type == "launch" { // one day: the one named, or the first there is
		if a.From == "" {
			if b, ok := s.began(ctx, p.id, a.Metric); ok {
				a.From = b.In(p.loc).Format(time.DateOnly)
			}
		}
		a.To, a.Period = a.From, "custom"
	}
	if a.Set && !setOf[a.Type] && a.Type != "year" {
		return nil, &Refusal{Code: "no_set", Message: "This card is one picture. Pick another kind to make several.", Field: "set", Status: 400}
	}
	if a.Period == "" {
		a.Period = periodsFor[a.Type][0]
	}
	if !has(periodsFor[a.Type], a.Period) {
		return nil, &Refusal{Code: "unknown_period", Message: "This card can’t show those days. Pick others.", Field: "period", Status: 400}
	}
	now := s.now()
	w := &words{lang: langOf(a.Lang)}
	r := &reader{s: s, p: p, cur: strings.ToUpper(a.Currency), w: w}
	per, ok := periodOf(a.Period, a.From, a.To, p.loc, now, w)
	if !ok {
		return nil, &Refusal{Code: "invalid_range", Message: "Pick a first and a last day, up to two years.", Field: "period", Status: 400}
	}
	out := &Snapshot{Type: a.Type, Metric: a.Metric, Label: r.label(a.Metric), Definition: r.definition(a.Metric), Unit: unitOf(a.Metric), Lang: w.lang, Site: p.site, Sample: p.sample, MadeAt: now.UTC().Truncate(time.Second)}
	note := func(code, level, text string) { out.Notes = append(out.Notes, Note{code, level, text}) }

	switch a.Type {
	case "first_sale":
		return out, s.firstSale(ctx, r, out)
	case "uptime":
		out.Period = per
		return out, s.up(ctx, r, out)
	}

	// money: one currency, the one asked for or the one most sales came in
	if a.Metric == "revenue" || a.Metric == "customers" || a.Metric == "payments" {
		rep, err := s.Revenue(ctx, p.id, "day", r.cur, now.Add(-time.Minute), now, p.loc)
		if err != nil {
			return nil, err
		}
		if !rep.Any {
			return nil, refuse("no_sales", "There are no sales here yet. Connect Paystack or Stripe on the Revenue page first.")
		}
		r.cur = rep.Currency
		if a.Metric == "revenue" {
			out.Currency = rep.Currency
		}
	}

	began, ok := s.began(ctx, p.id, a.Metric)
	if !ok {
		return nil, refuse("no_data", "There are no visits here yet. A card needs something to show.")
	}
	if a.Period == "all" {
		per.From = midnight(began, p.loc, 0)
	}
	per.trim(began, p.loc, w)
	if per.Trimmed {
		note("trimmed", "", "Counting began on "+(&words{lang: "en"}).fullDate(per.From)+". The card starts there.")
	}
	if !began.Before(per.To) {
		return nil, refuse("no_data", "Nothing was counted in those days yet. Pick later ones.")
	}
	out.Period = per

	if a.Type == "milestone" {
		if err := s.milestone(ctx, r, out); err != nil {
			return nil, err
		}
		out.Estimated = r.approx
		return out, nil
	}

	v, err := r.value(ctx, a.Metric, per.From, per.To)
	if err != nil {
		return nil, err
	}
	out.Value = v
	if v <= 0 {
		return nil, refuse("zero", "That number is 0 for those days. Try another number or a longer time.")
	}

	// the change: only against a period before that was counted whole, and had enough in it
	switch {
	case per.PrevFrom.IsZero() || a.Type == "launch" || a.Metric == "crash_free":
	case midnight(began, p.loc, 0).After(per.PrevFrom):
		note("change_hidden", "", "No change shown: the days before weren’t all counted.")
	default:
		pv, err := r.value(ctx, a.Metric, per.PrevFrom, per.PrevTo)
		if err != nil {
			return nil, err
		}
		few := pv < enough
		if a.Metric == "revenue" {
			n, err := r.value(ctx, "payments", per.PrevFrom, per.PrevTo)
			if err != nil {
				return nil, err
			}
			few = few || n < 3 // a sale or two is not a month to compare with
		}
		if few {
			note("change_hidden", "", "No change shown: too little in the days before.")
			break
		}
		c := (v - pv) / pv * 100
		out.Prev, out.Change = &pv, &c
		if c <= -1 {
			note("down", "", "This number went down. Another one may tell it better.")
		}
	}
	if v < 10 && a.Type != "growth" && a.Type != "revenue" {
		note("small", "", "A small number. More days may look better.")
	}
	if a.Type == "growth" && out.Change == nil {
		return nil, refuse("no_change", "There isn’t enough before those days to show growth. Try a longer time or another number.")
	}

	switch a.Type {
	case "weekly":
		if err := r.points(ctx, out, false); err != nil {
			return nil, err
		}
		out.Supports = r.supports(ctx, a.Metric, per, 2)
		out.Line = r.best(ctx, a.Metric, per, v, now)
	case "single": // its days, when there are enough to see and few enough to draw
		if n := per.To.Sub(per.From).Hours() / 24; n > 2.5 && n < 31.5 {
			per.every = "day"
			out.Period.every = "day"
			if r.points(ctx, out, false) != nil { // the number stands without its chart
				out.Points = nil
			}
		}
	case "growth":
		if err := r.points(ctx, out, true); err != nil {
			return nil, err
		}
	case "revenue":
		if err := r.sources(ctx, out); err != nil {
			return nil, err
		}
	case "customer_proof":
		out.Supports = r.supports(ctx, a.Metric, per, 2)
	case "launch":
		if err := s.launch(ctx, r, out, a); err != nil {
			return nil, err
		}
	case "app":
		if err := s.appCard(ctx, r, out); err != nil {
			return nil, err
		}
	}
	if a.Type == "year" || a.Set {
		if err := r.tell(ctx, out, a.Without); err != nil {
			return nil, err
		}
	}

	if a.Metric == "revenue" {
		var n int
		s.DB.QueryRowContext(ctx, `SELECT count(DISTINCT currency) FROM payments WHERE project_id = ? AND environment = 'production' AND status NOT IN ('seen','failed') AND paid_at >= ? AND paid_at < ? AND currency <> ?`, p.id,
			per.From.UTC().Format(time.RFC3339Nano), per.To.UTC().Format(time.RFC3339Nano), r.cur).Scan(&n)
		out.Converted = n > 0
	}
	if unitOf(a.Metric) == unitCount {
		out.Gap = r.gap(ctx, per)
		var spike int
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM anomalies WHERE project_id = ? AND metric = 'visitors' AND direction = 'up' AND window_to > ? AND window_from < ?`, p.id,
			per.From.UTC().Format(time.RFC3339), per.To.UTC().Format(time.RFC3339)).Scan(&spike)
		if spike > 0 {
			note("spike", "warn", "Visitors jumped in an unusual way. Check they are real.")
		}
	}
	if out.Gap {
		note("gap", "", "Some days have no visits. The check page will say so.")
	}
	out.Estimated = r.approx
	return out, nil
}

// points is the card's chart, with the period before beside it when asked
func (r *reader) points(ctx context.Context, out *Snapshot, before bool) error {
	p := out.Period
	vs, st, err := r.series(ctx, out.Metric, p, p.From, p.To)
	if err != nil {
		return err
	}
	for i, v := range vs {
		l := ""
		if p.every == "day" {
			l = r.w.weekday(st[i].from.In(r.p.loc))
		}
		out.Points = append(out.Points, Point{l, v})
	}
	if before && !p.PrevFrom.IsZero() {
		pv, _, err := r.series(ctx, out.Metric, p, p.PrevFrom, p.PrevTo)
		if err != nil {
			return err
		}
		for _, v := range pv {
			out.PrevPoints = append(out.PrevPoints, Point{V: v})
		}
	}
	for _, l := range []*[]Point{&out.Points, &out.PrevPoints} {
		if len(*l) > 31 {
			*l = (*l)[:31]
		}
	}
	return nil
}

// supports: up to n other numbers worth a place beside the main one, most telling first. Money is
// never among them: an owner has to choose it
func (r *reader) supports(ctx context.Context, main string, p Period, n int) []Stat {
	var out []Stat
	add := func(metric string, v float64, label string) {
		if len(out) < n && v >= 1 && metric != main {
			out = append(out, Stat{label, v, unitCount})
		}
	}
	if len(r.p.goals) > 0 && !r.cut(ctx, "goal:", p) {
		if h, err := r.converted(ctx, r.p.goals, r.rng(p.From, p.To)); err == nil {
			goals := append([]webgoals.Goal{}, r.p.goals...)
			sort.SliceStable(goals, func(i, j int) bool { return h[goals[i].ID].uniques > h[goals[j].ID].uniques })
			for _, g := range goals {
				if name := safeName(g.Name); name != "" && !strings.HasPrefix(name, "/") && "goal:"+g.ID != main && g.Match != "/*" {
					add("goal:"+g.ID, h[g.ID].uniques, name)
					break // one goal is enough: the next is often a step of the same thing
				}
			}
		}
	}
	for _, m := range []string{"whatsapp", "contacts", "countries", "visitors", "pageviews"} {
		if len(out) == n {
			break
		}
		if main == "whatsapp" && m == "contacts" || main == "contacts" && m == "whatsapp" || len(out) > 0 && out[len(out)-1].Label == r.w.t("whatsapp") && m == "contacts" {
			continue
		}
		if rawOnly(m) && r.cut(ctx, m, p) {
			continue
		}
		v, err := r.value(ctx, m, p.From, p.To)
		if err != nil || m == "countries" && v < 2 {
			continue
		}
		add(m, v, r.w.t(m))
	}
	return out
}

// cut: the metric wasn't counted for all of these days
func (r *reader) cut(ctx context.Context, metric string, p Period) bool {
	b, ok := r.s.began(ctx, r.p.id, metric)
	return !ok || midnight(b, r.p.loc, 0).After(p.From)
}

// best: "Busiest week this year", only when it is true of every full week since January, and only
// once there are four others to beat
func (r *reader) best(ctx context.Context, metric string, p Period, v float64, now time.Time) string {
	if metric != "visitors" && metric != "visits" && metric != "pageviews" || p.Trimmed {
		return ""
	}
	l := p.To.Add(-time.Second).In(r.p.loc)
	jan := time.Date(l.Year(), 1, 1, 0, 0, 0, 0, r.p.loc)
	mon := midnight(jan, r.p.loc, (8-int(jan.Weekday()))%7)
	res, err := r.ask(ctx, map[string]any{"kind": "web_series", "range": r.rng(mon, midnight(now, r.p.loc, 1)), "metric": metric, "interval": "week"})
	if err != nil || len(res) == 0 {
		return ""
	}
	others := 0
	for _, x := range res[0] {
		t, _ := x["t"].(string)
		d, err := time.ParseInLocation("2006-01-02", t[:min(10, len(t))], r.p.loc)
		if err != nil || d.Before(mon) {
			continue
		}
		end := midnight(d, r.p.loc, 7)
		if d.Before(p.To) && end.After(p.From) || end.After(now) { // this week itself, or one still running
			continue
		}
		n := num(x["value"])
		if n >= v {
			return ""
		}
		if n > 0 {
			others++
		}
	}
	if others < 4 {
		return ""
	}
	if p.ID == "7d" {
		return r.w.t("above_every")
	}
	return r.w.t("busiest_year")
}

// sources: the three that brought most of the money, by share, and the rest together
func (r *reader) sources(ctx context.Context, out *Snapshot) error {
	p := out.Period
	rep, err := r.s.Revenue(ctx, r.p.id, "source", r.cur, p.From, p.To, r.p.loc)
	if err != nil {
		return err
	}
	if rep.Revenue <= 0 {
		return nil
	}
	rest := 100.0
	for _, x := range rep.Rows {
		name := safeName(x.Key)
		if x.Key == "Direct" {
			name = r.w.t("direct")
		}
		if x.Key == "Unattributed" || name == "" || x.Revenue <= 0 || len(out.Shares) == 3 {
			continue
		}
		pct := math.Round(x.Revenue / rep.Revenue * 100)
		if pct < 1 {
			continue
		}
		out.Shares = append(out.Shares, Share{name, pct})
		rest -= pct
	}
	if rest >= 1 && len(out.Shares) > 0 {
		out.Shares = append(out.Shares, Share{r.w.t("other"), rest})
	}
	return nil
}

// gap: a day with nothing at all between busy ones is an outage or a missing script, not a quiet day
func (r *reader) gap(ctx context.Context, p Period) bool {
	q := p
	q.every = "day"
	to := p.To
	if n := r.s.now(); to.After(n) {
		to = midnight(n, r.p.loc, 0) // today is still filling
	}
	vs, _, err := r.series(ctx, "pageviews", q, p.From, to)
	if err != nil || len(vs) < 3 {
		return false
	}
	sorted := append([]float64{}, vs...)
	sort.Float64s(sorted)
	if sorted[len(sorted)/2] < 10 {
		return false
	}
	for _, v := range vs[1:] {
		if v == 0 {
			return true
		}
	}
	return false
}

// milestone finds the last one passed, the day it was, and how long it took
func (s *Service) milestone(ctx context.Context, r *reader, out *Snapshot) error {
	p := out.Period
	if began, _ := s.began(ctx, r.p.id, "visitors"); rawOnly(out.Metric) && midnight(p.From, r.p.loc, 0).After(midnight(began, r.p.loc, 0)) {
		return refuse("not_all_time", "Clearlook keeps single events for 30 days here, so it can’t count all of these since the start. Visitors, pageviews and countries work.")
	}
	total, err := r.value(ctx, out.Metric, p.From, p.To)
	if err != nil {
		return err
	}
	var at float64
	next := 0.0
	for _, m := range milestones(out.Metric, out.Currency) {
		if total >= m {
			at = m
		} else {
			next = m
			break
		}
	}
	l := localeOf("en")
	if at == 0 {
		if out.Metric == "revenue" && total > 0 {
			return refuse("no_milestone", fmt.Sprintf("The first milestone here is %s. Try a card of your sales or customers.", l.number(next, unitMoney, out.Currency, Exact)))
		}
		return refuse("no_milestone", fmt.Sprintf("The first milestone here is %s. You are at %s, so try another number.", l.short(next), l.short(total)))
	}
	// the day it was passed: the total only grows, so look in halves
	lo, hi := 0, int(math.Round(p.To.Sub(p.From).Hours()/24)) // days after the first
	for lo < hi-1 {
		mid := (lo + hi) / 2
		v, err := r.value(ctx, out.Metric, p.From, midnight(p.From, r.p.loc, mid))
		if err != nil {
			return err
		}
		if v >= at {
			hi = mid
		} else {
			lo = mid
		}
	}
	day := midnight(p.From, r.p.loc, hi-1)
	out.Value, out.Days, out.Reached = at, hi, day.Format("2006-01-02")
	// how it climbed, for the chart: twelve even steps up to that day
	end := midnight(p.From, r.p.loc, hi)
	n := min(12, hi)
	for i := 1; i <= n; i++ {
		to := midnight(p.From, r.p.loc, hi*i/n)
		if i == n {
			to = end
		}
		v, err := r.value(ctx, out.Metric, p.From, to)
		if err != nil {
			return err
		}
		out.Points = append(out.Points, Point{V: math.Min(v, at)})
	}
	return nil
}
