package calm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCalm(t *testing.T) {
	ctx := context.Background()
	// off: no waiting at all
	t0 := time.Now()
	Pace(ctx, t0.Add(-time.Second))
	if time.Since(t0) > 50*time.Millisecond {
		t.Fatal("paced while off")
	}
	On.Store(true)
	defer On.Store(false)
	// on: rests as long as the piece took
	t0 = time.Now()
	Pace(ctx, t0.Add(-200*time.Millisecond))
	if d := time.Since(t0); d < 190*time.Millisecond || d > 400*time.Millisecond {
		t.Fatalf("rest %v", d)
	}
	// a page request in flight holds background work back until it is answered
	release := make(chan struct{})
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/projects/1/query", nil))
	time.Sleep(30 * time.Millisecond)
	if Waiting() != 1 {
		t.Fatalf("waiting %d", Waiting())
	}
	go func() { time.Sleep(300 * time.Millisecond); close(release) }()
	t0 = time.Now()
	Yield(ctx, 2*time.Second)
	if d := time.Since(t0); d < 250*time.Millisecond || d > time.Second {
		t.Fatalf("yield %v", d)
	}
	// capture never counts
	h2 := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Waiting() != 0 {
			t.Error("capture counted")
		}
	}))
	h2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/b", nil))
}
