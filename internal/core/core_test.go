package core

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/sub"
)

func TestAIRegionFilter(t *testing.T) {
	if IsAIRegionSuitable("🇭🇰 香港 IEPL 01") {
		t.Fatal("expected HK node to be excluded from AI region pool")
	}
	if IsAIRegionSuitable("剩余流量：128.4 GB") {
		t.Fatal("expected banner node to be excluded from AI region pool")
	}
	if !IsAIRegionSuitable("🇯🇵AWS日本01 | 电信移动联通推荐") {
		t.Fatal("expected JP node to be accepted in AI region pool")
	}
	if !IsAIRegionSuitable("🇸🇬AWS新加坡01 | 电信移动联通推荐") {
		t.Fatal("expected SG node to be accepted in AI region pool")
	}
}

func TestLiveEmbeddedCoreWithSubscription(t *testing.T) {
	subURL := os.Getenv("FG_TEST_SUB_URL")
	if subURL == "" {
		t.Skip("FG_TEST_SUB_URL not set")
	}

	tmpDir := t.TempDir()
	store, err := config.LoadOrInit(filepath.Join(tmpDir, "desktop-config.json"), "")
	if err != nil {
		t.Fatal(err)
	}

	fr, err := sub.FetchURL(subURL, 0)
	if err != nil {
		t.Fatalf("direct FetchURL failed: %v", err)
	}
	pr, err := sub.ParseContent(fr.Content)
	if err != nil {
		t.Fatalf("ParseContent failed: %v", err)
	}
	subID := "sub-live-test"
	if err := sub.SaveNormalizedProxies(store.SubFilePath(subID), pr.Proxies); err != nil {
		t.Fatalf("SaveNormalizedProxies failed: %v", err)
	}

	_, _ = store.Update(func(c *config.Config) {
		c.Enabled = true
		c.UpstreamMode = config.UpstreamBuiltin
		c.BuiltinMixedPort = 27890
		c.ControllerPort = 29090
		c.ActiveSubID = subID
		c.SelectedNode = GroupAIAuto
		c.Subs = []config.SubItem{
			{
				ID:          subID,
				Name:        fr.SuggestedName,
				URL:         subURL,
				UpdatedAt:   time.Now().Format("2006-01-02 15:04"),
				UpdatedUnix: time.Now().Unix(),
				NodeCount:   len(pr.Proxies),
			},
		}
	})

	mgr := NewManager(store)
	defer mgr.Stop()

	if err := mgr.StartOrReload(); err != nil {
		t.Fatalf("embedded Mihomo StartOrReload failed: %v", err)
	}

	st := mgr.GetStateFresh()
	if !st.Running || len(st.Nodes) == 0 {
		t.Fatalf("expected running core with nodes, got %+v", st)
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", 27890))
	cli := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
		Timeout:   5 * time.Second,
	}
	resp, err := cli.Get("https://www.google.com/generate_204")
	if err != nil {
		t.Fatalf("probe through embedded mihomo failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("expected HTTP 204, got %d", resp.StatusCode)
	}
}
