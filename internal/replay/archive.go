package replay

// Finished recordings move to the server's own R2 bucket as one object each ("Your own
// Cloudflare" PRD 7.6). Chunks land on local disk as they arrive; once a recording has had no
// chunk for 30 minutes, its chunk files are packed, as stored, into one object and written with a
// single PUT, and the local files go. Playback reads that one object (cached a few minutes in
// memory) and serves each chunk from it, so the player's URLs do not change. A chunk that arrives
// after packing lands locally again and the next pass repacks. With no bucket set up, recordings
// stay on disk as before.

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Store is the bucket packed recordings go to.
type Store interface {
	Put(ctx context.Context, key string, b []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Archive holds the bucket and the pass settings.
type Archive struct {
	Bucket Store
	Idle   time.Duration // 0 = 30 minutes without a chunk
	// Ops counts R2 operations for the cost page: Class A (writes), Class B (reads), bytes written
	Ops func(ctx context.Context, classA, classB int, bytesIn int64)

	mu    sync.Mutex
	cache map[string]cached // key → the object, for a few minutes
}

type cached struct {
	pack *pack
	at   time.Time
}

const packMagic = "CLRP1\n"

type packEntry struct {
	File string `json:"f"`
	Off  int    `json:"o"`
	Len  int    `json:"n"`
}

type pack struct {
	index []packEntry
	data  []byte
}

func (p *pack) chunk(file string) ([]byte, bool) {
	for _, e := range p.index {
		if e.File == file {
			return p.data[e.Off : e.Off+e.Len], true
		}
	}
	return nil, false
}

// encodePack: magic, the index's length (4 bytes, big endian), the index as JSON, then the chunks
// as stored (zstd), one after another.
func encodePack(files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for f := range files {
		names = append(names, f)
	}
	sort.Strings(names)
	var idx []packEntry
	var data bytes.Buffer
	for _, f := range names {
		idx = append(idx, packEntry{File: f, Off: data.Len(), Len: len(files[f])})
		data.Write(files[f])
	}
	ij, _ := json.Marshal(idx)
	var out bytes.Buffer
	out.WriteString(packMagic)
	binary.Write(&out, binary.BigEndian, uint32(len(ij)))
	out.Write(ij)
	out.Write(data.Bytes())
	return out.Bytes()
}

func decodePack(b []byte) (*pack, error) {
	if len(b) < len(packMagic)+4 || string(b[:len(packMagic)]) != packMagic {
		return nil, errors.New("not a packed recording")
	}
	b = b[len(packMagic):]
	n := int(binary.BigEndian.Uint32(b[:4]))
	if 4+n > len(b) {
		return nil, errors.New("packed recording is cut short")
	}
	p := &pack{data: b[4+n:]}
	if err := json.Unmarshal(b[4:4+n], &p.index); err != nil {
		return nil, err
	}
	for _, e := range p.index {
		if e.Off < 0 || e.Len < 0 || e.Off+e.Len > len(p.data) {
			return nil, errors.New("packed recording index is out of range")
		}
	}
	return p, nil
}

func archiveKey(project int64, sid string) string {
	return fmt.Sprintf("replays/%d/%s.pack", project, sid)
}

func (a *Archive) count(ctx context.Context, ca, cb int, in int64) {
	if a.Ops != nil {
		a.Ops(ctx, ca, cb, in)
	}
}

func (a *Archive) load(ctx context.Context, key string) (*pack, error) {
	a.mu.Lock()
	if c, ok := a.cache[key]; ok && time.Since(c.at) < 5*time.Minute {
		a.mu.Unlock()
		return c.pack, nil
	}
	a.mu.Unlock()
	b, err := a.Bucket.Get(ctx, key)
	a.count(ctx, 0, 1, 0)
	if err != nil {
		return nil, err
	}
	p, err := decodePack(b)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	if a.cache == nil {
		a.cache = map[string]cached{}
	}
	for k, c := range a.cache { // keep the cache small: drop what is stale
		if time.Since(c.at) >= 5*time.Minute {
			delete(a.cache, k)
		}
	}
	if len(a.cache) < 64 {
		a.cache[key] = cached{pack: p, at: time.Now()}
	}
	a.mu.Unlock()
	return p, nil
}

func (a *Archive) forget(key string) {
	a.mu.Lock()
	delete(a.cache, key)
	a.mu.Unlock()
}

// archived: the recording's object key, if it has been packed
func (s *Service) archived(ctx context.Context, project int64, sid string) string {
	if s.Archive == nil {
		return ""
	}
	var key string
	s.Meta.QueryRowContext(ctx, `SELECT key FROM replay_archive WHERE project_id = ? AND session_id = ?`, project, sid).Scan(&key)
	return key
}

// readChunk: a chunk as stored (zstd), from local disk or else the packed object.
func (s *Service) readChunk(ctx context.Context, project int64, sid, file string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, strconv.FormatInt(project, 10), sid, file))
	if err == nil {
		return b, nil
	}
	key := s.archived(ctx, project, sid)
	if key == "" {
		return nil, err
	}
	p, err := s.Archive.load(ctx, key)
	if err != nil {
		return nil, err
	}
	c, ok := p.chunk(file)
	if !ok {
		return nil, os.ErrNotExist
	}
	return c, nil
}

// dropArchived removes a recording's packed object and its row.
func (s *Service) dropArchived(ctx context.Context, project int64, sid string) error {
	key := s.archived(ctx, project, sid)
	if key == "" {
		return nil
	}
	if err := s.Archive.Bucket.Delete(ctx, key); err != nil {
		return err
	}
	s.Archive.forget(key)
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM replay_archive WHERE project_id = ? AND session_id = ?`, project, sid)
	return err
}

// RunArchive packs finished recordings every 5 minutes.
func (s *Service) RunArchive(ctx context.Context) {
	if s.Archive == nil {
		return
	}
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		if n, err := s.ArchivePass(ctx); err != nil {
			slog.Warn("replay archive", "err", err, "packed", n)
		} else if n > 0 {
			slog.Info("replay archive", "packed", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ArchivePass packs every recording with local chunks and no chunk for Idle; it returns how many.
func (s *Service) ArchivePass(ctx context.Context) (int, error) {
	if s.Archive == nil {
		return 0, nil
	}
	s.init()
	idle := s.Archive.Idle
	if idle == 0 {
		idle = 30 * time.Minute
	}
	projects, _ := os.ReadDir(s.Dir)
	done := 0
	for _, pe := range projects {
		project, err := strconv.ParseInt(pe.Name(), 10, 64)
		if err != nil || !pe.IsDir() {
			continue
		}
		sessions, _ := os.ReadDir(filepath.Join(s.Dir, pe.Name()))
		for _, se := range sessions {
			if !se.IsDir() || !uuidRe.MatchString(se.Name()) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return done, err
			}
			ok, err := s.packOne(ctx, project, se.Name(), idle)
			if err != nil {
				return done, err
			}
			if ok {
				done++
			}
		}
	}
	return done, nil
}

func (s *Service) packOne(ctx context.Context, project int64, sid string, idle time.Duration) (bool, error) {
	dir := filepath.Join(s.Dir, strconv.FormatInt(project, 10), sid)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false, nil
	}
	files := map[string][]byte{}
	newest := time.Time{}
	for _, e := range ents {
		if e.IsDir() || filepath.Ext(e.Name()) != ".zst" || e.Name()[0] == '.' {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		files[e.Name()] = nil
	}
	if len(files) == 0 || time.Since(newest) < idle {
		return false, nil
	}
	// only chunks this project's rows name are packed: a stray file is never trusted
	rows, err := s.Events.QueryContext(ctx, `SELECT file FROM replay_chunks WHERE project_id = $1 AND session_id = $2`, project, sid)
	if err != nil {
		return false, err
	}
	named := map[string]bool{}
	for rows.Next() {
		var f string
		if rows.Scan(&f) == nil {
			named[f] = true
		}
	}
	rows.Close()
	if len(named) == 0 {
		return false, nil // the sweep removes folders no row names
	}
	key := archiveKey(project, sid)
	// a recording packed before and resumed: start from what is already in the bucket
	if old := s.archived(ctx, project, sid); old != "" {
		p, err := s.Archive.load(ctx, old)
		if err != nil {
			return false, fmt.Errorf("repack %s: %w", sid, err)
		}
		for _, e := range p.index {
			files[e.File] = p.data[e.Off : e.Off+e.Len]
		}
	}
	for f := range files {
		if !named[f] {
			delete(files, f)
			continue
		}
		if files[f] != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return false, err
		}
		files[f] = b
	}
	if len(files) == 0 {
		return false, nil
	}
	obj := encodePack(files)
	if err := s.Archive.Bucket.Put(ctx, key, obj); err != nil {
		return false, err
	}
	s.Archive.count(ctx, 1, 0, int64(len(obj)))
	s.Archive.forget(key)
	if _, err := s.Meta.ExecContext(ctx, `INSERT INTO replay_archive (project_id, session_id, key, bytes, chunks, archived_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id, session_id) DO UPDATE SET key = excluded.key, bytes = excluded.bytes, chunks = excluded.chunks, archived_at = excluded.archived_at`,
		project, sid, key, len(obj), len(files), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return false, err
	}
	// the object is in the bucket and the row names it: the local chunks can go
	for f := range files {
		os.Remove(filepath.Join(dir, f))
	}
	os.Remove(dir) // only if empty
	return true, nil
}

/* ── the server's own bucket ── */

// S3Bucket is an S3-compatible bucket (R2) reached with the operator's key.
type S3Bucket struct {
	cl     *minio.Client
	bucket string
}

// NewS3Bucket: endpoint like https://<account>.r2.cloudflarestorage.com.
func NewS3Bucket(endpoint, bucket, keyID, secret string) (*S3Bucket, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("replay bucket endpoint %q is not a URL", endpoint)
	}
	cl, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(keyID, secret, ""), Secure: u.Scheme != "http", Region: "auto"})
	if err != nil {
		return nil, err
	}
	return &S3Bucket{cl: cl, bucket: bucket}, nil
}

func (b *S3Bucket) Put(ctx context.Context, key string, data []byte) error {
	_, err := b.cl.PutObject(ctx, b.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return err
}

func (b *S3Bucket) Get(ctx context.Context, key string) ([]byte, error) {
	o, err := b.cl.GetObject(ctx, b.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer o.Close()
	return io.ReadAll(io.LimitReader(o, 512<<20))
}

func (b *S3Bucket) Delete(ctx context.Context, key string) error {
	return b.cl.RemoveObject(ctx, b.bucket, key, minio.RemoveObjectOptions{})
}

// DeletePrefix removes everything under a prefix (a share card's pictures, a removed site's)
func (b *S3Bucket) DeletePrefix(ctx context.Context, prefix string) error {
	for o := range b.cl.ListObjects(ctx, b.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return o.Err
		}
		if err := b.Delete(ctx, o.Key); err != nil {
			return err
		}
	}
	return nil
}
