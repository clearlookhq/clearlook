package export

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	SchemaVersion = "1.1"            // 1.1 added browser_version, os_version, ts_status (additive)
	settle        = 15 * time.Minute // a window is copied this long after it ends, plus jitter
	maxJitter     = 45 * time.Minute
	stale         = 10 * time.Minute // an uploading run with no heartbeat this long is retried
	catchUpPerHr  = 4                // windows per hour per destination while catching up
	tell24h       = 24 * time.Hour
	pause72h      = 72 * time.Hour
)

// DataKinds are what each window copies (PRD 39.6.1, v0.2)
var DataKinds = []string{"events", "error_events"}

// Engine copies every active destination's due windows. One per install, in the worker.
type Engine struct {
	Meta       *sql.DB
	Events     *sql.DB // the tiny event store (DuckDB): it writes the Parquet itself
	Sealer     Wrapper
	DataDir    string
	AllowLocal bool // development and tests: endpoints on this machine
	AWS        AWS
	Google     Google
	Cloudflare Cloudflare
	// HotDays: full detail kept here; older windows that a readable copy holds leave this server
	// (0 = 30 days; the shared instance's value, PRD 39.8)
	HotDays int
	// FreeDays: the shared instance's limit for teams with no copy to read back from: their raw
	// events older than this are rolled into daily totals, then removed (0 = keep everything)
	FreeDays int
	// RollupMonths: the shared instance keeps daily totals this long (0 = forever)
	RollupMonths int
	r2Endpoint   func(account string) string // tests: where R2 is
	// Notice tells the project's admins (alerts): key, severity, title, what to do
	Notice  func(ctx context.Context, projectID int64, key, severity, title, summary string)
	Now     func() time.Time
	NoDelay bool // tests: no settle delay or jitter

	mu      sync.Mutex
	running map[int64]bool
	gsaved  *savedGoogle // the owner's Google client from instance_oauth, read at most once a minute
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func parse(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func uuidv7() string {
	var b [16]byte
	rand.Read(b[:])
	binary.BigEndian.PutUint64(b[:8], uint64(time.Now().UnixMilli())<<16|uint64(b[6])<<8|uint64(b[7]))
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// row is one destination as the engine needs it
type row struct {
	ID, Project  int64
	Kind         string
	Provider     string
	Name         string
	Cfg          Config
	Secret       []byte
	Status       string
	FailingSince sql.NullString
	Told24       bool
	Freq         int
	StartAt      string
	Watermark    sql.NullString
}

const rowCols = `id, project_id, kind, provider, name, config, secret_ciphertext, status, failing_since, told_24h, frequency_hours, start_at, watermark`

func scanRow(sc interface{ Scan(...any) error }) (row, error) {
	var r row
	var cfg string
	err := sc.Scan(&r.ID, &r.Project, &r.Kind, &r.Provider, &r.Name, &cfg, &r.Secret, &r.Status, &r.FailingSince, &r.Told24, &r.Freq, &r.StartAt, &r.Watermark)
	json.Unmarshal([]byte(cfg), &r.Cfg)
	return r, err
}

func (e *Engine) load(ctx context.Context, id int64) (row, error) {
	return scanRow(e.Meta.QueryRowContext(ctx, `SELECT `+rowCols+` FROM export_destinations WHERE id = ?`, id))
}

// open builds the writer for a destination
func (e *Engine) open(ctx context.Context, r row) (Destination, error) {
	switch r.Kind {
	case "s3_key":
		secret, err := openSecret(e.Sealer, r.ID, r.Kind, r.Secret)
		if err != nil {
			return nil, classed{"auth_revoked", err}
		}
		return newKeyDest(r.Cfg, secret, e.AllowLocal)
	case "s3_role":
		return newRoleDest(r.Cfg, e.AWS, r.Cfg.WriteRoleARN, e.AllowLocal)
	case "gdrive":
		tok, err := openSecret(e.Sealer, r.ID, r.Kind, r.Secret)
		if err != nil {
			return nil, classed{"auth_revoked", err}
		}
		return e.google().dest(ctx, r, tok, e.AllowLocal)
	}
	return nil, fmt.Errorf("unknown destination kind %q", r.Kind)
}

// Run checks for due windows every minute until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	e.recover(ctx)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	var lastOffload time.Time
	for {
		e.Tick(ctx)
		e.Erasures(ctx)
		if time.Since(lastOffload) > time.Hour {
			lastOffload = time.Now()
			e.Late(ctx) // late events into their days first, then what may leave
			e.Offload(ctx)
			e.Expire(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// recover: a run left uploading by a crash or deploy starts again from the beginning
func (e *Engine) recover(ctx context.Context) {
	e.Meta.ExecContext(ctx, `UPDATE export_runs SET status = 'failed', error_class = 'transient', error = 'interrupted', next_try_at = ? WHERE status = 'uploading' AND coalesce(heartbeat_at, started_at, '') < ?`,
		ts(e.now()), ts(e.now().Add(-stale)))
}

// Tick copies what is due for every active destination, one at a time.
func (e *Engine) Tick(ctx context.Context) {
	e.recover(ctx)
	rows, err := e.Meta.QueryContext(ctx, `SELECT id FROM export_destinations WHERE status = 'active' ORDER BY id`)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		e.step(ctx, id)
	}
}

func (e *Engine) jitter(r row) time.Duration {
	if e.NoDelay {
		return 0
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:%d", r.Project, r.ID)
	return settle + time.Duration(h.Sum64()%uint64(maxJitter/time.Second))*time.Second
}

// claim marks a destination as being copied; false if it already is
func (e *Engine) claim(id int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running == nil {
		e.running = map[int64]bool{}
	}
	if e.running[id] {
		return false
	}
	e.running[id] = true
	return true
}

func (e *Engine) release(id int64) { e.mu.Lock(); delete(e.running, id); e.mu.Unlock() }

// Kick copies a destination's due windows in the background now (after it is added or resumed)
func (e *Engine) Kick(id int64) {
	if !e.claim(id) {
		return
	}
	go func() {
		defer e.release(id)
		e.work(context.Background(), id)
	}()
}

// step copies the destination's oldest due windows, up to the catch-up limit
func (e *Engine) step(ctx context.Context, id int64) {
	if !e.claim(id) {
		return
	}
	defer e.release(id)
	e.work(ctx, id)
}

func (e *Engine) work(ctx context.Context, id int64) {

	for {
		r, err := e.load(ctx, id)
		if err != nil || r.Status != "active" {
			return
		}
		start := parse(r.StartAt)
		if r.Watermark.Valid {
			start = parse(r.Watermark.String)
		}
		end := start.Add(time.Duration(r.Freq) * time.Hour)
		if e.now().Before(end.Add(e.jitter(r))) {
			return
		}
		var lastHour int
		e.Meta.QueryRowContext(ctx, `SELECT count(DISTINCT window_start) FROM export_runs WHERE destination_id = ? AND status = 'committed' AND finished_at > ?`, id, ts(e.now().Add(-time.Hour))).Scan(&lastHour)
		if lastHour >= catchUpPerHr {
			return
		}
		done := true
		for _, kind := range DataKinds {
			ok, err := e.window(ctx, r, kind, start, end)
			if err != nil {
				e.failed(ctx, r, err)
				return
			}
			if !ok {
				done = false
			}
		}
		if !done {
			return // a run is waiting for its retry time
		}
		e.Meta.ExecContext(ctx, `UPDATE export_destinations SET watermark = ?, last_success_at = ?, failing_since = NULL, told_24h = 0, last_error = NULL,
			bytes_held = (SELECT coalesce(sum(bytes), 0) FROM export_files WHERE destination_id = ?) WHERE id = ?`, ts(end), ts(e.now()), id, id)
	}
}

// window copies one data kind of one window; false means it is waiting for a retry
func (e *Engine) window(ctx context.Context, r row, kind string, start, end time.Time) (bool, error) {
	var runID, status string
	var attempt int
	var next sql.NullString
	err := e.Meta.QueryRowContext(ctx, `SELECT id, status, attempt, next_try_at FROM export_runs WHERE destination_id = ? AND data_kind = ? AND window_start = ?`, r.ID, kind, ts(start)).Scan(&runID, &status, &attempt, &next)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		runID = uuidv7()
		if _, err := e.Meta.ExecContext(ctx, `INSERT INTO export_runs (id, destination_id, project_id, data_kind, window_start, window_end, status) VALUES (?, ?, ?, ?, ?, ?, 'pending')`,
			runID, r.ID, r.Project, kind, ts(start), ts(end)); err != nil {
			return false, err
		}
	case err != nil:
		return false, err
	case status == "committed":
		return true, nil
	case status == "failed" && next.Valid && parse(next.String).After(e.now()):
		return false, nil
	}
	return true, e.execute(ctx, r, runID, kind, start, end, attempt+1)
}

type manifest struct {
	SchemaVersion string     `json:"schema_version"`
	RunID         string     `json:"run_id"`
	ProjectID     int64      `json:"project_id"`
	DataKind      string     `json:"data_kind"`
	Window        [2]string  `json:"window"` // [start, end), by ingestion time
	Fidelity      string     `json:"fidelity"`
	Files         []fileInfo `json:"files"`
	Rows          int64      `json:"rows"`
	CreatedAt     string     `json:"created_at"`
}

type fileInfo struct {
	Key    string `json:"key"`
	Rows   int64  `json:"rows"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
	MinTS  string `json:"min_timestamp,omitempty"`
	MaxTS  string `json:"max_timestamp,omitempty"`
}

// windowPath: {kind}/date=YYYY-MM-DD/hour=HH, hive style so DuckDB and Athena prune by date
func windowPath(kind string, start time.Time) string {
	return fmt.Sprintf("v1/%s/date=%s/hour=%02d", kind, start.Format("2006-01-02"), start.Hour())
}

func manifestKey(kind string, start time.Time) string {
	return fmt.Sprintf("v1/_manifests/%s/date=%s/hour=%02d.json", kind, start.Format("2006-01-02"), start.Hour())
}

func (e *Engine) execute(ctx context.Context, r row, runID, kind string, start, end time.Time, attempt int) error {
	e.Meta.ExecContext(ctx, `UPDATE export_runs SET status = 'uploading', attempt = ?, started_at = ?, heartbeat_at = ?, error = NULL, error_class = NULL WHERE id = ?`, attempt, ts(e.now()), ts(e.now()), runID)
	beat, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-beat.Done():
				return
			case <-t.C:
				e.Meta.ExecContext(context.Background(), `UPDATE export_runs SET heartbeat_at = ? WHERE id = ?`, ts(e.now()), runID)
			}
		}
	}()

	dest, err := e.open(ctx, r)
	if err != nil {
		return e.runFailed(ctx, runID, attempt, err)
	}
	stage := filepath.Join(e.DataDir, "blobs", "export-staging", runID)
	os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o700); err != nil {
		return e.runFailed(ctx, runID, attempt, err)
	}
	defer os.RemoveAll(stage)

	files, total, err := e.writeParquet(ctx, r.Project, kind, runID, start, end, stage)
	if err != nil {
		return e.runFailed(ctx, runID, attempt, err)
	}
	m := manifest{SchemaVersion: SchemaVersion, RunID: runID, ProjectID: r.Project, DataKind: kind, Window: [2]string{ts(start), ts(end)}, Fidelity: "full", Rows: total, CreatedAt: ts(e.now())}
	var bytes int64
	for i, f := range files {
		key := fmt.Sprintf("%s/part-%04d.parquet", windowPath(kind, start), i)
		var remote string
		e.Meta.QueryRowContext(ctx, `SELECT coalesce(remote_id, '') FROM export_files WHERE destination_id = ? AND key = ?`, r.ID, key).Scan(&remote)
		remote, err := dest.Put(ctx, key, f.path, remote)
		if err != nil {
			return e.runFailed(ctx, runID, attempt, err)
		}
		e.Meta.ExecContext(ctx, `INSERT INTO export_files (run_id, destination_id, key, remote_id, rows, bytes, sha256, min_ts, max_ts, schema_version) VALUES (?, ?, ?, nullif(?, ''), ?, ?, ?, ?, ?, ?)
			ON CONFLICT (destination_id, key) DO UPDATE SET run_id = excluded.run_id, remote_id = coalesce(excluded.remote_id, export_files.remote_id), rows = excluded.rows, bytes = excluded.bytes,
			sha256 = excluded.sha256, min_ts = excluded.min_ts, max_ts = excluded.max_ts, schema_version = excluded.schema_version`,
			runID, r.ID, key, remote, f.rows, f.bytes, f.sha, f.minTS, f.maxTS, SchemaVersion)
		m.Files = append(m.Files, fileInfo{Key: key, Rows: f.rows, Bytes: f.bytes, SHA256: f.sha, MinTS: f.minTS, MaxTS: f.maxTS})
		bytes += f.bytes
	}
	// the manifest last: until it lands, readers do not see this run (PRD 39.6.4)
	mb, _ := json.MarshalIndent(m, "", "  ")
	mkey := manifestKey(kind, start)
	var mremote string
	e.Meta.QueryRowContext(ctx, `SELECT coalesce(remote_id, '') FROM export_files WHERE destination_id = ? AND key = ?`, r.ID, mkey).Scan(&mremote)
	mremote, err = dest.PutBytes(ctx, mkey, mb, mremote)
	if err != nil {
		return e.runFailed(ctx, runID, attempt, err)
	}
	if mremote != "" {
		e.Meta.ExecContext(ctx, `INSERT INTO export_files (run_id, destination_id, key, remote_id, rows, bytes, sha256, schema_version) VALUES (?, ?, ?, ?, 0, ?, '', ?)
			ON CONFLICT (destination_id, key) DO UPDATE SET remote_id = excluded.remote_id`, runID, r.ID, mkey, mremote, len(mb), SchemaVersion)
	}
	e.Meta.ExecContext(ctx, `UPDATE export_runs SET status = 'committed', files = ?, rows = ?, bytes = ?, finished_at = ?, next_try_at = NULL, error = NULL, error_class = NULL WHERE id = ?`,
		len(files), total, bytes, ts(e.now()), runID)
	slog.Info("export committed", "destination_id", r.ID, "kind", kind, "window", ts(start), "rows", total, "files", len(files))
	return nil
}

// backoff: 1, 2, 4, 8, 16, 32 minutes, then every hour, with full jitter (PRD 39.6.5)
func backoff(attempt int) time.Duration {
	d := 60 * time.Minute
	if attempt <= 6 {
		d = time.Duration(1<<(attempt-1)) * time.Minute
	}
	var b [8]byte
	rand.Read(b[:])
	return time.Duration(binary.BigEndian.Uint64(b[:]) % uint64(d))
}

func (e *Engine) runFailed(ctx context.Context, runID string, attempt int, err error) error {
	class := classify(err)
	e.Meta.ExecContext(ctx, `UPDATE export_runs SET status = 'failed', finished_at = ?, error_class = ?, error = ?, next_try_at = ? WHERE id = ?`,
		ts(e.now()), class, describe(err), ts(e.now().Add(max(backoff(attempt), time.Minute))), runID)
	return err
}

// failed decides what a failure means for the destination: a broken key pauses it at once; a
// network problem waits, tells after 24 hours and pauses after 72 (PRD 39.6.5)
func (e *Engine) failed(ctx context.Context, r row, err error) {
	class := classify(err)
	slog.Warn("export failed", "destination_id", r.ID, "class", class, "err", describe(err))
	if class != "transient" {
		e.pause(ctx, r, class, describe(err))
		return
	}
	since := e.now()
	if r.FailingSince.Valid {
		since = parse(r.FailingSince.String)
	} else {
		e.Meta.ExecContext(ctx, `UPDATE export_destinations SET failing_since = ? WHERE id = ?`, ts(since), r.ID)
	}
	e.Meta.ExecContext(ctx, `UPDATE export_destinations SET last_error = ? WHERE id = ?`, describe(err), r.ID)
	switch age := e.now().Sub(since); {
	case age >= pause72h:
		e.pause(ctx, r, "transient", describe(err))
	case age >= tell24h && !r.Told24:
		e.Meta.ExecContext(ctx, `UPDATE export_destinations SET told_24h = 1 WHERE id = ?`, r.ID)
		e.tell(ctx, r, "warning", "Your copy in "+r.Name+" is behind",
			"We've been trying to copy since "+since.Format("2 Jan 15:04 UTC")+". We'll keep trying. The last error: "+describe(err))
	}
}

func (e *Engine) pause(ctx context.Context, r row, class, detail string) {
	e.Meta.ExecContext(ctx, `UPDATE export_destinations SET status = 'paused', pause_class = ?, last_error = ? WHERE id = ?`, class, detail, r.ID)
	slog.Info("audit", "action", "destination.paused", "destination_id", r.ID, "class", class)
	if class != "user" {
		e.tell(ctx, r, "warning", "Copying to "+r.Name+" has stopped", Plain(class))
	}
}

func (e *Engine) tell(ctx context.Context, r row, severity, title, summary string) {
	if e.Notice != nil {
		e.Notice(ctx, r.Project, fmt.Sprintf("export:%d", r.ID), severity, title, summary)
	}
}

/* ── Parquet, written by DuckDB from the event store ── */

type part struct {
	path         string
	rows, bytes  int64
	sha          string
	minTS, maxTS string
}

func sqlString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// the fixed columns of PRD 39.6.3; every property stays in properties as JSON
func selectFor(kind string, project int64, runID string, start, end time.Time) string {
	w := fmt.Sprintf("project_id = %d AND received_at >= TIMESTAMP %s AND received_at < TIMESTAMP %s", project,
		sqlString(start.Format("2006-01-02 15:04:05.000000")), sqlString(end.Format("2006-01-02 15:04:05.000000")))
	run := sqlString(runID)
	if kind == "error_events" {
		return `SELECT CAST(id AS VARCHAR) AS uuid, CAST(project_id AS BIGINT) AS project_id, environment, timestamp, issue_id, fingerprint, exception_type, message,
			frames, level, handled, release, platform, source, trace_id, span_id, request_id, session_id, replay_id, device_id, user_id,
			CAST(properties AS VARCHAR) AS properties, CAST(occurrences AS INTEGER) AS occurrences, received_at AS _ingested_at, ` + run + ` AS _export_run_id
			FROM error_events WHERE ` + w + ` ORDER BY timestamp`
	}
	return `SELECT CAST(id AS VARCHAR) AS uuid, CAST(project_id AS BIGINT) AS project_id, environment, event, timestamp, client_timestamp,
		device_id, user_id, session_id, CAST(NULL AS VARCHAR) AS trace_id, CAST(NULL AS VARCHAR) AS release,
		CAST(CASE WHEN tracking_mode = 'identified' THEN 1 ELSE 0 END AS INTEGER) AS tracking_mode,
		CAST(account_ids AS VARCHAR) AS account_ids, CAST(properties AS VARCHAR) AS properties,
		pathname, host, country_code, region_code, city, browser, os, device_type, referrer_domain, channel, utm_source, utm_medium, utm_campaign, lib, lib_version,
		browser_version, os_version, ts_status,
		is_bot, CAST(NULL AS DOUBLE) AS numeric_value, CAST(NULL AS BIGINT) AS sample_key, CAST(1 AS INTEGER) AS sample_weight,
		received_at AS _ingested_at, ` + run + ` AS _export_run_id
		FROM events WHERE ` + w + ` ORDER BY event, device_id, timestamp`
}

func (e *Engine) writeParquet(ctx context.Context, project int64, kind, runID string, start, end time.Time, stage string) ([]part, int64, error) {
	if e.Events == nil {
		return nil, 0, nil
	}
	q := selectFor(kind, project, runID, start, end)
	var n int64
	if err := e.Events.QueryRowContext(ctx, `SELECT count(*) FROM (`+q+`)`).Scan(&n); err != nil {
		return nil, 0, fmt.Errorf("reading the window: %w", err)
	}
	if n == 0 {
		return nil, 0, nil // an empty window still gets a manifest with no files
	}
	out := filepath.Join(stage, "parts")
	meta := fmt.Sprintf("{'platform.schema_version': %s, 'platform.export_run_id': %s, 'platform.window': %s, 'platform.fidelity': 'full'}",
		sqlString(SchemaVersion), sqlString(runID), sqlString(ts(start)+"/"+ts(end)))
	copySQL := fmt.Sprintf(`COPY (%s) TO %s (FORMAT parquet, COMPRESSION zstd, COMPRESSION_LEVEL 3, ROW_GROUP_SIZE 64000, FILE_SIZE_BYTES '128MB', KV_METADATA %s)`, q, sqlString(out), meta)
	if _, err := e.Events.ExecContext(ctx, copySQL); err != nil {
		return nil, 0, fmt.Errorf("writing Parquet: %w", err)
	}
	names, _ := filepath.Glob(filepath.Join(out, "*.parquet"))
	sort.Strings(names)
	var parts []part
	for _, p := range names {
		pt := part{path: p}
		f, err := os.Open(p)
		if err != nil {
			return nil, 0, err
		}
		h := sha256.New()
		pt.bytes, _ = io.Copy(h, f)
		f.Close()
		pt.sha = hex.EncodeToString(h.Sum(nil))
		var lo, hi sql.NullTime
		e.Events.QueryRowContext(ctx, fmt.Sprintf(`SELECT count(*), min(timestamp), max(timestamp) FROM read_parquet(%s)`, sqlString(p))).Scan(&pt.rows, &lo, &hi)
		if lo.Valid {
			pt.minTS, pt.maxTS = ts(lo.Time), ts(hi.Time)
		}
		parts = append(parts, pt)
	}
	return parts, n, nil
}

// Idle waits until no destination is being copied (tests, and a clean shutdown)
func (e *Engine) Idle(ctx context.Context) {
	for {
		e.mu.Lock()
		n := len(e.running)
		e.mu.Unlock()
		if n == 0 || ctx.Err() != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
