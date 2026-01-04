package procmon

import (
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v3/process"

	"github.com/kebab0o/sysdash/backend/internal/types"
)

type Sampler struct {
	mu        sync.Mutex
	prevTimes map[int32]float64
	prevAt    time.Time
}

func NewSampler() *Sampler {
	return &Sampler{prevTimes: make(map[int32]float64)}
}

// Top returns top N processes by estimated CPU% over elapsed time since last call.
// First call returns best-effort (often near zero) because there is no baseline.
func (s *Sampler) Top(limit int) []types.ProcessInfo {
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	procs, err := process.Processes()
	if err != nil {
		return nil
	}

	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()

	elapsed := now.Sub(s.prevAt).Seconds()
	if s.prevAt.IsZero() || elapsed <= 0 {
		elapsed = 1
	}
	cores := float64(runtime.NumCPU())
	if cores <= 0 {
		cores = 1
	}

	out := make([]types.ProcessInfo, 0, limit)
	current := make(map[int32]float64, len(procs))

	for _, p := range procs {
		pid := p.Pid
		name, _ := p.Name()
		tm, err := p.Times()
		if err != nil {
			continue
		}
		total := tm.User + tm.System
		current[pid] = total

		prev := s.prevTimes[pid]
		delta := total - prev
		// Convert CPU-time delta to percent of total system capacity.
		// Without dividing by cores, values can legitimately exceed 100% on multi-core CPUs.
		cpuPct := (delta / elapsed) * 100.0 / cores
		if cpuPct < 0 {
			cpuPct = 0
		}
		memMB := 0.0
		if mi, err := p.MemoryInfo(); err == nil && mi != nil {
			memMB = float64(mi.RSS) / 1024.0 / 1024.0
		}
		out = append(out, types.ProcessInfo{PID: pid, Name: name, CPUPct: cpuPct, MemMB: memMB})
	}

	// update baseline
	s.prevTimes = current
	s.prevAt = now

	sort.Slice(out, func(i, j int) bool { return out[i].CPUPct > out[j].CPUPct })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
