package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSchemaV3Migration_AutoSwitchUpgradeAndV3RespectFalse(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Legacy v2 config with NO autoSwitchOnFail field -> migrates to v3 with autoSwitchOnFail=true + notice
	missingPath := filepath.Join(tmpDir, "v2-missing-autoswitch.json")
	missingJSON := `{"schemaVersion":2,"enabled":false,"listenPort":17897,"upstreamMode":"builtin","apps":[]}`
	if err := os.WriteFile(missingPath, []byte(missingJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	s1, err := LoadOrInit(missingPath, "")
	if err != nil {
		t.Fatal(err)
	}
	c1 := s1.Get()
	if c1.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("expected schemaVersion=%d, got %d", CurrentSchemaVersion, c1.SchemaVersion)
	}
	if !c1.AutoSwitchEnabled() {
		t.Fatal("expected legacy v2 config missing autoSwitchOnFail to migrate to enabled=true")
	}
	if !strings.Contains(s1.MigrationNotice(), "节点故障自动切换") {
		t.Fatalf("expected one-time migration notice for v2 missing autoSwitchOnFail, got %q", s1.MigrationNotice())
	}

	// 2. Legacy v2 config with EXPLICIT "autoSwitchOnFail": false (persisted by old v0.2.0 normalizeConfig)
	// MUST upgrade to schema v3 with autoSwitchOnFail=true + one-time notice!
	v2FalsePath := filepath.Join(tmpDir, "v2-explicit-false.json")
	v2FalseJSON := `{"schemaVersion":2,"enabled":false,"listenPort":17897,"upstreamMode":"builtin","autoSwitchOnFail":false,"apps":[]}`
	if err := os.WriteFile(v2FalsePath, []byte(v2FalseJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := LoadOrInit(v2FalsePath, "")
	if err != nil {
		t.Fatal(err)
	}
	c2 := s2.Get()
	if c2.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("expected schemaVersion=%d, got %d", CurrentSchemaVersion, c2.SchemaVersion)
	}
	if !c2.AutoSwitchEnabled() {
		t.Fatal("expected legacy v2 config with explicit autoSwitchOnFail=false to migrate to true")
	}
	if !strings.Contains(s2.MigrationNotice(), "节点故障自动切换") {
		t.Fatalf("expected one-time migration notice for v2 explicit false upgrade, got %q", s2.MigrationNotice())
	}

	// 3. After v2->v3 upgrade, user manually turns off autoSwitchOnFail under schema v3 -> reload MUST keep false
	if _, err := s2.Update(func(c *Config) {
		c.AutoSwitchOnFail = BoolPtr(false)
	}); err != nil {
		t.Fatal(err)
	}
	s2Reload, err := LoadOrInit(v2FalsePath, "")
	if err != nil {
		t.Fatal(err)
	}
	if s2Reload.Get().AutoSwitchEnabled() {
		t.Fatal("expected user's v3 autoSwitchOnFail=false choice to remain false across reload")
	}
	if s2Reload.MigrationNotice() != "" {
		t.Fatalf("expected empty migration notice after already upgraded to v3, got %q", s2Reload.MigrationNotice())
	}

	// 4. Schema v3 config with EXPLICIT "autoSwitchOnFail": false -> strictly respected, never touched
	v3FalsePath := filepath.Join(tmpDir, "v3-explicit-false.json")
	v3FalseJSON := `{"schemaVersion":3,"enabled":false,"listenPort":17897,"upstreamMode":"builtin","autoSwitchOnFail":false,"apps":[]}`
	if err := os.WriteFile(v3FalsePath, []byte(v3FalseJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	s3, err := LoadOrInit(v3FalsePath, "")
	if err != nil {
		t.Fatal(err)
	}
	if s3.Get().AutoSwitchEnabled() {
		t.Fatal("expected schema v3 explicit autoSwitchOnFail=false to be strictly respected")
	}
	if s3.MigrationNotice() != "" {
		t.Fatalf("expected no migration notice on schema v3 config, got %q", s3.MigrationNotice())
	}
}

func TestSchemaV3Migration_ChromePresetDomainBackfillOnce(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "v2-chrome.json")
	// User has v2 Chrome rule with custom sub-rule action on chrome-ai and already placed scriptcat.org in a custom group.
	v2ChromeJSON := `{
		"schemaVersion": 2,
		"enabled": false,
		"listenPort": 17897,
		"upstreamMode": "builtin",
		"autoSwitchOnFail": false,
		"apps": [
			{
				"id": "chrome",
				"name": "Google Chrome",
				"executables": ["chrome.exe"],
				"enabled": true,
				"mode": "scoped",
				"fallbackAction": "direct",
				"subRules": [
					{"id": "chrome-dev", "name": "GitHub 与开发资源", "domains": ["github.com"], "action": "proxy"},
					{"id": "chrome-ai", "name": "AI 网站", "domains": ["openai.com"], "action": "direct"},
					{"id": "chrome-custom", "name": "我的自定义组", "domains": ["scriptcat.org"], "action": "direct"}
				]
			}
		]
	}`
	if err := os.WriteFile(cfgPath, []byte(v2ChromeJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := LoadOrInit(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Get()
	if cfg.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("expected schema v3, got %d", cfg.SchemaVersion)
	}

	chrome := cfg.Apps[0]
	devDomains := strings.Join(chrome.SubRules[0].Domains, ",")
	aiDomains := strings.Join(chrome.SubRules[1].Domains, ",")
	if !strings.Contains(devDomains, "github.com") || !strings.Contains(devDomains, "githubcopilot.com") {
		t.Fatalf("expected chrome-dev to keep github.com and backfill githubcopilot.com, got %q", devDomains)
	}
	if strings.Contains(devDomains, "scriptcat.org") {
		t.Fatalf("expected scriptcat.org to be skipped because user already placed it in chrome-custom, got %q", devDomains)
	}
	if chrome.SubRules[1].Action != ActionDirect {
		t.Fatalf("expected user's custom action on chrome-ai (direct) to be preserved, got %q", chrome.SubRules[1].Action)
	}
	if !strings.Contains(aiDomains, "openai.com") || !strings.Contains(aiDomains, "copilot.microsoft.com") || !strings.Contains(aiDomains, "login.microsoftonline.com") {
		t.Fatalf("expected chrome-ai to keep openai.com and backfill Microsoft Copilot/login domains, got %q", aiDomains)
	}
	if !strings.Contains(store.MigrationNotice(), "githubcopilot.com") {
		t.Fatalf("expected migration notice to mention backfilled Chrome domains, got %q", store.MigrationNotice())
	}

	// User deletes githubcopilot.com under v3 and reloads -> must NOT be re-added!
	_, err = store.Update(func(c *Config) {
		c.Apps[0].SubRules[0].Domains = []string{"github.com"}
	})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadOrInit(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(reloaded.Get().Apps[0].SubRules[0].Domains, ","), "githubcopilot.com") {
		t.Fatal("user-deleted Chrome domain must not be re-added on subsequent v3 loads")
	}
}

func TestStore_ExternalEditDetectedAndMergedOnUpdate(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "desktop-config.json")
	store, err := LoadOrInit(cfgPath, "127.0.0.1:7890")
	if err != nil {
		t.Fatal(err)
	}

	var hookReason string
	store.SetExternalReloadHook(func(reason string, _ Config) {
		hookReason = reason
	})

	// Simulate an external editor modifying desktop-config.json while FlowGate is running
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var diskCfg Config
	if err := json.Unmarshal(raw, &diskCfg); err != nil {
		t.Fatal(err)
	}
	diskCfg.DirectDomains = append(diskCfg.DirectDomains, "external-added.example.com")
	diskCfg.AutoSwitchOnFail = BoolPtr(false)
	extBytes, err := json.MarshalIndent(diskCfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, extBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(cfgPath, future, future)

	// In-memory Update modifies an unrelated field (AutoStart); it MUST reload external edits first and merge!
	merged, err := store.Update(func(c *Config) {
		c.AutoStart = true
	})
	if err != nil {
		t.Fatalf("Update after external edit failed: %v", err)
	}
	if hookReason != "merge_before_write" {
		t.Fatalf("expected hookReason=merge_before_write, got %q", hookReason)
	}
	if !merged.AutoStart {
		t.Fatal("expected Update mutation AutoStart=true to be applied")
	}
	if merged.AutoSwitchEnabled() {
		t.Fatal("external edit autoSwitchOnFail=false was clobbered by stale in-memory state")
	}
	foundDomain := false
	for _, d := range merged.DirectDomains {
		if d == "external-added.example.com" {
			foundDomain = true
			break
		}
	}
	if !foundDomain {
		t.Fatalf("external edit directDomain was clobbered; got %v", merged.DirectDomains)
	}
}

func TestStore_ExternalEditHotReloadAndInvalidJSONProtection(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "desktop-config.json")
	store, err := LoadOrInit(cfgPath, "127.0.0.1:7890")
	if err != nil {
		t.Fatal(err)
	}

	// No external edit yet -> fast stat check returns changed=false
	changed, _, err := store.CheckExternalReload()
	if err != nil || changed {
		t.Fatalf("expected no reload when file unchanged, got changed=%v err=%v", changed, err)
	}

	// Externally edit SelectedNode
	raw, _ := os.ReadFile(cfgPath)
	var diskCfg Config
	_ = json.Unmarshal(raw, &diskCfg)
	diskCfg.SelectedNode = "外部手动指定节点"
	extBytes, _ := json.MarshalIndent(diskCfg, "", "  ")
	if err := os.WriteFile(cfgPath, extBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(3 * time.Second)
	_ = os.Chtimes(cfgPath, future, future)

	changed, reloaded, err := store.CheckExternalReload()
	if err != nil || !changed {
		t.Fatalf("expected hot reload changed=true, got changed=%v err=%v", changed, err)
	}
	if reloaded.SelectedNode != "外部手动指定节点" {
		t.Fatalf("expected reloaded SelectedNode, got %q", reloaded.SelectedNode)
	}

	// Write invalid JSON externally -> Update MUST refuse to clobber user's broken file
	broken := "{ invalid json edited externally"
	if err := os.WriteFile(cfgPath, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	future2 := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(cfgPath, future2, future2)

	if _, err := store.Update(func(c *Config) { c.AutoStart = true }); err == nil {
		t.Fatal("expected Update to fail rather than clobbering externally broken JSON")
	}
	afterDisk, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(afterDisk), "invalid json edited externally") {
		t.Fatalf("expected broken external file to remain untouched on disk, got %q", string(afterDisk))
	}
}
