package proxy

import (
	"testing"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
	"FlowGateDesktop/internal/router"
	"FlowGateDesktop/internal/tracker"
)

func TestMuseTwoProcessScopedSplitRouting(t *testing.T) {
	cfg := config.DefaultConfig("127.0.0.1:7890")
	cfg.Enabled = true
	// Configure ONLY Muse with both sibling executables in "仅指定域名走代理（其余直连）" mode
	cfg.Apps = []config.AppRule{
		{
			ID:       "app-muse",
			Name:     "Muse",
			Subtitle: "仅指定域名走代理（其余直连）",
			Executables: []string{
				"Muse.Root.exe",
				"Muse.ChromeHost.exe",
			},
			ExecutablePaths: []string{
				`C:\Program Files\WindowsApps\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\Muse.Root.exe`,
				`C:\Program Files\WindowsApps\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\Muse.ChromeHost.exe`,
			},
			Enabled:        true,
			Mode:           config.AppModeScoped,
			FallbackAction: config.ActionDirect,
			SubRules: []config.SubRule{
				{
					ID:      "sr-muse-proxy",
					Name:    "指定代理域名",
					Domains: []string{"github.com", "google.com", "openai.com"},
					Action:  config.ActionProxy,
				},
			},
		},
	}

	museRoot := proc.ProcessInfo{
		PID:     22596,
		Name:    "Muse.Root.exe",
		ExePath: `C:\Program Files\WindowsApps\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\Muse.Root.exe`,
		Chain:   []string{"Muse.Root.exe"},
	}
	museChromeHost := proc.ProcessInfo{
		PID:     21036,
		Name:    "Muse.ChromeHost.exe",
		ExePath: `C:\Program Files\WindowsApps\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\Muse.ChromeHost.exe`,
		Chain:   []string{"Muse.ChromeHost.exe", "cmd.exe"},
	}

	tr := tracker.New()
	cases := []struct {
		pinfo      proc.ProcessInfo
		host       string
		wantAction string
		wantRule   string
	}{
		{museChromeHost, "api.github.com", config.ActionProxy, "指定代理域名"},
		{museRoot, "www.google.com", config.ActionProxy, "指定代理域名"},
		{museChromeHost, "www.bilibili.com", config.ActionDirect, "未命中子规则（其余直连）"},
		{museRoot, "www.xiaohongshu.com", config.ActionDirect, "未命中子规则（其余直连）"},
	}

	for _, tc := range cases {
		dec := router.Decide(cfg, tc.pinfo, tc.host)
		if dec.Action != tc.wantAction || dec.RuleLabel != tc.wantRule {
			t.Fatalf("host=%s proc=%s: got action=%s rule=%q, want action=%s rule=%q",
				tc.host, tc.pinfo.Name, dec.Action, dec.RuleLabel, tc.wantAction, tc.wantRule)
		}
		h := tr.Track(tracker.ConnRecord{
			AppID:      dec.AppID,
			AppName:    dec.AppName,
			RuleLabel:  dec.RuleLabel,
			Process:    dec.Process,
			PID:        dec.PID,
			Protocol:   "CONNECT",
			TargetHost: tc.host,
			TargetPort: "443",
			Action:     dec.Action,
		}, nil)
		h.AddDown(65536)
		t.Logf("Verified connection: proc=%s(PID %d) -> %s:443 => [%s] (%s · %s)",
			dec.Process, dec.PID, tc.host, dec.Action, dec.AppName, dec.RuleLabel)
	}

	snap := tr.Snapshot()
	if snap.ProxiedActive != 2 || snap.DirectActive != 2 {
		t.Fatalf("expected 2 proxied + 2 direct active Muse connections, got proxied=%d direct=%d",
			snap.ProxiedActive, snap.DirectActive)
	}
}
