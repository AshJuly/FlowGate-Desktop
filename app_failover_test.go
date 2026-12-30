package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
	"FlowGateDesktop/internal/router"
	"FlowGateDesktop/internal/sub"
	"FlowGateDesktop/internal/tray"
)

// TestLiveFailover_RealMihomo503ToHealthyNodeAndAppLog verifies Acceptance 3 & 4 end-to-end
// using the real embedded Mihomo v1.19.36 binary, a real 503 failing upstream proxy node,
// a real healthy upstream proxy node, real tray/health signal transitions, and flowgate.log auditing.
func TestLiveFailover_RealMihomo503ToHealthyNodeAndAppLog(t *testing.T) {
	// 1. Start mock upstream Node A on 127.0.0.2 (always returns HTTP 503 on CONNECT, matching real incident)
	badLn, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skipf("cannot bind 127.0.0.2 for live failover test: %v", err)
	}
	defer badLn.Close()
	badPort := badLn.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			c, err := badLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				_, _ = http.ReadRequest(br)
				_, _ = io.WriteString(conn, "HTTP/1.1 503 Service Unavailable\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			}(c)
		}
	}()

	// 2. Start mock upstream Node B on 127.0.0.2 (healthy HTTP CONNECT proxy forwarding to local HTTP/TLS target or direct)
	goodLn, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Fatal(err)
	}
	defer goodLn.Close()
	goodPort := goodLn.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			c, err := goodLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				if strings.EqualFold(req.Method, http.MethodConnect) {
					// In test environment, use local FlClash upstream if present (instant reachability to gstatic/google),
					// otherwise dial directly.
					if up, uerr := net.DialTimeout("tcp", "127.0.0.1:7890", 500*time.Millisecond); uerr == nil {
						_, _ = fmt.Fprintf(up, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", req.Host, req.Host)
						ubr := bufio.NewReader(up)
						if uresp, rerr := http.ReadResponse(ubr, nil); rerr == nil && uresp.StatusCode == 200 {
							_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
							done := make(chan struct{}, 2)
							go func() { _, _ = io.Copy(up, br); done <- struct{}{} }()
							go func() { _, _ = io.Copy(conn, ubr); done <- struct{}{} }()
							<-done
							_ = up.Close()
							return
						}
						_ = up.Close()
					}
					remote, derr := net.DialTimeout("tcp", req.Host, 2*time.Second)
					if derr != nil {
						_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
						return
					}
					defer remote.Close()
					_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
					done := make(chan struct{}, 2)
					go func() { _, _ = io.Copy(remote, br); done <- struct{}{} }()
					go func() { _, _ = io.Copy(conn, remote); done <- struct{}{} }()
					<-done
				}
			}(c)
		}
	}()

	// Pick free ports for FlowGate listener & Mihomo mixed port
	pickPort := func() int {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		p := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		return p
	}
	listenPort := pickPort()
	mixedPort := pickPort()
	ctrlPort := pickPort()

	sp := &fakeSysProxy{}
	app := newTestApp(t, sp)
	defer func() {
		app.proxySrv.Stop()
		app.coreMgr.Stop()
	}()

	// Register a fake secret & subscription URL to verify redaction in flowgate.log
	testSecret := "fg-live-test-secret-99887766"
	testSubURL := "https://secret-airport.example.test/api/v1/pq/00112233445566778899aabbccddeeff"

	subID := "sub-live-failover"
	proxies := []map[string]any{
		{
			"name":   "日本东京 01 | 故障测试",
			"type":   "http",
			"server": "127.0.0.2",
			"port":   badPort,
		},
		{
			"name":   "日本大阪 02 | 健康备选",
			"type":   "http",
			"server": "127.0.0.2",
			"port":   goodPort,
		},
	}
	if err := sub.SaveNormalizedProxies(app.store.SubFilePath(subID), proxies); err != nil {
		t.Fatal(err)
	}

	_, err = app.store.Update(func(c *config.Config) {
		c.Enabled = true
		c.ListenPort = listenPort
		c.UpstreamMode = config.UpstreamBuiltin
		c.BuiltinMixedPort = mixedPort
		c.ControllerPort = ctrlPort
		c.ControllerSecret = testSecret
		c.ActiveSubID = subID
		c.SelectedNode = "日本东京 01 | 故障测试"
		c.AutoSwitchOnFail = config.BoolPtr(true)
		c.Subs = []config.SubItem{
			{ID: subID, Name: "LiveFailoverSub", URL: testSubURL, NodeCount: 2},
		}
		// Match test process (or chrome.exe via DecisionLogger test)
	})
	if err != nil {
		t.Fatal(err)
	}
	app.refreshLogRedactions()

	// Wire decision logger & start Mihomo + local proxy server
	app.proxySrv.SetDecisionLogger(func(dec router.Decision, proto, targetHost, targetPort, actualAction string) {
		app.logger.LogDecision(dec.Process, dec.PID, proto, targetHost, targetPort, actualAction, dec.AppName, dec.Reason)
	})
	if err := app.applyInterception(app.store.Get()); err != nil {
		t.Fatalf("applyInterception failed: %v", err)
	}

	// Verify initial active node is the failing JP 01 node
	st0 := app.coreMgr.GetStateFresh()
	if !st0.Running || st0.ActiveNode != "日本东京 01 | 故障测试" {
		t.Fatalf("expected Mihomo running on failing node, got %+v", st0)
	}

	// Also verify Chrome/Gemini decision logging directly through router + applog
	chromeDec := router.Decide(app.store.Get(), proc.ProcessInfo{PID: 9999, Name: "chrome.exe"}, "gemini.google.com")
	if chromeDec.Action != config.ActionProxy || !strings.Contains(chromeDec.Reason, "Google") {
		t.Fatalf("expected Chrome gemini.google.com proxy with Google sub-rule reason, got %+v", chromeDec)
	}
	app.logger.LogDecision(chromeDec.Process, chromeDec.PID, "CONNECT", "gemini.google.com", "443", chromeDec.Action, chromeDec.AppName, chromeDec.Reason)
	// Also test secret redaction on a simulated error line
	app.logger.Warn("sub", "simulated error with %s and secret=%s", testSubURL, testSecret)

	// Verify initial tray state is healthy StatusOn
	if stTray, _, _, _, reason := app.computeTrayStatus(); stTray != tray.StatusOn {
		t.Fatalf("expected initial tray StatusOn, got %v (reason=%q)", stTray, reason)
	}

	// Verify unhealthy state (with AutoSwitch temporarily off) triggers tray StatusError BEFORE auto-switch
	_, _ = app.store.Update(func(c *config.Config) { c.AutoSwitchOnFail = config.BoolPtr(false) })

	// 3. Fire 6 CONNECT requests directly into Mihomo mixedPort so Mihomo logs 6 real 503 dial failures
	for i := 0; i < 6; i++ {
		c, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", mixedPort), 2*time.Second)
		if derr != nil {
			t.Fatalf("dial mihomo mixedPort failed: %v", derr)
		}
		_, _ = io.WriteString(c, "CONNECT gemini.google.com:443 HTTP/1.1\r\nHost: gemini.google.com:443\r\n\r\n")
		_ = c.SetReadDeadline(time.Now().Add(800 * time.Millisecond))
		buf := make([]byte, 512)
		_, _ = c.Read(buf)
		_ = c.Close()
	}

	// Poll once to ingest the 503 warnings while AutoSwitch is off -> tray MUST transition to StatusError!
	deadlineErr := time.Now().Add(4 * time.Second)
	sawTrayError := false
	for time.Now().Before(deadlineErr) {
		app.pollMihomoHealth()
		if stTray, _, _, _, reason := app.computeTrayStatus(); stTray == tray.StatusError && strings.Contains(reason, "日本东京 01") {
			sawTrayError = true
			t.Logf("Verified tray anomaly transition: StatusError (%s)", reason)
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !sawTrayError {
		t.Fatalf("expected tray to enter StatusError when node fails >=5 times")
	}

	// Re-enable AutoSwitchOnFail and send 1 more failing dial so auto-switch triggers to healthy node!
	_, _ = app.store.Update(func(c *config.Config) { c.AutoSwitchOnFail = config.BoolPtr(true) })
	if c, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", mixedPort), 2*time.Second); derr == nil {
		_, _ = io.WriteString(c, "CONNECT play.google.com:443 HTTP/1.1\r\nHost: play.google.com:443\r\n\r\n")
		_ = c.SetReadDeadline(time.Now().Add(600 * time.Millisecond))
		buf := make([]byte, 256)
		_, _ = c.Read(buf)
		_ = c.Close()
	}

	// 4. Poll Mihomo health until auto-switch completes and tray returns to StatusOn!
	deadline := time.Now().Add(10 * time.Second)
	sawSwitched := false
	for time.Now().Before(deadline) {
		app.pollMihomoHealth()
		tel := app.buildTelemetry(true)
		if tel.NodeHealth.Status == "switched" && tel.NodeHealth.SwitchedTo == "日本大阪 02 | 健康备选" {
			sawSwitched = true
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	if !sawSwitched {
		mihomoLog, _ := os.ReadFile(filepath.Join(app.store.RuntimeDir(), "mihomo.log"))
		tel := app.buildTelemetry(true)
		t.Fatalf("expected auto-switch to healthy node 日本大阪 02 | 健康备选, got health=%+v activeNode=%q\nmihomo.log:\n%s",
			tel.NodeHealth, tel.BuiltinCore.ActiveNode, string(mihomoLog))
	}

	// Verify tray immediately recovers to StatusOn (green dot, no false-positive yellow badge!)
	if stTray, _, _, nodeName, reason := app.computeTrayStatus(); stTray != tray.StatusOn || nodeName != "日本大阪 02 | 健康备选" {
		t.Fatalf("expected tray to recover to StatusOn on healthy node, got status=%v node=%q reason=%q", stTray, nodeName, reason)
	}

	// Verify user's persisted SelectedNode was NOT overwritten by auto-switch
	if gotSel := app.store.Get().SelectedNode; gotSel != "日本东京 01 | 故障测试" {
		t.Fatalf("auto-switch must NOT overwrite user's SelectedNode config; got %q", gotSel)
	}
	// Verify Mihomo runtime active node IS now the healthy node
	if cur := app.coreMgr.GetStateFresh().ActiveNode; cur != "日本大阪 02 | 健康备选" {
		t.Fatalf("expected Mihomo runtime active node to be 日本大阪 02 | 健康备选, got %q", cur)
	}

	// 5. Audit flowgate.log: complete decision reason + failover record + ZERO secrets/subURLs
	app.logger.FlushAggregated()
	logBytes, err := os.ReadFile(app.logger.FilePath())
	if err != nil {
		t.Fatalf("read flowgate.log failed: %v", err)
	}
	logText := string(logBytes)

	if strings.Contains(logText, testSecret) || strings.Contains(logText, "00112233445566778899aabbccddeeff") {
		t.Fatalf("SECURITY FAIL: secret or subscription URL leaked into flowgate.log:\n%s", logText)
	}
	for _, mustHave := range []string{
		"target=gemini.google.com:443 action=proxy",
		"节点故障自动切换完成",
		"日本东京 01 | 故障测试",
		"日本大阪 02 | 健康备选",
		"保留用户选点配置",
	} {
		if !strings.Contains(logText, mustHave) {
			t.Fatalf("expected flowgate.log to contain %q, got:\n%s", mustHave, logText)
		}
	}

	// Verify error aggregation prevented separate mihomo spam lines AND healthy node was NEVER blamed!
	mihomoLines := 0
	for _, ln := range strings.Split(logText, "\n") {
		if strings.Contains(ln, "[mihomo]") {
			mihomoLines++
			if strings.Contains(ln, "日本大阪 02 | 健康备选") {
				t.Fatalf("P1-1 regression: healthy new node was wrongly blamed in flowgate.log:\n%s", ln)
			}
		}
	}
	if mihomoLines > 3 {
		t.Fatalf("expected aggregated mihomo log lines <= 3 (got %d):\n%s", mihomoLines, logText)
	}
	t.Logf("Live failover E2E passed! ActiveNode=%s, mihomoLogLines=%d, flowgateLogSize=%d bytes",
		app.coreMgr.GetStateFresh().ActiveNode, mihomoLines, len(logBytes))
}

// TestLiveFailover_HealthyNodePassingProbeDoesNotSwitch verifies P1-2:
// when a node accumulates >=5 failed connections to unreachable target domains,
// triggerAutoSwitch actively probes fromNode via measureDelay first; if healthy, it logs and does NOT switch.
func TestLiveFailover_HealthyNodePassingProbeDoesNotSwitch(t *testing.T) {
	goodLn, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skipf("cannot bind 127.0.0.2: %v", err)
	}
	defer goodLn.Close()
	goodPort := goodLn.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			c, err := goodLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				if strings.EqualFold(req.Method, http.MethodConnect) {
					// Simulate unreachable dead target subresource while gstatic probe succeeds!
					if strings.Contains(req.Host, "dead-subresource.invalid") {
						_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
						return
					}
					if up, uerr := net.DialTimeout("tcp", "127.0.0.1:7890", 500*time.Millisecond); uerr == nil {
						_, _ = fmt.Fprintf(up, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", req.Host, req.Host)
						ubr := bufio.NewReader(up)
						if uresp, rerr := http.ReadResponse(ubr, nil); rerr == nil && uresp.StatusCode == 200 {
							_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
							done := make(chan struct{}, 2)
							go func() { _, _ = io.Copy(up, br); done <- struct{}{} }()
							go func() { _, _ = io.Copy(conn, ubr); done <- struct{}{} }()
							<-done
							_ = up.Close()
							return
						}
						_ = up.Close()
					}
					remote, derr := net.DialTimeout("tcp", req.Host, 2*time.Second)
					if derr != nil {
						_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
						return
					}
					defer remote.Close()
					_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
					done := make(chan struct{}, 2)
					go func() { _, _ = io.Copy(remote, br); done <- struct{}{} }()
					go func() { _, _ = io.Copy(conn, remote); done <- struct{}{} }()
					<-done
				}
			}(c)
		}
	}()

	pickPort := func() int {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		p := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		return p
	}

	sp := &fakeSysProxy{}
	app := newTestApp(t, sp)
	defer func() {
		app.proxySrv.Stop()
		app.coreMgr.Stop()
	}()

	subID := "sub-live-probe-ok"
	proxies := []map[string]any{
		{"name": "日本东京 01 | 健康主节点", "type": "http", "server": "127.0.0.2", "port": goodPort},
		{"name": "日本大阪 02 | 备选节点", "type": "http", "server": "127.0.0.2", "port": goodPort},
	}
	if err := sub.SaveNormalizedProxies(app.store.SubFilePath(subID), proxies); err != nil {
		t.Fatal(err)
	}

	mixedPort := pickPort()
	_, err = app.store.Update(func(c *config.Config) {
		c.Enabled = true
		c.ListenPort = pickPort()
		c.UpstreamMode = config.UpstreamBuiltin
		c.BuiltinMixedPort = mixedPort
		c.ControllerPort = pickPort()
		c.ActiveSubID = subID
		c.SelectedNode = "日本东京 01 | 健康主节点"
		c.AutoSwitchOnFail = config.BoolPtr(true)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.applyInterception(app.store.Get()); err != nil {
		t.Fatalf("applyInterception failed: %v", err)
	}

	// Send 6 distinct connections to an unreachable target domain while the proxy node itself is healthy
	for i := 0; i < 6; i++ {
		c, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", mixedPort), 2*time.Second)
		if derr != nil {
			t.Fatal(derr)
		}
		_, _ = io.WriteString(c, "CONNECT dead-subresource.invalid:443 HTTP/1.1\r\nHost: dead-subresource.invalid:443\r\n\r\n")
		_ = c.SetReadDeadline(time.Now().Add(600 * time.Millisecond))
		buf := make([]byte, 256)
		_, _ = c.Read(buf)
		_ = c.Close()
	}

	deadline := time.Now().Add(8 * time.Second)
	verifiedNoSwitch := false
	for time.Now().Before(deadline) {
		app.pollMihomoHealth()
		app.logger.FlushAggregated()
		raw, _ := os.ReadFile(app.logger.FilePath())
		if strings.Contains(string(raw), "主动连通性探活通过") {
			verifiedNoSwitch = true
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !verifiedNoSwitch {
		raw, _ := os.ReadFile(app.logger.FilePath())
		t.Fatalf("expected active probe to verify node healthy and cancel auto-switch; flowgate.log:\n%s", string(raw))
	}
	if cur := app.coreMgr.GetStateFresh().ActiveNode; cur != "日本东京 01 | 健康主节点" {
		t.Fatalf("expected node to remain 日本东京 01 | 健康主节点 when probe passed, got %q", cur)
	}
}
