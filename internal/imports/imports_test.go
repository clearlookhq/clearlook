package imports

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func exportZip(t *testing.T) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	files := map[string]string{
		// a byte-order mark, a column order of its own, an unreadable row
		"imported_visitors_20261001_20261003.csv":  "\ufeffdate,visitors,pageviews,bounces,visits,visit_duration\n2026-10-01,10,30,4,12,600\n2026-10-02,20,50,5,25,1000\nnot-a-date,1,1,1,1,1\n2026-11-02,99,99,9,99,99\n",
		"imported_sources_20261001_20261003.csv":   "date,source,referrer,utm_source,utm_medium,utm_campaign,utm_content,utm_term,pageviews,visitors,visits,visit_duration,bounces\n2026-10-01,Google,google.com,,,,,,10,6,7,100,2\n2026-10-02,Newsletter,,newsletter,email,spring,,,5,3,3,10,1\n",
		"imported_pages_20261001_20261003.csv":     "date,hostname,page,visits,visitors,pageviews\n2026-10-01,shop.test,/pricing,5,4,8\n2026-10-02,shop.test,/pricing,2,2,2\n",
		"imported_locations_20261001_20261003.csv": "date,country,region,city,visitors,visits,visit_duration,bounces,pageviews\n2026-10-01,DE,DE-BE,2950159,3,3,30,1,5\n",
		"notes.txt": "ignored",
	}
	for n, c := range files {
		w, _ := z.Create("export/" + n)
		w.Write([]byte(c))
	}
	z.Close()
	return b.Bytes()
}

func TestPlausibleImport(t *testing.T) {
	ctx := context.Background()
	p, err := Plausible("plausible-export.zip", exportZip(t))
	if err != nil {
		t.Fatal(err)
	}
	if p.Skipped != 1 || len(p.Tables) != 4 {
		t.Fatalf("skipped %d tables %v", p.Skipped, p.Tables)
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	es, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer es.Close()
	scope := store.Scope{ProjectID: 1, Environment: "production"}
	// the project's own data starts on 1 Nov: one native visit
	native := []store.Event{{ID: uuid.NewString(), Event: "$pageview", Timestamp: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC).UnixMilli(), DeviceID: "d1",
		SessionID: "s1", TrackingMode: "consent_free", Properties: map[string]any{"$pathname": "/pricing"}, AccountIDs: map[string]string{}, CountryCode: "DE"}}
	if _, err := es.Append(ctx, uuid.NewString(), scope, native); err != nil {
		t.Fatal(err)
	}
	first, ok, _ := es.FirstEventAt(ctx, scope)
	cut := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	var kept []store.ImportedDay
	for _, r := range p.Rows {
		if ok && r.Date.Before(cut) {
			kept = append(kept, r)
		}
	}
	if err := es.AppendImported(ctx, scope, "imp_1", kept); err != nil {
		t.Fatal(err)
	}
	ask := func(spec string) [][]store.Row {
		sp, err := query.Parse([]byte(spec))
		if err != nil {
			t.Fatal(err)
		}
		plans, err := query.Compile(sp, scope)
		if err != nil {
			t.Fatal(err)
		}
		res, err := es.Query(ctx, plans, store.Limits{Timeout: 10 * time.Second, MaxRows: 1000})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	rng := `"range":{"from":"2026-10-01T00:00:00Z","to":"2026-11-08T00:00:00Z","timezone":"UTC"}`
	o := ask(`{"kind":"web_overview",` + rng + `}`)[0][0]
	// imported 30 visitors, 37 visits, 80 pageviews, 9 bounces, 1600 s; the 2 Nov row is after the cut-over; plus 1 native visit (a bounce, 0 s)
	if o["visitors"] != int64(31) || o["visits"] != int64(38) || o["pageviews"] != int64(81) {
		t.Fatalf("overview: %v", o)
	}
	if br := o["bounce_rate"].(float64); br < 26.3 || br > 26.4 { // 10 of 38
		t.Errorf("bounce rate %v, want 26.3", br)
	}
	pages := map[string]int64{}
	for _, r := range ask(`{"kind":"web_breakdown",` + rng + `,"dimension":"pathname"}`)[0] {
		pages[r["key"].(string)] = r["visitors"].(int64)
	}
	if pages["/pricing"] != 7 { // 6 imported + 1 native
		t.Errorf("pages: %v", pages)
	}
	refs := map[string]int64{}
	for _, r := range ask(`{"kind":"web_breakdown",` + rng + `,"dimension":"referrer_domain"}`)[0] {
		refs[r["key"].(string)] = r["visitors"].(int64)
	}
	if refs["google.com"] != 6 || refs["Newsletter"] != 3 {
		t.Errorf("referrers (a missing referrer falls back to the source name): %v", refs)
	}
	days := ask(`{"kind":"web_series",` + rng + `,"metric":"visitors","interval":"day"}`)[0]
	if days[0]["value"] != int64(10) || days[1]["value"] != int64(20) {
		t.Errorf("series: %v %v", days[0], days[1])
	}
	// a filter cannot apply to imported rows: native only
	f := ask(`{"kind":"web_overview",` + rng + `,"filters":[{"dimension":"country_code","op":"is","value":"DE"}]}`)[0][0]
	if f["visitors"] != int64(1) {
		t.Errorf("filtered overview should be native only: %v", f)
	}
	// deleting the import takes its rows away
	es.DeleteImported(ctx, scope, "imp_1")
	if o := ask(`{"kind":"web_overview",` + rng + `}`)[0][0]; o["visitors"] != int64(1) {
		t.Errorf("after delete: %v", o)
	}
	// a single CSV with Plausible's name works; anything else is refused
	if _, err := Plausible("imported_visitors_20261001_20261003.csv", []byte("date,visitors\n2026-10-01,3\n")); err != nil {
		t.Error(err)
	}
	if _, err := Plausible("stats.csv", []byte("date,visitors\n")); err == nil {
		t.Error("an unknown file was accepted")
	}
}
