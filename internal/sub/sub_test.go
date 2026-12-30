package sub

import (
	"fmt"
	"os"
	"testing"
)

func TestParseUserInfoAndURIs(t *testing.T) {
	q := ParseUserInfoHeader("upload=1073741824; download=5368709120; total=107374182400; expire=1893456000")
	if q.UploadBytes != 1073741824 || q.DownloadBytes != 5368709120 || q.TotalBytes != 107374182400 || q.ExpireUnix != 1893456000 {
		t.Fatalf("unexpected quota: %+v", q)
	}

	raw := "vless://11111111-2222-3333-4444-555555555555@jp01.example.com:443?security=reality&sni=www.microsoft.com&fp=chrome&pbk=testpubkey&sid=01ab&type=tcp&flow=xtls-rprx-vision#%E6%97%A5%E6%9C%AC%2001\n" +
		"hysteria2://secretpass@us01.example.com:8443?sni=us01.example.com#%E7%BE%8E%E5%9B%BD%20Hy2"
	res, err := ParseContent([]byte(raw))
	if err != nil {
		t.Fatalf("ParseContent failed: %v", err)
	}
	if len(res.Proxies) != 2 {
		t.Fatalf("expected 2 proxies, got %d", len(res.Proxies))
	}
	if res.Proxies[0]["name"] != "日本 01" || res.Proxies[1]["type"] != "hysteria2" {
		t.Fatalf("unexpected parsed proxies: %+v", res.Proxies)
	}
}

func TestLiveSubscriptionIfEnvSet(t *testing.T) {
	u := os.Getenv("FG_TEST_SUB_URL")
	if u == "" {
		t.Skip("FG_TEST_SUB_URL not set")
	}
	fr, err := FetchURL(u, 7890)
	if err != nil {
		t.Fatalf("FetchURL failed: %v", err)
	}
	t.Logf("Fetch OK via route=%s, suggestedName=%q, quota=%+v, bytes=%d",
		fr.Route, fr.SuggestedName, fr.Quota, len(fr.Content))

	pr, err := ParseContent(fr.Content)
	if err != nil {
		preview := string(fr.Content)
		if len(preview) > 300 {
			preview = preview[:300]
		}
		t.Fatalf("ParseContent failed: %v (preview: %q)", err, preview)
	}
	typesCount := map[string]int{}
	names := make([]string, 0, len(pr.Proxies))
	for _, p := range pr.Proxies {
		pt := fmt.Sprint(p["type"])
		typesCount[pt]++
		names = append(names, fmt.Sprintf("%s [%s]", p["name"], pt))
	}
	t.Logf("Parsed format=%s, count=%d, types=%v, warnings=%v", pr.Format, len(pr.Proxies), typesCount, pr.Warnings)
	for i, n := range names {
		if i < 25 {
			t.Logf("  node[%d]: %s", i, n)
		}
	}
}
