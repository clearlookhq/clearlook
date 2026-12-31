package mobile

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"debug/dwarf"
	"debug/macho"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	errtrack "github.com/clearlookhq/clearlook/internal/errors"
	"github.com/google/uuid"
)

/* iOS symbolication (mobile PRD F2, M2). An iOS crash arrives with raw return addresses: each frame
 * carries the address, its image's UUID and the address the image was loaded at (ASLR moves it on
 * every launch). A build's dSYM maps (image UUID, address - load address + __TEXT vmaddr) back to
 * function, file and line through its DWARF.
 *
 * Upload: POST /api/mobile/v1/symbols, kind=dsym, file = a zipped .dSYM bundle (one or several), a
 * gzip of one, or the Mach-O DWARF file itself (…/Contents/Resources/DWARF/<App>). The DWARF is read
 * once at upload and kept as a compact table (functions with their ranges, the line table), gob +
 * gzip, next to the mapping files. The raw dSYM is not kept.
 *
 * Wire-up (crash.go): a frame keeps its image in Frame.Generated as AppleRef(uuid, image_addr,
 * address) until it is symbolicated; Native hands such events to Dsym. */

const (
	dsymMaxUpload   = 512 << 20 // a zipped dSYM of a big app
	dsymMaxBinary   = 1 << 30   // one unzipped DWARF file
	appleRefPrefix  = "apple:"
	dsymCacheTables = 4
)

// AppleRef packs an unsymbolicated iOS frame's image into Frame.Generated: apple:<uuid>:<image_addr>:<address>.
// It returns "" when the frame has no image (then there is nothing to symbolicate).
func AppleRef(imageUUID, imageAddr, address string) string {
	u := normUUID(imageUUID)
	if u == "" || imageAddr == "" || address == "" {
		return ""
	}
	return appleRefPrefix + u + ":" + imageAddr + ":" + address
}

func parseAppleRef(s string) (u string, image, addr uint64, ok bool) {
	if !strings.HasPrefix(s, appleRefPrefix) {
		return "", 0, 0, false
	}
	p := strings.Split(s[len(appleRefPrefix):], ":")
	if len(p) != 3 {
		return "", 0, 0, false
	}
	image, err1 := parseHex(p[1])
	addr, err2 := parseHex(p[2])
	if err1 != nil || err2 != nil || addr < image {
		return "", 0, 0, false
	}
	return p[0], image, addr, true
}

func parseHex(s string) (uint64, error) {
	return strconv.ParseUint(strings.TrimPrefix(strings.ToLower(s), "0x"), 16, 64)
}

func normUUID(s string) string {
	u, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return strings.ToUpper(u.String())
}

// AppleEvent: an iOS crash whose frames still wait for a dSYM.
func AppleEvent(e *errtrack.Event) bool {
	for _, x := range e.Exceptions {
		for _, f := range x.Frames {
			if strings.HasPrefix(f.Generated, appleRefPrefix) {
				return true
			}
		}
	}
	return false
}

/* ── the compact symbol table ── */

type dsymFunc struct {
	Lo, Hi   uint64
	Name     int32 // index into Names
	Depth    int32 // 0 = a function, >0 = code inlined into it
	CallFile int32 // inlined code: where it was called from (index into Files, -1 none)
	CallLine int32
}

type dsymRow struct {
	Addr uint64
	File int32 // index into Files; -1 = end of a sequence
	Line int32
}

// DsymImage is one binary (one architecture) of a dSYM.
type DsymImage struct {
	UUID     string
	Arch     string
	Name     string
	TextAddr uint64 // __TEXT vmaddr: where addresses start before ASLR
	Names    []string
	Files    []string
	Funcs    []dsymFunc // sorted by Lo
	Rows     []dsymRow  // sorted by Addr
	Syms     []dsymFunc // the symbol table, for code without debug info
}

// DsymTable is everything in one upload.
type DsymTable struct {
	Images []*DsymImage
}

func (t *DsymTable) image(u string) *DsymImage {
	for _, img := range t.Images {
		if img.UUID == u {
			return img
		}
	}
	return nil
}

// Symbol is one source frame for an address.
type Symbol struct {
	Function string
	File     string
	Line     int
}

// Lookup maps an address as the binary sees it (TextAddr-based) to its source frames, innermost
// first: code inlined into a function gives one frame per inlining level, like atos -i.
func (img *DsymImage) Lookup(vm uint64) []Symbol {
	var chain []dsymFunc
	i := sort.Search(len(img.Funcs), func(i int) bool { return img.Funcs[i].Lo > vm })
	for j := i - 1; j >= 0 && i-j <= 8192; j-- {
		if f := img.Funcs[j]; vm >= f.Lo && vm < f.Hi {
			chain = append(chain, f)
		}
	}
	// outermost first: lower depth, then the wider range
	sort.Slice(chain, func(a, b int) bool {
		if chain[a].Depth != chain[b].Depth {
			return chain[a].Depth < chain[b].Depth
		}
		return chain[a].Hi-chain[a].Lo > chain[b].Hi-chain[b].Lo
	})
	file, line := "", 0
	if r := sort.Search(len(img.Rows), func(i int) bool { return img.Rows[i].Addr > vm }) - 1; r >= 0 && img.Rows[r].File >= 0 {
		file, line = img.Files[img.Rows[r].File], int(img.Rows[r].Line)
	}
	if len(chain) == 0 {
		fn := ""
		if k := sort.Search(len(img.Syms), func(i int) bool { return img.Syms[i].Lo > vm }) - 1; k >= 0 && vm < img.Syms[k].Hi {
			fn = img.Names[img.Syms[k].Name]
		}
		if fn == "" && file == "" {
			return nil
		}
		return []Symbol{{Function: fn, File: file, Line: line}}
	}
	out := make([]Symbol, 0, len(chain))
	for k := len(chain) - 1; k >= 0; k-- {
		out = append(out, Symbol{Function: img.Names[chain[k].Name], File: file, Line: line})
		// the next one out is where this one was inlined
		if c := chain[k]; c.CallFile >= 0 && int(c.CallFile) < len(img.Files) {
			file, line = img.Files[c.CallFile], int(c.CallLine)
		}
	}
	return out
}

/* ── reading a dSYM ── */

// ParseDsym reads every binary in a dSYM upload: a zip (of .dSYM bundles), a gzip of one of those,
// or a Mach-O file (thin or universal) with DWARF. Big entries go through a temp file, never memory.
func ParseDsym(r io.ReaderAt, size int64) (*DsymTable, error) {
	head := make([]byte, 4)
	if _, err := r.ReadAt(head, 0); err != nil {
		return nil, errors.New("empty file")
	}
	t := &DsymTable{}
	switch {
	case head[0] == 'P' && head[1] == 'K':
		zr, err := zip.NewReader(r, size)
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			// only the DWARF binaries: Foo.app.dSYM/Contents/Resources/DWARF/Foo
			// Flutter: app.android-arm64.symbols, app.ios-arm64.symbols (ELF with DWARF)
			flutter := strings.HasSuffix(f.Name, ".symbols")
			if f.FileInfo().IsDir() || (!flutter && !strings.Contains(f.Name, "/Resources/DWARF/")) || strings.HasPrefix(path.Base(f.Name), ".") {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			err = viaTemp(rc, dsymMaxBinary, func(ra io.ReaderAt, n int64) error {
				if flutter {
					return t.addELF(ra)
				}
				return t.addMachO(ra)
			})
			rc.Close()
			if err != nil {
				slog.Debug("dsym: skip entry", "name", f.Name, "err", err)
			}
		}
	case head[0] == 0x1f && head[1] == 0x8b:
		gz, err := gzip.NewReader(io.NewSectionReader(r, 0, size))
		if err != nil {
			return nil, err
		}
		var inner *DsymTable
		err = viaTemp(gz, dsymMaxBinary, func(ra io.ReaderAt, n int64) error {
			var e error
			inner, e = ParseDsym(ra, n)
			return e
		})
		if err != nil {
			return nil, err
		}
		t = inner
	case head[0] == 0x7f && head[1] == 'E' && head[2] == 'L' && head[3] == 'F':
		if err := t.addELF(r); err != nil {
			return nil, err
		}
	default:
		if err := t.addMachO(r); err != nil {
			return nil, err
		}
	}
	if len(t.Images) == 0 {
		return nil, errors.New("no DWARF binaries found")
	}
	return t, nil
}

func viaTemp(src io.Reader, limit int64, fn func(io.ReaderAt, int64) error) error {
	tmp, err := os.CreateTemp("", "clearlook-dsym-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return errors.New("file too large")
	}
	return fn(tmp, n)
}

func (t *DsymTable) addMachO(r io.ReaderAt) error {
	if fat, err := macho.NewFatFile(r); err == nil {
		defer fat.Close()
		for _, a := range fat.Arches {
			if img, err := readImage(a.File); err == nil {
				t.Images = append(t.Images, img)
			}
		}
		return nil
	}
	f, err := macho.NewFile(r)
	if err != nil {
		return fmt.Errorf("not a Mach-O file: %w", err)
	}
	defer f.Close()
	img, err := readImage(f)
	if err != nil {
		return err
	}
	t.Images = append(t.Images, img)
	return nil
}

const lcUUID = 0x1b

func machoUUID(f *macho.File) string {
	for _, l := range f.Loads {
		raw := l.Raw()
		if len(raw) >= 24 && f.ByteOrder.Uint32(raw) == lcUUID {
			u, err := uuid.FromBytes(raw[8:24])
			if err == nil {
				return strings.ToUpper(u.String())
			}
		}
	}
	return ""
}

func archName(f *macho.File) string {
	switch f.Cpu {
	case macho.CpuArm64:
		if f.SubCpu&0xff == 2 {
			return "arm64e"
		}
		return "arm64"
	case macho.CpuAmd64:
		return "x86_64"
	case macho.CpuArm:
		return "armv7"
	}
	return f.Cpu.String()
}

func readImage(f *macho.File) (*DsymImage, error) {
	img := &DsymImage{UUID: machoUUID(f), Arch: archName(f)}
	if img.UUID == "" {
		return nil, errors.New("no LC_UUID")
	}
	if s := f.Segment("__TEXT"); s != nil {
		img.TextAddr = s.Addr
	}
	names := map[string]int32{}
	name := func(s string) int32 {
		if i, ok := names[s]; ok {
			return i
		}
		i := int32(len(img.Names))
		img.Names = append(img.Names, s)
		names[s] = i
		return i
	}
	files := map[string]int32{}
	file := func(s string) int32 {
		if i, ok := files[s]; ok {
			return i
		}
		i := int32(len(img.Files))
		img.Files = append(img.Files, s)
		files[s] = i
		return i
	}
	if d, err := f.DWARF(); err == nil {
		readDWARF(d, img, name, file)
	}
	// the symbol table: names for code without debug info (and a fallback when DWARF is missing)
	if f.Symtab != nil {
		var syms []macho.Symbol
		for _, s := range f.Symtab.Syms {
			if s.Type&0x0e == 0x0e && s.Sect > 0 && s.Value != 0 && s.Name != "" { // N_SECT
				syms = append(syms, s)
			}
		}
		sort.Slice(syms, func(i, j int) bool { return syms[i].Value < syms[j].Value })
		for i, s := range syms {
			hi := s.Value + 4096
			if i+1 < len(syms) {
				hi = syms[i+1].Value
			}
			img.Syms = append(img.Syms, dsymFunc{Lo: s.Value, Hi: hi, Name: name(strings.TrimPrefix(s.Name, "_"))})
		}
	}
	sort.Slice(img.Funcs, func(i, j int) bool { return img.Funcs[i].Lo < img.Funcs[j].Lo })
	sort.SliceStable(img.Rows, func(i, j int) bool { return img.Rows[i].Addr < img.Rows[j].Addr })
	if len(img.Funcs) == 0 && len(img.Rows) == 0 && len(img.Syms) == 0 {
		return nil, errors.New("no debug info")
	}
	return img, nil
}

// readDWARF collects functions (qualified by their type or namespace), inlined ranges with their
// call sites, and the line table. Swift and C++ often name a function only on its declaration or
// abstract origin, so names are resolved through those references at the end.
func readDWARF(d *dwarf.Data, img *DsymImage, name func(string) int32, file func(string) int32) {
	type scope struct {
		name  string
		depth int // inlined depth for children
		named bool
	}
	type info struct {
		q    string
		ref  dwarf.Offset
		link string
	}
	infos := map[dwarf.Offset]info{}
	type pending struct {
		ranges   [][2]uint64
		self     dwarf.Offset
		depth    int32
		callFile int32
		callLine int32
	}
	var todo []pending
	r := d.Reader()
	var stack []scope
	var cuFiles []*dwarf.LineFile
	for {
		e, err := r.Next()
		if err != nil || e == nil {
			break
		}
		if e.Tag == 0 { // end of a list of children
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if e.Tag == dwarf.TagCompileUnit {
			stack = stack[:0]
			cuFiles = readLines(d, e, img, file)
		}
		parentName, depth := "", 0
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].named {
				parentName = stack[i].name
				break
			}
		}
		if len(stack) > 0 {
			depth = stack[len(stack)-1].depth
		}
		own, _ := e.Val(dwarf.AttrName).(string)
		q := own
		if own != "" && parentName != "" {
			q = parentName + "." + own
		}
		in := info{q: q}
		if ref, ok := e.Val(dwarf.AttrSpecification).(dwarf.Offset); ok {
			in.ref = ref
		} else if ref, ok := e.Val(dwarf.AttrAbstractOrigin).(dwarf.Offset); ok {
			in.ref = ref
		}
		in.link, _ = e.Val(dwarf.AttrLinkageName).(string)
		if in.q != "" || in.ref != 0 || in.link != "" {
			infos[e.Offset] = in
		}
		childDepth := depth
		if e.Tag == dwarf.TagSubprogram || e.Tag == dwarf.TagInlinedSubroutine {
			if ranges, _ := d.Ranges(e); len(ranges) > 0 {
				p := pending{ranges: ranges, self: e.Offset, depth: int32(depth), callFile: -1}
				if e.Tag == dwarf.TagInlinedSubroutine {
					if cf, ok := e.Val(dwarf.AttrCallFile).(int64); ok && cf >= 0 && int(cf) < len(cuFiles) && cuFiles[cf] != nil {
						p.callFile = file(shortPath(cuFiles[cf].Name))
					}
					if cl, ok := e.Val(dwarf.AttrCallLine).(int64); ok {
						p.callLine = int32(cl)
					}
				}
				todo = append(todo, p)
				childDepth = depth + 1
			}
		}
		if e.Children {
			named := false
			switch e.Tag {
			case dwarf.TagStructType, dwarf.TagClassType, dwarf.TagEnumerationType, dwarf.TagNamespace, dwarf.TagUnionType:
				named = q != ""
			}
			stack = append(stack, scope{name: q, depth: childDepth, named: named})
		}
	}
	var resolve func(off dwarf.Offset, hops int) (string, string)
	resolve = func(off dwarf.Offset, hops int) (string, string) {
		in, ok := infos[off]
		if !ok || hops > 8 {
			return "", ""
		}
		if in.q != "" {
			return in.q, in.link
		}
		if in.ref != 0 {
			if q, l := resolve(in.ref, hops+1); q != "" {
				return q, l
			} else if in.link == "" {
				return "", l
			}
		}
		return "", in.link
	}
	for _, p := range todo {
		n, link := resolve(p.self, 0)
		if n == "" {
			n = link // a mangled name beats none
		}
		if n == "" {
			n = "?"
		}
		id := name(n)
		for _, rg := range p.ranges {
			if rg[1] > rg[0] {
				img.Funcs = append(img.Funcs, dsymFunc{Lo: rg[0], Hi: rg[1], Name: id, Depth: p.depth, CallFile: p.callFile, CallLine: p.callLine})
			}
		}
	}
}

func readLines(d *dwarf.Data, cu *dwarf.Entry, img *DsymImage, file func(string) int32) []*dwarf.LineFile {
	lr, err := d.LineReader(cu)
	if err != nil || lr == nil {
		return nil
	}
	var le dwarf.LineEntry
	for {
		if err := lr.Next(&le); err != nil {
			return lr.Files()
		}
		if le.EndSequence {
			img.Rows = append(img.Rows, dsymRow{Addr: le.Address, File: -1})
			continue
		}
		f := ""
		if le.File != nil {
			f = le.File.Name
		}
		img.Rows = append(img.Rows, dsymRow{Addr: le.Address, File: file(shortPath(f)), Line: int32(le.Line)})
	}
}

// shortPath keeps the project-relative part of a build path: /Users/x/Shop/Sources/Pay.swift -> Sources/Pay.swift
func shortPath(p string) string {
	p = filepath.ToSlash(p)
	for _, mark := range []string{"/Sources/", "/Source/", "/src/", "/Classes/"} {
		if i := strings.LastIndex(p, mark); i >= 0 {
			return p[i+1:]
		}
	}
	return path.Base(p)
}

/* ── storage ── */

func encodeTable(t *DsymTable) ([]byte, error) {
	var b bytes.Buffer
	if err := gob.NewEncoder(&b).Encode(t); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

var dsymCache = struct {
	sync.Mutex
	m    map[string]*DsymTable
	keys []string
}{m: map[string]*DsymTable{}}

func (h *Handler) dsymTable(pid int64, sha string) *DsymTable {
	k := fmt.Sprint(pid, "/", sha)
	dsymCache.Lock()
	if t, ok := dsymCache.m[k]; ok {
		dsymCache.Unlock()
		return t
	}
	dsymCache.Unlock()
	f, err := os.Open(h.symbolPath(pid, sha))
	if err != nil {
		return nil
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	var t DsymTable
	if gob.NewDecoder(gz).Decode(&t) != nil {
		return nil
	}
	dsymCache.Lock()
	dsymCache.m[k] = &t
	dsymCache.keys = append(dsymCache.keys, k)
	if len(dsymCache.keys) > dsymCacheTables {
		delete(dsymCache.m, dsymCache.keys[0])
		dsymCache.keys = dsymCache.keys[1:]
	}
	dsymCache.Unlock()
	return &t
}

// UploadDsym stores a dSYM sent to /api/mobile/v1/symbols with kind=dsym. The caller has checked the
// upload token (pid), parsed the multipart form and validated app, version and build.
func (h *Handler) UploadDsym(w http.ResponseWriter, r *http.Request, pid int64, app, version, build string) {
	f, hdr, err := r.FormFile("file")
	if err != nil {
		problem(w, 400, "invalid_upload", "Send the dSYM (a zipped .dSYM folder) in a field called file.", 0)
		return
	}
	defer f.Close()
	if hdr.Size > dsymMaxUpload {
		problem(w, 413, "payload_too_large", "A dSYM upload is at most 512 MB. Zip the .dSYM folder.", 0)
		return
	}
	t, err := ParseDsym(f, hdr.Size)
	if err != nil {
		problem(w, 400, "invalid_upload", "That is not a dSYM. Zip the .dSYM folder from the archive (dSYMs/YourApp.app.dSYM) and send it.", 0)
		return
	}
	body, err := encodeTable(t)
	if err != nil {
		problem(w, 500, "unavailable", "Could not read the dSYM.", 0)
		return
	}
	sha := sum(body)
	p := h.symbolPath(pid, sha)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		problem(w, 500, "unavailable", "Could not store the file.", 0)
		return
	}
	var gzb bytes.Buffer
	zw := gzip.NewWriter(&gzb)
	zw.Write(body)
	zw.Close()
	if err := os.WriteFile(p, gzb.Bytes(), 0o600); err != nil {
		problem(w, 500, "unavailable", "Could not store the file.", 0)
		return
	}
	var appID *int64
	var id int64
	if h.DB.QueryRowContext(r.Context(), `SELECT id FROM mobile_apps WHERE project_id = ? AND platform = 'ios' AND bundle_id = ?`, pid, app).Scan(&id) == nil {
		appID = &id
	}
	sid := ""
	// one build may send several dSYMs (the app, its extensions, its frameworks): keep them all,
	// and the same file twice only once
	if h.DB.QueryRowContext(r.Context(), `SELECT id FROM mobile_symbols WHERE project_id = ? AND kind = 'dsym' AND sha256 = ?`, pid, sha).Scan(&sid) == nil {
		h.DB.ExecContext(r.Context(), `UPDATE mobile_symbols SET version = ?, build = ?, created_at = ? WHERE id = ?`, version, build, h.now().Format(time.RFC3339), sid)
	} else {
		sid = "sym_" + strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", "")[:20]
		h.DB.ExecContext(r.Context(), `INSERT INTO mobile_symbols (id, project_id, app_id, kind, version, build, sha256, size, created_at) VALUES (?, ?, ?, 'dsym', ?, ?, ?, ?, ?)`,
			sid, pid, appID, version, build, sha, len(body), h.now().Format(time.RFC3339))
	}
	h.prune(r.Context(), pid)
	images := []map[string]any{}
	funcs := 0
	for _, img := range t.Images {
		images = append(images, map[string]any{"uuid": img.UUID, "arch": img.Arch, "functions": len(img.Funcs)})
		funcs += len(img.Funcs)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]any{"id": sid, "images": images, "functions": funcs})
}

// Dsym symbolicates an iOS crash in place with the project's dSYMs; it returns what was missing.
// Frames of the app's own images that no dSYM covers are named ("dSYM for 1.2 (34), UUID ...");
// system frameworks are left as they are.
func (h *Handler) Dsym(ctx context.Context, pid int64, e *errtrack.Event) (missing []string) {
	need := map[string]bool{}
	for _, x := range e.Exceptions {
		for _, f := range x.Frames {
			if u, _, _, ok := parseAppleRef(f.Generated); ok {
				need[u] = need[u] || f.InApp
			}
		}
	}
	if len(need) == 0 {
		return nil
	}
	found := map[string]*DsymImage{}
	version, build := e.Tags["app_version"], e.Tags["app_build"]
	// the release's own dSYMs first, then the newest others (frameworks change less often)
	rows, err := h.DB.QueryContext(ctx, `SELECT sha256 FROM mobile_symbols WHERE project_id = ? AND kind = 'dsym'
		ORDER BY (version = ? AND build = ?) DESC, version = ? DESC, created_at DESC LIMIT 20`, pid, version, build, version)
	if err == nil {
		var shas []string
		for rows.Next() {
			var s string
			if rows.Scan(&s) == nil {
				shas = append(shas, s)
			}
		}
		rows.Close()
		for _, sha := range shas {
			if len(found) == len(need) {
				break
			}
			t := h.dsymTable(pid, sha)
			if t == nil {
				continue
			}
			used := false
			for u := range need {
				if found[u] == nil {
					if img := t.image(u); img != nil {
						found[u] = img
						used = true
					}
				}
			}
			if used {
				h.DB.ExecContext(ctx, `UPDATE mobile_symbols SET last_used_at = ? WHERE project_id = ? AND sha256 = ?`, h.now().Format(time.RFC3339), pid, sha)
			}
		}
	}
	for i := range e.Exceptions {
		in := e.Exceptions[i].Frames
		out := make([]errtrack.Frame, 0, len(in))
		for j, f := range in {
			u, load, addr, ok := parseAppleRef(f.Generated)
			if !ok {
				out = append(out, f)
				continue
			}
			img := found[u]
			if img == nil {
				out = append(out, f) // keeps its image, so a later pass can still symbolicate it
				continue
			}
			off := addr - load
			f.Generated = fmt.Sprintf("%s + 0x%x", f.Module, off)
			// return addresses point after the call; the innermost frame (last: outermost first) is the pc
			look := off
			if j != len(in)-1 && look > 0 {
				look--
			}
			syms := img.Lookup(img.TextAddr + look)
			if len(syms) == 0 {
				out = append(out, f)
				continue
			}
			// outermost first, like the rest of the trace: the function, then what was inlined into it
			for k := len(syms) - 1; k >= 0; k-- {
				x := f
				if syms[k].Function != "" {
					x.Function = syms[k].Function
				}
				if syms[k].File != "" {
					x.File, x.Line = syms[k].File, syms[k].Line
				}
				x.Mapped = true
				out = append(out, x)
			}
		}
		if len(out) > 250 {
			out = out[len(out)-250:]
		}
		e.Exceptions[i].Frames = out
	}
	for u, inApp := range need {
		if inApp && found[u] == nil {
			what := "dSYM"
			if e.Platform == "dart" {
				what = "Flutter symbols"
			}
			missing = append(missing, what+" for "+e.Release+" (build ID "+u+")")
		}
	}
	sort.Strings(missing)
	return missing
}
