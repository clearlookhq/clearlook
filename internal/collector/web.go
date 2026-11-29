package collector

// The Web page's questions for a Cloudflare site (PRD YC-6): the app asks the site's collector,
// then gives the answer back in the same rows the event store would, so every card renders the
// same way whichever mode the site is in. The collector keeps UTC days and hours; ranges are cut
// to those, and hours are shown in the site's timezone.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
)

// web kinds the collector answers; the rest (goals, funnels, page speed) read the events the
// collector passes on to this server
var collectorKinds = map[string]bool{"web_overview": true, "web_series": true, "web_buckets": true, "web_breakdown": true, "web_live": true}

// breakdowns the collector keeps (its visit rows and daily totals, plus pages from Analytics Engine)
var collectorDims = map[string]bool{
	"pathname": true, "channel": true, "referrer_domain": true, "utm_source": true, "utm_medium": true, "utm_campaign": true,
	"country_code": true, "device_type": true, "browser": true, "os": true, "screen": true, "entry_page": true, "exit_page": true,
}

func notHere(msg string) error { return &query.Error{Code: "not_available", Message: msg} }

// Cloudflare says whether a project's web numbers live in its own Cloudflare.
func (s *Service) Cloudflare(ctx context.Context, project int64) bool {
	var mode string
	s.DB.QueryRowContext(ctx, `SELECT coalesce(data_mode, 'hosted') FROM projects WHERE id = ?`, project).Scan(&mode)
	return mode == "cloudflare"
}

// WebQuery answers a web question from the collector. handled is false when the project is not
// a Cloudflare site or the kind is one this server answers from forwarded events.
func (s *Service) WebQuery(ctx context.Context, project int64, spec query.Spec) (out [][]store.Row, handled bool, err error) {
	if !collectorKinds[spec.Kind] || !s.Cloudflare(ctx, project) {
		return nil, false, nil
	}
	filters, err := collectorFilters(spec.Filters)
	if err != nil {
		return nil, true, err
	}
	switch spec.Kind {
	case "web_live":
		var r struct{ Visitors int64 }
		if err := s.ask(ctx, project, map[string]any{"kind": "realtime"}, &r); err != nil {
			return nil, true, err
		}
		now := time.Now().UTC().Truncate(time.Minute).Add(-29 * time.Minute)
		series := make([]store.Row, 30)
		for i := range series {
			series[i] = store.Row{"t": now.Add(time.Duration(i) * time.Minute).Format("2006-01-02 15:04:05"), "value": int64(0)}
		}
		return [][]store.Row{{{"visitors": r.Visitors}}, {}, {}, {}, series}, true, nil

	case "web_overview":
		for _, rg := range ranges(spec) {
			from, to, _, err := days(rg)
			if err != nil {
				return nil, true, err
			}
			var t totals
			if err := s.ask(ctx, project, map[string]any{"kind": "overview", "from": from, "to": to, "filters": filters}, &t); err != nil {
				return nil, true, err
			}
			row := t.row()
			row["approx"] = false
			out = append(out, []store.Row{row})
		}
		return out, true, nil

	case "web_series", "web_buckets":
		interval := spec.Interval
		if interval == "" {
			interval = "day"
		}
		if interval == "minute" {
			return nil, true, notHere("Cloudflare sites keep hours and days, not minutes.")
		}
		for _, rg := range ranges(spec) {
			rows, err := s.series(ctx, project, spec, rg, interval, filters)
			if err != nil {
				return nil, true, err
			}
			out = append(out, rows)
		}
		return out, true, nil

	case "web_breakdown":
		if !collectorDims[spec.Dimension] {
			return nil, true, notHere("Cloudflare sites keep visits by page, source, campaign, country, device, browser, OS and screen; this breakdown needs a hosted or self-hosted site.")
		}
		from, to, _, err := days(*spec.Range)
		if err != nil {
			return nil, true, err
		}
		limit := spec.Limit
		if limit <= 0 {
			limit = 10
		}
		var b struct {
			Rows []struct {
				Value     string  `json:"value"`
				Visitors  int64   `json:"visitors"`
				Visits    int64   `json:"visits"`
				Pageviews int64   `json:"pageviews"`
				Bounce    float64 `json:"bounce_rate"`
			} `json:"rows"`
		}
		if err := s.ask(ctx, project, map[string]any{"kind": "breakdown", "from": from, "to": to, "dim": spec.Dimension, "limit": min(limit, 200), "filters": filters}, &b); err != nil {
			return nil, true, err
		}
		rows := []store.Row{}
		for _, x := range b.Rows {
			if x.Value == "" {
				continue
			}
			if spec.Dimension == "entry_page" || spec.Dimension == "exit_page" {
				rows = append(rows, store.Row{"key": x.Value, "visitors": x.Visitors, "visits": x.Visits, "pageviews": x.Pageviews, "bounce_rate": round(100*x.Bounce, 1)})
				continue
			}
			// pages from Analytics Engine count views, not people: views stand in for visitors there
			v := x.Visitors
			if spec.Dimension == "pathname" && v == 0 {
				v = x.Pageviews
			}
			rows = append(rows, store.Row{"key": x.Value, "visitors": v, "events": x.Pageviews, "visits": max(x.Visits, 0)})
		}
		return [][]store.Row{rows}, true, nil
	}
	return nil, false, nil
}

type totals struct {
	Visitors  int64   `json:"visitors"`
	Visits    int64   `json:"visits"`
	Pageviews int64   `json:"pageviews"`
	Bounce    float64 `json:"bounce_rate"`
	AvgMS     float64 `json:"avg_duration_ms"`
}

// row: the event store's overview columns (bounce in percent, duration in seconds)
func (t totals) row() store.Row {
	vpv := 0.0
	if t.Visits > 0 {
		vpv = round(float64(t.Pageviews)/float64(t.Visits), 2)
	}
	return store.Row{
		"visitors": t.Visitors, "visits": t.Visits, "pageviews": t.Pageviews,
		"bounce_rate": round(100*t.Bounce, 1), "visit_duration": math.Round(t.AvgMS / 1000), "views_per_visit": vpv,
	}
}

func (s *Service) series(ctx context.Context, project int64, spec query.Spec, rg query.Range, interval string, filters []map[string]string) ([]store.Row, error) {
	from, to, span, err := days(rg)
	if err != nil {
		return nil, err
	}
	loc := time.UTC
	if rg.Timezone != "" {
		if l, err := time.LoadLocation(rg.Timezone); err == nil {
			loc = l
		}
	}
	ask := "day"
	if interval == "hour" {
		ask = "hour"
	}
	var ts struct {
		Points []struct {
			T string `json:"t"`
			totals
		} `json:"points"`
	}
	if err := s.ask(ctx, project, map[string]any{"kind": "timeseries", "from": from, "to": to, "interval": ask, "filters": filters}, &ts); err != nil {
		return nil, err
	}
	// each point lands in its bucket, in the site's calendar
	bucket := func(t time.Time) time.Time {
		t = t.In(loc)
		switch interval {
		case "hour":
			return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, time.UTC)
		case "week":
			d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) // weeks start on Monday
		case "month":
			return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
		}
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	sums := map[time.Time]*acc{}
	for _, p := range ts.Points {
		var at time.Time
		if ask == "hour" {
			at, err = time.Parse(time.RFC3339, p.T)
		} else {
			// a UTC day stays that day: the collector has no finer days to cut
			at, err = time.ParseInLocation("2006-01-02", p.T, loc)
		}
		if err != nil {
			continue
		}
		k := bucket(at)
		a := sums[k]
		if a == nil {
			a = &acc{}
			sums[k] = a
		}
		a.add(p.totals)
	}
	// every bucket from the start to now (or the end), empty ones as zero, as the store fills them
	end := span.end
	if now := time.Now(); end.After(now) {
		end = now
	}
	rows := []store.Row{}
	for k := bucket(span.start); !k.After(bucket(end.Add(-time.Nanosecond))) && len(rows) < 5000; k = next(k, interval) {
		t := totals{}
		if a := sums[k]; a != nil {
			t = a.totals()
		}
		r := t.row()
		if spec.Kind == "web_series" {
			v, ok := r[spec.Metric]
			if !ok {
				return nil, &query.Error{Code: "invalid_metric", Message: fmt.Sprintf("'%s' is not a web metric.", spec.Metric)}
			}
			r = store.Row{"value": v}
		}
		r["t"] = k.Format("2006-01-02 15:04:05")
		rows = append(rows, r)
	}
	return rows, nil
}

// acc adds points into one bucket: visitors add per day, as on this server's rolled-up days
type acc struct {
	v, n, pv, b int64
	dur         float64
}

func (a *acc) add(t totals) {
	a.v += t.Visitors
	a.n += t.Visits
	a.pv += t.Pageviews
	a.b += int64(math.Round(t.Bounce * float64(t.Visits)))
	a.dur += t.AvgMS * float64(t.Visits)
}

func (a *acc) totals() totals {
	t := totals{Visitors: a.v, Visits: a.n, Pageviews: a.pv}
	if a.n > 0 {
		t.Bounce = float64(a.b) / float64(a.n)
		t.AvgMS = a.dur / float64(a.n)
	}
	return t
}

func next(t time.Time, interval string) time.Time {
	switch interval {
	case "hour":
		return t.Add(time.Hour)
	case "week":
		return t.AddDate(0, 0, 7)
	case "month":
		return t.AddDate(0, 1, 0)
	}
	return t.AddDate(0, 0, 1)
}

func ranges(spec query.Spec) []query.Range {
	if spec.Range == nil {
		return nil
	}
	out := []query.Range{*spec.Range}
	if spec.Compare != nil {
		out = append(out, *spec.Compare)
	}
	return out
}

type window struct{ start, end time.Time }

// days: the UTC days a range covers (its end is not included)
func days(r query.Range) (from, to string, w window, err error) {
	parse := func(v string) (time.Time, bool) {
		for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, e := time.Parse(l, v); e == nil {
				return t.UTC(), true
			}
		}
		return time.Time{}, false
	}
	a, ok1 := parse(r.From)
	b, ok2 := parse(r.To)
	if !ok1 || !ok2 || !b.After(a) {
		return "", "", w, &query.Error{Code: "invalid_range", Message: "Pick a date range."}
	}
	return a.Format("2006-01-02"), b.Add(-time.Nanosecond).Format("2006-01-02"), window{a, b}, nil
}

// collectorFilters: "is" filters on dimensions the collector keeps; anything else is said plainly
func collectorFilters(fs []query.Filter) ([]map[string]string, error) {
	out := []map[string]string{}
	for _, f := range fs {
		if f.Op != "is" && f.Op != "" {
			return nil, notHere("Cloudflare sites can filter by exact values only.")
		}
		if !collectorDims[f.Dimension] {
			return nil, notHere(fmt.Sprintf("Cloudflare sites can't filter by %s.", strings.ReplaceAll(f.Dimension, "_", " ")))
		}
		out = append(out, map[string]string{"dimension": f.Dimension, "value": f.Value})
	}
	return out, nil
}

func (s *Service) ask(ctx context.Context, project int64, q any, into any) error {
	raw, status, err := s.Ask(ctx, project, q)
	if err != nil {
		return err
	}
	if status != 200 {
		var e struct{ Message string }
		json.Unmarshal(raw, &e)
		if e.Message == "" {
			e.Message = fmt.Sprintf("Your collector answered %d.", status)
		}
		return &query.Error{Code: "collector", Message: e.Message}
	}
	return json.Unmarshal(raw, into)
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}
