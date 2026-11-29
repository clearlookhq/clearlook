// Package backup copies an install to S3-compatible storage every night and brings it back
// (PRD 34.4.5, AV-36, RP-10).
//
//	hourly    the settings database (an online copy), the instance key and the last 2 hours of the
//	          batch log, so settings lose at most an hour and recent events can be replayed
//	nightly   the settings database, the event store (exported table by table), the last 7 days
//	          of the batch log, replay recordings, source maps and the instance key
//	weekly    Sunday's nightly copy, kept longer
//	format    one tar, zstd-compressed, encrypted with age to the operator's public key (the
//	          private key stays with the operator, off the VM) and to this server's own test key,
//	          which only the weekly restore test uses and which is never itself backed up
//	keep      48 hourly, 7 nightly and 4 weekly copies; older ones are deleted after each run
//	restore   `platform restore` fills an empty data directory from the newest nightly copy, then
//	          lays the newest hourly settings on top (or restores a named copy)
//	test      every Monday the server restores the newest copy into a scratch folder and checks it
//	          (schedule.go); a failure emails the install's admins
package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Config says where backups go. URL is s3://bucket/prefix; Endpoint the provider's S3 host
// (s3.us-west-004.backblazeb2.com for Backblaze B2).
type Config struct {
	URL, Endpoint, Region string
	AccessKey, SecretKey  string
	Recipient             string // age public key, age1…
}

// Ready says whether backups are set up.
func (c Config) Ready() bool {
	return c.URL != "" && c.Endpoint != "" && c.AccessKey != "" && c.SecretKey != ""
}

func (c Config) bucket() (*minio.Client, string, string, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Scheme != "s3" || u.Host == "" {
		return nil, "", "", errors.New("the backup address must look like s3://bucket/folder")
	}
	host := strings.TrimPrefix(strings.TrimPrefix(c.Endpoint, "https://"), "http://")
	cl, err := minio.New(host, &minio.Options{Creds: credentials.NewStaticV4(c.AccessKey, c.SecretKey, ""), Secure: !strings.HasPrefix(c.Endpoint, "http://"), Region: c.Region})
	if err != nil {
		return nil, "", "", err
	}
	prefix := strings.Trim(u.Path, "/")
	if prefix != "" {
		prefix += "/"
	}
	return cl, u.Host, prefix, nil
}

// Service runs the nightly backup.
type Service struct {
	Cfg     Config
	DataDir string
	Meta    *sql.DB
	Events  *sql.DB // the event store (DuckDB); nil skips it
	// Mail tells the install's admins when a backup or the restore test fails (nil = log only)
	Mail func(ctx context.Context, to []string, subject, body string) error
	now  func() time.Time
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

// Result is what the last run did, kept in instance_state for the operator's screen.
type Result struct {
	At     string `json:"at"`
	Name   string `json:"name,omitempty"`
	Bytes  int64  `json:"bytes"`
	Weekly bool   `json:"weekly"`
	Kind   string `json:"kind,omitempty"` // hourly, daily or weekly
	Error  string `json:"error,omitempty"`
}

// Backup makes one full copy now (the weekly kind when asked) and prunes old ones.
func (s *Service) Backup(ctx context.Context, weekly bool) Result {
	if weekly {
		return s.Take(ctx, "weekly")
	}
	return s.Take(ctx, "daily")
}

// Take makes one copy of a kind: hourly (settings only), daily or weekly (everything).
func (s *Service) Take(ctx context.Context, kind string) Result {
	weekly := kind == "weekly"
	res := Result{At: s.clock().Format(time.RFC3339), Weekly: weekly, Kind: kind}
	fail := func(err error) Result {
		res.Error = err.Error()
		s.record(ctx, res)
		return res
	}
	if s.Cfg.Recipient == "" {
		return fail(errors.New("no public key to encrypt to: set --backup-key-public (an age1… key)"))
	}
	recipient, err := age.ParseX25519Recipient(s.Cfg.Recipient)
	if err != nil {
		return fail(fmt.Errorf("the backup public key is not an age key: %w", err))
	}
	to := []age.Recipient{recipient}
	if tk, err := s.testKey(); err == nil {
		to = append(to, tk.Recipient())
	} else {
		slog.Warn("backup test key", "err", err)
	}
	cl, bucket, prefix, err := s.Cfg.bucket()
	if err != nil {
		return fail(err)
	}
	work, err := os.MkdirTemp(s.DataDir, "backup-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(work)

	// a consistent copy of the settings database while the server keeps writing
	if _, err := s.Meta.ExecContext(ctx, `VACUUM INTO ?`, filepath.Join(work, "meta.db")); err != nil {
		return fail(fmt.Errorf("settings database: %w", err))
	}
	if kind != "hourly" && s.Events != nil {
		dir := filepath.Join(work, "events-export")
		// the export needs more than the store's everyday budget (64 MB ran out on a small site);
		// give it room on one thread for the copy only, then put the budget back
		var mem string
		s.Events.QueryRowContext(ctx, `SELECT current_setting('memory_limit')`).Scan(&mem)
		s.Events.ExecContext(ctx, `SET memory_limit = '256MB'`)
		s.Events.ExecContext(ctx, `SET preserve_insertion_order = false`)
		defer func() {
			if mem != "" {
				s.Events.ExecContext(context.Background(), fmt.Sprintf(`SET memory_limit = '%s'`, strings.ReplaceAll(mem, "'", "")))
			}
			s.Events.ExecContext(context.Background(), `SET preserve_insertion_order = true`)
		}()
		if _, err := s.Events.ExecContext(ctx, fmt.Sprintf(`EXPORT DATABASE '%s' (FORMAT parquet, COMPRESSION zstd)`, strings.ReplaceAll(dir, "'", "''"))); err != nil {
			return fail(fmt.Errorf("event store: %w", err))
		}
	}

	res.Name = prefix + kind + "/" + s.clock().Format("2006-01-02T150405Z") + ".tar.zst.age"
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(s.pack(pw, work, kind, to...)) }()
	info, err := cl.PutObject(ctx, bucket, res.Name, pr, -1, minio.PutObjectOptions{ContentType: "application/octet-stream", PartSize: 16 << 20})
	pr.Close()
	if err != nil {
		return fail(fmt.Errorf("upload: %w", err))
	}
	res.Bytes = info.Size
	switch kind {
	case "hourly":
		s.prune(ctx, cl, bucket, prefix+"hourly/", 48)
	default:
		s.prune(ctx, cl, bucket, prefix+"daily/", 7)
		s.prune(ctx, cl, bucket, prefix+"weekly/", 4)
	}
	s.record(ctx, res)
	return res
}

// pack writes the tar: the copies made in work, then files from the data directory.
func (s *Service) pack(w io.Writer, work, kind string, to ...age.Recipient) error {
	enc, err := age.Encrypt(w, to...)
	if err != nil {
		return err
	}
	zw, err := zstd.NewWriter(enc, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)
	add := func(root, under string, keep func(path string, fi fs.FileInfo) bool) error {
		return filepath.Walk(root, func(path string, fi fs.FileInfo, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if fi.IsDir() || (keep != nil && !keep(path, fi)) {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			hdr := &tar.Header{Name: filepath.ToSlash(filepath.Join(under, rel)), Mode: 0o600, Size: fi.Size(), ModTime: fi.ModTime()}
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.CopyN(tw, f, fi.Size())
			return err
		})
	}
	since := s.clock().Add(-7 * 24 * time.Hour)
	if kind == "hourly" {
		since = s.clock().Add(-2 * time.Hour)
	}
	type step struct {
		root, under string
		keep        func(string, fs.FileInfo) bool
	}
	steps := []step{
		{work, "", nil},
		{filepath.Join(s.DataDir, "instance.key"), "instance.key", nil},
	}
	if kind != "hourly" {
		steps = append(steps, step{filepath.Join(s.DataDir, "blobs"), "blobs", nil}, step{filepath.Join(s.DataDir, "replays"), "replays", nil})
	}
	steps = append(steps, step{filepath.Join(s.DataDir, "batchlog"), "batchlog", func(_ string, fi fs.FileInfo) bool { return fi.ModTime().After(since) }})
	for _, st := range steps {
		if fi, err := os.Stat(st.root); err == nil && !fi.IsDir() {
			// a single file: name it as given
			if err := tw.WriteHeader(&tar.Header{Name: st.under, Mode: 0o600, Size: fi.Size(), ModTime: fi.ModTime()}); err != nil {
				return err
			}
			f, err := os.Open(st.root)
			if err != nil {
				return err
			}
			_, err = io.CopyN(tw, f, fi.Size())
			f.Close()
			if err != nil {
				return err
			}
			continue
		}
		if err := add(st.root, st.under, st.keep); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return enc.Close()
}

// prune keeps the newest n copies under a prefix.
func (s *Service) prune(ctx context.Context, cl *minio.Client, bucket, prefix string, n int) {
	var names []string
	for o := range cl.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: prefix}) {
		if o.Err == nil {
			names = append(names, o.Key)
		}
	}
	sort.Strings(names)
	for i := 0; i < len(names)-n; i++ {
		if err := cl.RemoveObject(ctx, bucket, names[i], minio.RemoveObjectOptions{}); err != nil {
			slog.Warn("backup prune", "name", names[i], "err", err)
		}
	}
}

func (s *Service) record(ctx context.Context, r Result) {
	b, _ := json.Marshal(r)
	key := "backup_last"
	if r.Kind == "hourly" {
		key = "backup_last_hourly"
	}
	s.Meta.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, string(b), r.At)
}

// Last reads the last run's result.
func Last(ctx context.Context, db *sql.DB) (Result, bool) {
	var v string
	var r Result
	if db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'backup_last'`).Scan(&v) != nil {
		return r, false
	}
	return r, json.Unmarshal([]byte(v), &r) == nil
}

/* ── restore ── */

// List names the copies in the bucket, newest first.
func List(ctx context.Context, c Config) ([]string, error) {
	cl, bucket, prefix, err := c.bucket()
	if err != nil {
		return nil, err
	}
	var names []string
	for o := range cl.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, o.Err
		}
		if strings.HasSuffix(o.Key, ".tar.zst.age") {
			names = append(names, o.Key)
		}
	}
	sort.Slice(names, func(i, j int) bool { return filepath.Base(names[i]) > filepath.Base(names[j]) })
	return names, nil
}

func kindOf(name string) string {
	for _, k := range []string{"hourly", "daily", "weekly"} {
		if strings.Contains(name, "/"+k+"/") || strings.HasPrefix(name, k+"/") {
			return k
		}
	}
	return ""
}

// Restore unpacks a copy into dataDir, which must hold no install yet.
//
// With no name it takes the newest full copy (nightly or weekly) and lays the newest hourly
// settings copy after it on top. A named hourly copy is laid on the newest full copy at or before
// it. A full copy made before nightly copies carried events gets them from the newest weekly copy
// at or before it. importEvents loads the event store's export.
func Restore(ctx context.Context, c Config, identity age.Identity, name, dataDir string, importEvents func(dir string) error) (string, error) {
	if _, err := os.Stat(filepath.Join(dataDir, "meta.db")); err == nil {
		return "", fmt.Errorf("%s already holds an install; restore into an empty folder", dataDir)
	}
	names, err := List(ctx, c) // newest first
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("there are no backups at that address")
	}
	base, hourly := "", ""
	switch {
	case name == "":
		for _, n := range names {
			if k := kindOf(n); k == "hourly" && hourly == "" && base == "" {
				hourly = n
			} else if k != "hourly" && base == "" {
				base = n
			}
		}
	case kindOf(name) == "hourly":
		hourly = name
		for _, n := range names {
			if kindOf(n) != "hourly" && filepath.Base(n) <= filepath.Base(name) {
				base = n
				break
			}
		}
	default:
		base = name
	}
	if base == "" {
		return "", errors.New("there is no nightly or weekly copy to restore from")
	}
	cl, bucket, _, err := c.bucket()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return "", err
	}
	if err := unpack(ctx, cl, bucket, base, identity, dataDir); err != nil {
		return "", err
	}
	note := "Restored " + base
	exp := filepath.Join(dataDir, "events-export")
	if _, err := os.Stat(exp); err != nil {
		// an older nightly copy without the event store: take it from the newest weekly one
		weekly := ""
		for _, n := range names {
			if kindOf(n) == "weekly" && filepath.Base(n) <= filepath.Base(base) {
				weekly = n
				break
			}
		}
		if weekly == "" {
			note += " (no copy with the event store, so it starts empty; the batch log of the last 7 days is there to replay)"
		} else {
			tmp, err := os.MkdirTemp(dataDir, "weekly-")
			if err != nil {
				return "", err
			}
			defer os.RemoveAll(tmp)
			if err := unpack(ctx, cl, bucket, weekly, identity, tmp); err != nil {
				return "", err
			}
			os.Rename(filepath.Join(tmp, "events-export"), exp)
			note += ", events from " + weekly
		}
	}
	if _, err := os.Stat(exp); err == nil && importEvents != nil {
		if err := importEvents(exp); err != nil {
			return "", fmt.Errorf("event store: %w", err)
		}
		os.RemoveAll(exp)
	}
	if hourly != "" {
		// the newer settings and the last hours of the batch log
		os.Remove(filepath.Join(dataDir, "meta.db-wal"))
		os.Remove(filepath.Join(dataDir, "meta.db-shm"))
		if err := unpack(ctx, cl, bucket, hourly, identity, dataDir); err != nil {
			return "", fmt.Errorf("hourly settings %s: %w", hourly, err)
		}
		note += ", settings from " + hourly + ". Events received after the nightly copy are in the batch log: replay them with platform ingest replay"
	}
	return note, nil
}

func unpack(ctx context.Context, cl *minio.Client, bucket, name string, identity age.Identity, dir string) error {
	obj, err := cl.GetObject(ctx, bucket, name, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer obj.Close()
	dec, err := age.Decrypt(obj, identity)
	if err != nil {
		return fmt.Errorf("%s: %w (is this the right private key?)", name, err)
	}
	zr, err := zstd.NewReader(dec)
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	root, _ := filepath.Abs(dir)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		dst := filepath.Join(root, filepath.FromSlash(h.Name))
		if !strings.HasPrefix(dst, root+string(os.PathSeparator)) { // never outside the folder
			return fmt.Errorf("unsafe path in backup: %s", h.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		f.Close()
		if err != nil {
			return err
		}
	}
}

// ImportEvents loads a weekly export into a freshly migrated event store: the empty views and
// tables the migrations made are dropped first, since the export recreates them.
func ImportEvents(ctx context.Context, db *sql.DB, dir string) error {
	drop := func(q, kind string) error {
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			return err
		}
		var names []string
		for rows.Next() {
			var n string
			rows.Scan(&n)
			names = append(names, n)
		}
		rows.Close()
		for _, n := range names {
			if _, err := db.ExecContext(ctx, `DROP `+kind+` IF EXISTS "`+n+`"`); err != nil {
				return err
			}
		}
		return nil
	}
	if err := drop(`SELECT view_name FROM duckdb_views() WHERE NOT internal AND schema_name = 'main'`, "VIEW"); err != nil {
		return err
	}
	if err := drop(`SELECT DISTINCT function_name FROM duckdb_functions() WHERE function_type = 'macro' AND NOT internal AND schema_name = 'main'`, "MACRO"); err != nil {
		return err
	}
	if err := drop(`SELECT table_name FROM duckdb_tables() WHERE NOT internal AND schema_name = 'main'`, "TABLE"); err != nil {
		return err
	}
	if err := drop(`SELECT sequence_name FROM duckdb_sequences() WHERE NOT temporary AND schema_name = 'main'`, "SEQUENCE"); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, fmt.Sprintf(`IMPORT DATABASE '%s'`, strings.ReplaceAll(dir, "'", "''")))
	return err
}

// PutEncrypted stores one small file in the backup bucket, encrypted to the backup key, under the
// bucket's folder (the audit log's hourly copies use it). Nothing is kept on the server.
func (s *Service) PutEncrypted(ctx context.Context, name string, body []byte) error {
	if !s.Cfg.Ready() || s.Cfg.Recipient == "" {
		return errors.New("backups are not set up")
	}
	recipient, err := age.ParseX25519Recipient(s.Cfg.Recipient)
	if err != nil {
		return err
	}
	cl, bucket, prefix, err := s.Cfg.bucket()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, recipient)
	if err != nil {
		return err
	}
	w.Write(body)
	if err := w.Close(); err != nil {
		return err
	}
	_, err = cl.PutObject(ctx, bucket, prefix+name, &buf, int64(buf.Len()), minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return err
}
