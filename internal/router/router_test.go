package router

import (
	"os"
	"path/filepath"
	"testing"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
)

func TestDecide_ProcessTreeAndSubRules(t *testing.T) {
	cfg := config.DefaultConfig("127.0.0.1:7890")
	cfg.Enabled = true

	// 1. Antigravity child process (e.g. node.exe -> language_server -> Antigravity.exe)
	childProc := proc.ProcessInfo{
		PID:       4321,
		ParentPID: 2222,
		Name:      "node.exe",
		Chain:     []string{"node.exe", "language_server_windows_x64.exe", "Antigravity.exe"},
	}
	d1 := Decide(cfg, childProc, "daily-cloudcode-pa.googleapis.com")
	if d1.Action != config.ActionProxy || d1.AppID != "antigravity" {
		t.Fatalf("expected Antigravity child model API to proxy, got %+v", d1)
	}

	// 2. Codex scoped sub-rules: official vs 3rd-party vs direct fallback
	codexProc := proc.ProcessInfo{
		PID:   5001,
		Name:  "codex.exe",
		Chain: []string{"codex.exe"},
	}
	if d := Decide(cfg, codexProc, "api.openai.com"); d.Action != config.ActionProxy {
		t.Fatalf("expected Codex official rule proxy, got %+v", d)
	}
	if d := Decide(cfg, codexProc, "openrouter.ai"); d.Action != config.ActionProxy {
		t.Fatalf("expected Codex 3p API proxy, got %+v", d)
	}
	if d := Decide(cfg, codexProc, "internal-corp.example.org"); d.Action != config.ActionDirect {
		t.Fatalf("expected Codex unknown host fallback direct, got %+v", d)
	}

	// 3. New Chrome default preset ("仅指定域名走代理（其余直连）"): Google family proxies, googleapis.cn & domestic go direct!
	chromeProc := proc.ProcessInfo{
		PID:   6001,
		Name:  "chrome.exe",
		Chain: []string{"chrome.exe"},
	}
	for _, shouldProxy := range []string{
		"www.youtube.com",
		"www.google.com.hk",
		"www.google.cn",
		"redirector.gvt1.com",
		"r1.gvt2.com",
		"yt3.ggpht.com",
		"google.dev",
		"ai.google.dev",
		"gemini.google.com",
		"api.individual.githubcopilot.com",
		"ext.scriptcat.org",
		"login.microsoftonline.com",
		"copilot.microsoft.com",
	} {
		d := Decide(cfg, chromeProc, shouldProxy)
		if d.Action != config.ActionProxy || d.Reason == "" {
			t.Fatalf("expected Chrome %s to proxy with non-empty Reason, got %+v", shouldProxy, d)
		}
	}
	// googleapis.cn is intentionally kept direct (China mirror resolved via AliDNS)
	if d := Decide(cfg, chromeProc, "fonts.googleapis.cn"); d.Action != config.ActionDirect {
		t.Fatalf("expected fonts.googleapis.cn to stay direct in Chrome scoped preset, got %+v", d)
	}
	if d := Decide(cfg, chromeProc, "www.xiaohongshu.com"); d.Action != config.ActionDirect {
		t.Fatalf("expected unlisted .com in Chrome scoped mode to go direct, got %+v", d)
	}

	// 4. Expanded global DirectDomains: domestic .com exempt in whole-app mode, while substrate.office.com stays proxied!
	agyProc := proc.ProcessInfo{PID: 7001, Name: "Antigravity.exe", Chain: []string{"Antigravity.exe"}}
	for _, domestic := range []string{"www.zhihu.com", "www.xiaohongshu.com", "api.deepseek.com", "www.163.com", "www.meituan.com"} {
		d := Decide(cfg, agyProc, domestic)
		if d.Action != config.ActionDirect {
			t.Fatalf("expected domestic %s to be direct-exempt, got %+v", domestic, d)
		}
	}
	if d := Decide(cfg, agyProc, "substrate.office.com"); d.Action != config.ActionProxy {
		t.Fatalf("expected substrate.office.com to remain proxied (not globally direct-exempt), got %+v", d)
	}
}

func TestDecide_ScopedEmptySubRulesHonorsFallback(t *testing.T) {
	cfg := config.DefaultConfig("127.0.0.1:7890")
	cfg.Enabled = true
	cfg.Apps = []config.AppRule{
		{
			ID:             "muse",
			Name:           "Muse",
			Executables:    []string{"Muse.Root.exe", "Muse.ChromeHost.exe"},
			Enabled:        true,
			Mode:           config.AppModeScoped,
			FallbackAction: config.ActionDirect,
			SubRules:       nil, // Empty sub-rules MUST NOT fall through to whole-app proxy!
		},
	}

	museHost := proc.ProcessInfo{PID: 21036, Name: "Muse.ChromeHost.exe"}
	dec := Decide(cfg, museHost, "example.org")
	if dec.Action != config.ActionDirect {
		t.Fatalf("regression: scoped mode with empty subRules fell through to %q instead of fallback direct!", dec.Action)
	}
}

func TestNormalizeDomainPatternAndValidation(t *testing.T) {
	validCases := map[string]string{
		"https://WWW.YouTube.com:443/watch?v=123": "www.youtube.com",
		"*.GitHub.com.":                           "github.com",
		"+.googleapis.com":                        "googleapis.com",
		".openai.com":                             "openai.com",
		"dasho.xn--cp3a08l.com":                   "dasho.xn--cp3a08l.com",
		"xn--fiq228c.com":                         "xn--fiq228c.com",
		"中文.com":                                  "xn--fiq228c.com",
		"中文。com":                                  "xn--fiq228c.com",
		"https://例子.测试:8443/path?x=1":             "xn--fsqu00a.xn--0zwm56d",
		"*.中文.com":                                "xn--fiq228c.com",
		"a_b.中文.com":                              "a_b.xn--fiq228c.com",
		"_dmarc.中文.com":                           "_dmarc.xn--fiq228c.com",
		"中文_x.com":                                "xn--_x-py2cs33g.com",
	}
	for raw, want := range validCases {
		got, ok := NormalizeDomainPattern(raw)
		if !ok || got != want {
			t.Fatalf("NormalizeDomainPattern(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}

	// Verify Chinese IDN rule matches browser's punycode SNI host (and subdomains)
	cfgIDN := config.DefaultConfig("127.0.0.1:7890")
	cfgIDN.Enabled = true
	cfgIDN.Apps = []config.AppRule{
		{
			ID:             "chrome",
			Name:           "Chrome",
			Executables:    []string{"chrome.exe"},
			Enabled:        true,
			Mode:           config.AppModeScoped,
			FallbackAction: config.ActionDirect,
			SubRules: []config.SubRule{
				{ID: "idn", Name: "中文域名", Domains: []string{"中文.com"}, Action: config.ActionProxy},
			},
		},
	}
	chromeProc := proc.ProcessInfo{PID: 100, Name: "chrome.exe"}
	if d := Decide(cfgIDN, chromeProc, "xn--fiq228c.com"); d.Action != config.ActionProxy {
		t.Fatalf("expected punycode host xn--fiq228c.com to match 中文.com rule, got %+v", d)
	}
	if d := Decide(cfgIDN, chromeProc, "sub.xn--fiq228c.com"); d.Action != config.ActionProxy {
		t.Fatalf("expected punycode subdomain sub.xn--fiq228c.com to match 中文.com rule, got %+v", d)
	}

	invalidCases := []string{
		"",
		"https://",
		"not a domain",
		"-bad.com",
		"bad-.com",
		"justsingleword",
		"bad$char.com",
	}
	for _, bad := range invalidCases {
		if got, ok := NormalizeDomainPattern(bad); ok {
			t.Fatalf("expected %q to be rejected as invalid, got %q", bad, got)
		}
	}

	valid, invalid := ParseDomainList("https://github.com/AshJuly, *.openai.com, bad_token, -invalid.org")
	if len(valid) != 2 || valid[0] != "github.com" || valid[1] != "openai.com" {
		t.Fatalf("unexpected valid list: %v", valid)
	}
	if len(invalid) != 2 {
		t.Fatalf("expected 2 invalid tokens, got %v", invalid)
	}
}

func TestDuplicateExeValidationAndMigration(t *testing.T) {
	apps := []config.AppRule{
		{
			ID:          "rule-a",
			Name:        "Rule A",
			Executables: []string{"Muse.Root.exe"},
			Enabled:     true,
			Mode:        config.AppModeAll,
		},
	}

	// 1. Reject duplicate enabled executable when moveConflicts == false
	incoming := config.AppRule{
		ID:          "rule-b",
		Name:        "Muse Full",
		Executables: []string{"Muse.Root.exe", "Muse.ChromeHost.exe", "muse.root.exe"},
		Enabled:     true,
		Mode:        config.AppModeScoped,
	}
	if _, _, err := config.ValidateAndApplyAppRule(apps, incoming, false); err == nil {
		t.Fatal("expected conflict error when adding duplicate enabled executable without moveConflicts")
	}

	// 2. Merge/move cleanly when moveConflicts == true
	merged, _, err := config.ValidateAndApplyAppRule(apps, incoming, true)
	if err != nil {
		t.Fatalf("expected moveConflicts=true to succeed, got %v", err)
	}
	if len(merged) != 1 || merged[0].ID != "rule-b" || len(merged[0].Executables) != 2 {
		t.Fatalf("expected rule-a emptied & merged into deduplicated 2-exe rule-b, got %+v", merged)
	}

	// 3. Verify v1 config migration preserves user's existing Chrome mode + corrupt backup works
	tmpDir := t.TempDir()
	cfgFile := filepath.Join(tmpDir, "desktop-config.json")
	v1JSON := `{"enabled":true,"listenPort":17897,"apps":[{"id":"chrome","name":"Google Chrome","executables":["chrome.exe"],"enabled":true,"mode":"all","fallbackAction":"proxy"}]}`
	_ = os.WriteFile(cfgFile, []byte(v1JSON), 0o600)

	store, err := config.LoadOrInit(cfgFile, "")
	if err != nil {
		t.Fatal(err)
	}
	loaded := store.Get()
	if loaded.SchemaVersion != config.CurrentSchemaVersion || len(loaded.Apps) != 1 || loaded.Apps[0].Mode != config.AppModeAll {
		t.Fatalf("v1 migration must preserve existing user Chrome mode='all', got %+v", loaded.Apps)
	}

	// Corrupt config test
	corruptFile := filepath.Join(tmpDir, "corrupt-config.json")
	_ = os.WriteFile(corruptFile, []byte("{not-valid-json"), 0o600)
	cStore, err := config.LoadOrInit(corruptFile, "")
	if err != nil || cStore.LoadWarning() == "" {
		t.Fatalf("expected corrupt config to produce backup warning, got err=%v warn=%q", err, cStore.LoadWarning())
	}
}
