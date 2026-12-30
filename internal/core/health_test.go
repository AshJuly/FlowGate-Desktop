package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestParseMihomoLogLine_Real503WarningAndProbeFilter(t *testing.T) {
	line := `time="2026-12-30T11:58:01.831266400+08:00" level=warning msg="[TCP] dial 节点选择 (match Match/) 127.0.0.1:64823 --> play.google.com:443 error: unamecf.example.com:443 connect error: unexpected status: 503 Service Unavailable"`
	parsed, ok := ParseMihomoLogLine(line, time.Now())
	if !ok {
		t.Fatal("expected real Mihomo 503 warning line to parse as dial failure")
	}
	if parsed.SourceAddr != "127.0.0.1:64823" || parsed.Target != "play.google.com:443" || parsed.ConnKey != "127.0.0.1:64823->play.google.com:443" {
		t.Fatalf("unexpected parsed connection info: %+v", parsed)
	}
	if parsed.IsProbe {
		t.Fatal("client-socket dial must not be marked as probe")
	}

	// Internal probe without local client socket must be flagged as IsProbe
	probeLine := `time="2026-12-30T11:58:01Z" level=warning msg="[TCP] dial 日本 01 error: i/o timeout"`
	p2, ok := ParseMihomoLogLine(probeLine, time.Now())
	if !ok || !p2.IsProbe {
		t.Fatalf("expected internal probe dial warning to be flagged IsProbe=true, got ok=%v parsed=%+v", ok, p2)
	}

	// Rune-safe truncation on multibyte Chinese error text (P2-8)
	longCN := strings.Repeat("连接超时中文错误", 40)
	longLine := `time="2026-12-30T11:58:01Z" level=warning msg="[TCP] dial 节点选择 127.0.0.1:5000 --> example.com:443 error: ` + longCN + `"`
	p3, ok := ParseMihomoLogLine(longLine, time.Now())
	if !ok || !utf8.ValidString(p3.Summary) {
		t.Fatalf("expected valid UTF-8 after rune truncation, got ok=%v valid=%v summary=%q", ok, utf8.ValidString(p3.Summary), p3.Summary)
	}
	if len([]rune(p3.Summary)) > 183 {
		t.Fatalf("expected truncated rune length <= 183, got %d", len([]rune(p3.Summary)))
	}

	// Info lines and DIRECT dial errors must be ignored
	if _, ok := ParseMihomoLogLine(`time="2026-12-30T11:57:31Z" level=info msg="Initial configuration complete"`, time.Now()); ok {
		t.Fatal("info line should not be treated as dial failure")
	}
	if _, ok := ParseMihomoLogLine(`time="2026-12-30T11:58:01Z" level=warning msg="[TCP] dial DIRECT 127.0.0.1:1234 --> example.com:443 error: i/o timeout"`, time.Now()); ok {
		t.Fatal("dial DIRECT error should not blame proxy node")
	}
}

func TestNodeHealthTracker_ThresholdsConnDedupGapAndGrace(t *testing.T) {
	h := NewNodeHealthTrackerWithThresholds(60*time.Second, 10, 5, 5*time.Minute)
	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)

	// P2-6: 6 retries on the SAME TCP connection (same connKey) must count as only 1 failed connection!
	for i := 0; i < 6; i++ {
		u, snap := h.RecordConnectionFailure("日本 01", "127.0.0.1:50001->play.google.com:443", "play.google.com:443", "503 Service Unavailable", base.Add(time.Duration(i)*100*time.Millisecond), true)
		if u || snap.ConsecutiveFails != 1 || snap.WindowFailures != 1 {
			t.Fatalf("retries on same connKey must count as 1 connection, got u=%v consec=%d win=%d", u, snap.ConsecutiveFails, snap.WindowFailures)
		}
	}

	// P2-5: Failures spaced > HealthConsecutiveMaxGap (e.g. 1 hour apart) must NOT accumulate consecutiveFails!
	hGap := NewNodeHealthTrackerWithThresholds(60*time.Second, 10, 5, 5*time.Minute)
	for i := 0; i < 7; i++ {
		u, snap := hGap.RecordConnectionFailure("日本 01", "", "a.com:443", "timeout", base.Add(time.Duration(i)*time.Hour), true)
		if u || snap.ConsecutiveFails != 1 {
			t.Fatalf("failures spaced 1h apart must reset consecutiveFails to 1, got i=%d u=%v consec=%d", i, u, snap.ConsecutiveFails)
		}
	}

	// 4 more distinct connections within 10s -> reaches 5 consecutive failed connections -> unhealthy!
	for i := 2; i <= 4; i++ {
		ck := "127.0.0.1:5000" + string(rune('0'+i)) + "->play.google.com:443"
		u, _ := h.RecordConnectionFailure("日本 01", ck, "play.google.com:443", "503 Service Unavailable", base.Add(time.Duration(i)*time.Second), true)
		if u {
			t.Fatalf("should not be unhealthy at %d distinct connections", i)
		}
	}
	u, snap := h.RecordConnectionFailure("日本 01", "127.0.0.1:50005->gemini.google.com:443", "gemini.google.com:443", "503 Service Unavailable", base.Add(5*time.Second), true)
	if !u || snap.Status != "unhealthy" || snap.ConsecutiveFails != 5 {
		t.Fatalf("expected unhealthy at 5 distinct failed connections, got u=%v snap=%+v", u, snap)
	}

	// Switch to 日本 02: residual errors arriving within 10s grace window must NOT blame 日本 02!
	h.MarkAutoSwitched("日本 01", "日本 02", "连续 5 条连接失败", GroupAIAuto, base.Add(6*time.Second))
	for i := 0; i < 6; i++ {
		u2, s2 := h.RecordConnectionFailure("日本 02", "", "play.google.com:443", "503 Service Unavailable", base.Add(14*time.Second+time.Duration(i)*100*time.Millisecond), true)
		if u2 || s2.Status == "unhealthy" {
			t.Fatalf("residual error within 10s grace period must not blame newly switched node, got u=%v snap=%+v", u2, s2)
		}
	}

	// Cooldown / debounce: 5 minutes per node
	if h.CanAutoSwitch("日本 01", base.Add(2*time.Minute)) {
		t.Fatal("expected CanAutoSwitch=false within 5-minute cooldown")
	}
	if !h.CanAutoSwitch("日本 01", base.Add(5*time.Minute+7*time.Second)) {
		t.Fatal("expected CanAutoSwitch=true after 5-minute cooldown")
	}

	// MarkProbeVerifiedHealthy clears unhealthy state when measureDelay passes (P1-2)
	hProbe := NewNodeHealthTrackerWithThresholds(60*time.Second, 10, 5, 5*time.Minute)
	for i := 1; i <= 5; i++ {
		hProbe.RecordConnectionFailure("新加坡 01", "", "dead-site.test:443", "i/o timeout", base.Add(time.Duration(i)*time.Second), true)
	}
	hProbe.MarkProbeVerifiedHealthy("新加坡 01", base.Add(6*time.Second))
	if ps := hProbe.Snapshot("新加坡 01", base.Add(6*time.Second)); ps.Status != "healthy" || ps.ConsecutiveFails != 0 {
		t.Fatalf("expected MarkProbeVerifiedHealthy to clear unhealthy state, got %+v", ps)
	}
}

func TestResolveNodeFromError_ServerPortAttribution(t *testing.T) {
	m := &Manager{
		serverToNodes: map[string][]string{
			"127.0.0.2:15001": {"日本东京 01 | 故障测试"},
			"127.0.0.2:15002": {"日本大阪 02 | 健康备选"},
		},
	}
	node, exact := m.ResolveNodeFromError("127.0.0.2:15001 connect error: unexpected status: 503", "日本大阪 02 | 健康备选", "日本东京 01 | 故障测试")
	if !exact || node != "日本东京 01 | 故障测试" {
		t.Fatalf("expected exact reverse attribution to 日本东京 01 | 故障测试, got node=%q exact=%v", node, exact)
	}
	node2, exact2 := m.ResolveNodeFromError("503 Service Unavailable", "日本大阪 02 | 健康备选", "日本东京 01 | 故障测试")
	if exact2 || node2 != "日本大阪 02 | 健康备选" {
		t.Fatalf("expected fallback to active node when no server:port present, got node=%q exact=%v", node2, exact2)
	}
}

func TestPlanCandidateTiers_PrefersSameRegionAndAI(t *testing.T) {
	nodes := []NodeItem{
		{Name: "日本东京 01", AIRegionOK: true, Delay: 120},
		{Name: "日本大阪 02", AIRegionOK: true, Delay: 95},
		{Name: "新加坡 01", AIRegionOK: true, Delay: 80},
		{Name: "香港 01", AIRegionOK: false, Delay: 40},
		{Name: "剩余流量: 99GB", IsBanner: true},
	}

	tiers := PlanCandidateTiers(nodes, "日本东京 01", GroupAIAuto, nil)
	if len(tiers) != 3 {
		t.Fatalf("expected 3 tiers (same-region JP, other AI SG, non-AI HK), got %d: %+v", len(tiers), tiers)
	}
	if len(tiers[0]) != 1 || tiers[0][0].Name != "日本大阪 02" {
		t.Fatalf("expected Tier 1 to contain same-region 日本大阪 02, got %+v", tiers[0])
	}
	if len(tiers[1]) != 1 || tiers[1][0].Name != "新加坡 01" {
		t.Fatalf("expected Tier 2 to contain other AI node 新加坡 01, got %+v", tiers[1])
	}
	if len(tiers[2]) != 1 || tiers[2][0].Name != "香港 01" {
		t.Fatalf("expected Tier 3 fallback to contain 香港 01, got %+v", tiers[2])
	}
}

func TestMihomoLogTailer_IncrementalAndTruncation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mihomo.log")
	if err := os.WriteFile(p, []byte("line1\nline2"), 0o600); err != nil {
		t.Fatal(err)
	}
	tailer := NewMihomoLogTailer(p)
	got1 := tailer.ReadNewLines()
	if len(got1) != 1 || got1[0] != "line1" {
		t.Fatalf("expected only complete line1, got %v", got1)
	}

	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("-end\nline3\n")
	_ = f.Close()

	got2 := tailer.ReadNewLines()
	if len(got2) != 2 || got2[0] != "line2-end" || got2[1] != "line3" {
		t.Fatalf("expected [line2-end line3], got %v", got2)
	}

	if err := os.WriteFile(p, []byte("fresh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got3 := tailer.ReadNewLines()
	if len(got3) != 1 || got3[0] != "fresh" {
		t.Fatalf("expected [fresh] after truncation, got %v", got3)
	}
}
