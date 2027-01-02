package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"FlowGateDesktop/internal/applog"
	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/core"
	"FlowGateDesktop/internal/divert"
	"FlowGateDesktop/internal/proc"
	"FlowGateDesktop/internal/proxy"
	"FlowGateDesktop/internal/tracker"
)

type fakeSysProxy struct {
	enableCalls       int
	lastEnablePort    int
	disableCalls      int
	shutdownCalls     int
	envEnableCalls    int
	envDisableCalls   int
	lastEnvPort       int
}

func (f *fakeSysProxy) RecoverOnStartup(cfgEnabled bool, ownListenPort int) string { return "" }
func (f *fakeSysProxy) Enable(listenPort int) error {
	f.enableCalls++
	f.lastEnablePort = listenPort
	return nil
}
func (f *fakeSysProxy) Disable() error {
	f.disableCalls++
	return nil
}
func (f *fakeSysProxy) RestoreForShutdown() error {
	f.shutdownCalls++
	return nil
}
func (f *fakeSysProxy) SetUserEnv(enabled bool, listenPort int) error {
	f.lastEnvPort = listenPort
	if enabled {
		f.envEnableCalls++
	} else {
		f.envDisableCalls++
	}
	return nil
}
func (f *fakeSysProxy) CheckExternalOverride(listenPort int) (bool, string) { return false, "" }

func newTestApp(t *testing.T, sp *fakeSysProxy) *App {
	t.Helper()
	cfgPath := filepath.Join(t.TempDir(), "desktop-config.json")
	store, err := config.LoadOrInit(cfgPath, "127.0.0.1:7890")
	if err != nil {
		t.Fatal(err)
	}
	appLogger, _ := applog.New(store.LogsDir(), applog.WithoutBackgroundFlush())
	t.Cleanup(func() { _ = appLogger.Close() })
	coreMgr := core.NewManager(store)
	nodeHealth := core.NewNodeHealthTracker()
	mihomoTailer := core.NewMihomoLogTailer(filepath.Join(store.RuntimeDir(), "mihomo.log"))
	resolver := proc.NewResolver(store.CacheDir())
	tr := tracker.New()
	srv := proxy.NewServer(store, resolver, tr)
	divEng := divert.NewEngine(store, resolver)
	return &App{
		store:           store,
		logger:          appLogger,
		coreMgr:         coreMgr,
		nodeHealth:      nodeHealth,
		mihomoTailer:    mihomoTailer,
		resolver:        resolver,
		tracker:         tr,
		proxySrv:        srv,
		sysProxy:        sp,
		divertEng:       divEng,
		subRetryAfter:   make(map[string]int64),
		subRetryBackoff: time.Hour,
	}
}

func TestApplyInterception_PortConflictRestoresSnapshot(t *testing.T) {
	// Occupy a local TCP port to simulate another process holding FlowGate's ListenPort
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	occupiedPort := ln.Addr().(*net.TCPAddr).Port

	sp := &fakeSysProxy{}
	app := newTestApp(t, sp)
	defer app.proxySrv.Stop()

	cfg, err := app.store.Update(func(c *config.Config) {
		c.Enabled = true
		c.UpstreamMode = config.UpstreamExternal
		c.ListenPort = occupiedPort
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := app.applyInterception(cfg); err == nil {
		t.Fatal("expected applyInterception to fail when ListenPort is occupied")
	}
	if sp.disableCalls != 1 {
		t.Fatalf("expected sysProxy.Disable() to restore snapshot once, got %d", sp.disableCalls)
	}
	if sp.envDisableCalls != 1 {
		t.Fatalf("expected sysProxy.SetUserEnv(false) to restore env once, got %d", sp.envDisableCalls)
	}
	if sp.enableCalls != 0 {
		t.Fatalf("expected sysProxy.Enable not called when listener failed, got %d", sp.enableCalls)
	}

	app.mu.Lock()
	pc := app.portConflict
	app.mu.Unlock()
	if pc == nil || pc.Role != "listen" || pc.ConflictPort != occupiedPort || pc.SuggestedPort == occupiedPort {
		t.Fatalf("expected populated PortConflictInfo with free suggested port, got %+v", pc)
	}
	if !strings.Contains(pc.Message, "已按快照恢复原系统代理") {
		t.Fatalf("expected conflict message to mention snapshot restore, got %q", pc.Message)
	}

	// One-click switch via ApplySuggestedPort must recover cleanly
	st, err := app.ApplySuggestedPort("listen", pc.SuggestedPort)
	if err != nil {
		t.Fatalf("ApplySuggestedPort failed: %v", err)
	}
	if st.PortConflict != nil || !app.proxySrv.IsRunning() || sp.enableCalls != 1 || sp.lastEnablePort != pc.SuggestedPort {
		t.Fatalf("expected ApplySuggestedPort to bind & enable port %d, got running=%v enableCalls=%d lastPort=%d",
			pc.SuggestedPort, app.proxySrv.IsRunning(), sp.enableCalls, sp.lastEnablePort)
	}
}

func TestToggleAppRule_RejectsDuplicateEnabledExe(t *testing.T) {
	sp := &fakeSysProxy{}
	app := newTestApp(t, sp)

	_, err := app.store.Update(func(c *config.Config) {
		c.Apps = []config.AppRule{
			{
				ID:          "rule-a",
				Name:        "Muse 规则 A",
				Executables: []string{"Muse.Root.exe"},
				Enabled:     true,
				Mode:        config.AppModeAll,
			},
			{
				ID:          "rule-b",
				Name:        "Muse 规则 B",
				Executables: []string{"Muse.Root.exe", "Muse.ChromeHost.exe"},
				Enabled:     false,
				Mode:        config.AppModeScoped,
			},
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	// Re-enabling rule-b must fail while rule-a is enabled
	if _, err := app.ToggleAppRule("rule-b", true); err == nil {
		t.Fatal("expected ToggleAppRule to reject duplicate enabled exe")
	} else if !strings.Contains(err.Error(), "Muse 规则 A") || !strings.Contains(err.Error(), "Muse.Root.exe") {
		t.Fatalf("expected conflict error to name exe and conflicting rule, got: %v", err)
	}

	// Verify rule-b remained disabled
	cfg := app.store.Get()
	if cfg.Apps[1].Enabled {
		t.Fatal("rule-b must remain disabled after rejected toggle")
	}

	// Disabling rule-a allows enabling rule-b cleanly
	if _, err := app.ToggleAppRule("rule-a", false); err != nil {
		t.Fatalf("disabling rule-a failed: %v", err)
	}
	if _, err := app.ToggleAppRule("rule-b", true); err != nil {
		t.Fatalf("enabling rule-b after disabling rule-a failed: %v", err)
	}
}

func TestCheckDueSubscriptions_FailureBackoff(t *testing.T) {
	var hits atomic.Int32
	var shouldSucceed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !shouldSucceed.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("proxies:\n  - name: SG-Test\n    type: ss\n    server: 1.2.3.4\n    port: 443\n    cipher: aes-128-gcm\n    password: test\n"))
	}))
	defer srv.Close()

	sp := &fakeSysProxy{}
	app := newTestApp(t, sp)

	_, err := app.store.Update(func(c *config.Config) {
		c.SubRefreshHours = 24
		c.ActiveSubID = "" // avoid starting real mihomo binary during unit test
		c.Subs = []config.SubItem{
			{
				ID:          "sub-backoff-1",
				Name:        "Test Sub",
				URL:         srv.URL,
				UpdatedUnix: 0,
				NodeCount:   2,
			},
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1st check fails -> records 1-hour backoff (FetchURL may try multiple UAs within one refresh call)
	app.checkDueSubscriptions()
	firstRunHits := hits.Load()
	if firstRunHits == 0 {
		t.Fatal("expected at least 1 HTTP fetch attempt on first due check")
	}
	if retryAt := app.getSubRetryAfter("sub-backoff-1"); retryAt <= time.Now().Unix() {
		t.Fatalf("expected future retryAfter timestamp, got %d", retryAt)
	}

	// 2nd immediate check MUST skip due to backoff (zero additional HTTP requests)
	app.checkDueSubscriptions()
	if hits.Load() != firstRunHits {
		t.Fatalf("expected 2nd check during backoff to skip fetch, got hits=%d (was %d)", hits.Load(), firstRunHits)
	}

	// Expire backoff and allow server to succeed -> must retry and clear backoff
	app.setSubRetryAfter("sub-backoff-1", time.Now().Unix()-10)
	shouldSucceed.Store(true)
	app.checkDueSubscriptions()
	if hits.Load() <= firstRunHits {
		t.Fatalf("expected retry after backoff expiry, got hits=%d (was %d)", hits.Load(), firstRunHits)
	}
	if retryAt := app.getSubRetryAfter("sub-backoff-1"); retryAt != 0 {
		t.Fatalf("expected retryAfter cleared after success, got %d", retryAt)
	}
}

func TestNewAppConfigReadFailureNotice(t *testing.T) {
	// Point customPath at a directory so os.ReadFile fails with a real non-NotExist read error
	dirAsFile := filepath.Join(t.TempDir(), "desktop-config.json")
	if err := os.MkdirAll(dirAsFile, 0o755); err != nil {
		t.Fatal(err)
	}

	app := newAppWithConfigPath(dirAsFile)
	t.Cleanup(func() { _ = app.logger.Close() })
	if app.store == nil {
		t.Fatal("expected non-nil fallback store")
	}
	app.mu.Lock()
	notice := app.systemNotice
	app.mu.Unlock()
	if !strings.Contains(notice, dirAsFile) || !strings.Contains(notice, "临时默认配置") {
		t.Fatalf("expected clear fallback notice naming original path and temp config, got %q", notice)
	}
}

func TestAcquireEarlySingleInstance(t *testing.T) {
	uniqueID := fmt.Sprintf("TestEarlyLock-%d", time.Now().UnixNano())
	rel1, running1 := acquireEarlySingleInstance(uniqueID)
	if running1 {
		t.Fatal("first instance must acquire lock")
	}
	defer rel1()

	_, running2 := acquireEarlySingleInstance(uniqueID)
	if !running2 {
		t.Fatal("second instance must detect existing lock before NewApp")
	}

	rel1()

	rel3, running3 := acquireEarlySingleInstance(uniqueID)
	if running3 {
		t.Fatal("lock should be acquirable again after release")
	}
	rel3()
}

func TestUpdateDirectDomainsAndAutoSwitchDefaultCompat(t *testing.T) {
	// Simulate an existing v2 user config with old 13-item directDomains and NO autoSwitchOnFail field
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "desktop-config.json")
	legacyJSON := `{
		"schemaVersion": 2,
		"enabled": false,
		"listenPort": 17897,
		"upstreamMode": "builtin",
		"directDomains": ["localhost", "127.0.0.1", "cn", "baidu.com"],
		"apps": [
			{
				"id": "chrome",
				"name": "Google Chrome",
				"executables": ["chrome.exe"],
				"enabled": true,
				"mode": "scoped",
				"fallbackAction": "direct",
				"subRules": [{"id":"custom","name":"My Custom","domains":["example.org"],"action":"proxy"}]
			}
		]
	}`
	if err := os.WriteFile(cfgPath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := config.LoadOrInit(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Get()
	// 0. Fresh install defaults AutoSwitchEnabled() to true and ConnLogMode to managed
	fresh := config.DefaultConfig("")
	if !fresh.AutoSwitchEnabled() || fresh.ConnLogMode != config.ConnLogManaged {
		t.Fatalf("expected fresh install AutoSwitchEnabled=true & ConnLogMode=managed, got auto=%v mode=%q",
			fresh.AutoSwitchEnabled(), fresh.ConnLogMode)
	}

	// 1. Existing directDomains & Chrome custom subRules must NOT be overwritten
	if len(cfg.DirectDomains) != 4 {
		t.Fatalf("existing directDomains must be preserved (expected 4), got %d: %v", len(cfg.DirectDomains), cfg.DirectDomains)
	}
	if len(cfg.Apps) != 1 || len(cfg.Apps[0].SubRules) != 1 || cfg.Apps[0].SubRules[0].Name != "My Custom" {
		t.Fatalf("existing Chrome rules must not be overwritten, got %+v", cfg.Apps)
	}
	// 2. Schema v3 migration: legacy v2 config missing autoSwitchOnFail field MUST migrate to true
	if !cfg.AutoSwitchEnabled() {
		t.Fatal("expected AutoSwitchEnabled() to migrate to true on legacy configs missing autoSwitchOnFail")
	}

	// 2b. Legacy v2 config with EXPLICIT autoSwitchOnFail=false (written by old v0.2.0 normalizeConfig) MUST also migrate to true
	v2FalsePath := filepath.Join(tmpDir, "legacy-v2-false.json")
	v2FalseJSON := `{"schemaVersion":2,"enabled":false,"listenPort":17897,"upstreamMode":"builtin","autoSwitchOnFail":false,"apps":[]}`
	if err := os.WriteFile(v2FalsePath, []byte(v2FalseJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	v2FalseStore, err := config.LoadOrInit(v2FalsePath, "")
	if err != nil {
		t.Fatal(err)
	}
	if !v2FalseStore.Get().AutoSwitchEnabled() {
		t.Fatal("expected legacy v2 config with explicit false to migrate to true")
	}

	// 3. Explicit false under schema v3 must be respected across reload
	_, err = store.Update(func(c *config.Config) {
		c.AutoSwitchOnFail = config.BoolPtr(false)
	})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := config.LoadOrInit(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Get().AutoSwitchEnabled() {
		t.Fatal("expected explicit autoSwitchOnFail=false under schema v3 to persist after reload")
	}
}

func TestSetAutoSwitchOnFailAndUpdateSubRuleAction(t *testing.T) {
	sp := &fakeSysProxy{}
	app := newTestApp(t, sp)

	st, err := app.SetAutoSwitchOnFail(false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Config.AutoSwitchOnFail == nil || *st.Config.AutoSwitchOnFail {
		t.Fatal("expected SetAutoSwitchOnFail(false) to take effect immediately")
	}
	st, err = app.SetAutoSwitchOnFail(true)
	if err != nil {
		t.Fatal(err)
	}
	if st.Config.AutoSwitchOnFail == nil || !*st.Config.AutoSwitchOnFail {
		t.Fatal("expected SetAutoSwitchOnFail(true) to take effect immediately")
	}

	// Inline sub-rule action switch on Chrome preset
	st, err = app.UpdateSubRuleAction("chrome", "chrome-google", config.ActionDirect)
	if err != nil {
		t.Fatal(err)
	}
	var gotAct string
	for _, a := range st.Config.Apps {
		if a.ID == "chrome" {
			for _, sr := range a.SubRules {
				if sr.ID == "chrome-google" {
					gotAct = sr.Action
				}
			}
		}
	}
	if gotAct != config.ActionDirect {
		t.Fatalf("expected chrome-google action to become direct, got %q", gotAct)
	}

	// Non-existent app/sub-rule must return an explicit error
	if _, err := app.UpdateSubRuleAction("nonexistent-app", "sr-1", config.ActionDirect); err == nil {
		t.Fatal("expected UpdateSubRuleAction to return error when app/sub-rule not found")
	}
}

func TestExternalReload_AppliesRuntimeAndSuppressesBrokenJSONSpam(t *testing.T) {
	// Pick two guaranteed free local ports for listenPort hot-reload test
	ln1, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port1 := ln1.Addr().(*net.TCPAddr).Port
	_ = ln1.Close()

	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port2 := ln2.Addr().(*net.TCPAddr).Port
	_ = ln2.Close()

	sp := &fakeSysProxy{}
	app := newTestApp(t, sp)
	defer app.proxySrv.Stop()

	cfgPath := filepath.Join(app.store.DataDir(), "desktop-config.json")
	cfg, err := app.store.Update(func(c *config.Config) {
		c.Enabled = true
		c.UpstreamMode = config.UpstreamExternal
		c.ListenPort = port1
		c.SyncUserProxyEnv = true
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.applyInterception(cfg); err != nil {
		t.Fatalf("initial applyInterception failed: %v", err)
	}
	if sp.lastEnablePort != port1 {
		t.Fatalf("expected initial sysProxy.Enable(%d), got %d", port1, sp.lastEnablePort)
	}

	// 1. Externally change listenPort from port1 -> port2; hot-reload MUST rebind listener & update sysProxy/env!
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(raw), fmt.Sprintf(`"listenPort": %d`, port1), fmt.Sprintf(`"listenPort": %d`, port2), 1)
	if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(cfgPath, future, future)

	app.checkExternalConfigReload()
	if sp.lastEnablePort != port2 {
		t.Fatalf("expected hot-reload to re-enable sysProxy on new port %d, got %d", port2, sp.lastEnablePort)
	}
	if sp.envDisableCalls == 0 {
		t.Fatal("expected hot-reload listenPort change to clean up previous port user env")
	}
	if !app.proxySrv.IsRunning() {
		t.Fatal("expected proxy server to be running on new port after hot-reload")
	}

	// 2. Externally toggle enabled=false -> hot-reload MUST disable sysProxy & reset routingEnabledSince!
	disabled := strings.Replace(updated, `"enabled": true`, `"enabled": false`, 1)
	if err := os.WriteFile(cfgPath, []byte(disabled), 0o600); err != nil {
		t.Fatal(err)
	}
	future2 := time.Now().Add(4 * time.Second)
	_ = os.Chtimes(cfgPath, future2, future2)

	app.checkExternalConfigReload()
	if sp.disableCalls == 0 {
		t.Fatal("expected hot-reload enabled=false to call sysProxy.Disable()")
	}
	if app.routingEnabledSince.Load() != 0 {
		t.Fatal("expected routingEnabledSince reset to 0 after hot-reload enabled=false")
	}

	// 3. Externally break JSON and poll 5 times -> MUST emit ONLY 1 WARN line (no log storm!) + UI notice
	if err := os.WriteFile(cfgPath, []byte("{broken json"), 0o600); err != nil {
		t.Fatal(err)
	}
	future3 := time.Now().Add(6 * time.Second)
	_ = os.Chtimes(cfgPath, future3, future3)

	for i := 0; i < 5; i++ {
		app.checkExternalConfigReload()
	}
	tel := app.buildTelemetry(false)
	if !strings.Contains(tel.SystemNotice, "desktop-config.json") {
		t.Fatalf("expected persistent UI notice while external JSON is broken, got %q", tel.SystemNotice)
	}

	// 4. Fix JSON on disk -> MUST log a single recovery INFO line and clear UI notice
	if err := os.WriteFile(cfgPath, []byte(disabled), 0o600); err != nil {
		t.Fatal(err)
	}
	future4 := time.Now().Add(8 * time.Second)
	_ = os.Chtimes(cfgPath, future4, future4)
	app.checkExternalConfigReload()
	app.logger.Flush()

	telAfter := app.buildTelemetry(false)
	if strings.Contains(telAfter.SystemNotice, "格式异常") {
		t.Fatalf("expected external JSON error notice cleared after recovery, got %q", telAfter.SystemNotice)
	}

	logBytes, err := os.ReadFile(app.logger.FilePath())
	if err != nil {
		t.Fatal(err)
	}
	logStr := string(logBytes)
	warnCount := strings.Count(logStr, "检测外部配置文件变更异常")
	if warnCount != 1 {
		t.Fatalf("expected exactly 1 WARN line across 5 polls of same broken JSON, got %d\nlog:\n%s", warnCount, logStr)
	}
	if !strings.Contains(logStr, "外部配置文件已恢复正常并重新加载") || !strings.Contains(logStr, "共拦截 5 次重复告警") {
		t.Fatalf("expected recovery log summarizing 5 suppressed alerts, got:\n%s", logStr)
	}
}
