package geo

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/oschwald/maxminddb-golang"
)

/* The city file (Map: states, provinces and cities). DB-IP publishes a free city-level file each
 * month (CC BY 4.0, credited wherever results show). With PLATFORM_GEO_CITY=1 the server keeps
 * this month's copy in its data folder and switches to it without a restart; GEO_MMDB_PATH, when
 * set, always wins. Never finer than a city: no IP is stored. */

// CityURL is the monthly file, %s the year and month (2026-11)
var CityURL = "https://download.db-ip.com/free/dbip-city-lite-%s.mmdb.gz"

// RunCity keeps the month's city file in dir and swaps it into the default database. It checks on
// start and then daily; a failed download keeps whatever is in use.
func RunCity(ctx context.Context, dir string, client *http.Client) {
	if os.Getenv("GEO_MMDB_PATH") != "" {
		return
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	for {
		if err := refreshCity(ctx, dir, client, time.Now().UTC()); err != nil {
			slog.Warn("geo: city file not refreshed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

func refreshCity(ctx context.Context, dir string, client *http.Client, now time.Time) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// this month's file, or last month's while this month's isn't out yet
	for _, m := range []time.Time{now, now.AddDate(0, -1, 0)} {
		month := m.Format("2006-01")
		path := filepath.Join(dir, "dbip-city-lite-"+month+".mmdb")
		if _, err := os.Stat(path); err != nil {
			if err := download(ctx, client, fmt.Sprintf(CityURL, month), path); err != nil {
				continue
			}
		}
		r, err := maxminddb.Open(path)
		if err != nil {
			os.Remove(path)
			continue
		}
		d := Default()
		if d == nil {
			return fmt.Errorf("no default database")
		}
		d.mu.Lock()
		old := d.r
		d.r, d.Source = r, "DB-IP Lite city ("+month+")"
		d.mu.Unlock()
		if old != nil && old != r {
			go func() { time.Sleep(time.Minute); old.Close() }()
		}
		// older months go
		if files, _ := filepath.Glob(filepath.Join(dir, "dbip-city-lite-*.mmdb")); len(files) > 0 {
			for _, f := range files {
				if f != path {
					os.Remove(f)
				}
			}
		}
		slog.Info("geo: using the city file", "month", month)
		return nil
	}
	return fmt.Errorf("no city file for %s or the month before", now.Format("2006-01"))
}

func download(ctx context.Context, client *http.Client, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("%s: %s", url, res.Status)
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		return err
	}
	tmp := path + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(zr, 600<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
