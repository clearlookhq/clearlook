// Package ingest is the worker pipeline (PRD 6.3 steps 7 to 10, 32.3):
//
//	pointer → read the batch from the log → dedup by event id (24 h) → drop blocked ids →
//	sessions (30 min idle, 24 h max) → identity links → append to the event store → mark processed
//
// A batch that fails stays unprocessed in batch_log_index and is retried; Append is idempotent per
// batch, so a retry or a replay never stores a row twice.
package ingest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"github.com/clearlookhq/clearlook/internal/leads"
	"github.com/clearlookhq/clearlook/internal/revenue"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/clearlookhq/clearlook/internal/calm"
	"github.com/clearlookhq/clearlook/internal/capture"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/google/uuid"
	"github.com/klauspost/compress/zstd"
)

const (
	sessionIdle = 30 * time.Minute
	sessionMax  = 24 * time.Hour
	dedupTTL    = 24 * time.Hour
)

// Counters for /metrics: batches stored, events stored, batches that failed and will retry.
var Stats struct {
	Batches, Events, Failed atomic.Int64
}

type Worker struct {
	Meta   store.MetaStore
	Events store.EventStore
	Log    store.BatchLog
	Queue  store.Queue

	// Handlers process batch kinds other than analytics events (e.g. "errors"); raw is the NDJSON.
	Handlers map[string]func(ctx context.Context, m store.QueueMessage, raw []byte) error

	// Blocked names the user and device ids an erasure said to keep out (block future events).
	Blocked func(ctx context.Context, projectID int64, ids []string) map[string]bool

	// Background says a project's batches are the server's own (a sample being filled): they wait
	// briefly while people's pages are being answered
	Background func(projectID int64) bool

	catchup     map[string]bool // batches left from before the restart, not yet processed
	catchupFrom time.Time
	catchupN    int

	dec      *zstd.Decoder
	mu       sync.Mutex
	seen     *dedup // event ids of the last 24 h
	sessions map[string]*session
}

type session struct {
	id          string
	start, last int64
}

// Run processes batches until ctx ends. Batches left unprocessed by an earlier run go first.
func (w *Worker) Run(ctx context.Context) {
	// one small decoder: batches are at most a few MB, so no big windows or parallel decoders
	w.dec, _ = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxWindow(8<<20))
	w.seen = newDedup()
	if r, ok := w.Events.(store.RecentIDs); ok {
		var ids []string
		if err := r.RecentIDs(ctx, time.Now().Add(-dedupTTL), func(id string) { ids = append(ids, id) }); err != nil {
			slog.Warn("ingest: could not load recent ids for dedup", "err", err)
		}
		w.seen.warm(ids)
	}
	w.sessions = map[string]*session{}
	w.requeue(ctx)
	go w.sweep(ctx)
	go w.replays(ctx)
	for {
		m, err := w.Queue.Pop(ctx)
		if err != nil {
			return
		}
		// the server's own work steps aside for people: the catch-up after a restart also runs at
		// about half a core; a sample (someone is waiting for it) only waits for pages being answered.
		// Visitors' events are never held back.
		catchup := w.catchup[m.BatchID]
		if catchup {
			calm.Yield(ctx, 2*time.Second)
		} else if w.Background != nil && w.Background(m.ProjectID) {
			calm.Yield(ctx, 500*time.Millisecond)
		}
		t0 := time.Now()
		err = w.process(ctx, m)
		if catchup {
			calm.Pace(ctx, t0)
		}
		if w.catchup[m.BatchID] {
			delete(w.catchup, m.BatchID)
			if len(w.catchup) == 0 {
				slog.Info("ingest: caught up after the restart", "batches", w.catchupN, "took", time.Since(w.catchupFrom).Round(100*time.Millisecond))
			}
		}
		if err != nil {
			Stats.Failed.Add(1)
			slog.Error("ingest: batch failed; it stays in the log and is retried", "batch", m.BatchID, "err", err)
			go func() {
				select {
				case <-time.After(5 * time.Second):
					w.Queue.Push(context.Background(), m)
				case <-ctx.Done():
				}
			}()
		}
	}
}

// requeue pushes every batch the index says was stored but not processed.
func (w *Worker) requeue(ctx context.Context) {
	rows, err := w.Meta.DB().QueryContext(ctx, `SELECT batch_id, project_id, environment, kind, location, item_count, replay > 0 FROM batch_log_index WHERE processed_at IS NULL ORDER BY received_at`)
	if err != nil {
		slog.Error("ingest: cannot read the batch index", "err", err)
		return
	}
	defer rows.Close()
	n := 0
	w.catchup, w.catchupFrom = map[string]bool{}, time.Now()
	for rows.Next() {
		var m store.QueueMessage
		rows.Scan(&m.BatchID, &m.ProjectID, &m.Environment, &m.Kind, &m.Location, &m.Count, &m.Replay)
		if w.Queue.Push(ctx, m) == nil {
			w.catchup[m.BatchID] = true
			n++
		}
	}
	w.catchupN = n
	if n > 0 {
		slog.Info("ingest: picked up batches from before the restart", "batches", n)
	}
}

// replays queues batches `platform ingest replay` marked, every 30 seconds
func (w *Worker) replays(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		w.QueueReplays(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// QueueReplays pushes the batches marked for replay and not yet queued.
func (w *Worker) QueueReplays(ctx context.Context) int {
	rows, err := w.Meta.DB().QueryContext(ctx, `SELECT batch_id, project_id, environment, kind, location, item_count FROM batch_log_index WHERE replay = 1 ORDER BY received_at LIMIT 1000`)
	if err != nil {
		return 0
	}
	var ms []store.QueueMessage
	for rows.Next() {
		m := store.QueueMessage{Replay: true}
		rows.Scan(&m.BatchID, &m.ProjectID, &m.Environment, &m.Kind, &m.Location, &m.Count)
		ms = append(ms, m)
	}
	rows.Close()
	n := 0
	for _, m := range ms {
		if w.Queue.Push(ctx, m) == nil {
			w.Meta.DB().ExecContext(ctx, `UPDATE batch_log_index SET replay = 2 WHERE batch_id = ?`, m.BatchID)
			n++
		}
	}
	if n > 0 {
		slog.Info("ingest: replaying batches", "batches", n)
	}
	return n
}

func (w *Worker) process(ctx context.Context, m store.QueueMessage) error {
	_, payload, err := w.Log.Read(ctx, m.Location)
	if err != nil {
		return err
	}
	raw, err := w.dec.DecodeAll(payload, nil)
	if err != nil {
		return err
	}
	if m.Kind != "events" && m.Kind != "" {
		h := w.Handlers[m.Kind]
		if h == nil {
			return nil // nothing here handles it yet; it stays in the log for a later version
		}
		if err := h(ctx, m, raw); err != nil {
			return err
		}
		_, err = w.Meta.DB().ExecContext(ctx, `UPDATE batch_log_index SET processed_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE batch_id = ?`, m.BatchID)
		return err
	}
	var all []store.Event
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for sc.Scan() {
		var e store.Event
		if err := json.Unmarshal(sc.Bytes(), &e); err == nil {
			all = append(all, e)
		}
	}

	// 7. dedup: the same id twice in 24 h is stored once (dedup.go). A filter's "maybe" is checked
	// against the store; if storing fails below, the ids are forgotten so the retry is not a duplicate.
	ids := make([]string, len(all))
	for i, e := range all {
		ids[i] = e.ID
	}
	dup, maybe := w.seen.check(ids)
	if m.Replay {
		// a replay is checked against the store itself, over the batch's own time, not the 24-hour filter
		dup, maybe = make([]bool, len(ids)), make([]bool, len(ids))
		for i := range maybe {
			maybe[i] = true
		}
	}
	var confirm []string
	for i := range all {
		if maybe[i] {
			confirm = append(confirm, all[i].ID)
		}
	}
	stored := map[string]bool{}
	if len(confirm) > 0 {
		if hc, ok := w.Events.(store.IDChecker); ok {
			since := time.Now().Add(-dedupTTL)
			if m.Replay {
				since = time.UnixMilli(minReceived(all)).Add(-time.Minute)
			}
			got, err := hc.HasIDs(ctx, store.Scope{ProjectID: m.ProjectID, Environment: m.Environment}, confirm, since)
			if err != nil && m.Replay {
				return err // never replay blind: it could store events twice
			}
			if err == nil {
				stored = got
			}
		}
	}
	fresh := all[:0]
	var kept []string
	for i, e := range all {
		if dup[i] || (maybe[i] && stored[e.ID]) {
			continue
		}
		fresh = append(fresh, e)
		kept = append(kept, e.ID)
	}
	ok := false
	defer func() {
		if !ok {
			w.seen.forget(kept)
		}
	}()

	// erased people who asked to stay out: their events are dropped before anything is stored
	if w.Blocked != nil && len(fresh) > 0 {
		var ids []string
		for _, e := range fresh {
			if e.UserID != "" {
				ids = append(ids, e.UserID)
			}
			if e.DeviceID != "" {
				ids = append(ids, e.DeviceID)
			}
		}
		if bl := w.Blocked(ctx, m.ProjectID, ids); len(bl) > 0 {
			kept := fresh[:0]
			for _, e := range fresh {
				if !bl[e.UserID] && !bl[e.DeviceID] {
					kept = append(kept, e)
				}
			}
			fresh = kept
		}
	}

	// 8. enrich
	for i := range fresh {
		if capture.BlockedIDs[strings.ToLower(strings.TrimSpace(fresh[i].UserID))] {
			fresh[i].UserID = ""
		}
	}
	w.assignSessions(m, fresh)
	if err := w.linkIdentities(ctx, m, fresh); err != nil {
		return err
	}
	// where each visitor came from, kept past the raw events (revenue by source)
	if err := revenue.RecordTouches(ctx, w.Meta.DB(), m.ProjectID, m.Environment, fresh); err != nil {
		return err
	}
	revenue.RecordSurvey(ctx, w.Meta.DB(), m.ProjectID, m.Environment, fresh)
	if err := revenue.RecordPaymentRefs(ctx, w.Meta.DB(), m.ProjectID, m.Environment, fresh); err != nil {
		return err
	}
	// a lead form's answers meet their visit
	if err := leads.Link(ctx, w.Meta.DB(), m.ProjectID, fresh); err != nil {
		return err
	}

	// 9. insert. A replay stores under a fresh batch id: the store keeps each batch id once, and
	// this batch's id is already there from the first time
	batchID := m.BatchID
	if m.Replay {
		batchID = uuid.NewString()
	}
	if _, err := w.Events.Append(ctx, batchID, store.Scope{ProjectID: m.ProjectID, Environment: m.Environment}, fresh); err != nil {
		return err
	}
	ok = true
	Stats.Batches.Add(1)
	Stats.Events.Add(int64(len(fresh)))
	if m.Replay {
		w.seen.warm(kept)
		slog.Info("ingest: replayed a batch", "batch", m.BatchID, "events", len(all), "restored", len(fresh))
	}
	_, err = w.Meta.DB().ExecContext(ctx, `UPDATE batch_log_index SET processed_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'), replay = 0 WHERE batch_id = ?`, m.BatchID)
	return err
}

// assignSessions gives events without a session id one: a visit ends after 30 minutes idle or 24 hours.
func (w *Worker) assignSessions(m store.QueueMessage, events []store.Event) {
	idx := make([]int, len(events))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return events[idx[a]].Timestamp < events[idx[b]].Timestamp })
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, i := range idx {
		e := &events[i]
		if e.SessionID != "" {
			continue
		}
		k := key(m.ProjectID, m.Environment, e.DeviceID)
		s := w.sessions[k]
		if s == nil || e.Timestamp-s.last > sessionIdle.Milliseconds() || e.Timestamp-s.start > sessionMax.Milliseconds() {
			s = &session{id: uuid.Must(uuid.NewV7()).String(), start: e.Timestamp, last: e.Timestamp}
			w.sessions[k] = s
		} else if e.Timestamp > s.last {
			s.last = e.Timestamp
		}
		e.SessionID = s.id
	}
}

// linkIdentities: $identify links a device to a user; MetaStore is the source of truth (PRD 7.4).
func (w *Worker) linkIdentities(ctx context.Context, m store.QueueMessage, events []store.Event) error {
	for _, e := range events {
		if e.Event != "$identify" || e.UserID == "" || e.DeviceID == "" {
			continue
		}
		if _, err := w.Meta.DB().ExecContext(ctx, `INSERT INTO device_user_links (project_id, environment, device_id, user_id, linked_at, source) VALUES (?, ?, ?, ?, ?, 'identify') ON CONFLICT DO NOTHING`,
			m.ProjectID, m.Environment, e.DeviceID, e.UserID, time.UnixMilli(e.Timestamp).UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return nil
}

// sweep forgets dedup ids after 24 h and sessions after they can no longer continue.
func (w *Worker) sweep(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now().UnixMilli()
		w.mu.Lock()
		for k, s := range w.sessions {
			if now-s.last > sessionIdle.Milliseconds()+60_000 {
				delete(w.sessions, k)
			}
		}
		w.mu.Unlock()
	}
}

func key(p int64, env, device string) string {
	var b strings.Builder
	b.WriteString(env)
	b.WriteByte('|')
	b.WriteString(device)
	b.WriteByte('|')
	b.WriteString(strconv.FormatInt(p, 10))
	return b.String()
}

func minReceived(es []store.Event) int64 {
	var lo int64
	for _, e := range es {
		t := e.ReceivedAt
		if t == 0 {
			t = e.Timestamp
		}
		if lo == 0 || (t > 0 && t < lo) {
			lo = t
		}
	}
	if lo == 0 {
		lo = time.Now().Add(-8 * 24 * time.Hour).UnixMilli()
	}
	return lo
}
