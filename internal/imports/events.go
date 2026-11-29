package imports

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/clearlookhq/clearlook/internal/capture"
	"github.com/clearlookhq/clearlook/internal/store"
)

/* ─────────────────────────────────────────────────────────
 * Event history from PostHog, Mixpanel and Amplitude (PRD 9.13)
 *
 *   files     what each tool exports: JSON lines or a JSON array,
 *             gzipped or not, or a zip of them (Amplitude's
 *             export); PostHog's CSV with uuid, event,
 *             distinct_id, timestamp, properties
 *   rows      become real events: pageviews named $pageview,
 *             the page, referrer, UTM and channel read the way
 *             live capture reads them, people and devices kept
 *             apart, visits made from 30-minute gaps when the
 *             source has none
 *   once      each event's id comes from the source's own id, so
 *             importing the same file again adds nothing
 *   overlap   only days before your own data begins are kept,
 *             unless you pick another cut-over date
 *   undo      deleting the import drops exactly its rows
 * ───────────────────────────────────────────────────────── */

var importNS = uuid.MustParse("6f1c2a52-6a54-4a0e-9a0c-0b1e7d1f4a10")

type raw = map[string]any

// records reads every JSON object in a file of any of the shapes above, one at a time
func records(path string, each func(raw) error) (skipped int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	head := make([]byte, 4)
	n, _ := io.ReadFull(f, head)
	f.Seek(0, io.SeekStart)
	switch {
	case n >= 4 && bytes.Equal(head, []byte("PK\x03\x04")):
		st, _ := f.Stat()
		z, err := zip.NewReader(f, st.Size())
		if err != nil {
			return 0, fmt.Errorf("the zip file could not be opened")
		}
		names := make([]*zip.File, 0, len(z.File))
		for _, zf := range z.File {
			if !zf.FileInfo().IsDir() && !strings.HasPrefix(zf.Name, "__MACOSX") {
				names = append(names, zf)
			}
		}
		sort.Slice(names, func(i, j int) bool { return names[i].Name < names[j].Name })
		for _, zf := range names {
			rc, err := zf.Open()
			if err != nil {
				skipped++
				continue
			}
			s, err := stream(rc, zf.Name, each)
			rc.Close()
			skipped += s
			if err != nil {
				return skipped, err
			}
		}
		return skipped, nil
	default:
		return stream(f, path, each)
	}
}

func stream(r io.Reader, name string, each func(raw) error) (int, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	if h, _ := br.Peek(2); len(h) == 2 && h[0] == 0x1f && h[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return 1, nil
		}
		defer gz.Close()
		br = bufio.NewReaderSize(gz, 1<<20)
	}
	// skip a byte-order mark and blank space to see the shape
	for {
		b, err := br.Peek(1)
		if err != nil {
			return 0, nil
		}
		if b[0] == 0xEF {
			br.Discard(3)
			continue
		}
		if b[0] == ' ' || b[0] == '\n' || b[0] == '\r' || b[0] == '\t' {
			br.Discard(1)
			continue
		}
		break
	}
	first, _ := br.Peek(1)
	switch first[0] {
	case '[':
		dec := json.NewDecoder(br)
		dec.UseNumber()
		dec.Token()
		skipped := 0
		for dec.More() {
			var m raw
			if err := dec.Decode(&m); err != nil {
				return skipped + 1, nil
			}
			if err := each(m); err != nil {
				return skipped, err
			}
		}
		return skipped, nil
	case '{':
		skipped := 0
		sc := bufio.NewScanner(br)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 {
				continue
			}
			var m raw
			d := json.NewDecoder(bytes.NewReader(line))
			d.UseNumber()
			if err := d.Decode(&m); err != nil {
				skipped++
				continue
			}
			if err := each(m); err != nil {
				return skipped, err
			}
		}
		return skipped, nil
	default:
		return csvRecords(br, each)
	}
}

// PostHog's CSV export: a header row; properties as JSON in one column (or properties.x columns)
func csvRecords(r io.Reader, each func(raw) error) (int, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	head, err := cr.Read()
	if err != nil {
		return 0, fmt.Errorf("the file is not JSON, JSON lines or CSV")
	}
	for i := range head {
		head[i] = strings.TrimSpace(strings.TrimPrefix(head[i], "*."))
	}
	skipped := 0
	for {
		row, err := cr.Read()
		if err == io.EOF {
			return skipped, nil
		}
		if err != nil {
			skipped++
			continue
		}
		m := raw{}
		props := raw{}
		for i, v := range row {
			if i >= len(head) {
				break
			}
			k := head[i]
			switch {
			case k == "properties":
				var p raw
				if json.Unmarshal([]byte(v), &p) == nil {
					for pk, pv := range p {
						props[pk] = pv
					}
				}
			case strings.HasPrefix(k, "properties."):
				if v != "" {
					props[strings.TrimPrefix(k, "properties.")] = v
				}
			default:
				m[k] = v
			}
		}
		m["properties"] = props
		if err := each(m); err != nil {
			return skipped, err
		}
	}
}

/* ── reading values ──────────────────────────────────── */

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func obj(v any) raw {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return raw{}
}

// when reads seconds, milliseconds or text times into milliseconds since the epoch
func when(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return fromNumber(f)
		}
	case float64:
		return fromNumber(x)
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return fromNumber(f)
		}
		for _, l := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05"} {
			if t, err := time.Parse(l, x); err == nil {
				return t.UnixMilli(), true
			}
		}
	}
	return 0, false
}

func fromNumber(f float64) (int64, bool) {
	switch {
	case f > 1e17: // microseconds
		return int64(f / 1000), true
	case f > 1e11: // milliseconds
		return int64(f), true
	case f > 1e8: // seconds
		return int64(f * 1000), true
	}
	return 0, false
}

/* ── the three sources ───────────────────────────────── */

// mapped is one source row before the shared web fields are filled in
type mapped struct {
	sourceID string
	event    string
	ts       int64
	user     string
	device   string
	session  string
	props    map[string]any
	country  string
	city     string
	region   string
	browser  string
	os       string
	device_  string // desktop, mobile, tablet
	url      string
	referrer string
}

var pageviews = map[string]bool{"$pageview": true, "$mp_web_page_view": true, "[Amplitude] Page Viewed": true, "Page Viewed": true, "page_view": true, "Pageview": true}

func posthog(m raw) (mapped, bool) {
	ev := str(m["event"])
	ts, ok := when(m["timestamp"])
	if ev == "" || !ok {
		return mapped{}, false
	}
	p := obj(m["properties"])
	distinct := str(m["distinct_id"])
	out := mapped{sourceID: str(m["uuid"]), event: ev, ts: ts, props: p, session: str(p["$session_id"]),
		country: str(p["$geoip_country_code"]), city: str(p["$geoip_city_name"]), region: str(p["$geoip_subdivision_1_code"]),
		browser: str(p["$browser"]), os: str(p["$os"]), device_: str(p["$device_type"]), url: str(p["$current_url"]), referrer: str(p["$referrer"])}
	out.device = str(p["$device_id"])
	switch {
	case str(p["$user_id"]) != "":
		out.user = str(p["$user_id"])
	case p["$is_identified"] == true || str(p["$is_identified"]) == "true":
		out.user = distinct
	case out.device != "" && distinct != out.device:
		out.user = distinct
	}
	if out.device == "" {
		out.device = distinct
	}
	return out, true
}

func mixpanel(m raw) (mapped, bool) {
	ev := str(m["event"])
	p := obj(m["properties"])
	ts, ok := when(p["time"])
	if ev == "" || !ok {
		return mapped{}, false
	}
	out := mapped{sourceID: str(p["$insert_id"]), event: ev, ts: ts, props: p, country: str(p["mp_country_code"]), city: str(p["$city"]), region: str(p["$region"]),
		browser: str(p["$browser"]), os: str(p["$os"]), url: str(p["$current_url"]), referrer: str(p["$initial_referrer"])}
	if r := str(p["$referrer"]); r != "" {
		out.referrer = r
	}
	if out.referrer == "$direct" {
		out.referrer = ""
	}
	out.user = str(p["$user_id"])
	out.device = str(p["$device_id"])
	distinct := str(p["distinct_id"])
	if strings.HasPrefix(distinct, "$device:") {
		if out.device == "" {
			out.device = strings.TrimPrefix(distinct, "$device:")
		}
	} else if out.user == "" && out.device != "" && distinct != out.device {
		out.user = distinct
	}
	if out.device == "" {
		out.device = distinct
	}
	if strings.EqualFold(str(p["$device"]), "iPad") {
		out.device_ = "Tablet"
	}
	for _, k := range []string{"time", "distinct_id", "$insert_id", "mp_lib", "$mp_api_endpoint", "$mp_api_timestamp_ms", "mp_processing_time_ms"} {
		delete(p, k)
	}
	return out, true
}

func amplitude(m raw) (mapped, bool) {
	ev := str(m["event_type"])
	ts, ok := when(m["event_time"])
	if !ok {
		ts, ok = when(m["client_event_time"])
	}
	if ev == "" || !ok {
		return mapped{}, false
	}
	p := obj(m["event_properties"])
	sid := str(m["uuid"])
	if sid == "" {
		sid = str(m["$insert_id"])
	}
	if sid == "" {
		sid = str(m["insert_id"])
	}
	out := mapped{sourceID: sid, event: ev, ts: ts, props: p, user: str(m["user_id"]), device: str(m["device_id"]),
		country: str(m["country"]), city: str(m["city"]), region: str(m["region"]), os: str(m["os_name"]), browser: str(m["os_name"]), device_: str(m["device_type"])}
	if s := str(m["session_id"]); s != "" && s != "-1" {
		out.session = s
	}
	if u := str(p["[Amplitude] Page URL"]); u != "" {
		out.url = u
	} else if u := str(p["page_url"]); u != "" {
		out.url = u
	}
	if r := str(p["[Amplitude] Page Referrer"]); r != "" {
		out.referrer = r
	} else {
		out.referrer = str(p["referrer"])
	}
	for k, v := range obj(m["user_properties"]) {
		if _, taken := p["$set."+k]; !taken {
			p["$set."+k] = v
		}
	}
	return out, true
}

var mappers = map[string]func(raw) (mapped, bool){"posthog": posthog, "mixpanel": mixpanel, "amplitude": amplitude}

var eventSources = map[string]string{"posthog": "PostHog", "mixpanel": "Mixpanel", "amplitude": "Amplitude"}

// guess says which tool a record came from, when the person did not say
func guess(m raw) string {
	switch {
	case m["event_type"] != nil:
		return "amplitude"
	case m["event"] != nil && obj(m["properties"])["time"] != nil && m["timestamp"] == nil:
		return "mixpanel"
	case m["event"] != nil && m["timestamp"] != nil:
		return "posthog"
	}
	return ""
}

func deviceType(s string) string {
	l := strings.ToLower(s)
	switch {
	case l == "":
		return ""
	case strings.Contains(l, "ipad") || strings.Contains(l, "tablet") || strings.Contains(l, "tab "):
		return "Tablet"
	case strings.Contains(l, "phone") || strings.Contains(l, "mobile") || strings.Contains(l, "android") || l == "ios" || strings.Contains(l, "pixel") || strings.Contains(l, "galaxy"):
		return "Mobile"
	case strings.Contains(l, "desktop") || strings.Contains(l, "mac") || strings.Contains(l, "windows") || strings.Contains(l, "linux") || strings.Contains(l, "computer") || strings.Contains(l, "chromebook"):
		return "Desktop"
	}
	return ""
}

// event fills in the shared web fields and the id that makes re-imports harmless
func (x mapped) toEvent(source, job string, received int64) store.Event {
	if pageviews[x.event] {
		x.event = "$pageview"
	}
	props := map[string]any{}
	for k, v := range x.props {
		if k == "" || len(props) >= 200 {
			continue
		}
		props[k] = v
	}
	if x.url != "" {
		props["$current_url"] = x.url
		if u, err := url.Parse(x.url); err == nil {
			if _, set := props["$pathname"]; !set {
				props["$pathname"] = u.Path
			}
		}
	}
	if x.referrer != "" {
		props["$referrer"] = x.referrer
	}
	props["$imported_from"] = source
	id := x.sourceID
	if id == "" {
		// no id in the source: the same row always gives the same id
		b, _ := json.Marshal([]any{x.event, x.ts, x.user, x.device, x.props})
		h := sha256.Sum256(b)
		id = hex.EncodeToString(h[:])
	}
	ref, ch, us, um, uc := capture.Source(x.url, x.referrer, x.event == "$pageview")
	cc := strings.ToUpper(x.country)
	if len(cc) != 2 {
		cc = ""
	}
	mode := "consent_free"
	if x.user != "" {
		mode = "identified"
	}
	return store.Event{
		ID: uuid.NewSHA1(importNS, []byte(source+"|"+id)).String(), Event: x.event, Timestamp: x.ts, ClientTimestamp: x.ts, ReceivedAt: received, TsStatus: "imported",
		DeviceID: x.device, UserID: x.user, SessionID: x.session, TrackingMode: mode, AccountIDs: map[string]string{}, Properties: props,
		CountryCode: cc, RegionCode: x.region, City: x.city, Browser: x.browser, OS: x.os, DeviceType: deviceType(x.device_),
		ReferrerDomain: ref, Channel: ch, UTMSource: us, UTMMedium: um, UTMCampaign: uc,
		Lib: "import:" + source, LibVersion: job,
	}
}

/* ── the job ─────────────────────────────────────────── */

type eventJob struct {
	ID, Source, Path string
	Scope            store.Scope
	Cutover          time.Time // events on or after are left out; zero keeps everything
}

type result struct {
	rows, skipped, duplicates, late int
	from, to                        time.Time
}

const chunk = 5000

// sessions gives visits to rows that have none: a new one after 30 minutes without activity
func sessions(rows []store.Event) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].DeviceID != rows[j].DeviceID {
			return rows[i].DeviceID < rows[j].DeviceID
		}
		return rows[i].Timestamp < rows[j].Timestamp
	})
	var dev string
	var last int64
	var sid string
	for i := range rows {
		if rows[i].SessionID != "" {
			continue
		}
		if rows[i].DeviceID != dev || rows[i].Timestamp-last > 30*60*1000 {
			sid = uuid.NewSHA1(importNS, []byte(fmt.Sprintf("s|%s|%d", rows[i].DeviceID, rows[i].Timestamp))).String()
		}
		dev, last = rows[i].DeviceID, rows[i].Timestamp
		rows[i].SessionID = sid
	}
}

// runEvents reads the file, maps and stores it in chunks; progress goes to onProgress
func runEvents(ctx context.Context, st store.EventImporter, j eventJob, onProgress func(result)) (result, error) {
	var res result
	source := j.Source
	var buf []store.Event
	received := time.Now().UnixMilli()
	flush := func() error {
		if len(buf) == 0 {
			return nil
		}
		ids := make([]string, len(buf))
		for i, e := range buf {
			ids[i] = e.ID
		}
		have, err := st.HasIDs(ctx, j.Scope, ids, time.Time{})
		if err != nil {
			return err
		}
		keep := buf[:0]
		seen := map[string]bool{}
		for _, e := range buf {
			if have[e.ID] || seen[e.ID] {
				res.duplicates++
				continue
			}
			seen[e.ID] = true
			keep = append(keep, e)
		}
		sessions(keep)
		if len(keep) > 0 {
			if _, err := st.Append(ctx, uuid.NewString(), j.Scope, keep); err != nil {
				return err
			}
			res.rows += len(keep)
		}
		buf = buf[:0]
		if onProgress != nil {
			onProgress(res)
		}
		return nil
	}
	skipped, err := records(j.Path, func(m raw) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if source == "" {
			if source = guess(m); source == "" {
				res.skipped++
				return nil
			}
		}
		x, ok := mappers[source](m)
		if !ok {
			res.skipped++
			return nil
		}
		t := time.UnixMilli(x.ts).UTC()
		if !j.Cutover.IsZero() && !t.Before(j.Cutover) {
			res.late++
			return nil
		}
		if res.from.IsZero() || t.Before(res.from) {
			res.from = t
		}
		if t.After(res.to) {
			res.to = t
		}
		buf = append(buf, x.toEvent(source, j.ID, received))
		if len(buf) >= chunk {
			return flush()
		}
		return nil
	})
	res.skipped += skipped
	if err != nil {
		return res, err
	}
	if err := flush(); err != nil {
		return res, err
	}
	if source == "" {
		return res, errors.New("no events were found in this file")
	}
	return res, nil
}

func logErr(job string, err error) {
	slog.Error("import failed", "import", job, "err", err)
}
