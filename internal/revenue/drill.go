package revenue

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

/* Drill-down (revenue PRD 3.3): one source → its campaigns and pages → its customers → one
 * customer's path: where they first came from, the last source before paying, every payment,
 * renewal and refund. Built from what was saved at the time, so it never shifts. */

type Step struct {
	At       string  `json:"at"`
	Kind     string  `json:"kind"` // arrived | came_back | paid | renewed | refunded
	Source   string  `json:"source,omitempty"`
	Campaign string  `json:"campaign,omitempty"`
	Page     string  `json:"page,omitempty"`
	Amount   float64 `json:"amount,omitempty"`
	Provider string  `json:"provider,omitempty"`
}

type Customer struct {
	Key       string   `json:"key"`
	Revenue   float64  `json:"revenue"`
	Payments  int      `json:"payments"`
	Providers []string `json:"providers"`
	FirstPaid string   `json:"first_paid"`
	Campaign  string   `json:"campaign"`
	Page      string   `json:"page"`
	Path      []Step   `json:"path"`
}

type Drill struct {
	Source    string     `json:"source"`
	Currency  string     `json:"currency"`
	Campaigns []NamedSum `json:"campaigns"`
	Pages     []NamedSum `json:"pages"`
	Customers []Customer `json:"customers"`
}

type NamedSum struct {
	Name      string  `json:"name"`
	Revenue   float64 `json:"revenue"`
	Customers int     `json:"customers"`
}

func sums(m map[string]float64, c map[string]map[string]bool) []NamedSum {
	out := []NamedSum{}
	for k, v := range m {
		out = append(out, NamedSum{Name: k, Revenue: v, Customers: len(c[k])})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Revenue > out[j].Revenue || out[i].Revenue == out[j].Revenue && out[i].Name < out[j].Name
	})
	return out
}

// BuildDrill: the source's payments under the model, grouped
func BuildDrill(ctx context.Context, a *API, project int64, source string, q ReportQuery, currency string) (Drill, error) {
	db := a.DB
	env := map[bool]string{true: "test", false: "production"}[q.Test]
	pre := "first"
	if q.Model == LastTouch {
		pre = "last"
	}
	out := Drill{Source: source, Currency: currency, Campaigns: []NamedSum{}, Pages: []NamedSum{}, Customers: []Customer{}}
	rows, err := db.QueryContext(ctx, `SELECT provider, external_id, amount_minor, refunded_minor, currency, kind, customer_hash, visitor_id, user_id, paid_at,
		first_source, first_campaign, first_page, first_at, last_source, last_campaign, last_page, last_at
		FROM payments WHERE project_id = ? AND environment = ? AND status NOT IN ('seen', 'failed') AND paid_at >= ? AND paid_at <= ? AND `+pre+`_source = ?
		ORDER BY paid_at`, project, env, q.From.UTC().Format(time.RFC3339Nano), q.To.UTC().Format(time.RFC3339Nano), source)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	camp, page := map[string]float64{}, map[string]float64{}
	campC, pageC := map[string]map[string]bool{}, map[string]map[string]bool{}
	byKey := map[string]*Customer{}
	order := []string{}
	for rows.Next() {
		var prov, id, cur, kind, hash, vid, uid, paidAt, fs, fc, fp, fa, ls, lc, lp, la string
		var amt, ref int64
		rows.Scan(&prov, &id, &amt, &ref, &cur, &kind, &hash, &vid, &uid, &paidAt, &fs, &fc, &fp, &fa, &ls, &lc, &lp, &la)
		day, _ := time.Parse(time.RFC3339Nano, paidAt)
		conv := func(m int64) float64 {
			v, _, err := Convert(ctx, db, m, cur, currency, day)
			if err != nil {
				if strings.EqualFold(cur, currency) {
					return Major(m, cur)
				}
				return 0
			}
			return v
		}
		v := conv(amt)
		if q.Net {
			v -= conv(ref)
		}
		key := hash
		if key == "" {
			key = map[bool]string{true: "u:" + uid, false: "v:" + vid}[uid != ""]
			if uid == "" && vid == "" {
				key = "p:" + prov + ":" + id
			}
		}
		c := byKey[key]
		if c == nil {
			short := key
			if len(short) > 8 {
				short = short[len(short)-8:]
			}
			c = &Customer{Key: "Customer " + strings.ToUpper(strings.TrimLeft(short, "uvp:")), FirstPaid: paidAt, Providers: []string{}, Path: []Step{}}
			c.Campaign, c.Page = fc, fp
			if pre == "last" {
				c.Campaign, c.Page = lc, lp
			}
			if fa != "" {
				c.Path = append(c.Path, Step{At: fa, Kind: "arrived", Source: fs, Campaign: fc, Page: fp})
			}
			if la != "" && la != fa {
				c.Path = append(c.Path, Step{At: la, Kind: "came_back", Source: ls, Campaign: lc, Page: lp})
			}
			byKey[key] = c
			order = append(order, key)
		}
		c.Revenue += v
		c.Payments++
		if !contains(c.Providers, prov) {
			c.Providers = append(c.Providers, prov)
		}
		c.Path = append(c.Path, Step{At: paidAt, Kind: map[bool]string{true: "renewed", false: "paid"}[kind == "renewal"], Amount: conv(amt), Provider: prov})
		if ref > 0 {
			c.Path = append(c.Path, Step{At: paidAt, Kind: "refunded", Amount: conv(ref), Provider: prov})
		}
		cn, pg := c.Campaign, c.Page
		if cn != "" {
			camp[cn] += v
			if campC[cn] == nil {
				campC[cn] = map[string]bool{}
			}
			campC[cn][key] = true
		}
		if pg != "" {
			page[pg] += v
			if pageC[pg] == nil {
				pageC[pg] = map[string]bool{}
			}
			pageC[pg][key] = true
		}
	}
	out.Campaigns, out.Pages = sums(camp, campC), sums(page, pageC)
	for _, k := range order {
		c := byKey[k]
		sort.SliceStable(c.Path, func(i, j int) bool { return c.Path[i].At < c.Path[j].At })
		out.Customers = append(out.Customers, *c)
	}
	sort.SliceStable(out.Customers, func(i, j int) bool { return out.Customers[i].Revenue > out.Customers[j].Revenue })
	if len(out.Customers) > 200 {
		out.Customers = out.Customers[:200]
	}
	return out, nil
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func (a *API) drill(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	src := qs.Get("source")
	if src == "" {
		send(w, 400, problem("invalid_source", "Pick a source."))
		return
	}
	now := a.now().UTC()
	q := ReportQuery{To: now, From: now.AddDate(0, 0, -30), Net: qs.Get("gross") != "1", Test: qs.Get("mode") == "test"}
	if qs.Get("model") == "last" {
		q.Model = LastTouch
	}
	if d, err := time.Parse("2006-01-02", qs.Get("from")); err == nil {
		q.From = d
	}
	if d, err := time.Parse("2006-01-02", qs.Get("to")); err == nil {
		q.To = d.Add(24*time.Hour - time.Nanosecond)
	}
	cur := strings.ToUpper(qs.Get("currency"))
	if len(cur) != 3 {
		send(w, 400, problem("invalid_currency", "Send the page's currency."))
		return
	}
	d, err := BuildDrill(r.Context(), a, pid(r), src, q, cur)
	if err != nil {
		send(w, 500, problem("internal", "Revenue could not be read."))
		return
	}
	send(w, 200, d)
}
