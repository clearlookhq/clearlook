package notify

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeSMTP accepts mail and counts it (no TLS, no auth)
func fakeSMTP(t *testing.T) (string, *int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var got int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				fmt.Fprint(c, "220 fake\r\n")
				data := false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case data:
						if cmd == "." {
							data = false
							atomic.AddInt32(&got, 1)
							fmt.Fprint(c, "250 queued\r\n")
						}
					case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
						fmt.Fprint(c, "250 fake\r\n")
					case cmd == "DATA":
						data = true
						fmt.Fprint(c, "354 go\r\n")
					case cmd == "QUIT":
						fmt.Fprint(c, "221 bye\r\n")
						return
					default:
						fmt.Fprint(c, "250 ok\r\n")
					}
				}
			}(c)
		}
	}()
	return "smtp://" + ln.Addr().String(), &got
}

// the first provider takes its daily allowance, then the overflow one; a provider that fails hands over
func TestMailOverflowAndFailover(t *testing.T) {
	ctx := context.Background()
	a, gotA := fakeSMTP(t)
	b, gotB := fakeSMTP(t)
	cfg := SMTP{URL: a, From: "x@clearlook.test", PerDay: 2, Next: &SMTP{URL: b}}
	for i := 0; i < 5; i++ {
		if _, err := SendMail(ctx, cfg, []string{"p@example.com"}, "hi", "t", "<p>t</p>", nil); err != nil {
			t.Fatal(err)
		}
	}
	if *gotA != 2 || *gotB != 3 {
		t.Fatalf("first %d, overflow %d", *gotA, *gotB)
	}
	// the main provider is down: the overflow one still sends
	down := SMTP{URL: "smtp://127.0.0.1:1", From: "x@clearlook.test", Next: &SMTP{URL: b}}
	if _, err := SendMail(ctx, down, []string{"p@example.com"}, "code", "t", "<p>t</p>", nil); err != nil {
		t.Fatalf("failover: %v", err)
	}
	if *gotB != 4 {
		t.Fatalf("overflow after failover %d", *gotB)
	}
}
