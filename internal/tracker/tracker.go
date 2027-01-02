package tracker

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ConnRecord represents an active or recently closed routed connection.
type ConnRecord struct {
	ID         uint64 `json:"id"`
	AppID      string `json:"appId"`
	AppName    string `json:"appName"`
	RuleLabel  string `json:"ruleLabel"` // e.g., "Gemini 与 CloudCode 模型服务" or ""
	Process    string `json:"process"`
	PID        uint32 `json:"pid"`
	Protocol   string `json:"protocol"` // "CONNECT" | "HTTP" | "SOCKS5" | "DIVERT"
	TargetHost string `json:"targetHost"`
	TargetPort string `json:"targetPort"`
	Action     string `json:"action"` // "proxy" | "direct" | "block"
	BytesUp    int64  `json:"bytesUp"`
	BytesDown  int64  `json:"bytesDown"`
	StartedAt  int64  `json:"startedAt"`
	Active     bool   `json:"active"`
}

// GroupSummary aggregates connections by (AppName + RuleLabel + Action) for the live telemetry panel.
type GroupSummary struct {
	Key          string   `json:"key"`
	AppID        string   `json:"appId"`
	AppName      string   `json:"appName"`
	RuleLabel    string   `json:"ruleLabel"`
	DisplayTitle string   `json:"displayTitle"`
	Processes    []string `json:"processes"`
	Action       string   `json:"action"`
	ActiveCount  int      `json:"activeCount"`
	TotalCount   int      `json:"totalCount"`
	BytesUp      int64    `json:"bytesUp"`
	BytesDown    int64    `json:"bytesDown"`
	SampleHosts  []string `json:"sampleHosts"`
	LastSeenAt   int64    `json:"lastSeenAt"`
}

// RuleHitStats records cumulative connection hits in the current session for an AppRule or process.
type RuleHitStats struct {
	HitCount  int64 `json:"hitCount"`
	LastHitAt int64 `json:"lastHitAt"` // unix millis, 0 if never hit
}

// Snapshot represents a point-in-time view of live connections and traffic totals.
type Snapshot struct {
	ActiveTotal      int                     `json:"activeTotal"`
	ProxiedActive    int                     `json:"proxiedActive"`
	DirectActive     int                     `json:"directActive"`
	TotalUp          int64                   `json:"totalUp"`
	TotalDown        int64                   `json:"totalDown"`
	SpeedUp          int64                   `json:"speedUp"`
	SpeedDown        int64                   `json:"speedDown"`
	SessionStartedAt int64                   `json:"sessionStartedAt"`
	Groups           []GroupSummary          `json:"groups"`
	RecentConns      []ConnRecord            `json:"recentConns"`
	AppHits          map[string]RuleHitStats `json:"appHits,omitempty"`
	ProcHits         map[string]RuleHitStats `json:"procHits,omitempty"`
}

type liveEntry struct {
	rec       ConnRecord
	upBytes   atomic.Int64
	downBytes atomic.Int64
	closedAt  time.Time
	closeFn   func()
}

// Tracker maintains active connections, per-group aggregation, and live throughput metrics.
type Tracker struct {
	nextID           atomic.Uint64
	totalUp          atomic.Int64
	totalDown        atomic.Int64
	sessionStartedAt int64

	mu       sync.RWMutex
	active   map[uint64]*liveEntry
	recent   []*liveEntry // ring/capped list of recently closed connections for smooth UI display
	appHits  map[string]*RuleHitStats
	procHits map[string]*RuleHitStats
	lastTick time.Time
	prevUp   int64
	prevDown int64
	speedUp  int64
	speedDn  int64
}

// New creates a new connection tracker.
func New() *Tracker {
	now := time.Now()
	return &Tracker{
		sessionStartedAt: now.UnixMilli(),
		active:           make(map[uint64]*liveEntry, 128),
		recent:           make([]*liveEntry, 0, 160),
		appHits:          make(map[string]*RuleHitStats, 32),
		procHits:         make(map[string]*RuleHitStats, 64),
		lastTick:         now,
	}
}

// Handle allows callers to increment byte counters and mark closure for a single tracked connection.
type Handle struct {
	id    uint64
	entry *liveEntry
	tr    *Tracker
}

// AddUp records outbound bytes on this connection.
func (h *Handle) AddUp(n int64) {
	if h == nil || n <= 0 {
		return
	}
	h.entry.upBytes.Add(n)
	h.tr.totalUp.Add(n)
}

// AddDown records inbound bytes on this connection.
func (h *Handle) AddDown(n int64) {
	if h == nil || n <= 0 {
		return
	}
	h.entry.downBytes.Add(n)
	h.tr.totalDown.Add(n)
}

// Close transitions the connection from active to recent history.
func (h *Handle) Close() {
	if h == nil {
		return
	}
	h.tr.closeEntry(h.id)
}

// Track registers a newly opened connection.
func (t *Tracker) Track(rec ConnRecord, closeFn func()) *Handle {
	id := t.nextID.Add(1)
	rec.ID = id
	rec.StartedAt = time.Now().UnixMilli()
	rec.Active = true

	entry := &liveEntry{
		rec:     rec,
		closeFn: closeFn,
	}

	t.mu.Lock()
	t.active[id] = entry
	if rec.AppID != "" {
		st, ok := t.appHits[rec.AppID]
		if !ok {
			st = &RuleHitStats{}
			t.appHits[rec.AppID] = st
		}
		st.HitCount++
		st.LastHitAt = rec.StartedAt
	}
	if procBase := strings.ToLower(strings.TrimSpace(filepath.Base(rec.Process))); procBase != "" && procBase != "." {
		st, ok := t.procHits[procBase]
		if !ok {
			st = &RuleHitStats{}
			t.procHits[procBase] = st
		}
		st.HitCount++
		st.LastHitAt = rec.StartedAt
	}
	t.mu.Unlock()

	return &Handle{
		id:    id,
		entry: entry,
		tr:    t,
	}
}

func (t *Tracker) closeEntry(id uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	entry, ok := t.active[id]
	if !ok {
		return
	}
	delete(t.active, id)
	entry.rec.Active = false
	entry.closedAt = time.Now()
	t.recent = append(t.recent, entry)
	if len(t.recent) > 160 {
		t.recent = t.recent[len(t.recent)-120:]
	}
}

// CloseConnection forcefully closes a single active connection by its ID.
func (t *Tracker) CloseConnection(id uint64) bool {
	t.mu.RLock()
	entry, ok := t.active[id]
	var closeFn func()
	if ok && entry != nil {
		closeFn = entry.closeFn
	}
	t.mu.RUnlock()

	if closeFn != nil {
		closeFn()
		return true
	}
	return false
}

// CloseAllActive forcefully closes all currently open connections (e.g., when routing toggles).
func (t *Tracker) CloseAllActive() int {
	t.mu.RLock()
	closers := make([]func(), 0, len(t.active))
	for _, e := range t.active {
		if e.closeFn != nil {
			closers = append(closers, e.closeFn)
		}
	}
	t.mu.RUnlock()

	for _, fn := range closers {
		fn()
	}
	return len(closers)
}

// ClearRecent clears recent closed connection history.
func (t *Tracker) ClearRecent() {
	t.mu.Lock()
	t.recent = t.recent[:0]
	t.mu.Unlock()
}

// Snapshot computes a fresh live summary and throughput sample.
func (t *Tracker) Snapshot() Snapshot {
	now := time.Now()
	curUp := t.totalUp.Load()
	curDn := t.totalDown.Load()

	t.mu.Lock()
	elapsed := now.Sub(t.lastTick).Seconds()
	if elapsed >= 0.8 {
		t.speedUp = int64(float64(curUp-t.prevUp) / elapsed)
		t.speedDn = int64(float64(curDn-t.prevDown) / elapsed)
		if t.speedUp < 0 {
			t.speedUp = 0
		}
		if t.speedDn < 0 {
			t.speedDn = 0
		}
		t.prevUp = curUp
		t.prevDown = curDn
		t.lastTick = now
	}
	spUp := t.speedUp
	spDn := t.speedDn

	// Prune closed connections older than 45 seconds so the live panel stays crisp
	cutoff := now.Add(-45 * time.Second)
	kept := t.recent[:0]
	for _, e := range t.recent {
		if e.closedAt.After(cutoff) {
			kept = append(kept, e)
		}
	}
	t.recent = kept

	activeList := make([]ConnRecord, 0, len(t.active))
	for _, e := range t.active {
		r := e.rec
		r.BytesUp = e.upBytes.Load()
		r.BytesDown = e.downBytes.Load()
		r.Active = true
		activeList = append(activeList, r)
	}

	recentList := make([]ConnRecord, 0, len(t.recent))
	for i := len(t.recent) - 1; i >= 0; i-- {
		e := t.recent[i]
		r := e.rec
		r.BytesUp = e.upBytes.Load()
		r.BytesDown = e.downBytes.Load()
		r.Active = false
		recentList = append(recentList, r)
	}

	appHitsCopy := make(map[string]RuleHitStats, len(t.appHits))
	for k, v := range t.appHits {
		appHitsCopy[k] = *v
	}
	procHitsCopy := make(map[string]RuleHitStats, len(t.procHits))
	for k, v := range t.procHits {
		procHitsCopy[k] = *v
	}
	t.mu.Unlock()

	type groupAcc struct {
		sum     GroupSummary
		hostSet map[string]struct{}
		procSet map[string]struct{}
	}
	groupsMap := make(map[string]*groupAcc)

	ingest := func(r ConnRecord) {
		appName := r.AppName
		if appName == "" {
			if r.Process != "" {
				appName = r.Process
			} else {
				appName = "其他本地进程"
			}
		}
		title := appName
		if r.RuleLabel != "" {
			title = appName + " · " + r.RuleLabel
		}
		key := title + "|" + r.Action
		acc, exists := groupsMap[key]
		if !exists {
			acc = &groupAcc{
				sum: GroupSummary{
					Key:          key,
					AppID:        r.AppID,
					AppName:      appName,
					RuleLabel:    r.RuleLabel,
					DisplayTitle: title,
					Action:       r.Action,
				},
				hostSet: make(map[string]struct{}, 6),
				procSet: make(map[string]struct{}, 4),
			}
			groupsMap[key] = acc
		}
		acc.sum.TotalCount++
		if r.Active {
			acc.sum.ActiveCount++
		}
		acc.sum.BytesUp += r.BytesUp
		acc.sum.BytesDown += r.BytesDown
		if r.StartedAt > acc.sum.LastSeenAt {
			acc.sum.LastSeenAt = r.StartedAt
		}
		if r.Process != "" && len(acc.sum.Processes) < 4 {
			if _, seen := acc.procSet[r.Process]; !seen {
				acc.procSet[r.Process] = struct{}{}
				acc.sum.Processes = append(acc.sum.Processes, r.Process)
			}
		}
		if r.TargetHost != "" && len(acc.sum.SampleHosts) < 8 {
			if _, seen := acc.hostSet[r.TargetHost]; !seen {
				acc.hostSet[r.TargetHost] = struct{}{}
				acc.sum.SampleHosts = append(acc.sum.SampleHosts, r.TargetHost)
			}
		}
	}

	proxiedActive := 0
	directActive := 0
	for _, r := range activeList {
		if r.Action == "proxy" {
			proxiedActive++
		} else if r.Action == "direct" {
			directActive++
		}
		ingest(r)
	}
	for _, r := range recentList {
		ingest(r)
	}

	groups := make([]GroupSummary, 0, len(groupsMap))
	for _, acc := range groupsMap {
		groups = append(groups, acc.sum)
	}
	sort.Slice(groups, func(i, j int) bool {
		// Active proxied apps first, then active count, then last seen
		iProxy := groups[i].Action == "proxy" && groups[i].ActiveCount > 0
		jProxy := groups[j].Action == "proxy" && groups[j].ActiveCount > 0
		if iProxy != jProxy {
			return iProxy
		}
		if groups[i].ActiveCount != groups[j].ActiveCount {
			return groups[i].ActiveCount > groups[j].ActiveCount
		}
		if groups[i].TotalCount != groups[j].TotalCount {
			return groups[i].TotalCount > groups[j].TotalCount
		}
		return groups[i].LastSeenAt > groups[j].LastSeenAt
	})

	sort.Slice(activeList, func(i, j int) bool {
		return activeList[i].StartedAt > activeList[j].StartedAt
	})
	combined := make([]ConnRecord, 0, 60)
	combined = append(combined, activeList...)
	if len(combined) < 60 {
		need := 60 - len(combined)
		if need > len(recentList) {
			need = len(recentList)
		}
		combined = append(combined, recentList[:need]...)
	} else {
		combined = combined[:60]
	}

	return Snapshot{
		ActiveTotal:      len(activeList),
		ProxiedActive:    proxiedActive,
		DirectActive:     directActive,
		TotalUp:          curUp,
		TotalDown:        curDn,
		SpeedUp:          spUp,
		SpeedDown:        spDn,
		SessionStartedAt: t.sessionStartedAt,
		Groups:           groups,
		RecentConns:      combined,
		AppHits:          appHitsCopy,
		ProcHits:         procHitsCopy,
	}
}
