package capture

import (
	"sort"
	"sync"
)

/* What capture turned away, and why (admin spec AD-5): counts by reason since the last read, for the
 * admin pages' "rejected events" and abuse signals. Whole batches count by their error code (an
 * unknown key, a bad body, a full queue, a site over its cap); single events by theirs (a bad name,
 * an impossible time); plus events left out by a site's own shields and events marked as bots.
 * Addresses that keep sending unknown keys are kept in memory only (the 200 busiest), never stored. */

var rejections = struct {
	mu     sync.Mutex
	n      map[string]int64
	badKey map[string]int64
}{n: map[string]int64{}, badKey: map[string]int64{}}

func countRejected(reason string, n int) {
	if n <= 0 {
		return
	}
	rejections.mu.Lock()
	rejections.n[reason] += int64(n)
	rejections.mu.Unlock()
}

func noteBadKey(ip string) {
	if ip == "" {
		return
	}
	rejections.mu.Lock()
	if _, ok := rejections.badKey[ip]; ok || len(rejections.badKey) < 200 {
		rejections.badKey[ip]++
	}
	rejections.mu.Unlock()
}

// TakeRejections returns the counts since the last call, and starts again.
func TakeRejections() map[string]int64 {
	rejections.mu.Lock()
	out := rejections.n
	rejections.n = map[string]int64{}
	rejections.mu.Unlock()
	return out
}

// BadKeyAddresses: the addresses sending unknown or revoked keys most often since the server started.
func BadKeyAddresses(top int) [][2]any {
	rejections.mu.Lock()
	var out [][2]any
	for ip, n := range rejections.badKey {
		out = append(out, [2]any{ip, n})
	}
	rejections.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i][1].(int64) > out[j][1].(int64) })
	if len(out) > top {
		out = out[:top]
	}
	return out
}
