package insights

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// From a saved definition to a query (packages/query/src/saved.ts): the dashboard tiles and the
// report sender turn a def into the same QuerySpec JSON the Insights page sends.

type Range struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Timezone string `json:"timezone,omitempty"`
}

func jsISO(t time.Time) string { return t.UTC().Format(stamp) }

func zone(tz string) *time.Location {
	if l, err := time.LoadLocation(tz); err == nil && tz != "" && tz != "Local" {
		return l
	}
	return time.UTC
}

func startOfDay(t time.Time, loc *time.Location, add int) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day()+add, 0, 0, 0, 0, loc)
}

var customRe = regexp.MustCompile(`^custom:(\d{4}-\d{2}-\d{2}):(\d{4}-\d{2}-\d{2})$`)

func customDays(p string) (string, string, bool) {
	m := customRe.FindStringSubmatch(p)
	if m == nil || m[1] > m[2] {
		return "", "", false
	}
	return m[1], m[2], true
}

// RangeFor turns a preset into from/to instants in the zone (to is exclusive)
func RangeFor(p, tz string, at time.Time) Range {
	loc := zone(tz)
	day := func(n int) string { return jsISO(startOfDay(at, loc, n)) }
	if f, t, ok := customDays(p); ok {
		a, _ := time.Parse("2006-01-02", f)
		b, _ := time.Parse("2006-01-02", t)
		return Range{jsISO(time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, loc)), jsISO(time.Date(b.Year(), b.Month(), b.Day()+1, 0, 0, 0, 0, loc)), tz}
	}
	switch p {
	case "30m":
		return Range{jsISO(at.Add(-30 * time.Minute)), jsISO(at.Add(time.Minute)), tz}
	case "today":
		return Range{day(0), day(1), tz}
	case "yesterday":
		return Range{day(-1), day(0), tz}
	case "7d":
		return Range{day(-6), day(1), tz}
	case "90d":
		return Range{day(-89), day(1), tz}
	case "mtd":
		return Range{day(1 - at.In(loc).Day()), day(1), tz}
	case "12mo":
		return Range{day(-364), day(1), tz}
	}
	return Range{day(-29), day(1), tz}
}

var defaults = map[string]string{
	"trends":    `{"series":[{"event":"$pageview","math":"unique_users"}],"preset":"30d","interval":"day","breakdown":"none"}`,
	"funnels":   `{"steps":[{"events":["$pageview"]},{"events":["signup_started"]},{"events":["signup_completed"]}],"preset":"30d","win":"14d","order":"sequential","unit":"person","breakdown":"none","view":"steps","exclusions":[],"conversions":"first"}`,
	"paths":     `{"preset":"30d","unit":"page","startAt":"","endAt":"","length":"5","exclude":[]}`,
	"retention": `{"start":"signup_completed","back":"__any__","entry":"first","period":"week","count":"8","mode":"bounded","breakdown":"none","preset":"90d","view":"grid","unit":"person"}`,
}

// withDefaults: the page's defaults, then the saved def on top
func withDefaults(kind string, def json.RawMessage) map[string]any {
	d, ok := defaults[kind]
	if !ok {
		d = defaults["trends"]
	}
	m := map[string]any{}
	json.Unmarshal([]byte(d), &m)
	var own map[string]any
	json.Unmarshal(def, &own)
	for k, v := range own {
		m[k] = v
	}
	return m
}

var funnelWindows = map[string]int{"1h": 3600, "1d": 86400, "7d": 7 * 86400, "14d": 14 * 86400, "30d": 30 * 86400, "90d": 90 * 86400}

func s(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// SpecFor is the QuerySpec a saved insight asks over an explicit range
var peopleRe = regexp.MustCompile(`^(in|not_in):([0-9]+)$`)

func SpecFor(kind string, def json.RawMessage, r Range) json.RawMessage {
	d := withDefaults(kind, def)
	var spec map[string]any
	breakdown := func() any {
		if b := s(d["breakdown"]); b != "none" && b != "" {
			return b
		}
		return nil
	}
	switch kind {
	case "funnels":
		unit := s(d["unit"])
		var accountType any
		if strings.HasPrefix(unit, "account:") {
			accountType, unit = unit[8:], "account"
		}
		win, ok := funnelWindows[s(d["win"])]
		if !ok {
			win = funnelWindows["14d"]
		}
		steps, _ := d["steps"].([]any)
		excl := []any{}
		if xs, ok := d["exclusions"].([]any); ok {
			for _, e := range xs {
				em, _ := e.(map[string]any)
				from, _ := em["from"].(float64)
				to, _ := em["to"].(float64)
				if int(to) <= len(steps) && from < to {
					excl = append(excl, e)
				}
			}
		}
		conv := "first"
		if s(d["order"]) == "sequential" {
			conv = s(d["conversions"])
		}
		spec = map[string]any{"kind": "funnel", "range": r, "steps": steps, "window": win, "order": d["order"], "unit": unit, "accountType": accountType, "breakdown": breakdown(), "exclusions": excl, "conversions": conv}
	case "retention":
		unit := s(d["unit"])
		var accountType any
		u := "person"
		if strings.HasPrefix(unit, "account:") {
			accountType, u = unit[8:], "account"
		}
		back := []string{}
		if b := s(d["back"]); b != "__any__" {
			back = []string{b}
		}
		n, _ := strconv.Atoi(s(d["count"]))
		spec = map[string]any{"kind": "retention", "range": r, "start": map[string]any{"events": []string{s(d["start"])}}, "back": map[string]any{"events": back},
			"period": d["period"], "periods": n, "entry": d["entry"], "mode": d["mode"], "breakdown": breakdown(), "unit": u, "accountType": accountType}
	case "paths":
		n, _ := strconv.Atoi(s(d["length"]))
		if n == 0 {
			n = 5
		}
		spec = map[string]any{"kind": "paths", "range": r, "pathUnit": d["unit"], "length": n, "exclude": d["exclude"]}
		if st := s(d["startAt"]); st != "" {
			spec["startAt"] = st
		} else if en := s(d["endAt"]); en != "" {
			spec["endAt"] = en
		}
	default:
		spec = map[string]any{"kind": "trends", "range": r, "interval": d["interval"], "series": d["series"], "breakdown": breakdown()}
	}
	// a cohort as a filter: "in:<id>" or "not_in:<id>"
	if m := peopleRe.FindStringSubmatch(s(d["people"])); m != nil {
		spec["filters"] = []map[string]string{{"dimension": "cohort", "op": m[1], "value": m[2]}}
	}
	for k, v := range spec {
		if v == nil {
			delete(spec, k)
		}
	}
	b, _ := json.Marshal(spec)
	return b
}

// OwnPreset is the def's own range, the one used when no dashboard range overrides it
func OwnPreset(kind string, def json.RawMessage) string { return s(withDefaults(kind, def)["preset"]) }

var labels = map[string]string{"today": "today", "yesterday": "yesterday", "7d": "the last 7 days", "30d": "the last 30 days", "90d": "the last 90 days", "mtd": "this month so far", "12mo": "the last 12 months", "30m": "the last 30 minutes"}

func label(p string) string {
	if l, ok := labels[p]; ok {
		return l
	}
	if f, t, ok := customDays(p); ok {
		return f + " to " + t
	}
	return "the range"
}

type Step struct {
	Name string  `json:"name"`
	N    float64 `json:"n"`
}

type Headline struct {
	Value  string    `json:"value"`
	N      float64   `json:"n"`
	Unit   string    `json:"unit"` // count | percent
	Label  string    `json:"label"`
	Series []float64 `json:"series"`
	Steps  []Step    `json:"steps,omitempty"`
}

// Results is what Run answered, as one row list per compiled query
type Results [][]map[string]any

func toResults(v any) Results {
	b, _ := json.Marshal(v)
	var r Results
	if json.Unmarshal(b, &r) != nil {
		// one row list instead of a list of them
		var one []map[string]any
		if json.Unmarshal(b, &one) == nil {
			return Results{one}
		}
	}
	return r
}

func f(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		n, _ := strconv.ParseFloat(x, 64)
		return n
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

// commas: a number the way en-US toLocaleString says it
func commas(n float64) string {
	neg := n < 0
	n = math.Abs(n)
	whole := math.Floor(n)
	frac := ""
	if d := math.Round((n-whole)*1000) / 1000; d > 0 {
		frac = strings.TrimRight(strconv.FormatFloat(d, 'f', 3, 64)[1:], "0")
		if d >= 1 {
			whole++
			frac = ""
		}
	}
	str := strconv.FormatFloat(whole, 'f', 0, 64)
	var b strings.Builder
	for i, c := range str {
		if i > 0 && (len(str)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String() + frac
	if neg && out != "0" {
		out = "-" + out
	}
	return out
}

func round(n float64) string { return strconv.FormatFloat(math.Round(n), 'f', 0, 64) }

// HeadlineOf is the one number a report leads with, said in words, plus a small series to draw
func HeadlineOf(kind string, def json.RawMessage, res Results, preset string, at time.Time) Headline {
	d := withDefaults(kind, def)
	if preset == "" {
		preset = s(d["preset"])
	}
	switch kind {
	case "paths":
		nodes, visits := topRoute(res)
		route := strings.Join(nodes, " → ")
		if route == "" {
			route = "no route"
		}
		return Headline{Value: commas(visits), N: visits, Unit: "count", Label: "visits took " + route + ", " + label(preset), Series: []float64{}}
	case "funnels":
		var steps []float64
		if len(res) > 0 && len(res[0]) > 0 {
			if xs, ok := res[0][0]["steps"].([]any); ok {
				for _, x := range xs {
					steps = append(steps, f(x))
				}
			}
		}
		first, last := 0.0, 0.0
		if len(steps) > 0 {
			first, last = steps[0], steps[len(steps)-1]
		}
		pct := 0.0
		if first != 0 {
			pct = 100 * last / first
		}
		defSteps, _ := d["steps"].([]any)
		named := []Step{}
		for i, x := range defSteps {
			xm, _ := x.(map[string]any)
			evs, _ := xm["events"].([]any)
			names := []string{}
			for _, e := range evs {
				names = append(names, s(e))
			}
			n := 0.0
			if i < len(steps) {
				n = steps[i]
			}
			named = append(named, Step{strings.Join(names, " or "), n})
		}
		said := []string{}
		for _, n := range steps {
			said = append(said, commas(n))
		}
		if steps == nil {
			steps = []float64{}
		}
		return Headline{Value: round(pct) + "%", N: pct, Unit: "percent", Steps: named, Label: "converted, " + strings.Join(said, " → ") + ", over " + label(preset), Series: steps}
	case "retention":
		n, _ := strconv.Atoi(s(d["count"]))
		days := 1
		switch s(d["period"]) {
		case "month":
			days = 30
		case "week":
			days = 7
		}
		var cohorts []map[string]any
		if len(res) > 0 {
			cohorts = res[0]
		}
		avg := make([]float64, n)
		for k := 0; k < n; k++ {
			size, kept := 0.0, 0.0
			for _, c := range cohorts {
				t, err := time.Parse(time.RFC3339, strings.Replace(s(c["cohort"]), " ", "T", 1))
				if err != nil {
					if t2, err2 := time.Parse("2006-01-02T15:04:05", strings.Replace(s(c["cohort"]), " ", "T", 1)); err2 == nil {
						t, err = t2, nil
					} else if t3, err3 := time.Parse("2006-01-02", s(c["cohort"])); err3 == nil {
						t, err = t3, nil
					}
				}
				if err != nil || t.Add(time.Duration(k+2)*time.Duration(days)*24*time.Hour).After(at) {
					continue
				}
				size += f(c["size"])
				if ks, ok := c["kept"].([]any); ok && k < len(ks) {
					kept += f(ks[k])
				}
			}
			if size > 0 {
				avg[k] = 100 * kept / size
			}
		}
		first := 0.0
		if len(avg) > 0 {
			first = avg[0]
		}
		return Headline{Value: round(first) + "%", N: first, Unit: "percent", Label: "came back in " + s(d["period"]) + " 1, on average", Series: avg}
	}
	series, _ := d["series"].([]any)
	var rows []map[string]any
	if len(res) > 0 {
		rows = res[0]
	}
	total := 0.0
	if s(d["breakdown"]) == "none" || s(d["breakdown"]) == "" {
		if len(series) < len(res) && len(res[len(series)]) > 0 {
			total = f(res[len(series)][0]["value"])
		}
	} else {
		for _, r := range rows {
			total += f(r["value"])
		}
	}
	what := ""
	if len(series) > 0 {
		s0, _ := series[0].(map[string]any)
		switch s(s0["math"]) {
		case "total":
			what = s(s0["event"])
		case "unique_sessions":
			what = "visits with " + s(s0["event"])
		default:
			what = "people who did " + s(s0["event"])
		}
	}
	vals := []float64{}
	for _, r := range rows {
		vals = append(vals, f(r["value"]))
	}
	return Headline{Value: commas(total), N: total, Unit: "count", Label: what + ", " + label(preset), Series: vals}
}

// topRoute: the most travelled route of a paths answer, from the busiest first step following the
// busiest next step (the same as packages/query's topRoute)
func topRoute(res Results) ([]string, float64) {
	if len(res) == 0 {
		return nil, 0
	}
	rows := res[0]
	first := map[string]float64{}
	for _, r := range rows {
		if f(r["step"]) == 1 {
			first[s(r["node"])] += f(r["visits"])
		}
	}
	node, best := "", -1.0
	for k, v := range first {
		if v > best || (v == best && k < node) {
			node, best = k, v
		}
	}
	if node == "" {
		return nil, 0
	}
	nodes, visits := []string{node}, best
	for step := 1.0; step < 10; step++ {
		next, top := "", -1.0
		for _, r := range rows {
			if f(r["step"]) == step && s(r["node"]) == node && s(r["next"]) != "" && f(r["visits"]) > top {
				next, top = s(r["next"]), f(r["visits"])
			}
		}
		if next == "" {
			break
		}
		node, visits = next, top
		nodes = append(nodes, node)
	}
	return nodes, visits
}
