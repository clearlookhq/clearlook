package security

import (
	"context"
	"os"
	"testing"
)

// SECURITY_LIVE=example.com go test -run Live ./internal/security -v  (real network)
func TestLive(t *testing.T) {
	site := os.Getenv("SECURITY_LIVE")
	if site == "" {
		t.Skip("set SECURITY_LIVE to check a real site")
	}
	r := (&Checker{}).Check(context.Background(), site, Options{Verified: true, Files: true})
	t.Logf("%s %s %d err=%q", r.Host, r.Grade, r.Score, r.Error)
	for _, f := range r.Findings {
		t.Logf("%-6s %-8s %s | %s", f.Severity, f.Area, f.Title, f.Evidence)
	}
}
