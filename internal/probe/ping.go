package probe

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

/* ─────────────────────────────────────────────────────────
 * PING (PRD 26.4): ICMP echo, 3 packets, 1 s apart
 *   up         at least one reply; degraded when any were lost
 *   socket     unprivileged ICMP ("udp4"/"udp6"), which Linux allows
 *              with net.ipv4.ping_group_range and macOS always; with
 *              neither, a TCP connect to port 443 stands in, and the
 *              summary says so plainly
 * ───────────────────────────────────────────────────────── */

const pingCount = 3

func pingHost(target string) string {
	t := strings.TrimSpace(target)
	if i := strings.Index(t, "://"); i >= 0 {
		t = t[i+3:]
	}
	t = strings.SplitN(t, "/", 2)[0]
	if h, _, err := net.SplitHostPort(t); err == nil {
		t = h
	}
	return strings.Trim(t, "[]")
}

func checkPing(ctx context.Context, m Monitor) Result {
	start := time.Now()
	r := Result{At: start.UTC()}
	host := pingHost(m.Target)
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		r.Cause, r.Summary = "dns", fmt.Sprintf("%s has no address in DNS.", host)
		if err != nil {
			r.Error = err.Error()
		}
		return r
	}
	ip := ips[0].IP
	for _, a := range ips { // IPv4 first: most hosts answer it
		if a.IP.To4() != nil {
			ip = a.IP
			break
		}
	}
	dns := time.Since(start)
	r.DNSMs, r.ResolvedIP = ms(dns), ip.String()

	v4 := ip.To4() != nil
	network, listen, proto := "udp6", "::", 58
	var echo icmp.Type = ipv6.ICMPTypeEchoRequest
	if v4 {
		network, listen, proto, echo = "udp4", "0.0.0.0", 1, ipv4.ICMPTypeEcho
	}
	conn, err := icmp.ListenPacket(network, listen)
	if err != nil {
		// no unprivileged ICMP here: a TCP connect to 443 shows the host is reachable
		t0 := time.Now()
		var d net.Dialer
		c, derr := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), "443"))
		r.TotalMs = int(time.Since(start).Milliseconds())
		if derr != nil {
			r.Cause, r.Summary = explain(derr, time.Duration(m.TimeoutMs)*time.Millisecond)
			r.Summary += " (Ping is not allowed on this server, so port 443 was tried instead.)"
			r.Error = derr.Error()
			return r
		}
		c.Close()
		r.ConnectMs = ms(time.Since(t0))
		r.OK, r.Summary = true, fmt.Sprintf("Up. Port 443 answered in %s. Ping is not allowed on this server, so it connected instead.", secs(int(time.Since(t0).Milliseconds())))
		return r
	}
	defer conn.Close()

	id := os.Getpid() & 0xffff
	var rtts []time.Duration
	buf := make([]byte, 1500)
	for seq := 1; seq <= pingCount; seq++ {
		if ctx.Err() != nil {
			break
		}
		msg := icmp.Message{Type: echo, Body: &icmp.Echo{ID: id, Seq: seq, Data: []byte("platform-uptime")}}
		b, _ := msg.Marshal(nil)
		sent := time.Now()
		if _, err := conn.WriteTo(b, &net.UDPAddr{IP: ip}); err != nil {
			r.Error = err.Error()
			continue
		}
		wait := sent.Add(time.Second)
		if dl, ok := ctx.Deadline(); ok && dl.Before(wait) {
			wait = dl
		}
		conn.SetReadDeadline(wait)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				break // timed out: this packet is lost
			}
			got, err := icmp.ParseMessage(proto, buf[:n])
			if err != nil {
				continue
			}
			e, ok := got.Body.(*icmp.Echo)
			// the kernel may rewrite the id on unprivileged sockets; the sequence and the peer still match
			if !ok || e.Seq != seq || (got.Type != ipv4.ICMPTypeEchoReply && got.Type != ipv6.ICMPTypeEchoReply) {
				continue
			}
			if pa, ok := peer.(*net.UDPAddr); ok && !pa.IP.Equal(ip) {
				continue
			}
			rtts = append(rtts, time.Since(sent))
			break
		}
		if seq < pingCount {
			if d := time.Until(sent.Add(time.Second)); d > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(d):
				}
			}
		}
	}
	if len(rtts) == 0 {
		r.Cause, r.Summary = "timeout", fmt.Sprintf("No reply to %d pings.", pingCount)
		r.TotalMs = int(time.Since(start).Milliseconds())
		return r
	}
	var sum time.Duration
	for _, d := range rtts {
		sum += d
	}
	avg := sum / time.Duration(len(rtts))
	r.TotalMs = int(avg.Milliseconds())
	if r.TotalMs == 0 {
		r.TotalMs = 1
	}
	r.OK = true
	if lost := pingCount - len(rtts); lost > 0 {
		r.Status = "degraded"
		r.Summary = fmt.Sprintf("Up, but %d of %d pings got no reply. Replies took %s on average.", lost, pingCount, secs(r.TotalMs))
	} else {
		r.Summary = fmt.Sprintf("Up. %d of %d pings answered, %s on average.", len(rtts), pingCount, secs(r.TotalMs))
	}
	return r
}
