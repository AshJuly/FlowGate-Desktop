package applog

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	DefaultMaxFileSize     = 5 * 1024 * 1024 // 5 MB per log file
	DefaultMaxFiles        = 3               // Keep active flowgate.log + up to 2 rotated backups (3 total)
	DefaultAggWindow       = 15 * time.Second
	DefaultAggMaxCount     = 50
	DefaultConnAggWindow   = 30 * time.Second
	DefaultConnAggMaxCount = 200
	defaultConnAggMaxKeys  = 512
	defaultInfoCap         = 512
	defaultWarnCap         = 256
)

var (
	reBearerSecret = regexp.MustCompile(`(?i)(Bearer\s+)[^\s"',;]+`)
	reSecretParam  = regexp.MustCompile(`(?i)((?:secret|token|password|key)=)[^\s&"',;]+`)
	reSubDeepLink  = regexp.MustCompile(`(?i)(?:clash|sub)://[^\s"',;]+`)
	reSubURLPath   = regexp.MustCompile(`(?i)https?://[^\s"',;]+(?:/api/v1/|/subscribe|/link/)[^\s"',;]*`)
)

// Option configures an applog Logger.
type Option func(*Logger)

// WithMaxFileSize sets the byte threshold that triggers log file rotation.
func WithMaxFileSize(bytes int64) Option {
	return func(l *Logger) {
		if bytes > 0 {
			l.maxBytes = bytes
		}
	}
}

// WithMaxFiles sets the maximum number of log files retained (including the active file).
func WithMaxFiles(n int) Option {
	return func(l *Logger) {
		if n > 0 {
			l.maxFiles = n
		}
	}
}

// WithAggWindow sets the aggregation flush interval for repeated errors.
func WithAggWindow(d time.Duration) Option {
	return func(l *Logger) {
		if d > 0 {
			l.aggWindow = d
		}
	}
}

// WithAggMaxCount sets the repeat threshold that forces an immediate aggregated flush.
func WithAggMaxCount(n int) Option {
	return func(l *Logger) {
		if n > 0 {
			l.aggMaxCount = n
		}
	}
}

// WithConnAggWindow sets the aggregation window for repeated connection decision logs.
func WithConnAggWindow(d time.Duration) Option {
	return func(l *Logger) {
		if d > 0 {
			l.connAggWindow = d
		}
	}
}

// WithConnAggMaxCount sets the repeat threshold for connection decision log aggregation.
func WithConnAggMaxCount(n int) Option {
	return func(l *Logger) {
		if n > 0 {
			l.connAggMaxCount = n
		}
	}
}

// WithInfoQueueCapacity sets the async INFO queue size (useful for testing drop-INFO backpressure).
func WithInfoQueueCapacity(n int) Option {
	return func(l *Logger) {
		if n > 0 {
			l.infoCap = n
		}
	}
}

// WithoutBackgroundFlush disables the periodic aggregation flush timer (useful in unit tests).
func WithoutBackgroundFlush() Option {
	return func(l *Logger) {
		l.disableBgFlush = true
	}
}

type aggEntry struct {
	level    string
	category string
	message  string
	count    int
	firstAt  time.Time
	lastAt   time.Time
}

type logRecord struct {
	ts        time.Time
	level     string
	category  string
	message   string
	noDrop    bool
	syncFlush bool
}

// Logger writes structured, secret-redacted, size-rotated application logs asynchronously.
// Under heavy load, INFO/connection records drop cleanly without blocking proxy traffic,
// while WARN/ERROR records are prioritized and never dropped.
type Logger struct {
	dir             string
	filePath        string
	maxBytes        int64
	maxFiles        int
	aggWindow       time.Duration
	aggMaxCount     int
	connAggWindow   time.Duration
	connAggMaxCount int
	infoCap         int
	disableBgFlush  bool
	nowFn           func() time.Time

	redMu      sync.RWMutex
	redactions []string

	aggMu   sync.Mutex
	agg     map[string]*aggEntry
	connAgg map[string]*aggEntry

	writeMu sync.Mutex
	file    *os.File
	bw      *bufio.Writer
	curSize int64

	infoCh      chan logRecord
	warnCh      chan logRecord
	flushCh     chan chan struct{}
	stopCh      chan struct{}
	doneCh      chan struct{}
	closed      atomic.Bool
	droppedInfo atomic.Int64
}

// New creates or appends to <dir>/flowgate.log with async buffered I/O, size rotation, and error aggregation.
func New(dir string, opts ...Option) (*Logger, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	l := &Logger{
		dir:             dir,
		filePath:        filepath.Join(dir, "flowgate.log"),
		maxBytes:        DefaultMaxFileSize,
		maxFiles:        DefaultMaxFiles,
		aggWindow:       DefaultAggWindow,
		aggMaxCount:     DefaultAggMaxCount,
		connAggWindow:   DefaultConnAggWindow,
		connAggMaxCount: DefaultConnAggMaxCount,
		infoCap:         defaultInfoCap,
		nowFn:           time.Now,
		agg:             make(map[string]*aggEntry, 32),
		connAgg:         make(map[string]*aggEntry, 64),
		flushCh:         make(chan chan struct{}, 8),
		stopCh:          make(chan struct{}),
		doneCh:          make(chan struct{}),
	}
	for _, opt := range opts {
		opt(l)
	}
	l.infoCh = make(chan logRecord, l.infoCap)
	l.warnCh = make(chan logRecord, defaultWarnCap)

	l.writeMu.Lock()
	err := l.openLocked()
	l.writeMu.Unlock()
	if err != nil {
		return nil, err
	}

	go l.writerLoop()
	return l, nil
}

// Dir returns the directory containing flowgate.log and rotated backups.
func (l *Logger) Dir() string {
	if l == nil {
		return ""
	}
	return l.dir
}

// FilePath returns the active flowgate.log path.
func (l *Logger) FilePath() string {
	if l == nil {
		return ""
	}
	return l.filePath
}

// DroppedInfoCount reports how many INFO/connection entries were dropped due to queue saturation.
func (l *Logger) DroppedInfoCount() int64 {
	if l == nil {
		return 0
	}
	return l.droppedInfo.Load()
}

// SetRedactions registers sensitive strings (subscription URLs, controller secrets) that must never appear in logs.
func (l *Logger) SetRedactions(secrets ...string) {
	if l == nil {
		return
	}
	seen := make(map[string]struct{}, len(secrets))
	cleaned := make([]string, 0, len(secrets))
	for _, s := range secrets {
		t := strings.TrimSpace(s)
		if len(t) < 6 {
			continue
		}
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			cleaned = append(cleaned, t)
		}
	}
	sort.Slice(cleaned, func(i, j int) bool {
		return len(cleaned[i]) > len(cleaned[j])
	})

	l.redMu.Lock()
	l.redactions = cleaned
	l.redMu.Unlock()
}

// Info queues an informational log entry asynchronously (drops rather than blocking if queue is full).
func (l *Logger) Info(category, format string, args ...any) {
	if l == nil || l.closed.Load() {
		return
	}
	l.enqueueInfo(logRecord{
		ts:       l.nowFn(),
		level:    "INFO",
		category: category,
		message:  fmt.Sprintf(format, args...),
	})
}

// Warn queues a high-priority warning log entry (never dropped).
func (l *Logger) Warn(category, format string, args ...any) {
	if l == nil || l.closed.Load() {
		return
	}
	l.enqueueUrgent(logRecord{
		ts:        l.nowFn(),
		level:     "WARN",
		category:  category,
		message:   fmt.Sprintf(format, args...),
		noDrop:    true,
		syncFlush: true,
	})
}

// Error queues a high-priority error log entry (never dropped).
func (l *Logger) Error(category, format string, args ...any) {
	if l == nil || l.closed.Load() {
		return
	}
	l.enqueueUrgent(logRecord{
		ts:        l.nowFn(),
		level:     "ERROR",
		category:  category,
		message:   fmt.Sprintf(format, args...),
		noDrop:    true,
		syncFlush: true,
	})
}

// LogDecision records a connection's routing outcome asynchronously off the proxy hot path,
// aggregating high-frequency repeats keyed by (process + target + action) so noisy telemetry domains
// cannot flood the 5MB rotation buffer.
func (l *Logger) LogDecision(process string, pid uint32, proto, targetHost, targetPort, action, appName, reason string) {
	if l == nil || l.closed.Load() {
		return
	}
	procVal := strings.TrimSpace(process)
	if procVal == "" {
		procVal = "unknown"
	}
	target := targetHost
	if targetPort != "" {
		target = targetHost + ":" + targetPort
	}
	msg := fmt.Sprintf("process=%s pid=%d proto=%s target=%s action=%s app=%q reason=%q",
		procVal, pid, proto, target, action, appName, reason)
	key := strings.ToLower(procVal) + "|" + strings.ToLower(target) + "|" + strings.ToLower(strings.TrimSpace(action))

	now := l.nowFn()
	var emits []logRecord

	l.aggMu.Lock()
	entry, exists := l.connAgg[key]
	if !exists {
		// Cap map cardinality under pathological domain bursts by flushing oldest idle/pending entry
		if len(l.connAgg) >= defaultConnAggMaxKeys {
			var oldestKey string
			var oldestTime time.Time
			for k, e := range l.connAgg {
				if oldestKey == "" || e.lastAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.lastAt
				}
			}
			if oldestKey != "" {
				old := l.connAgg[oldestKey]
				if old.count > 0 {
					emits = append(emits, l.buildAggFlushLocked(old, now))
				}
				delete(l.connAgg, oldestKey)
			}
		}
		emits = append(emits, logRecord{
			ts:       now,
			level:    "INFO",
			category: "conn",
			message:  msg,
		})
		l.connAgg[key] = &aggEntry{
			level:    "INFO",
			category: "conn",
			message:  msg,
			count:    0,
			firstAt:  now,
			lastAt:   now,
		}
	} else if entry.count == 0 && now.Sub(entry.lastAt) >= l.connAggWindow {
		// Sparse hit after an idle window: emit immediately as a fresh occurrence instead of delaying until next tick.
		entry.firstAt = now
		entry.lastAt = now
		entry.message = msg
		emits = append(emits, logRecord{
			ts:       now,
			level:    "INFO",
			category: "conn",
			message:  msg,
		})
	} else {
		entry.count++
		entry.lastAt = now
		entry.message = msg
		if entry.count == 1 {
			entry.firstAt = now
		}
		if entry.count >= l.connAggMaxCount || now.Sub(entry.firstAt) >= l.connAggWindow {
			emits = append(emits, l.buildAggFlushLocked(entry, now))
		}
	}
	l.aggMu.Unlock()

	for _, rec := range emits {
		if rec.noDrop {
			l.enqueueUrgent(rec)
		} else {
			l.enqueueInfo(rec)
		}
	}
}

// RecordAggregated logs the first occurrence immediately and aggregates identical subsequent repeats
// until either aggWindow elapses or aggMaxCount repeats accumulate.
func (l *Logger) RecordAggregated(level, category, key, message string) {
	if l == nil || l.closed.Load() {
		return
	}
	now := l.nowFn()
	aggKey := level + "|" + category + "|" + key

	var emit *logRecord
	l.aggMu.Lock()
	entry, exists := l.agg[aggKey]
	if !exists {
		isWarnOrErr := level != "INFO"
		emit = &logRecord{
			ts:        now,
			level:     level,
			category:  category,
			message:   message,
			noDrop:    isWarnOrErr,
			syncFlush: isWarnOrErr,
		}
		l.agg[aggKey] = &aggEntry{
			level:    level,
			category: category,
			message:  message,
			count:    0,
			firstAt:  now,
			lastAt:   now,
		}
	} else if entry.count == 0 && now.Sub(entry.lastAt) >= l.aggWindow {
		isWarnOrErr := level != "INFO"
		entry.firstAt = now
		entry.lastAt = now
		entry.message = message
		emit = &logRecord{
			ts:        now,
			level:     level,
			category:  category,
			message:   message,
			noDrop:    isWarnOrErr,
			syncFlush: isWarnOrErr,
		}
	} else {
		entry.count++
		entry.lastAt = now
		entry.message = message
		if entry.count == 1 {
			entry.firstAt = now
		}
		if entry.count >= l.aggMaxCount || now.Sub(entry.firstAt) >= l.aggWindow {
			rec := l.buildAggFlushLocked(entry, now)
			emit = &rec
		}
	}
	l.aggMu.Unlock()

	if emit != nil {
		if emit.noDrop {
			l.enqueueUrgent(*emit)
		} else {
			l.enqueueInfo(*emit)
		}
	}
}

// FlushAggregated emits all pending aggregated repeat counts and waits until all queued log records hit disk.
func (l *Logger) FlushAggregated() {
	if l == nil || l.closed.Load() {
		return
	}
	l.emitPendingAggregated(l.nowFn(), true)
	l.Flush()
}

// Flush waits for the async writer goroutine to drain queued entries and flush the file buffer.
func (l *Logger) Flush() {
	if l == nil || l.closed.Load() {
		return
	}
	ack := make(chan struct{})
	select {
	case l.flushCh <- ack:
		select {
		case <-ack:
		case <-l.doneCh:
		}
	case <-l.doneCh:
	}
}

// Close flushes pending aggregated errors, drains all queued entries, and closes the log file.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	if !l.closed.CompareAndSwap(false, true) {
		<-l.doneCh
		return nil
	}
	l.emitPendingAggregated(l.nowFn(), true)
	close(l.stopCh)
	<-l.doneCh

	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	if l.bw != nil {
		_ = l.bw.Flush()
		l.bw = nil
	}
	var err error
	if l.file != nil {
		err = l.file.Close()
		l.file = nil
	}
	return err
}

func (l *Logger) enqueueInfo(rec logRecord) {
	select {
	case l.infoCh <- rec:
	default:
		l.droppedInfo.Add(1)
	}
}

func (l *Logger) enqueueUrgent(rec logRecord) {
	select {
	case l.warnCh <- rec:
	default:
		// Never drop WARN/ERROR even if warnCh is transiently saturated: fall back to direct locked write.
		l.writeRecord(rec)
	}
}

func (l *Logger) emitPendingAggregated(now time.Time, force bool) {
	var records []logRecord
	l.aggMu.Lock()
	for k, entry := range l.agg {
		if entry.count > 0 && (force || now.Sub(entry.firstAt) >= l.aggWindow) {
			records = append(records, l.buildAggFlushLocked(entry, now))
		}
		if entry.count == 0 && (force || now.Sub(entry.lastAt) >= 2*l.aggWindow) {
			delete(l.agg, k)
		}
	}
	for k, entry := range l.connAgg {
		if entry.count > 0 && (force || now.Sub(entry.firstAt) >= l.connAggWindow) {
			records = append(records, l.buildAggFlushLocked(entry, now))
		}
		if entry.count == 0 && (force || now.Sub(entry.lastAt) >= 2*l.connAggWindow) {
			delete(l.connAgg, k)
		}
	}
	l.aggMu.Unlock()

	for _, rec := range records {
		if rec.noDrop {
			l.enqueueUrgent(rec)
		} else {
			l.enqueueInfo(rec)
		}
	}
}

func (l *Logger) buildAggFlushLocked(entry *aggEntry, now time.Time) logRecord {
	summary := fmt.Sprintf("[重复聚合 ×%d, 最近 %s] %s",
		entry.count, entry.lastAt.Format("15:04:05"), entry.message)
	rec := logRecord{
		ts:        now,
		level:     entry.level,
		category:  entry.category,
		message:   summary,
		noDrop:    true, // Never drop aggregated summary lines so repeat counts stay accurate under INFO bursts.
		syncFlush: entry.level != "INFO",
	}
	entry.count = 0
	entry.firstAt = now
	return rec
}

func (l *Logger) writerLoop() {
	defer close(l.doneCh)

	flushTicker := time.NewTicker(2 * time.Second)
	defer flushTicker.Stop()

	var aggTicker *time.Ticker
	var aggC <-chan time.Time
	if !l.disableBgFlush {
		aggTicker = time.NewTicker(l.aggWindow)
		aggC = aggTicker.C
		defer aggTicker.Stop()
	}

	drainAll := func() {
		for {
			select {
			case rec := <-l.warnCh:
				l.writeRecord(rec)
				continue
			default:
			}
			select {
			case rec := <-l.infoCh:
				l.writeRecord(rec)
				continue
			default:
			}
			break
		}
		l.flushBuffer()
	}

	for {
		// Prioritize WARN/ERROR over INFO whenever both are ready
		select {
		case rec := <-l.warnCh:
			l.writeRecord(rec)
			continue
		default:
		}

		select {
		case rec := <-l.warnCh:
			l.writeRecord(rec)
		case rec := <-l.infoCh:
			l.writeRecord(rec)
		case ack := <-l.flushCh:
			drainAll()
			close(ack)
		case <-flushTicker.C:
			l.flushBuffer()
		case <-aggC:
			l.emitPendingAggregated(l.nowFn(), false)
		case <-l.stopCh:
			drainAll()
			return
		}
	}
}

func (l *Logger) flushBuffer() {
	l.writeMu.Lock()
	if l.bw != nil {
		_ = l.bw.Flush()
	}
	l.writeMu.Unlock()
}

func (l *Logger) writeRecord(rec logRecord) {
	sanitized := l.sanitize(rec.message)
	sanitized = strings.ReplaceAll(sanitized, "\r", " ")
	sanitized = strings.ReplaceAll(sanitized, "\n", " ")
	line := fmt.Sprintf("%s [%s] [%s] %s\n", rec.ts.Format(time.RFC3339), rec.level, rec.category, sanitized)

	l.writeMu.Lock()
	defer l.writeMu.Unlock()

	if l.file == nil {
		if err := l.openLocked(); err != nil {
			return
		}
	}

	if l.curSize > 0 && l.curSize+int64(len(line)) > l.maxBytes {
		if err := l.rotateLocked(); err != nil {
			return
		}
	}

	n, err := l.bw.WriteString(line)
	if err == nil {
		l.curSize += int64(n)
		if rec.syncFlush {
			_ = l.bw.Flush()
		}
	}
}

func (l *Logger) sanitize(s string) string {
	l.redMu.RLock()
	redactions := l.redactions
	l.redMu.RUnlock()

	for _, secret := range redactions {
		if strings.Contains(s, secret) {
			s = strings.ReplaceAll(s, secret, "[REDACTED]")
		}
	}
	s = reBearerSecret.ReplaceAllString(s, "${1}[REDACTED]")
	s = reSecretParam.ReplaceAllString(s, "${1}[REDACTED]")
	s = reSubDeepLink.ReplaceAllString(s, "[REDACTED_SUB_URL]")
	s = reSubURLPath.ReplaceAllString(s, "[REDACTED_SUB_URL]")
	return s
}

func (l *Logger) openLocked() error {
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.filePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	l.file = f
	l.bw = bufio.NewWriterSize(f, 16*1024)
	l.curSize = st.Size()
	return nil
}

func (l *Logger) rotateLocked() error {
	if l.bw != nil {
		_ = l.bw.Flush()
		l.bw = nil
	}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	if l.maxFiles <= 1 {
		f, err := os.OpenFile(l.filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		l.file = f
		l.bw = bufio.NewWriterSize(f, 16*1024)
		l.curSize = 0
		return nil
	}

	maxBackupIdx := l.maxFiles - 1
	oldest := l.filePath + "." + strconv.Itoa(maxBackupIdx)
	_ = os.Remove(oldest)

	for i := maxBackupIdx - 1; i >= 1; i-- {
		src := l.filePath + "." + strconv.Itoa(i)
		dst := l.filePath + "." + strconv.Itoa(i+1)
		_ = os.Rename(src, dst)
	}
	_ = os.Rename(l.filePath, l.filePath+".1")

	f, err := os.OpenFile(l.filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	l.file = f
	l.bw = bufio.NewWriterSize(f, 16*1024)
	l.curSize = 0
	return nil
}
