package links

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

/* ── destinations (30.5) ── */

var errDest = errors.New("bad destination")

type destErr struct{ msg string }

func (e *destErr) Error() string { return e.msg }

// checkDestination says why a destination cannot be used, or nil.
func (s *Service) checkDestination(raw string) (string, error) {
	d := strings.TrimSpace(raw)
	if d == "" {
		return "", &destErr{"Paste the page you want to share."}
	}
	// a scheme without "//" (javascript:, data:, mailto:) is refused, not taken for a host
	if i := strings.IndexByte(d, ':'); i > 0 && !strings.Contains(d, "://") {
		scheme, rest := d[:i], d[i+1:]
		if !strings.Contains(scheme, ".") && !(len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9') {
			return "", &destErr{"Only http and https pages can be linked."}
		}
	}
	if !strings.Contains(d, "://") {
		d = "https://" + d
	}
	u, err := url.Parse(d)
	if err != nil || u.Host == "" || !strings.Contains(u.Hostname(), ".") && u.Hostname() != "localhost" {
		return "", &destErr{"That is not a complete web address."}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", &destErr{"Only http and https pages can be linked."}
	}
	if u.User != nil {
		return "", &destErr{"Remove the user name and password from the address."}
	}
	if len(u.String()) > 4096 {
		return "", &destErr{"That address is over 4,096 characters."}
	}
	host := strings.ToLower(u.Hostname())
	s.mu.RLock()
	_, loops := s.domains[host]
	s.mu.RUnlock()
	if loops || (host == s.instanceHost() && strings.HasPrefix(u.Path, "/l/")) {
		return "", &destErr{"A short link cannot point at another short link."}
	}
	return u.String(), nil
}

/* ── Safe Browsing (30.10): off until SAFE_BROWSING_API_KEY is set ── */

var blocklist = regexp.MustCompile(`(?i)^$`) // operator list hook; empty by default

type verdict struct {
	threat string // "" = clean; phishing | malware | unwanted
	err    error
}

// scan asks Safe Browsing v5 urls:search about up to 50 URLs.
func (s *Service) scan(ctx context.Context, urls []string) map[string]verdict {
	out := map[string]verdict{}
	for _, u := range urls {
		if blocklist.MatchString(u) {
			out[u] = verdict{threat: "phishing"}
		}
	}
	if s.SafeKey == "" || len(urls) == 0 {
		return out
	}
	q := url.Values{}
	for _, u := range urls {
		q.Add("urls", u)
	}
	q.Set("key", s.SafeKey)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://safebrowsing.googleapis.com/v5/urls:search?"+q.Encode(), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		for _, u := range urls {
			out[u] = verdict{err: err}
		}
		return out
	}
	defer resp.Body.Close()
	var body struct {
		Threats []struct {
			URL         string   `json:"url"`
			ThreatTypes []string `json:"threatTypes"`
		} `json:"threats"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 || json.Unmarshal(b, &body) != nil {
		for _, u := range urls {
			out[u] = verdict{err: errors.New("safe browsing answered " + resp.Status)}
		}
		return out
	}
	for _, u := range urls {
		if _, ok := out[u]; !ok {
			out[u] = verdict{}
		}
	}
	for _, t := range body.Threats {
		kind := "unwanted"
		for _, tt := range t.ThreatTypes {
			switch tt {
			case "SOCIAL_ENGINEERING":
				kind = "phishing"
			case "MALWARE":
				kind = "malware"
			}
		}
		out[t.URL] = verdict{threat: kind}
	}
	return out
}

// scanOne runs at creation and on each destination change: it waits up to 5 s, then leaves the
// link active as "scan pending" for the rescan loop.
func (s *Service) scanOne(ctx context.Context, id, dest string) {
	if s.SafeKey == "" && !blocklist.MatchString(dest) {
		return
	}
	v := s.scan(ctx, []string{dest})[dest]
	switch {
	case v.threat != "":
		s.setFlag(ctx, id, v.threat)
	case v.err != nil:
		s.db().ExecContext(ctx, `UPDATE links SET status = 'scan_pending' WHERE id = ? AND status = 'active'`, id)
	default:
		s.db().ExecContext(ctx, `UPDATE links SET scanned_at = ?, status = CASE WHEN status = 'scan_pending' THEN 'active' ELSE status END WHERE id = ?`, iso(now()), id)
	}
}

// rescans: pending scans every minute; clicked links daily, the rest weekly (30.10).
func (s *Service) rescans(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if s.SafeKey == "" {
			continue
		}
		rows, err := s.db().QueryContext(ctx, `SELECT id, destination FROM links WHERE deleted_at IS NULL AND status IN ('active','scan_pending')
			AND (status = 'scan_pending' OR scanned_at IS NULL OR scanned_at < ?) LIMIT 50`, iso(now().Add(-24*time.Hour)))
		if err != nil {
			continue
		}
		ids := map[string]string{}
		var urls []string
		for rows.Next() {
			var id, d string
			rows.Scan(&id, &d)
			ids[d] = id
			urls = append(urls, d)
		}
		rows.Close()
		for u, v := range s.scan(ctx, urls) {
			switch {
			case v.threat != "":
				s.setFlag(ctx, ids[u], v.threat)
			case v.err == nil:
				s.db().ExecContext(ctx, `UPDATE links SET scanned_at = ?, status = CASE WHEN status = 'scan_pending' THEN 'active' ELSE status END WHERE id = ?`, iso(now()), ids[u])
			}
		}
	}
}

var _ = net.ParseIP
