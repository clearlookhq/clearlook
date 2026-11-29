package imports

// GA4 history from CSV files exported in Google Analytics (PRD 9.13), so no Google setup is needed.
// A GA4 CSV holds one or more tables, each after a block of "#" lines. A table counts when it has a
// Date column (YYYYMMDD) or a "Nth day" column (the "# Start date" line gives day 0). Each other
// column it knows feeds one of our cards; the rest are ignored. A zip may hold many such files.

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// ga4Dims: their column (lower case) → our dimension
var ga4Dims = map[string]string{
	"page path and screen class": "pathname", "page path": "pathname", "page path + query string": "pathname", "page location": "pathname",
	"landing page": "entry_page", "landing page + query string": "entry_page",
	"session source": "referrer_domain", "source": "referrer_domain", "first user source": "referrer_domain",
	"session medium": "utm_medium", "medium": "utm_medium", "first user medium": "utm_medium",
	"session campaign": "utm_campaign", "campaign": "utm_campaign", "session campaign name": "utm_campaign", "first user campaign": "utm_campaign",
	"session source / medium": "source_medium", "source / medium": "source_medium", "first user source / medium": "source_medium",
	"session default channel group": "channel", "default channel group": "channel", "first user default channel group": "channel", "session primary channel group": "channel",
	"country":          "country_code",
	"device category":  "device_type",
	"browser":          "browser",
	"operating system": "os",
	"event name":       "event",
}

// ga4Metrics: their column → our number, first match wins
var ga4Metrics = map[string][]string{
	"visitors":  {"total users", "active users", "users"},
	"visits":    {"sessions", "entrances"},
	"pageviews": {"views", "screen page views", "screenpageviews", "pageviews"},
	"events":    {"event count"},
}

// once: dimensions where every visit has exactly one value (a visit sees many pages, so not pathname)
var once = map[string]bool{"device_type": true, "channel": true, "country_code": true, "referrer_domain": true, "utm_medium": true,
	"utm_campaign": true, "source_medium": true, "entry_page": true, "browser": true, "os": true}

type ga4Table struct {
	dims  []string // our dimension per kept column, same order as cols
	cols  []int
	start time.Time // for "Nth day"
	date  int
	nth   bool
	head  map[string]int
	recs  [][]string
}

// GA4 reads exported CSVs: one file, or a zip of them.
func GA4(name string, data []byte) (*Parsed, error) {
	files := map[string][]byte{}
	if bytes.HasPrefix(data, []byte("PK")) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("the zip could not be opened")
		}
		for _, f := range zr.File {
			base := path.Base(f.Name)
			if !strings.HasSuffix(strings.ToLower(base), ".csv") || strings.HasPrefix(base, ".") || f.UncompressedSize64 > 512<<20 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, 512<<20))
			rc.Close()
			if err == nil {
				files[f.Name] = b
			}
		}
	} else {
		files[path.Base(name)] = data
	}
	var tables []*ga4Table
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		tables = append(tables, ga4Tables(n, files[n])...)
	}
	if len(tables) == 0 {
		return nil, fmt.Errorf("no GA4 table with a Date column was found. In GA4, add Date as a dimension before you export")
	}

	out := &Parsed{}
	type k struct {
		d        time.Time
		dim, key string
	}
	type dd struct {
		d   time.Time
		dim string
	}
	agg := map[k]*store.ImportedDay{}
	owner := map[dd]int{} // which table filled a dimension on a day, so overlapping tables never add twice
	hasTotals := false
	for _, t := range tables {
		if t.totals() {
			hasTotals = true
		}
	}
	if !hasTotals {
		// borrow the day's totals from the first table whose columns each give every visit exactly
		// one value, so its rows add up to the day (visits and views exact, visitors approximate)
		for _, t := range tables {
			whole := true
			for _, dim := range t.dims {
				whole = whole && once[dim]
			}
			if whole {
				t.dims = append(t.dims, "")
				t.cols = append(t.cols, -1)
				break
			}
		}
	}
	seen := map[string]bool{}
	for ti, t := range tables {
		get := func(rec []string, i int) string {
			if i >= 0 && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		metric := func(rec []string, ours string) (float64, bool) {
			for _, c := range ga4Metrics[ours] {
				if i, ok := t.head[c]; ok {
					return ga4Num(get(rec, i)), true
				}
			}
			return 0, false
		}
		used := false
		for _, rec := range t.recs {
			d, ok := t.day(get(rec, t.date))
			if !ok {
				out.Skipped++
				continue
			}
			vis, _ := metric(rec, "visitors")
			ses, _ := metric(rec, "visits")
			pv, _ := metric(rec, "pageviews")
			ev, _ := metric(rec, "events")
			row := store.ImportedDay{Visitors: round(vis), Visits: round(ses), Pageviews: round(pv), Events: round(ev)}
			if i, ok := t.head["bounces"]; ok {
				row.Bounces = round(ga4Num(get(rec, i)))
			} else if i, ok := t.head["bounce rate"]; ok {
				row.Bounces = round(ga4Rate(get(rec, i)) * ses)
			} else if i, ok := t.head["engaged sessions"]; ok {
				row.Bounces = max(0, round(ses-ga4Num(get(rec, i))))
			}
			for _, c := range []string{"average session duration", "average engagement time per session"} {
				if i, ok := t.head[c]; ok {
					row.Duration = round(ga4Seconds(get(rec, i)) * ses)
					break
				}
			}
			for j, dim := range t.dims {
				var pairs [][2]string
				if dim == "" {
					pairs = [][2]string{{"", ""}}
				} else {
					v := get(rec, t.cols[j])
					if dim == "source_medium" {
						src, med, _ := strings.Cut(v, " / ")
						pairs = [][2]string{{"referrer_domain", ga4Key("referrer_domain", src)}, {"utm_medium", ga4Key("utm_medium", med)}}
					} else {
						pairs = [][2]string{{dim, ga4Key(dim, v)}}
					}
				}
				for _, p := range pairs {
					if p[0] != "" && p[1] == "" {
						continue
					}
					if o, ok := owner[dd{d, p[0]}]; ok && o != ti {
						continue
					}
					owner[dd{d, p[0]}] = ti
					kk := k{d, p[0], p[1]}
					a := agg[kk]
					if a == nil {
						if len(agg) >= maxRows {
							return nil, fmt.Errorf("this export has more than %d rows; split it by date and upload the parts", maxRows)
						}
						a = &store.ImportedDay{Date: d, Dimension: p[0], Key: p[1]}
						agg[kk] = a
					}
					a.Visitors += row.Visitors
					a.Visits += row.Visits
					a.Pageviews += row.Pageviews
					a.Bounces += row.Bounces
					a.Duration += row.Duration
					a.Events += row.Events
					used = true
				}
			}
			if out.From.IsZero() || d.Before(out.From) {
				out.From = d
			}
			if d.After(out.To) {
				out.To = d
			}
		}
		if used {
			label := "totals"
			for _, dim := range t.dims {
				if dim != "" {
					label = dim
					break
				}
			}
			if !seen[label] {
				seen[label] = true
				out.Tables = append(out.Tables, label)
			}
		}
	}
	if len(agg) == 0 {
		return nil, fmt.Errorf("the GA4 tables in this file had no rows that could be read")
	}
	for _, v := range agg {
		out.Rows = append(out.Rows, *v)
	}
	sort.Slice(out.Rows, func(i, j int) bool { return out.Rows[i].Date.Before(out.Rows[j].Date) })
	return out, nil
}

// ga4Tables splits one CSV into its tables: each starts after "#" lines or a blank line
func ga4Tables(file string, data []byte) []*ga4Table {
	text := strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n")
	var start time.Time
	var out []*ga4Table
	var block []string
	flush := func() {
		if len(block) < 2 {
			block = nil
			return
		}
		r := csv.NewReader(strings.NewReader(strings.Join(block, "\n")))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		recs, err := r.ReadAll()
		block = nil
		if err != nil || len(recs) < 2 {
			return
		}
		t := &ga4Table{head: map[string]int{}, date: -1, start: start}
		for i, h := range recs[0] {
			h = strings.ToLower(strings.TrimSpace(h))
			t.head[h] = i
			switch {
			case h == "date":
				t.date = i
			case h == "nth day":
				t.date, t.nth = i, true
			default:
				if dim, ok := ga4Dims[h]; ok {
					t.dims = append(t.dims, dim)
					t.cols = append(t.cols, i)
				}
			}
		}
		if t.date < 0 || t.nth && t.start.IsZero() {
			return
		}
		if len(t.dims) == 0 {
			t.dims, t.cols = []string{""}, []int{-1} // the date alone: the day's totals
		}
		known := false
		for ours := range ga4Metrics {
			for _, c := range ga4Metrics[ours] {
				if _, ok := t.head[c]; ok {
					known = true
				}
			}
		}
		if !known {
			return
		}
		t.recs = recs[1:]
		out = append(out, t)
	}
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "#") {
			flush()
			if v, ok := strings.CutPrefix(l, "# Start date:"); ok {
				if d, err := time.Parse("20060102", strings.TrimSpace(v)); err == nil {
					start = d
				}
			}
			continue
		}
		if l == "" || strings.Trim(l, ",") == "" {
			flush()
			continue
		}
		block = append(block, line)
	}
	flush()
	return out
}

func (t *ga4Table) totals() bool { return len(t.dims) == 1 && t.dims[0] == "" }

func (t *ga4Table) day(v string) (time.Time, bool) {
	if t.nth {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 4000 {
			return time.Time{}, false
		}
		return t.start.AddDate(0, 0, n), true
	}
	for _, f := range []string{"20060102", "2006-01-02", "01/02/2006"} {
		if d, err := time.Parse(f, v); err == nil {
			return d, true
		}
	}
	return time.Time{}, false
}

// ga4Key turns a GA4 value into the one our cards use; "" leaves the row out of that card
func ga4Key(dim, v string) string {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "", "(not set)", "(none)", "(other)", "(direct)", "(organic)", "(referral)", "(data not available)", "not set":
		return ""
	}
	switch dim {
	case "pathname", "entry_page":
		if u, err := url.Parse(v); err == nil && u.Host != "" {
			v = u.Path
		}
		if i := strings.IndexAny(v, "?#"); i >= 0 {
			v = v[:i]
		}
		if v == "" || !strings.HasPrefix(v, "/") {
			return ""
		}
	case "referrer_domain":
		v = strings.TrimPrefix(strings.ToLower(v), "www.")
		if d, ok := ga4Sources[v]; ok {
			v = d // GA4 names the big sources; our cards show their domain
		}
	case "country_code":
		c, ok := countryCodes[strings.ToLower(v)]
		if !ok {
			if len(v) == 2 {
				return strings.ToUpper(v)
			}
			return ""
		}
		v = c
	case "device_type":
		v = deviceType(v)
	case "channel":
		if strings.EqualFold(v, "Unassigned") {
			return ""
		}
	}
	if len(v) > 500 {
		v = v[:500]
	}
	return v
}

var ga4Sources = map[string]string{"google": "google.com", "bing": "bing.com", "yahoo": "yahoo.com", "duckduckgo": "duckduckgo.com",
	"baidu": "baidu.com", "yandex": "yandex.ru", "ecosia.org": "ecosia.org", "facebook": "facebook.com", "instagram": "instagram.com",
	"linkedin": "linkedin.com", "twitter": "twitter.com", "x": "x.com", "reddit": "reddit.com", "youtube": "youtube.com", "chatgpt.com": "chatgpt.com"}

func round(f float64) int64 { return int64(f + 0.5) }

// ga4Num reads "1,234", "1234.5" or "12%" (as 12)
func ga4Num(s string) float64 {
	s = strings.TrimSuffix(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), "%")
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// ga4Rate reads a share: GA4 writes 0.45, a sheet may write 45%
func ga4Rate(s string) float64 {
	f := ga4Num(s)
	if strings.HasSuffix(strings.TrimSpace(s), "%") || f > 1 {
		f /= 100
	}
	return min(max(f, 0), 1)
}

// ga4Seconds reads 83.2, "1m 23s" or "00:01:23"
func ga4Seconds(s string) float64 {
	s = strings.TrimSpace(s)
	if strings.Contains(s, ":") {
		var total float64
		for _, p := range strings.Split(s, ":") {
			total = total*60 + ga4Num(p)
		}
		return total
	}
	if strings.ContainsAny(s, "hms") {
		var total float64
		for _, p := range strings.Fields(s) {
			n := ga4Num(strings.TrimRight(p, "hms"))
			switch {
			case strings.HasSuffix(p, "h"):
				total += n * 3600
			case strings.HasSuffix(p, "m"):
				total += n * 60
			default:
				total += n
			}
		}
		return total
	}
	return ga4Num(s)
}
