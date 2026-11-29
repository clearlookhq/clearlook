package capture

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

/* ── switch by changing one URL (go-to-market PRD 7.2, M-5 and M-6) ──────────
 * posthog-js and Plausible's script post to these as if Clearlook were the old
 * tool. Each request is translated into a Clearlook batch and goes through the
 * same validation, enrichment and storage as /v1/b; only the reply is shaped
 * the way the old tool's client expects.
 * ───────────────────────────────────────────────────────────────────────── */

// RegisterCompat mounts the PostHog and Plausible endpoints.
func (h *Handler) RegisterCompat(mux *http.ServeMux) {
	for _, p := range []string{"/e/", "/capture/", "/batch/", "/i/v0/e/"} {
		mux.HandleFunc("POST "+p, h.posthog)
		mux.HandleFunc("OPTIONS "+p, h.preflight)
	}
	// feature flags: the project's real flags, in PostHog's shapes (feature flags PRD FX-5); none
	// when the key is unknown, so an app that asks never breaks
	for _, p := range []string{"/decide/", "/flags/"} {
		mux.HandleFunc(p, h.posthogFlags)
	}
	mux.HandleFunc("GET /array/{token}/config", func(w http.ResponseWriter, r *http.Request) {
		cors(w, r)
		writeJSON(w, 200, posthogConfig(r.PathValue("token")))
	})
	mux.HandleFunc("GET /array/{token}/config.js", func(w http.ResponseWriter, r *http.Request) {
		cors(w, r)
		w.Header().Set("Content-Type", "application/javascript")
		io.WriteString(w, "")
	})
	// the PostHog snippet and posthog-js load their library and extensions from api_host: send them
	// to PostHog's own copies (CORS on the redirect, or the browser drops it)
	assets := func(w http.ResponseWriter, r *http.Request) {
		f := r.PathValue("file")
		if !strings.HasSuffix(f, ".js") || strings.ContainsAny(f, "/\\") {
			http.NotFound(w, r)
			return
		}
		cors(w, r)
		p := "/static/" + f
		if v := r.PathValue("ver"); v != "" {
			p = "/static/" + url.PathEscape(v) + "/" + f
		}
		http.Redirect(w, r, "https://us-assets.i.posthog.com"+p+map[bool]string{true: "?" + r.URL.RawQuery, false: ""}[r.URL.RawQuery != ""], http.StatusFound)
	}
	mux.HandleFunc("GET /static/{file}", assets)
	mux.HandleFunc("GET /static/{ver}/{file}", assets)
	mux.HandleFunc("POST /api/event", h.plausible)
	mux.HandleFunc("OPTIONS /api/event", h.preflight)
}

func posthogConfig(token string) map[string]any {
	return map[string]any{
		"token": token, "supportedCompression": []string{"gzip-js"}, "sessionRecording": false, "heatmaps": false,
		"surveys": false, "autocapture_opt_out": true, "capturePerformance": false, "autocaptureExceptions": false,
		"isAuthenticated": false, "siteApps": []any{}, "toolbarParams": map[string]any{}, "config": map[string]any{"enable_collect_everything": false},
		"featureFlags": map[string]any{}, "featureFlagPayloads": map[string]any{}, "flags": map[string]any{}, "errorsWhileComputingFlags": false,
		"elementsChainAsString": true, "defaultIdentifiedOnly": true,
	}
}

// FlagAsk is who a PostHog SDK asks flags for; FlagAnswer is one flag's answer. The server sets
// Handler.Flags to the feature flags store (capture doesn't depend on it).
type FlagAsk struct {
	DeviceID, UserID, AccountID string
	Properties                  map[string]map[string]any
}

type FlagAnswer struct {
	Key, Variant, Reason, Kind string
	On                         bool
	Payload                    json.RawMessage
	Version                    int
}

// posthogFlags answers /decide/ and /flags/ from the project's flags: featureFlags and
// featureFlagPayloads (decide v1 to v3) and flags (v4, with the variant, the reason and the payload)
func (h *Handler) posthogFlags(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	if r.Method == http.MethodOptions {
		h.preflight(w, r)
		return
	}
	var in struct {
		Token            string                    `json:"token"`
		APIKey           string                    `json:"api_key"`
		DistinctID       any                       `json:"distinct_id"`
		PersonProperties map[string]any            `json:"person_properties"`
		Groups           map[string]any            `json:"groups"`
		GroupProperties  map[string]map[string]any `json:"group_properties"`
	}
	if r.Method == http.MethodPost {
		if raw, err := posthogBody(w, r); err == nil {
			json.Unmarshal(raw, &in)
		}
	}
	key := first(in.Token, in.APIKey, r.URL.Query().Get("token"), r.URL.Query().Get("api_key"))
	out := posthogConfig(key)
	if h.Flags == nil || key == "" {
		writeJSON(w, 200, out)
		return
	}
	info, err := h.lookup(r.Context(), key)
	if err != nil || info == nil {
		writeJSON(w, 200, out)
		return
	}
	if code, _ := h.gate(r, info); code != "" {
		writeJSON(w, 200, out)
		return
	}
	// PostHog's distinct_id is the person (signed in) or the device; $device_id, when sent, buckets
	// the same before and after sign-in, as Clearlook's own script does
	distinct := str(in.DistinctID)
	device := first(str(in.PersonProperties["$device_id"]), distinct)
	ask := FlagAsk{DeviceID: device, UserID: distinct, Properties: map[string]map[string]any{"person": in.PersonProperties, "account": {}}}
	for t, k := range in.Groups {
		if ask.AccountID == "" {
			ask.AccountID = str(k)
			ask.Properties["account"] = in.GroupProperties[t]
		}
	}
	answers := h.Flags(r.Context(), info.ProjectID, ask)
	ff, payloads, v4 := map[string]any{}, map[string]any{}, map[string]any{}
	for _, a := range answers {
		var val any = a.On
		if a.On && a.Kind == "multivariate" {
			val = a.Variant
		}
		ff[a.Key] = val
		var payload any
		if a.On && len(a.Payload) > 0 {
			payloads[a.Key] = string(a.Payload) // PostHog sends payloads as JSON strings
			payload = string(a.Payload)
		}
		var variant any
		if a.On && a.Kind == "multivariate" {
			variant = a.Variant
		}
		v4[a.Key] = map[string]any{"key": a.Key, "enabled": a.On, "variant": variant,
			"reason":   map[string]any{"code": strings.ToLower(a.Reason), "description": a.Reason},
			"metadata": map[string]any{"version": a.Version, "payload": payload}}
	}
	out["featureFlags"], out["featureFlagPayloads"], out["flags"] = ff, payloads, v4
	writeJSON(w, 200, out)
}

// run sends a translated batch through ingest and hands back its status and reply.
func (h *Handler) run(r *http.Request, b batch, info *keyInfo) (int, []byte) {
	rec := httptest.NewRecorder()
	h.ingest(rec, r, b, info, time.Now().UnixMilli())
	return rec.Code, rec.Body.Bytes()
}

/* ── PostHog ── */

type phEvent struct {
	Event      string         `json:"event"`
	UUID       string         `json:"uuid"`
	Timestamp  string         `json:"timestamp"`
	Offset     *int64         `json:"offset"`
	DistinctID any            `json:"distinct_id"`
	Token      string         `json:"token"`
	APIKey     string         `json:"api_key"`
	Properties map[string]any `json:"properties"`
	Set        map[string]any `json:"$set"`
}

// PostHog's own $ events that have a Clearlook twin; every other $ event (flag calls, opt-ins,
// snapshots) is PostHog bookkeeping and is left out
var posthogEvents = set("$pageview", "$pageleave", "$identify", "$groupidentify", "$autocapture", "$rageclick", "$exception", "$web_vitals", "$screen")

// the $ properties posthog-js sends that mean the same here; the rest (its own copy of the browser,
// the raw user agent, insert ids) is worked out on our side or not kept
var posthogProps = set("$current_url", "$pathname", "$host", "$referrer", "$title", "$screen_width", "$screen_height",
	"$viewport_width", "$viewport_height", "$set", "$set_once", "$groups", "$group_type", "$group_key", "$group_set", "$revenue", "$currency")

// posthogBody reads a PostHog request body as PostHog SDKs send it: a form's data=, gzip (said or
// not), base64 or plain JSON
func posthogBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bodyBytes))
	if err != nil {
		return nil, errors.New("the body is over 5 MB")
	}
	q := r.URL.Query()
	ct := r.Header.Get("Content-Type")
	// form posts: data=<json or base64 json>
	if strings.HasPrefix(ct, "application/x-www-form-urlencoded") || bytes.HasPrefix(raw, []byte("data=")) {
		v, err := url.ParseQuery(string(raw))
		if err != nil {
			return nil, errors.New("unreadable form body")
		}
		raw = []byte(v.Get("data"))
		if c := v.Get("compression"); c != "" && q.Get("compression") == "" {
			q.Set("compression", c)
		}
	}
	switch c := q.Get("compression"); {
	// newer posthog-js gzips without saying so in the address: the body's own first bytes tell
	case c == "gzip-js" || c == "gzip" || strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") || bytes.HasPrefix(raw, []byte{0x1f, 0x8b}):
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, errors.New("the body is not valid gzip")
		}
		if raw, err = io.ReadAll(io.LimitReader(gz, bodyBytes*4)); err != nil {
			return nil, errors.New("the body is not valid gzip")
		}
	case c == "lz64":
		return nil, errors.New("lz64 compression is not supported; use posthog-js 1.100 or later (gzip)")
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] != '{' && raw[0] != '[' {
		if d, err := base64.StdEncoding.DecodeString(string(raw)); err == nil {
			raw = d
		}
	}
	return raw, nil
}

func readPosthog(w http.ResponseWriter, r *http.Request) ([]phEvent, string, error) {
	raw, err := posthogBody(w, r)
	if err != nil {
		return nil, "", err
	}
	q := r.URL.Query()
	var evs []phEvent
	var key string
	switch {
	case len(raw) > 0 && raw[0] == '[':
		if err := json.Unmarshal(raw, &evs); err != nil {
			return nil, "", errors.New("the body is not valid JSON")
		}
	default:
		var one struct {
			phEvent
			Batch  []phEvent `json:"batch"`
			APIKey string    `json:"api_key"`
			SentAt string    `json:"sent_at"`
		}
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, "", errors.New("the body is not valid JSON")
		}
		key = one.APIKey
		if one.Batch != nil {
			evs = one.Batch
		} else {
			evs = []phEvent{one.phEvent}
		}
	}
	if key == "" {
		key = q.Get("token")
	}
	return evs, key, nil
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case nil:
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// fromPosthog turns one posthog-js event into a Clearlook event; ok is false for PostHog's own
// bookkeeping events.
func fromPosthog(e phEvent, now time.Time) (incoming, string, bool) {
	p := e.Properties
	if p == nil {
		p = map[string]any{}
	}
	key := first(e.Token, e.APIKey, str(p["token"]))
	name := e.Event
	if strings.HasPrefix(name, "$") && !posthogEvents[name] {
		return incoming{}, key, false
	}
	distinct := first(str(e.DistinctID), str(p["distinct_id"]))
	in := incoming{ID: e.UUID, Event: name, Timestamp: e.Timestamp, SessionID: str(p["$session_id"]), DeviceID: first(str(p["$device_id"]), distinct)}
	if !uuidRe.MatchString(in.ID) {
		in.ID = uuid.Must(uuid.NewV7()).String()
	}
	if e.Offset != nil {
		in.Timestamp = now.Add(-time.Duration(*e.Offset) * time.Millisecond).UTC().Format(time.RFC3339Nano)
	}
	// a person: identify names them; after that, posthog-js marks every event "identified"
	if name == "$identify" {
		if anon := str(p["$anon_distinct_id"]); anon != "" {
			in.DeviceID = first(str(p["$device_id"]), anon)
		}
		in.UserID = &distinct
	} else if str(p["$user_state"]) == "identified" && distinct != "" && distinct != in.DeviceID {
		in.UserID = &distinct
	}
	props := map[string]any{}
	for k, v := range p {
		switch {
		case k == "$referrer" && (v == "$direct" || v == ""):
			// PostHog's marker for "no referrer"
		case posthogProps[k]:
			props[k] = v
		case strings.HasPrefix(k, "$"), k == "token", k == "distinct_id":
		default:
			props[k] = v
		}
	}
	if e.Set != nil && props["$set"] == nil {
		props["$set"] = e.Set
	}
	if g, ok := p["$groups"].(map[string]any); ok {
		in.Groups = map[string]string{}
		for k, v := range g {
			in.Groups[k] = str(v)
		}
		delete(props, "$groups")
	}
	in.Properties, _ = json.Marshal(props)
	return in, key, true
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func (h *Handler) posthog(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	if h.QueueBound > 0 && h.Queue.Depth() >= h.QueueBound {
		problem(w, 429, "rate_limited", "The ingest queue is full.", 5)
		return
	}
	evs, key, err := readPosthog(w, r)
	if err != nil {
		problem(w, 400, "invalid_body", err.Error(), 0)
		return
	}
	if len(evs) > eventsPerBatch {
		problem(w, 413, "payload_too_large", "Send at most 1000 events per batch.", 0)
		return
	}
	now := time.Now()
	b := batch{Events: []incoming{}}
	for _, e := range evs {
		in, k, ok := fromPosthog(e, now)
		if key == "" {
			key = k
		}
		if ok {
			b.Events = append(b.Events, in)
			if b.Lib == nil {
				b.Lib = &struct{ Name, Version string }{"posthog-js", str(e.Properties["$lib_version"])}
			}
		}
	}
	key = first(keyFrom(r, ""), key)
	if key == "" {
		problem(w, 401, "invalid_key", "Set your Clearlook write key (pk_…) as the PostHog project token.", 0)
		return
	}
	info, err := h.lookup(r.Context(), key)
	if err != nil {
		problem(w, 503, "unavailable", "Key lookup is unavailable. Retry shortly.", 5)
		return
	}
	if info == nil {
		problem(w, 401, "invalid_key", "This write key is unknown or revoked. Use your Clearlook write key as the PostHog project token.", 0)
		return
	}
	if code, msg := h.gate(r, info); code != "" {
		problem(w, 403, code, msg, 0)
		return
	}
	if len(b.Events) == 0 {
		writeJSON(w, 200, map[string]any{"status": 1})
		return
	}
	code, body := h.run(r, b, info)
	if code != 200 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		w.Write(body)
		return
	}
	writeJSON(w, 200, map[string]any{"status": 1})
}

/* ── Plausible ── */

type plEvent struct {
	Name, N         string
	URL, U          string
	Domain, D       string
	Referrer, R     string
	Props, P        any
	Revenue, Dollar any
}

func (e *plEvent) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	s := func(k string) string {
		var x string
		json.Unmarshal(m[k], &x)
		return x
	}
	a := func(k string) any {
		var x any
		json.Unmarshal(m[k], &x)
		return x
	}
	e.Name, e.N, e.URL, e.U, e.Domain, e.D, e.Referrer, e.R = s("name"), s("n"), s("url"), s("u"), s("domain"), s("d"), s("referrer"), s("r")
	e.Props, e.P, e.Revenue, e.Dollar = a("props"), a("p"), a("revenue"), a("$")
	return nil
}

// projectForDomain: the one project whose site address is this domain (www. ignored). Two teams
// claiming the same domain is ambiguous: nothing is picked, and the key route must be used.
func (h *Handler) projectForDomain(ctx context.Context, domain string) (*keyInfo, error) {
	d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "www.")
	if d == "" {
		return nil, nil
	}
	rows, err := h.Meta.DB().QueryContext(ctx, `SELECT p.id, p.tracking_mode_default FROM projects p JOIN organisations o ON o.id = p.organisation_id
		WHERE o.suspended_at IS NULL AND lower(json_extract(p.settings, '$.site_url')) IN (?, ?, ?, ?) LIMIT 2`,
		"https://"+d, "http://"+d, "https://www."+d, "http://www."+d)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []keyInfo
	for rows.Next() {
		var k keyInfo
		if err := rows.Scan(&k.ProjectID, &k.Mode); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	if len(out) != 1 {
		return nil, rows.Err()
	}
	return &out[0], nil
}

func (h *Handler) plausible(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	plain := func(code int, msg string) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(code)
		io.WriteString(w, msg)
	}
	if h.QueueBound > 0 && h.Queue.Depth() >= h.QueueBound {
		w.Header().Set("Retry-After", "5")
		plain(429, "the ingest queue is full")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		plain(413, "the body is over 64 KB")
		return
	}
	var e plEvent
	if err := json.Unmarshal(raw, &e); err != nil {
		plain(400, "the body is not valid JSON")
		return
	}
	name, page, domain, ref := first(e.Name, e.N), first(e.URL, e.U), first(e.Domain, e.D), first(e.Referrer, e.R)
	if name == "" || page == "" {
		plain(400, "name and url are required")
		return
	}
	if domain == "" {
		if u, err := url.Parse(page); err == nil {
			domain = u.Hostname()
		}
	}
	// the key (data-api="…/api/event?key=pk_…") wins; otherwise the site's domain, as Plausible does
	var info *keyInfo
	if k := keyFrom(r, ""); k != "" {
		if info, err = h.lookup(r.Context(), k); err == nil && info == nil {
			plain(401, "this write key is unknown or revoked")
			return
		}
	} else {
		// "a.com,b.com" sends to several sites; the first one Clearlook knows takes it
		for _, d := range strings.Split(domain, ",") {
			if info, err = h.projectForDomain(r.Context(), d); info != nil || err != nil {
				break
			}
		}
		if err == nil && info == nil {
			plain(404, "no Clearlook site has the domain "+domain+"; add ?key=<your write key> to the endpoint")
			return
		}
	}
	if err != nil {
		w.Header().Set("Retry-After", "5")
		plain(503, "unavailable, retry shortly")
		return
	}

	props := map[string]any{"$current_url": page}
	if ref != "" {
		props["$referrer"] = ref
	}
	pp := e.Props
	if pp == nil {
		pp = e.P
	}
	if s, ok := pp.(string); ok { // the script sends props as a JSON string
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) == nil {
			pp = m
		}
	}
	if m, ok := pp.(map[string]any); ok {
		for k, v := range m {
			props[strings.TrimLeft(k, "$")] = v
		}
	}
	rev := e.Revenue
	if rev == nil {
		rev = e.Dollar
	}
	if s, ok := rev.(string); ok {
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) == nil {
			rev = m
		}
	}
	if m, ok := rev.(map[string]any); ok {
		if a, err := strconv.ParseFloat(str(m["amount"]), 64); err == nil {
			props["$revenue"] = a
			if c := str(m["currency"]); c != "" {
				props["$currency"] = strings.ToUpper(c)
			}
		}
	}
	// the tracker's engagement ping (scroll depth, time on page) has no Clearlook twin yet
	if name == "engagement" {
		plain(202, "ok")
		return
	}
	ev := name
	if strings.EqualFold(name, "pageview") {
		ev = "$pageview"
	} else {
		ev = strings.TrimLeft(name, "$")
	}
	pj, _ := json.Marshal(props)
	b := batch{Events: []incoming{{ID: uuid.Must(uuid.NewV7()).String(), Event: ev, Properties: pj}}, Lib: &struct{ Name, Version string }{"plausible", ""}}
	// Plausible counts without cookies or ids: always the cookieless path, whatever the project's default
	pi := *info
	pi.Mode = "consent_free"
	code, body := h.run(r, b, &pi)
	if code != 200 {
		var p struct{ Message string }
		json.Unmarshal(body, &p)
		plain(code, first(p.Message, http.StatusText(code)))
		return
	}
	plain(202, "ok")
}
