package main

// platform ingest replay (PRD 6.3.5, AR-07): runs a project's raw batches from a time range through
// ingestion again, after a bug or an outage lost events. It only marks batches in the settings
// store, so it is safe while the server runs; the server's worker picks them up within 30
// seconds, checks every id against the event store and stores only what is missing.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func ingestCmd(args []string) error {
	if len(args) == 0 || args[0] != "replay" {
		return errors.New("usage: platform ingest replay --project <id> --from <time> --to <time> [--dry-run]")
	}
	fs := flag.NewFlagSet("ingest replay", flag.ContinueOnError)
	dataDir := fs.String("data-dir", envOr("PLATFORM_DATA_DIR", "./platform-data"), "where everything is kept")
	project := fs.Int64("project", 0, "the project's id")
	from := fs.String("from", "", "start, like 2026-11-20T10:00 (UTC), by when the server received the events")
	to := fs.String("to", "", "end (not included); default now")
	dry := fs.Bool("dry-run", false, "say what would be replayed and change nothing")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *project <= 0 || *from == "" {
		return errors.New("say which project and from when: --project 3 --from 2026-11-20T10:00")
	}
	start, err := parseTime(*from)
	if err != nil {
		return err
	}
	end := time.Now().UTC()
	if *to != "" {
		if end, err = parseTime(*to); err != nil {
			return err
		}
	}
	if !end.After(start) {
		return errors.New("--to must be after --from")
	}
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, *dataDir)
	if err != nil {
		return fmt.Errorf("open %s: %w", *dataDir, err)
	}
	defer meta.Close()
	db := meta.DB()
	var name string
	if db.QueryRowContext(ctx, `SELECT name FROM projects WHERE id = ?`, *project).Scan(&name) != nil {
		return fmt.Errorf("there is no project %d in %s", *project, mustAbs(*dataDir))
	}
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) } // the index's own format
	rows, err := db.QueryContext(ctx, `SELECT batch_id, location, item_count FROM batch_log_index
		WHERE project_id = ? AND kind = 'events' AND received_at >= ? AND received_at < ? ORDER BY received_at`, *project, stamp(start), stamp(end))
	if err != nil {
		return err
	}
	type batch struct {
		id, loc string
		n       int
	}
	var have, gone []batch
	events := 0
	for rows.Next() {
		var b batch
		rows.Scan(&b.id, &b.loc, &b.n)
		file := b.loc
		if i := strings.LastIndexByte(file, ':'); i > 0 {
			file = file[:i]
		}
		if _, err := os.Stat(filepath.Join(*dataDir, "batchlog", filepath.FromSlash(file))); err != nil {
			gone = append(gone, b)
			continue
		}
		have = append(have, b)
		events += b.n
	}
	rows.Close()
	fmt.Printf("Project %d (%s), received %s to %s UTC:\n", *project, name, start.Format("2 Jan 15:04"), end.Format("2 Jan 15:04"))
	fmt.Printf("  %d batches with %d events can be replayed.\n", len(have), events)
	if len(gone) > 0 {
		fmt.Printf("  %d older batches are no longer kept (raw batches are kept 7 days) and cannot be replayed.\n", len(gone))
	}
	if *dry || len(have) == 0 {
		if *dry {
			fmt.Println("  Dry run: nothing changed.")
		}
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, b := range have {
		if _, err := tx.ExecContext(ctx, `UPDATE batch_log_index SET replay = 1, processed_at = NULL WHERE batch_id = ?`, b.id); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Println("  Marked. The running server replays them within 30 seconds and stores only what is missing;")
	fmt.Println("  its log says \"replayed a batch\" for each one.")
	return nil
}

func parseTime(s string) (time.Time, error) {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a time; use 2026-11-20T10:00 (UTC)", s)
}
