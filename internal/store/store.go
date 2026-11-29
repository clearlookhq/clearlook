// Package store holds the storage contracts every role talks through (PRD 32.5).
//
// Tiny mode (one process): SQLite for configuration and identity, embedded
// DuckDB for events, the disk for blobs, an append-only batch log and an
// in-process queue. Scale mode: Postgres, ClickHouse, S3 and a Postgres queue.
// Only internal/store/tiny and internal/store/scale import database drivers.
package store

import (
	"context"
	"database/sql"
	"time"
)

// Scope: every event read carries a project and an environment.
type Scope struct {
	ProjectID   int64
	Environment string
}

// Event is one accepted, enriched event as capture hands it to the worker.
// The IP is gone by now; only the visitor hash or the SDK's device id is kept.
type Event struct {
	ID              string            `json:"id"`
	Event           string            `json:"event"`
	Timestamp       int64             `json:"timestamp"` // ms since epoch, corrected (PRD 6.3.4)
	ClientTimestamp int64             `json:"client_timestamp"`
	ReceivedAt      int64             `json:"received_at"`
	TsStatus        string            `json:"ts_status"`
	DeviceID        string            `json:"device_id"`
	UserID          string            `json:"user_id"`
	SessionID       string            `json:"session_id"`
	TrackingMode    string            `json:"tracking_mode"`
	AccountIDs      map[string]string `json:"account_ids"`
	Properties      map[string]any    `json:"properties"`
	CountryCode     string            `json:"country_code"`
	RegionCode      string            `json:"region_code"`
	City            string            `json:"city"`
	Browser         string            `json:"browser"`
	BrowserVersion  string            `json:"browser_version"`
	OS              string            `json:"os"`
	OSVersion       string            `json:"os_version"`
	DeviceType      string            `json:"device_type"`
	ReferrerDomain  string            `json:"referrer_domain"`
	Channel         string            `json:"channel"`
	UTMSource       string            `json:"utm_source"`
	UTMMedium       string            `json:"utm_medium"`
	UTMCampaign     string            `json:"utm_campaign"`
	IsBot           bool              `json:"is_bot"`
	Lib             string            `json:"lib"`
	LibVersion      string            `json:"lib_version"`
}

// UptimeCheck is one check result from one probe; the same columns as ClickHouse uptime_checks.
type UptimeCheck struct {
	ProjectID     int64
	MonitorID     string
	ProbeID       string
	TS            time.Time
	OK            bool
	Status        string // up | degraded | fail
	Cause         string
	HTTPStatus    int
	DNSMs         *int
	ConnectMs     *int
	TLSMs         *int
	TTFBMs        *int
	TotalMs       int
	ResolvedIP    string
	Error         string
	BodyExcerpt   string
	HeartbeatKind string // '' | success | start | fail
}

// ErrorRow is one stored error event (a burst of identical ones is one row with Occurrences).
type ErrorRow struct {
	ID, Environment, IssueID, Fingerprint, ExceptionType, Message, Frames, Level, Release, Platform, Source string
	TraceID, SpanID, RequestID, SessionID, ReplayID, DeviceID, UserID, Properties                           string
	ProjectID                                                                                               int64
	Timestamp, ReceivedAt                                                                                   time.Time
	Handled                                                                                                 *bool
	Occurrences                                                                                             int
}

// Plan is a compiled, parameterised read. Only internal/query builds plans;
// no screen or role passes SQL of its own (PRD 6.4).
type Plan struct {
	SQL  string
	Args []any
	// what the plan reads, when known: the store adds the team's own copy for days that were
	// moved there (PRD 39.7); zero times mean "only what is here"
	ProjectID int64
	From, To  time.Time
}

// Limits bound one read.
type Limits struct {
	Timeout time.Duration
	MaxRows int
}

// Row is one result row, column name to value, as the UI expects it.
type Row = map[string]any

// EventStore holds immutable rows: events now; error events, uptime results
// and link clicks as those features land.
type EventStore interface {
	// Append writes the events of one batch. The same batch id twice stores nothing twice.
	Append(ctx context.Context, batchID string, s Scope, rows []Event) (int, error)
	// Query runs compiled plans and returns one row set per plan.
	Query(ctx context.Context, plans []Plan, lim Limits) ([][]Row, error)
	// AppendErrors writes error events; one batch id stores once (PRD 14.6).
	AppendErrors(ctx context.Context, batchID string, rows []ErrorRow) error
	// AppendChecks writes uptime check results (PRD 26.10).
	AppendChecks(ctx context.Context, rows []UptimeCheck) error
	// Engine names the store for result metadata ("duckdb", "clickhouse").
	Engine() string
	Close() error
}

// Eraser removes one person's rows from the event store (PRD 7.6). With dryRun it only counts.
// Counts are per table. Every implementation must cover each table that holds user or device ids.
type Eraser interface {
	ErasePeople(ctx context.Context, projectID int64, env string, userIDs, deviceIDs []string, dryRun bool) (map[string]int64, error)
}

// IDChecker says which of these event ids are already stored since a time (dedup confirmation).
type IDChecker interface {
	HasIDs(ctx context.Context, s Scope, ids []string, since time.Time) (map[string]bool, error)
}

// RecentIDs lists every event id ingested since a time (all projects), so the ingest worker's
// 24-hour dedup survives a restart.
type RecentIDs interface {
	RecentIDs(ctx context.Context, since time.Time, fn func(id string)) error
}

// ImportedDay is one day's totals for one dimension value, from another tool's export (PRD 9.13).
type ImportedDay struct {
	Date                                                   time.Time
	Dimension, Key                                         string
	Visitors, Visits, Pageviews, Bounces, Duration, Events int64
}

// Importer stores and removes imported history, and says where a project's own data begins.
type Importer interface {
	AppendImported(ctx context.Context, s Scope, importID string, rows []ImportedDay) error
	DeleteImported(ctx context.Context, s Scope, importID string) error
	FirstEventAt(ctx context.Context, s Scope) (time.Time, bool, error)
}

// EventImporter holds event-level history from other tools (PRD 9.13): rows carry lib
// import:<source> and the job id, so a job can be dropped whole and native data told apart.
type EventImporter interface {
	NativeStart(ctx context.Context, s Scope) (time.Time, bool, error)
	DeleteImportedEvents(ctx context.Context, s Scope, jobID string) (int64, error)
	HasIDs(ctx context.Context, s Scope, ids []string, since time.Time) (map[string]bool, error)
	Append(ctx context.Context, batchID string, s Scope, rows []Event) (int, error)
}

// AliasSyncer replaces the event store's copy of a project's person merges (from_user_id → to_user_id).
type AliasSyncer interface {
	SyncAliases(ctx context.Context, projectID int64, env string, pairs [][2]string) error
}

// MetaStore holds configuration and the identity source of truth.
// Statements use ? placeholders; the scale backend rebinds them for Postgres.
type MetaStore interface {
	DB() *sql.DB
	Tx(ctx context.Context, fn func(tx *sql.Tx) error) error
	Dialect() string // "sqlite" or "postgres"
	Close() error
}

// QueueMessage is a pointer to a stored batch, never the payload (under 1 KB).
type QueueMessage struct {
	BatchID     string `json:"batch_id"`
	ProjectID   int64  `json:"project_id"`
	Environment string `json:"environment"`
	Kind        string `json:"kind"`     // "events"
	Location    string `json:"location"` // where the batch log holds it
	Count       int    `json:"count"`
	Replay      bool   `json:"replay,omitempty"` // run again on purpose (ingest replay): dedup against the store
}

// Queue carries batch pointers from capture to the worker.
type Queue interface {
	// Push refuses with ErrFull when the queue is over its bound (capture answers 429).
	Push(ctx context.Context, m QueueMessage) error
	// Pop blocks until a message arrives or ctx ends.
	Pop(ctx context.Context) (QueueMessage, error)
	Depth() int
}

// BatchLog is the replayable record of every accepted batch (PRD 32.6.6).
type BatchLog interface {
	// Append stores one batch durably and returns where it lives; capture answers only after it returns.
	Append(ctx context.Context, h BatchHeader, payload []byte) (string, error)
	Read(ctx context.Context, location string) (BatchHeader, []byte, error)
	Close() error
}

// BatchHeader describes a record in the batch log.
type BatchHeader struct {
	BatchID     string `json:"batch_id"`
	ProjectID   int64  `json:"project_id"`
	Environment string `json:"environment"`
	Kind        string `json:"kind"`
	ReceivedAt  string `json:"received_at"`
	ItemCount   int    `json:"item_count"`
	Encoding    string `json:"encoding"` // "ndjson+zstd"
	Endpoint    string `json:"ingest_endpoint"`
}

type errFull struct{}

func (errFull) Error() string { return "the ingest queue is full" }

// ErrFull: the queue is at its bound; nothing was stored.
var ErrFull error = errFull{}
