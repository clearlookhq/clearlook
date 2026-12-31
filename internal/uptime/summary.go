package uptime

import (
	"context"
	"time"
)

// Summary is one project's checks in a word, for the all-sites home: the worst state of its
// monitors, how many are down, and the share of the last 7 days they were up.
type Summary struct {
	Status   string   `json:"status"` // up, issues, down, pending, paused
	Monitors int      `json:"monitors"`
	Down     int      `json:"down"`
	Uptime7d *float64 `json:"uptime_7d"`
}

// Summary reads a project's monitors from their current state; nil when it watches nothing.
func (s *Service) Summary(ctx context.Context, projectID int64) *Summary {
	rows, err := s.db().QueryContext(ctx, `SELECT m.id, m.paused, m.created_at, coalesce(st.status, 'pending')
		FROM monitors m LEFT JOIN monitor_state st ON st.monitor_id = m.id WHERE m.project_id = ?`, projectID)
	if err != nil {
		return nil
	}
	type mon struct {
		id, status string
		created    time.Time
	}
	var live []mon
	out := &Summary{}
	for rows.Next() {
		var m mon
		var paused int
		var created string
		rows.Scan(&m.id, &paused, &created, &m.status)
		m.created, _ = time.Parse(time.RFC3339Nano, created)
		out.Monitors++
		if paused == 1 {
			continue
		}
		live = append(live, m)
	}
	rows.Close()
	if out.Monitors == 0 {
		return nil
	}
	rank := map[string]int{"pending": 0, "up": 1, "maintenance": 1, "degraded": 2, "suspect": 2, "down": 3}
	worst := -1
	var sum float64
	var counted int
	for _, m := range live {
		if m.status == "down" {
			out.Down++
		}
		worst = max(worst, rank[m.status])
		if m.status == "pending" {
			continue // a check that has not run yet has no uptime to show
		}
		if u := s.uptime(ctx, m.id, m.created, 7*24*time.Hour); u != nil {
			sum += *u
			counted++
		}
	}
	out.Status = map[int]string{-1: "paused", 0: "pending", 1: "up", 2: "issues", 3: "down"}[worst]
	if counted > 0 {
		v := round(sum / float64(counted))
		out.Uptime7d = &v
	}
	return out
}
