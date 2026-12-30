package applog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogger_RotationKeepsMaxFiles(t *testing.T) {
	dir := t.TempDir()
	logger, err := New(dir,
		WithMaxFileSize(260),
		WithMaxFiles(3),
		WithoutBackgroundFlush(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.Close()

	for i := 0; i < 30; i++ {
		logger.Info("conn", "iteration=%02d target=gemini.google.com:443 action=proxy reason=hit-google-rule", i)
	}
	_ = logger.Close()

	// Must have active + .1 + .2 (total 3 files), and NO .3 file
	for _, name := range []string{"flowgate.log", "flowgate.log.1", "flowgate.log.2"} {
		p := filepath.Join(dir, name)
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("expected rotated log file %s to exist: %v", name, err)
		}
		if st.Size() == 0 {
			t.Fatalf("expected rotated log file %s to be non-empty", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "flowgate.log.3")); !os.IsNotExist(err) {
		t.Fatalf("expected flowgate.log.3 to be pruned when maxFiles=3")
	}

	latest, err := os.ReadFile(filepath.Join(dir, "flowgate.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(latest), "iteration=29") {
		t.Fatalf("expected latest log entry in active flowgate.log, got:\n%s", string(latest))
	}
}

func TestLogger_ErrorAggregationPreventsSpam(t *testing.T) {
	dir := t.TempDir()
	logger, err := New(dir,
		WithAggWindow(15*time.Second),
		WithAggMaxCount(50),
		WithoutBackgroundFlush(),
	)
	if err != nil {
		t.Fatal(err)
	}

	baseTime := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)
	curTime := baseTime
	logger.nowFn = func() time.Time { return curTime }

	// Emit 25 identical errors over 5 seconds
	for i := 0; i < 25; i++ {
		curTime = baseTime.Add(time.Duration(i) * 200 * time.Millisecond)
		logger.RecordAggregated("WARN", "mihomo", "nodeA|503", "节点「日本01」拨号失败: 503 Service Unavailable")
	}
	logger.FlushAggregated()
	_ = logger.Close()

	raw, err := os.ReadFile(filepath.Join(dir, "flowgate.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	// 1st immediate line + 1 aggregated summary line (×24) = 2 lines total instead of 25!
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines (1 initial + 1 aggregated), got %d:\n%s", len(lines), string(raw))
	}
	if !strings.Contains(lines[1], "重复聚合 ×24") {
		t.Fatalf("expected aggregated count ×24 in second line, got: %s", lines[1])
	}
}

func TestLogger_RedactsSecretsAndSubURLs(t *testing.T) {
	dir := t.TempDir()
	logger, err := New(dir, WithoutBackgroundFlush())
	if err != nil {
		t.Fatal(err)
	}

	secret := "a1b2c3d4e5f67890abcdef"
	subURL := "https://example-airport.test/api/v1/pq/041cf9194891e3b82ed2628b97c83a34"
	logger.SetRedactions(secret, subURL)

	logger.Warn("sub", "refresh failed for %s with Authorization: Bearer %s and secret=%s", subURL, secret, secret)
	logger.Warn("sub", "unregistered deeplink clash://install-config?url=https://foo.bar/sub/xyz123")
	logger.LogDecision("chrome.exe", 1234, "CONNECT", "gemini.google.com", "443", "proxy", "Google Chrome", "命中子规则「Google 与 YouTube」(google.com)")
	_ = logger.Close()

	raw, err := os.ReadFile(filepath.Join(dir, "flowgate.log"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	for _, forbidden := range []string{secret, "041cf9194891e3b82ed2628b97c83a34", "example-airport.test", "clash://install-config"} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("sensitive token %q leaked into flowgate.log:\n%s", forbidden, content)
		}
	}
	if !strings.Contains(content, "target=gemini.google.com:443 action=proxy") ||
		!strings.Contains(content, `reason="命中子规则「Google 与 YouTube」(google.com)"`) {
		t.Fatalf("expected structured connection decision line in flowgate.log, got:\n%s", content)
	}
}

func TestLogger_AsyncDropsInfoNeverDropsWarnError(t *testing.T) {
	dir := t.TempDir()
	logger, err := New(dir, WithInfoQueueCapacity(4), WithoutBackgroundFlush())
	if err != nil {
		t.Fatal(err)
	}

	// Flood INFO channel while interleaving critical WARN/ERROR messages
	for i := 0; i < 400; i++ {
		logger.Info("conn", "burst-info-%03d target=example.com:443", i)
		if i%40 == 0 {
			logger.Warn("node", "critical-warn-%03d", i)
		}
		if i%80 == 0 {
			logger.Error("core", "critical-error-%03d", i)
		}
	}
	_ = logger.Close()

	raw, err := os.ReadFile(filepath.Join(dir, "flowgate.log"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	for i := 0; i < 400; i += 40 {
		if !strings.Contains(content, "critical-warn-"+pad3(i)) {
			t.Fatalf("expected WARN critical-warn-%03d to never be dropped", i)
		}
	}
	for i := 0; i < 400; i += 80 {
		if !strings.Contains(content, "critical-error-"+pad3(i)) {
			t.Fatalf("expected ERROR critical-error-%03d to never be dropped", i)
		}
	}
}

func pad3(n int) string {
	b := []byte{'0', '0', '0'}
	b[2] = byte('0' + n%10)
	b[1] = byte('0' + (n/10)%10)
	b[0] = byte('0' + (n/100)%10)
	return string(b)
}
