package core

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Tunable thresholds for node health detection and auto-failover.
const (
	HealthWindowDuration         = 60 * time.Second
	HealthWindowFailureThreshold = 10
	HealthConsecutiveThreshold   = 5
	HealthConsecutiveMaxGap      = 2 * time.Minute
	HealthAutoSwitchCooldown     = 5 * time.Minute
	HealthSwitchGracePeriod      = 10 * time.Second
	HealthMaxProbesPerTier       = 16
	HealthMaxAggregatedErrors    = 8
)

// AggregatedCoreError summarizes repeated Mihomo dial warnings/errors for UI and log display.
type AggregatedCoreError struct {
	Node         string `json:"node"`
	Summary      string `json:"summary"`
	SampleTarget string `json:"sampleTarget"`
	Count        int    `json:"count"`
	FirstSeenAt  int64  `json:"firstSeenAt"`
	LastSeenAt   int64  `json:"lastSeenAt"`
}

// NodeHealthState represents the unified health signal shared by the Dashboard card and system tray icon.
type NodeHealthState struct {
	Status            string                `json:"status"` // "healthy" | "unhealthy" | "switched"
	NodeName          string                `json:"nodeName"`
	WindowFailures    int                   `json:"windowFailures"`
	ConsecutiveFails  int                   `json:"consecutiveFails"`
	LastErrorSummary  string                `json:"lastErrorSummary,omitempty"`
	LastErrorAt       int64                 `json:"lastErrorAt,omitempty"`
	Suggestion        string                `json:"suggestion,omitempty"`
	AllNodesUnhealthy bool                  `json:"allNodesUnhealthy,omitempty"`
	ProbedCandidates  int                   `json:"probedCandidates,omitempty"`
	TotalCandidates   int                   `json:"totalCandidates,omitempty"`
	AutoSwitched      bool                  `json:"autoSwitched,omitempty"`
	SwitchedFrom      string                `json:"switchedFrom,omitempty"`
	SwitchedTo        string                `json:"switchedTo,omitempty"`
	SwitchReason      string                `json:"switchReason,omitempty"`
	SwitchedAt        int64                 `json:"switchedAt,omitempty"`
	UserSelectedMode  string                `json:"userSelectedMode,omitempty"`
	AggregatedErrors  []AggregatedCoreError `json:"aggregatedErrors,omitempty"`
}

// ParsedMihomoError is a parsed dial failure extracted from mihomo.log.
type ParsedMihomoError struct {
	Timestamp  time.Time
	Level      string
	SourceAddr string // client local socket e.g. 127.0.0.1:64823 (empty for internal probes)
	Target     string
	ConnKey    string // unique connection key (SourceAddr + "->" + Target) for per-connection deduplication
	IsProbe    bool   // true when the line looks like Mihomo's internal delay probe rather than user traffic
	Summary    string
	RawMsg     string
}

var (
	reLogTime   = regexp.MustCompile(`time="([^"]+)"`)
	reLogLevel  = regexp.MustCompile(`level=([a-zA-Z]+)`)
	reLogMsg    = regexp.MustCompile(`msg="((?:[^"\\]|\\.)*)"`)
	reLoopPort  = regexp.MustCompile(`127\.0\.0\.1:\d+`)
	reSrcArrow  = regexp.MustCompile(`(127\.0\.0\.1:\d+|\[::1\]:\d+)\s+-->\s+`)
)

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

func proxyServerKey(p map[string]any) string {
	server, _ := p["server"].(string)
	server = strings.TrimSpace(strings.ToLower(server))
	if server == "" {
		return ""
	}
	port := 0
	switch v := p["port"].(type) {
	case int:
		port = v
	case float64:
		port = int(v)
	case string:
		port, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if port <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", server, port)
}

// ResolveNodeFromError attempts to identify which node produced errSummary using its server:port.
// Returns (nodeName, exactMatch). When exactMatch is false, fallbackActiveNode is returned.
func (m *Manager) ResolveNodeFromError(errSummary, fallbackActiveNode, prevSwitchedFrom string) (string, bool) {
	lower := strings.ToLower(errSummary)
	m.mu.Lock()
	srvMap := m.serverToNodes
	m.mu.Unlock()

	if len(srvMap) > 0 && lower != "" {
		for addr, names := range srvMap {
			if !strings.Contains(lower, addr) {
				continue
			}
			if len(names) == 1 {
				return names[0], true
			}
			// Shared transit server:port: if active node is among them, pick active; else if prevSwitchedFrom is among them, attribute to old node
			for _, n := range names {
				if n == fallbackActiveNode {
					return n, true
				}
			}
			if prevSwitchedFrom != "" {
				for _, n := range names {
					if n == prevSwitchedFrom {
						return n, true
					}
				}
			}
			return names[0], true
		}
	}
	return fallbackActiveNode, false
}

// ParseMihomoLogLine parses Mihomo warning/error lines and returns dial failures (ignoring DIRECT/startup/probe lines).
func ParseMihomoLogLine(line string, fallbackTime time.Time) (ParsedMihomoError, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return ParsedMihomoError{}, false
	}

	lvlMatch := reLogLevel.FindStringSubmatch(line)
	if len(lvlMatch) < 2 {
		return ParsedMihomoError{}, false
	}
	level := strings.ToLower(lvlMatch[1])
	if level != "warning" && level != "error" {
		return ParsedMihomoError{}, false
	}

	msgMatch := reLogMsg.FindStringSubmatch(line)
	if len(msgMatch) < 2 {
		return ParsedMihomoError{}, false
	}
	msg := strings.ReplaceAll(msgMatch[1], `\"`, `"`)

	// Ignore DIRECT dial failures — those are not proxy node failures
	if strings.Contains(msg, "dial DIRECT") {
		return ParsedMihomoError{}, false
	}

	// Detect Mihomo proxy dial errors:
	// e.g. [TCP] dial 节点选择 (match Match/) 127.0.0.1:64823 --> play.google.com:443 error: foo:443 connect error: unexpected status: 503 Service Unavailable
	errIdx := strings.Index(msg, " error: ")
	isDial := strings.Contains(msg, "dial ") && errIdx >= 0
	if !isDial {
		lower := strings.ToLower(msg)
		if !(strings.Contains(lower, "connect error") ||
			strings.Contains(lower, "unexpected status:") ||
			strings.Contains(lower, "i/o timeout") ||
			strings.Contains(lower, "connection refused") ||
			strings.Contains(lower, "handshake")) {
			return ParsedMihomoError{}, false
		}
	}

	ts := fallbackTime
	if tm := reLogTime.FindStringSubmatch(line); len(tm) >= 2 {
		if parsed, err := time.Parse(time.RFC3339Nano, tm[1]); err == nil {
			ts = parsed
		}
	}

	srcAddr := ""
	if sm := reSrcArrow.FindStringSubmatch(msg); len(sm) >= 2 {
		srcAddr = sm[1]
	}

	target := ""
	if arrowIdx := strings.Index(msg, "--> "); arrowIdx >= 0 {
		rest := msg[arrowIdx+4:]
		if end := strings.Index(rest, " error:"); end > 0 {
			target = strings.TrimSpace(rest[:end])
		} else if sp := strings.IndexByte(rest, ' '); sp > 0 {
			target = strings.TrimSpace(rest[:sp])
		} else {
			target = strings.TrimSpace(rest)
		}
	}

	// Internal url-test / delay probes do not come from a local client socket (srcAddr == "")
	// or explicitly target Mihomo's url-test probe path without client forwarding.
	isProbe := srcAddr == "" && strings.Contains(msg, "dial ")

	connKey := ""
	if srcAddr != "" && target != "" {
		connKey = srcAddr + "->" + target
	}

	summary := msg
	if errIdx >= 0 {
		summary = strings.TrimSpace(msg[errIdx+len(" error: "):])
	}
	summary = reLoopPort.ReplaceAllString(summary, "127.0.0.1:*")
	summary = truncateRunes(summary, 180)

	return ParsedMihomoError{
		Timestamp:  ts,
		Level:      level,
		SourceAddr: srcAddr,
		Target:     target,
		ConnKey:    connKey,
		IsProbe:    isProbe,
		Summary:    summary,
		RawMsg:     msg,
	}, true
}

// MihomoLogTailer incrementally reads newly appended lines from runtime/mihomo.log.
type MihomoLogTailer struct {
	mu      sync.Mutex
	path    string
	offset  int64
	partial string
}

// NewMihomoLogTailer creates an incremental log file tailer.
func NewMihomoLogTailer(path string) *MihomoLogTailer {
	return &MihomoLogTailer{path: path}
}

// Reset sets the read offset back to the beginning (e.g. after Mihomo truncates mihomo.log on restart).
func (t *MihomoLogTailer) Reset() {
	t.mu.Lock()
	t.offset = 0
	t.partial = ""
	t.mu.Unlock()
}

// ReadNewLines reads complete lines appended since the last call.
func (t *MihomoLogTailer) ReadNewLines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.path == "" {
		return nil
	}
	st, err := os.Stat(t.path)
	if err != nil {
		return nil
	}
	if st.Size() < t.offset {
		t.offset = 0
		t.partial = ""
	}
	if st.Size() == t.offset {
		return nil
	}

	f, err := os.Open(t.path)
	if err != nil {
		return nil
	}
	defer f.Close()

	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return nil
	}
	chunk, err := io.ReadAll(io.LimitReader(f, 256*1024))
	if err != nil || len(chunk) == 0 {
		return nil
	}
	t.offset += int64(len(chunk))

	text := t.partial + string(chunk)
	parts := strings.Split(text, "\n")
	if !strings.HasSuffix(text, "\n") {
		t.partial = parts[len(parts)-1]
		parts = parts[:len(parts)-1]
	} else {
		t.partial = ""
		if len(parts) > 0 && parts[len(parts)-1] == "" {
			parts = parts[:len(parts)-1]
		}
	}
	return parts
}

type nodeFailStats struct {
	windowTimes      []time.Time
	seenConns        map[string]time.Time
	consecutiveFails int
	lastErrorSummary string
	lastErrorAt      time.Time
	unhealthy        bool
}

// NodeHealthTracker tracks per-node dial failures (deduplicated per connection),
// aggregated Mihomo errors, and auto-switch cooldowns.
type NodeHealthTracker struct {
	mu                   sync.Mutex
	window               time.Duration
	windowThreshold      int
	consecutiveThreshold int
	consecutiveMaxGap    time.Duration
	switchCooldown       time.Duration
	switchGrace          time.Duration

	stats             map[string]*nodeFailStats
	lastSwitchAttempt map[string]time.Time
	aggErrors         map[string]*AggregatedCoreError

	status            string
	trackedNode       string
	allNodesUnhealthy bool
	probedCandidates  int
	totalCandidates   int
	autoSwitched      bool
	switchedFrom      string
	switchedTo        string
	switchReason      string
	switchedAt        time.Time
	userSelectedMode  string
}

// NewNodeHealthTracker creates a tracker with default thresholds.
func NewNodeHealthTracker() *NodeHealthTracker {
	return NewNodeHealthTrackerWithThresholds(
		HealthWindowDuration,
		HealthWindowFailureThreshold,
		HealthConsecutiveThreshold,
		HealthAutoSwitchCooldown,
	)
}

// NewNodeHealthTrackerWithThresholds creates a tracker with explicit thresholds (for tests or tuning).
func NewNodeHealthTrackerWithThresholds(window time.Duration, windowThreshold, consecutiveThreshold int, cooldown time.Duration) *NodeHealthTracker {
	if window <= 0 {
		window = HealthWindowDuration
	}
	if windowThreshold <= 0 {
		windowThreshold = HealthWindowFailureThreshold
	}
	if consecutiveThreshold <= 0 {
		consecutiveThreshold = HealthConsecutiveThreshold
	}
	if cooldown <= 0 {
		cooldown = HealthAutoSwitchCooldown
	}
	return &NodeHealthTracker{
		window:               window,
		windowThreshold:      windowThreshold,
		consecutiveThreshold: consecutiveThreshold,
		consecutiveMaxGap:    HealthConsecutiveMaxGap,
		switchCooldown:       cooldown,
		switchGrace:          HealthSwitchGracePeriod,
		stats:                make(map[string]*nodeFailStats, 16),
		lastSwitchAttempt:    make(map[string]time.Time, 16),
		aggErrors:            make(map[string]*AggregatedCoreError, 16),
		status:               "healthy",
	}
}

// LastSwitchContext returns (switchedFrom, switchedTo, switchedAt, active) for attribution and grace checks.
func (h *NodeHealthTracker) LastSwitchContext() (from, to string, at time.Time, active bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.switchedFrom, h.switchedTo, h.switchedAt, h.autoSwitched
}

// IsInSwitchGrace reports whether an unattributed error timestamp falls inside the post-switch grace period
// for the newly switched healthy node (preventing leftover old-node dial timeouts from blaming the new node).
func (h *NodeHealthTracker) IsInSwitchGrace(node string, at time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.autoSwitched || node == "" || node != h.switchedTo || h.switchedAt.IsZero() {
		return false
	}
	if at.IsZero() {
		at = time.Now()
	}
	return at.Before(h.switchedAt.Add(h.switchGrace))
}

// RecordDialFailure records a Mihomo dial failure for node.
// When connKey is non-empty, repeated retries for the same TCP connection within the sliding window
// are deduplicated so thresholds reflect failed connections rather than raw Mihomo log lines.
func (h *NodeHealthTracker) RecordDialFailure(node, target, errSummary string, at time.Time) (unhealthy bool, snap NodeHealthState) {
	return h.RecordConnectionFailure(node, "", target, errSummary, at, true)
}

// RecordConnectionFailure records a dial failure with optional per-connection deduplication and
// activeNode attribution control (affectActive=false when attributing an old-node residual error).
func (h *NodeHealthTracker) RecordConnectionFailure(node, connKey, target, errSummary string, at time.Time, affectActive bool) (unhealthy bool, snap NodeHealthState) {
	if node == "" {
		node = "当前节点"
	}
	if at.IsZero() {
		at = time.Now()
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	// Ignore unattributed residual failures arriving within the post-switch grace window of the newly switched node.
	if affectActive && h.autoSwitched && node == h.switchedTo && !h.switchedAt.IsZero() && at.Before(h.switchedAt.Add(h.switchGrace)) {
		return false, h.snapshotLocked(node, at)
	}

	if affectActive {
		h.trackedNode = node
	}
	st := h.getOrCreateLocked(node)

	// Always update aggregated error table keyed by (node, errSummary) for observability.
	aggKey := node + "|" + errSummary
	if existing, ok := h.aggErrors[aggKey]; ok {
		existing.Count++
		existing.LastSeenAt = at.UnixMilli()
		if target != "" {
			existing.SampleTarget = target
		}
	} else {
		h.aggErrors[aggKey] = &AggregatedCoreError{
			Node:         node,
			Summary:      errSummary,
			SampleTarget: target,
			Count:        1,
			FirstSeenAt:  at.UnixMilli(),
			LastSeenAt:   at.UnixMilli(),
		}
		h.trimAggLocked()
	}

	// Prune expired sliding window & seen connection keys
	cutoff := at.Add(-h.window)
	st.windowTimes = pruneTimes(st.windowTimes, cutoff)
	for ck, seenAt := range st.seenConns {
		if seenAt.Before(cutoff) {
			delete(st.seenConns, ck)
		}
	}

	// P2-6: Deduplicate multiple Mihomo retry log lines belonging to the same client connection
	alreadyCounted := false
	if connKey != "" {
		if _, exists := st.seenConns[connKey]; exists {
			alreadyCounted = true
		} else {
			st.seenConns[connKey] = at
		}
	}

	if !alreadyCounted {
		// P2-5: Reset consecutive counter if previous failure was long ago (> HealthConsecutiveMaxGap)
		if !st.lastErrorAt.IsZero() && at.Sub(st.lastErrorAt) > h.consecutiveMaxGap {
			st.consecutiveFails = 0
		}
		st.windowTimes = append(st.windowTimes, at)
		st.consecutiveFails++
	}
	st.lastErrorSummary = errSummary
	if at.After(st.lastErrorAt) {
		st.lastErrorAt = at
	}

	if !affectActive {
		return false, h.snapshotLocked(h.trackedNode, at)
	}

	if len(st.windowTimes) >= h.windowThreshold || st.consecutiveFails >= h.consecutiveThreshold {
		st.unhealthy = true
		h.status = "unhealthy"
		h.autoSwitched = false
		return true, h.snapshotLocked(node, at)
	}
	return false, h.snapshotLocked(node, at)
}

// RecordDialSuccess resets consecutive failures (and clears unhealthy if probe verified healthy)
// when real proxied payload flows through the node or active delay probe succeeds.
func (h *NodeHealthTracker) RecordDialSuccess(node string, at time.Time) {
	if node == "" {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	st, ok := h.stats[node]
	if !ok {
		return
	}
	st.consecutiveFails = 0
	st.windowTimes = pruneTimes(st.windowTimes, at.Add(-h.window))
	if st.unhealthy && len(st.windowTimes) < h.windowThreshold {
		st.unhealthy = false
		if h.trackedNode == node && h.status == "unhealthy" {
			h.status = "healthy"
			h.allNodesUnhealthy = false
		}
	}
}

// MarkProbeVerifiedHealthy clears unhealthy state for a node that just passed a live measureDelay check,
// proving failures were due to unreachable target subresources rather than a broken proxy node.
func (h *NodeHealthTracker) MarkProbeVerifiedHealthy(node string, now time.Time) {
	if node == "" {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if st, ok := h.stats[node]; ok {
		st.consecutiveFails = 0
		st.windowTimes = st.windowTimes[:0]
		st.seenConns = make(map[string]time.Time)
		st.unhealthy = false
	}
	h.lastSwitchAttempt[node] = now
	if h.trackedNode == node && h.status == "unhealthy" {
		h.status = "healthy"
		h.allNodesUnhealthy = false
	}
}

// CanAutoSwitch returns true if node is outside the per-node 5-minute auto-switch cooldown.
func (h *NodeHealthTracker) CanAutoSwitch(node string, now time.Time) bool {
	if node == "" {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	last, ok := h.lastSwitchAttempt[node]
	if !ok {
		return true
	}
	return now.Sub(last) >= h.switchCooldown
}

// MarkAutoSwitchAttempt records an auto-switch attempt timestamp to enforce debounce.
func (h *NodeHealthTracker) MarkAutoSwitchAttempt(fromNode string, now time.Time) {
	h.mu.Lock()
	h.lastSwitchAttempt[fromNode] = now
	h.mu.Unlock()
}

// MarkAutoSwitched transitions health state to "switched" (operational on new healthy node).
func (h *NodeHealthTracker) MarkAutoSwitched(fromNode, toNode, reason, userSelectedMode string, now time.Time) NodeHealthState {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.lastSwitchAttempt[fromNode] = now
	delete(h.stats, toNode)

	h.trackedNode = toNode
	h.status = "switched"
	h.allNodesUnhealthy = false
	h.probedCandidates = 0
	h.totalCandidates = 0
	h.autoSwitched = true
	h.switchedFrom = fromNode
	h.switchedTo = toNode
	h.switchReason = reason
	h.switchedAt = now
	h.userSelectedMode = userSelectedMode

	return h.snapshotLocked(toNode, now)
}

// MarkAllNodesUnhealthy records that no healthy replacement node was found among probed candidates.
func (h *NodeHealthTracker) MarkAllNodesUnhealthy(fromNode string, probed, total int, now time.Time) NodeHealthState {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.lastSwitchAttempt[fromNode] = now
	h.trackedNode = fromNode
	h.status = "unhealthy"
	h.allNodesUnhealthy = true
	h.probedCandidates = probed
	h.totalCandidates = total
	h.autoSwitched = false
	return h.snapshotLocked(fromNode, now)
}

// IsNodeRecentlyFailed returns true if a candidate node is currently unhealthy or failed within cooldown.
func (h *NodeHealthTracker) IsNodeRecentlyFailed(node string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if st, ok := h.stats[node]; ok && st.unhealthy {
		if now.Sub(st.lastErrorAt) < h.switchCooldown {
			return true
		}
	}
	if last, ok := h.lastSwitchAttempt[node]; ok && now.Sub(last) < h.switchCooldown {
		return true
	}
	return false
}

// ResetForManualSelection clears unhealthy and auto-switched notices when the user manually picks a node.
func (h *NodeHealthTracker) ResetForManualSelection(newNode string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.trackedNode = newNode
	h.status = "healthy"
	h.allNodesUnhealthy = false
	h.probedCandidates = 0
	h.totalCandidates = 0
	h.autoSwitched = false
	h.switchedFrom = ""
	h.switchedTo = ""
	h.switchReason = ""
	h.switchedAt = time.Time{}
	if newNode != "" {
		delete(h.stats, newNode)
	}
}

// ClearAutoSwitchBanner dismisses the informational auto-switched notice on the dashboard.
func (h *NodeHealthTracker) ClearAutoSwitchBanner() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.status == "switched" {
		h.status = "healthy"
	}
	h.autoSwitched = false
}

// Snapshot returns the current NodeHealthState for the given active leaf node.
func (h *NodeHealthTracker) Snapshot(activeNode string, now time.Time) NodeHealthState {
	if now.IsZero() {
		now = time.Now()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.snapshotLocked(activeNode, now)
}

func (h *NodeHealthTracker) snapshotLocked(activeNode string, now time.Time) NodeHealthState {
	node := activeNode
	if node == "" {
		node = h.trackedNode
	}

	out := NodeHealthState{
		Status:            "healthy",
		NodeName:          node,
		AllNodesUnhealthy: h.allNodesUnhealthy,
		ProbedCandidates:  h.probedCandidates,
		TotalCandidates:   h.totalCandidates,
		AutoSwitched:      h.autoSwitched,
		SwitchedFrom:      h.switchedFrom,
		SwitchedTo:        h.switchedTo,
		SwitchReason:      h.switchReason,
		UserSelectedMode:  h.userSelectedMode,
	}
	if !h.switchedAt.IsZero() {
		out.SwitchedAt = h.switchedAt.UnixMilli()
	}

	if st, ok := h.stats[node]; ok {
		st.windowTimes = pruneTimes(st.windowTimes, now.Add(-h.window))
		out.WindowFailures = len(st.windowTimes)
		out.ConsecutiveFails = st.consecutiveFails
		out.LastErrorSummary = st.lastErrorSummary
		if !st.lastErrorAt.IsZero() {
			out.LastErrorAt = st.lastErrorAt.UnixMilli()
		}
		if st.unhealthy {
			out.Status = "unhealthy"
			if h.allNodesUnhealthy {
				if h.probedCandidates > 0 && h.probedCandidates < h.totalCandidates {
					out.Suggestion = fmt.Sprintf("已探测 %d/%d 个候选节点（每层最多抽样 %d 个）均不可用，请检查本地网络或前往节点页手动切换",
						h.probedCandidates, h.totalCandidates, HealthMaxProbesPerTier)
				} else if h.probedCandidates > 0 {
					out.Suggestion = fmt.Sprintf("已探测全部 %d 个候选节点均不可用，请检查本地网络或前往节点页刷新订阅", h.probedCandidates)
				} else {
					out.Suggestion = "当前无可用健康备选节点，请检查本地网络或前往节点页刷新订阅"
				}
			} else {
				out.Suggestion = fmt.Sprintf("节点「%s」短时间内连接失败（60秒内 %d 条连接 / 连续 %d 条），建议切换其他节点",
					node, out.WindowFailures, out.ConsecutiveFails)
			}
		}
	}

	if out.Status == "healthy" && h.autoSwitched && h.switchedTo != "" && (node == "" || node == h.switchedTo) {
		out.Status = "switched"
		out.Suggestion = fmt.Sprintf("已从异常节点「%s」临时自动切换至「%s」（刷新订阅或重启内核后会恢复原选点配置「%s」）",
			h.switchedFrom, h.switchedTo, h.userSelectedMode)
	}

	if len(h.aggErrors) > 0 {
		list := make([]AggregatedCoreError, 0, len(h.aggErrors))
		for _, e := range h.aggErrors {
			list = append(list, *e)
		}
		sort.Slice(list, func(i, j int) bool {
			return list[i].LastSeenAt > list[j].LastSeenAt
		})
		if len(list) > HealthMaxAggregatedErrors {
			list = list[:HealthMaxAggregatedErrors]
		}
		out.AggregatedErrors = list
	}
	return out
}

func (h *NodeHealthTracker) getOrCreateLocked(node string) *nodeFailStats {
	st, ok := h.stats[node]
	if !ok {
		st = &nodeFailStats{
			seenConns: make(map[string]time.Time, 16),
		}
		h.stats[node] = st
	}
	return st
}

func (h *NodeHealthTracker) trimAggLocked() {
	if len(h.aggErrors) <= HealthMaxAggregatedErrors*2 {
		return
	}
	type kv struct {
		k string
		t int64
	}
	items := make([]kv, 0, len(h.aggErrors))
	for k, v := range h.aggErrors {
		items = append(items, kv{k: k, t: v.LastSeenAt})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].t > items[j].t })
	for i := HealthMaxAggregatedErrors; i < len(items); i++ {
		delete(h.aggErrors, items[i].k)
	}
}

func pruneTimes(times []time.Time, cutoff time.Time) []time.Time {
	idx := 0
	for idx < len(times) && times[idx].Before(cutoff) {
		idx++
	}
	if idx == 0 {
		return times
	}
	if idx >= len(times) {
		return times[:0]
	}
	return append(times[:0], times[idx:]...)
}

// ExtractRegionTag identifies a normalized region bucket from a node's display name for same-region failover.
func ExtractRegionTag(nodeName string) string {
	upper := strings.ToUpper(nodeName)
	type regionRule struct {
		tag    string
		tokens []string
		codes  []string
	}
	rules := []regionRule{
		{tag: "JP", tokens: []string{"日本", "东京", "大阪", "🇯🇵", "JAPAN", "TOKYO", "OSAKA"}, codes: []string{"JP"}},
		{tag: "SG", tokens: []string{"新加坡", "狮城", "🇸🇬", "SINGAPORE"}, codes: []string{"SG"}},
		{tag: "US", tokens: []string{"美国", "洛杉矶", "圣何塞", "硅谷", "西雅图", "纽约", "芝加哥", "🇺🇸", "UNITED STATES", "USA", "SAN JOSE", "LOS ANGELES"}, codes: []string{"US"}},
		{tag: "TW", tokens: []string{"台湾", "台北", "🇹🇼", "TAIWAN", "TAIPEI"}, codes: []string{"TW"}},
		{tag: "KR", tokens: []string{"韩国", "首尔", "🇰🇷", "KOREA", "SEOUL"}, codes: []string{"KR"}},
		{tag: "HK", tokens: []string{"香港", "🇭🇰", "HONG KONG", "HONGKONG"}, codes: []string{"HK"}},
		{tag: "UK", tokens: []string{"英国", "伦敦", "🇬🇧", "BRITAIN", "LONDON"}, codes: []string{"UK", "GB"}},
		{tag: "DE", tokens: []string{"德国", "法兰克福", "🇩🇪", "GERMANY", "FRANKFURT"}, codes: []string{"DE"}},
		{tag: "CA", tokens: []string{"加拿大", "温哥华", "多伦多", "🇨🇦", "CANADA"}, codes: []string{"CA"}},
		{tag: "AU", tokens: []string{"澳大利亚", "澳洲", "悉尼", "🇦🇺", "AUSTRALIA", "SYDNEY"}, codes: []string{"AU"}},
		{tag: "NL", tokens: []string{"荷兰", "阿姆斯特丹", "🇳🇱", "NETHERLANDS"}, codes: []string{"NL"}},
		{tag: "FR", tokens: []string{"法国", "巴黎", "🇫🇷", "FRANCE"}, codes: []string{"FR"}},
	}
	for _, r := range rules {
		for _, tok := range r.tokens {
			if strings.Contains(upper, tok) || strings.Contains(nodeName, tok) {
				return r.tag
			}
		}
		for _, code := range r.codes {
			if containsCodeToken(upper, code) {
				return r.tag
			}
		}
	}
	return ""
}

// PlanCandidateTiers orders replacement candidates by priority:
// Tier 1: same region in the active subscription (respecting AI region suitability when applicable)
// Tier 2: other healthy regions in the active subscription (respecting AI region suitability)
// Tier 3: remaining non-banner nodes in the active subscription as final fallback
func PlanCandidateTiers(nodes []NodeItem, failingNode, selectedMode string, skipFn func(name string) bool) [][]NodeItem {
	preferAI := selectedMode == GroupAIAuto || IsAIRegionSuitable(failingNode)
	failRegion := ExtractRegionTag(failingNode)

	var tier1, tier2, tier3 []NodeItem
	for _, n := range nodes {
		if n.IsBanner || n.Name == "" || n.Name == failingNode {
			continue
		}
		if skipFn != nil && skipFn(n.Name) {
			continue
		}
		if preferAI && !n.AIRegionOK {
			tier3 = append(tier3, n)
			continue
		}
		if failRegion != "" && ExtractRegionTag(n.Name) == failRegion {
			tier1 = append(tier1, n)
		} else {
			tier2 = append(tier2, n)
		}
	}

	var tiers [][]NodeItem
	if len(tier1) > 0 {
		tiers = append(tiers, tier1)
	}
	if len(tier2) > 0 {
		tiers = append(tiers, tier2)
	}
	if len(tier3) > 0 {
		tiers = append(tiers, tier3)
	}
	return tiers
}

// AutoSwitchNode switches Mihomo's runtime selector to nodeName WITHOUT modifying the user's persisted
// SelectedNode config or forcibly tearing down existing healthy connections.
func (m *Manager) AutoSwitchNode(nodeName string) error {
	m.mu.Lock()
	running := m.running
	port := m.ctrlPort
	secret := m.ctrlSecret
	m.mu.Unlock()

	if !running {
		return errors.New("内置内核尚未运行")
	}

	payload := []byte(fmt.Sprintf(`{"name":%q}`, nodeName))
	_, code, err := m.ctrlReq(port, secret, http.MethodPut, "/proxies/"+url.PathEscape(GroupSelect), payload, 3*time.Second)
	if err != nil {
		return err
	}
	if code >= 300 {
		return fmt.Errorf("自动切换节点失败 (HTTP %d)", code)
	}

	m.mu.Lock()
	m.lastFetch = time.Time{}
	m.mu.Unlock()
	return nil
}

// CandidateProbeSummary reports the result of FindBestHealthyCandidate including probe coverage.
type CandidateProbeSummary struct {
	BestNode        string
	BestDelay       int
	ProbedCount     int
	TotalCandidates int
}

// FindBestHealthyCandidate probes candidates tier-by-tier (same region first, then same subscription group)
// and returns the healthy node with the lowest live latency plus exact probed/total counts.
func (m *Manager) FindBestHealthyCandidate(failingNode, selectedMode string, skipFn func(name string) bool) (CandidateProbeSummary, error) {
	st := m.GetStateFresh()
	if !st.Running {
		return CandidateProbeSummary{}, errors.New("内置内核尚未运行")
	}

	m.mu.Lock()
	port := m.ctrlPort
	secret := m.ctrlSecret
	m.mu.Unlock()

	tiers := PlanCandidateTiers(st.Nodes, failingNode, selectedMode, skipFn)
	total := 0
	for _, tier := range tiers {
		total += len(tier)
	}
	if total == 0 {
		return CandidateProbeSummary{}, errors.New("没有可用的备选节点")
	}

	probedTotal := 0
	for _, tier := range tiers {
		bestName, bestDelay, probed := m.probeTierBest(port, secret, tier)
		probedTotal += probed
		if bestName != "" && bestDelay > 0 {
			return CandidateProbeSummary{
				BestNode:        bestName,
				BestDelay:       bestDelay,
				ProbedCount:     probedTotal,
				TotalCandidates: total,
			}, nil
		}
	}
	return CandidateProbeSummary{
		ProbedCount:     probedTotal,
		TotalCandidates: total,
	}, fmt.Errorf("已探测 %d/%d 个候选节点均超时或不可用", probedTotal, total)
}

func (m *Manager) probeTierBest(port int, secret string, candidates []NodeItem) (string, int, int) {
	type probeResult struct {
		name  string
		delay int
	}

	// Probe up to HealthMaxProbesPerTier (16) candidates per tier concurrently to keep failover snappy (<3s)
	if len(candidates) > HealthMaxProbesPerTier {
		sorted := append([]NodeItem(nil), candidates...)
		sort.Slice(sorted, func(i, j int) bool {
			di := sorted[i].Delay
			if di <= 0 {
				di = 999999
			}
			dj := sorted[j].Delay
			if dj <= 0 {
				dj = 999999
			}
			return di < dj
		})
		candidates = sorted[:HealthMaxProbesPerTier]
	}

	results := make([]probeResult, len(candidates))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for idx, c := range candidates {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			d, err := m.measureDelay(port, secret, name, 2500)
			if err == nil && d > 0 {
				results[i] = probeResult{name: name, delay: d}
				m.mu.Lock()
				m.delays[name] = d
				m.mu.Unlock()
			} else {
				m.mu.Lock()
				m.delays[name] = -1
				m.mu.Unlock()
			}
		}(idx, c.Name)
	}
	wg.Wait()

	bestName := ""
	bestDelay := 0
	for _, r := range results {
		if r.delay > 0 && (bestDelay == 0 || r.delay < bestDelay) {
			bestName = r.name
			bestDelay = r.delay
		}
	}
	return bestName, bestDelay, len(candidates)
}
