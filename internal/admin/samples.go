package admin

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// PurgeSamples removes every sample project (settings.demo set) once sample data is turned off:
// its rows here go at once, its events, recordings and files leave through purge_queue (paced,
// now and again a day later). Running it again finds nothing.
func (a *API) PurgeSamples(ctx context.Context) {
	rows, err := a.db().QueryContext(ctx, `SELECT id FROM projects WHERE json_extract(settings, '$.demo') IS NOT NULL`)
	if err != nil {
		slog.Warn("samples: list", "err", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return
	}
	if err := a.RemoveSites(ctx, ids, "sample_removed"); err != nil {
		slog.Error("samples: remove", "err", err)
		return
	}
	slog.Info("samples: removed; their data follows through the purge", "projects", fmt.Sprint(ids))
	a.purgeDue(ctx)
}

// RemoveSites removes sites from this database at once and queues the rest of their data (events,
// recordings, files) for the purge, which the running server works through within 10 minutes. The
// audit log gets one line per site under action.
func (a *API) RemoveSites(ctx context.Context, ids []int64, action string) error {
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	g, err := loadGraph(ctx, tx)
	if err != nil {
		return err
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO purge_queue (project_id, organisation_id, queued_at, next_at) SELECT id, organisation_id, ?, ? FROM projects WHERE id = ?`, at, at, id); err != nil {
			return err
		}
		if err := g.purge(ctx, tx, "projects", "id = ?", []any{id}, 0); err != nil {
			return fmt.Errorf("project %d: %w", id, err)
		}
		audit(action, "project_id", id)
	}
	return tx.Commit()
}
