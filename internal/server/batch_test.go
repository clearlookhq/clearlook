package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clearlookhq/clearlook/internal/auth"
)

// /query/batch answers each question as /query would, in order, one bad question failing alone;
// a team without the site gets nothing
func TestQueryBatch(t *testing.T) {
	mux, toks := sitesSetup(t)
	ask := func(tok, path, body string) (int, []byte) {
		req := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: auth.Cookie, Value: tok})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.Bytes()
	}
	q := `{"kind":"web_overview","range":{"from":"2026-11-09","to":"2026-11-15"}}`
	code, one := ask(toks["ada"], "/api/projects/1/query", q)
	if code != 200 {
		t.Fatalf("single: %d %s", code, one)
	}
	code, raw := ask(toks["ada"], "/api/projects/1/query/batch", `{"queries":[`+q+`,{"kind":"nope"},`+q+`]}`)
	if code != 200 {
		t.Fatalf("batch: %d %s", code, raw)
	}
	var out struct {
		Answers []struct {
			Status int `json:"status"`
			Body   struct {
				Results json.RawMessage `json:"results"`
				Code    string          `json:"code"`
			} `json:"body"`
		} `json:"answers"`
	}
	json.Unmarshal(raw, &out)
	var single struct {
		Results json.RawMessage `json:"results"`
	}
	json.Unmarshal(one, &single)
	if len(out.Answers) != 3 || out.Answers[0].Status != 200 || out.Answers[1].Status != 400 || out.Answers[2].Status != 200 ||
		string(out.Answers[0].Body.Results) != string(single.Results) {
		t.Fatalf("answers: %s", raw)
	}
	if code, _ := ask(toks["gus"], "/api/projects/1/query/batch", `{"queries":[`+q+`]}`); code == 200 {
		t.Fatal("another team read site 1")
	}
	many := `{"queries":[` + q
	for range 40 {
		many += "," + q
	}
	if code, _ := ask(toks["ada"], "/api/projects/1/query/batch", many+`]}`); code != 400 {
		t.Fatalf("41 questions: %d", code)
	}
}
