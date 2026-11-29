package export

// Deletions reach the team's own copy (PRD 39, erasure; 43.7). When a person is erased, events are
// deleted in bulk, or an import is undone, the same condition goes to every copy we can write: each
// file holding matching rows is fetched, written again without them, and put back in place, with
// its index row and manifest updated. Days already rolled up are rolled again, so the totals and
// visitor sketches lose those rows too. Rules that keep data N days stay on this server: the copy
// is the team's archive.
//
//	enqueue   Erase, called just before the local delete; it notes which hours the rows sit in
//	work      a few files a minute per erasure, resumable; a file with no match is only read
//	finish    re-roll the touched days, mark it done

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

const eraseFilesPerTick = 40

// Erase queues a deletion for this project's copies. cond is SQL over the events columns with ?
// placeholders (the same one the local delete uses); kinds says which data it touches.
func (e *Engine) Erase(ctx context.Context, project int64, what, cond string, args []any, kinds []string) error {
	full, err := inline(cond, args)
	if err != nil {
		return err
	}
	res, err := e.Meta.ExecContext(ctx, `INSERT INTO copy_erasures (project_id, what, cond, kinds, created_at) VALUES (?, ?, ?, ?, ?)`,
		project, what, full, strings.Join(kinds, ","), ts(e.now()))
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	// the hours the rows here sit in: rolled days among them are rolled again at the end
	if e.Events != nil {
		if rows, err := e.Events.QueryContext(ctx, `SELECT DISTINCT date_trunc('hour', timestamp) FROM events WHERE `+full); err == nil {
			for rows.Next() {
				var h time.Time
				rows.Scan(&h)
				e.Meta.ExecContext(ctx, `INSERT OR IGNORE INTO copy_erasure_hours (erasure_id, hour) VALUES (?, ?)`, id, ts(h))
			}
			rows.Close()
		}
	}
	slog.Info("audit", "action", "copy_erasure_queued", "erasure", id, "project_id", project, "what", what)
	return nil
}

// Erasures works through queued erasures; the engine's loop calls it every minute
func (e *Engine) Erasures(ctx context.Context) {
	rows, err := e.Meta.QueryContext(ctx, `SELECT id, project_id, cond, kinds FROM copy_erasures WHERE status = 'pending' AND next_try_at <= ? ORDER BY id LIMIT 5`, ts(e.now()))
	if err != nil {
		return
	}
	type job struct {
		id, project int64
		cond, kinds string
	}
	var jobs []job
	for rows.Next() {
		var j job
		rows.Scan(&j.id, &j.project, &j.cond, &j.kinds)
		jobs = append(jobs, j)
	}
	rows.Close()
	for _, j := range jobs {
		if err := e.eraseStep(ctx, j.id, j.project, j.cond, strings.Split(j.kinds, ",")); err != nil {
			slog.Warn("copy erasure: trying again in 15 minutes", "erasure", j.id, "err", err)
			e.Meta.ExecContext(ctx, `UPDATE copy_erasures SET error = ?, next_try_at = ? WHERE id = ?`, err.Error(), ts(e.now().Add(15*time.Minute)), j.id)
		}
	}
}

type eraseFile struct {
	dest              int64
	key, remote, run  string
	kind, schema      string
	windowStart, wEnd string
}

func (e *Engine) eraseStep(ctx context.Context, id, project int64, cond string, kinds []string) error {
	like := make([]string, len(kinds))
	for i, k := range kinds {
		like[i] = "f.key LIKE " + sqlString("v1/"+k+"/%")
	}
	q := `SELECT f.destination_id, f.key, coalesce(f.remote_id, ''), f.run_id, r.data_kind, f.schema_version, r.window_start, r.window_end
		FROM export_files f JOIN export_destinations d ON d.id = f.destination_id JOIN export_runs r ON r.id = f.run_id
		WHERE d.project_id = ? AND d.status = 'active' AND f.rows > 0 AND (` + strings.Join(like, " OR ") + `)
		AND NOT EXISTS (SELECT 1 FROM copy_erasure_files c WHERE c.erasure_id = ? AND c.destination_id = f.destination_id AND c.key = f.key)
		ORDER BY f.destination_id, f.key`
	var left int
	e.Meta.QueryRowContext(ctx, `SELECT count(*) FROM (`+q+`)`, project, id).Scan(&left)
	var done int
	e.Meta.QueryRowContext(ctx, `SELECT count(*) FROM copy_erasure_files WHERE erasure_id = ?`, id).Scan(&done)
	e.Meta.ExecContext(ctx, `UPDATE copy_erasures SET files_total = ?, files_done = ? WHERE id = ?`, done+left, done, id)
	if left == 0 {
		return e.eraseFinish(ctx, id, project)
	}
	rows, err := e.Meta.QueryContext(ctx, q+fmt.Sprintf(" LIMIT %d", eraseFilesPerTick), project, id)
	if err != nil {
		return err
	}
	var files []eraseFile
	for rows.Next() {
		var f eraseFile
		rows.Scan(&f.dest, &f.key, &f.remote, &f.run, &f.kind, &f.schema, &f.windowStart, &f.wEnd)
		files = append(files, f)
	}
	rows.Close()
	dests := map[int64][2]Destination{}
	for _, f := range files {
		if ctx.Err() != nil {
			return nil
		}
		ds, ok := dests[f.dest]
		if !ok {
			d, err := e.load(ctx, f.dest)
			if err != nil {
				return err
			}
			if !readable(d) {
				return fmt.Errorf("Clearlook cannot read %s back, so it cannot take rows out of its files; give it read access or delete them there", d.Name)
			}
			rd, err := e.reader(ctx, d)
			if err != nil {
				return err
			}
			wr, err := e.open(ctx, d)
			if err != nil {
				return err
			}
			ds = [2]Destination{rd, wr}
			dests[f.dest] = ds
		}
		n, err := e.eraseFile(ctx, id, project, cond, f, ds[0], ds[1])
		if err != nil {
			return fmt.Errorf("%s: %s", f.key, describe(err))
		}
		e.Meta.ExecContext(ctx, `INSERT OR IGNORE INTO copy_erasure_files (erasure_id, destination_id, key, removed) VALUES (?, ?, ?, ?)`, id, f.dest, f.key, n)
		e.Meta.ExecContext(ctx, `UPDATE copy_erasures SET files_done = files_done + 1, rows_removed = rows_removed + ?, error = NULL WHERE id = ?`, n, id)
	}
	return nil
}

// eraseFile writes one file again without the matching rows; it gives how many went
func (e *Engine) eraseFile(ctx context.Context, id, project int64, cond string, f eraseFile, rd, wr Destination) (int64, error) {
	b, err := rd.Get(ctx, f.key)
	if err != nil {
		return 0, err
	}
	dir := filepath.Join(e.DataDir, "cache", "erase", fmt.Sprint(id))
	os.MkdirAll(dir, 0o700)
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in.parquet"), filepath.Join(dir, "out.parquet")
	if err := os.WriteFile(in, b, 0o600); err != nil {
		return 0, err
	}
	match := "coalesce((" + cond + "), false)"
	var n int64
	if err := e.Events.QueryRowContext(ctx, `SELECT count(*) FROM read_parquet(`+sqlString(in)+`) WHERE `+match).Scan(&n); err != nil {
		return 0, fmt.Errorf("reading the file: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	if f.kind == "events" {
		if rows, err := e.Events.QueryContext(ctx, `SELECT DISTINCT date_trunc('hour', timestamp) FROM read_parquet(`+sqlString(in)+`) WHERE `+match); err == nil {
			for rows.Next() {
				var h time.Time
				rows.Scan(&h)
				e.Meta.ExecContext(ctx, `INSERT OR IGNORE INTO copy_erasure_hours (erasure_id, hour) VALUES (?, ?)`, id, ts(h))
			}
			rows.Close()
		}
	}
	meta := fmt.Sprintf("{'platform.schema_version': %s, 'platform.export_run_id': %s, 'platform.window': %s, 'platform.fidelity': 'full', 'platform.erasure': %s}",
		sqlString(f.schema), sqlString(f.run), sqlString(f.windowStart+"/"+f.wEnd), sqlString(fmt.Sprint(id)))
	if _, err := e.Events.ExecContext(ctx, fmt.Sprintf(`COPY (SELECT * FROM read_parquet(%s) WHERE NOT %s) TO %s (FORMAT parquet, COMPRESSION zstd, COMPRESSION_LEVEL 3, ROW_GROUP_SIZE 64000, KV_METADATA %s)`,
		sqlString(in), match, sqlString(out), meta)); err != nil {
		return 0, fmt.Errorf("writing the file again: %w", err)
	}
	var rowsLeft int64
	var lo, hi sql.NullTime
	e.Events.QueryRowContext(ctx, `SELECT count(*), min(timestamp), max(timestamp) FROM read_parquet(`+sqlString(out)+`)`).Scan(&rowsLeft, &lo, &hi)
	fh, err := os.Open(out)
	if err != nil {
		return 0, err
	}
	h := sha256.New()
	size, _ := io.Copy(h, fh)
	fh.Close()
	sum := hex.EncodeToString(h.Sum(nil))
	remote, err := wr.Put(ctx, f.key, out, f.remote)
	if err != nil {
		return 0, err
	}
	var minTS, maxTS any
	if lo.Valid {
		minTS, maxTS = ts(lo.Time), ts(hi.Time)
	}
	e.Meta.ExecContext(ctx, `UPDATE export_files SET rows = ?, bytes = ?, sha256 = ?, min_ts = ?, max_ts = ?, remote_id = coalesce(nullif(?, ''), remote_id) WHERE destination_id = ? AND key = ?`,
		rowsLeft, size, sum, minTS, maxTS, remote, f.dest, f.key)
	e.Meta.ExecContext(ctx, `UPDATE export_runs SET rows = max(rows - ?, 0) WHERE id = ?`, n, f.run)
	// the manifest says what each file holds
	mkey := manifestKey(f.kind, parse(f.windowStart))
	if mb, err := rd.Get(ctx, mkey); err == nil {
		var m manifest
		if json.Unmarshal(mb, &m) == nil {
			var total int64
			for i := range m.Files {
				if m.Files[i].Key == f.key {
					m.Files[i].Rows, m.Files[i].Bytes, m.Files[i].SHA256 = rowsLeft, size, sum
					m.Files[i].MinTS, m.Files[i].MaxTS = "", ""
					if lo.Valid {
						m.Files[i].MinTS, m.Files[i].MaxTS = ts(lo.Time), ts(hi.Time)
					}
				}
				total += m.Files[i].Rows
			}
			m.Rows = total
			nb, _ := json.MarshalIndent(m, "", "  ")
			var mremote string
			e.Meta.QueryRowContext(ctx, `SELECT coalesce(remote_id, '') FROM export_files WHERE destination_id = ? AND key = ?`, f.dest, mkey).Scan(&mremote)
			if _, err := wr.PutBytes(ctx, mkey, nb, mremote); err != nil {
				return 0, fmt.Errorf("updating the manifest: %w", err)
			}
		}
	}
	// a cached copy of the old file must not answer again
	k := sha256.Sum256([]byte(fmt.Sprintf("%d/%s", f.dest, f.key)))
	os.Remove(filepath.Join(e.DataDir, "cache", "readback", fmt.Sprint(project), hex.EncodeToString(k[:12])+".parquet"))
	return n, nil
}

// eraseFinish rolls the touched days again and closes the erasure
func (e *Engine) eraseFinish(ctx context.Context, id, project int64) error {
	hrs, err := e.Meta.QueryContext(ctx, `SELECT hour FROM copy_erasure_hours WHERE erasure_id = ?`, id)
	if err != nil {
		return err
	}
	var hours []time.Time
	for hrs.Next() {
		var h string
		hrs.Scan(&h)
		hours = append(hours, parse(h))
	}
	hrs.Close()
	st, err := e.Meta.QueryContext(ctx, `SELECT environment, rolled_until, tz FROM rollup_state WHERE project_id = ?`, project)
	if err != nil {
		return err
	}
	type rs struct{ env, until, tz string }
	var states []rs
	for st.Next() {
		var x rs
		st.Scan(&x.env, &x.until, &x.tz)
		states = append(states, x)
	}
	st.Close()
	for _, x := range states {
		loc, err := time.LoadLocation(x.tz)
		if err != nil {
			loc = time.UTC
		}
		until, _ := time.ParseInLocation("2006-01-02", x.until, loc)
		days := map[string]time.Time{}
		for _, h := range hours {
			l := h.In(loc)
			d := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
			if d.Before(until) {
				days[d.Format("2006-01-02")] = d
			}
		}
		for day, d := range days {
			if err := e.reroll(ctx, store.Scope{ProjectID: project, Environment: x.env}, day, x.tz, d); err != nil {
				return fmt.Errorf("rolling %s again: %w", day, err)
			}
		}
	}
	e.Meta.ExecContext(ctx, `UPDATE copy_erasures SET status = 'done', error = NULL, finished_at = ? WHERE id = ?`, ts(e.now()), id)
	slog.Info("audit", "action", "copy_erasure_done", "erasure", id, "project_id", project)
	return nil
}

// Erased lists a project's recent erasures in its copies, for the screens
func (e *Engine) Erased(ctx context.Context, project int64) []map[string]any {
	rows, err := e.Meta.QueryContext(ctx, `SELECT id, what, status, files_total, files_done, rows_removed, coalesce(error, ''), created_at, coalesce(finished_at, '')
		FROM copy_erasures WHERE project_id = ? ORDER BY id DESC LIMIT 10`, project)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, total, done, removed int64
		var what, status, errText, created, finished string
		rows.Scan(&id, &what, &status, &total, &done, &removed, &errText, &created, &finished)
		out = append(out, map[string]any{"id": id, "what": what, "status": status, "files_total": total, "files_done": done, "rows_removed": removed, "error": errText, "created_at": created, "finished_at": finished})
	}
	return out
}

// inline writes the values into the condition, so the job can run later against Parquet files
func inline(cond string, args []any) (string, error) {
	var b strings.Builder
	quoted, n := false, 0
	for i := 0; i < len(cond); i++ {
		c := cond[i]
		if c == '\'' {
			quoted = !quoted
		}
		if c == '?' && !quoted {
			if n >= len(args) {
				return "", fmt.Errorf("the condition needs more values")
			}
			lit, err := literal(args[n])
			if err != nil {
				return "", err
			}
			b.WriteString(lit)
			n++
			continue
		}
		b.WriteByte(c)
	}
	if n != len(args) {
		return "", fmt.Errorf("the condition takes %d values, not %d", n, len(args))
	}
	return b.String(), nil
}

func literal(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "NULL", nil
	case string:
		return sqlString(x), nil
	case []string:
		q := make([]string, len(x))
		for i, s := range x {
			q[i] = sqlString(s)
		}
		return "[" + strings.Join(q, ", ") + "]::VARCHAR[]", nil
	case bool:
		if x {
			return "TRUE", nil
		}
		return "FALSE", nil
	case int, int64, int32, uint64, uint32, uint, float64:
		return fmt.Sprint(x), nil
	case time.Time:
		return "TIMESTAMP " + sqlString(x.UTC().Format("2006-01-02 15:04:05.999999")), nil
	}
	return "", fmt.Errorf("cannot write a %T into the condition", v)
}
