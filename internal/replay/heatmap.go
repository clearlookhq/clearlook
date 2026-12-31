package replay

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/trusted"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

/* ── heatmaps (PRD 11.10) ──────────────────────────────────
 *  POST /v1/h?key=   one page view's clicks and deepest scroll, from the core SDK
 *  GET  /api/projects/{id}/heatmaps?path=&bucket=&from=&layer=
 *       the heat grid, the most clicked elements, how far people read,
 *       the pages with data, and a recording of the page to draw it on
 * ───────────────────────────────────────────────────────── */

type heatClick struct {
	X  float64 `json:"x"`
	Y  int     `json:"y"`
	S  string  `json:"s"`
	L  string  `json:"l"`
	C  string  `json:"c"`
	T  string  `json:"t"` // visible text, sent by scripts before 0.3.3: ignored, it can hold names or pay details
	A  string  `json:"a"` // a label the site chose (data-heat-label or aria-label), never visible text
	CX int     `json:"cx"`
	CY int     `json:"cy"`
}

type heatBody struct {
	Path   string      `json:"path"`
	VW     int         `json:"vw"`
	DW     int         `json:"dw"`
	DH     int         `json:"dh"`
	Clicks []heatClick `json:"clicks"`
	Depth  float64     `json:"depth"`
	Att    []float64   `json:"att"`    // seconds each twentieth of the page was on screen (script 0.4.1)
	Layout []heatBox   `json:"layout"` // a wireframe, sent once per page and layout in a visit
}

// heatBox is one box of a page's wireframe: its kind and where it sits, in page pixels. No words.
type heatBox struct {
	K string `json:"k"` // heading, text, button, link, image, field, block
	X int    `json:"x"`
	Y int    `json:"y"`
	W int    `json:"w"`
	H int    `json:"h"`
}

var boxKinds = map[string]bool{"heading": true, "text": true, "button": true, "link": true, "image": true, "field": true, "block": true}

// Bucket sorts a viewport width into the three layouts most sites have.
func Bucket(vw int) string {
	switch {
	case vw < 768:
		return "mobile"
	case vw < 1280:
		return "tablet"
	default:
		return "desktop"
	}
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// label tidies a clicked element's text: one line, at most 60 characters, cut on a rune.
func label(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSpace(string(r[:60]))
	}
	return s
}

func (s *Service) heatIn(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	pid, err := s.Project(r, r.URL.Query().Get("key"))
	if err != nil {
		w.Header().Set("Retry-After", "5")
		send(w, 503, problem("unavailable", "Try again shortly."))
		return
	}
	if pid == 0 {
		send(w, 401, problem("invalid_key", "This write key is not valid."))
		return
	}
	rules, err := s.RulesFor(r.Context(), pid)
	if err != nil || !rules.Heatmaps {
		send(w, 403, problem("heatmaps_off", "Heatmaps are off for this project."))
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		send(w, 413, problem("payload_too_large", "Send at most 256 KB at a time."))
		return
	}
	var b heatBody
	if err := json.Unmarshal(raw, &b); err != nil || !strings.HasPrefix(b.Path, "/") || b.VW <= 0 || b.VW > 10000 {
		send(w, 400, problem("invalid_body", "This is not a heatmap batch."))
		return
	}
	if len(b.Clicks) > 200 {
		b.Clicks = b.Clicks[:200]
	}
	path, bucket, now := clip(b.Path, 500), Bucket(b.VW), trusted.Now(r.Context()).UTC()
	tx, err := s.Events.BeginTx(r.Context(), nil)
	if err != nil {
		w.Header().Set("Retry-After", "5")
		send(w, 503, problem("unavailable", "Try again shortly."))
		return
	}
	defer tx.Rollback()
	ins := `INSERT INTO heatmap_events (project_id, ts, path, bucket, vw, doc_h, kind, x, y, selector, layer, container, cx, cy, depth, click_text) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	for _, c := range b.Clicks {
		if c.X < 0 || c.X > 1 || c.Y < 0 || c.Y > 1_000_000 {
			continue
		}
		if _, err := tx.ExecContext(r.Context(), ins, pid, now, path, bucket, b.VW, b.DH, "click", c.X, c.Y, clip(c.S, 300), clip(c.L, 300), clip(c.C, 300), c.CX, c.CY, 0, label(c.A)); err != nil {
			slog.Error("heatmap insert failed", "err", err)
			w.Header().Set("Retry-After", "5")
			send(w, 503, problem("unavailable", "Try again shortly."))
			return
		}
	}
	if b.Depth > 0 && b.Depth <= 1 {
		if _, err := tx.ExecContext(r.Context(), ins, pid, now, path, bucket, b.VW, b.DH, "scroll", 0, 0, "", "", "", 0, 0, b.Depth, ""); err != nil {
			w.Header().Set("Retry-After", "5")
			send(w, 503, problem("unavailable", "Try again shortly."))
			return
		}
	}
	// attention: one row per page view, the twenty numbers kept as text ("3,5,0,...")
	if len(b.Att) == 20 {
		parts, any := make([]string, 20), false
		for i, v := range b.Att {
			v = max(0, min(v, 3600))
			parts[i] = strconv.Itoa(int(v))
			any = any || v > 0
		}
		if any {
			if _, err := tx.ExecContext(r.Context(), ins, pid, now, path, bucket, b.VW, b.DH, "attention", 0, 0, "", "", strings.Join(parts, ","), 0, 0, 0, ""); err != nil {
				w.Header().Set("Retry-After", "5")
				send(w, 503, problem("unavailable", "Try again shortly."))
				return
			}
		}
	}
	if len(b.Layout) > 0 {
		// only kinds and numbers are kept, whatever else a client sends
		var boxes []heatBox
		for _, x := range b.Layout {
			if boxKinds[x.K] && x.W > 0 && x.H > 0 && x.X >= -100 && x.Y >= 0 && x.W <= 20000 && x.H <= 50000 && x.Y <= 1_000_000 {
				boxes = append(boxes, x)
			}
			if len(boxes) == 600 {
				break
			}
		}
		if len(boxes) > 0 {
			j, _ := json.Marshal(boxes)
			tx.ExecContext(r.Context(), `DELETE FROM heatmap_layouts WHERE project_id = ? AND path = ? AND bucket = ?`, pid, path, bucket)
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO heatmap_layouts (project_id, path, bucket, ts, dw, dh, boxes) VALUES (?, ?, ?, ?, ?, ?, ?)`, pid, path, bucket, now, b.DW, b.DH, string(j)); err != nil {
				slog.Error("heatmap layout insert failed", "err", err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		w.Header().Set("Retry-After", "5")
		send(w, 503, problem("unavailable", "Try again shortly."))
		return
	}
	send(w, 200, map[string]any{"ok": true})
}

func (s *Service) heatmap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := pid(r)
	from := time.Now().Add(-30 * 24 * time.Hour)
	if t, err := time.Parse(time.RFC3339, q.Get("from")); err == nil {
		from = t
	}
	bucket := q.Get("bucket")
	if bucket != "mobile" && bucket != "tablet" {
		bucket = "desktop"
	}
	ctx := r.Context()
	rules, _ := s.RulesFor(ctx, id)

	// the pages with heat, busiest first
	type page struct {
		Path   string `json:"path"`
		Clicks int64  `json:"clicks"`
		Views  int64  `json:"views"`
	}
	pages := []page{}
	pr, err := s.Events.QueryContext(ctx, `SELECT path, count(*) FILTER (WHERE kind = 'click'), count(*) FILTER (WHERE kind = 'scroll')
		FROM heatmap_events WHERE project_id = $1 AND ts >= $2 AND bucket = $3 GROUP BY path ORDER BY 2 DESC, 3 DESC LIMIT 50`, id, from.UTC(), bucket)
	if err != nil {
		slog.Error("heatmap pages failed", "err", err)
		send(w, 500, problem("query_failed", "Heatmaps could not be read."))
		return
	}
	for pr.Next() {
		var p page
		if pr.Scan(&p.Path, &p.Clicks, &p.Views) == nil {
			pages = append(pages, p)
		}
	}
	pr.Close()
	path := q.Get("path")
	if path == "" && len(pages) > 0 {
		path = pages[0].Path
	}
	out := map[string]any{"enabled": rules.Heatmaps, "pages": pages, "path": path, "bucket": bucket}
	if path == "" {
		send(w, 200, out)
		return
	}
	layer := q.Get("layer")
	base := `project_id = $1 AND ts >= $2 AND bucket = $3 AND path = $4`
	args := []any{id, from.UTC(), bucket, path}
	clickWhere := base + ` AND kind = 'click' AND layer = $5`
	clickArgs := append(append([]any{}, args...), layer)

	// heat: x in 200 columns, y in 8 px rows; clicks in a scrolling box are drawn where they landed on the page
	type pt struct {
		X float64 `json:"x"`
		Y int     `json:"y"`
		N int64   `json:"n"`
	}
	points := []pt{}
	hr, err := s.Events.QueryContext(ctx, `SELECT round(x * 200) / 200 AS gx, (y // 8) * 8 AS gy, count(*) FROM heatmap_events WHERE `+clickWhere+` GROUP BY gx, gy ORDER BY 3 DESC LIMIT 20000`, clickArgs...)
	if err != nil {
		slog.Error("heatmap grid failed", "err", err)
	} else {
		for hr.Next() {
			var p pt
			if hr.Scan(&p.X, &p.Y, &p.N) == nil {
				points = append(points, p)
			}
		}
		hr.Close()
	}
	// the elements people clicked, with the text they showed and where their clicks landed
	// (the middle 80% of them), so the page can find an element without a recording to look in
	type el struct {
		Selector string  `json:"selector"`
		N        int64   `json:"n"`
		Text     string  `json:"text"`
		X0       float64 `json:"x0"`
		X1       float64 `json:"x1"`
		Y0       float64 `json:"y0"`
		Y1       float64 `json:"y1"`
	}
	els := []el{}
	er, err := s.Events.QueryContext(ctx, `SELECT selector, count(*), coalesce(mode(click_text) FILTER (WHERE coalesce(click_text, '') <> ''), ''),
			quantile_cont(x, 0.1), quantile_cont(x, 0.9), quantile_cont(y, 0.1), quantile_cont(y, 0.9)
		FROM heatmap_events WHERE `+clickWhere+` AND selector <> '' GROUP BY selector ORDER BY 2 DESC LIMIT 25`, clickArgs...)
	if err != nil {
		slog.Error("heatmap elements failed", "err", err)
	} else {
		for er.Next() {
			var e el
			var x0, x1, y0, y1 sql0
			if er.Scan(&e.Selector, &e.N, &e.Text, &x0, &x1, &y0, &y1) == nil {
				e.X0, e.X1, e.Y0, e.Y1 = float64(x0), float64(x1), float64(y0), float64(y1)
				els = append(els, e)
			}
		}
		er.Close()
	}
	// the dialogs that were open for some clicks
	type lay struct {
		Selector string `json:"selector"`
		N        int64  `json:"n"`
	}
	layers := []lay{}
	lr, err := s.Events.QueryContext(ctx, `SELECT layer, count(*) FROM heatmap_events WHERE `+base+` AND kind = 'click' AND layer <> '' GROUP BY layer ORDER BY 2 DESC LIMIT 10`, args...)
	if err == nil {
		for lr.Next() {
			var e lay
			if lr.Scan(&e.Selector, &e.N) == nil {
				layers = append(layers, e)
			}
		}
		lr.Close()
	}
	// how far down people read: the share of page views that reached each 5% of the page
	reach := make([]float64, 21)
	var views int64
	var docH sql0
	s.Events.QueryRowContext(ctx, `SELECT count(*), coalesce(median(doc_h) FILTER (WHERE doc_h > 0), 0) FROM heatmap_events WHERE `+base+` AND kind = 'scroll'`, args...).Scan(&views, &docH)
	if views > 0 {
		rr, err := s.Events.QueryContext(ctx, `SELECT g, count(*) FILTER (WHERE depth >= g / 20.0) FROM heatmap_events, range(0, 21) t(g) WHERE `+base+` AND kind = 'scroll' GROUP BY g ORDER BY g`, args...)
		if err == nil {
			for rr.Next() {
				var g, n int64
				if rr.Scan(&g, &n) == nil && g >= 0 && g <= 20 {
					reach[g] = float64(n) / float64(views)
				}
			}
			rr.Close()
		}
	}
	var clicks int64
	s.Events.QueryRowContext(ctx, `SELECT count(*) FROM heatmap_events WHERE `+clickWhere, clickArgs...).Scan(&clicks)
	// when people clicked: 7 days of the week by 24 hours, in the project's time zone (Monday first)
	when := make([][]int64, 7)
	for i := range when {
		when[i] = make([]int64, 24)
	}
	tz := s.zone(ctx, id)
	wr, err := s.Events.QueryContext(ctx, `SELECT isodow(lt) - 1 AS d, hour(lt) AS hr, count(*) FROM (
			SELECT timezone($6, ts AT TIME ZONE 'UTC') AS lt FROM heatmap_events WHERE `+clickWhere+`
		) GROUP BY d, hr`, append(append([]any{}, clickArgs...), tz)...)
	if err != nil {
		slog.Error("heatmap week failed", "err", err)
	} else {
		for wr.Next() {
			var d, hr, n int64
			if wr.Scan(&d, &hr, &n) == nil && d >= 0 && d < 7 && hr >= 0 && hr < 24 {
				when[d][hr] = n
			}
		}
		wr.Close()
	}
	if docH == 0 {
		s.Events.QueryRowContext(ctx, `SELECT coalesce(max(y), 0) + 200 FROM heatmap_events WHERE `+clickWhere, clickArgs...).Scan(&docH)
	}

	// a backdrop: the newest recording on this page (masked; it is a recording) with its first full picture
	backdrop := map[string]any(nil)
	var bs, bf string
	err = s.Events.QueryRowContext(ctx, `SELECT session_id, file FROM (
			SELECT session_id, file, first_ts, unnest(urls) AS u FROM replay_chunks WHERE project_id = $1 AND full_snapshot
		) WHERE regexp_extract(u, '^[a-z]+://[^/]+(/[^?#]*)', 1) = $2 ORDER BY first_ts DESC LIMIT 1`, id, path).Scan(&bs, &bf)
	if err != nil && err != sql.ErrNoRows {
		slog.Error("heatmap backdrop failed", "err", err)
	}
	if err == nil {
		backdrop = map[string]any{"session_id": bs, "file": bf}
	}

	out["points"] = points
	out["elements"] = els
	out["layers"] = layers
	out["reach"] = reach
	// attention: the average seconds each twentieth of the page was on screen, over the views that sent it
	att := make([]float64, 20)
	var attViews int64
	if ar, err := s.Events.QueryContext(ctx, `SELECT container FROM heatmap_events WHERE `+base+` AND kind = 'attention' ORDER BY ts DESC LIMIT 20000`, args...); err == nil {
		for ar.Next() {
			var c string
			if ar.Scan(&c) != nil {
				continue
			}
			parts := strings.Split(c, ",")
			if len(parts) != 20 {
				continue
			}
			attViews++
			for i, x := range parts {
				n, _ := strconv.Atoi(x)
				att[i] += float64(n)
			}
		}
		ar.Close()
	}
	if attViews > 0 {
		for i := range att {
			att[i] = math.Round(10*att[i]/float64(attViews)) / 10
		}
		out["attention"] = att
		out["attention_views"] = attViews
	}
	out["views"] = views
	out["clicks"] = clicks
	out["when"] = when
	out["timezone"] = tz
	out["doc_height"] = int64(math.Round(float64(docH)))
	out["backdrop"] = backdrop
	// no recording: the page's wireframe, if the script sent one
	var lw, lh int
	var lb string
	if s.Events.QueryRowContext(ctx, `SELECT dw, dh, boxes FROM heatmap_layouts WHERE project_id = $1 AND path = $2 AND bucket = $3 ORDER BY ts DESC LIMIT 1`, id, path, bucket).Scan(&lw, &lh, &lb) == nil {
		out["layout"] = map[string]any{"width": lw, "height": lh, "boxes": json.RawMessage(lb)}
	}
	send(w, 200, out)
}

// zone is the project's time zone (projects.timezone), UTC when unset or unknown.
func (s *Service) zone(ctx context.Context, projectID int64) string {
	var tz sql.NullString
	if s.Meta != nil {
		s.Meta.QueryRowContext(ctx, `SELECT timezone FROM projects WHERE id = ?`, projectID).Scan(&tz)
	}
	if tz.String == "" {
		return "UTC"
	}
	if _, err := time.LoadLocation(tz.String); err != nil {
		return "UTC"
	}
	return tz.String
}

// sql0 scans a DuckDB number that may come back as a float or an integer.
type sql0 float64

func (v *sql0) Scan(src any) error {
	switch x := src.(type) {
	case nil:
		*v = 0
	case float64:
		*v = sql0(x)
	case float32:
		*v = sql0(x)
	case int64:
		*v = sql0(x)
	case int32:
		*v = sql0(x)
	case int:
		*v = sql0(x)
	default:
		return fmt.Errorf("unexpected %T", src)
	}
	return nil
}
