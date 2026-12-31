// Package telemetry takes server logs and traces (go-to-market PRD 7.2, M-7): Vercel's log drains,
// and OpenTelemetry over HTTP (OTLP, JSON or protobuf) from Vercel's trace drains or any OTel SDK.
//
//	POST /v1/logs     Vercel log drain (JSON array or NDJSON) or OTLP logs
//	POST /v1/traces   OTLP traces
//
// Both take the project's write key (Authorization: Bearer pk_…, ?key= or x-clearlook-key), like
// every other way in. A drain made by the Vercel integration is also signed (x-vercel-signature,
// HMAC-SHA1 of the body with the drain's secret): when the project has a secret, a wrong signature
// is refused. Lines and spans count toward the monthly event limit. The client's IP address is never
// stored; logs are kept 14 days.
package telemetry

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/scrub"
	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"
)

const (
	maxBody    = 8 << 20  // as sent (often gzip)
	maxRaw     = 32 << 20 // unpacked
	maxRows    = 5000     // per request
	maxMessage = 8 << 10
	maxAttrs   = 4 << 10
	// KeepDays is how long logs and spans stay.
	KeepDays = 14
)

// Service stores what arrives in the events store.
type Service struct {
	Events *sql.DB
	// Project is the project a write key belongs to (0 = unknown, revoked or not from an allowed origin).
	Project func(r *http.Request, key string) (int64, error)
	// Secret is the drain signing secret the Vercel integration set for a project ("" = none).
	Secret func(ctx context.Context, pid int64) string
	Quota  *quota.Meter
	// Crawl is told of each request in a Vercel drain with its user agent and address, so AI crawler
	// visits can be counted and checked against the operators' published addresses. Neither is kept.
	Crawl func(ctx context.Context, pid int64, hits []Visit)
}

// Visit is one request's crawler details, passed on and forgotten
type Visit struct{ UA, IP, Path string }

// Log is one stored log line.
type Log struct {
	TS                                                time.Time
	Level, Source, Message, Method, Path              string
	Status                                            *int
	Host, RequestID, TraceID, SpanID, Deployment, Env string
	Service, Provider                                 string
	Attrs                                             map[string]string
}

// Span is one stored span.
type Span struct {
	TraceID, SpanID, ParentID, Name, Kind string
	TS                                    time.Time
	DurationMS                            float64
	OK                                    bool
	Status                                *int
	Path, Service                         string
	Attrs                                 map[string]string
}

func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/logs", s.logs)
	mux.HandleFunc("POST /v1/traces", s.traces)
	for _, p := range []string{"/v1/logs", "/v1/traces"} {
		mux.HandleFunc("OPTIONS "+p, func(w http.ResponseWriter, r *http.Request) {
			cors(w, r)
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Content-Encoding, X-Clearlook-Key")
			w.WriteHeader(204)
		})
	}
}

func cors(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" {
		w.Header().Set("Access-Control-Allow-Origin", o)
	}
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"code": code, "message": msg})
}

// read: the key, the project and the unpacked body, after the signature check. ok is false when it
// already answered.
func (s *Service) read(w http.ResponseWriter, r *http.Request) (pid int64, body []byte, ok bool) {
	cors(w, r)
	key := r.URL.Query().Get("key")
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		key = strings.TrimSpace(a[7:])
	}
	if k := r.Header.Get("X-Clearlook-Key"); k != "" {
		key = k
	}
	if key == "" {
		fail(w, 401, "invalid_key", "Send the project's write key as Authorization: Bearer pk_…")
		return 0, nil, false
	}
	pid, err := s.Project(r, key)
	if err != nil {
		w.Header().Set("Retry-After", "5")
		fail(w, 503, "unavailable", "Try again shortly.")
		return 0, nil, false
	}
	if pid == 0 {
		fail(w, 401, "invalid_key", "This write key is unknown or revoked.")
		return 0, nil, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		fail(w, 413, "payload_too_large", "Send at most 8 MB at a time.")
		return 0, nil, false
	}
	body = raw
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") || bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			fail(w, 400, "invalid_body", "The body is not valid gzip.")
			return 0, nil, false
		}
		if body, err = io.ReadAll(io.LimitReader(gz, maxRaw)); err != nil {
			fail(w, 400, "invalid_body", "The body is not valid gzip.")
			return 0, nil, false
		}
	}
	// a drain the integration made is signed; with a secret set, an unsigned or wrongly signed body
	// from Vercel is refused (over the bytes as sent, or unpacked)
	if s.Secret != nil {
		if secret := s.Secret(r.Context(), pid); secret != "" {
			sig := r.Header.Get("X-Vercel-Signature")
			fromVercel := strings.HasPrefix(r.UserAgent(), "VercelDrain") || sig != ""
			if fromVercel && !(Signed(raw, secret, sig) || Signed(body, secret, sig)) {
				fail(w, 403, "invalid_signature", "The drain signature doesn't match.")
				return 0, nil, false
			}
		}
	}
	if s.Quota != nil && s.Quota.Mode(r.Context(), pid, quota.Events) != quota.Store {
		w.Header().Set("Retry-After", "3600")
		fail(w, 429, "quota_exceeded", "This site's free event cap is reached for this month. "+quota.Upsell)
		return 0, nil, false
	}
	return pid, body, true
}

// Signed: sig is the hex HMAC-SHA1 of body with secret, as Vercel signs drains.
func Signed(body []byte, secret, sig string) bool {
	if sig == "" {
		return false
	}
	m := hmac.New(sha1.New, []byte(secret))
	m.Write(body)
	want := hex.EncodeToString(m.Sum(nil))
	return hmac.Equal([]byte(want), []byte(strings.ToLower(strings.TrimSpace(sig))))
}

func isProto(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Content-Type"), "protobuf")
}

func (s *Service) logs(w http.ResponseWriter, r *http.Request) {
	pid, body, ok := s.read(w, r)
	if !ok {
		return
	}
	var rows []Log
	var visits []Visit
	var err error
	switch t := bytes.TrimSpace(body); {
	case isProto(r):
		rows, err = otlpLogsProto(body)
	case len(t) > 0 && t[0] == '{' && bytes.Contains(t[:min(len(t), 64)], []byte("resourceLogs")):
		rows, err = otlpLogsJSON(t)
	default:
		rows, visits, err = vercelLogs(t)
	}
	if err != nil {
		fail(w, 400, "invalid_body", err.Error())
		return
	}
	if len(rows) > maxRows {
		rows = rows[:maxRows]
	}
	if err := s.storeLogs(r.Context(), pid, rows); err != nil {
		slog.Error("telemetry: store logs", "err", err)
		w.Header().Set("Retry-After", "5")
		fail(w, 503, "unavailable", "Try again shortly.")
		return
	}
	if s.Quota != nil {
		s.Quota.Add(r.Context(), pid, quota.Events, len(rows))
	}
	if s.Crawl != nil && len(visits) > 0 {
		s.Crawl(r.Context(), pid, visits)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{}`))
}

func (s *Service) traces(w http.ResponseWriter, r *http.Request) {
	pid, body, ok := s.read(w, r)
	if !ok {
		return
	}
	var rows []Span
	var err error
	if isProto(r) {
		rows, err = otlpSpansProto(body)
	} else {
		rows, err = otlpSpansJSON(bytes.TrimSpace(body))
	}
	if err != nil {
		fail(w, 400, "invalid_body", err.Error())
		return
	}
	if len(rows) > maxRows {
		rows = rows[:maxRows]
	}
	if err := s.storeSpans(r.Context(), pid, rows); err != nil {
		slog.Error("telemetry: store spans", "err", err)
		w.Header().Set("Retry-After", "5")
		fail(w, 503, "unavailable", "Try again shortly.")
		return
	}
	if s.Quota != nil {
		s.Quota.Add(r.Context(), pid, quota.Events, len(rows))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{}`))
}

/* ── Vercel's log drain format ── */

type vLog struct {
	ID           string `json:"id"`
	DeploymentID string `json:"deploymentId"`
	Source       string `json:"source"`
	Host         string `json:"host"`
	Timestamp    int64  `json:"timestamp"`
	ProjectID    string `json:"projectId"`
	Level        string `json:"level"`
	Message      string `json:"message"`
	Entrypoint   string `json:"entrypoint"`
	Path         string `json:"path"`
	Type         string `json:"type"`
	StatusCode   *int   `json:"statusCode"`
	RequestID    string `json:"requestId"`
	Environment  string `json:"environment"`
	Branch       string `json:"branch"`
	ProjectName  string `json:"projectName"`
	Region       string `json:"executionRegion"`
	TraceID      string `json:"traceId"`
	SpanID       string `json:"spanId"`
	Proxy        *struct {
		Method      string `json:"method"`
		Host        string `json:"host"`
		Path        string `json:"path"`
		StatusCode  *int   `json:"statusCode"`
		VercelCache string `json:"vercelCache"`
		PathType    string `json:"pathType"`
		Region      string `json:"region"`
		// read to spot AI crawlers (Visit), never kept; referer arrives too and is ignored
		ClientIP  string          `json:"clientIp"`
		UserAgent json.RawMessage `json:"userAgent"` // a list of strings, or one
	} `json:"proxy"`
}

func vercelLogs(b []byte) ([]Log, []Visit, error) {
	var in []vLog
	if len(b) > 0 && b[0] == '[' {
		if err := json.Unmarshal(b, &in); err != nil {
			return nil, nil, errors.New("the body is not a Vercel log drain batch (a JSON array)")
		}
	} else {
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 {
				continue
			}
			var x vLog
			if err := json.Unmarshal(line, &x); err != nil {
				return nil, nil, errors.New("the body is neither OTLP nor a Vercel log drain batch (JSON or NDJSON)")
			}
			in = append(in, x)
		}
	}
	out := make([]Log, 0, len(in))
	// a request writes several lines: it is one visit
	var visits []Visit
	told := map[string]bool{}
	for _, x := range in {
		l := Log{TS: time.UnixMilli(x.Timestamp).UTC(), Level: x.Level, Source: x.Source, Message: x.Message, Path: x.Path, Status: x.StatusCode,
			Host: x.Host, RequestID: x.RequestID, TraceID: x.TraceID, SpanID: x.SpanID, Deployment: x.DeploymentID, Env: x.Environment,
			Service: x.ProjectName, Provider: "vercel", Attrs: map[string]string{}}
		if x.Timestamp == 0 {
			l.TS = time.Now().UTC()
		}
		if x.Proxy != nil {
			l.Method = x.Proxy.Method
			var uas []string
			if json.Unmarshal(x.Proxy.UserAgent, &uas) != nil {
				var one string
				json.Unmarshal(x.Proxy.UserAgent, &one)
				uas = []string{one}
			}
			if len(uas) > 0 && uas[0] != "" && x.Proxy.Path != "" && (x.RequestID == "" || !told[x.RequestID]) {
				told[x.RequestID] = true
				visits = append(visits, Visit{uas[0], x.Proxy.ClientIP, x.Proxy.Path})
			}
			if l.Path == "" {
				l.Path = x.Proxy.Path
			}
			if l.Status == nil {
				l.Status = x.Proxy.StatusCode
			}
			put(l.Attrs, "cache", x.Proxy.VercelCache)
			put(l.Attrs, "path_type", x.Proxy.PathType)
		}
		put(l.Attrs, "entrypoint", x.Entrypoint)
		put(l.Attrs, "type", x.Type)
		put(l.Attrs, "branch", x.Branch)
		put(l.Attrs, "region", x.Region)
		out = append(out, l)
	}
	return out, visits, nil
}

func put(m map[string]string, k, v string) {
	if v != "" {
		m[k] = v
	}
}

/* ── OTLP over HTTP, JSON: read leniently (OTLP JSON writes ids as hex and kinds as words, which a
   strict protobuf JSON reader refuses) ── */

type jAny struct {
	StringValue *string         `json:"stringValue"`
	IntValue    json.RawMessage `json:"intValue"`
	DoubleValue *float64        `json:"doubleValue"`
	BoolValue   *bool           `json:"boolValue"`
}

func (a jAny) String() string {
	switch {
	case a.StringValue != nil:
		return *a.StringValue
	case len(a.IntValue) > 0:
		return strings.Trim(string(a.IntValue), `"`)
	case a.DoubleValue != nil:
		return strconv.FormatFloat(*a.DoubleValue, 'f', -1, 64)
	case a.BoolValue != nil:
		return strconv.FormatBool(*a.BoolValue)
	}
	return ""
}

type jKV struct {
	Key   string `json:"key"`
	Value jAny   `json:"value"`
}

type jResource struct {
	Attributes []jKV `json:"attributes"`
}

func kvs(xs []jKV) map[string]string {
	m := map[string]string{}
	for _, x := range xs {
		m[x.Key] = x.Value.String()
	}
	return m
}

// num reads a number sent as a JSON number or a string (OTLP JSON sends 64-bit ints as strings).
func num(b json.RawMessage) uint64 {
	v, _ := strconv.ParseUint(strings.Trim(string(b), `"`), 10, 64)
	return v
}

func otlpLogsJSON(b []byte) ([]Log, error) {
	var in struct {
		ResourceLogs []struct {
			Resource  jResource `json:"resource"`
			ScopeLogs []struct {
				LogRecords []struct {
					TimeUnixNano         json.RawMessage `json:"timeUnixNano"`
					ObservedTimeUnixNano json.RawMessage `json:"observedTimeUnixNano"`
					SeverityNumber       json.RawMessage `json:"severityNumber"`
					SeverityText         string          `json:"severityText"`
					Body                 jAny            `json:"body"`
					Attributes           []jKV           `json:"attributes"`
					TraceID              string          `json:"traceId"`
					SpanID               string          `json:"spanId"`
				} `json:"logRecords"`
			} `json:"scopeLogs"`
		} `json:"resourceLogs"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, errors.New("the body is not OTLP JSON logs")
	}
	var out []Log
	for _, rl := range in.ResourceLogs {
		res := kvs(rl.Resource.Attributes)
		for _, sl := range rl.ScopeLogs {
			for _, x := range sl.LogRecords {
				t := num(x.TimeUnixNano)
				if t == 0 {
					t = num(x.ObservedTimeUnixNano)
				}
				sev, _ := strconv.Atoi(strings.Trim(string(x.SeverityNumber), `"`))
				out = append(out, otelLog(res, kvs(x.Attributes), t, sev, x.SeverityText, x.Body.String(), x.TraceID, x.SpanID))
			}
		}
	}
	return out, nil
}

func otlpLogsProto(b []byte) ([]Log, error) {
	var in collogs.ExportLogsServiceRequest
	if err := proto.Unmarshal(b, &in); err != nil {
		return nil, errors.New("the body is not OTLP protobuf logs")
	}
	var out []Log
	for _, rl := range in.ResourceLogs {
		res := pkvs(rl.GetResource().GetAttributes())
		for _, sl := range rl.ScopeLogs {
			for _, x := range sl.LogRecords {
				t := x.TimeUnixNano
				if t == 0 {
					t = x.ObservedTimeUnixNano
				}
				out = append(out, otelLog(res, pkvs(x.Attributes), t, int(x.SeverityNumber), x.SeverityText, pstr(x.Body), hex.EncodeToString(x.TraceId), hex.EncodeToString(x.SpanId)))
			}
		}
	}
	return out, nil
}

func pstr(v *commonpb.AnyValue) string {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_IntValue:
		return strconv.FormatInt(x.IntValue, 10)
	case *commonpb.AnyValue_DoubleValue:
		return strconv.FormatFloat(x.DoubleValue, 'f', -1, 64)
	case *commonpb.AnyValue_BoolValue:
		return strconv.FormatBool(x.BoolValue)
	}
	return ""
}

func pkvs(xs []*commonpb.KeyValue) map[string]string {
	m := map[string]string{}
	for _, x := range xs {
		m[x.Key] = pstr(x.Value)
	}
	return m
}

// first returns the first non-empty value among keys of m
func first(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

func level(sev int, text string) string {
	if t := strings.ToLower(text); t != "" {
		switch {
		case strings.HasPrefix(t, "warn"):
			return "warning"
		case strings.HasPrefix(t, "err"):
			return "error"
		case strings.HasPrefix(t, "fatal"), strings.HasPrefix(t, "crit"):
			return "fatal"
		case strings.HasPrefix(t, "debug"), strings.HasPrefix(t, "trace"):
			return "debug"
		}
		return "info"
	}
	switch {
	case sev >= 21:
		return "fatal"
	case sev >= 17:
		return "error"
	case sev >= 13:
		return "warning"
	case sev >= 1 && sev <= 8:
		return "debug"
	}
	return "info"
}

func otelLog(res, attrs map[string]string, t uint64, sev int, sevText, body, traceID, spanID string) Log {
	l := Log{TS: time.Unix(0, int64(t)).UTC(), Level: level(sev, sevText), Message: body, TraceID: traceID, SpanID: spanID, Provider: "otlp",
		Service:    first(res, "service.name"),
		Deployment: first(res, "vercel.deployment_id", "vercel.deploymentId", "deployment.id"),
		Env:        first(res, "deployment.environment.name", "deployment.environment", "vercel.env"),
		Method:     first(attrs, "http.request.method", "http.method"),
		Path:       first(attrs, "url.path", "http.target", "http.route"),
		Host:       first(attrs, "server.address", "http.host"),
		RequestID:  first(attrs, "request.id", "vercel.request_id", "http.request_id"),
		Attrs:      map[string]string{},
	}
	if t == 0 {
		l.TS = time.Now().UTC()
	}
	if st, err := strconv.Atoi(first(attrs, "http.response.status_code", "http.status_code")); err == nil {
		l.Status = &st
	}
	for k, v := range attrs {
		if !strings.HasPrefix(k, "client.") && !strings.Contains(k, "ip") && !strings.Contains(k, "user_agent") && !strings.Contains(k, "useragent") {
			l.Attrs[k] = v
		}
	}
	return l
}

func otlpSpansJSON(b []byte) ([]Span, error) {
	var in struct {
		ResourceSpans []struct {
			Resource   jResource `json:"resource"`
			ScopeSpans []struct {
				Spans []struct {
					TraceID      string          `json:"traceId"`
					SpanID       string          `json:"spanId"`
					ParentSpanID string          `json:"parentSpanId"`
					Name         string          `json:"name"`
					Kind         json.RawMessage `json:"kind"`
					Start        json.RawMessage `json:"startTimeUnixNano"`
					End          json.RawMessage `json:"endTimeUnixNano"`
					Attributes   []jKV           `json:"attributes"`
					Status       struct {
						Code json.RawMessage `json:"code"`
					} `json:"status"`
				} `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"resourceSpans"`
	}
	if err := json.Unmarshal(b, &in); err != nil || in.ResourceSpans == nil {
		return nil, errors.New("the body is not OTLP JSON traces")
	}
	var out []Span
	for _, rs := range in.ResourceSpans {
		res := kvs(rs.Resource.Attributes)
		for _, ss := range rs.ScopeSpans {
			for _, x := range ss.Spans {
				code := strings.ToLower(strings.Trim(string(x.Status.Code), `"`))
				out = append(out, otelSpan(res, kvs(x.Attributes), x.TraceID, x.SpanID, x.ParentSpanID, x.Name, kindWord(strings.Trim(string(x.Kind), `"`)),
					num(x.Start), num(x.End), code == "2" || strings.Contains(code, "error")))
			}
		}
	}
	return out, nil
}

func otlpSpansProto(b []byte) ([]Span, error) {
	var in coltrace.ExportTraceServiceRequest
	if err := proto.Unmarshal(b, &in); err != nil {
		return nil, errors.New("the body is not OTLP protobuf traces")
	}
	var out []Span
	for _, rs := range in.ResourceSpans {
		res := pkvs(rs.GetResource().GetAttributes())
		for _, ss := range rs.ScopeSpans {
			for _, x := range ss.Spans {
				out = append(out, otelSpan(res, pkvs(x.Attributes), hex.EncodeToString(x.TraceId), hex.EncodeToString(x.SpanId), hex.EncodeToString(x.ParentSpanId),
					x.Name, kindWord(strconv.Itoa(int(x.Kind))), x.StartTimeUnixNano, x.EndTimeUnixNano, x.GetStatus().GetCode() == 2))
			}
		}
	}
	return out, nil
}

// kindWord: OTLP sends the span kind as a number or a word ("SPAN_KIND_SERVER", "server")
func kindWord(k string) string {
	switch strings.TrimPrefix(strings.ToLower(k), "span_kind_") {
	case "1", "internal":
		return "internal"
	case "2", "server":
		return "server"
	case "3", "client":
		return "client"
	case "4", "producer":
		return "producer"
	case "5", "consumer":
		return "consumer"
	}
	return ""
}

func otelSpan(res, attrs map[string]string, traceID, spanID, parent, name, kind string, start, end uint64, failed bool) Span {
	sp := Span{TraceID: traceID, SpanID: spanID, ParentID: parent, Name: name, Kind: kind, TS: time.Unix(0, int64(start)).UTC(),
		Path:    first(attrs, "url.path", "http.target", "http.route"),
		Service: first(res, "service.name"), Attrs: map[string]string{}, OK: !failed}
	if end > start {
		sp.DurationMS = float64(end-start) / 1e6
	}
	if st, err := strconv.Atoi(first(attrs, "http.response.status_code", "http.status_code")); err == nil {
		sp.Status = &st
		if st >= 500 {
			sp.OK = false
		}
	}
	for k, v := range attrs {
		if !strings.HasPrefix(k, "client.") && !strings.Contains(k, "ip") && !strings.Contains(k, "user_agent") {
			sp.Attrs[k] = v
		}
	}
	for _, k := range []string{"vercel.deployment_id", "vercel.project_id"} {
		put(sp.Attrs, k, res[k])
	}
	return sp
}

/* ── storing ── */

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func attrJSON(m map[string]string) string {
	out := map[string]string{}
	size := 2
	for k, v := range m {
		v = scrub.Value(clip(v, 512))
		if scrub.SecretKey(k) {
			v = scrub.Filtered
		}
		if size += len(k) + len(v) + 6; size > maxAttrs {
			break
		}
		out[k] = v
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func (s *Service) storeLogs(ctx context.Context, pid int64, rows []Log) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.Events.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `INSERT INTO logs (project_id, ts, level, source, message, method, path, status, host, request_id, trace_id, span_id,
		deployment_id, environment, service, provider, attrs) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, l := range rows {
		if _, err := st.ExecContext(ctx, uint64(pid), l.TS, clip(l.Level, 16), clip(l.Source, 32), scrub.Value(clip(l.Message, maxMessage)), clip(l.Method, 16),
			clip(scrub.URL(l.Path), 1000), l.Status, clip(l.Host, 255), clip(l.RequestID, 128), clip(l.TraceID, 64), clip(l.SpanID, 32),
			clip(l.Deployment, 64), clip(l.Env, 32), clip(l.Service, 128), l.Provider, attrJSON(l.Attrs)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) storeSpans(ctx context.Context, pid int64, rows []Span) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.Events.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `INSERT INTO spans (project_id, trace_id, span_id, parent_id, name, kind, ts, duration_ms, ok, status, path, service, attrs)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, x := range rows {
		if x.TraceID == "" || x.SpanID == "" {
			continue
		}
		if _, err := st.ExecContext(ctx, uint64(pid), clip(x.TraceID, 64), clip(x.SpanID, 32), clip(x.ParentID, 32), clip(x.Name, 300), x.Kind, x.TS,
			x.DurationMS, x.OK, x.Status, clip(scrub.URL(x.Path), 1000), clip(x.Service, 128), attrJSON(x.Attrs)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Run deletes logs and spans older than KeepDays, hourly.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		cut := time.Now().UTC().AddDate(0, 0, -KeepDays)
		for _, tbl := range []string{"logs", "spans"} {
			if _, err := s.Events.ExecContext(ctx, `DELETE FROM `+tbl+` WHERE ts < ?`, cut); err != nil && ctx.Err() == nil {
				slog.Warn("telemetry: trim", "table", tbl, "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
