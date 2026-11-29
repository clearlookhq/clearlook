package ask

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClaudePath(t *testing.T) {
	var got map[string]any
	var beta string
	stop := "end_turn"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		beta = r.Header.Get("anthropic-beta")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"`+stop+`",
			"content":[{"type":"text","text":"ready"}],"usage":{"input_tokens":3,"output_tokens":1}}`)
	}))
	defer srv.Close()
	s := &Service{}
	c := Config{Provider: "anthropic", BaseURL: srv.URL, Model: ClaudeModel, Key: "sk-test"}
	out, err := s.chat(context.Background(), c, []message{{Role: "system", Content: "rules"}, {Role: "user", Content: "hi"}}, true)
	if err != nil || out != "ready" {
		t.Fatalf("reply %q, %v", out, err)
	}
	if got["model"] != "claude-opus-5-5" || got["fallbacks"] != "default" || !strings.Contains(beta, "server-side-fallback-2026-07-01") {
		t.Fatalf("request: model=%v fallbacks=%v beta=%q", got["model"], got["fallbacks"], beta)
	}
	if _, has := got["temperature"]; has {
		t.Fatal("temperature must not be sent to Claude")
	}
	if sys, _ := got["system"].([]any); len(sys) != 1 {
		t.Fatalf("system: %v", got["system"])
	}
	stop = "refusal"
	if _, err := s.chat(context.Background(), c, []message{{Role: "user", Content: "hi"}}, false); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("refusal: %v", err)
	}
}
