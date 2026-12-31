package revenue

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

/* Revenue by any Web panel (Databuddy PRD RV-6): when the Web page's metric is Revenue, every
 * panel (sources, campaigns, pages, countries, devices) shows the money and paying customers its
 * rows brought, under the same rules as the Revenue page: the chosen credit model, net of refunds,
 * in one currency at each payment's day's rate, test mode apart, "seen" and failed payments out.
 *
 *   touch dims   channel, referrer, utm source/medium/campaign, landing page: from the visitor's
 *                first or last non-direct touch (visitor_touches), as the model says
 *   visitor dims country, region, city, device, browser, OS, screen, language, timezone: from
 *                the paying visitor's first event (the Visitors lookup into the event store)
 *   day          revenue per day, for the main chart
 * A payment with no visitor, or whose visitor has no value, is Unattributed: shown, never guessed. */

const Unattributed = "Unattributed"

// touch columns of visitor_touches, by Web dimension
var touchDims = map[string]string{
	"channel":         "channel",
	"referrer_domain": "referrer",
	"utm_source":      "source",
	"utm_medium":      "medium",
	"utm_campaign":    "campaign",
	"entry_page":      "page",
	"pathname":        "page",
}

// dimensions read from the paying visitor's own events
var visitorDims = map[string]bool{
	"country_code": true, "region_code": true, "city": true, "device_type": true, "browser": true,
	"browser_version": true, "os": true, "screen": true, "language": true, "timezone": true,
}

type DimRow struct {
	Key       string  `json:"key"`
	Revenue   float64 `json:"revenue"`
	Customers int     `json:"customers"`
	Payments  int     `json:"payments"`
	customers map[string]bool
}

type DimReport struct {
	Currency  string   `json:"currency"`
	Model     string   `json:"model"`
	Dimension string   `json:"dimension"`
	Revenue   float64  `json:"revenue"`
	Customers int      `json:"customers"`
	Payments  int      `json:"payments"`
	Rows      []DimRow `json:"rows"`
	Any       bool     `json:"any_payment"`
}

// SupportsDimension says whether revenue can be split by a Web dimension.
func SupportsDimension(dim string) bool {
	return dim == "day" || dim == "source" || touchDims[dim] != "" || visitorDims[dim]
}

// BuildByDimension splits revenue and paying customers by one Web dimension.
func BuildByDimension(ctx context.Context, a *API, project int64, dim string, q ReportQuery, tz *time.Location) (DimReport, error) {
	db := a.DB
	env := map[bool]string{true: "test", false: "production"}[q.Test]
	model := "first"
	if q.Model == LastTouch {
		model = "last"
	}
	out := DimReport{Model: model, Dimension: dim, Rows: []DimRow{}}
	db.QueryRowContext(ctx, `SELECT count(*) > 0 FROM payments WHERE project_id = ?`, project).Scan(&out.Any)
	cur := strings.ToUpper(q.Currency)
	if cur == "" {
		db.QueryRowContext(ctx, `SELECT currency FROM payments WHERE project_id = ? AND environment = ? GROUP BY currency ORDER BY count(*) DESC LIMIT 1`, project, env).Scan(&cur)
	}
	if cur == "" {
		cur = "NGN"
	}
	out.Currency = cur
	if tz == nil {
		tz = time.UTC
	}

	type pay struct {
		who, vid, paidAt string
		value            float64
	}
	var pays []pay
	f, t := q.From.UTC().Format(time.RFC3339Nano), q.To.UTC().Format(time.RFC3339Nano)
	rows, err := db.QueryContext(ctx, `SELECT provider, external_id, amount_minor, refunded_minor, currency, status, customer_hash, visitor_id, user_id, paid_at
		FROM payments WHERE project_id = ? AND environment = ? AND paid_at >= ? AND paid_at <= ? AND status NOT IN ('seen', 'failed') AND (? = '' OR provider = ?)`,
		project, env, f, t, q.Provider, q.Provider)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var prov, id, c, status, hash, vid, uid, paidAt string
		var amt, refunded int64
		rows.Scan(&prov, &id, &amt, &refunded, &c, &status, &hash, &vid, &uid, &paidAt)
		day, _ := time.Parse(time.RFC3339Nano, paidAt)
		conv := func(minor int64) float64 {
			v, _, err := Convert(ctx, db, minor, c, cur, day)
			if err != nil {
				if strings.EqualFold(c, cur) {
					return Major(minor, c)
				}
				return 0
			}
			return v
		}
		v := conv(amt)
		if q.Net {
			v -= conv(refunded)
		}
		who := hash
		switch {
		case who != "":
		case uid != "":
			who = "u:" + uid
		case vid != "":
			who = "v:" + vid
		default:
			who = "p:" + prov + id
		}
		pays = append(pays, pay{who: who, vid: vid, paidAt: paidAt, value: v})
	}
	rows.Close()

	// each paying visitor's value for the dimension
	keyOf := map[string]string{}
	var vids []string
	seenVid := map[string]bool{}
	for _, p := range pays {
		if p.vid != "" && !seenVid[p.vid] {
			seenVid[p.vid] = true
			vids = append(vids, p.vid)
		}
	}
	switch {
	case dim == "day":
	case dim == "source" && len(vids) > 0:
		// named sources (X, Instagram…), as on the Web page's Sources tab: the touch's tag, then its referrer
		for i := 0; i < len(vids); i += 400 {
			part := vids[i:min(i+400, len(vids))]
			args := []any{project, env}
			for _, v := range part {
				args = append(args, v)
			}
			r, err := db.QueryContext(ctx, `SELECT device_id, `+model+`_source, `+model+`_referrer FROM visitor_touches WHERE project_id = ? AND environment = ? AND device_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`)`, args...)
			if err != nil {
				return out, err
			}
			for r.Next() {
				var d, src, ref string
				r.Scan(&d, &src, &ref)
				if n := SourceName(Touch{Source: src, Referrer: ref}); n != Unknown {
					keyOf[d] = n
				} else {
					keyOf[d] = "Direct"
				}
			}
			r.Close()
		}
	case touchDims[dim] != "" && len(vids) > 0:
		col := model + "_" + touchDims[dim]
		for i := 0; i < len(vids); i += 400 {
			part := vids[i:min(i+400, len(vids))]
			args := []any{project, env}
			for _, v := range part {
				args = append(args, v)
			}
			r, err := db.QueryContext(ctx, `SELECT device_id, `+col+` FROM visitor_touches WHERE project_id = ? AND environment = ? AND device_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`)`, args...)
			if err != nil {
				return out, err
			}
			for r.Next() {
				var d, v string
				r.Scan(&d, &v)
				keyOf[d] = v
			}
			r.Close()
		}
	case visitorDims[dim] && len(vids) > 0 && a.Visitors != nil:
		m, err := a.Visitors(ctx, project, vids, dim)
		if err != nil {
			return out, err
		}
		keyOf = m
	}

	byKey := map[string]*DimRow{}
	all := map[string]bool{}
	for _, p := range pays {
		k := ""
		if dim == "day" {
			if d, err := time.Parse(time.RFC3339Nano, p.paidAt); err == nil {
				k = d.In(tz).Format("2006-01-02")
			}
		} else if p.vid != "" {
			k = keyOf[p.vid]
		}
		if k == "" {
			k = Unattributed
		}
		r := byKey[k]
		if r == nil {
			r = &DimRow{Key: k, customers: map[string]bool{}}
			byKey[k] = r
		}
		r.Revenue += p.value
		r.Payments++
		r.customers[p.who] = true
		all[p.who] = true
		out.Revenue += p.value
		out.Payments++
	}
	out.Customers = len(all)
	for _, r := range byKey {
		r.Customers = len(r.customers)
		out.Rows = append(out.Rows, *r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		if dim == "day" {
			return out.Rows[i].Key < out.Rows[j].Key
		}
		// Unattributed last: it is not a place to look
		if (out.Rows[i].Key == Unattributed) != (out.Rows[j].Key == Unattributed) {
			return out.Rows[j].Key == Unattributed
		}
		if out.Rows[i].Revenue != out.Rows[j].Revenue {
			return out.Rows[i].Revenue > out.Rows[j].Revenue
		}
		return out.Rows[i].Key < out.Rows[j].Key
	})
	return out, nil
}

// byDimension: GET /api/projects/{id}/revenue/by?dimension=&from=&to=&model=&currency=&tz=
func (a *API) byDimension(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	dim := qs.Get("dimension")
	if !SupportsDimension(dim) {
		send(w, 501, problem("not_available", "Revenue can’t be split by this yet."))
		return
	}
	now := a.now().UTC()
	q := ReportQuery{To: now, From: now.AddDate(0, 0, -30), Net: qs.Get("gross") != "1", Test: qs.Get("mode") == "test", Currency: qs.Get("currency"), Provider: qs.Get("provider")}
	if qs.Get("model") == "last" {
		q.Model = LastTouch
	}
	tz := time.UTC
	if l, err := time.LoadLocation(qs.Get("tz")); err == nil && qs.Get("tz") != "" {
		tz = l
	}
	if d, err := time.ParseInLocation("2006-01-02", qs.Get("from"), tz); err == nil {
		q.From = d
	}
	if d, err := time.ParseInLocation("2006-01-02", qs.Get("to"), tz); err == nil {
		q.To = d.Add(24*time.Hour - time.Nanosecond)
	}
	out, err := BuildByDimension(r.Context(), a, pid(r), dim, q, tz)
	if err != nil {
		send(w, 500, problem("internal", "Revenue could not be read."))
		return
	}
	send(w, 200, out)
}
