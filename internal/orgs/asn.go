// Package orgs is the company view ("See who visits" phase 3): the name of the organisation that
// owns a visitor's network, looked up on arrival from a local copy of iptoasn.com's free IP-to-ASN
// file (public domain, refreshed weekly). Only the organisation's name is kept, on the event as
// $org; the IP is never stored. Home broadband, mobile carriers, cloud hosts, VPNs and relays are
// left out, so a name means a business, school or public body with its own network.
//
//	opt-in    per site, off by default; visitors in the EU, EEA, UK and Switzerland stay out unless
//	          the site also turns them on
//	file      downloaded only once a site has it on; GET once a week; a failed download keeps the copy
package orgs

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FileURL is iptoasn.com's combined IPv4 and IPv6 file: range start, range end, AS number,
// country, AS description, tab separated
var FileURL = "https://iptoasn.com/data/ip2asn-combined.tsv.gz"

// Credit names the file's source wherever names are shown (public domain; credit is a courtesy)
const Credit = "Network names from iptoasn.com"

// Table is a loaded file: sorted, non-overlapping ranges of the networks that may be named
type Table struct {
	v4lo, v4hi []uint32
	v4as       []uint32
	v6lo, v6hi [][2]uint64
	v6as       []uint32
	names      map[uint32]string
}

// Len is how many ranges were kept
func (t *Table) Len() int {
	if t == nil {
		return 0
	}
	return len(t.v4lo) + len(t.v6lo)
}

// Parse reads the TSV (uncompressed), keeping only ranges whose owner is an organisation
func Parse(r io.Reader) (*Table, error) {
	t := &Table{names: map[uint32]string{}}
	skip := map[uint32]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	type r6 struct {
		lo, hi [2]uint64
		as     uint32
	}
	var six []r6
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) < 5 {
			continue
		}
		n, err := strconv.ParseUint(f[2], 10, 32)
		if err != nil || n == 0 {
			continue // "Not routed"
		}
		as := uint32(n)
		if skip[as] {
			continue
		}
		if _, ok := t.names[as]; !ok {
			name := Clean(f[4])
			if name == "" || Excluded(f[4]) {
				skip[as] = true
				continue
			}
			t.names[as] = name
		}
		lo, e1 := netip.ParseAddr(f[0])
		hi, e2 := netip.ParseAddr(f[1])
		if e1 != nil || e2 != nil || lo.Is4() != hi.Is4() {
			continue
		}
		if lo.Is4() {
			a, b := lo.As4(), hi.As4()
			t.v4lo = append(t.v4lo, binary.BigEndian.Uint32(a[:]))
			t.v4hi = append(t.v4hi, binary.BigEndian.Uint32(b[:]))
			t.v4as = append(t.v4as, as)
		} else {
			six = append(six, r6{u128(lo), u128(hi), as})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	// the file is sorted already; sort anyway so a lookup can trust it
	idx := make([]int, len(t.v4lo))
	for i := range idx {
		idx[i] = i
	}
	if !sort.SliceIsSorted(idx, func(i, j int) bool { return t.v4lo[idx[i]] < t.v4lo[idx[j]] }) {
		sort.Slice(idx, func(i, j int) bool { return t.v4lo[idx[i]] < t.v4lo[idx[j]] })
		lo, hi, as := make([]uint32, len(idx)), make([]uint32, len(idx)), make([]uint32, len(idx))
		for k, i := range idx {
			lo[k], hi[k], as[k] = t.v4lo[i], t.v4hi[i], t.v4as[i]
		}
		t.v4lo, t.v4hi, t.v4as = lo, hi, as
	}
	sort.Slice(six, func(i, j int) bool { return less(six[i].lo, six[j].lo) })
	for _, x := range six {
		t.v6lo, t.v6hi, t.v6as = append(t.v6lo, x.lo), append(t.v6hi, x.hi), append(t.v6as, x.as)
	}
	// names for kept networks only
	used := map[uint32]bool{}
	for _, a := range t.v4as {
		used[a] = true
	}
	for _, a := range t.v6as {
		used[a] = true
	}
	for a := range t.names {
		if !used[a] {
			delete(t.names, a)
		}
	}
	return t, nil
}

func u128(a netip.Addr) [2]uint64 {
	b := a.As16()
	return [2]uint64{binary.BigEndian.Uint64(b[:8]), binary.BigEndian.Uint64(b[8:])}
}

func less(a, b [2]uint64) bool { return a[0] < b[0] || (a[0] == b[0] && a[1] < b[1]) }

// Name is the organisation that owns ip, or "" (a home or mobile network, a host, a private address, a miss)
func (t *Table) Name(ip string) string {
	if t == nil {
		return ""
	}
	a, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
		return ""
	}
	a = a.Unmap()
	if a.Is4() {
		b := a.As4()
		v := binary.BigEndian.Uint32(b[:])
		i := sort.Search(len(t.v4lo), func(i int) bool { return t.v4lo[i] > v }) - 1
		if i >= 0 && v <= t.v4hi[i] {
			return t.names[t.v4as[i]]
		}
		return ""
	}
	v := u128(a)
	i := sort.Search(len(t.v6lo), func(i int) bool { return less(v, t.v6lo[i]) }) - 1
	if i >= 0 && !less(t.v6hi[i], v) {
		return t.names[t.v6as[i]]
	}
	return ""
}

// File keeps the table in use and its copy on disk
type File struct {
	Dir    string
	Client *http.Client
	// Wanted says whether any site has the company view on; nothing is downloaded until one does
	Wanted func(ctx context.Context) bool

	mu       sync.RWMutex
	t        *Table
	kick     chan struct{}
	kickOnce sync.Once
}

func (f *File) kicks() chan struct{} {
	f.kickOnce.Do(func() { f.kick = make(chan struct{}, 1) })
	return f.kick
}

// Kick asks Run to check now (a site just turned the company view on)
func (f *File) Kick() {
	if f == nil {
		return
	}
	select {
	case f.kicks() <- struct{}{}:
	default:
	}
}

// Table is the loaded table, nil until one is
func (f *File) Table() *Table {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.t
}

// Set swaps the table in use (tests, or a fresh download)
func (f *File) Set(t *Table) {
	f.mu.Lock()
	f.t = t
	f.mu.Unlock()
}

const fileName = "ip2asn-combined.tsv.gz"

// Run loads the copy on disk, then checks hourly whether a site wants names and the copy is a week old
func (f *File) Run(ctx context.Context) {
	if f.Client == nil {
		f.Client = &http.Client{Timeout: 10 * time.Minute}
	}
	kick := f.kicks()
	for {
		if err := f.refresh(ctx, time.Now()); err != nil {
			slog.Warn("orgs: network names not refreshed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		case <-kick:
		}
	}
}

func (f *File) refresh(ctx context.Context, now time.Time) error {
	path := filepath.Join(f.Dir, fileName)
	st, statErr := os.Stat(path)
	if f.Wanted != nil && f.Wanted(ctx) && (statErr != nil || now.Sub(st.ModTime()) > 7*24*time.Hour) {
		if err := os.MkdirAll(f.Dir, 0o750); err != nil {
			return err
		}
		if err := f.download(ctx, path); err != nil {
			if statErr != nil {
				return err
			}
			slog.Warn("orgs: download failed; keeping last week's copy", "err", err)
		} else {
			f.Set(nil) // reload below
		}
	}
	if f.Table() != nil {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil // nobody wants it yet
	}
	t, err := load(path)
	if err != nil {
		return err
	}
	f.Set(t)
	slog.Info("orgs: network names loaded", "ranges", t.Len(), "organisations", len(t.names))
	return nil
}

func load(path string) (*Table, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	zr, err := gzip.NewReader(fh)
	if err != nil {
		return nil, err
	}
	return Parse(zr)
}

func (f *File) download(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", FileURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "clearlook")
	res, err := f.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("GET %s: %s", FileURL, res.Status)
	}
	tmp := path + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(res.Body, 200<<20)); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	// check it reads before it replaces the copy
	if t, err := load(tmp); err != nil || t.Len() < 1000 {
		os.Remove(tmp)
		if err == nil {
			err = fmt.Errorf("file too small")
		}
		return err
	}
	return os.Rename(tmp, path)
}
