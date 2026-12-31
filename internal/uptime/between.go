package uptime

import (
	"context"
	"database/sql"
	"time"
)

// Reach is how much of a time a project's checks could reach what they watch: for a share card, so
// it adds outages up the way the Uptime page does.
type Reach struct {
	Checks int
	Name   string    // the check's, when only one was asked for
	From   time.Time // when the first of them began, or the start asked for
	Up     float64   // 0 to 1
	Down   time.Duration
	Days   []DayUp
	// Since is when the last outage ended, or watching began: zero while something is down
	Since time.Time
}

type DayUp struct {
	From time.Time
	Down time.Duration // the most any one check was down that day
}

// Between reads every check that asks something of the site ("" for all of them), over [from, to).
// Certificates and domain names are left out: they say nothing about being up.
func (s *Service) Between(ctx context.Context, project int64, monitor string, from, to time.Time, loc *time.Location) (*Reach, error) {
	q := `SELECT m.id, m.name, m.created_at FROM monitors m JOIN monitor_state st ON st.monitor_id = m.id
		WHERE m.project_id = ? AND m.paused = 0 AND st.status <> 'pending' AND m.type NOT IN ('ssl','domain','heartbeat')`
	args := []any{project}
	if monitor != "" {
		q, args = q+` AND m.id = ?`, append(args, monitor)
	}
	rows, err := s.db().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	type mon struct {
		id, name string
		from     time.Time
	}
	var list []mon
	for rows.Next() {
		var m mon
		var at string
		if rows.Scan(&m.id, &m.name, &at) == nil {
			m.from, _ = time.Parse(time.RFC3339Nano, at)
			list = append(list, m)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	end := minTime(to, now())
	out := &Reach{From: end}
	var watched time.Duration
	var since time.Time
	open := false
	down := map[string]time.Duration{}
	for _, m := range list {
		a := maxTime(from, m.from)
		if !end.After(a) {
			continue
		}
		out.Checks++
		out.Name = m.name
		out.From = minTime(out.From, a)
		watched += end.Sub(a)
		spans := s.outageSpans(ctx, m.id, a)
		out.Down += overlap(spans, a, end)
		since = maxTime(since, a)
		for _, x := range spans {
			if x.from.Before(end) {
				open = open || !x.to.Before(end)
				since = maxTime(since, x.to)
			}
		}
		for d := startOf(a, loc); d.Before(end); d = startOf(d.AddDate(0, 0, 1), loc) {
			if v := overlap(spans, maxTime(d, a), minTime(d.AddDate(0, 0, 1), end)); v > down[d.Format(time.DateOnly)] {
				down[d.Format(time.DateOnly)] = v
			}
		}
	}
	if out.Checks == 0 {
		return nil, sql.ErrNoRows
	}
	if out.Checks > 1 {
		out.Name = ""
	}
	for d := startOf(out.From, loc); d.Before(end); d = startOf(d.AddDate(0, 0, 1), loc) {
		out.Days = append(out.Days, DayUp{d, down[d.Format(time.DateOnly)]})
	}
	out.Up = 1 - out.Down.Seconds()/watched.Seconds()
	if !open {
		out.Since = since
	}
	return out, nil
}

// Checks are the ones Between can read, for choosing one
func (s *Service) Checks(ctx context.Context, project int64) (ids, names []string) {
	rows, err := s.db().QueryContext(ctx, `SELECT m.id, m.name FROM monitors m JOIN monitor_state st ON st.monitor_id = m.id
		WHERE m.project_id = ? AND m.paused = 0 AND st.status <> 'pending' AND m.type NOT IN ('ssl','domain','heartbeat') ORDER BY m.created_at LIMIT 20`, project)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var a, b string
		if rows.Scan(&a, &b) == nil {
			ids, names = append(ids, a), append(names, b)
		}
	}
	return
}

func startOf(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}
