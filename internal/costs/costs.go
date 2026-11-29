// Package costs is the operator's cost page ("Your own Cloudflare" PRD 7.7): per month, events
// stored, replay GB in our R2 bucket, R2 Class A and Class B operations, and emails sent, each
// beside its free allowance and an estimated bill. Also the new-site safety switch's state.
package costs

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"time"
)

// R2 standard storage, as Cloudflare prices it (checked 28 Nov 2026,
// developers.cloudflare.com/r2/pricing): a free allowance each month, then per unit.
const (
	freeGBMonth = 10
	freeClassA  = 1_000_000
	freeClassB  = 10_000_000
	perGBMonth  = 0.015
	perMClassA  = 4.50
	perMClassB  = 0.36
)

// Service reads what the meters wrote.
type Service struct {
	Meta *sql.DB
	// Admin: the person runs this server
	Admin func(*http.Request) bool
	// Gate: the safety switch's state and how many sites wait (nil = not shared)
	Gate func(ctx context.Context) (closed bool, reasons []string, waiting int)
	now  func() time.Time
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

// CountR2 adds operations to this month's R2 use.
func (s *Service) CountR2(ctx context.Context, classA, classB int, bytesIn int64) {
	s.Meta.ExecContext(ctx, `INSERT INTO r2_usage (month, class_a, class_b, bytes_in) VALUES (?, ?, ?, ?)
		ON CONFLICT (month) DO UPDATE SET class_a = class_a + excluded.class_a, class_b = class_b + excluded.class_b, bytes_in = bytes_in + excluded.bytes_in`,
		s.clock().Format("2006-01"), classA, classB, bytesIn)
}

// Month is one month's use and estimated bill.
type Month struct {
	Month       string  `json:"month"`
	Events      int64   `json:"events"`  // product events stored, every site
	Errors      int64   `json:"errors"`  // error events stored
	Replays     int64   `json:"replays"` // recordings started
	Totals      int64   `json:"totals"`  // counted while over a cap, not stored
	ClassA      int64   `json:"r2_class_a"`
	ClassB      int64   `json:"r2_class_b"`
	BytesIn     int64   `json:"r2_bytes_in"`
	Emails      int64   `json:"emails"`
	R2EstimateU float64 `json:"r2_estimate_usd"`
}

// Report is the page.
type Report struct {
	Months        []Month        `json:"months"` // newest first, 6 months
	ReplayBytes   int64          `json:"replay_bytes"`
	ReplayObjects int64          `json:"replay_objects"`
	Free          map[string]any `json:"free"`
	Gate          map[string]any `json:"gate"`
}

func (s *Service) Report(ctx context.Context) Report {
	now := s.clock()
	rep := Report{Months: []Month{}, Free: map[string]any{"r2_gb_month": freeGBMonth, "r2_class_a": freeClassA, "r2_class_b": freeClassB,
		"price_gb_month": perGBMonth, "price_m_class_a": perMClassA, "price_m_class_b": perMClassB}}
	s.Meta.QueryRowContext(ctx, `SELECT coalesce(sum(bytes), 0), count(*) FROM replay_archive`).Scan(&rep.ReplayBytes, &rep.ReplayObjects)
	gb := float64(rep.ReplayBytes) / (1 << 30)
	for i := 0; i < 6; i++ {
		t := time.Date(now.Year(), now.Month()-time.Month(i), 1, 0, 0, 0, 0, time.UTC)
		m := Month{Month: t.Format("2006-01")}
		s.Meta.QueryRowContext(ctx, `SELECT coalesce(sum(used) FILTER (WHERE feature = 'events'), 0), coalesce(sum(used) FILTER (WHERE feature = 'errors'), 0),
			coalesce(sum(used) FILTER (WHERE feature = 'replays'), 0) FROM site_usage WHERE month = ?`, m.Month).Scan(&m.Events, &m.Errors, &m.Replays)
		s.Meta.QueryRowContext(ctx, `SELECT coalesce(sum(n), 0) FROM site_totals WHERE substr(day, 1, 7) = ?`, m.Month).Scan(&m.Totals)
		s.Meta.QueryRowContext(ctx, `SELECT class_a, class_b, bytes_in FROM r2_usage WHERE month = ?`, m.Month).Scan(&m.ClassA, &m.ClassB, &m.BytesIn)
		s.Meta.QueryRowContext(ctx, `SELECT coalesce(sum(sent), 0) FROM email_budget WHERE substr(day, 1, 7) = ?`, m.Month).Scan(&m.Emails)
		// storage is what the bucket holds now; for past months it is the best guess there is
		m.R2EstimateU = Estimate(gb, m.ClassA, m.ClassB)
		rep.Months = append(rep.Months, m)
	}
	if s.Gate != nil {
		closed, reasons, waiting := s.Gate(ctx)
		if reasons == nil {
			reasons = []string{}
		}
		rep.Gate = map[string]any{"closed": closed, "reasons": reasons, "waiting": waiting}
	}
	return rep
}

// Estimate is an R2 bill in dollars for a month: what is over each free allowance, priced.
func Estimate(gb float64, classA, classB int64) float64 {
	usd := math.Max(0, gb-freeGBMonth)*perGBMonth +
		math.Max(0, float64(classA-freeClassA))/1e6*perMClassA +
		math.Max(0, float64(classB-freeClassB))/1e6*perMClassB
	return math.Round(usd*100) / 100
}

// Mount: GET /api/instance/costs, for the person who runs the server.
func (s *Service) Mount(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/instance/costs", person(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if s.Admin == nil || !s.Admin(r) {
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(map[string]string{"code": "forbidden", "message": "Only the person who runs this server can see its costs."})
			return
		}
		json.NewEncoder(w).Encode(s.Report(r.Context()))
	}))
}
