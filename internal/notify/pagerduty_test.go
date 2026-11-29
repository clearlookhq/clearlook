package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPagerDuty(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		got = append(got, b)
		w.WriteHeader(202)
	}))
	defer srv.Close()
	old, oldClient := pagerdutyURL, client
	pagerdutyURL, client = srv.URL, srv.Client()
	defer func() { pagerdutyURL, client = old, oldClient }()

	ch := Channel{Kind: "pagerduty", Secret: "0123456789abcdef0123456789abcdef"}
	m := Message{Event: "alert.triggered", AlertID: "a1", Severity: "critical", Title: "Checkout errors", Summary: "12 errors in 5 minutes", Link: "https://app.example/alerts/a1"}
	if _, err := Send(context.Background(), ch, m, SMTP{}); err != nil {
		t.Fatal(err)
	}
	m.Event = "alert.resolved"
	if _, err := Send(context.Background(), ch, m, SMTP{}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["event_action"] != "trigger" || got[1]["event_action"] != "resolve" || got[0]["dedup_key"] != got[1]["dedup_key"] || got[0]["routing_key"] != ch.Secret {
		t.Fatalf("events: %v", got)
	}
	if p := got[0]["payload"].(map[string]any); p["severity"] != "critical" || p["summary"] == "" {
		t.Fatalf("payload: %v", p)
	}
	if _, _, err := (channelInput{Kind: "pagerduty", Token: "short"}).check(); err == nil {
		t.Fatal("a short key was accepted")
	}
	if s, _, err := (channelInput{Kind: "pagerduty", Token: " 0123456789abcdef0123456789abcdef "}).check(); err != nil || s != ch.Secret {
		t.Fatalf("a good key: %v", err)
	}
}
