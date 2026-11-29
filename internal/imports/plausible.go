// Package imports: history from another tool (PRD 9.13). v0.1 reads Plausible's export: a zip of
// CSV files named <table>_<from>_<to>.csv, one per report, every file and column optional.
// Each row becomes a daily total for one dimension value; the visitors table gives the day totals.
package imports

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// table: what one Plausible file holds, and which of our dimensions its columns feed.
type table struct {
	dims map[string]string // our dimension → their column ("" = the day's totals)
	// their column names for the numbers, when they differ from ours
	visits string
}

var tables = map[string]table{
	"imported_visitors":          {dims: map[string]string{"": ""}},
	"imported_sources":           {dims: map[string]string{"referrer_domain": "referrer", "utm_source": "utm_source", "utm_medium": "utm_medium", "utm_campaign": "utm_campaign"}},
	"imported_pages":             {dims: map[string]string{"pathname": "page"}},
	"imported_entry_pages":       {dims: map[string]string{"entry_page": "entry_page"}, visits: "entrances"},
	"imported_exit_pages":        {dims: map[string]string{"exit_page": "exit_page"}, visits: "exits"},
	"imported_locations":         {dims: map[string]string{"country_code": "country", "region_code": "region"}},
	"imported_devices":           {dims: map[string]string{"device_type": "device"}},
	"imported_browsers":          {dims: map[string]string{"browser": "browser"}},
	"imported_operating_systems": {dims: map[string]string{"os": "operating_system"}},
	"imported_custom_events":     {dims: map[string]string{"event": "name"}},
}

var fileRe = regexp.MustCompile(`^(imported_[a-z_]+?)(?:_\d{8}_\d{8})?\.csv$`)

// Parsed is what an export holds, before the cut-over is applied.
type Parsed struct {
	Rows     []store.ImportedDay
	Tables   []string
	From, To time.Time
	Skipped  int // rows that could not be read
}

const maxRows = 2_000_000

// Plausible reads an export: a zip, or one CSV file named like a Plausible table.
func Plausible(name string, data []byte) (*Parsed, error) {
	files := map[string]io.Reader{}
	if bytes.HasPrefix(data, []byte("PK")) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("the zip could not be opened")
		}
		for _, f := range zr.File {
			base := path.Base(f.Name)
			m := fileRe.FindStringSubmatch(base)
			if m == nil || f.UncompressedSize64 > 512<<20 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, 512<<20))
			rc.Close()
			if err == nil {
				files[m[1]] = bytes.NewReader(b)
			}
		}
	} else {
		m := fileRe.FindStringSubmatch(path.Base(name))
		if m == nil {
			return nil, fmt.Errorf("upload the zip Plausible exports, or one of its CSV files (imported_visitors_….csv)")
		}
		files[m[1]] = bytes.NewReader(data)
	}
	out := &Parsed{}
	// one total per (date, dimension, key): a sources row feeds four dimensions
	type k struct {
		d        time.Time
		dim, key string
	}
	agg := map[k]*store.ImportedDay{}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		t, ok := tables[n]
		if !ok {
			continue
		}
		r := csv.NewReader(files[n])
		r.FieldsPerRecord = -1
		r.ReuseRecord = true
		head, err := r.Read()
		if err != nil {
			continue
		}
		col := map[string]int{}
		for i, h := range head {
			col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
		}
		di, ok := col["date"]
		if !ok {
			continue
		}
		get := func(rec []string, name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		num := func(rec []string, name string) int64 {
			v, _ := strconv.ParseFloat(get(rec, name), 64)
			return int64(v + 0.5)
		}
		out.Tables = append(out.Tables, n)
		for {
			rec, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil || di >= len(rec) {
				out.Skipped++
				continue
			}
			d, err := time.Parse("2006-01-02", strings.TrimSpace(rec[di]))
			if err != nil {
				out.Skipped++
				continue
			}
			visits := num(rec, "visits")
			if t.visits != "" && visits == 0 {
				visits = num(rec, t.visits)
			}
			row := store.ImportedDay{Visitors: num(rec, "visitors"), Visits: visits, Pageviews: num(rec, "pageviews"),
				Bounces: num(rec, "bounces"), Duration: num(rec, "visit_duration"), Events: num(rec, "events")}
			for dim, c := range t.dims {
				key := ""
				if dim != "" {
					key = get(rec, c)
					if dim == "referrer_domain" && key == "" {
						key = get(rec, "source") // no referrer: the source name still says where they came from
					}
					if key == "" {
						continue
					}
					if len(key) > 500 {
						key = key[:500]
					}
				}
				kk := k{d, dim, key}
				a := agg[kk]
				if a == nil {
					if len(agg) >= maxRows {
						return nil, fmt.Errorf("this export has more than %d rows; split it by date and upload the parts", maxRows)
					}
					a = &store.ImportedDay{Date: d, Dimension: dim, Key: key}
					agg[kk] = a
				}
				a.Visitors += row.Visitors
				a.Visits += row.Visits
				a.Pageviews += row.Pageviews
				a.Bounces += row.Bounces
				a.Duration += row.Duration
				a.Events += row.Events
			}
			if out.From.IsZero() || d.Before(out.From) {
				out.From = d
			}
			if d.After(out.To) {
				out.To = d
			}
		}
	}
	if len(out.Tables) == 0 {
		return nil, fmt.Errorf("no Plausible tables were found in this file")
	}
	for _, v := range agg {
		out.Rows = append(out.Rows, *v)
	}
	sort.Slice(out.Rows, func(i, j int) bool { return out.Rows[i].Date.Before(out.Rows[j].Date) })
	return out, nil
}
