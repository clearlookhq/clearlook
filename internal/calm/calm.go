// Package calm keeps the server's own background work (sample data, warming caches, catching up
// after a restart) from crowding out people on a small machine:
//
//	people first   the app's API requests in flight are counted; background work waits for them
//	               (a short while at most, so it always moves on)
//	half a core    after each piece, background work rests as long as the piece took, so it uses
//	               about half of one core however long the backlog is
//
// Off until On is set (the server sets it), so tests and one-off commands run at full speed.
package calm

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// On turns pacing on; serve sets it at start
var On atomic.Bool

var people atomic.Int64

// Middleware counts the app's API requests while they are answered. Capture (/v1/...), streams and
// health checks don't count: they are not someone waiting on a page.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") && !strings.Contains(p, "/stream") && !strings.HasSuffix(p, "/events/live") &&
			!strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			people.Add(1)
			defer people.Add(-1)
		}
		next.ServeHTTP(w, r)
	})
}

// Waiting says how many people's requests are being answered now
func Waiting() int64 { return people.Load() }

// Yield waits while people are being answered, up to max
func Yield(ctx context.Context, max time.Duration) {
	if !On.Load() {
		return
	}
	deadline := time.Now().Add(max)
	for people.Load() > 0 && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Pace is called after a piece of background work that began at start: it rests as long as the
// piece took (capped at 5 s), then yields to people for up to 2 s
func Pace(ctx context.Context, start time.Time) {
	if !On.Load() {
		return
	}
	rest := min(time.Since(start), 5*time.Second)
	select {
	case <-ctx.Done():
		return
	case <-time.After(rest):
	}
	Yield(ctx, 2*time.Second)
}
