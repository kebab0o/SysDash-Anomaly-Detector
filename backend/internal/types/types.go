package types

import "time"

type CPUPoint struct {
	At time.Time `json:"t"`
	V  float64   `json:"v"`
}

type MemPoint struct {
	At time.Time `json:"t"`
	V  float64   `json:"v"`
}

type DiskPoint struct {
	At      time.Time `json:"t"`
	Mount   string    `json:"mount"`
	UsedPct float64   `json:"usedPct"`
	UsedGB  float64   `json:"usedGB"`
	TotalGB float64   `json:"totalGB"`
}

type DiskIOPoint struct {
	At       time.Time `json:"t"`
	ReadMBs  float64   `json:"readMBs"`
	WriteMBs float64   `json:"writeMBs"`
}

type NetPoint struct {
	At    time.Time `json:"t"`
	RxKBs float64   `json:"rxKBs"`
	TxKBs float64   `json:"txKBs"`
}

type Item struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ProcessInfo struct {
	PID    int32   `json:"pid"`
	Name   string  `json:"name"`
	CPUPct float64 `json:"cpuPct"`
	MemMB  float64 `json:"memMB"`
}

type SuggestedAction struct {
	Kind  string `json:"kind"`           // e.g. "task", "kill"
	Label string `json:"label"`          // UI friendly
	PID   int32  `json:"pid,omitempty"`  // for kill
	Hint  string `json:"hint,omitempty"` // e.g. "Clear Temp", "Flush DNS"
}

// AIVector is the 7D telemetry vector per collector tick.
type AIVector struct {
	CPU       float64 `json:"cpu"`
	Mem       float64 `json:"mem"`
	DiskUsed  float64 `json:"diskUsed"`
	DiskRead  float64 `json:"diskRead"`
	DiskWrite float64 `json:"diskWrite"`
	NetRx     float64 `json:"netRx"`
	NetTx     float64 `json:"netTx"`
}

type AIStatus struct {
	Model       string    `json:"model"`
	Window      int       `json:"window"`
	Samples     int       `json:"samples"`
	MinTrain    int       `json:"minTrain"`
	Trees       int       `json:"trees"`
	Warn        float64   `json:"warn"`
	Crit        float64   `json:"crit"`
	LastTrained time.Time `json:"lastTrained"`
	PersistPath string    `json:"persistPath"`
}

type AnomalyEvent struct {
	ID           string             `json:"id"`
	T            time.Time          `json:"t"`
	Metric       string             `json:"metric"`
	Value        float64            `json:"value"`
	Score        float64            `json:"score"`
	Severity     string             `json:"severity"`
	Reason       string             `json:"reason"`
	Acknowledged bool               `json:"acknowledged"`
	Model        string             `json:"model,omitempty"`
	Features     map[string]float64 `json:"features,omitempty"`
	Suspect      *ProcessInfo       `json:"suspect,omitempty"`
	Suggest      *SuggestedAction   `json:"suggest,omitempty"`
}
