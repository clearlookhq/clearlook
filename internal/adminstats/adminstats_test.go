package adminstats

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestDaysAndMinutes(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	day := time.Now().UTC().Format("2006-01-02")
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop'), (2, 'Us', 'us')`,
		`INSERT INTO users (id, email, name, email_verified_at, is_instance_admin) VALUES (1, 'ada@shop.io', 'Ada', '` + day + `T09:00:00Z', 0), (2, 'me@clearlook.dev', 'Me', '` + day + `T09:00:00Z', 1)`,
		`INSERT INTO sessions (id, user_id, method, last_seen_at, expires_at) VALUES (x'01', 1, 'google', '` + day + `T10:00:00Z', '2999-01-01')`,
		`INSERT INTO projects (id, organisation_id, name, created_at) VALUES (5, 1, 'shop.io', '` + day + `T09:30:00Z')`,
		`INSERT INTO projects (id, organisation_id, name, settings, created_at) VALUES (6, 2, 'Clearlook (internal)', '{"internal":1}', '` + day + `T09:30:00Z')`,
		`INSERT INTO site_totals (project_id, feature, day, name, n) VALUES (5, 'events', '` + day + `', '$pageview', 40), (5, 'events', '` + day + `', 'signup', 2), (6, 'events', '` + day + `', '$pageview', 999)`,
		`INSERT INTO site_usage (project_id, feature, month, used) VALUES (5, 'events', '` + day[:7] + `', 30), (6, 'events', '` + day[:7] + `', 500)`,
		`INSERT INTO login_attempts (email, ip, ok, at) VALUES ('x@y.z', '1.2.3.4', 0, '` + day + `T11:00:00Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	s := &Service{DB: db}
	if err := s.Days(ctx, 3); err != nil {
		t.Fatal(err)
	}
	get := func(metric, dim string) float64 {
		var v float64
		db.QueryRow(`SELECT value FROM admin_daily WHERE date = ? AND metric = ? AND dimension = ?`, day, metric, dim).Scan(&v)
		return v
	}
	// the owner and our own project never count
	if get("signups", "google") != 1 || get("sites_added", "script") != 1 || get("signins_failed", "") != 1 || get("active_accounts", "") != 1 || get("events_month", "") != 30 {
		rows, _ := db.Query(`SELECT metric, dimension, value FROM admin_daily WHERE date = ?`, day)
		for rows.Next() {
			var m, d string
			var v float64
			rows.Scan(&m, &d, &v)
			t.Log(m, d, v)
		}
		t.Fatal("daily numbers are off")
	}
	// recomputing replaces, never doubles
	s.Days(ctx, 1)
	if get("events_month", "") != 30 || get("signups", "google") != 1 {
		t.Fatal("a recompute doubled the day")
	}
	if err := s.Minute(ctx); err != nil {
		t.Fatal(err)
	}
	var mem float64
	db.QueryRow(`SELECT value FROM admin_minute WHERE metric = 'go_memory_bytes'`).Scan(&mem)
	if mem <= 0 {
		t.Fatal("no memory sample")
	}
}
