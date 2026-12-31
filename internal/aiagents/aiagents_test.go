package aiagents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestMatch(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)": "GPTBot",
		"Mozilla/5.0 (compatible; ChatGPT-User/1.0; +https://openai.com/bot)":                                    "ChatGPT-User",
		"Mozilla/5.0 (compatible; ClaudeBot/1.0; +claudebot@anthropic.com)":                                      "ClaudeBot",
		"Mozilla/5.0 (compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)":                      "PerplexityBot",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15":      "",
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)":                               "",
	} {
		got := ""
		if b := Match(ua); b != nil {
			got = b.Name
		}
		if got != want {
			t.Errorf("%s → %q, want %q", ua[:40], got, want)
		}
	}
}

func TestCrawl(t *testing.T) {
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	a := &API{DB: meta.DB(), Now: func() time.Time { return time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC) },
		Project: func(_ *http.Request, key string) (int64, error) {
			if key == "pk_ok" {
				return 1, nil
			}
			return 0, nil
		}}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	post := func(body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/crawl", strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if c, _ := post(`{"key":"pk_bad","ua":"GPTBot","path":"/"}`); c != 401 {
		t.Fatalf("a bad key: %d", c)
	}
	c, out := post(`{"key":"pk_ok","hits":[{"ua":"Mozilla/5.0 (compatible; GPTBot/1.2)","path":"/pricing?ref=x"},{"ua":"Mozilla/5.0 (compatible; GPTBot/1.2)","path":"/pricing"},{"ua":"Safari","path":"/"},{"ua":"ClaudeBot/1.0","url":"https://shop.example/docs#a"}]}`)
	if c != 200 || out["kept"] != float64(3) {
		t.Fatalf("crawl: %d %v", c, out)
	}
	var reads int
	var bots int
	meta.DB().QueryRow(`SELECT reads FROM ai_reads WHERE bot = 'GPTBot' AND path = '/pricing'`).Scan(&reads)
	meta.DB().QueryRow(`SELECT count(*) FROM ai_reads WHERE bot = 'ClaudeBot' AND path = '/docs'`).Scan(&bots)
	if reads != 2 || bots != 1 {
		t.Fatalf("reads %d, claude %d", reads, bots)
	}
	// a visit from the operator's own address is verified; another address, or our own test, is not
	a.Verify = func(bot, ip string) bool { return bot == "OAI-SearchBot" && ip == "9.9.9.9" }
	_, out = post(`{"key":"pk_ok","hits":[{"ua":"OAI-SearchBot/1.0","path":"/v","ip":"9.9.9.9"},{"ua":"OAI-SearchBot/1.0","path":"/v","ip":"1.1.1.1"},{"ua":"OAI-SearchBot/1.0 Clearlook-Check/1.0","path":"/v","ip":"9.9.9.9"}]}`)
	var verified int
	meta.DB().QueryRow(`SELECT reads, verified FROM ai_reads WHERE path = '/v'`).Scan(&reads, &verified)
	if out["kept"] != float64(2) || reads != 2 || verified != 1 {
		t.Fatalf("kept %v, reads %d, verified %d", out["kept"], reads, verified)
	}
}
