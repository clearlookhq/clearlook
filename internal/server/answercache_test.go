package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/query"
)

// settled days keep long, anything running into now keeps briefly
func TestAnswerTTL(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	past := &query.Range{From: "2026-11-01T00:00:00Z", To: "2026-11-08T00:00:00Z"}
	live := &query.Range{From: "2026-12-01T00:00:00Z", To: "2026-12-08T00:00:00Z"}
	for _, c := range []struct {
		spec query.Spec
		want time.Duration
	}{
		{query.Spec{Range: past}, answerPastTTL},
		{query.Spec{Range: live}, answerCurrentTTL},
		{query.Spec{Range: past, Compare: live}, answerCurrentTTL},
		{query.Spec{Range: &query.Range{From: "2026-11-09", To: "2026-11-15"}}, answerPastTTL},
		{query.Spec{Range: &query.Range{From: "2026-12-01", To: "2026-12-07"}}, answerCurrentTTL},
	} {
		if got := ttlFor(c.spec, now); got != c.want {
			t.Errorf("%+v: %v, want %v", c.spec.Range, got, c.want)
		}
	}
}

// the same question twice is computed once: the second answer is the first one, word for word
func TestAnswerCached(t *testing.T) {
	mux, toks := sitesSetup(t)
	ask := func(body string) []byte {
		req := httptest.NewRequest("POST", "/api/projects/1/query", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: auth.Cookie, Value: toks["ada"]})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	q := `{"kind":"web_overview","range":{"from":"2026-10-01","to":"2026-10-07"}}`
	a := ask(q)
	time.Sleep(1100 * time.Millisecond) // computed_at has whole seconds
	b := ask(q)
	var x, y struct {
		At string `json:"computed_at"`
	}
	json.Unmarshal(a, &x)
	json.Unmarshal(b, &y)
	if x.At == "" || x.At != y.At {
		t.Fatalf("asked twice: %s vs %s", x.At, y.At)
	}
}
