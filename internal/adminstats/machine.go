package adminstats

import (
	"bufio"
	"os"
	"runtime/metrics"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Machine samples what the operating system says, for the minute table: memory available and swap
// in use (Linux's /proc/meminfo; absent elsewhere), and free disk on the data volume.
func Machine(dataDir string, queue func() int) func() map[string]float64 {
	return func() map[string]float64 {
		out := map[string]float64{}
		if f, err := os.Open("/proc/meminfo"); err == nil {
			kb := map[string]float64{}
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				k, v, ok := strings.Cut(sc.Text(), ":")
				if !ok {
					continue
				}
				n, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 64)
				kb[k] = n * 1024
			}
			f.Close()
			out["mem_available_bytes"] = kb["MemAvailable"]
			out["mem_total_bytes"] = kb["MemTotal"]
			out["swap_used_bytes"] = kb["SwapTotal"] - kb["SwapFree"]
		}
		var st syscall.Statfs_t
		if syscall.Statfs(dataDir, &st) == nil {
			free := float64(uint64(st.Bavail) * uint64(st.Bsize))
			total := float64(uint64(st.Blocks) * uint64(st.Bsize))
			out["disk_free_bytes"] = free
			if total > 0 {
				out["disk_free_pct"] = 100 * free / total
			}
		}
		if queue != nil {
			out["ingest_queue"] = float64(queue())
		}
		return out
	}
}

// Process samples the server process itself (admin spec AD-4): its whole memory as the system sees
// it (Go plus the event store), CPU against the machine (and steal, on a shared core), the share of
// CPU spent collecting garbage, and how long it has run (a drop means it restarted).
type Process struct {
	start                     time.Time
	cpuIdle, cpuAll, cpuSteal float64
	gcCPU, allCPU             float64
}

func NewProcess() *Process { return &Process{start: time.Now()} }

func (p *Process) Sample() map[string]float64 {
	out := map[string]float64{"uptime_seconds": time.Since(p.start).Seconds()}
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
				n, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 64)
				out["process_memory_bytes"] = n * 1024
			}
		}
	}
	// machine CPU from /proc/stat, as a share of the time since the last sample
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
		if len(f) > 8 && f[0] == "cpu" {
			var all float64
			v := make([]float64, len(f))
			for i := 1; i < len(f); i++ {
				v[i], _ = strconv.ParseFloat(f[i], 64)
				all += v[i]
			}
			idle, steal := v[4]+v[5], v[8]
			if p.cpuAll > 0 && all > p.cpuAll {
				d := all - p.cpuAll
				out["cpu_pct"] = 100 * (1 - (idle-p.cpuIdle)/d)
				out["cpu_steal_pct"] = 100 * (steal - p.cpuSteal) / d
			}
			p.cpuIdle, p.cpuAll, p.cpuSteal = idle, all, steal
		}
	}
	// garbage collection's share of the CPU Go used since the last sample
	ss := []metrics.Sample{{Name: "/cpu/classes/gc/total:cpu-seconds"}, {Name: "/cpu/classes/total:cpu-seconds"}}
	metrics.Read(ss)
	if ss[0].Value.Kind() == metrics.KindFloat64 && ss[1].Value.Kind() == metrics.KindFloat64 {
		gc, all := ss[0].Value.Float64(), ss[1].Value.Float64()
		if p.allCPU > 0 && all > p.allCPU {
			out["gc_cpu_pct"] = 100 * (gc - p.gcCPU) / (all - p.allCPU)
		}
		p.gcCPU, p.allCPU = gc, all
	}
	return out
}
