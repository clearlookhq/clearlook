package sharecards

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/sources"
	"github.com/clearlookhq/clearlook/internal/uptime"
)

/* ─────────────────────────────────────────────────────────
 * THE KINDS THAT CAME AFTER THE FIRST SIX
 *   launch       one day the owner names, hour by hour, and what sent people. The check page says
 *                it was the owner who named it
 *   first_sale   the first payment Clearlook knows of. Its amount is left off until a person asks
 *   uptime       the share of the time the site's checks could reach it, never rounded up
 *   app          installs, or people whose app didn't crash
 *   year         the year as a set of pictures: slides.go
 * ───────────────────────────────────────────────────────── */

const unitPct = "percent"

// watched: an uptime says nothing about fewer days than this
const watched = 7

// launch is the day the owner names, or the first one there is
func (s *Service) launch(ctx context.Context, r *reader, out *Snapshot, a Ask) error {
	out.Label = r.w.f("on_launch", r.label(a.Metric))
	if unitOf(a.Metric) == unitCount {
		if rows, err := r.ranked(ctx, "sources", out.Period); err == nil && len(rows) > 0 && rows[0].Pct >= 20 && rows[0].Name != r.w.t("direct") {
			out.Line = r.w.f("most_from", rows[0].Name)
		}
	}
	out.Supports = r.supports(ctx, a.Metric, out.Period, 2)
	if err := r.points(ctx, out, false); err != nil {
		return err
	}
	top := 0.0
	for _, p := range out.Points {
		top = math.Max(top, p.V)
	}
	if top == 0 { // a day kept as totals has no hours left
		out.Points = nil
	}
	return nil
}

// firstSale is the first payment there is, whenever it was
func (s *Service) firstSale(ctx context.Context, r *reader, out *Snapshot) error {
	var at, cur string
	var minor int64
	err := s.DB.QueryRowContext(ctx, `SELECT paid_at, currency, amount_minor FROM payments WHERE project_id = ? AND environment = 'production' AND status NOT IN ('seen','failed') AND amount_minor > 0 ORDER BY paid_at LIMIT 1`, r.p.id).Scan(&at, &cur, &minor)
	if errors.Is(err, sql.ErrNoRows) {
		return refuse("no_sales", "There are no sales here yet. Your first one will make a good card.")
	}
	if err != nil {
		return err
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return err
	}
	day := midnight(t, r.p.loc, 0)
	out.Metric, out.Value, out.Unit = "payments", 1, unitCount
	out.Label, out.Currency = r.w.t("first_sale"), cur
	out.Period = Period{ID: "all", From: day, To: midnight(day, r.p.loc, 1), TZ: r.p.loc.String(), Label: r.w.fullDate(day), every: "day"}
	out.Reached = day.Format("2006-01-02")
	out.Amount = float64(minor) / math.Pow(10, float64(decimals(cur)))
	// how long it took, when visits were counted before it
	if b, ok := s.began(ctx, r.p.id, "visitors"); ok {
		if n := int(math.Round(day.Sub(midnight(b, r.p.loc, 0)).Hours() / 24)); n >= 1 && n <= 730 {
			out.Days = n
			out.Line = r.w.count("after_opening", n)
			if n == 1 {
				out.Line = r.w.t("after_opening_1")
			}
		}
	}
	out.Definition = "First sale: the first confirmed payment Clearlook has for this site. Sales made before it was connected aren’t known here."
	out.Notes = append(out.Notes, Note{"first_known", "warn", "This is the first sale Clearlook knows of. If you sold before you connected payments, it wasn’t your first."})
	return nil
}

func decimals(cur string) int {
	switch strings.ToUpper(cur) {
	case "JPY", "KRW", "VND", "UGX", "RWF", "XOF", "XAF", "CLP", "PYG", "ISK":
		return 0
	case "BHD", "JOD", "KWD", "OMR", "TND":
		return 3
	}
	return 2
}

func (s *Service) up(ctx context.Context, r *reader, out *Snapshot) error {
	if s.Uptime == nil {
		return refuse("no_checks", "Nothing watches this site yet. Add a check on the Uptime page first.")
	}
	id, _ := strings.CutPrefix(out.Metric, "uptime")
	id = strings.TrimPrefix(id, ":")
	p := out.Period
	u, err := s.Uptime(ctx, r.p.id, id, p.From, p.To, r.p.loc)
	if errors.Is(err, sql.ErrNoRows) {
		return refuse("no_checks", "Nothing watched this site in those days. Add a check on the Uptime page, or pick later days.")
	}
	if err != nil {
		return err
	}
	if u.From.After(p.From) && !midnight(u.From, r.p.loc, 0).Equal(p.From) {
		p.trim(u.From, r.p.loc, r.w)
		out.Notes = append(out.Notes, Note{"trimmed", "", "Checks began on " + (&words{lang: "en"}).fullDate(p.From) + ". The card starts there."})
	}
	if len(u.Days) < watched {
		return refuse("too_soon", fmt.Sprintf("An uptime needs at least %d days of checks. Pick a longer time, or come back soon.", watched))
	}
	// nothing is compared here: the days before say little about an uptime
	p.PrevFrom, p.PrevTo, p.Versus, p.Before = time.Time{}, time.Time{}, "", ""
	out.Period, out.Unit, out.Label = p, unitPct, r.w.t("uptime")
	out.Value = math.Floor(u.Up*10000+1e-6) / 100
	if u.Down > 0 {
		out.Value = math.Min(out.Value, 99.99) // a second down is not 100%
	}
	if name := safeName(u.Name); id != "" && name != "" {
		out.Label = r.w.f("uptime_of", name)
	}
	for _, d := range u.Days {
		v := 1.0
		if d.Down > 0 {
			v = math.Max(0, 1-d.Down.Hours()/24)
		}
		out.Points = append(out.Points, Point{V: v})
	}
	if n := len(out.Points); n > 92 { // the wall of days holds a quarter: the latest ones
		out.Points = out.Points[n-92:]
	}
	if u.Down == 0 {
		out.Line = r.w.t("never_down")
	} else if n := int(s.now().Sub(u.Since).Hours() / 24); !u.Since.IsZero() && n >= watched && !p.To.Before(s.now()) {
		out.Line = r.w.count("days_up", n)
	}
	what := "one check"
	if u.Checks > 1 {
		what = fmt.Sprintf("%d checks together", u.Checks)
	}
	out.Definition = "Uptime: the share of the time Clearlook’s checks could reach the site, from " + what + ". It is rounded down."
	if out.Value < 99 {
		out.Notes = append(out.Notes, Note{"low_uptime", "", "Under 99% may not read as good news. Another time may tell it better."})
	}
	return nil
}

// calm is the share of people whose app didn't crash, a person being one install on one day, as the
// App page counts them
func (r *reader) calm(ctx context.Context, from, to time.Time) (pct, people float64, err error) {
	if r.s.Events == nil {
		return 0, 0, nil
	}
	const who = `count(DISTINCT strftime(timestamp, '%Y-%m-%d') || device_id)`
	var all, crashed sql.NullFloat64
	err = r.s.Events.QueryRowContext(ctx, `SELECT `+who+`, `+who+` FILTER (WHERE event = '$crash' AND coalesce(json_extract_string(properties, '$."test"'), '') <> 'true')
		FROM events WHERE project_id = $1 AND environment = 'production' AND NOT is_bot AND coalesce(json_extract_string(properties, '$."$app_id"'), '') <> '' AND timestamp >= $2 AND timestamp < $3`,
		r.p.id, from.UTC(), to.UTC()).Scan(&all, &crashed)
	if err != nil || all.Float64 == 0 {
		return 0, 0, err
	}
	return math.Floor((1-crashed.Float64/all.Float64)*10000+1e-6) / 100, all.Float64, nil
}

func (s *Service) appCard(ctx context.Context, r *reader, out *Snapshot) error {
	calm, people, err := r.calm(ctx, out.Period.From, out.Period.To)
	if err != nil {
		return err
	}
	if out.Metric == "crash_free" {
		if people < 100 {
			return refuse("too_few", "Too few people opened the app in those days for a fair number. Try a longer time.")
		}
		out.Unit, out.Value, out.Prev, out.Change = unitPct, calm, nil, nil
		if v, err := r.value(ctx, "installs", out.Period.From, out.Period.To); err == nil && v >= 1 {
			out.Supports = []Stat{{r.w.t("installs"), v, unitCount}}
		}
		return nil
	}
	if people >= 100 && calm >= 99 { // worth a place only when it is good and means something
		out.Supports = append(out.Supports, Stat{r.w.t("crash_free"), calm, unitPct})
	}
	if n := out.Period.To.Sub(out.Period.From).Hours() / 24; n > 2.5 && n < 31.5 {
		out.Period.every = "day"
		if r.points(ctx, out, false) != nil {
			out.Points = nil
		}
	}
	return nil
}

/* ── lists: where people came from, what they opened ── */

//go:embed countries.txt
var countriesText string

var countryTable = sync.OnceValue(func() map[string][]string {
	m := map[string][]string{}
	for _, l := range strings.Split(strings.TrimSpace(countriesText), "\n") {
		f := strings.Split(l, "\t")
		m[f[0]] = f[1:]
	}
	return m
})

func (w *words) country(code string) string {
	if l := countryTable()[strings.ToUpper(code)]; len(l) == len(Languages) {
		return l[w.at()]
	}
	return ""
}

// ranked is a list by its share of everyone, the biggest first. Names that could point at a person
// are left out, and so is what a site calls itself
func (r *reader) ranked(ctx context.Context, what string, p Period) ([]Share, error) {
	dim := map[string]string{"countries": "country_code", "pages": "pathname", "sources": "source", "ai": "source"}[what]
	spec := map[string]any{"kind": "web_breakdown", "range": r.rng(p.From, p.To), "dimension": dim, "limit": 200}
	// days kept as totals know who sent people only by the site it was
	if dim == "source" && r.cut(ctx, "ai", p) {
		dim = "referrer_domain"
		spec["dimension"] = dim
	}
	if what == "ai" {
		if dim != "source" { // and not which were assistants
			return nil, nil
		}
		spec["filters"] = aiOnly
	}
	res, err := r.ask(ctx, spec)
	if err != nil || len(res) == 0 {
		return nil, err
	}
	sum := map[string]float64{}
	var order []string
	total := 0.0
	for _, x := range res[0] {
		key, _ := x["key"].(string)
		v := num(x["visitors"])
		if t := num(x["total"]); t > 0 {
			total = t
		}
		name := ""
		switch what {
		case "countries":
			name = r.w.country(key)
		case "pages":
			name = pageName(key)
		default:
			if key == "(direct)" {
				key = "Direct"
			}
			if strings.EqualFold(strings.TrimPrefix(key, "www."), r.p.site) {
				continue
			}
			name = safeName(sources.Name(key))
			if strings.EqualFold(key, "Direct") {
				name = r.w.t("direct")
			}
		}
		if name == "" || v <= 0 {
			continue
		}
		if _, ok := sum[name]; !ok {
			order = append(order, name)
		}
		sum[name] += v
	}
	if total == 0 {
		for _, v := range sum {
			total += v
		}
	}
	var out []Share
	for _, n := range order {
		out = append(out, Share{n, math.Min(100, math.Round(sum[n]/total*100))})
	}
	// merged names may have climbed
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Pct > out[j-1].Pct; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	for len(out) > 0 && out[len(out)-1].Pct < 1 {
		out = out[:len(out)-1]
	}
	return out, nil
}

// pageName is a page fit for a picture: the home page by name, another by its path when every part
// of it reads as words. Longer ones, ids and anything personal are left out, never cut short
func pageName(p string) string {
	p = strings.TrimSuffix(strings.SplitN(strings.SplitN(p, "?", 2)[0], "#", 2)[0], "/")
	if p == "" {
		return "/"
	}
	if len([]rune(p)) > 32 || personal(p) != "" || strings.ContainsAny(p, "@%=&:") {
		return ""
	}
	for _, part := range strings.Split(strings.TrimPrefix(p, "/"), "/") {
		if part == "" || len(digits(part)) > 4 || len(part) > 12 && codeRe.MatchString(part) && !strings.Contains(part, "-") {
			return ""
		}
	}
	return p
}

// UptimeFunc is uptime.Service.Between
type UptimeFunc func(ctx context.Context, project int64, monitor string, from, to time.Time, loc *time.Location) (*uptime.Reach, error)
