// Package errors is error tracking (PRD 14): Sentry SDKs send to us by changing only their DSN.
//
//	capture   /api/{project}/envelope/ and /store/ read the envelope, keep event items, skip and count
//	          the rest (transactions, spans, replays, check-ins), and store the batch before answering
//	group     client fingerprint, else in-app frames, else all frames, else type + parameterised
//	          message; every event carries a set of hashes so an issue never splits
//	issues    one state per environment: unresolved (new, ongoing, regressed), resolved (now, in the
//	          next release, in release X) or muted; a returning bug reopens as regressed by the rules
//	bursts    identical events in one batch are stored as one row with an occurrence count
package errors

import (
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/scrub"
	"strings"
	"time"
)

// Frame is one stack frame after normalisation.
type Frame struct {
	Function  string   `json:"function,omitempty"`
	Module    string   `json:"module,omitempty"`
	File      string   `json:"filename,omitempty"`
	AbsPath   string   `json:"abs_path,omitempty"`
	Line      int      `json:"lineno,omitempty"`
	Column    int      `json:"colno,omitempty"`
	InApp     bool     `json:"in_app"`
	Mapped    bool     `json:"mapped,omitempty"`    // rewritten from a source map
	Generated string   `json:"generated,omitempty"` // the minified position it came from
	Context   string   `json:"context_line,omitempty"`
	Pre       []string `json:"pre_context,omitempty"`
	Post      []string `json:"post_context,omitempty"`
}

// Exception is one link of the cause chain, innermost last, as Sentry sends them.
type Exception struct {
	Type    string  `json:"type"`
	Value   string  `json:"value"`
	Module  string  `json:"module,omitempty"`
	Handled *bool   `json:"handled,omitempty"`
	Frames  []Frame `json:"frames"`
}

// Event is an error event as the worker stores it.
type Event struct {
	ID          string            `json:"event_id"`
	Timestamp   int64             `json:"timestamp"` // ms
	ReceivedAt  int64             `json:"received_at"`
	Level       string            `json:"level"`
	Platform    string            `json:"platform"`
	Message     string            `json:"message"`
	Exceptions  []Exception       `json:"exceptions"`
	Fingerprint []string          `json:"fingerprint,omitempty"`
	Release     string            `json:"release"`
	Environment string            `json:"environment"`
	ServerName  string            `json:"server_name,omitempty"`
	Transaction string            `json:"transaction,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
	User        map[string]any    `json:"user,omitempty"`
	Request     map[string]any    `json:"request,omitempty"`
	Contexts    map[string]any    `json:"contexts,omitempty"`
	Breadcrumbs []map[string]any  `json:"breadcrumbs,omitempty"`
	SDK         map[string]any    `json:"sdk,omitempty"`
	TraceID     string            `json:"trace_id,omitempty"`
	SpanID      string            `json:"span_id,omitempty"`
	Handled     *bool             `json:"handled,omitempty"`
	DebugIDs    map[string]string `json:"debug_ids,omitempty"`    // minified file URL → Debug ID, from debug_meta
	MapsMissing []string          `json:"maps_missing,omitempty"` // files we had no map for
	DeviceID    string            `json:"device_id,omitempty"`    // the cookieless visitor hash, set at intake
}

/* ── reading a Sentry event payload (develop.sentry.dev event payloads) ── */

type rawFrames struct {
	Frames []Frame `json:"frames"`
}

type rawException struct {
	Type       string     `json:"type"`
	Value      string     `json:"value"`
	Module     string     `json:"module"`
	Stacktrace *rawFrames `json:"stacktrace"`
	Mechanism  *struct {
		Handled *bool `json:"handled"`
	} `json:"mechanism"`
}

type rawEvent struct {
	EventID   string          `json:"event_id"`
	Timestamp json.RawMessage `json:"timestamp"`
	Level     string          `json:"level"`
	Platform  string          `json:"platform"`
	Message   json.RawMessage `json:"message"`
	LogEntry  *struct {
		Message   string `json:"message"`
		Formatted string `json:"formatted"`
	} `json:"logentry"`
	Exception  json.RawMessage `json:"exception"`
	Stacktrace *rawFrames      `json:"stacktrace"`
	Threads    *struct {
		Values []struct {
			Crashed    bool       `json:"crashed"`
			Current    bool       `json:"current"`
			Stacktrace *rawFrames `json:"stacktrace"`
		} `json:"values"`
	} `json:"threads"`
	Fingerprint []string        `json:"fingerprint"`
	Release     string          `json:"release"`
	Environment string          `json:"environment"`
	ServerName  string          `json:"server_name"`
	Transaction string          `json:"transaction"`
	Tags        json.RawMessage `json:"tags"`
	User        map[string]any  `json:"user"`
	Request     map[string]any  `json:"request"`
	Contexts    map[string]any  `json:"contexts"`
	Breadcrumbs json.RawMessage `json:"breadcrumbs"`
	SDK         map[string]any  `json:"sdk"`
	DebugMeta   *struct {
		Images []struct {
			Type     string `json:"type"`
			CodeFile string `json:"code_file"`
			DebugID  string `json:"debug_id"`
		} `json:"images"`
	} `json:"debug_meta"`
}

// Parse turns one Sentry event JSON into our event. received is when it arrived (ms).
func Parse(b []byte, received int64) (Event, error) {
	var r rawEvent
	if err := json.Unmarshal(b, &r); err != nil {
		return Event{}, fmt.Errorf("the event is not JSON: %w", err)
	}
	e := Event{ID: normaliseID(r.EventID), ReceivedAt: received, Level: strings.ToLower(r.Level), Platform: r.Platform,
		Fingerprint: r.Fingerprint, Release: trim(r.Release, 200), Environment: trim(r.Environment, 64), ServerName: r.ServerName,
		Transaction: trim(r.Transaction, 300), User: r.User, Request: r.Request, Contexts: r.Contexts, SDK: r.SDK}
	if e.Level == "" {
		e.Level = "error"
	}
	if e.Environment == "" {
		e.Environment = "production"
	}
	e.Timestamp = parseTS(r.Timestamp, received)

	// message: a string, or {"formatted": ..., "message": ...}, or logentry
	var msg string
	if len(r.Message) > 0 {
		if json.Unmarshal(r.Message, &msg) != nil {
			var m struct{ Formatted, Message string }
			json.Unmarshal(r.Message, &m)
			msg = first(m.Formatted, m.Message)
		}
	}
	if msg == "" && r.LogEntry != nil {
		msg = first(r.LogEntry.Formatted, r.LogEntry.Message)
	}
	e.Message = trim(msg, 8192)

	// exceptions: {"values": [...]} or a bare list
	var exs []rawException
	if len(r.Exception) > 0 {
		var wrapped struct {
			Values []rawException `json:"values"`
		}
		if json.Unmarshal(r.Exception, &wrapped) == nil && wrapped.Values != nil {
			exs = wrapped.Values
		} else {
			json.Unmarshal(r.Exception, &exs)
		}
	}
	for _, x := range exs {
		ex := Exception{Type: trim(x.Type, 200), Value: trim(x.Value, 8192), Module: x.Module}
		if x.Stacktrace != nil {
			ex.Frames = capFrames(x.Stacktrace.Frames)
		}
		if x.Mechanism != nil && x.Mechanism.Handled != nil {
			ex.Handled = x.Mechanism.Handled
			e.Handled = x.Mechanism.Handled
		}
		e.Exceptions = append(e.Exceptions, ex)
	}
	// a message event can carry a stack on its own, or on the crashed thread
	if len(e.Exceptions) == 0 {
		var frames []Frame
		if r.Stacktrace != nil {
			frames = r.Stacktrace.Frames
		} else if r.Threads != nil {
			for _, t := range r.Threads.Values {
				if (t.Crashed || t.Current) && t.Stacktrace != nil {
					frames = t.Stacktrace.Frames
					break
				}
			}
		}
		if len(frames) > 0 {
			e.Exceptions = []Exception{{Frames: capFrames(frames)}}
		}
	}

	// tags: {"k": "v"} or [["k", "v"], ...]
	e.Tags = map[string]string{}
	if len(r.Tags) > 0 {
		var m map[string]any
		if json.Unmarshal(r.Tags, &m) == nil {
			for k, v := range m {
				e.Tags[trim(k, 64)] = trim(fmt.Sprint(v), 200)
			}
		} else {
			var pairs [][]any
			json.Unmarshal(r.Tags, &pairs)
			for _, p := range pairs {
				if len(p) == 2 {
					e.Tags[trim(fmt.Sprint(p[0]), 64)] = trim(fmt.Sprint(p[1]), 200)
				}
			}
		}
	}
	// breadcrumbs: {"values": [...]} or a list; the last 100
	if len(r.Breadcrumbs) > 0 {
		var wrapped struct {
			Values []map[string]any `json:"values"`
		}
		if json.Unmarshal(r.Breadcrumbs, &wrapped) == nil && wrapped.Values != nil {
			e.Breadcrumbs = wrapped.Values
		} else {
			json.Unmarshal(r.Breadcrumbs, &e.Breadcrumbs)
		}
		if len(e.Breadcrumbs) > 100 {
			e.Breadcrumbs = e.Breadcrumbs[len(e.Breadcrumbs)-100:]
		}
	}
	if r.DebugMeta != nil {
		for _, im := range r.DebugMeta.Images {
			if im.Type == "sourcemap" && im.CodeFile != "" && im.DebugID != "" {
				if e.DebugIDs == nil {
					e.DebugIDs = map[string]string{}
				}
				e.DebugIDs[im.CodeFile] = strings.ToLower(im.DebugID)
			}
		}
	}
	if tr, ok := e.Contexts["trace"].(map[string]any); ok {
		e.TraceID, _ = tr["trace_id"].(string)
		e.SpanID, _ = tr["span_id"].(string)
	}
	// the IP never reaches storage (section 8 rule); Sentry SDKs may send {{auto}} or a real one
	if e.User != nil {
		delete(e.User, "ip_address")
	}
	if e.Request != nil {
		if env, ok := e.Request["env"].(map[string]any); ok {
			delete(env, "REMOTE_ADDR")
		}
		if h, ok := e.Request["headers"].(map[string]any); ok {
			for k := range h {
				lk := strings.ToLower(k)
				if lk == "cookie" || lk == "authorization" || lk == "x-forwarded-for" || lk == "x-real-ip" {
					delete(h, k)
				}
			}
		}
		delete(e.Request, "cookies")
	}
	if len(e.Exceptions) == 0 && e.Message == "" {
		return e, fmt.Errorf("the event has no exception and no message")
	}
	return e, nil
}

func capFrames(f []Frame) []Frame {
	// keep the 50 frames nearest the crash, like Sentry's own trimming
	if len(f) > 250 {
		f = append(append([]Frame{}, f[:50]...), f[len(f)-200:]...)
	}
	return f
}

func parseTS(raw json.RawMessage, fallback int64) int64 {
	if len(raw) == 0 {
		return fallback
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		ms := int64(f * 1000)
		return clampTS(ms, fallback)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05"} {
			if t, err := time.Parse(l, s); err == nil {
				return clampTS(t.UnixMilli(), fallback)
			}
		}
	}
	return fallback
}

// a clock more than 10 minutes ahead is clamped to arrival, as for analytics (PRD 6.3.4)
func clampTS(ts, received int64) int64 {
	if ts > received+10*60*1000 || ts < time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli() {
		return received
	}
	return ts
}

func normaliseID(id string) string {
	id = strings.ToLower(strings.ReplaceAll(id, "-", ""))
	if len(id) != 32 {
		return ""
	}
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
}

func trim(s string, n int) string {
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "")
	}
	return s
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// Scrub takes secrets out of an event before it is stored or grouped (security PRD 3.4): values
// under keys that name a secret become [Filtered], and tokens, keys and card numbers are masked
// wherever they appear, so any Sentry SDK is covered, not only ours.
func (e *Event) Scrub() {
	e.Message = scrub.Value(e.Message)
	e.Transaction = scrub.URL(e.Transaction)
	for i := range e.Exceptions {
		x := &e.Exceptions[i]
		x.Value = scrub.Value(x.Value)
		for j := range x.Frames {
			f := &x.Frames[j]
			f.Context = scrub.Value(f.Context)
			for k := range f.Pre {
				f.Pre[k] = scrub.Value(f.Pre[k])
			}
			for k := range f.Post {
				f.Post[k] = scrub.Value(f.Post[k])
			}
		}
	}
	scrub.Strings(e.Tags)
	if u, ok := e.Request["url"].(string); ok {
		e.Request["url"] = scrub.URL(u)
	}
	if q, ok := e.Request["query_string"].(string); ok {
		e.Request["query_string"] = strings.TrimPrefix(scrub.URL("/?"+q), "/?")
	}
	scrub.Any(map[string]any(e.Request))
	scrub.Any(map[string]any(e.Contexts))
	for _, b := range e.Breadcrumbs {
		if u, ok := b["data"].(map[string]any); ok {
			if href, ok := u["url"].(string); ok {
				u["url"] = scrub.URL(href)
			}
		}
		scrub.Any(map[string]any(b))
	}
	if e.User != nil {
		for k, v := range e.User {
			if scrub.SecretKey(k) && v != nil {
				e.User[k] = scrub.Filtered
			}
		}
	}
}
