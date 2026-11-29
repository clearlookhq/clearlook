package tiny

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* The raw batch log (PRD 32.6.6): every accepted batch, durable before capture answers 200.
 *
 *   file     batchlog/{yyyy}/{mm}/{dd}/{hh}/{seq}.log, append-only; a new file each hour or at 64 MB
 *   record   "PBL1" · version 1 · header_len u32 · payload_len u32 · crc32c(header+payload) u32 · header · payload
 *   commit   records arriving within 5 ms share one fsync (group commit)
 *   location "{relative file}:{offset}", kept in batch_log_index by the caller
 *   retention 7 days, then whole hour directories go
 */

const (
	magic        = "PBL1"
	recordHeader = 4 + 1 + 4 + 4 + 4
	rotateBytes  = 64 << 20
	commitWindow = 5 * time.Millisecond
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

type pending struct {
	header  []byte
	payload []byte
	done    chan result
}

type result struct {
	location string
	err      error
}

// BatchLog writes records through one goroutine that group-commits.
type BatchLog struct {
	dir    string
	in     chan pending
	stop   chan struct{}
	closed sync.WaitGroup

	file    *os.File
	rel     string
	hour    string
	seq     int
	written int64
}

// OpenBatchLog starts the writer under dir/batchlog.
func OpenBatchLog(dir string) (*BatchLog, error) {
	b := &BatchLog{dir: filepath.Join(dir, "batchlog"), in: make(chan pending, 1024), stop: make(chan struct{})}
	if err := os.MkdirAll(b.dir, 0o750); err != nil {
		return nil, err
	}
	b.closed.Add(1)
	go b.loop()
	return b, nil
}

// Append stores one record durably and returns its location.
func (b *BatchLog) Append(ctx context.Context, h store.BatchHeader, payload []byte) (string, error) {
	hb, err := json.Marshal(h)
	if err != nil {
		return "", err
	}
	p := pending{header: hb, payload: payload, done: make(chan result, 1)}
	select {
	case b.in <- p:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	select {
	case r := <-p.done:
		return r.location, r.err
	case <-ctx.Done():
		// the write may still land; the worker's idempotency makes that harmless
		return "", ctx.Err()
	}
}

func (b *BatchLog) loop() {
	defer b.closed.Done()
	for {
		var group []pending
		select {
		case p := <-b.in:
			group = append(group, p)
		case <-b.stop:
			if b.file != nil {
				b.file.Sync()
				b.file.Close()
			}
			return
		}
		// gather whatever else arrives inside the commit window
		timer := time.NewTimer(commitWindow)
	gather:
		for {
			select {
			case p := <-b.in:
				group = append(group, p)
			case <-timer.C:
				break gather
			}
		}
		locs := make([]string, len(group))
		var err error
		for i, p := range group {
			if locs[i], err = b.write(p); err != nil {
				break
			}
		}
		if err == nil && b.file != nil {
			err = b.file.Sync()
		}
		for i, p := range group {
			if err != nil {
				p.done <- result{err: fmt.Errorf("batch log: %w", err)}
			} else {
				p.done <- result{location: locs[i]}
			}
		}
	}
}

func (b *BatchLog) write(p pending) (string, error) {
	now := time.Now().UTC()
	hour := now.Format("2006/01/02/15")
	if b.file == nil || hour != b.hour || b.written >= rotateBytes {
		if err := b.rotate(hour); err != nil {
			return "", err
		}
	}
	frame := make([]byte, recordHeader)
	copy(frame, magic)
	frame[4] = 1
	binary.LittleEndian.PutUint32(frame[5:], uint32(len(p.header)))
	binary.LittleEndian.PutUint32(frame[9:], uint32(len(p.payload)))
	crc := crc32.Update(crc32.Checksum(p.header, castagnoli), castagnoli, p.payload)
	binary.LittleEndian.PutUint32(frame[13:], crc)
	offset := b.written
	for _, part := range [][]byte{frame, p.header, p.payload} {
		n, err := b.file.Write(part)
		b.written += int64(n)
		if err != nil {
			return "", err
		}
	}
	return b.rel + ":" + strconv.FormatInt(offset, 10), nil
}

func (b *BatchLog) rotate(hour string) error {
	if b.file != nil {
		b.file.Sync()
		b.file.Close()
	}
	dir := filepath.Join(b.dir, filepath.FromSlash(hour))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if hour != b.hour {
		b.seq = 0
		// continue after any files an earlier run left in this hour
		if entries, err := os.ReadDir(dir); err == nil {
			b.seq = len(entries)
		}
	} else {
		b.seq++
	}
	b.hour = hour
	b.rel = filepath.ToSlash(filepath.Join(hour, fmt.Sprintf("%06d.log", b.seq)))
	f, err := os.OpenFile(filepath.Join(b.dir, filepath.FromSlash(b.rel)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	st, _ := f.Stat()
	b.file, b.written = f, st.Size()
	return nil
}

// Read returns the record at a location, checking its CRC.
func (b *BatchLog) Read(_ context.Context, location string) (store.BatchHeader, []byte, error) {
	var h store.BatchHeader
	i := strings.LastIndexByte(location, ':')
	if i < 0 {
		return h, nil, fmt.Errorf("bad batch location %q", location)
	}
	offset, err := strconv.ParseInt(location[i+1:], 10, 64)
	if err != nil {
		return h, nil, err
	}
	f, err := os.Open(filepath.Join(b.dir, filepath.FromSlash(location[:i])))
	if err != nil {
		return h, nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return h, nil, err
	}
	r := bufio.NewReader(f)
	frame := make([]byte, recordHeader)
	if _, err := io.ReadFull(r, frame); err != nil {
		return h, nil, err
	}
	if string(frame[:4]) != magic {
		return h, nil, errors.New("batch log: not a record start")
	}
	hl, pl := binary.LittleEndian.Uint32(frame[5:]), binary.LittleEndian.Uint32(frame[9:])
	body := make([]byte, hl+pl)
	if _, err := io.ReadFull(r, body); err != nil {
		return h, nil, err
	}
	if crc32.Checksum(body, castagnoli) != binary.LittleEndian.Uint32(frame[13:]) {
		return h, nil, errors.New("batch log: checksum mismatch")
	}
	if err := json.Unmarshal(body[:hl], &h); err != nil {
		return h, nil, err
	}
	return h, body[hl:], nil
}

// Sweep deletes hour directories older than days.
func (b *BatchLog) Sweep(days int) {
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	filepath.WalkDir(b.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == b.dir {
			return nil
		}
		rel, _ := filepath.Rel(b.dir, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 4 {
			return nil
		}
		t, err := time.Parse("2006/01/02/15", strings.Join(parts, "/"))
		if err == nil && t.Add(time.Hour).Before(cutoff) && strings.Join(parts, "/") != b.hour {
			os.RemoveAll(path)
			return filepath.SkipDir
		}
		return nil
	})
}

// Close flushes and stops the writer.
func (b *BatchLog) Close() error {
	close(b.stop)
	b.closed.Wait()
	return nil
}

/* ── in-process queue (PRD 32.8.1) ── */

// Queue is a bounded channel of batch pointers. Pointers are also in batch_log_index, so a crash
// loses nothing: on start, unprocessed rows are pushed again.
type Queue struct {
	ch chan store.QueueMessage
}

func NewQueue(bound int) *Queue { return &Queue{ch: make(chan store.QueueMessage, bound)} }

func (q *Queue) Push(_ context.Context, m store.QueueMessage) error {
	select {
	case q.ch <- m:
		return nil
	default:
		return store.ErrFull
	}
}

func (q *Queue) Pop(ctx context.Context) (store.QueueMessage, error) {
	select {
	case m := <-q.ch:
		return m, nil
	case <-ctx.Done():
		return store.QueueMessage{}, ctx.Err()
	}
}

func (q *Queue) Depth() int { return len(q.ch) }
