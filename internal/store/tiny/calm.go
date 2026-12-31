package tiny

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"sync"
)

// calm is the SQLite driver with request cancellation kept away from SQLite.
//
// modernc.org/sqlite answers a cancelled context with sqlite3_interrupt. Under a burst of
// cancelled requests (people closing tabs, timeouts) that can leave a pooled connection
// interrupted for good: every later statement on it fails with "interrupted (9)" until the
// process restarts. On 12-17 that broke sign-in and made the app show the first-run setup
// screen for three hours (TestCalmSurvivesCancelStorm reproduces it with the plain driver).
//
// So statements run with context.WithoutCancel. database/sql still watches the request's
// context: it stops reading rows and rolls back a transaction when the request goes away.
// A statement already inside SQLite finishes or meets busy_timeout (5 s), so nothing waits
// forever.
const calmName = "sqlite-calm"

var calmOnce sync.Once

func registerCalm() {
	calmOnce.Do(func() {
		probe, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			panic(err)
		}
		d := probe.Driver()
		probe.Close()
		sql.Register(calmName, calmDriver{d})
	})
}

type calmDriver struct{ d driver.Driver }

func (c calmDriver) Open(name string) (driver.Conn, error) {
	cn, err := c.d.Open(name)
	if err != nil {
		return nil, err
	}
	return calmConn{cn}, nil
}

type calmConn struct{ driver.Conn }

func still(ctx context.Context) context.Context { return context.WithoutCancel(ctx) }

func (c calmConn) Prepare(q string) (driver.Stmt, error) {
	s, err := c.Conn.Prepare(q)
	if err != nil {
		return nil, err
	}
	return calmStmt{s}, nil
}

func (c calmConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	var s driver.Stmt
	var err error
	if p, ok := c.Conn.(driver.ConnPrepareContext); ok {
		s, err = p.PrepareContext(still(ctx), q)
	} else {
		s, err = c.Conn.Prepare(q)
	}
	if err != nil {
		return nil, err
	}
	return calmStmt{s}, nil
}

func (c calmConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if b, ok := c.Conn.(driver.ConnBeginTx); ok {
		return b.BeginTx(still(ctx), opts)
	}
	return c.Conn.Begin() //nolint:staticcheck // fallback for drivers without BeginTx
}

func (c calmConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if e, ok := c.Conn.(driver.ExecerContext); ok {
		return e.ExecContext(still(ctx), q, args)
	}
	return nil, driver.ErrSkip
}

func (c calmConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if qc, ok := c.Conn.(driver.QueryerContext); ok {
		return qc.QueryContext(still(ctx), q, args)
	}
	return nil, driver.ErrSkip
}

func (c calmConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(still(ctx))
	}
	return nil
}

type calmStmt struct{ driver.Stmt }

func (s calmStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if e, ok := s.Stmt.(driver.StmtExecContext); ok {
		return e.ExecContext(still(ctx), args)
	}
	vals := make([]driver.Value, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	return s.Stmt.Exec(vals) //nolint:staticcheck // fallback
}

func (s calmStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if q, ok := s.Stmt.(driver.StmtQueryContext); ok {
		return q.QueryContext(still(ctx), args)
	}
	vals := make([]driver.Value, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	return s.Stmt.Query(vals) //nolint:staticcheck // fallback
}
