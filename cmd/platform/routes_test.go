package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// routesFromSource reads every mux.HandleFunc pattern in the server's code, resolving the prefix
// variables files use ("GET "+p+"/insights" with p := "/api/projects/{id}"), so the cross-tenant
// test covers routes added later without anyone listing them.
func routesFromSource(t testing.TB) []string {
	root := filepath.Join("..", "..", "internal")
	lit := regexp.MustCompile(`HandleFunc\("((?:GET|POST|PATCH|PUT|DELETE) [^"]+)"`)
	pre := regexp.MustCompile(`HandleFunc\("(GET|POST|PATCH|PUT|DELETE) "\+([a-zA-Z]+)\+"([^"]*)"`)
	bare := regexp.MustCompile(`HandleFunc\("(GET|POST|PATCH|PUT|DELETE) "\+([a-zA-Z]+),`)
	assign := regexp.MustCompile(`(?m)^\s*([a-zA-Z]+) :?= "(/[^"]*)"`)
	seen := map[string]bool{}
	filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, _ := os.ReadFile(path)
		src := string(b)
		vars := map[string]string{}
		for _, m := range assign.FindAllStringSubmatch(src, -1) {
			vars[m[1]] = m[2]
		}
		for _, m := range lit.FindAllStringSubmatch(src, -1) {
			seen[m[1]] = true
		}
		for _, m := range pre.FindAllStringSubmatch(src, -1) {
			if v, ok := vars[m[2]]; ok {
				seen[m[1]+" "+v+m[3]] = true
			}
		}
		for _, m := range bare.FindAllStringSubmatch(src, -1) {
			if v, ok := vars[m[2]]; ok {
				seen[m[1]+" "+v] = true
			}
		}
		return nil
	})
	var out []string
	for r := range seen {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

func TestRouteList(t *testing.T) {
	rs := routesFromSource(t)
	if len(rs) < 150 {
		t.Fatalf("only %d routes found; the reader missed some", len(rs))
	}
	if os.Getenv("SHOW_ROUTES") != "" {
		for _, r := range rs {
			t.Log(r)
		}
	}
}
