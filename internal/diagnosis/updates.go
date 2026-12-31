package diagnosis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

/* Google's own list of confirmed search updates (DX-12), read every 6 hours for the chart markers.
 * The same dates are used as a possible cause, never as a verdict. */

const statusURL = "https://status.search.google.com"

// Updates lists the updates kept since a date, newest first
func Updates(ctx context.Context, db *sql.DB, since time.Time) []Update {
	out := []Update{}
	rows, err := db.QueryContext(ctx, `SELECT id, title, kind, started_at, coalesce(ended_at, ''), url FROM google_updates WHERE started_at >= ? ORDER BY started_at DESC LIMIT 40`, since.UTC().Format(time.RFC3339))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var u Update
		rows.Scan(&u.ID, &u.Title, &u.Kind, &u.Started, &u.Ended, &u.URL)
		out = append(out, u)
	}
	return out
}

func readUpdates(ctx context.Context, db *sql.DB, c *http.Client, base string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/incidents.json", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", Mark)
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("google updates: " + res.Status)
	}
	var in []struct {
		ID      string `json:"id"`
		Begin   string `json:"begin"`
		End     string `json:"end"`
		Title   string `json:"external_desc"`
		Service string `json:"service_name"`
		URI     string `json:"uri"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&in); err != nil {
		return err
	}
	for _, x := range in {
		at := parseAt(x.Begin)
		if x.ID == "" || x.Title == "" || at.IsZero() || len(x.ID) > 80 || strings.ContainsAny(x.URI, " \"'<>") {
			continue
		}
		var end any
		if t := parseAt(x.End); !t.IsZero() {
			end = t.UTC().Format(time.RFC3339)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO google_updates (id, title, kind, started_at, ended_at, url) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET title = excluded.title, started_at = excluded.started_at, ended_at = excluded.ended_at`,
			x.ID, clip(strings.TrimSuffix(strings.TrimSpace(x.Title), "."), 120), x.Service, at.UTC().Format(time.RFC3339), end, statusURL+"/"+x.URI); err != nil {
			return err
		}
	}
	return nil
}

// RunUpdates keeps the list current until ctx ends
func (s *Service) RunUpdates(ctx context.Context) {
	c := &http.Client{Timeout: 20 * time.Second}
	for {
		if err := readUpdates(ctx, s.DB, c, statusURL); err != nil {
			slog.Info("google updates not read", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(6 * time.Hour):
		}
	}
}
