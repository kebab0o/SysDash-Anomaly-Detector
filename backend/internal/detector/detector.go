package detector

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/kebab0o/sysdash/backend/internal/types"
)

type Config struct {
	ZScore        float64
	WindowSamples int
	MinSamples    int
	MinSeverity   string
}

const (
	defaultZScore   = 3.0
	defaultWindow   = 300
	defaultMinSmp   = 10
	maxRecentStored = 64
)

func LoadConfigFromEnv() Config {
	cfg := Config{
		ZScore:        defaultZScore,
		WindowSamples: defaultWindow,
		MinSamples:    defaultMinSmp,
		MinSeverity:   strings.ToUpper(strings.TrimSpace(os.Getenv("ANOMALY_MIN_SEVERITY"))),
	}
	if v := strings.TrimSpace(os.Getenv("ANOMALY_ZSCORE")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			cfg.ZScore = f
		}
	}
	if v := strings.TrimSpace(os.Getenv("ANOMALY_WINDOW")); v != "" {
		if i, err := strconv.Atoi(v); err == nil && i > 10 {
			// treat big numbers as seconds; we don't know sample period, so divide by 30s
			if i > 600 {
				i = max(20, i/30)
			}
			cfg.WindowSamples = i
		}
	}
	if cfg.WindowSamples < 40 {
		cfg.WindowSamples = 40
	}
	if cfg.MinSeverity == "" {
		cfg.MinSeverity = "WARN"
	}
	return cfg
}

type Detector struct {
	mu        sync.Mutex
	cfg       Config
	baselines map[string]*baseline
	recent    []types.AnomalyEvent
}

type baseline struct {
	metric     string
	mean       float64
	m2         float64
	count      int
	values     []float64
	deltas     []float64
	window     int
	lastValue  float64
	lastSet    bool
	lastUpdate time.Time
}

func New(cfg Config) *Detector {
	if cfg.ZScore <= 0 {
		cfg.ZScore = defaultZScore
	}
	if cfg.WindowSamples <= 0 {
		cfg.WindowSamples = defaultWindow
	}
	if cfg.MinSamples <= 0 {
		cfg.MinSamples = defaultMinSmp
	}
	return &Detector{
		cfg:       cfg,
		baselines: make(map[string]*baseline),
		recent:    make([]types.AnomalyEvent, 0, maxRecentStored),
	}
}

func (d *Detector) Update(metric string, value float64, at time.Time) *types.AnomalyEvent {
	d.mu.Lock()
	defer d.mu.Unlock()

	b := d.get(metric)
	b.update(value, at)

	if b.count < d.cfg.MinSamples {
		return nil
	}

	std := b.std()
	p95 := b.percentile(0.95)
	deltaStd := b.deltaStd()
	delta := 0.0
	if b.lastSet {
		delta = value - b.lastValue
	}

	var reasons []string
	severity := ""
	score := 0.0

	// Z-score detection
	if std > 0 {
		z := (value - b.mean) / std
		if z > d.cfg.ZScore {
			severity = bump(severity, pickSeverity(z))
			reasons = append(reasons, fmt.Sprintf("z-score %.2f vs mean %.1f", z, b.mean))
			score = math.Max(score, math.Min(1, z/(d.cfg.ZScore+2)))
		}
	}

	// P95 threshold detection (more aggressive)
	if p95 > 0 && value > p95+1.0 {
		severity = bump(severity, "WARN")
		reasons = append(reasons, fmt.Sprintf("over p95 %.1f", p95))
		score = math.Max(score, 0.6)
	}

	// Rate-of-change detection
	if deltaStd > 0 && math.Abs(delta) > 3*deltaStd {
		severity = bump(severity, "WARN")
		reasons = append(reasons, fmt.Sprintf("rate change %.1f vs delta-std %.1f", delta, deltaStd))
		score = math.Max(score, math.Min(1, math.Abs(delta)/(deltaStd*4)))
	}

	// Special: if CPU/mem/disk > 90%, flag regardless
	if (metric == "cpu" || metric == "mem" || metric == "disk") && value > 90.0 && b.mean < 80.0 {
		severity = bump(severity, "WARN")
		reasons = append(reasons, fmt.Sprintf("spike to %.1f%% (baseline mean %.1f%%)", value, b.mean))
		score = math.Max(score, 0.7)
	}

	if severity == "" {
		return nil
	}

	ev := types.AnomalyEvent{
		ID:       uuid.NewString(),
		T:        at,
		Metric:   metric,
		Value:    value,
		Score:    clamp(score, 0, 1),
		Severity: severity,
		Reason:   strings.Join(reasons, "; "),
	}
	recent := d.recentWithin(at, 2*time.Minute)
	Correlate(&ev, recent)

	if rank(ev.Severity) < rank(d.cfg.MinSeverity) {
		return nil
	}

	d.recent = append(recent, ev)
	if len(d.recent) > maxRecentStored {
		d.recent = d.recent[len(d.recent)-maxRecentStored:]
	}
	return &ev
}

func (d *Detector) get(metric string) *baseline {
	if b, ok := d.baselines[metric]; ok {
		return b
	}
	b := &baseline{metric: metric, window: d.cfg.WindowSamples}
	d.baselines[metric] = b
	return b
}

func (b *baseline) update(v float64, at time.Time) {
	if b.lastSet {
		b.deltas = appendRing(b.deltas, v-b.lastValue, b.window)
	}
	b.values = appendRing(b.values, v, b.window)
	b.lastValue = v
	b.lastSet = true
	b.lastUpdate = at

	b.count++
	delta := v - b.mean
	b.mean += delta / float64(b.count)
	b.m2 += delta * (v - b.mean)
}

func (b *baseline) std() float64 {
	if b.count < 2 {
		return 0
	}
	return math.Sqrt(b.m2 / float64(b.count-1))
}
func (b *baseline) deltaStd() float64 {
	if len(b.deltas) < 2 {
		return 0
	}
	m := mean(b.deltas)
	var s float64
	for _, v := range b.deltas {
		d := v - m
		s += d * d
	}
	return math.Sqrt(s / float64(len(b.deltas)-1))
}
func (b *baseline) percentile(p float64) float64 {
	n := len(b.values)
	if n == 0 {
		return 0
	}
	cp := make([]float64, n)
	copy(cp, b.values)
	sort.Float64s(cp)
	idx := int(math.Round(p * float64(n-1)))
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return cp[idx]
}

func (d *Detector) recentWithin(now time.Time, window time.Duration) []types.AnomalyEvent {
	cut := now.Add(-window)
	out := d.recent[:0]
	for _, r := range d.recent {
		if r.T.After(cut) {
			out = append(out, r)
		}
	}
	return out
}

func appendRing(s []float64, v float64, cap int) []float64 {
	s = append(s, v)
	if len(s) > cap {
		return s[len(s)-cap:]
	}
	return s
}

func pickSeverity(z float64) string {
	switch {
	case z > 5:
		return "CRIT"
	case z > 4:
		return "WARN"
	default:
		return "WARN"
	}
}
func bump(cur, next string) string {
	if rank(next) > rank(cur) {
		return next
	}
	return cur
}
func rank(s string) int {
	switch strings.ToUpper(s) {
	case "CRIT":
		return 3
	case "WARN":
		return 2
	case "INFO":
		return 1
	default:
		return 0
	}
}
func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
