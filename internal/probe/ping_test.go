package probe

import (
	"context"
	"strings"
	"testing"
)

func TestPing(t *testing.T) {
	r := Run(context.Background(), Monitor{Type: "ping", Target: "127.0.0.1", TimeoutMs: 5000})
	if strings.Contains(r.Summary, "Ping is not allowed") {
		// CI runners have no unprivileged ICMP: the check falls back to port 443, which localhost doesn't serve
		t.Skip("this machine doesn't allow ping: " + r.Summary)
	}
	if !r.OK || r.Status != "up" || r.TotalMs < 1 || r.ResolvedIP != "127.0.0.1" {
		t.Fatalf("localhost: %+v", r)
	}
	t.Log(r.Summary)
	r = Run(context.Background(), Monitor{Type: "ping", Target: "https://localhost:8443/x", TimeoutMs: 5000})
	if !r.OK {
		t.Fatalf("a URL target is reduced to its host: %+v", r)
	}
	r = Run(context.Background(), Monitor{Type: "ping", Target: "no-such-host.invalid", TimeoutMs: 3000})
	if r.OK || r.Cause != "dns" {
		t.Fatalf("unknown host: %+v", r)
	}
	// TEST-NET-1 never answers: every packet is lost
	r = Run(context.Background(), Monitor{Type: "ping", Target: "192.0.2.1", TimeoutMs: 4000})
	if r.OK || !(r.Cause == "timeout" || strings.Contains(r.Summary, "443")) {
		t.Fatalf("unreachable: %+v", r)
	}
}
