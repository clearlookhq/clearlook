package ingest

import (
	"hash/maphash"
	"math"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * DEDUP (PRD 6.3: the same event id twice in 24 h is stored once)
 *   this hour   exact 64-bit hashes of every id
 *   older       one Bloom filter per past hour (about 0.1% false
 *               positives), 23 of them, built when an hour closes
 *   a "maybe"   (a filter hit) is confirmed against the event store
 *               by the worker, so a false positive never drops an event
 * Memory: about 14 bits per id for the day plus the current hour's
 * map, instead of every id string (which grew past 800 MB a day at
 * 100 events/s).
 * ───────────────────────────────────────────────────────── */

type bloom struct {
	bits []uint64
	k    uint32
	hour int64
}

func newBloom(n int, hour int64) *bloom {
	if n < 64 {
		n = 64
	}
	m := uint64(math.Ceil(float64(n) * 14.4)) // 0.1% false positives at k = 10
	return &bloom{bits: make([]uint64, (m+63)/64), k: 10, hour: hour}
}

func (b *bloom) locs(h uint64, f func(i uint64) bool) bool {
	m := uint64(len(b.bits)) * 64
	h1, h2 := h, (h>>33)|(h<<31)|1
	for i := uint32(0); i < b.k; i++ {
		if !f((h1 + uint64(i)*h2) % m) {
			return false
		}
	}
	return true
}

func (b *bloom) add(h uint64) {
	b.locs(h, func(i uint64) bool { b.bits[i/64] |= 1 << (i % 64); return true })
}

func (b *bloom) has(h uint64) bool {
	return b.locs(h, func(i uint64) bool { return b.bits[i/64]&(1<<(i%64)) != 0 })
}

type dedup struct {
	mu    sync.Mutex
	seed  maphash.Seed
	hour  int64
	cur   map[uint64]struct{}
	older []*bloom
	clock func() time.Time
}

func newDedup() *dedup {
	return &dedup{seed: maphash.MakeSeed(), cur: map[uint64]struct{}{}, clock: time.Now}
}

func (d *dedup) hash(id string) uint64 { return maphash.String(d.seed, id) }

// roll closes the hour: its ids become a filter; filters older than 24 h go.
func (d *dedup) roll(now int64) {
	if d.hour == now {
		return
	}
	if len(d.cur) > 0 {
		b := newBloom(len(d.cur), d.hour)
		for h := range d.cur {
			b.add(h)
		}
		d.older = append(d.older, b)
	}
	keep := d.older[:0]
	for _, b := range d.older {
		if now-b.hour < 24 {
			keep = append(keep, b)
		}
	}
	d.older = keep
	d.cur = make(map[uint64]struct{}, len(d.cur)/2)
	d.hour = now
}

// check sorts ids into new (stored, and remembered now), dup (seen this hour) and maybe (a filter
// says seen before; the caller confirms). Ids repeated inside one call count once.
func (d *dedup) check(ids []string) (dup, maybe []bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.roll(d.clock().Unix() / 3600)
	dup, maybe = make([]bool, len(ids)), make([]bool, len(ids))
	for i, id := range ids {
		h := d.hash(id)
		if _, ok := d.cur[h]; ok {
			dup[i] = true
			continue
		}
		for _, b := range d.older {
			if b.has(h) {
				maybe[i] = true
				break
			}
		}
		d.cur[h] = struct{}{}
	}
	return
}

// warm loads ids stored before this process started (the last 24 h) as one filter, so a batch
// sent again after a restart is still recognised; the store confirms each filter hit.
func (d *dedup) warm(ids []string) {
	if len(ids) == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	b := newBloom(len(ids), d.clock().Unix()/3600)
	for _, id := range ids {
		b.add(d.hash(id))
	}
	d.older = append(d.older, b)
}

// forget removes ids remembered by a check whose batch then failed to store.
func (d *dedup) forget(ids []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, id := range ids {
		delete(d.cur, d.hash(id))
	}
}

// size: ids held exactly, and the filters' bytes (for the health page and tests).
func (d *dedup) size() (exact int, filterBytes int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, b := range d.older {
		filterBytes += len(b.bits) * 8
	}
	return len(d.cur), filterBytes
}
