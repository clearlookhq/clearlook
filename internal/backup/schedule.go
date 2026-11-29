package backup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"filippo.io/age"
	_ "modernc.org/sqlite"
)

// testKeyFile holds this server's own age key. Every copy is also encrypted to it so the weekly
// restore test can open the newest copy. It lives only in the data folder and is never put in a
// backup, so a leaked bucket key still opens nothing.
const testKeyFile = "backup-test.key"

func (s *Service) testKey() (*age.X25519Identity, error) {
	p := filepath.Join(s.DataDir, testKeyFile)
	if b, err := os.ReadFile(p); err == nil {
		return age.ParseX25519Identity(strings.TrimSpace(string(b)))
	}
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, []byte(id.String()+"\n"), 0o600); err != nil {
		return nil, err
	}
	return id, nil
}

// Run keeps the schedule (UTC): settings every hour at :17, everything every night at 03:00 (kept
// longer on Sundays), and the restore test every Monday at 04:30.
func (s *Service) Run(ctx context.Context) {
	if !s.Cfg.Ready() {
		return
	}
	s.testKey() // made now, so the first copies can already be tested
	for {
		now := s.clock()
		next, job := nextJob(now)
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(now)):
		}
		switch job {
		case "restore-test":
			s.RestoreTest(ctx)
		default:
			r := s.Take(ctx, job)
			if r.Error != "" {
				slog.Error("backup", "kind", job, "err", r.Error)
				if job != "hourly" || s.hourlyFailedTwice(ctx) {
					s.alert(ctx, "A backup of your server failed", fmt.Sprintf("The %s backup at %s failed:\n\n%s\n\nThe previous copies in the bucket are untouched. Server settings › Backups shows the last good one.", job, r.At, r.Error))
				}
			} else {
				slog.Info("backup", "kind", job, "name", r.Name, "bytes", r.Bytes)
				if job == "hourly" {
					s.Meta.ExecContext(ctx, `DELETE FROM instance_state WHERE key = 'backup_hourly_failures'`)
				}
			}
		}
	}
}

// nextJob: the next thing due after now.
func nextJob(now time.Time) (time.Time, string) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for d := 0; d < 8; d++ {
		base := day.Add(time.Duration(d) * 24 * time.Hour)
		for h := 0; h < 24; h++ {
			type slot struct {
				at  time.Time
				job string
			}
			var slots []slot
			if h == 3 {
				job := "daily"
				if base.Weekday() == time.Sunday {
					job = "weekly"
				}
				slots = append(slots, slot{base.Add(3 * time.Hour), job})
			}
			if h == 4 && base.Weekday() == time.Monday {
				slots = append(slots, slot{base.Add(4*time.Hour + 30*time.Minute), "restore-test"})
			}
			if h != 3 { // the nightly copy has the settings at 03:00
				slots = append(slots, slot{base.Add(time.Duration(h)*time.Hour + 17*time.Minute), "hourly"})
			}
			sort.Slice(slots, func(i, j int) bool { return slots[i].at.Before(slots[j].at) })
			for _, sl := range slots {
				if sl.at.After(now) {
					return sl.at, sl.job
				}
			}
		}
	}
	return now.Add(time.Hour), "hourly"
}

// hourlyFailedTwice: hourly failures email only once the one before failed too, so one blip
// stays quiet and a real outage is still heard about.
func (s *Service) hourlyFailedTwice(ctx context.Context) bool {
	var v string
	s.Meta.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'backup_hourly_failures'`).Scan(&v)
	n := 0
	fmt.Sscan(v, &n)
	n++
	s.Meta.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES ('backup_hourly_failures', ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, fmt.Sprint(n), s.clock().Format(time.RFC3339))
	return n == 2
}

// TestResult is the last restore test, kept for Server settings and the doctor.
type TestResult struct {
	At       string `json:"at"`
	Copy     string `json:"copy,omitempty"`
	OK       bool   `json:"ok"`
	Projects int    `json:"projects"`
	Users    int    `json:"users"`
	Events   int64  `json:"events"`
	Seconds  int    `json:"seconds"`
	Error    string `json:"error,omitempty"`
}

// RestoreTest restores the newest copy into a scratch folder the way a real restore would, checks
// that the settings open and hold the teams, that the instance key matches, and that the event
// store's export has rows, then deletes the folder. A failure emails the install's admins.
func (s *Service) RestoreTest(ctx context.Context) TestResult {
	start := s.clock()
	res := TestResult{At: start.Format(time.RFC3339)}
	err := s.restoreTest(ctx, &res)
	res.Seconds = int(s.clock().Sub(start).Seconds())
	if err != nil {
		res.Error = err.Error()
		slog.Error("backup restore test", "err", err)
		s.alert(ctx, "The weekly backup restore test failed", fmt.Sprintf("This server tried to restore its newest backup (%s) into a scratch folder and it did not work:\n\n%s\n\nYour data on the server is fine; this is about whether the backups could bring it back. Fix it before you need them.", or(res.Copy, "none found"), err))
	} else {
		res.OK = true
		slog.Info("backup restore test", "copy", res.Copy, "projects", res.Projects, "events", res.Events, "seconds", res.Seconds)
	}
	b, _ := json.Marshal(res)
	s.Meta.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES ('backup_restore_test', ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, string(b), res.At)
	return res
}

func (s *Service) restoreTest(ctx context.Context, res *TestResult) error {
	id, err := s.testKey()
	if err != nil {
		return fmt.Errorf("test key: %w", err)
	}
	tmp, err := os.MkdirTemp(s.DataDir, "restore-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	to := filepath.Join(tmp, "data")
	var events int64 = -1
	note, err := Restore(ctx, s.Cfg, id, "", to, func(exp string) error {
		f := filepath.Join(exp, "events.parquet")
		if _, err := os.Stat(f); err != nil {
			return errors.New("the copy's event store has no events table")
		}
		if s.Events == nil {
			events = 0
			return nil
		}
		return s.Events.QueryRowContext(ctx, `SELECT count(*) FROM read_parquet(?)`, f).Scan(&events)
	})
	if note != "" {
		res.Copy = strings.TrimPrefix(strings.SplitN(note, ",", 2)[0], "Restored ")
	}
	if err != nil {
		if strings.Contains(err.Error(), "no identity matched") {
			return fmt.Errorf("%w. Copies made before the restore test existed are encrypted only to your key; the next nightly copy will be testable", err)
		}
		return err
	}
	if events < 0 {
		return errors.New("the newest full copy has no event store in it")
	}
	res.Events = events

	db, err := sql.Open("sqlite", "file:"+filepath.Join(to, "meta.db")+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var check string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		return fmt.Errorf("the settings database is damaged: %v %s", err, check)
	}
	db.QueryRowContext(ctx, `SELECT count(*) FROM projects`).Scan(&res.Projects)
	db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&res.Users)
	var live int
	s.Meta.QueryRowContext(ctx, `SELECT count(*) FROM projects`).Scan(&live)
	if live > 0 && res.Projects == 0 {
		return fmt.Errorf("the restored settings hold no sites; this server has %d", live)
	}
	want, err1 := os.ReadFile(filepath.Join(s.DataDir, "instance.key"))
	got, err2 := os.ReadFile(filepath.Join(to, "instance.key"))
	if err1 == nil && (err2 != nil || !bytes.Equal(want, got)) {
		return errors.New("the restored instance key does not match this server's, so saved secrets could not be opened")
	}
	if _, err := os.Stat(filepath.Join(to, testKeyFile)); err == nil {
		return errors.New("the copy holds the server's test key; it must never be backed up")
	}
	return nil
}

// LastHourly reads the last hourly settings copy.
func LastHourly(ctx context.Context, db *sql.DB) (Result, bool) {
	var v string
	var r Result
	if db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'backup_last_hourly'`).Scan(&v) != nil {
		return r, false
	}
	return r, json.Unmarshal([]byte(v), &r) == nil
}

// LastTest reads the last restore test.
func LastTest(ctx context.Context, db *sql.DB) (TestResult, bool) {
	var v string
	var r TestResult
	if db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'backup_restore_test'`).Scan(&v) != nil {
		return r, false
	}
	return r, json.Unmarshal([]byte(v), &r) == nil
}

func (s *Service) alert(ctx context.Context, subject, body string) {
	if s.Mail == nil {
		return
	}
	rows, err := s.Meta.QueryContext(ctx, `SELECT email FROM users WHERE is_instance_admin = 1 AND coalesce(email, '') <> ''`)
	if err != nil {
		return
	}
	var to []string
	for rows.Next() {
		var e string
		rows.Scan(&e)
		to = append(to, e)
	}
	rows.Close()
	if len(to) == 0 {
		return
	}
	if err := s.Mail(ctx, to, subject, body); err != nil {
		slog.Warn("backup alert email", "err", err)
	}
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
