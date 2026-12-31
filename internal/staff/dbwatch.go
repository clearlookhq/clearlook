package staff

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * DATABASE WATCH (after the 12-17 outage)
 *   every   30 s, reads the accounts table once per pooled
 *           connection (4), each with a 5 s limit
 *   red     3 checks in a row with a failed read (about 90 s):
 *           email + Slack at once, again every hour while it
 *           lasts, "back to normal" when reads work again
 *   memory  kept in this process only: the alert must still go
 *           out when the database is the thing that is broken
 * On 12-17 meta.db reads failed for three hours, sign-in broke
 * and nobody was told. This check would have mailed in 90 s.
 * ───────────────────────────────────────────────────────── */

type DBWatch struct {
	Alerts *Alerts
	Every  time.Duration // 30 s when zero
	Probes int           // reads per check; 4 when zero (the meta pool size)
	Now    func() time.Time

	badRun   int       // checks in a row with a failed read
	since    time.Time // first failed check of this run
	sentAt   time.Time // last alert email; zero = none open
	lastErr  string
	failed   int // failed reads in the latest check
	attempts int
}

func (w *DBWatch) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
}

// Run checks until ctx ends.
func (w *DBWatch) Run(ctx context.Context) {
	every := w.Every
	if every == 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Tick(ctx)
		}
	}
}

// Tick runs one check and sends what it finds.
func (w *DBWatch) Tick(ctx context.Context) {
	probes := w.Probes
	if probes == 0 {
		probes = 4
	}
	w.failed, w.attempts, w.lastErr = 0, probes, ""
	for i := 0; i < probes; i++ {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		var one int
		err := w.Alerts.Gate.DB.QueryRowContext(pctx, `SELECT count(*) FROM (SELECT 1 FROM users LIMIT 1)`).Scan(&one)
		cancel()
		if err != nil {
			w.failed++
			w.lastErr = err.Error()
		}
	}
	now := w.now()
	if w.failed == 0 {
		if !w.sentAt.IsZero() {
			w.Alerts.send(ctx, "Back to normal: the database answers again",
				fmt.Sprintf("Reads work again on every connection. The fault started %s UTC and lasted %s.", w.since.Format("2 Jan 15:04"), now.Sub(w.since).Round(time.Minute)))
		}
		w.badRun, w.since, w.sentAt = 0, time.Time{}, time.Time{}
		return
	}
	slog.Error("database watch: read failed", "failed", w.failed, "of", w.attempts, "err", w.lastErr)
	if w.badRun == 0 {
		w.since = now
	}
	w.badRun++
	if w.badRun < 3 {
		return
	}
	if !w.sentAt.IsZero() && now.Sub(w.sentAt) < time.Hour {
		return
	}
	w.sentAt = now
	w.Alerts.send(ctx, "Red: the database is failing reads",
		fmt.Sprintf("%d of %d reads of the accounts table failed in the latest check, and every check has had failures since %s UTC. Sign-in and saving events are likely broken.\n\nLast error: %s\n\nFirst thing to do: restart the service (sudo systemctl restart platform), then check that sign-in works and read the service log from %s UTC.",
			w.failed, w.attempts, w.since.Format("2 Jan 15:04"), w.lastErr, w.since.Format("15:04")))
}
