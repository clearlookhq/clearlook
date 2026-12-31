package links

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"strings"
	"testing"
	"time"
)

// DL-23: 10,000 links in one call, within the limits
func TestBulkTenThousand(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	var b strings.Builder
	b.WriteString(`{"links":[`)
	for i := 0; i < maxBulk; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"deep_link":"https://shop.example/p/%d","domain":"go.shop.example","campaign":"spring"}`, i)
	}
	b.WriteString(`]}`)
	start := time.Now()
	w, out := e.do("POST", "/api/v1/links/bulk", b.String())
	took := time.Since(start)
	if w.Code != 201 || out["created"] != float64(maxBulk) {
		t.Fatalf("bulk: %d %v", w.Code, out["message"])
	}
	var n, slugs int
	e.s.db().QueryRow(`SELECT count(*), count(DISTINCT slug) FROM links WHERE project_id = 1 AND campaign = 'spring'`).Scan(&n, &slugs)
	if n != maxBulk || slugs != maxBulk {
		t.Fatalf("saved %d links with %d names", n, slugs)
	}
	links := out["links"].([]any)
	last := links[maxBulk-1].(map[string]any)
	if last["row"] != float64(maxBulk) || !strings.HasPrefix(fmt.Sprint(last["short_url"]), "https://go.shop.example/") || last["deep_link"] != "https://shop.example/p/9999" || last["id"] == "" {
		t.Fatalf("the last row: %v", last)
	}
	t.Logf("10,000 links in %s", took.Round(time.Millisecond))

	// the hour's allowance is spent: one more bulk call is refused, saying how many fit
	w, out = e.do("POST", "/api/v1/links/bulk", `[{"deep_link":"https://shop.example/x"}]`)
	if w.Code != 429 || !strings.Contains(fmt.Sprint(out["message"]), "0 more fit now") {
		t.Fatalf("over the hour: %d %v", w.Code, out)
	}
}

func TestBulkLimits(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	// over 10,000 in one call
	var b strings.Builder
	b.WriteString("deep_link\n")
	for i := 0; i <= maxBulk; i++ {
		fmt.Fprintf(&b, "https://shop.example/p/%d\n", i)
	}
	w, out := e.do("POST", "/api/v1/links/bulk", b.String(), "Content-Type", "text/csv")
	if w.Code != 413 || !strings.Contains(fmt.Sprint(out["message"]), "Split it into 2 calls") {
		t.Fatalf("too many: %d %v", w.Code, out)
	}
	// a project with no domain or app of its own makes 100 an hour
	b.Reset()
	b.WriteString("deep_link\n")
	for i := 0; i < 101; i++ {
		fmt.Fprintf(&b, "https://other.example/p/%d\n", i)
	}
	w, out = e.do("POST", "/api/v1/links/bulk", b.String(), "Content-Type", "text/csv", "X-Clearlook-Project", "2")
	if w.Code != 429 || !strings.Contains(fmt.Sprint(out["message"]), "own domain or app") {
		t.Fatalf("no own domain: %d %v", w.Code, out)
	}
	var n int
	e.s.db().QueryRow(`SELECT count(*) FROM links WHERE project_id = 2`).Scan(&n)
	if n != 0 {
		t.Fatalf("a refused call made %d links", n)
	}
}

// a CSV with problems: each named by row and field; nothing made unless asked
func TestBulkCSVProblems(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	csv := "Deep link,Slug,Title,Tags,UTM source\n" +
		"https://shop.example/a,summer,Summer,ads|email,instagram\n" +
		"javascript:alert(1),,Bad,,\n" +
		",,,,\n" + // blank: skipped, not a problem
		"https://shop.example/b,summer,Twin,,\n" +
		"https://shop.example/c,,Third,,\n"
	w, out := e.do("POST", "/api/v1/links/bulk", csv, "Content-Type", "text/csv")
	if w.Code != 422 || out["created"] != 0.0 || out["invalid"] != 2.0 || out["valid"] != 2.0 {
		t.Fatalf("problems: %d %v", w.Code, out)
	}
	probs := fmt.Sprint(out["problems"])
	if !strings.Contains(probs, "row:3") || !strings.Contains(probs, "field:destination") || !strings.Contains(probs, "row:5") || !strings.Contains(probs, "another row of this upload") {
		t.Fatalf("each problem names its row: %s", probs)
	}
	var n int
	e.s.db().QueryRow(`SELECT count(*) FROM links`).Scan(&n)
	if n != 0 {
		t.Fatalf("nothing is made: %d", n)
	}
	// a dry run checks, makes nothing
	if w, out := e.do("POST", "/api/v1/links/bulk?dry_run=1&skip_invalid=1", csv, "Content-Type", "text/csv"); w.Code != 200 || out["created"] != 0.0 || len(out["links"].([]any)) != 2 {
		t.Fatalf("dry run: %d %v", w.Code, out)
	}
	// skip_invalid makes the rows that pass, and the answer can be a sheet
	w, _ = e.do("POST", "/api/v1/links/bulk?skip_invalid=1&format=csv", csv, "Content-Type", "text/csv")
	if w.Code != 201 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv answer: %d %s", w.Code, w.Body)
	}
	sheet := w.Body.String()
	if !strings.Contains(sheet, "\n2,lnk_") || !strings.Contains(sheet, "/l/summer,summer,") || !strings.Contains(sheet, "\n3,,,,,,destination: ") {
		t.Fatalf("sheet:\n%s", sheet)
	}
	var title, tags, utm string
	e.s.db().QueryRow(`SELECT title, tags, utm FROM links WHERE slug = 'summer'`).Scan(&title, &tags, &utm)
	if title != "Summer" || tags != `["ads","email"]` || !strings.Contains(utm, `"source":"instagram"`) {
		t.Fatalf("row 1 saved as %s %s %s", title, tags, utm)
	}
	e.s.db().QueryRow(`SELECT count(*) FROM links`).Scan(&n)
	if n != 2 {
		t.Fatalf("made %d, want 2", n)
	}
	// a column bulk doesn't know is named
	if w, out := e.do("POST", "/api/v1/links/bulk", "deep_link,colour\nhttps://shop.example/a,red\n", "Content-Type", "text/csv"); w.Code != 400 || !strings.Contains(fmt.Sprint(out["message"]), `"colour"`) {
		t.Fatalf("unknown column: %d %v", w.Code, out)
	}
	// and an unknown JSON field names its row
	if w, out := e.do("POST", "/api/v1/links/bulk", `[{"deep_link":"https://shop.example/a"},{"deep_link":"https://shop.example/b","colour":"red"}]`); w.Code != 422 || !strings.Contains(fmt.Sprint(out["problems"]), "row:2") || !strings.Contains(fmt.Sprint(out["problems"]), "colour is not a link field") {
		t.Fatalf("unknown field: %d %v", w.Code, out)
	}
}

// deep links in bulk: app links get unguessable names, and a file can come from the dashboard's form
func TestBulkAppLinksAndUpload(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	csv := "deep_link,app_id,android_min_version\nhttps://shop.example/product/1," + app + ",7\nhttps://shop.example/product/2," + app + ",\n"
	var body bytes.Buffer
	mw := multipartFile(&body, "links.csv", csv)
	w, out := e.do("POST", "/api/projects/1/links/bulk", body.String(), "Content-Type", mw)
	if w.Code != 201 || out["created"] != 2.0 {
		t.Fatalf("upload: %d %v", w.Code, out)
	}
	for _, l := range out["links"].([]any) {
		if s := l.(map[string]any)["slug"].(string); len(s) != 12 {
			t.Fatalf("an app link nobody named has 12 characters: %q", s)
		}
	}
	var appJSON string
	e.s.db().QueryRow(`SELECT app FROM links WHERE destination = 'https://shop.example/product/1'`).Scan(&appJSON)
	var la LinkApp
	json.Unmarshal([]byte(appJSON), &la)
	if la.AppID != app || la.Android.MinVersion != "7" || la.Source != "api" {
		t.Fatalf("app saved as %s", appJSON)
	}
	// a viewer can't
	if w, _ := e.do("POST", "/api/projects/1/links/bulk", `[{"deep_link":"https://shop.example/a"}]`, "X-Role", "viewer"); w.Code != 403 {
		t.Fatalf("viewer: %d", w.Code)
	}
}

// multipartFile writes one file into a form body and says its Content-Type
func multipartFile(b *bytes.Buffer, name, content string) string {
	mw := multipart.NewWriter(b)
	f, _ := mw.CreateFormFile("file", name)
	f.Write([]byte(content))
	mw.Close()
	return mw.FormDataContentType()
}
