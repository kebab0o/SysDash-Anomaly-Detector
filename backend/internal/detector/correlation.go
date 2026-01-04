package detector

import (
	"strings"
	"time"

	"github.com/kebab0o/sysdash/backend/internal/types"
)

// Correlate upgrades severity/reason if nearby anomalies align.
func Correlate(ev *types.AnomalyEvent, recent []types.AnomalyEvent) {
	window := ev.T.Add(-2 * time.Minute)
	cpuSpike := false
	diskIOSpike := false
	memRise := false

	for _, r := range recent {
		if r.T.Before(window) {
			continue
		}
		switch strings.ToLower(r.Metric) {
		case "cpu":
			cpuSpike = true
		case "diskio":
			diskIOSpike = true
		case "mem":
			memRise = true
		}
	}

	switch ev.Metric {
	case "cpu":
		if diskIOSpike {
			ev.Severity = bump(ev.Severity, "CRIT")
			ev.Reason += "; correlated with DiskIO spike"
		}
	case "diskio":
		if cpuSpike {
			ev.Severity = bump(ev.Severity, "CRIT")
			ev.Reason += "; CPU spike in same window"
		}
	case "net":
		if !cpuSpike && !diskIOSpike {
			ev.Severity = bump(ev.Severity, "WARN")
			ev.Reason += "; network burst without CPU/Disk pressure"
		}
	case "mem":
		if memRise && cpuSpike {
			ev.Severity = bump(ev.Severity, "CRIT")
			ev.Reason += "; rising memory with CPU load"
		}
	}
}
