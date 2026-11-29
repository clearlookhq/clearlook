package tiny

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
	"github.com/clearlookhq/clearlook/internal/migrate"
	"github.com/clearlookhq/clearlook/internal/store"
)

// Events is the embedded DuckDB EventStore (PRD 32.6.4 option A, chosen by the benchmark in 36).
//
//   - one file, events/events.duckdb, one shared table; isolation is the project_id predicate every
//     plan carries (change log row 4)
//   - writes go through the Appender in one transaction with the batch's idempotency row
//   - extensions are never installed from the internet (SH-04); the ones built into the binary
//     (json, icu) auto-load, because replaying the write-ahead log after a crash needs json
//     functions before any statement of ours runs
type Events struct {
	db        *sql.DB
	connector *duckdb.Connector
	mu        sync.Mutex // one writer
	// questions share one memory budget; a page asking three at once could take them all past it,
	// so as many run at once as the budget fits (about 48 MB each), the rest wait their turn
	slots chan struct{}
	// ReadBack names the Parquet files from a team's own copy that hold this project's events moved
	// off this server for the range (PRD 39.7); nil, or no files, means everything is here
	ReadBack func(ctx context.Context, projectID int64, from, to time.Time) ([]string, error)
}

// OpenEvents opens the event store under dir/events with a memory budget in MB.
func OpenEvents(ctx context.Context, dir string, memoryMB, threads int) (*Events, []string, error) {
	q := url.Values{}
	q.Set("autoinstall_known_extensions", "false")
	q.Set("autoload_known_extensions", "true")
	q.Set("memory_limit", fmt.Sprintf("%dMB", memoryMB))
	q.Set("threads", fmt.Sprint(threads))
	// a query bigger than the memory budget spills to disk instead of failing (small machines)
	q.Set("temp_directory", filepath.Join(dir, "events", "spill"))
	// every query here says ORDER BY when order matters, so DuckDB need not keep insertion order (less memory)
	q.Set("preserve_insertion_order", "false")
	q.Set("max_temp_directory_size", "4GiB") // a runaway question cannot fill the disk
	// Linux (jemalloc): hand freed memory back after each task instead of keeping up to 128 MB
	q.Set("allocator_flush_threshold", "8MiB")
	q.Set("allocator_bulk_deallocation_flush_threshold", "32MiB")
	q.Set("allocator_background_threads", "true")
	path := filepath.Join(dir, "events", "events.duckdb")
	c, err := duckdb.NewConnector(path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, nil, fmt.Errorf("open events store: %w", err)
	}
	db := sql.OpenDB(c)
	applied, err := migrate.Run(ctx, db, "duckdb")
	if err != nil {
		db.Close()
		return nil, applied, err
	}
	return &Events{db: db, connector: c, slots: make(chan struct{}, max(1, memoryMB/48))}, applied, nil
}

func (e *Events) Engine() string { return "duckdb" }
func (e *Events) Close() error   { return e.db.Close() }

// DB is for the tiny backend's own maintenance (purge, stats) and tests; roles use Query.
func (e *Events) DB() *sql.DB { return e.db }

// Append stores one batch. The same batch id twice stores nothing twice (PRD 32.5).
func (e *Events) Append(ctx context.Context, batchID string, s store.Scope, rows []store.Event) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	conn, err := e.connector.Connect(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	exec := func(q string, args ...driver.NamedValue) error {
		ex, ok := conn.(driver.ExecerContext)
		if !ok {
			return errors.New("duckdb connection cannot exec")
		}
		_, err := ex.ExecContext(ctx, q, args)
		return err
	}
	queryOne := func(q string, args ...driver.NamedValue) (bool, error) {
		qr, ok := conn.(driver.QueryerContext)
		if !ok {
			return false, errors.New("duckdb connection cannot query")
		}
		r, err := qr.QueryContext(ctx, q, args)
		if err != nil {
			return false, err
		}
		defer r.Close()
		dest := make([]driver.Value, len(r.Columns()))
		return r.Next(dest) == nil, nil
	}

	if err := exec("BEGIN TRANSACTION"); err != nil {
		return 0, err
	}
	rollback := func(err error) (int, error) {
		exec("ROLLBACK")
		return 0, err
	}
	seen, err := queryOne("SELECT 1 FROM ingested_batches WHERE batch_id = ?", driver.NamedValue{Ordinal: 1, Value: batchID})
	if err != nil {
		return rollback(err)
	}
	if seen {
		exec("ROLLBACK")
		return 0, nil
	}

	app, err := duckdb.NewAppenderFromConn(conn, "", "events")
	if err != nil {
		return rollback(err)
	}
	bid, _ := uuid.Parse(batchID)
	for _, r := range rows {
		id, err := uuid.Parse(r.ID)
		if err != nil {
			continue
		}
		props, _ := json.Marshal(r.Properties)
		accts, _ := json.Marshal(r.AccountIDs)
		path, _ := r.Properties["$pathname"].(string)
		host := ""
		if u, ok := r.Properties["$current_url"].(string); ok {
			if pu, err := url.Parse(u); err == nil {
				host = pu.Hostname()
			}
		}
		if err := app.AppendRow(
			duckdb.UUID(id), uint64(s.ProjectID), s.Environment, r.Event,
			ms(r.Timestamp), ms(r.ClientTimestamp), ms(r.ReceivedAt), r.TsStatus,
			r.DeviceID, r.UserID, r.SessionID, r.TrackingMode,
			string(accts), string(props),
			r.CountryCode, r.RegionCode, r.City, r.Browser, r.BrowserVersion, r.OS, r.OSVersion, r.DeviceType,
			r.ReferrerDomain, r.Channel, r.UTMSource, r.UTMMedium, r.UTMCampaign,
			r.IsBot, r.Lib, r.LibVersion, nil, duckdb.UUID(bid), path, host,
		); err != nil {
			app.Close()
			return rollback(fmt.Errorf("append row: %w", err))
		}
	}
	if err := app.Close(); err != nil {
		return rollback(fmt.Errorf("flush rows: %w", err))
	}
	// who each signed-in device belongs to (device_links): the first user seen wins
	if err := exec(`INSERT INTO device_links
		SELECT project_id, environment, device_id, arg_min(user_id, timestamp), min(timestamp), max(timestamp)
		FROM events WHERE batch_id = CAST(? AS UUID) AND user_id != '' AND device_id != '' AND NOT is_bot
		GROUP BY project_id, environment, device_id
		ON CONFLICT (project_id, environment, device_id) DO UPDATE SET
			user_id = CASE WHEN excluded.first_at < device_links.first_at THEN excluded.user_id ELSE device_links.user_id END,
			first_at = least(device_links.first_at, excluded.first_at),
			last_at = greatest(device_links.last_at, excluded.last_at)`,
		driver.NamedValue{Ordinal: 1, Value: bid.String()}); err != nil {
		return rollback(fmt.Errorf("device links: %w", err))
	}
	if err := exec("INSERT INTO ingested_batches (batch_id, project_id, rows) VALUES (?, ?, ?)",
		driver.NamedValue{Ordinal: 1, Value: batchID}, driver.NamedValue{Ordinal: 2, Value: uint64(s.ProjectID)}, driver.NamedValue{Ordinal: 3, Value: int32(len(rows))}); err != nil {
		return rollback(err)
	}
	if err := exec("COMMIT"); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// AppendErrors writes error events in one transaction with the batch's idempotency row.
func (e *Events) AppendErrors(ctx context.Context, batchID string, rows []store.ErrorRow) error {
	if len(rows) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	var seen int
	if tx.QueryRowContext(ctx, `SELECT count(*) FROM ingested_batches WHERE batch_id = ?`, batchID).Scan(&seen); seen > 0 {
		tx.Rollback()
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO error_events (id, project_id, environment, timestamp, received_at, issue_id, fingerprint, exception_type, message, frames, level, handled,
		release, platform, source, trace_id, span_id, request_id, session_id, replay_id, device_id, user_id, properties, occurrences) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	for _, r := range rows {
		var handled any
		if r.Handled != nil {
			handled = *r.Handled
		}
		if _, err := stmt.ExecContext(ctx, r.ID, uint64(r.ProjectID), r.Environment, r.Timestamp.UTC(), r.ReceivedAt.UTC(), r.IssueID, r.Fingerprint, r.ExceptionType, r.Message, r.Frames, r.Level, handled,
			r.Release, r.Platform, r.Source, r.TraceID, r.SpanID, r.RequestID, r.SessionID, r.ReplayID, r.DeviceID, r.UserID, r.Properties, uint32(max(r.Occurrences, 1))); err != nil {
			stmt.Close()
			tx.Rollback()
			return fmt.Errorf("append error event: %w", err)
		}
	}
	stmt.Close()
	if _, err := tx.ExecContext(ctx, `INSERT INTO ingested_batches (batch_id, project_id, rows) VALUES (?, ?, ?)`, batchID, uint64(rows[0].ProjectID), int32(len(rows))); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// AppendChecks writes uptime checks through the Appender.
func (e *Events) AppendChecks(ctx context.Context, rows []store.UptimeCheck) error {
	if len(rows) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	conn, err := e.connector.Connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	app, err := duckdb.NewAppenderFromConn(conn, "", "uptime_checks")
	if err != nil {
		return err
	}
	u32 := func(p *int) any {
		if p == nil {
			return nil
		}
		return uint32(max(*p, 0))
	}
	for _, r := range rows {
		if err := app.AppendRow(uint64(r.ProjectID), r.MonitorID, r.ProbeID, r.TS.UTC(), r.OK, r.Status, r.Cause, uint16(r.HTTPStatus),
			u32(r.DNSMs), u32(r.ConnectMs), u32(r.TLSMs), u32(r.TTFBMs), uint32(max(r.TotalMs, 0)), r.ResolvedIP, r.Error, r.BodyExcerpt, r.HeartbeatKind); err != nil {
			app.Close()
			return fmt.Errorf("append check: %w", err)
		}
	}
	return app.Close()
}

func ms(v int64) time.Time { return time.UnixMilli(v).UTC() }

// Query runs plans one after another (DuckDB parallelises inside a query) and returns plain values.
func (e *Events) Query(ctx context.Context, plans []store.Plan, lim store.Limits) ([][]store.Row, error) {
	if lim.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, lim.Timeout)
		defer cancel()
	}
	if e.slots != nil {
		select {
		case e.slots <- struct{}{}:
			defer func() { <-e.slots }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	out, err := e.query(ctx, plans, lim)
	// memory still held by a write or the last question frees in a moment: one more try
	if err != nil && strings.Contains(err.Error(), "Out of Memory") && ctx.Err() == nil {
		time.Sleep(150 * time.Millisecond)
		out, err = e.query(ctx, plans, lim)
	}
	return out, err
}

func (e *Events) query(ctx context.Context, plans []store.Plan, lim store.Limits) ([][]store.Row, error) {
	out := make([][]store.Row, 0, len(plans))
	for _, p := range plans {
		q := p.SQL
		if e.ReadBack != nil && p.ProjectID != 0 && !p.From.IsZero() {
			files, err := e.ReadBack(ctx, p.ProjectID, p.From, p.To)
			if err != nil {
				slog.Warn("read-back: the team's copy could not be read; answering from what is here", "project_id", p.ProjectID, "err", err)
			} else if len(files) > 0 {
				q = WithCopy(q, files)
			}
		}
		rows, err := e.db.QueryContext(ctx, q, p.Args...)
		if err != nil {
			return nil, err
		}
		cols, _ := rows.Columns()
		var set []store.Row
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return nil, err
			}
			row := make(store.Row, len(cols))
			for i, c := range cols {
				row[c] = plain(vals[i])
			}
			set = append(set, row)
			if lim.MaxRows > 0 && len(set) > lim.MaxRows {
				rows.Close()
				return nil, fmt.Errorf("result has more than %d rows", lim.MaxRows)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		if set == nil {
			set = []store.Row{}
		}
		out = append(out, set)
	}
	return out, nil
}

// plain turns driver values into what the UI expects: numbers, strings, and times written the way
// ClickHouse writes them ("2006-01-02 15:04:05"), so the same screens read both engines.
func plain(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	case []byte:
		return string(x)
	case *big.Int:
		return x.String()
	case duckdb.UUID:
		return uuid.UUID(x).String()
	case [16]byte:
		return uuid.UUID(x).String()
	case duckdb.Decimal:
		f, _ := x.Value.Float64()
		return f / pow10(int(x.Scale))
	case string:
		return strings.Clone(x)
	default:
		return v
	}
}

func pow10(n int) float64 {
	f := 1.0
	for i := 0; i < n; i++ {
		f *= 10
	}
	return f
}

// ErasePeople counts, then deletes, a person's rows in every table that holds user or device ids.
// DuckDB deletes at once; the space comes back at the next checkpoint.
func (e *Events) ErasePeople(ctx context.Context, projectID int64, env string, userIDs, deviceIDs []string, dryRun bool) (map[string]int64, error) {
	if userIDs == nil {
		userIDs = []string{}
	}
	if deviceIDs == nil {
		deviceIDs = []string{}
	}
	out := map[string]int64{}
	for _, table := range []string{"events", "error_events", "device_links"} {
		cond := ` FROM ` + table + ` WHERE project_id = ? AND environment = ? AND ((user_id <> '' AND list_contains(?, user_id)) OR (device_id <> '' AND list_contains(?, device_id)))`
		var n int64
		if err := e.db.QueryRowContext(ctx, `SELECT count(*)`+cond, uint64(projectID), env, userIDs, deviceIDs).Scan(&n); err != nil {
			return nil, fmt.Errorf("count %s: %w", table, err)
		}
		out[table] = n
		if n > 0 && !dryRun {
			if _, err := e.db.ExecContext(ctx, `DELETE`+cond, uint64(projectID), env, userIDs, deviceIDs); err != nil {
				return nil, fmt.Errorf("delete from %s: %w", table, err)
			}
		}
	}
	if !dryRun {
		e.db.ExecContext(ctx, `CHECKPOINT`)
	}
	return out, nil
}

// SyncAliases rewrites the project's merges in one transaction (store.AliasSyncer).
func (e *Events) SyncAliases(ctx context.Context, projectID int64, env string, pairs [][2]string) error {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_aliases WHERE project_id = ? AND environment = ?`, uint64(projectID), env); err != nil {
		return err
	}
	for _, p := range pairs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_aliases VALUES (?, ?, ?, ?)`, uint64(projectID), env, p[0], p[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// HasIDs (store.IDChecker): ids already stored since a time; ingested_at keeps the scan to recent rows.
func (e *Events) HasIDs(ctx context.Context, s store.Scope, ids []string, since time.Time) (map[string]bool, error) {
	out := map[string]bool{}
	rows, err := e.db.QueryContext(ctx, `SELECT CAST(id AS VARCHAR) FROM events WHERE project_id = ? AND environment = ? AND received_at >= ? AND list_contains(?, CAST(id AS VARCHAR))`,
		uint64(s.ProjectID), s.Environment, since.UTC(), ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		rows.Scan(&id)
		out[id] = true
	}
	return out, rows.Err()
}

// RecentIDs (store.RecentIDs) streams the ids ingested since a time.
func (e *Events) RecentIDs(ctx context.Context, since time.Time, fn func(id string)) error {
	rows, err := e.db.QueryContext(ctx, `SELECT CAST(id AS VARCHAR) FROM events WHERE received_at >= ?`, since.UTC())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			fn(id)
		}
	}
	return rows.Err()
}

// AppendImported (store.Importer) writes imported daily totals in one transaction.
func (e *Events) AppendImported(ctx context.Context, s store.Scope, importID string, rows []store.ImportedDay) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	conn, err := e.connector.Connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	app, err := duckdb.NewAppenderFromConn(conn, "", "imported_daily")
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := app.AppendRow(uint64(s.ProjectID), s.Environment, importID, r.Date, r.Dimension, r.Key,
			r.Visitors, r.Visits, r.Pageviews, r.Bounces, r.Duration, r.Events); err != nil {
			app.Close()
			return err
		}
	}
	return app.Close()
}

// DeleteImported (store.Importer) drops one import's rows.
func (e *Events) DeleteImported(ctx context.Context, s store.Scope, importID string) error {
	_, err := e.db.ExecContext(ctx, `DELETE FROM imported_daily WHERE project_id = ? AND environment = ? AND import_id = ?`, uint64(s.ProjectID), s.Environment, importID)
	return err
}

// FirstEventAt (store.Importer): when the project's own data begins.
func (e *Events) FirstEventAt(ctx context.Context, s store.Scope) (time.Time, bool, error) {
	var t sql.NullTime
	err := e.db.QueryRowContext(ctx, `SELECT min(timestamp) FROM events WHERE project_id = ? AND environment = ? AND NOT is_bot`, uint64(s.ProjectID), s.Environment).Scan(&t)
	return t.Time, t.Valid, err
}

// NativeStart is when the project's own data begins: its first event that was not imported.
func (e *Events) NativeStart(ctx context.Context, s store.Scope) (time.Time, bool, error) {
	var t sql.NullTime
	err := e.db.QueryRowContext(ctx, `SELECT min(timestamp) FROM events WHERE project_id = ? AND environment = ? AND NOT starts_with(lib, 'import:')`,
		uint64(s.ProjectID), s.Environment).Scan(&t)
	if err != nil || !t.Valid {
		return time.Time{}, false, err
	}
	return t.Time.UTC(), true, nil
}

// DeleteImportedEvents drops every event one import job added (they carry lib import:<source> and
// the job id as lib_version).
func (e *Events) DeleteImportedEvents(ctx context.Context, s store.Scope, jobID string) (int64, error) {
	res, err := e.db.ExecContext(ctx, `DELETE FROM events WHERE project_id = ? AND environment = ? AND starts_with(lib, 'import:') AND lib_version = ?`,
		uint64(s.ProjectID), s.Environment, jobID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	e.db.ExecContext(ctx, `CHECKPOINT`)
	return n, nil
}

/* ── read-back: a question over days moved to the team's own copy (PRD 39.7) ──
 * The plan's SQL reads "events". For days that now live only in the copy, "events" becomes this
 * server's rows plus the copy's Parquet files for those days, mapped to the same columns, so every
 * question works unchanged. A retried event already in the copy is counted once. */

var eventsRef = regexp.MustCompile(`(?i)\b(FROM|JOIN)(\s+)events\b`)
var withHead = regexp.MustCompile(`(?is)^\s*WITH(\s+RECURSIVE)?\s+`)

func sqlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// WithCopy rewrites a plan to read the copy's files alongside the events table.
func WithCopy(q string, files []string) string {
	// a retried event can sit both here and in the copy, or in two copy files: count it once
	cte := `events_all AS (SELECT * FROM events UNION ALL BY NAME SELECT c.* FROM (` + CopySelect(files) +
		`) c WHERE NOT EXISTS (SELECT 1 FROM events e WHERE e.id = c.id) QUALIFY row_number() OVER (PARTITION BY c.id ORDER BY c.received_at) = 1)`
	body := eventsRef.ReplaceAllString(q, "${1}${2}events_all")
	if m := withHead.FindStringIndex(body); m != nil {
		return body[:m[1]] + cte + ", " + body[m[1]:]
	}
	return "WITH " + cte + " " + body
}

// CopySelect reads a copy's Parquet files as rows of the events table
func CopySelect(files []string) string {
	list := make([]string, len(files))
	for i, f := range files {
		list[i] = sqlQuote(f)
	}
	return `SELECT
		CAST(uuid AS UUID) AS id, CAST(project_id AS UBIGINT) AS project_id, environment, event, timestamp, client_timestamp,
		_ingested_at AS received_at, ts_status, device_id, coalesce(user_id, '') AS user_id, coalesce(session_id, '') AS session_id,
		CASE WHEN tracking_mode = 1 THEN 'identified' ELSE 'consent_free' END AS tracking_mode, account_ids, properties,
		coalesce(country_code, '') AS country_code, coalesce(region_code, '') AS region_code, coalesce(city, '') AS city,
		coalesce(browser, '') AS browser, coalesce(browser_version, '') AS browser_version, coalesce(os, '') AS os,
		coalesce(os_version, '') AS os_version, coalesce(device_type, '') AS device_type, coalesce(referrer_domain, '') AS referrer_domain,
		coalesce(channel, '') AS channel, coalesce(utm_source, '') AS utm_source, coalesce(utm_medium, '') AS utm_medium,
		coalesce(utm_campaign, '') AS utm_campaign, is_bot, coalesce(lib, '') AS lib, coalesce(lib_version, '') AS lib_version,
		CAST(NULL AS VARCHAR) AS ip, CAST(NULL AS UUID) AS batch_id, coalesce(pathname, '') AS pathname, coalesce(host, '') AS host
		FROM read_parquet([` + strings.Join(list, ", ") + `], union_by_name = true)`
}
