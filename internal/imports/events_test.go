package imports

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func write(t *testing.T, name string, data []byte) string {
	p := filepath.Join(t.TempDir(), name)
	os.WriteFile(p, data, 0o600)
	return p
}

func gz(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	w.Write(b)
	w.Close()
	return out.Bytes()
}

const posthogFile = `{"uuid":"0190a0a0-0000-7000-8000-000000000001","event":"$pageview","distinct_id":"anon-1","timestamp":"2026-03-01T10:00:00Z","properties":{"$current_url":"https://shop.test/pricing?utm_source=newsletter&utm_medium=email","$referrer":"https://mail.google.com/","$device_id":"anon-1","$session_id":"s-1","$browser":"Chrome","$os":"Mac OS X","$device_type":"Desktop","$geoip_country_code":"de"}}
{"uuid":"0190a0a0-0000-7000-8000-000000000002","event":"signed_up","distinct_id":"ana@shop.test","timestamp":"2026-03-01T10:05:00Z","properties":{"$device_id":"anon-1","plan":"pro"}}
not json at all
{"uuid":"0190a0a0-0000-7000-8000-000000000003","event":"$pageview","distinct_id":"ana@shop.test","timestamp":"2026-06-01T09:00:00Z","properties":{"$current_url":"https://shop.test/","$device_id":"anon-1"}}
`

const mixpanelFile = `{"event":"$mp_web_page_view","properties":{"time":1772359200,"distinct_id":"$device:dev-9","$device_id":"dev-9","$insert_id":"ins-1","$current_url":"https://shop.test/","$initial_referrer":"$direct","mp_country_code":"NG","$browser":"Safari"}}
{"event":"Purchase","properties":{"time":1772359500,"distinct_id":"bola","$user_id":"bola","$device_id":"dev-9","$insert_id":"ins-2","amount":30}}
{"event":"Purchase","properties":{"time":1772366700,"distinct_id":"bola","$user_id":"bola","$device_id":"dev-9","$insert_id":"ins-3","amount":12}}
`

func amplitudeZip() []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("123/123_2026-03-01_0#0.json.gz")
	w.Write(gz([]byte(`{"uuid":"a-1","event_type":"[Amplitude] Page Viewed","event_time":"2026-03-01 08:00:00.000","user_id":null,"device_id":"amp-dev","session_id":1772352000000,"country":"GB","os_name":"iOS","device_type":"Apple iPhone","event_properties":{"[Amplitude] Page URL":"https://shop.test/blog"},"user_properties":{"plan":"free"}}
{"uuid":"a-2","event_type":"Start Trial","event_time":"2026-03-01 08:01:00.000","user_id":"cy","device_id":"amp-dev","session_id":1772352000000,"event_properties":{}}
`)))
	z.Close()
	return b.Bytes()
}

func openStore(t *testing.T) *tiny.Events {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(context.Background(), dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close() })
	return ev
}

func TestEventImports(t *testing.T) {
	ctx := context.Background()
	ev := openStore(t)
	sc := store.Scope{ProjectID: 1, Environment: "production"}
	q := func(sql string, args ...any) int64 {
		var n int64
		if err := ev.DB().QueryRow(sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// PostHog, with a cut-over: June is left out
	res, err := runEvents(ctx, ev, eventJob{ID: "imp_ph", Source: "posthog", Path: write(t, "ph.jsonl", []byte(posthogFile)), Scope: sc, Cutover: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}, nil)
	if err != nil || res.rows != 2 || res.skipped != 1 || res.late != 1 {
		t.Fatalf("posthog %+v %v", res, err)
	}
	var channel, src, country, path, user, device string
	ev.DB().QueryRow(`SELECT channel, utm_source, country_code, pathname FROM events WHERE event = '$pageview'`).Scan(&channel, &src, &country, &path)
	if channel != "Email" || src != "newsletter" || country != "DE" || path != "/pricing" {
		t.Fatalf("pageview read as channel %q source %q country %q path %q", channel, src, country, path)
	}
	ev.DB().QueryRow(`SELECT user_id, device_id FROM events WHERE event = 'signed_up'`).Scan(&user, &device)
	if user != "ana@shop.test" || device != "anon-1" {
		t.Fatalf("identity user %q device %q", user, device)
	}

	// the same file again adds nothing
	res, _ = runEvents(ctx, ev, eventJob{ID: "imp_ph2", Source: "posthog", Path: write(t, "ph.jsonl", []byte(posthogFile)), Scope: sc, Cutover: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}, nil)
	if res.rows != 0 || res.duplicates != 2 {
		t.Fatalf("re-run %+v", res)
	}

	// Mixpanel, gzipped, told apart by guessing; no sessions in the source: 30-minute gaps make them
	res, err = runEvents(ctx, ev, eventJob{ID: "imp_mp", Path: write(t, "mp.json.gz", gz([]byte(mixpanelFile))), Scope: sc}, nil)
	if err != nil || res.rows != 3 {
		t.Fatalf("mixpanel %+v %v", res, err)
	}
	if n := q(`SELECT count(*) FROM events WHERE lib = 'import:mixpanel' AND event = '$pageview' AND country_code = 'NG'`); n != 1 {
		t.Fatalf("mixpanel pageview not read: %d", n)
	}
	if n := q(`SELECT count(DISTINCT session_id) FROM events WHERE lib = 'import:mixpanel'`); n != 2 {
		t.Fatalf("mixpanel visits %d, want 2 (a 2-hour gap)", n)
	}

	// Amplitude's zip of gzipped files
	res, err = runEvents(ctx, ev, eventJob{ID: "imp_amp", Source: "amplitude", Path: write(t, "amp.zip", amplitudeZip()), Scope: sc}, nil)
	if err != nil || res.rows != 2 {
		t.Fatalf("amplitude %+v %v", res, err)
	}
	if n := q(`SELECT count(*) FROM events WHERE lib = 'import:amplitude' AND event = '$pageview' AND pathname = '/blog' AND device_type = 'Mobile'`); n != 1 {
		t.Fatalf("amplitude pageview not read")
	}

	// native data begins after imports: imported rows do not count as your own
	if _, ok, _ := ev.NativeStart(ctx, sc); ok {
		t.Fatal("imported events counted as native data")
	}
	// deleting one import drops exactly its rows
	n, err := ev.DeleteImportedEvents(ctx, sc, "imp_mp")
	if err != nil || n != 3 {
		t.Fatalf("delete %d %v", n, err)
	}
	if n := q(`SELECT count(*) FROM events`); n != 4 {
		t.Fatalf("%d rows left, want 4", n)
	}
}

func TestLinkFiles(t *testing.T) {
	bitly := "\ufeffCreated At,Title,Long URL,Bitlink,Tags\n2026-01-02,Spring,https://shop.test/spring,https://go.shop.test/spring,promo; email\n2026-01-03,,https://shop.test/,https://bit.ly/3xYz,\n,,,https://bit.ly/empty,\n"
	rows, skipped, err := parseLinks([]byte(bitly))
	if err != nil || len(rows) != 2 || skipped != 1 {
		t.Fatalf("bitly %+v %d %v", rows, skipped, err)
	}
	if rows[0].Domain != "go.shop.test" || rows[0].Slug != "spring" || len(rows[0].Tags) != 2 || rows[1].Slug != "3xYz" {
		t.Fatalf("bitly rows %+v", rows)
	}
	dub := "Short link,Destination URL,Domain,Key,Title,Clicks\nhttps://dub.sh/abc,https://shop.test/a,dub.sh,abc,A,12\n"
	rows, _, err = parseLinks([]byte(dub))
	if err != nil || rows[0].Domain != "dub.sh" || rows[0].Slug != "abc" || rows[0].Destination != "https://shop.test/a" {
		t.Fatalf("dub %+v %v", rows, err)
	}
	if _, _, err := parseLinks([]byte("a,b\n1,2\n")); err == nil {
		t.Fatal("a file with no destination column was accepted")
	}
}
