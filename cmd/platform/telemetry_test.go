package main

import (
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// logs and traces (go-to-market PRD 7.2, M-7): a Vercel log drain batch (gzip NDJSON), OTLP JSON logs
// and OTLP protobuf traces all arrive and read back; the client's IP never does.
func TestTelemetry(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	post := func(path, ct string, body []byte, hdr ...string) (int, string) {
		req, _ := http.NewRequest("POST", e.base+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Authorization", "Bearer "+e.write)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	ms := time.Now().UnixMilli()
	// 1. Vercel: NDJSON, gzipped, a 500 with the visitor's IP in it
	nd := fmt.Sprintf(`{"id":"1","deploymentId":"dpl_abc","source":"lambda","host":"shop.vercel.app","timestamp":%d,"projectId":"prj_1","level":"error","message":"Checkout failed: card declined for 4111111111111111","entrypoint":"api/checkout.js","path":"/api/checkout","statusCode":500,"requestId":"req_42","environment":"production","traceId":"0af7651916cd43dd8448eb211c80319c","proxy":{"timestamp":%d,"method":"POST","host":"shop.test","path":"/api/checkout?token=secret","statusCode":500,"clientIp":"203.0.113.77","userAgent":["Mozilla"]}}
{"id":"2","deploymentId":"dpl_abc","source":"static","host":"shop.vercel.app","timestamp":%d,"projectId":"prj_1","level":"info","message":"","path":"/","statusCode":200}`, ms, ms, ms)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte(nd))
	zw.Close()
	if code, body := post("/v1/logs", "application/x-ndjson", gz.Bytes(), "Content-Encoding", "gzip", "User-Agent", "VercelDrain/1.0"); code != 200 {
		t.Fatalf("vercel drain: %d %s", code, body)
	}
	// 2. OTLP JSON logs from an OTel SDK
	ol := fmt.Sprintf(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"%d","severityText":"WARN","body":{"stringValue":"slow query on orders"},"attributes":[{"key":"url.path","value":{"stringValue":"/api/orders"}},{"key":"client.address","value":{"stringValue":"198.51.100.4"}}],"traceId":"0af7651916cd43dd8448eb211c80319c"}]}]}]}`, time.Now().UnixNano())
	if code, body := post("/v1/logs", "application/json", []byte(ol)); code != 200 {
		t.Fatalf("otlp logs: %d %s", code, body)
	}
	// 3. OTLP protobuf traces
	tid, _ := hex.DecodeString("0af7651916cd43dd8448eb211c80319c")
	sid, _ := hex.DecodeString("b7ad6b7169203331")
	now := uint64(time.Now().UnixNano())
	pb, _ := proto.Marshal(&coltrace.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{{
		TraceId: tid, SpanId: sid, Name: "POST /api/checkout", Kind: tracepb.Span_SPAN_KIND_SERVER, StartTimeUnixNano: now - 250e6, EndTimeUnixNano: now,
		Status: &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR}}}}}}}})
	if code, body := post("/v1/traces", "application/x-protobuf", pb); code != 200 {
		t.Fatalf("otlp traces: %d %s", code, body)
	}
	// 4. OTLP JSON traces with Vercel's word kinds
	tj := fmt.Sprintf(`{"resourceSpans":[{"resource":{"attributes":[{"key":"vercel.deployment_id","value":{"stringValue":"dpl_abc"}}]},"scopeSpans":[{"spans":[{"traceId":"0af7651916cd43dd8448eb211c80319c","spanId":"086e83747d0e381e","parentSpanId":"b7ad6b7169203331","name":"db.query","kind":"client","startTimeUnixNano":"%d","endTimeUnixNano":"%d"}]}]}]}`, now-200e6, now-50e6)
	if code, body := post("/v1/traces", "application/json", []byte(tj)); code != 200 {
		t.Fatalf("otlp json traces: %d %s", code, body)
	}
	// 5. a wrong key and garbage are clear refusals
	req, _ := http.NewRequest("POST", e.base+"/v1/logs", strings.NewReader("[]"))
	req.Header.Set("Authorization", "Bearer pk_live_nope")
	if res, _ := http.DefaultClient.Do(req); res == nil || res.StatusCode != 401 {
		t.Errorf("wrong key accepted")
	}
	if code, _ := post("/v1/traces", "application/json", []byte(`{"nope":1}`)); code != 400 {
		t.Errorf("garbage traces: %d", code)
	}

	get := func(path string) string {
		req, _ := http.NewRequest("GET", e.base+path, nil)
		req.Header.Set("Authorization", "Bearer "+e.key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	logs := get(fmt.Sprintf("/api/projects/%d/logs?min_status=500", e.shop))
	t.Logf("5xx: %s", logs)
	for _, want := range []string{`"path":"/api/checkout"`, `"request_id":"req_42"`, `"status":500`, `"method":"POST"`, "[card]"} {
		if !strings.Contains(logs, want) {
			t.Errorf("5xx logs lack %s", want)
		}
	}
	all := get(fmt.Sprintf("/api/projects/%d/logs", e.shop))
	for _, bad := range []string{"203.0.113.77", "198.51.100.4", "4111111111111111", "token=secret"} {
		if strings.Contains(all, bad) {
			t.Errorf("stored %s", bad)
		}
	}
	if !strings.Contains(all, "slow query on orders") || !strings.Contains(all, `"level":"warning"`) {
		t.Errorf("otlp log missing: %s", all)
	}
	tr := get(fmt.Sprintf("/api/projects/%d/traces/0af7651916cd43dd8448eb211c80319c", e.shop))
	t.Logf("trace: %s", tr)
	if strings.Count(tr, `"span_id"`) != 2 || !strings.Contains(tr, `"ok":false`) || !strings.Contains(tr, `"kind":"client"`) || !strings.Contains(tr, "slow query") {
		t.Errorf("trace: %s", tr)
	}
}

// an unattended agent (the eve template) uses a service key with only query:read: it lists the
// team's projects and every read tool answers, with no profile behind the key
func TestServiceKeyAgent(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	text := func(out map[string]any) string {
		res, _ := out["result"].(map[string]any)
		cs, _ := res["content"].([]any)
		if len(cs) == 0 {
			return fmt.Sprint(out)
		}
		c, _ := cs[0].(map[string]any)
		return fmt.Sprint(c["text"])
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_projects", map[string]any{}, "shop"},
		{"get_overview", map[string]any{"project": "shop"}, "Shop"},
		{"list_errors", map[string]any{"project": "shop"}, "Shop"},
		{"search_logs", map[string]any{"project": "shop"}, "Shop"},
		{"compare_release", map[string]any{"project": "shop"}, ""},
	} {
		out := text(e.rpc(t, e.svc, "tools/call", map[string]any{"name": c.tool, "arguments": c.args}, false))
		if strings.Contains(out, "not_a_person") || (c.want != "" && !strings.Contains(out, c.want)) {
			t.Errorf("%s with a service key: %s", c.tool, out)
		}
	}
}
