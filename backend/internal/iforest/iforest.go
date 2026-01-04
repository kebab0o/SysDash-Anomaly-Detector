package iforest

import (
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/kebab0o/sysdash/backend/internal/types"
)

type Config struct {
	Trees        int
	Window       int
	MinTrain     int
	Warn         float64
	Crit         float64
	RetrainEvery time.Duration
	Seed         int64
	PersistPath  string
}

func LoadConfigFromEnv() Config {
	cfg := Config{
		Trees:        100,
		Window:       100,
		MinTrain:     30,
		Warn:         0.60,
		Crit:         0.75,
		RetrainEvery: 5 * time.Minute,
		Seed:         1,
		PersistPath:  strings.TrimSpace(os.Getenv("IF_PERSIST_PATH")),
	}
	if v := strings.TrimSpace(os.Getenv("IF_TREES")); v != "" {
		if i, err := strconv.Atoi(v); err == nil && i >= 10 && i <= 500 {
			cfg.Trees = i
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_SAMPLE_WINDOW")); v != "" {
		if i, err := strconv.Atoi(v); err == nil && i >= 50 && i <= 5000 {
			cfg.Window = i
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_MIN_TRAIN")); v != "" {
		if i, err := strconv.Atoi(v); err == nil && i >= 10 {
			cfg.MinTrain = i
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_THRESHOLD_WARN")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 1 {
			cfg.Warn = f
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_THRESHOLD_CRIT")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 1 {
			cfg.Crit = f
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_RETRAIN_EVERY")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 10*time.Second {
			cfg.RetrainEvery = d
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_SEED")); v != "" {
		if s, err := strconv.ParseInt(v, 10, 64); err == nil {
			cfg.Seed = s
		}
	}
	if cfg.PersistPath == "" {
		cfg.PersistPath = filepath.Join("data", "if_window.json")
	}
	if cfg.MinTrain > cfg.Window {
		cfg.MinTrain = cfg.Window
	}
	if cfg.Crit < cfg.Warn {
		cfg.Crit = cfg.Warn + 0.05
		if cfg.Crit > 0.95 {
			cfg.Crit = 0.95
		}
	}
	return cfg
}

type Engine struct {
	mu sync.Mutex

	cfg Config
	rng *rand.Rand

	window []types.AIVector

	forest      *Forest
	lastTrained time.Time
	lastPersist time.Time

	means [7]float64
	stds  [7]float64
}

func New(cfg Config) *Engine {
	if cfg.Window <= 0 {
		cfg.Window = 100
	}
	if cfg.MinTrain <= 0 {
		cfg.MinTrain = min(30, cfg.Window)
	}
	if cfg.Trees <= 0 {
		cfg.Trees = 100
	}
	if cfg.Warn <= 0 {
		cfg.Warn = 0.60
	}
	if cfg.Crit <= 0 {
		cfg.Crit = 0.75
	}
	if cfg.RetrainEvery <= 0 {
		cfg.RetrainEvery = 5 * time.Minute
	}
	if cfg.PersistPath == "" {
		cfg.PersistPath = filepath.Join("data", "if_window.json")
	}

	e := &Engine{
		cfg:    cfg,
		rng:    rand.New(rand.NewSource(cfg.Seed)),
		window: make([]types.AIVector, 0, cfg.Window),
	}
	_ = e.loadWindow()
	e.recomputeNorm()
	if len(e.window) >= e.cfg.MinTrain {
		e.train(time.Now().UTC())
	}
	return e
}

func (e *Engine) Status() types.AIStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return types.AIStatus{
		Model:       "IsolationForest",
		Window:      e.cfg.Window,
		Samples:     len(e.window),
		MinTrain:    e.cfg.MinTrain,
		Trees:       e.cfg.Trees,
		Warn:        e.cfg.Warn,
		Crit:        e.cfg.Crit,
		LastTrained: e.lastTrained,
		PersistPath: e.cfg.PersistPath,
	}
}

// Update ingests one tick of telemetry and returns an anomaly event (if any) plus updated status.
func (e *Engine) Update(at time.Time, v types.AIVector, suspect *types.ProcessInfo) (*types.AnomalyEvent, types.AIStatus) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.window = append(e.window, v)
	if len(e.window) > e.cfg.Window {
		e.window = e.window[len(e.window)-e.cfg.Window:]
	}

	e.recomputeNorm()

	// retrain periodically once we have enough samples
	if len(e.window) >= e.cfg.MinTrain {
		if e.forest == nil || e.lastTrained.IsZero() || at.Sub(e.lastTrained) >= e.cfg.RetrainEvery {
			e.train(at)
		}
	}

	// persist window occasionally (every 30s)
	if e.lastPersist.IsZero() || at.Sub(e.lastPersist) >= 30*time.Second {
		_ = e.saveWindow()
		e.lastPersist = at
	}

	st := types.AIStatus{
		Model:       "IsolationForest",
		Window:      e.cfg.Window,
		Samples:     len(e.window),
		MinTrain:    e.cfg.MinTrain,
		Trees:       e.cfg.Trees,
		Warn:        e.cfg.Warn,
		Crit:        e.cfg.Crit,
		LastTrained: e.lastTrained,
		PersistPath: e.cfg.PersistPath,
	}

	if e.forest == nil {
		return nil, st
	}

	x := e.normalize(v)
	score := e.forest.Score(x)
	severity := ""
	if score >= e.cfg.Crit {
		severity = "CRIT"
	} else if score >= e.cfg.Warn {
		severity = "WARN"
	}
	if severity == "" {
		return nil, st
	}

	reason, feats := e.explain(v)
	ev := &types.AnomalyEvent{
		ID:       uuid.NewString(),
		T:        at,
		Metric:   "ai",
		Value:    0,
		Score:    clamp(score, 0, 1),
		Severity: severity,
		Reason:   reason,
		Model:    "IsolationForest",
		Features: feats,
		Suspect:  suspect,
	}
	ev.Suggest = suggestAction(v, score, suspect)
	return ev, st
}

func suggestAction(v types.AIVector, score float64, suspect *types.ProcessInfo) *types.SuggestedAction {
	// purely suggest-only; execution is separate (manual kill button)
	// Keep this conservative: only suggest when signals are strong.
	if v.CPU > 90 && suspect != nil && suspect.PID > 0 {
		return &types.SuggestedAction{Kind: "kill", Label: "Suggested: Terminate top CPU process", PID: suspect.PID}
	}
	if v.Mem > 90 {
		return &types.SuggestedAction{Kind: "investigate", Label: "Suggested: Investigate memory-heavy apps"}
	}
	if (v.DiskRead + v.DiskWrite) > 200 {
		return &types.SuggestedAction{Kind: "investigate", Label: "Suggested: Investigate disk I/O spikes"}
	}
	if v.DiskUsed > 90 {
		return &types.SuggestedAction{Kind: "task", Label: "Suggested: Clear Temp (disk nearly full)", Hint: "Clear Temp"}
	}
	if (v.NetRx + v.NetTx) > 5000 {
		return &types.SuggestedAction{Kind: "task", Label: "Suggested: Flush DNS", Hint: "Flush DNS"}
	}
	if score >= 0.9 {
		return &types.SuggestedAction{Kind: "investigate", Label: "Suggested: Inspect recent changes (updates, downloads, background tasks)"}
	}
	return nil
}

func (e *Engine) explain(v types.AIVector) (string, map[string]float64) {
	z := e.zScores(v)
	pairs := []kv{
		{"cpu", z[0]},
		{"mem", z[1]},
		{"diskUsed", z[2]},
		{"diskRead", z[3]},
		{"diskWrite", z[4]},
		{"netRx", z[5]},
		{"netTx", z[6]},
	}
	sort.Slice(pairs, func(i, j int) bool { return math.Abs(pairs[i].v) > math.Abs(pairs[j].v) })
	// take top 2 contributors
	top := pairs
	if len(top) > 2 {
		top = top[:2]
	}
	parts := make([]string, 0, len(top))
	for _, p := range top {
		parts = append(parts, p.k+" "+fmtSigma(p.v))
	}
	feats := map[string]float64{
		"cpu":       v.CPU,
		"mem":       v.Mem,
		"diskUsed":  v.DiskUsed,
		"diskRead":  v.DiskRead,
		"diskWrite": v.DiskWrite,
		"netRx":     v.NetRx,
		"netTx":     v.NetTx,
	}
	return "Isolation Forest detected abnormal telemetry (" + strings.Join(parts, ", ") + ")", feats
}

type kv struct {
	k string
	v float64
}

func fmtSigma(z float64) string {
	if math.IsNaN(z) || math.IsInf(z, 0) {
		return "(n/a)"
	}
	if z >= 0 {
		return "+" + strconv.FormatFloat(z, 'f', 1, 64) + "σ"
	}
	return strconv.FormatFloat(z, 'f', 1, 64) + "σ"
}

func (e *Engine) zScores(v types.AIVector) [7]float64 {
	x := e.toArray(v)
	var out [7]float64
	for i := 0; i < 7; i++ {
		std := e.stds[i]
		if std <= 1e-9 {
			out[i] = 0
			continue
		}
		out[i] = (x[i] - e.means[i]) / std
	}
	return out
}

func (e *Engine) recomputeNorm() {
	// compute mean/std over current window
	n := len(e.window)
	if n == 0 {
		for i := 0; i < 7; i++ {
			e.means[i] = 0
			e.stds[i] = 1
		}
		return
	}
	var sum [7]float64
	for _, v := range e.window {
		a := e.toArray(v)
		for i := 0; i < 7; i++ {
			sum[i] += a[i]
		}
	}
	for i := 0; i < 7; i++ {
		e.means[i] = sum[i] / float64(n)
	}
	var ss [7]float64
	for _, v := range e.window {
		a := e.toArray(v)
		for i := 0; i < 7; i++ {
			d := a[i] - e.means[i]
			ss[i] += d * d
		}
	}
	for i := 0; i < 7; i++ {
		if n > 1 {
			e.stds[i] = math.Sqrt(ss[i] / float64(n-1))
		} else {
			e.stds[i] = 1
		}
		if e.stds[i] < 1e-6 {
			e.stds[i] = 1
		}
	}
}

func (e *Engine) normalize(v types.AIVector) [7]float64 {
	a := e.toArray(v)
	var out [7]float64
	for i := 0; i < 7; i++ {
		out[i] = (a[i] - e.means[i]) / e.stds[i]
	}
	return out
}

func (e *Engine) toArray(v types.AIVector) [7]float64 {
	return [7]float64{v.CPU, v.Mem, v.DiskUsed, v.DiskRead, v.DiskWrite, v.NetRx, v.NetTx}
}

func (e *Engine) train(at time.Time) {
	data := make([][7]float64, 0, len(e.window))
	for _, v := range e.window {
		data = append(data, e.normalize(v))
	}
	e.forest = NewForest(e.cfg.Trees, data, e.rng.Int63())
	e.lastTrained = at
}

func (e *Engine) loadWindow() error {
	b, err := os.ReadFile(e.cfg.PersistPath)
	if err != nil {
		return nil
	}
	var w []types.AIVector
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	if len(w) > e.cfg.Window {
		w = w[len(w)-e.cfg.Window:]
	}
	e.window = append(e.window[:0], w...)
	return nil
}

func (e *Engine) saveWindow() error {
	if e.cfg.PersistPath == "" {
		return errors.New("no persist path")
	}
	dir := filepath.Dir(e.cfg.PersistPath)
	if dir != "." && dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	b, err := json.Marshal(e.window)
	if err != nil {
		return err
	}
	return os.WriteFile(e.cfg.PersistPath, b, 0o644)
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
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
