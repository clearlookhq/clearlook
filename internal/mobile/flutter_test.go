package mobile

import (
	"os"
	"strings"
	"testing"
)

// A real Flutter symbol file (flutter build apk --split-debug-info=DIR); skipped without one.
//
//	CLEARLOOK_FLUTTER_SYMBOLS=DIR/app.android-arm64.symbols go test ./internal/mobile -run Flutter
func TestFlutterSymbols(t *testing.T) {
	p := os.Getenv("CLEARLOOK_FLUTTER_SYMBOLS")
	if p == "" {
		t.Skip("no CLEARLOOK_FLUTTER_SYMBOLS")
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	tab, err := ParseDsym(f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	img := tab.Images[0]
	if img.UUID == "" || img.TextAddr != 0 {
		t.Fatalf("image: %q %x", img.UUID, img.TextAddr)
	}
	// a function of the example app's own code, found by name, then looked up by address
	var lo uint64
	for _, fn := range img.Funcs {
		if n := img.Names[fn.Name]; strings.Contains(n, "Home") && strings.Contains(n, "build") && fn.Depth == 0 {
			lo = fn.Lo
			break
		}
	}
	if lo == 0 {
		t.Fatalf("Home.build not in %d functions", len(img.Funcs))
	}
	got := img.Lookup(lo + 4)
	if len(got) == 0 || !strings.Contains(got[len(got)-1].Function, "build") || !strings.HasSuffix(got[0].File, "main.dart") {
		t.Fatalf("lookup: %+v", got)
	}
	t.Logf("build ID %s, %d functions, %d line rows; %x → %+v", img.UUID, len(img.Funcs), len(img.Rows), lo+4, got)
	// past the prologue (line 0 rows), the body has its line numbers
	if body := img.Lookup(lo + 40); len(body) == 0 || body[0].Line == 0 {
		t.Fatalf("no line inside the function: %+v", body)
	}
}
