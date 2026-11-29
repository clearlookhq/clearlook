package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Verify: platform verify [--host h] [--project p] [--wait 120]
// Exits non-zero when a check fails, so it can gate a deploy.
func Verify(args []string, version string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	host := fs.String("host", "", "the server, like stats.example.com")
	proj := fs.String("project", "", "the project's slug, name or id (default: the one init picked)")
	wait := fs.Int("wait", 120, "seconds to wait for visits from the site, up to 120")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	se, err := connect(ctx, *host, version)
	if err != nil {
		return err
	}
	defer se.close()
	p, err := se.pickProject(ctx, *proj)
	if err != nil {
		return err
	}
	ok, err := verify(ctx, se, p, min(max(*wait, 0), 120), true)
	if err != nil {
		return err
	}
	if !ok {
		return errFailed
	}
	return nil
}

// errFailed: the checks ran and one failed; the checks already said why
var errFailed = errors.New("")

// ErrFailed reports whether err only means "a check failed" (main exits 1 without printing it)
func ErrFailed(err error) bool { return errors.Is(err, errFailed) }

type check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix"`
}

// verify sends a $verify marker with the project's write key and waits for it, which proves the
// key and the server; then, with site, it waits for visits from the site itself.
func verify(ctx context.Context, se *session, p project, waitS int, site bool) (bool, error) {
	var cfg installConfig
	if _, err := se.call(ctx, "get_install_config", map[string]any{"project": p.Slug}, &cfg); err != nil {
		return false, err
	}
	marker := shortID()
	fmt.Printf("Sending a test event (%s) to %s.\n", marker, cfg.Host)
	if err := sendMarker(ctx, cfg.Host, cfg.Key, marker); err != nil {
		fmt.Printf("  ✗ The server refused it: %v\n", err)
		return false, nil
	}
	var checks []check
	if _, err := se.call(ctx, "verify_install", map[string]any{"project": p.Slug, "marker": marker, "wait_s": 30}, &checks); err != nil {
		return false, err
	}
	ok := report(checks, "marker")
	if !ok || !site {
		return ok, nil
	}
	fmt.Printf("\nChecking visits from your site (up to %d seconds).\n", waitS)
	checks = nil
	if _, err := se.call(ctx, "verify_install", map[string]any{"project": p.Slug, "wait_s": waitS}, &checks); err != nil {
		return false, err
	}
	return report(checks, "events_arriving", "pageviews", "errors"), nil
}

// report prints the named checks; a failed or pending required check (all but errors) is not ok
func report(checks []check, names ...string) bool {
	ok := true
	for _, n := range names {
		for _, c := range checks {
			if c.Name != n {
				continue
			}
			mark := map[string]string{"pass": "✓", "fail": "✗", "pending": "…"}[c.Status]
			fmt.Printf("  %s %s\n", orStr(mark, "?"), c.Detail)
			if c.Status != "pass" && c.Fix != "" {
				fmt.Printf("    %s\n", c.Fix)
			}
			if c.Status != "pass" && c.Name != "errors" {
				ok = false
			}
		}
	}
	return ok
}

func shortID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return fmt.Sprintf("cli-%x", b)
}

func uuid4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func sendMarker(ctx context.Context, host, key, marker string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	body, _ := json.Marshal(map[string]any{
		"sent_at": now, "lib": map[string]string{"name": "clearlook-cli", "version": "1"},
		"events": []map[string]any{{"id": uuid4(), "event": "$verify", "timestamp": now, "device_id": "clearlook-cli", "properties": map[string]any{"marker": marker}}},
	})
	req, _ := http.NewRequestWithContext(ctx, "POST", host+"/v1/b?key="+key, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := httpc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	if res.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
			Error   any    `json:"error"`
		}
		json.Unmarshal(b, &e)
		return fmt.Errorf("%s %s", res.Status, orStr(e.Message, string(b)))
	}
	return nil
}
