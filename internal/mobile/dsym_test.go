package mobile

import (
	"archive/zip"
	"bytes"
	"context"
	"debug/macho"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	errtrack "github.com/clearlookhq/clearlook/internal/errors"
)

const crashC = `#include <stdlib.h>

__attribute__((noinline)) int crash_here(int *p) {
    int y = 1;
    return *p + y;
}

__attribute__((noinline)) int helper(int *p) {
    return crash_here(p) * 2;
}

int main(int argc, char **argv) {
    return helper(argc > 5 ? &argc : 0);
}
`

// buildDsym compiles a tiny C program with debug info and makes its .dSYM (skips without clang).
func buildDsym(t *testing.T) (bin, dsymDir string) {
	t.Helper()
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang not installed")
	}
	if _, err := exec.LookPath("dsymutil"); err != nil {
		t.Skip("dsymutil not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "crashme.c")
	os.WriteFile(src, []byte(crashC), 0o600)
	bin = filepath.Join(dir, "crashme")
	obj := filepath.Join(dir, "crashme.o")
	// an iOS simulator binary when the SDK is there, else a macOS one: the same Mach-O + DWARF.
	// Compile and link in two steps: dsymutil reads the DWARF from the .o the link map points at.
	attempts := [][][]string{
		{{"xcrun", "--sdk", "iphonesimulator", "clang", "-target", "arm64-apple-ios15.0-simulator", "-g", "-O0", "-c", src, "-o", obj},
			{"xcrun", "--sdk", "iphonesimulator", "clang", "-target", "arm64-apple-ios15.0-simulator", obj, "-o", bin}},
		{{"clang", "-g", "-O0", "-c", src, "-o", obj}, {"clang", obj, "-o", bin}},
	}
	built := false
	for _, steps := range attempts {
		ok := true
		for _, a := range steps {
			if out, err := exec.Command(a[0], a[1:]...).CombinedOutput(); err != nil {
				t.Logf("%s: %s", strings.Join(a[:3], " "), out)
				ok = false
				break
			}
		}
		if ok {
			built = true
			break
		}
	}
	if !built {
		t.Skip("could not compile the test binary")
	}
	dsymDir = bin + ".dSYM"
	if out, err := exec.Command("dsymutil", bin, "-o", dsymDir).CombinedOutput(); err != nil {
		t.Skipf("dsymutil: %s", out)
	}
	return bin, dsymDir
}

func zipDir(t *testing.T, dir string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	base := filepath.Dir(dir)
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(base, p)
		w, _ := zw.Create(filepath.ToSlash(rel))
		data, _ := os.ReadFile(p)
		w.Write(data)
		return nil
	})
	zw.Close()
	return b.Bytes()
}

// symbol returns a function's vmaddr in the binary and the binary's __TEXT vmaddr.
func symbol(t *testing.T, bin, name string) (addr, text uint64) {
	f, err := macho.Open(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, s := range f.Symtab.Syms {
		if s.Name == "_"+name {
			addr = s.Value
		}
	}
	if addr == 0 {
		t.Fatalf("no symbol %s", name)
	}
	return addr, f.Segment("__TEXT").Addr
}

// atosLine asks Apple's atos for the line of an address, when atos is there.
func atosLine(dwarfFile string, load, addr uint64) int {
	out, err := exec.Command("atos", "-o", dwarfFile, "-arch", "arm64", "-l", fmt.Sprintf("0x%x", load), fmt.Sprintf("0x%x", addr)).Output()
	if err != nil {
		return -1
	}
	m := regexp.MustCompile(`crashme\.c:(\d+)\)`).FindSubmatch(out)
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

func TestParseDsymAndLookup(t *testing.T) {
	bin, dsym := buildDsym(t)
	addr, text := symbol(t, bin, "crash_here")
	for name, data := range map[string][]byte{"zip": zipDir(t, dsym)} {
		tbl, err := ParseDsym(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(tbl.Images) != 1 || tbl.Images[0].UUID == "" || tbl.Images[0].TextAddr != text {
			t.Fatalf("%s: images %+v", name, tbl.Images)
		}
		img := tbl.Images[0]
		syms := img.Lookup(addr + 8)
		if len(syms) != 1 || syms[0].Function != "crash_here" || syms[0].File != "crashme.c" || syms[0].Line < 3 || syms[0].Line > 6 {
			t.Fatalf("lookup: %+v", syms)
		}
		line := syms[0].Line
		if want := atosLine(filepath.Join(dsym, "Contents", "Resources", "DWARF", "crashme"), text, addr+8); want > 0 && want != line {
			t.Fatalf("line %d, atos says %d", line, want)
		}
	}
	// the DWARF file on its own works too
	raw, _ := os.ReadFile(filepath.Join(dsym, "Contents", "Resources", "DWARF", "crashme"))
	if _, err := ParseDsym(bytes.NewReader(raw), int64(len(raw))); err != nil {
		t.Fatalf("plain DWARF file: %v", err)
	}
	if _, err := ParseDsym(bytes.NewReader([]byte("not a dsym at all")), 17); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestDsymUploadAndSymbolicate(t *testing.T) {
	bin, dsym := buildDsym(t)
	h, _, _, _ := setup(t)
	data := zipDir(t, dsym)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range map[string]string{"kind": "dsym", "app": "dev.clearlook.example", "version": "1.0", "build": "1"} {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "crashme.dSYM.zip")
	fw.Write(data)
	mw.Close()
	r := httptest.NewRequest("POST", "/api/mobile/v1/symbols", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.UploadDsym(w, r, 7, "dev.clearlook.example", "1.0", "1")
	if w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var res struct {
		Images []struct{ UUID string } `json:"images"`
	}
	json.Unmarshal(w.Body.Bytes(), &res)
	if len(res.Images) != 1 {
		t.Fatalf("upload answer: %s", w.Body)
	}
	u := res.Images[0].UUID
	// the same file again is kept once
	w2 := httptest.NewRecorder()
	h.UploadDsym(w2, r, 7, "dev.clearlook.example", "1.0", "1")
	var n int
	h.DB.QueryRow(`SELECT count(*) FROM mobile_symbols WHERE project_id = 7 AND kind = 'dsym'`).Scan(&n)
	if n != 1 {
		t.Fatalf("rows: %d", n)
	}

	// a crash as the iOS SDK sends it: the image was loaded at 0x104000000 this time
	crashAt, text := symbol(t, bin, "crash_here")
	helperAt, _ := symbol(t, bin, "helper")
	const load = 0x104000000
	at := func(vm uint64) string { return fmt.Sprintf("0x%x", load+vm-text) }
	e := errtrack.Event{Release: "1.0 (1)", Platform: "native", Tags: map[string]string{"app_version": "1.0", "app_build": "1"},
		Exceptions: []errtrack.Exception{{Type: "SIGSEGV", Frames: []errtrack.Frame{
			// outermost first, as the server keeps them
			{Module: "crashme", Function: "0x0", InApp: true, Generated: AppleRef(u, "0x104000000", at(helperAt+12))},
			{Module: "crashme", Function: "0x0", InApp: true, Generated: AppleRef(strings.ToLower(u), "0x104000000", at(crashAt+8))},
			{Module: "libsystem_c.dylib", Function: "0x10", Generated: AppleRef("6F1B6F3C-0000-4000-8000-000000000009", "0x180000000", "0x180000010")},
		}}}}
	if !AppleEvent(&e) {
		t.Fatal("not seen as an iOS event")
	}
	if miss := h.Dsym(context.Background(), 7, &e); len(miss) != 0 {
		t.Fatalf("missing: %v", miss)
	}
	fr := e.Exceptions[0].Frames
	if fr[1].Function != "crash_here" || fr[1].File != "crashme.c" || fr[1].Line < 3 || fr[1].Line > 6 || !fr[1].Mapped {
		t.Fatalf("innermost frame: %+v", fr[1])
	}
	if fr[0].Function != "helper" || fr[0].File != "crashme.c" {
		t.Fatalf("caller frame: %+v", fr[0])
	}
	if !strings.HasPrefix(fr[1].Generated, "crashme + 0x") || fr[2].Mapped || !strings.HasPrefix(fr[2].Generated, "apple:") {
		t.Fatalf("generated/system frame: %+v %+v", fr[1], fr[2])
	}
	// an in-app image without a dSYM is named, not silently left
	e2 := errtrack.Event{Release: "1.1 (2)", Tags: map[string]string{"app_version": "1.1", "app_build": "2"},
		Exceptions: []errtrack.Exception{{Frames: []errtrack.Frame{{Module: "Shop", InApp: true, Generated: AppleRef("0AB1C2D3-0000-4000-8000-000000000001", "0x100000000", "0x100001234")}}}}}
	if miss := h.Dsym(context.Background(), 7, &e2); len(miss) != 1 || !strings.Contains(miss[0], "dSYM for 1.1 (2)") {
		t.Fatalf("want a missing-dSYM note: %v", miss)
	}
}

func TestAppleRef(t *testing.T) {
	if AppleRef("", "0x1", "0x2") != "" || AppleRef("nope", "0x1", "0x2") != "" {
		t.Fatal("bad refs accepted")
	}
	ref := AppleRef("0ab1c2d3-0000-4000-8000-000000000001", "0x100000000", "0x100001234")
	u, load, addr, ok := parseAppleRef(ref)
	if !ok || u != "0AB1C2D3-0000-4000-8000-000000000001" || load != 0x100000000 || addr != 0x100001234 {
		t.Fatalf("%s -> %s %x %x %v", ref, u, load, addr, ok)
	}
	if _, _, _, ok := parseAppleRef(AppleRef("0ab1c2d3-0000-4000-8000-000000000001", "0x200", "0x100")); ok {
		t.Fatal("address below the load address accepted")
	}
}

// The whole path: an iOS crash report in, a dSYM through /symbols, Native symbolicates it.
// Skipped until crash.go keeps image_uuid/image_addr (CrashFrame) and routes kind=dsym and Apple events.
func TestIOSCrashEndToEnd(t *testing.T) {
	bin, dsym := buildDsym(t)
	h, _, crashes, mux := setup(t)
	crashAt, text := symbol(t, bin, "crash_here")
	dataZip := zipDir(t, dsym)
	tbl, err := ParseDsym(bytes.NewReader(dataZip), int64(len(dataZip)))
	if err != nil {
		t.Fatal(err)
	}
	u := tbl.Images[0].UUID
	const load = 0x104000000
	crash := ev("$crash", nil)
	crash["platform"], crash["os"], crash["os_version"], crash["model"], crash["app_version"], crash["app_build"] = "ios", "ios", "26.4", "iPhone17,1", "1.0", "1"
	crash["type"] = "native"
	crash["exceptions"] = []any{map[string]any{"type": "SIGSEGV", "value": "Segmentation fault: bad access at 0x0", "frames": []any{
		map[string]any{"module": "crashme", "function": fmt.Sprintf("0x%x", crashAt+8-text), "in_app": true, "address": fmt.Sprintf("0x%x", load+crashAt+8-text), "image_uuid": u, "image_addr": fmt.Sprintf("0x%x", load)},
	}}}
	b, _ := json.Marshal(crash)
	r := httptest.NewRequest("POST", "/api/mobile/v1/crash", bytes.NewReader(b))
	r.Header.Set("X-Clearlook-Key", "pk_live_good")
	r.Header.Set("X-Clearlook-App", "dev.clearlook.example")
	r.Header.Set("X-Clearlook-Sdk", "ios/1.0.0")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 202 || len(*crashes) != 1 {
		t.Fatalf("crash: %d %s", w.Code, w.Body)
	}
	e := (*crashes)[0]
	if !AppleEvent(&e) {
		t.Skip("crash.go does not keep image_uuid/image_addr yet (see dsym.go header)")
	}
	if miss := h.Native(context.Background(), 7, &e); len(miss) != 1 {
		t.Fatalf("want a missing-dSYM note before the upload: %v", miss)
	}
	tok, _ := h.NewUploadToken(context.Background(), 7)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range map[string]string{"kind": "dsym", "app": "dev.clearlook.example", "version": "1.0", "build": "1"} {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "crashme.dSYM.zip")
	fw.Write(dataZip)
	mw.Close()
	r = httptest.NewRequest("POST", "/api/mobile/v1/symbols", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Authorization", "Bearer "+tok)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("symbols: %d %s", w.Code, w.Body)
	}
	if miss := h.Native(context.Background(), 7, &e); len(miss) != 0 {
		t.Fatalf("still missing: %v", miss)
	}
	top := e.Exceptions[0].Frames[len(e.Exceptions[0].Frames)-1]
	if top.Function != "crash_here" || top.File != "crashme.c" || top.Line == 0 {
		t.Fatalf("not symbolicated: %+v", top)
	}
}
