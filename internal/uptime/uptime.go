// Package uptime runs monitors and keeps their state (PRD 26).
//
//	scheduler   every monitor runs at a stable offset inside its interval (hash of its id), so a
//	            thousand monitors at 60 s do not fire in the same second
//	retries     a failed check is retried twice, 5 s apart, before it counts
//	state       pending → up; a failure makes it suspect; 3 failures in a row confirm down
//	            (single-probe mode: "confirmed from 1 location"); 2 passes in a row bring it back up.
//	            Certificate and domain checks confirm on the first failure: they run once a day.
//	outages     open when down is confirmed, starting at the first failed check; close on recovery
//	heartbeats  the job calls /hb/{token}; late after period + grace, down at once on /fail
//
// Raw checks go to the event store; monitors, state and outages to the meta store.
package uptime

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/probe"
	"github.com/clearlookhq/clearlook/internal/store"
)

const (
	HomeProbe     = "home"
	confirmFails  = 3
	recoverPasses = 2
	retryGap      = 5 * time.Second
)

// Alert is what the notifier receives on a state change (event names from 26.11).
type Alert struct {
	Event     string // monitor.down | monitor.up | monitor.degraded | monitor.ssl_expiring | monitor.domain_expiring | heartbeat.late | heartbeat.failed
	ProjectID int64
	MonitorID string
	Name      string
	Target    string
	Summary   string
	OutageID  string
	StartedAt time.Time
	Duration  time.Duration
}

type Service struct {
	Meta   store.MetaStore
	Events store.EventStore
	Notify func(context.Context, Alert)
	// Created is told when a website is first watched through the one field, so a status page can be made (27.10)
	Created func(ctx context.Context, projectID int64, monitorID, name string)

	mu      sync.Mutex
	running map[string]bool
	wake    chan struct{}
}

type monitor struct {
	ID         string
	ProjectID  int64
	Name       string
	Type       string
	Target     string
	Config     json.RawMessage
	IntervalS  int
	TimeoutMs  int
	Retries    int
	DegradedMs sql.NullInt64
	Paused     bool
	CreatedAt  string
	Never      bool // no check has run yet: run it now, not at its next slot
}

func now() time.Time         { return time.Now().UTC() }
func iso(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// NewID makes a prefixed random id: mon_ plus 16 characters.
func NewID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:16]
}

func (s *Service) db() *sql.DB { return s.Meta.DB() }

// Wake asks the scheduler to reload monitors now (after a create or edit).
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run schedules checks until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.running = map[string]bool{}
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	var list []monitor
	loaded := time.Time{}
	last := map[string]time.Time{}
	sem := make(chan struct{}, 16)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			loaded = time.Time{}
		case <-tick.C:
		}
		if time.Since(loaded) > 15*time.Second {
			var err error
			if list, err = s.load(ctx); err != nil {
				slog.Error("uptime: cannot load monitors", "err", err)
				continue
			}
			loaded = time.Now()
		}
		t := now()
		for _, m := range list {
			if m.Paused {
				continue
			}
			if m.Type == "heartbeat" {
				s.heartbeatDue(ctx, m, t)
				continue
			}
			due := slot(m, t)
			if m.Never && last[m.ID].IsZero() {
				due = t // never checked: now
			} else if !last[m.ID].Before(due) || t.Before(due) {
				continue
			}
			s.mu.Lock()
			busy := s.running[m.ID]
			if !busy {
				s.running[m.ID] = true
			}
			s.mu.Unlock()
			if busy {
				continue
			}
			last[m.ID] = due
			sem <- struct{}{}
			go func(m monitor) {
				defer func() { <-sem; s.mu.Lock(); delete(s.running, m.ID); s.mu.Unlock() }()
				s.Check(ctx, m.ID)
			}(m)
		}
	}
}

// slot is the latest scheduled time at or before t: interval boundaries shifted by a stable offset.
func slot(m monitor, t time.Time) time.Time {
	iv := time.Duration(max(m.IntervalS, 20)) * time.Second
	h := fnv.New32a()
	h.Write([]byte(m.ID))
	off := time.Duration(h.Sum32()%uint32(iv.Milliseconds())) * time.Millisecond
	base := t.Add(-off).Truncate(iv).Add(off)
	return base
}

func (s *Service) load(ctx context.Context) ([]monitor, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT m.id, m.project_id, m.name, m.type, m.target, m.config, m.interval_s, m.timeout_ms, m.retries, m.degraded_ms, m.paused, m.created_at,
		st.monitor_id IS NULL FROM monitors m LEFT JOIN monitor_state st ON st.monitor_id = m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []monitor
	for rows.Next() {
		var m monitor
		var cfg string
		var paused, never int
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.Name, &m.Type, &m.Target, &cfg, &m.IntervalS, &m.TimeoutMs, &m.Retries, &m.DegradedMs, &paused, &m.CreatedAt, &never); err != nil {
			return nil, err
		}
		m.Config, m.Paused, m.Never = json.RawMessage(cfg), paused == 1, never == 1
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Service) get(ctx context.Context, id string) (monitor, error) {
	var m monitor
	var cfg string
	var paused int
	err := s.db().QueryRowContext(ctx, `SELECT id, project_id, name, type, target, config, interval_s, timeout_ms, retries, degraded_ms, paused, created_at FROM monitors WHERE id = ?`, id).
		Scan(&m.ID, &m.ProjectID, &m.Name, &m.Type, &m.Target, &cfg, &m.IntervalS, &m.TimeoutMs, &m.Retries, &m.DegradedMs, &paused, &m.CreatedAt)
	m.Config, m.Paused = json.RawMessage(cfg), paused == 1
	return m, err
}

func (m monitor) probe() probe.Monitor {
	return probe.Monitor{ID: m.ID, Type: m.Type, Target: m.Target, Config: m.Config, TimeoutMs: m.TimeoutMs, DegradeMs: int(m.DegradedMs.Int64)}
}

// Check runs one monitor now (with local retries), stores the result and moves its state.
func (s *Service) Check(ctx context.Context, id string) (probe.Result, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return probe.Result{}, err
	}
	r := probe.Run(ctx, m.probe())
	for i := 0; i < m.Retries && !r.OK && r.Cause != "expiry" && r.Cause != "unsupported"; i++ {
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(retryGap):
		}
		r = probe.Run(ctx, m.probe())
	}
	return r, s.record(ctx, m, r, "")
}

func (s *Service) record(ctx context.Context, m monitor, r probe.Result, hbKind string) error {
	if err := s.Events.AppendChecks(ctx, []store.UptimeCheck{{
		ProjectID: m.ProjectID, MonitorID: m.ID, ProbeID: HomeProbe, TS: r.At, OK: r.OK, Status: r.Status, Cause: r.Cause,
		HTTPStatus: r.HTTPStatus, DNSMs: r.DNSMs, ConnectMs: r.ConnectMs, TLSMs: r.TLSMs, TTFBMs: r.TTFBMs, TotalMs: r.TotalMs,
		ResolvedIP: r.ResolvedIP, Error: r.Error, BodyExcerpt: r.BodyExcerpt, HeartbeatKind: hbKind,
	}}); err != nil {
		slog.Error("uptime: store check", "monitor", m.ID, "err", err)
	}
	return s.transition(ctx, m, r)
}

// transition moves a monitor's state after one counted result and opens or closes outages.
func (s *Service) transition(ctx context.Context, m monitor, r probe.Result) error {
	if r.Cause == "unsupported" {
		// we could not read it (a registry without RDAP): say so, but it is not an outage (26.3)
		s.db().ExecContext(ctx, `INSERT INTO monitor_state (monitor_id, status, since) VALUES (?, 'pending', ?) ON CONFLICT DO NOTHING`, m.ID, iso(r.At))
		_, err := s.db().ExecContext(ctx, `UPDATE monitor_state SET status = 'pending', since = ?, last_check_at = ?, last_error = ?, consecutive_fail = 0 WHERE monitor_id = ?`, iso(r.At), iso(r.At), r.Summary, m.ID)
		var open string
		if s.db().QueryRowContext(ctx, `SELECT id FROM uptime_outages WHERE monitor_id = ? AND ended_at IS NULL`, m.ID).Scan(&open) == nil {
			s.db().ExecContext(ctx, `UPDATE uptime_outages SET ended_at = ?, false_alarm = 1 WHERE id = ?`, iso(r.At), open)
			if s.Notify != nil {
				s.Notify(ctx, Alert{Event: "monitor.up", ProjectID: m.ProjectID, MonitorID: m.ID, Name: m.Name, Target: m.Target, OutageID: open, Summary: "Not an outage: " + r.Summary})
			}
		}
		return err
	}
	var alerts []Alert
	err := s.Meta.Tx(ctx, func(tx *sql.Tx) error {
		var status, since, alerted string
		var fails, oks int
		err := tx.QueryRowContext(ctx, `SELECT status, since, consecutive_fail, consecutive_ok, alerted_expiry FROM monitor_state WHERE monitor_id = ?`, m.ID).Scan(&status, &since, &fails, &oks, &alerted)
		if errors.Is(err, sql.ErrNoRows) {
			status, since, alerted = "pending", iso(r.At), "[]"
			if _, err := tx.ExecContext(ctx, `INSERT INTO monitor_state (monitor_id, status, since) VALUES (?, ?, ?)`, m.ID, status, since); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		next := status
		need := confirmFails
		if m.Type == "ssl" || m.Type == "domain" || m.Type == "heartbeat" {
			need = 1 // daily checks and job pings: one failure is the news
		}
		if r.OK {
			fails, oks = 0, oks+1
			switch {
			case status == "down" && oks >= recoverPasses, status == "down" && need == 1:
				next = r.Status
				if o, started := s.closeOutage(ctx, tx, m.ID, r.At); o != "" {
					alerts = append(alerts, Alert{Event: "monitor.up", OutageID: o, Duration: r.At.Sub(started), Summary: "Back up after " + human(r.At.Sub(started)) + "."})
				}
			case status != "down":
				next = r.Status
			}
		} else {
			oks, fails = 0, fails+1
			if status != "down" {
				next = "suspect"
				if status != "suspect" {
					since = iso(r.At) // the outage, if confirmed, starts at the first failed check
				}
				if fails >= need {
					next = "down"
					if r.Cause == "expiry" {
						next = "degraded" // an expiry warning is not downtime
					}
				}
			}
		}
		// expiry warnings go once per threshold (SSL 30/14/7/1 days, domain 60/30/14/7)
		if r.CertExpires != nil {
			alerts = append(alerts, s.expiry(ctx, tx, m, "ssl", *r.CertExpires, []int{30, 14, 7, 1}, &alerted)...)
		}
		if r.DomainExp != nil {
			alerts = append(alerts, s.expiry(ctx, tx, m, "domain", *r.DomainExp, []int{60, 30, 14, 7}, &alerted)...)
		}
		if next == "down" && status != "down" {
			started, _ := time.Parse(time.RFC3339Nano, since)
			id := NewID("out_")
			ev, _ := json.Marshal(map[string]any{"probe": HomeProbe, "http_status": r.HTTPStatus, "total_ms": r.TotalMs, "dns_ms": r.DNSMs,
				"connect_ms": r.ConnectMs, "tls_ms": r.TLSMs, "ttfb_ms": r.TTFBMs, "error": r.Error, "body_excerpt": r.BodyExcerpt, "locations": 1})
			if _, err := tx.ExecContext(ctx, `INSERT INTO uptime_outages (id, monitor_id, started_at, confirmed_at, cause, summary, evidence) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, m.ID, iso(started), iso(r.At), r.Cause, r.Summary, string(ev)); err != nil {
				return err
			}
			event := "monitor.down"
			if m.Type == "heartbeat" {
				event = map[bool]string{true: "heartbeat.failed", false: "heartbeat.late"}[r.Cause == "job_failed"]
			}
			alerts = append(alerts, Alert{Event: event, OutageID: id, StartedAt: started, Summary: r.Summary + " Confirmed from 1 location."})
			since = iso(started)
		} else if next != status && next != "suspect" && status != "suspect" {
			since = iso(r.At)
		} else if status == "suspect" && next != "suspect" && next != "down" {
			since = iso(r.At)
		}
		_, err = tx.ExecContext(ctx, `UPDATE monitor_state SET status = ?, since = ?, last_check_at = ?, last_ms = ?, consecutive_fail = ?, consecutive_ok = ?,
			last_error = ?, cert_expires_at = coalesce(?, cert_expires_at), domain_expires_at = coalesce(?, domain_expires_at), alerted_expiry = ? WHERE monitor_id = ?`,
			next, since, iso(r.At), r.TotalMs, fails, oks, nullIf(!r.OK, r.Summary), timePtr(r.CertExpires), timePtr(r.DomainExp), alerted, m.ID)
		return err
	})
	if err != nil {
		return err
	}
	for _, a := range alerts {
		a.ProjectID, a.MonitorID, a.Name, a.Target = m.ProjectID, m.ID, m.Name, m.Target
		if s.Notify != nil {
			s.Notify(ctx, a)
		}
	}
	return nil
}

func (s *Service) closeOutage(ctx context.Context, tx *sql.Tx, monitorID string, at time.Time) (string, time.Time) {
	var id, started string
	if err := tx.QueryRowContext(ctx, `SELECT id, started_at FROM uptime_outages WHERE monitor_id = ? AND ended_at IS NULL ORDER BY started_at DESC LIMIT 1`, monitorID).Scan(&id, &started); err != nil {
		return "", time.Time{}
	}
	tx.ExecContext(ctx, `UPDATE uptime_outages SET ended_at = ? WHERE id = ?`, iso(at), id)
	t, _ := time.Parse(time.RFC3339Nano, started)
	return id, t
}

func (s *Service) expiry(ctx context.Context, tx *sql.Tx, m monitor, kind string, exp time.Time, thresholds []int, alerted *string) []Alert {
	var sent []string
	json.Unmarshal([]byte(*alerted), &sent)
	days := int(time.Until(exp).Hours() / 24)
	var out []Alert
	for _, th := range thresholds {
		key := fmt.Sprintf("%s:%d:%s", kind, th, exp.Format("2006-01-02"))
		if days > th || contains(sent, key) {
			continue
		}
		sent = append(sent, key)
		what := map[string]string{"ssl": "security certificate", "domain": "domain"}[kind]
		out = append(out, Alert{Event: "monitor." + kind + "_expiring", Summary: fmt.Sprintf("Your %s expires in %d days, on %s.", what, days, exp.Format("2 January 2006"))})
		break // the nearest threshold only; the next one fires when it is reached
	}
	b, _ := json.Marshal(sent)
	*alerted = string(b)
	return out
}

/* ── heartbeats ── */

type hbConfig struct {
	PeriodS int `json:"period_s"`
	GraceS  int `json:"grace_s"`
}

func (m monitor) hb() hbConfig {
	c := hbConfig{PeriodS: 3600, GraceS: 300}
	json.Unmarshal(m.Config, &c)
	c.PeriodS = max(c.PeriodS, 30)
	return c
}

// heartbeatDue marks a heartbeat late once period + grace pass without a ping.
func (s *Service) heartbeatDue(ctx context.Context, m monitor, t time.Time) {
	var status string
	var due sql.NullString
	if err := s.db().QueryRowContext(ctx, `SELECT status, next_due_at FROM monitor_state WHERE monitor_id = ?`, m.ID).Scan(&status, &due); err != nil {
		return
	}
	if status == "down" || !due.Valid {
		return
	}
	d, err := time.Parse(time.RFC3339Nano, due.String)
	if err != nil || t.Before(d) {
		return
	}
	c := m.hb()
	r := probe.Result{At: t, Status: "fail", Cause: "missed_ping", Summary: fmt.Sprintf("Your job did not check in. It was due by %s.", d.Add(-time.Duration(c.GraceS)*time.Second).Format("15:04 MST"))}
	s.record(ctx, m, r, "")
}

// Ping records a heartbeat: kind is success, start or fail. body is the job's output (10 KB at most).
func (s *Service) Ping(ctx context.Context, tokenHash []byte, kind, body string) error {
	var id string
	if err := s.db().QueryRowContext(ctx, `SELECT monitor_id FROM heartbeat_tokens WHERE token_hash = ? AND revoked_at IS NULL`, tokenHash).Scan(&id); err != nil {
		return err
	}
	m, err := s.get(ctx, id)
	if err != nil || m.Paused {
		return err
	}
	t := now()
	if kind == "start" {
		return s.Events.AppendChecks(ctx, []store.UptimeCheck{{ProjectID: m.ProjectID, MonitorID: m.ID, ProbeID: HomeProbe, TS: t, OK: true, Status: "up", HeartbeatKind: "start"}})
	}
	c := m.hb()
	r := probe.Result{At: t, OK: kind != "fail", Status: "up", Summary: "Checked in."}
	if kind == "fail" {
		r.Status, r.Cause, r.Summary, r.BodyExcerpt = "fail", "job_failed", "Your job reported a failure.", trim(body, 2048)
	}
	s.db().ExecContext(ctx, `INSERT INTO monitor_state (monitor_id, status, since) VALUES (?, 'pending', ?) ON CONFLICT DO NOTHING`, m.ID, iso(t))
	s.db().ExecContext(ctx, `UPDATE monitor_state SET next_due_at = ? WHERE monitor_id = ?`, iso(t.Add(time.Duration(c.PeriodS+c.GraceS)*time.Second)), m.ID)
	return s.record(ctx, m, r, kind)
}

/* ── small things ── */

func human(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d seconds", int(d.Seconds()))
	case d < time.Hour:
		n := int(d.Minutes())
		return plural(n, "minute")
	case d < 48*time.Hour:
		return plural(int(d.Hours()), "hour")
	}
	return plural(int(d.Hours()/24), "day")
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func nullIf(keep bool, v string) any {
	if !keep {
		return nil
	}
	return v
}

func timePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return iso(*t)
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
