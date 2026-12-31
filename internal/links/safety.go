package links

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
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
	if why := s.siteBlocked(host); why != "" {
		return "", &destErr{why} // DL-41: known phishing is refused
	}
	s.mu.RLock()
	_, loops := s.domains[host]
	s.mu.RUnlock()
	if loops || (host == s.instanceHost() && strings.HasPrefix(u.Path, "/l/")) {
		return "", &destErr{"A short link cannot point at another short link."}
	}
	return u.String(), nil
}

/* ── Google Web Risk (30.10): off until PLATFORM_WEBRISK_KEY is set ──
 *
 * Safe Browsing's terms rule out commercial use, so link safety asks Web Risk. Its answers are
 * advice: pages are "suspected" or "possible" threats, never certain, and an answer counts as
 * unsafe only while it is under riskFresh old. Older ones are asked again before anyone is told.
 */

var blocklist = regexp.MustCompile(`(?i)^$`) // operator list hook; empty by default

// riskFresh: how long a Web Risk answer may be relied on to call a page unsafe
const riskFresh = 30 * time.Minute

// riskRecheck: stopped links and blocked sites are asked again this often, inside riskFresh
const riskRecheck = 25 * time.Minute

type verdict struct {
	threat string // "" = clean; phishing | malware | unwanted
	err    error
}

// isThreat: a flag reason that came from Web Risk (not a person, reports or the site check)
func isThreat(reason string) bool {
	return reason == "phishing" || reason == "malware" || reason == "unwanted"
}

// threatWords says a Web Risk answer as advice, never as certain
func threatWords(reason string) string {
	switch reason {
	case "phishing":
		return "suspected phishing"
	case "malware":
		return "possible malware"
	case "unwanted":
		return "possibly unwanted software"
	}
	return reason
}

// flagWords says any stop reason in plain words, Web Risk ones as advice
func flagWords(reason string) string {
	if isThreat(reason) {
		return "Google's Web Risk lists the page as " + threatWords(reason)
	}
	switch reason {
	case "reports":
		return "several people reported it as possibly unsafe"
	case "blocked":
		return "this server's owner blocked its site"
	case "taken_down":
		return "it was taken down"
	}
	return reason
}

// scan asks Web Risk uris:search about each URL (one URI a call, four at a time).
func (s *Service) scan(ctx context.Context, urls []string) map[string]verdict {
	out := map[string]verdict{}
	var ask []string
	for _, u := range urls {
		if blocklist.MatchString(u) {
			out[u] = verdict{threat: "phishing"}
		} else {
			ask = append(ask, u)
		}
	}
	if s.RiskKey == "" || len(ask) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	gate := make(chan struct{}, 4)
	for _, u := range ask {
		wg.Add(1)
		gate <- struct{}{}
		go func(u string) {
			defer func() { <-gate; wg.Done() }()
			v := s.riskLookup(ctx, u)
			mu.Lock()
			out[u] = v
			mu.Unlock()
		}(u)
	}
	wg.Wait()
	return out
}

func (s *Service) riskLookup(ctx context.Context, u string) verdict {
	at := s.RiskURL
	if at == "" {
		at = "https://webrisk.googleapis.com/v1/uris:search"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q := url.Values{"uri": {u}, "threatTypes": {"MALWARE", "SOCIAL_ENGINEERING", "UNWANTED_SOFTWARE"}}
	req, err := http.NewRequestWithContext(ctx, "GET", at+"?"+q.Encode(), nil)
	if err != nil {
		return verdict{err: err}
	}
	req.Header.Set("X-Goog-Api-Key", s.RiskKey) // in a header, so it never lands in an error or a log
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return verdict{err: errors.New("web risk didn't answer")}
	}
	defer resp.Body.Close()
	var body struct {
		Threat *struct {
			ThreatTypes []string `json:"threatTypes"`
		} `json:"threat"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 || json.Unmarshal(b, &body) != nil {
		return verdict{err: errors.New("web risk answered " + resp.Status)}
	}
	if body.Threat == nil || len(body.Threat.ThreatTypes) == 0 {
		return verdict{}
	}
	kind := "unwanted"
	for _, tt := range body.Threat.ThreatTypes {
		switch tt {
		case "SOCIAL_ENGINEERING":
			kind = "phishing"
		case "MALWARE":
			if kind != "phishing" {
				kind = "malware"
			}
		}
	}
	return verdict{threat: kind}
}

// markThreat stops a link on a fresh Web Risk answer and dates it, so the warning can tell its age
func (s *Service) markThreat(ctx context.Context, id, threat string) {
	s.setFlag(ctx, id, threat)
	s.db().ExecContext(ctx, `UPDATE links SET scanned_at = ? WHERE id = ?`, iso(now()), id)
}

// threatFresh: is this link's Web Risk answer young enough to call it unsafe?
func (s *Service) threatFresh(ctx context.Context, id string) bool {
	var at sql.NullString
	if s.db().QueryRowContext(ctx, `SELECT scanned_at FROM links WHERE id = ?`, id).Scan(&at) != nil || !at.Valid {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, at.String)
	return err == nil && now().Sub(t) < riskFresh
}

// recheckThreat asks Web Risk again about a stopped link whose answer went stale. It says
// "unsafe" (still listed, now fresh), "clean" (the link is live again) or "unknown" (no answer).
func (s *Service) recheckThreat(ctx context.Context, id, dest string) string {
	if s.RiskKey == "" && !blocklist.MatchString(dest) {
		s.clearThreat(ctx, id)
		return "clean"
	}
	v := s.scan(ctx, []string{dest})[dest]
	switch {
	case v.threat != "":
		s.markThreat(ctx, id, v.threat)
		return "unsafe"
	case v.err != nil:
		return "unknown"
	}
	s.clearThreat(ctx, id)
	return "clean"
}

// clearThreat puts a link Web Risk no longer lists back to live
func (s *Service) clearThreat(ctx context.Context, id string) {
	var domain, slug string
	s.db().QueryRowContext(ctx, `SELECT domain, slug FROM links WHERE id = ?`, id).Scan(&domain, &slug)
	s.db().ExecContext(ctx, `UPDATE links SET status = 'active', flag_reason = NULL, scanned_at = ?, updated_at = ? WHERE id = ? AND status = 'flagged' AND flag_reason IN ('phishing','malware','unwanted')`,
		iso(now()), iso(now()), id)
	s.forget(domain, slug)
}

// scanOne runs at creation and on each destination change: it waits up to 5 s, then leaves the
// link active as "scan pending" for the rescan loop.
func (s *Service) scanOne(ctx context.Context, id, dest string) {
	if s.RiskKey == "" && !blocklist.MatchString(dest) {
		s.screenLink(ctx, id, dest) // DL-41
		return
	}
	v := s.scan(ctx, []string{dest})[dest]
	if v.threat == "" {
		defer s.screenLink(ctx, id, dest) // DL-41: the site's own check, once per site
	}
	switch {
	case v.threat != "":
		s.markThreat(ctx, id, v.threat)
		s.blockByReputation(ctx, dest, v.threat)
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
		s.retryScreens(ctx) // DL-41
		if s.RiskKey == "" {
			continue
		}
		s.refreshThreats(ctx)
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
				s.markThreat(ctx, ids[u], v.threat)
			case v.err == nil:
				s.db().ExecContext(ctx, `UPDATE links SET scanned_at = ?, status = CASE WHEN status = 'scan_pending' THEN 'active' ELSE status END WHERE id = ?`, iso(now()), ids[u])
			}
		}
	}
}

// refreshThreats asks again about links Web Risk stopped and sites it blocked, before their answers
// pass riskFresh: still listed stays stopped (and fresh), no longer listed goes live again
func (s *Service) refreshThreats(ctx context.Context) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, destination FROM links WHERE deleted_at IS NULL AND status = 'flagged'
		AND flag_reason IN ('phishing','malware','unwanted') AND (scanned_at IS NULL OR scanned_at < ?) LIMIT 50`, iso(now().Add(-riskRecheck)))
	if err == nil {
		type one struct{ id, dest string }
		var due []one
		for rows.Next() {
			var o one
			if rows.Scan(&o.id, &o.dest) == nil {
				due = append(due, o)
			}
		}
		rows.Close()
		for _, o := range due {
			s.recheckThreat(ctx, o.id, o.dest)
		}
	}
	s.refreshSiteBlocks(ctx)
}

var _ = net.ParseIP
