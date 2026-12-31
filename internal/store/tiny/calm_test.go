package tiny

import (
	"context"
	"database/sql"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// storm runs many short-deadline reads and writes at once, then counts plain reads that fail.
func storm(t *testing.T, driverName string) (ran int64, bad int) {
	dsn := "file:" + t.TempDir() + "/m.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`)
	for i := 0; i < 2000; i++ {
		db.Exec(`INSERT INTO t (v) VALUES (?)`, strings.Repeat("x", 200))
	}
	var wg sync.WaitGroup
	stop := time.Now().Add(3 * time.Second)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(stop) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Duration(rand.Intn(300))*time.Microsecond)
				switch rand.Intn(4) {
				case 0:
					var n int
					db.QueryRowContext(ctx, `SELECT count(*) FROM t a, t b WHERE a.id < 50 AND b.id < 50`).Scan(&n)
				case 1:
					if rows, err := db.QueryContext(ctx, `SELECT v FROM t`); err == nil {
						for rows.Next() {
						}
						rows.Close()
					}
				case 2:
					db.ExecContext(ctx, `UPDATE t SET v = v WHERE id = ?`, rand.Intn(2000))
				case 3:
					if tx, err := db.BeginTx(ctx, nil); err == nil {
						tx.ExecContext(ctx, `UPDATE t SET v = v WHERE id = ?`, rand.Intn(2000))
						tx.Commit()
					}
				}
				cancel()
				atomic.AddInt64(&ran, 1)
			}
		}()
	}
	wg.Wait()
	for i := 0; i < 200; i++ {
		var n int
		if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM t`).Scan(&n); err != nil {
			bad++
		}
	}
	return ran, bad
}

// TestCalmSurvivesCancelStorm: the 12-17 outage. The plain driver ends with connections that
// answer "interrupted (9)" forever; the calm one keeps working.
func TestCalmSurvivesCancelStorm(t *testing.T) {
	registerCalm()
	if testing.Short() {
		t.Skip("storm takes a few seconds")
	}
	ran, bad := storm(t, calmName)
	if bad > 0 {
		t.Fatalf("calm driver: %d of 200 reads failed after %d cancelled statements", bad, ran)
	}
	if _, plainBad := storm(t, "sqlite"); plainBad == 0 {
		t.Log("the plain driver survived this storm too; the guard still holds")
	}
}
