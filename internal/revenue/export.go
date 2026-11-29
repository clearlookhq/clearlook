package revenue

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// exportCSV: every payment in the range with both credit answers (revenue PRD 8.2)
func (a *API) exportCSV(w http.ResponseWriter, r *http.Request) {
	from, to, test := a.rangeOf(r)
	env := map[bool]string{true: "test", false: "production"}[test]
	rows, err := a.DB.QueryContext(r.Context(), `SELECT paid_at, provider, external_id, status, kind, amount_minor, refunded_minor, currency, first_source, first_campaign, first_page, last_source, last_campaign, customer_hash
		FROM payments WHERE project_id = ? AND environment = ? AND paid_at >= ? AND paid_at <= ? ORDER BY paid_at`, pid(r), env, from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano))
	if err != nil {
		send(w, 500, problem("internal", "Payments could not be read."))
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="payments-`+from.Format("2006-01-02")+`-to-`+to.Format("2006-01-02")+`.csv"`)
	c := csv.NewWriter(w)
	c.Write([]string{"paid_at", "provider", "reference", "status", "kind", "amount", "refunded", "currency", "found_you_source", "found_you_campaign", "landing_page", "closed_sale_source", "closed_sale_campaign", "customer"})
	for rows.Next() {
		var at, prov, ref, status, kind, cur, fs, fc, fp, ls, lc, hash string
		var amt, refd int64
		rows.Scan(&at, &prov, &ref, &status, &kind, &amt, &refd, &cur, &fs, &fc, &fp, &ls, &lc, &hash)
		if len(hash) > 12 {
			hash = hash[:12]
		}
		c.Write([]string{at, prov, safeCell(ref), status, kind, fmtMajor(amt, cur), fmtMajor(refd, cur), cur, safeCell(fs), safeCell(fc), safeCell(fp), safeCell(ls), safeCell(lc), hash})
	}
	c.Flush()
}

// safeCell keeps a spreadsheet from running a cell as a formula
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func fmtMajor(minor int64, cur string) string {
	v := Major(minor, cur)
	if noMinor[strings.ToUpper(cur)] {
		return trimFloat(v, 0)
	}
	return trimFloat(v, 2)
}

func trimFloat(v float64, places int) string {
	return strconv.FormatFloat(v, 'f', places, 64)
}

// byCampaign: revenue per campaign (a Clearlook short link names itself as one), for Links
func (a *API) byCampaign(w http.ResponseWriter, r *http.Request) {
	from, to, test := a.rangeOf(r)
	rep, err := BuildReport(r.Context(), a, pid(r), ReportQuery{From: from, To: to, Net: true, Test: test, Currency: r.URL.Query().Get("currency")})
	if err != nil {
		send(w, 500, problem("internal", "Revenue could not be read."))
		return
	}
	env := map[bool]string{true: "test", false: "production"}[test]
	rows, err := a.DB.QueryContext(r.Context(), `SELECT first_campaign, amount_minor - refunded_minor, currency, paid_at FROM payments
		WHERE project_id = ? AND environment = ? AND status <> 'seen' AND status <> 'failed' AND first_campaign <> '' AND paid_at >= ? AND paid_at <= ?`,
		pid(r), env, from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano))
	if err != nil {
		send(w, 500, problem("internal", "Revenue could not be read."))
		return
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var camp, cur, at string
		var net int64
		rows.Scan(&camp, &net, &cur, &at)
		day, _ := time.Parse(time.RFC3339Nano, at)
		v, _, err := Convert(r.Context(), a.DB, net, cur, rep.Currency, day)
		if err != nil {
			if !strings.EqualFold(cur, rep.Currency) {
				continue
			}
			v = Major(net, cur)
		}
		out[strings.ToLower(camp)] += v
	}
	send(w, 200, map[string]any{"currency": rep.Currency, "campaigns": out})
}

func (a *API) rangeOf(r *http.Request) (time.Time, time.Time, bool) {
	qs := r.URL.Query()
	now := a.now().UTC()
	from, to := now.AddDate(0, 0, -30), now
	if d, err := time.Parse("2006-01-02", qs.Get("from")); err == nil {
		from = d
	}
	if d, err := time.Parse("2006-01-02", qs.Get("to")); err == nil {
		to = d.Add(24*time.Hour - time.Nanosecond)
	}
	return from, to, qs.Get("mode") == "test"
}
