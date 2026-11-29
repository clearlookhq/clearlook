package export

// Offload and read-back (PRD 39.7, 39.8; the founder chose "offload" on 23 Nov 2026): once a team's
// own copy holds a window and the window is older than the hot window, its events leave this
// server. A question over those days reads the copy's Parquet files instead, through a local cache,
// so the numbers stay exact and the old data costs this server nothing.
//
//	safe    a window goes only when a copy we can read back has committed it, its manifest is
//	        there, and the rows here match the manifest's count; late rows trigger a fresh copy
//	        of the window first
//	read    the files whose event times overlap the question, from the first copy that answers,
//	        fetched whole into cache/readback/<project>/ (1 GB, oldest out first)

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const cacheLimit = 1 << 30

// readable: a destination we can read files back from
func readable(r row) bool {
	switch r.Kind {
	case "s3_key", "gdrive":
		return true
	case "s3_role":
		return r.Cfg.ReadRoleARN != ""
	}
	return false
}

func (e *Engine) hot() time.Duration {
	if e.HotDays > 0 {
		return time.Duration(e.HotDays) * 24 * time.Hour
	}
	return 30 * 24 * time.Hour
}

// reader opens a destination for reading (an AWS copy through its read role)
func (e *Engine) reader(ctx context.Context, r row) (Destination, error) {
	if r.Kind == "s3_role" {
		return newRoleDest(r.Cfg, e.AWS, r.Cfg.ReadRoleARN, e.AllowLocal)
	}
	return e.open(ctx, r)
}

// Offload moves every eligible window off this server. It runs in the nightly loop.
func (e *Engine) Offload(ctx context.Context) {
	if e.Events == nil {
		return
	}
	cut := e.now().Add(-e.hot())
	rows, err := e.Meta.QueryContext(ctx, `SELECT r.id, r.destination_id, r.project_id, r.window_start, r.window_end, r.rows
		FROM export_runs r JOIN export_destinations d ON d.id = r.destination_id
		WHERE r.data_kind = 'events' AND r.status = 'committed' AND d.status = 'active' AND r.window_end <= ?
		  AND NOT EXISTS (SELECT 1 FROM offloaded_windows o WHERE o.project_id = r.project_id AND o.window_start = r.window_start)
		ORDER BY r.project_id, r.window_start LIMIT 2000`, ts(cut))
	if err != nil {
		return
	}
	type cand struct {
		run           string
		dest, project int64
		start, end    string
		rows          int64
	}
	var list []cand
	for rows.Next() {
		var c cand
		rows.Scan(&c.run, &c.dest, &c.project, &c.start, &c.end, &c.rows)
		list = append(list, c)
	}
	rows.Close()
	checked := map[int64]bool{}     // destinations whose files we have seen this pass
	rolled := map[int64]time.Time{} // per project: days before this are rolled up, so may leave
	moved := 0
	for _, c := range list {
		if ctx.Err() != nil {
			return
		}
		var done int
		e.Meta.QueryRowContext(ctx, `SELECT count(*) FROM offloaded_windows WHERE project_id = ? AND window_start = ?`, c.project, c.start).Scan(&done)
		if done > 0 {
			continue // another copy already let it go
		}
		d, err := e.load(ctx, c.dest)
		if err != nil || !readable(d) {
			continue
		}
		start, end := parse(c.start), parse(c.end)
		until, ok := rolled[c.project]
		if !ok {
			until = e.rollup(ctx, c.project, cut)
			rolled[c.project] = until
		}
		if end.After(until) {
			continue // its days are not rolled up yet: headline numbers would lose them
		}
		if !checked[c.dest] {
			rd, err := e.reader(ctx, d)
			if err == nil {
				_, err = rd.Get(ctx, manifestKey("events", start))
			}
			if err != nil {
				slog.Warn("offload: the copy cannot be read back, so its windows stay here", "destination_id", c.dest, "err", describe(err))
				continue
			}
			checked[c.dest] = true
		}
		var here int64
		e.Events.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE project_id = ? AND received_at >= ? AND received_at < ?`, uint64(c.project), start, end).Scan(&here)
		if here > c.rows {
			// rows arrived after the window was copied: copy it again, and let it go next time
			slog.Info("offload: late rows; copying the window again first", "project_id", c.project, "window", c.start, "here", here, "copied", c.rows)
			e.Meta.ExecContext(ctx, `UPDATE export_runs SET status = 'failed', next_try_at = ? WHERE id = ?`, ts(e.now()), c.run)
			if err := e.recopy(ctx, d, start, end); err != nil {
				slog.Warn("offload: copying again failed", "err", err)
			}
			continue
		}
		if here > 0 {
			if _, err := e.Events.ExecContext(ctx, `DELETE FROM events WHERE project_id = ? AND received_at >= ? AND received_at < ?`, uint64(c.project), start, end); err != nil {
				slog.Warn("offload: delete failed", "err", err)
				continue
			}
		}
		e.Meta.ExecContext(ctx, `INSERT INTO offloaded_windows (project_id, window_start, window_end, destination_id, run_id, rows, offloaded_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project_id, window_start) DO NOTHING`, c.project, c.start, c.end, c.dest, c.run, c.rows, ts(e.now()))
		moved++
	}
	if moved > 0 {
		e.Events.ExecContext(ctx, `CHECKPOINT`) // the space goes back to the store for new rows
		slog.Info("offload: windows moved to the teams' own copies", "windows", moved)
	}
}

// recopy runs one events window again for a destination
func (e *Engine) recopy(ctx context.Context, d row, start, end time.Time) error {
	if !e.claim(d.ID) {
		return errors.New("the destination is busy")
	}
	defer e.release(d.ID)
	_, err := e.window(ctx, d, "events", start, end)
	return err
}

/* ── read-back ── */

var cacheMu sync.Mutex

// ReadBack gives the local paths of the copy's files with this project's events in [from, to) that
// are no longer on this server. Nothing offloaded overlaps: no files, no fetching.
func (e *Engine) ReadBack(ctx context.Context, project int64, from, to time.Time) ([]string, error) {
	var any int
	e.Meta.QueryRowContext(ctx, `SELECT count(*) FROM offloaded_windows WHERE project_id = ?`, project).Scan(&any)
	if any == 0 {
		return nil, nil
	}
	// files of offloaded windows whose event times overlap the question (late events can carry old times)
	rows, err := e.Meta.QueryContext(ctx, `SELECT f.key, coalesce(f.remote_id, ''), o.destination_id FROM offloaded_windows o
		JOIN export_files f ON f.run_id = o.run_id AND f.destination_id = o.destination_id
		WHERE o.project_id = ? AND f.key LIKE 'v1/events/%' AND f.rows > 0 AND coalesce(f.min_ts, '') < ? AND coalesce(f.max_ts, '9999') >= ?
		ORDER BY f.key`, project, ts(to), ts(from))
	if err != nil {
		return nil, err
	}
	type want struct {
		key, remote string
		dest        int64
	}
	var ws []want
	for rows.Next() {
		var w want
		rows.Scan(&w.key, &w.remote, &w.dest)
		ws = append(ws, w)
	}
	rows.Close()
	if len(ws) == 0 {
		return nil, nil
	}
	dir := filepath.Join(e.DataDir, "cache", "readback", fmt.Sprint(project))
	os.MkdirAll(dir, 0o700)
	dests := map[int64]Destination{}
	var out []string
	for _, w := range ws {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d/%s", w.dest, w.key)))
		p := filepath.Join(dir, hex.EncodeToString(sum[:12])+".parquet")
		if _, err := os.Stat(p); err == nil {
			now := time.Now()
			os.Chtimes(p, now, now) // used: last out of the cache
			out = append(out, p)
			continue
		}
		d, ok := dests[w.dest]
		if !ok {
			r, err := e.load(ctx, w.dest)
			if err != nil {
				return nil, fmt.Errorf("the copy that holds these days is gone; reconnect it to read them")
			}
			if d, err = e.reader(ctx, r); err != nil {
				return nil, err
			}
			dests[w.dest] = d
		}
		b, err := d.Get(ctx, w.key)
		if err != nil {
			return nil, fmt.Errorf("reading %s from your copy: %s", w.key, describe(err))
		}
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return nil, err
		}
		os.Rename(tmp, p)
		out = append(out, p)
	}
	e.trimCache()
	return out, nil
}

// trimCache keeps cache/readback under 1 GB, the least recently used out first
func (e *Engine) trimCache() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	type f struct {
		p    string
		n    int64
		used time.Time
	}
	var all []f
	var total int64
	filepath.WalkDir(filepath.Join(e.DataDir, "cache", "readback"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".parquet") {
			if fi, err := d.Info(); err == nil {
				all = append(all, f{p, fi.Size(), fi.ModTime()})
				total += fi.Size()
			}
		}
		return nil
	})
	if total <= cacheLimit {
		return
	}
	sort.Slice(all, func(i, j int) bool { return all[i].used.Before(all[j].used) })
	for _, x := range all {
		if total <= cacheLimit*9/10 {
			break
		}
		os.Remove(x.p)
		total -= x.n
	}
}

// Held: what this project keeps here and what lives only in its copy, for the screens
func (e *Engine) Held(ctx context.Context, project int64) map[string]any {
	var windows int
	var rowsOut sql.NullInt64
	var oldest, newest sql.NullString
	e.Meta.QueryRowContext(ctx, `SELECT count(*), sum(rows), min(window_start), max(window_end) FROM offloaded_windows WHERE project_id = ?`, project).Scan(&windows, &rowsOut, &oldest, &newest)
	var late int64
	e.Meta.QueryRowContext(ctx, `SELECT coalesce(sum(n), 0) FROM data_quality WHERE project_id = ? AND kind = 'too_late' AND day >= ?`, project, e.now().AddDate(0, 0, -30).Format("2006-01-02")).Scan(&late)
	out := map[string]any{"hot_days": int(e.hot().Hours() / 24), "offloaded_windows": windows, "offloaded_rows": rowsOut.Int64, "too_late_30d": late}
	if newest.Valid {
		out["only_in_copy_until"] = newest.String
		out["only_in_copy_from"] = oldest.String
	}
	return out
}

/* ── daily rollups: headline numbers for days that leave (PRD 39.8, offload + small rollups) ── */

const maxRollDays = 400 // per project per pass; the rest next hour

// rollup turns every whole day before the hot window into daily totals, in the project's time
// zone, and gives the instant up to which windows may leave. Zero time: nothing may leave.
func (e *Engine) rollup(ctx context.Context, project int64, cut time.Time) time.Time {
	var tz string
	e.Meta.QueryRowContext(ctx, `SELECT timezone FROM projects WHERE id = ?`, project).Scan(&tz)
	rows, err := e.Events.QueryContext(ctx, `SELECT DISTINCT environment FROM events WHERE project_id = ?`, uint64(project))
	if err != nil {
		return time.Time{}
	}
	var envs []string
	for rows.Next() {
		var env string
		rows.Scan(&env)
		envs = append(envs, env)
	}
	rows.Close()
	var limit time.Time
	for _, env := range envs {
		until := e.rollEnv(ctx, project, env, tz, cut)
		if until.IsZero() {
			return time.Time{}
		}
		if limit.IsZero() || until.Before(limit) {
			limit = until
		}
	}
	if len(envs) == 0 {
		return cut // nothing here at all
	}
	return limit
}

func (e *Engine) rollEnv(ctx context.Context, project int64, env, tz string, cut time.Time) time.Time {
	var until, stateTZ string
	e.Meta.QueryRowContext(ctx, `SELECT rolled_until, tz FROM rollup_state WHERE project_id = ? AND environment = ?`, project, env).Scan(&until, &stateTZ)
	if stateTZ != "" {
		tz = stateTZ // the rolled days keep the calendar they were cut in
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "" {
		tz, loc = "UTC", time.UTC
	}
	c := cut.In(loc)
	stop := time.Date(c.Year(), c.Month(), c.Day(), 0, 0, 0, 0, loc) // the first day not wholly past the hot window
	var day time.Time
	if until != "" {
		day, _ = time.ParseInLocation("2006-01-02", until, loc)
	} else {
		var first sql.NullTime
		e.Events.QueryRowContext(ctx, `SELECT min(timestamp) FROM events WHERE project_id = ? AND environment = ?`, uint64(project), env).Scan(&first)
		if !first.Valid {
			return stop
		}
		f := first.Time.In(loc)
		day = time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, loc)
	}
	scope := store.Scope{ProjectID: project, Environment: env}
	rollStart := e.now()
	for n := 0; day.Before(stop) && n < maxRollDays; n++ {
		if ctx.Err() != nil {
			break
		}
		plans, err := query.Rollup(scope, day.Format("2006-01-02"), tz)
		if err != nil {
			break
		}
		tx, err := e.Events.BeginTx(ctx, nil)
		if err != nil {
			break
		}
		failed := false
		for _, p := range plans {
			if _, err := tx.ExecContext(ctx, p.SQL, p.Args...); err != nil {
				slog.Warn("rollup failed", "project_id", project, "day", day.Format("2006-01-02"), "err", err)
				failed = true
				break
			}
		}
		if failed {
			tx.Rollback()
			break
		}
		if err := tx.Commit(); err != nil {
			break
		}
		day = day.AddDate(0, 0, 1)
		// checked_at starts at this pass: anything received later is a late event for the day
		e.Meta.ExecContext(ctx, `INSERT INTO rollup_state (project_id, environment, rolled_until, tz, updated_at, checked_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (project_id, environment) DO UPDATE SET rolled_until = excluded.rolled_until, tz = excluded.tz, updated_at = excluded.updated_at`,
			project, env, day.Format("2006-01-02"), tz, ts(e.now()), ts(rollStart.Add(-queueSlack)))
	}
	if until == "" && day.IsZero() {
		return time.Time{}
	}
	return day
}

/* ── late events (PRD 43.7): an event for a day already rolled up re-rolls that day from every
 * raw event it has, here and in the copy, once per event id. Up to 7 days late is accepted; later
 * ones are dropped and counted, so the loss shows instead of hiding. */

// queueSlack: an event received just before a pass can still sit in the ingest queue, so each pass
// looks back this far again; re-rolling a day twice gives the same rows
const queueSlack = 6 * time.Hour

var eventsTable = regexp.MustCompile(`(?i)\b(FROM|JOIN)(\s+)events\b`)

// Late folds late events into their days' rollups. It runs before Offload in the hourly pass.
func (e *Engine) Late(ctx context.Context) {
	if e.Events == nil {
		return
	}
	pass := e.now()
	rows, err := e.Meta.QueryContext(ctx, `SELECT project_id, environment, rolled_until, tz, checked_at FROM rollup_state`)
	if err != nil {
		return
	}
	type st struct {
		project              int64
		env, until, tz, seen string
	}
	var list []st
	for rows.Next() {
		var x st
		rows.Scan(&x.project, &x.env, &x.until, &x.tz, &x.seen)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		loc, err := time.LoadLocation(x.tz)
		if err != nil {
			loc = time.UTC
		}
		until, err := time.ParseInLocation("2006-01-02", x.until, loc)
		if err != nil {
			continue
		}
		seen := parse(x.seen)
		// too late: dropped, and counted where people look for data quality
		if res, err := e.Events.ExecContext(ctx, `DELETE FROM events WHERE project_id = ? AND environment = ? AND received_at >= ? AND timestamp < ?
			AND ts_status != 'imported' AND received_at > timestamp + INTERVAL 7 DAY`, uint64(x.project), x.env, seen, until); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				e.Meta.ExecContext(ctx, `INSERT INTO data_quality (project_id, day, kind, n) VALUES (?, ?, 'too_late', ?)
					ON CONFLICT (project_id, day, kind) DO UPDATE SET n = n + excluded.n`, x.project, pass.UTC().Format("2006-01-02"), n)
				slog.Info("late events dropped: more than 7 days late", "project_id", x.project, "events", n)
			}
		}
		// the days the rest belong to
		hrs, err := e.Events.QueryContext(ctx, `SELECT DISTINCT date_trunc('hour', timestamp) FROM events WHERE project_id = ? AND environment = ? AND received_at >= ? AND timestamp < ?`,
			uint64(x.project), x.env, seen, until)
		if err != nil {
			continue
		}
		days := map[string]time.Time{}
		for hrs.Next() {
			var h time.Time
			hrs.Scan(&h)
			l := h.In(loc)
			d := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
			days[d.Format("2006-01-02")] = d
		}
		hrs.Close()
		ok := true
		for day, d := range days {
			if err := e.reroll(ctx, store.Scope{ProjectID: x.project, Environment: x.env}, day, x.tz, d); err != nil {
				slog.Warn("late events: re-rolling the day failed; trying again next hour", "project_id", x.project, "day", day, "err", err)
				ok = false
			}
		}
		if ok {
			e.Meta.ExecContext(ctx, `UPDATE rollup_state SET checked_at = ? WHERE project_id = ? AND environment = ?`, ts(pass.Add(-queueSlack)), x.project, x.env)
		}
	}
}

// reroll rebuilds one day's rollups from its raw events here plus those read back from the copy,
// each event id once (a retried event that also sits in the copy counts once)
func (e *Engine) reroll(ctx context.Context, s store.Scope, day, tz string, d time.Time) error {
	plans, err := query.Rollup(s, day, tz)
	if err != nil {
		return err
	}
	from, to := d.Add(-time.Hour), d.AddDate(0, 0, 1).Add(time.Hour)
	files, err := e.ReadBack(ctx, s.ProjectID, d, d.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	conn, err := e.Events.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	src := "events"
	if len(files) > 0 {
		conn.ExecContext(ctx, `DROP TABLE IF EXISTS temp.reroll_day`)
		if _, err := conn.ExecContext(ctx, `CREATE TEMP TABLE reroll_day AS SELECT * FROM (SELECT * FROM events WHERE project_id = ? AND timestamp >= ? AND timestamp < ?
			UNION ALL BY NAME `+tiny.CopySelect(files)+`) WHERE project_id = ? AND timestamp >= ? AND timestamp < ?
			QUALIFY row_number() OVER (PARTITION BY id ORDER BY received_at) = 1`, uint64(s.ProjectID), from, to, uint64(s.ProjectID), from, to); err != nil {
			return err
		}
		defer conn.ExecContext(context.Background(), `DROP TABLE IF EXISTS temp.reroll_day`)
		src = "reroll_day"
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, p := range plans {
		q := p.SQL
		if src != "events" {
			q = eventsTable.ReplaceAllString(q, "${1}${2}"+src)
		}
		if _, err := tx.ExecContext(ctx, q, p.Args...); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// Expire: on the shared instance, a team with no copy we can read back from keeps FreeDays of raw
// events here. Older whole days are rolled into daily totals first (charts and headline numbers
// keep them), then their raw events go; totals older than RollupMonths go too. A team with a copy
// is left to Offload, which moves the same old days to its copy, where they stay in full.
func (e *Engine) Expire(ctx context.Context) {
	if e.FreeDays <= 0 || e.Events == nil {
		return
	}
	cut := e.now().Add(-time.Duration(e.FreeDays) * 24 * time.Hour)
	rows, err := e.Events.QueryContext(ctx, `SELECT DISTINCT project_id FROM events WHERE timestamp < ?`, cut.UTC())
	if err != nil {
		return
	}
	var projects []int64
	for rows.Next() {
		var p uint64
		rows.Scan(&p)
		projects = append(projects, int64(p))
	}
	rows.Close()
	removed := int64(0)
	for _, p := range projects {
		if ctx.Err() != nil || e.hasCopy(ctx, p) {
			continue
		}
		until := e.rollup(ctx, p, cut)
		if until.IsZero() {
			continue // not rolled up yet: nothing leaves until its days are counted
		}
		if until.After(cut) {
			until = cut
		}
		res, err := e.Events.ExecContext(ctx, `DELETE FROM events WHERE project_id = ? AND timestamp < ?`, uint64(p), until.UTC())
		if err != nil {
			slog.Warn("expire: delete failed", "project_id", p, "err", err)
			continue
		}
		n, _ := res.RowsAffected()
		removed += n
	}
	// daily totals (and their visitor sketches) older than RollupMonths go too
	if e.RollupMonths > 0 {
		old := e.now().AddDate(0, -e.RollupMonths, 0).UTC().Format("2006-01-02")
		for _, q := range []string{
			`DELETE FROM imported_daily WHERE import_id = '` + query.RolledImportID + `' AND date < CAST(? AS DATE)`,
			`DELETE FROM visitor_sketch WHERE date < CAST(? AS DATE)`,
		} {
			if res, err := e.Events.ExecContext(ctx, q, old); err == nil {
				n, _ := res.RowsAffected()
				removed += n
			}
		}
	}
	if removed > 0 {
		e.Events.ExecContext(ctx, `CHECKPOINT`)
		slog.Info("expire: raw events past the free days and totals past the kept months removed", "rows", removed, "days", e.FreeDays, "months", e.RollupMonths)
	}
}

// hasCopy: the project sends its data to an active copy we can read back from
func (e *Engine) hasCopy(ctx context.Context, project int64) bool {
	rows, err := e.Meta.QueryContext(ctx, `SELECT id FROM export_destinations WHERE project_id = ? AND status = 'active'`, project)
	if err != nil {
		return true // unsure: keep the data
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if d, err := e.load(ctx, id); err == nil && readable(d) {
			return true
		}
	}
	return false
}
