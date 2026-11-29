package main

// Backups to S3-compatible storage (PRD 34.4.5): flags, the nightly job's switch on the
// operator's screen, `platform backup-key` and `platform restore`.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"filippo.io/age"

	"github.com/clearlookhq/clearlook/internal/backup"
	"github.com/clearlookhq/clearlook/internal/server"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// backupFlags: where backups go; the access keys come from the environment only
func backupFlags(fs *flag.FlagSet, c *backup.Config) {
	fs.StringVar(&c.URL, "backup-url", envOr("PLATFORM_BACKUP_URL", ""), "nightly encrypted backups to s3://bucket/folder")
	fs.StringVar(&c.Endpoint, "backup-endpoint", envOr("PLATFORM_BACKUP_ENDPOINT", ""), "the storage's S3 host, e.g. s3.us-west-004.backblazeb2.com")
	fs.StringVar(&c.Region, "backup-region", envOr("PLATFORM_BACKUP_REGION", ""), "the storage's region, when it needs one")
	fs.StringVar(&c.Recipient, "backup-public-key", envOr("PLATFORM_BACKUP_PUBLIC_KEY", ""), "age public key (age1…) backups are encrypted to; make one with: platform backup-key")
	c.AccessKey, c.SecretKey = os.Getenv("PLATFORM_BACKUP_ACCESS_KEY_ID"), os.Getenv("PLATFORM_BACKUP_SECRET_ACCESS_KEY")
}

// mountBackups: the operator sees the last run and can start one now.
func mountBackups(mux *http.ServeMux, srv *server.Server, b *backup.Service) {
	admin := func(h http.HandlerFunc) http.HandlerFunc {
		return srv.Person(func(w http.ResponseWriter, r *http.Request) {
			if w0 := server.WhoOf(r); w0 == nil || !w0.Admin {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(403)
				w.Write([]byte(`{"code":"forbidden","message":"Only the person who runs this server can see backups."}`))
				return
			}
			h(w, r)
		})
	}
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/instance/backups", admin(func(w http.ResponseWriter, r *http.Request) {
		last, ok := backup.Last(r.Context(), b.Meta)
		out := map[string]any{"configured": b.Cfg.Ready() && b.Cfg.Recipient != ""}
		if ok {
			out["last"] = last
		}
		if h, ok := backup.LastHourly(r.Context(), b.Meta); ok {
			out["hourly"] = h
		}
		if t, ok := backup.LastTest(r.Context(), b.Meta); ok {
			out["restore_test"] = t
		}
		reply(w, out)
	}))
	mux.HandleFunc("POST /api/instance/backups", admin(func(w http.ResponseWriter, r *http.Request) {
		if !b.Cfg.Ready() {
			w.WriteHeader(400)
			reply(w, map[string]string{"code": "not_configured", "message": "Backups are not set up. Start the server with --backup-url, --backup-endpoint and --backup-public-key."})
			return
		}
		test := r.URL.Query().Get("test") == "1"
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
			defer cancel()
			if test {
				b.RestoreTest(ctx)
				return
			}
			b.Backup(ctx, false) // every copy made by hand is a full one
		}()
		w.WriteHeader(202)
		reply(w, map[string]string{"status": "running"})
	}))
}

// backupKey makes the key pair: the public key goes on the server, the private key stays with you.
func backupKey(args []string) error {
	fs := flag.NewFlagSet("backup-key", flag.ContinueOnError)
	out := fs.String("out", "platform-backup.key", "file to write the private key to (keep it off the server)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(*out); err == nil {
		return fmt.Errorf("%s already exists; pick another --out", *out)
	}
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, []byte(fmt.Sprintf("# platform backup key, made %s\n# public key: %s\n%s\n", time.Now().UTC().Format(time.RFC3339), id.Recipient(), id)), 0o600); err != nil {
		return err
	}
	fmt.Printf("Private key written to %s. Keep it somewhere safe and off the server: without it no backup can be opened.\n\n", *out)
	fmt.Printf("Start the server with:\n  --backup-public-key=%s\n", id.Recipient())
	return nil
}

// restore fills an empty data directory from a backup.
func restore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	var c backup.Config
	backupFlags(fs, &c)
	dataDir := fs.String("data-dir", envOr("PLATFORM_DATA_DIR", "./platform-data"), "the empty folder to restore into")
	keyFile := fs.String("key", "", "the private key file from platform backup-key")
	name := fs.String("name", "", "which backup (default: the newest); see --list")
	list := fs.Bool("list", false, "list the backups and stop")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !c.Ready() {
		return errors.New("set --backup-url and --backup-endpoint, and PLATFORM_BACKUP_ACCESS_KEY_ID and PLATFORM_BACKUP_SECRET_ACCESS_KEY")
	}
	ctx := context.Background()
	if *list {
		names, err := backup.List(ctx, c)
		for _, n := range names {
			fmt.Println(n)
		}
		return err
	}
	if *keyFile == "" {
		return errors.New("--key is the private key file from platform backup-key")
	}
	f, err := os.Open(*keyFile)
	if err != nil {
		return err
	}
	ids, err := age.ParseIdentities(f)
	f.Close()
	if err != nil || len(ids) == 0 {
		return fmt.Errorf("%s holds no age private key", *keyFile)
	}
	note, err := backup.Restore(ctx, c, ids[0], *name, *dataDir, func(dir string) error {
		if err := os.MkdirAll(filepath.Join(*dataDir, "events"), 0o750); err != nil {
			return err
		}
		// a fresh event store, then the weekly export loaded into it
		ev, _, err := tiny.OpenEvents(ctx, *dataDir, 256, 2)
		if err != nil {
			return err
		}
		defer ev.Close()
		return backup.ImportEvents(ctx, ev.DB(), dir)
	})
	if err != nil {
		return err
	}
	fmt.Println(note + ".\nStart the server on this folder as usual.")
	return nil
}
