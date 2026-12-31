package mobile

import (
	"debug/elf"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

/* Flutter release builds made with --split-debug-info (and --obfuscate) print Dart stacks as
 * offsets: "build_id: '6a82…'" and "#00 abs 0000007b2b6c8e9b virt 00000000002f3e9b ...". The
 * build's symbol files (app.android-arm64.symbols, app.ios-arm64.symbols) are ELF files with
 * DWARF. They are read into the same symbol table as dSYMs: the image is the build ID, addresses
 * are the virt offsets (TextAddr 0), so Dsym symbolicates Dart frames like iOS frames. */

// FlutterBuildID turns Dart's build ID (hex) into the image ID frames carry: its first 16 bytes as
// a UUID, the same on the phone (the Dart side does the same) and in the uploaded file.
func FlutterBuildID(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if len(h) < 32 {
		return ""
	}
	if _, err := hex.DecodeString(h[:32]); err != nil {
		return ""
	}
	return normUUID(h[:32])
}

func elfBuildID(f *elf.File) string {
	for _, s := range f.Sections {
		if s.Type != elf.SHT_NOTE {
			continue
		}
		d, err := s.Data()
		if err != nil {
			continue
		}
		for len(d) >= 12 {
			bo := f.ByteOrder
			namesz, descsz, typ := bo.Uint32(d[0:]), bo.Uint32(d[4:]), bo.Uint32(d[8:])
			off := 12 + int((namesz+3)&^3)
			end := off + int((descsz+3)&^3)
			if off+int(descsz) > len(d) {
				break
			}
			if typ == 3 && namesz >= 3 && string(d[12:15]) == "GNU" { // NT_GNU_BUILD_ID
				return hex.EncodeToString(d[off : off+int(descsz)])
			}
			if end > len(d) {
				break
			}
			d = d[end:]
		}
	}
	return ""
}

func (t *DsymTable) addELF(r io.ReaderAt) error {
	f, err := elf.NewFile(r)
	if err != nil {
		return fmt.Errorf("not an ELF file: %w", err)
	}
	defer f.Close()
	id := FlutterBuildID(elfBuildID(f))
	if id == "" {
		return errors.New("no build ID in the symbol file")
	}
	img := &DsymImage{UUID: id, Arch: strings.TrimPrefix(strings.ToLower(f.Machine.String()), "em_"), Name: "libapp.so"}
	names, files := map[string]int32{}, map[string]int32{}
	name := func(s string) int32 {
		if i, ok := names[s]; ok {
			return i
		}
		i := int32(len(img.Names))
		img.Names = append(img.Names, s)
		names[s] = i
		return i
	}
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
	if syms, err := f.Symbols(); err == nil {
		sort.Slice(syms, func(i, j int) bool { return syms[i].Value < syms[j].Value })
		for i, s := range syms {
			if s.Value == 0 || s.Name == "" || elf.ST_TYPE(s.Info) != elf.STT_FUNC && elf.ST_TYPE(s.Info) != elf.STT_OBJECT {
				continue
			}
			hi := s.Value + s.Size
			if s.Size == 0 {
				hi = s.Value + 4096
				if i+1 < len(syms) {
					hi = syms[i+1].Value
				}
			}
			img.Syms = append(img.Syms, dsymFunc{Lo: s.Value, Hi: hi, Name: name(s.Name)})
		}
	}
	sort.Slice(img.Funcs, func(i, j int) bool { return img.Funcs[i].Lo < img.Funcs[j].Lo })
	sort.SliceStable(img.Rows, func(i, j int) bool { return img.Rows[i].Addr < img.Rows[j].Addr })
	if len(img.Funcs) == 0 && len(img.Rows) == 0 && len(img.Syms) == 0 {
		return errors.New("no debug info in the symbol file")
	}
	t.Images = append(t.Images, img)
	return nil
}
