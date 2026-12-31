package telemetry

import "testing"

func TestSigned(t *testing.T) {
	// HMAC-SHA1 of "hello" with key "secret", hex
	if !Signed([]byte("hello"), "secret", "5112055c05f944f85755efc5cd8970e194e9f45b") {
		t.Fatal("a right signature failed")
	}
	if Signed([]byte("hello"), "secret", "") || Signed([]byte("hello!"), "secret", "5112055c05f944f85755efc5cd8970e194e9f45b") {
		t.Fatal("a wrong signature passed")
	}
}

func TestVercelAndOTLP(t *testing.T) {
	rows, visits, err := vercelLogs([]byte(`[{"timestamp":1700000000000,"level":"error","path":"/a","statusCode":502,"requestId":"r1","proxy":{"method":"GET","path":"/a?x=1","clientIp":"1.2.3.4","userAgent":["GPTBot/1.2"]}},{"timestamp":1700000000001,"requestId":"r1","proxy":{"path":"/a","userAgent":"GPTBot/1.2"}}]`))
	if err != nil || len(rows) != 2 || *rows[0].Status != 502 || rows[0].Method != "GET" || len(visits) != 1 || visits[0] != (Visit{"GPTBot/1.2", "1.2.3.4", "/a?x=1"}) {
		t.Fatalf("vercel: %v %+v", err, rows)
	}
	sp, err := otlpSpansJSON([]byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"ab","spanId":"cd","kind":2,"startTimeUnixNano":1000000000,"endTimeUnixNano":"1500000000","status":{"code":"STATUS_CODE_ERROR"}}]}]}]}`))
	if err != nil || len(sp) != 1 || sp[0].Kind != "server" || sp[0].DurationMS != 500 || sp[0].OK {
		t.Fatalf("spans: %v %+v", err, sp)
	}
	if level(0, "WARN") != "warning" || level(17, "") != "error" || level(9, "") != "info" {
		t.Fatal("levels")
	}
}
