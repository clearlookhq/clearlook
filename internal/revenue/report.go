package revenue

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

/* The revenue page's numbers (revenue PRD 3.1, 3.2): confirmed revenue by named source under the
 * chosen credit model, with each source's visitors, customers, provider split and best campaign or
 * page. Money is net of refunds unless gross is asked for, in one currency (the most used, or the
 * one asked for) at each payment's own day's rate. Payments only seen on the page are a separate
 * figure and never in the totals. Test-mode payments only show when asked for. */

type SourceRow struct {
	Source         string         `json:"source"`
	Visitors       int            `json:"visitors"`
	Customers      int            `json:"customers"`
	Payments       int            `json:"payments"`
	Revenue        float64        `json:"revenue"`
	Renewals       float64        `json:"renewals"`
	Refunded       float64        `json:"refunded"`
	Churned        int            `json:"churned"`
	Said           map[string]int `json:"said"`
	PerVisitor     *float64       `json:"revenue_per_visitor"`
	Conversion     *float64       `json:"conversion"`
	PaidVia        map[string]int `json:"paid_via"`
	TopCampaign    string         `json:"top_campaign"`
	TopPage        string         `json:"top_page"`
	topBy, topPgBy map[string]float64
	customers      map[string]bool
}

type Report struct {
	Currency    string      `json:"currency"`
	Currencies  []string    `json:"currencies"`
	Model       string      `json:"model"`
	Net         bool        `json:"net"`
	Mode        string      `json:"mode"`
	From        string      `json:"from"`
	To          string      `json:"to"`
	Revenue     float64     `json:"revenue"`
	Customers   int         `json:"customers"`
	Visitors    int         `json:"visitors"`
	PerVisitor  *float64    `json:"revenue_per_visitor"`
	Seen        float64     `json:"seen"`
	SeenCount   int         `json:"seen_count"`
	Providers   []string    `json:"providers"`
	Sources     []SourceRow `json:"sources"`
	NoSales     []SourceRow `json:"no_sales"`
	Unconverted int         `json:"unconverted"`
	Connected   bool        `json:"connected"`
	Any         bool        `json:"any_payment"`
	Churned     int         `json:"churned"`
	Answers     int         `json:"answers"`
	Days        []DayPoint  `json:"days"`
	Prev        *Totals     `json:"prev,omitempty"`
}

// DayPoint is one day of the range for the page's charts: money in, new paying customers, visitors
type DayPoint struct {
	Date      string  `json:"date"`
	Revenue   float64 `json:"revenue"`
	Customers int     `json:"customers"`
	Visitors  int     `json:"visitors"`
}

// Totals are the same figures for the range just before, to say how this one compares
type Totals struct {
	Revenue    float64  `json:"revenue"`
	Customers  int      `json:"customers"`
	Visitors   int      `json:"visitors"`
	PerVisitor *float64 `json:"revenue_per_visitor"`
}

type ReportQuery struct {
	From, To time.Time
	Model    Model
	Net      bool
	Provider string
	Currency string
	Test     bool
}

// BuildReport works the page's numbers out of payments and visitor_touches
func BuildReport(ctx context.Context, a *API, project int64, q ReportQuery) (Report, error) {
	db := a.DB
	env := "production"
	if q.Test {
		env = "test"
	}
	model := "first"
	if q.Model == LastTouch {
		model = "last"
	}
	out := Report{Model: model, Net: q.Net, Mode: map[bool]string{true: "test", false: "live"}[q.Test], From: q.From.Format("2006-01-02"), To: q.To.Format("2006-01-02"), Sources: []SourceRow{}, NoSales: []SourceRow{}, Providers: []string{}, Currencies: []string{}}
	f, t := q.From.UTC().Format(time.RFC3339Nano), q.To.UTC().Format(time.RFC3339Nano)
	db.QueryRowContext(ctx, `SELECT count(*) > 0 FROM revenue_connections WHERE project_id = ? AND secret_sealed IS NOT NULL OR project_id = ? AND forward_hash IS NOT NULL`, project, project).Scan(&out.Connected)
	db.QueryRowContext(ctx, `SELECT count(*) > 0 FROM payments WHERE project_id = ?`, project).Scan(&out.Any)

	// the currency: asked for, else the one most money came in
	cur := strings.ToUpper(q.Currency)
	if rows, err := db.QueryContext(ctx, `SELECT currency FROM payments WHERE project_id = ? AND environment = ? GROUP BY currency ORDER BY count(*) DESC`, project, env); err == nil {
		for rows.Next() {
			var c string
			rows.Scan(&c)
			out.Currencies = append(out.Currencies, c)
		}
		rows.Close()
	}
	if cur == "" && len(out.Currencies) > 0 {
		cur = out.Currencies[0]
	}
	if cur == "" {
		cur = "NGN"
	}
	out.Currency = cur

	rows := map[string]*SourceRow{}
	row := func(name string) *SourceRow {
		if name == "" {
			name = Unknown
		}
		r := rows[name]
		if r == nil {
			r = &SourceRow{Source: name, PaidVia: map[string]int{}, Said: map[string]int{}, topBy: map[string]float64{}, topPgBy: map[string]float64{}, customers: map[string]bool{}}
			rows[name] = r
		}
		return r
	}
	money := func(minor int64, c, paidAt string) float64 {
		day, _ := time.Parse(time.RFC3339Nano, paidAt)
		v, _, err := Convert(ctx, db, minor, c, cur, day)
		if err != nil {
			if strings.EqualFold(c, cur) {
				return Major(minor, c)
			}
			return 0
		}
		return v
	}

	// one point per day of the range, zero-filled, so the charts have an even axis
	days := map[string]*DayPoint{}
	for d := q.From.UTC().Truncate(24 * time.Hour); !d.After(q.To.UTC()); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		days[k] = &DayPoint{Date: k}
		out.Days = append(out.Days, DayPoint{Date: k})
	}
	dayOf := func(ts string) *DayPoint {
		if len(ts) < 10 {
			return nil
		}
		return days[ts[:10]]
	}
	firstDay := map[string]string{}

	provSet := map[string]bool{}
	allCustomers := map[string]bool{}
	pr, err := db.QueryContext(ctx, `SELECT provider, external_id, amount_minor, refunded_minor, currency, status, kind, customer_hash, visitor_id, user_id, paid_at,
		CASE WHEN ? = 'last' THEN last_source ELSE first_source END, CASE WHEN ? = 'last' THEN last_campaign ELSE first_campaign END, CASE WHEN ? = 'last' THEN last_page ELSE first_page END
		FROM payments WHERE project_id = ? AND environment = ? AND paid_at >= ? AND paid_at <= ?`, model, model, model, project, env, f, t)
	if err != nil {
		return out, err
	}
	for pr.Next() {
		var prov, id, c, status, kind, hash, vid, uid, paidAt, src, camp, page string
		var amt, refunded int64
		pr.Scan(&prov, &id, &amt, &refunded, &c, &status, &kind, &hash, &vid, &uid, &paidAt, &src, &camp, &page)
		provSet[prov] = true
		if q.Provider != "" && prov != q.Provider {
			continue
		}
		if status == "seen" {
			out.Seen += money(amt, c, paidAt)
			out.SeenCount++
			continue
		}
		if status == "failed" {
			continue
		}
		gross := money(amt, c, paidAt)
		ref := money(refunded, c, paidAt)
		v := gross
		if q.Net {
			v = gross - ref
		}
		r := row(src)
		r.Payments++
		r.Revenue += v
		r.Refunded += ref
		if kind == "renewal" {
			r.Renewals += v
		}
		r.PaidVia[prov]++
		who := hash
		if who == "" {
			who = "u:" + uid
			if uid == "" {
				who = "v:" + vid
			}
			if vid == "" && uid == "" {
				who = "p:" + prov + id
			}
		}
		r.customers[who] = true
		allCustomers[who] = true
		if d := dayOf(paidAt); d != nil {
			d.Revenue += v
			if f, ok := firstDay[who]; !ok || paidAt[:10] < f {
				firstDay[who] = paidAt[:10]
			}
		}
		if camp != "" {
			r.topBy[camp] += v
		}
		if page != "" {
			r.topPgBy[page] += v
		}
		out.Revenue += v
	}
	pr.Close()
	for p := range provSet {
		out.Providers = append(out.Providers, p)
	}
	sort.Strings(out.Providers)
	out.Customers = len(allCustomers)
	for _, d := range firstDay {
		if p := days[d]; p != nil {
			p.Customers++
		}
	}

	// what buyers said after paying, beside the source their payment was credited to
	if sr, err := db.QueryContext(ctx, `SELECT CASE WHEN ? = 'last' THEN p.last_source ELSE p.first_source END, s.grp, count(*)
		FROM survey_answers s JOIN payments p ON p.project_id = s.project_id AND p.provider = s.provider AND p.external_id = s.reference
		WHERE s.project_id = ? AND p.environment = ? AND p.paid_at >= ? AND p.paid_at <= ? AND p.status <> 'seen' AND (? = '' OR p.provider = ?) GROUP BY 1, 2`, model, project, env, f, t, q.Provider, q.Provider); err == nil {
		for sr.Next() {
			var src, grp string
			var n int
			sr.Scan(&src, &grp, &n)
			row(src).Said[grp] += n
			out.Answers += n
		}
		sr.Close()
	}

	// customers who stopped paying in the range, under the source of their first payment
	if cr, err := db.QueryContext(ctx, `SELECT coalesce((SELECT CASE WHEN ? = 'last' THEN p.last_source ELSE p.first_source END FROM payments p
			WHERE p.project_id = c.project_id AND p.customer_hash = c.customer_hash AND c.customer_hash != '' ORDER BY p.paid_at LIMIT 1), ''), count(DISTINCT c.subscription)
		FROM revenue_churn c WHERE c.project_id = ? AND c.environment = ? AND c.at >= ? AND c.at <= ? AND (? = '' OR c.provider = ?) GROUP BY 1`, model, project, env, f, t, q.Provider, q.Provider); err == nil {
		for cr.Next() {
			var src string
			var n int
			cr.Scan(&src, &n)
			r := row(src)
			r.Churned += n
			out.Churned += n
		}
		cr.Close()
	}

	// visitors per source: people whose credited touch falls in the range
	col := "first"
	if model == "last" {
		col = "last"
	}
	vr, err := db.QueryContext(ctx, `SELECT coalesce(`+col+`_referrer, ''), coalesce(`+col+`_source, ''), coalesce(`+col+`_channel, ''), count(*) FROM visitor_touches
		WHERE project_id = ? AND environment = 'production' AND `+col+`_at >= ? AND `+col+`_at <= ? GROUP BY 1, 2, 3`, project, f, t)
	if err == nil {
		for vr.Next() {
			var ref, src, ch string
			var n int
			vr.Scan(&ref, &src, &ch, &n)
			name := SourceName(Touch{Referrer: ref, Source: src, Channel: ch})
			row(name).Visitors += n
			out.Visitors += n
		}
		vr.Close()
	}
	if dr, err := db.QueryContext(ctx, `SELECT substr(`+col+`_at, 1, 10), count(*) FROM visitor_touches
		WHERE project_id = ? AND environment = 'production' AND `+col+`_at >= ? AND `+col+`_at <= ? GROUP BY 1`, project, f, t); err == nil {
		for dr.Next() {
			var d string
			var n int
			dr.Scan(&d, &n)
			if p := dayOf(d); p != nil {
				p.Visitors += n
			}
		}
		dr.Close()
	}
	if model == "last" {
		// people who only ever came direct have no last touch: count them under Unknown
		var n int
		db.QueryRowContext(ctx, `SELECT count(*) FROM visitor_touches WHERE project_id = ? AND environment = 'production' AND last_at IS NULL AND first_at >= ? AND first_at <= ?`, project, f, t).Scan(&n)
		row(Unknown).Visitors += n
		out.Visitors += n
	}
	if out.Visitors > 0 {
		pv := out.Revenue / float64(out.Visitors)
		out.PerVisitor = &pv
	}

	best := func(m map[string]float64) string {
		k, top := "", 0.0
		for name, v := range m {
			if v > top || v == top && name < k {
				k, top = name, v
			}
		}
		return k
	}
	for _, r := range rows {
		r.Customers = len(r.customers)
		r.TopCampaign, r.TopPage = best(r.topBy), best(r.topPgBy)
		if r.Visitors > 0 && r.Source != Unknown {
			pv := r.Revenue / float64(r.Visitors)
			r.PerVisitor = &pv
			c := float64(r.Customers) / float64(r.Visitors)
			if c > 1 {
				c = 1
			}
			r.Conversion = &c
		}
		if r.Payments > 0 || r.Churned > 0 {
			out.Sources = append(out.Sources, *r)
		} else if r.Visitors > 0 {
			out.NoSales = append(out.NoSales, *r)
		}
	}
	sort.Slice(out.Sources, func(i, j int) bool {
		if out.Sources[i].Revenue != out.Sources[j].Revenue {
			return out.Sources[i].Revenue > out.Sources[j].Revenue
		}
		return out.Sources[i].Source < out.Sources[j].Source
	})
	for i := range out.Days {
		out.Days[i] = *days[out.Days[i].Date]
	}
	sort.Slice(out.NoSales, func(i, j int) bool { return out.NoSales[i].Visitors > out.NoSales[j].Visitors })
	if len(out.NoSales) > 12 {
		out.NoSales = out.NoSales[:12]
	}
	return out, nil
}

func (a *API) report(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	now := a.now().UTC()
	q := ReportQuery{To: now, From: now.AddDate(0, 0, -30), Net: qs.Get("gross") != "1", Provider: qs.Get("provider"), Currency: qs.Get("currency"), Test: qs.Get("mode") == "test"}
	if qs.Get("model") == "last" {
		q.Model = LastTouch
	}
	if d, err := time.Parse("2006-01-02", qs.Get("from")); err == nil {
		q.From = d
	}
	if d, err := time.Parse("2006-01-02", qs.Get("to")); err == nil {
		q.To = d.Add(24*time.Hour - time.Nanosecond)
	}
	if !q.To.After(q.From) || q.To.Sub(q.From) > 800*24*time.Hour {
		send(w, 400, problem("invalid_range", "Pick a range of up to two years."))
		return
	}
	// no payment ever recorded (nothing connected yet, or connected and still waiting): the page
	// only shows its first steps, so answer at once instead of walking visitors and sources
	var anyPayment, connected bool
	a.DB.QueryRowContext(r.Context(), `SELECT EXISTS (SELECT 1 FROM payments WHERE project_id = ?)`, pid(r)).Scan(&anyPayment)
	if !anyPayment {
		a.DB.QueryRowContext(r.Context(), `SELECT count(*) > 0 FROM revenue_connections WHERE project_id = ? AND secret_sealed IS NOT NULL OR project_id = ? AND forward_hash IS NOT NULL`, pid(r), pid(r)).Scan(&connected)
		model := "first"
		if q.Model == LastTouch {
			model = "last"
		}
		send(w, 200, Report{Currency: "NGN", Currencies: []string{}, Model: model, Net: q.Net, Mode: map[bool]string{true: "test", false: "live"}[q.Test], From: q.From.Format("2006-01-02"), To: q.To.Format("2006-01-02"), Providers: []string{}, Sources: []SourceRow{}, NoSales: []SourceRow{}, Connected: connected, Days: []DayPoint{}})
		return
	}
	rep, err := BuildReport(r.Context(), a, pid(r), q)
	if err != nil {
		send(w, 500, problem("internal", "Revenue could not be read."))
		return
	}
	// the range just before, the same length, in the same currency, for the cards' change badges
	pq := q
	pq.To = q.From.Add(-time.Nanosecond)
	pq.From = q.From.Add(-q.To.Sub(q.From))
	pq.Currency = rep.Currency
	if prev, err := BuildReport(r.Context(), a, pid(r), pq); err == nil {
		rep.Prev = &Totals{Revenue: prev.Revenue, Customers: prev.Customers, Visitors: prev.Visitors, PerVisitor: prev.PerVisitor}
	}
	send(w, 200, rep)
}
