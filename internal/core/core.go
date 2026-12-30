package core

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/sub"
)

//go:embed assets/mihomo.exe.gz
var embeddedMihomoGZ []byte

const (
	GroupSelect = "节点选择"
	GroupAIAuto = "AI 地区优选"
	GroupAuto   = "自动选择"

	embeddedCoreTag = "mihomo-v1.19.36.exe"
)

var (
	infoNodeKeywords = []string{
		"剩余流量", "套餐到期", "到期时间", "距离下次", "重置剩余", "官网", "发布页",
		"防失联", "订阅更新", "请更新订阅", "更新订阅", "重置订阅", "流量已用", "流量耗尽",
		"过期时间", "已过期", "套餐已到期", "套餐异常", "使用的设备", "设备过多", "设备超限",
		"同时在线", "禁止测速", "维护中", "节点故障", "版本过低", "请升级", "官方群",
		"TG群", "电报群", "客服", "公告", "备用地址", "邀请返利", "优惠码",
	}

	nonAIRegionKeywords = []string{
		"香港", "HK", "Hong Kong", "HongKong",
		"澳门", "MO", "Macau", "Macao",
		"中国", "回国", "大陆", "CN",
		"俄罗斯", "RU", "Russia",
		"白俄罗斯", "BY",
	}

	overseasDNSDomains = []string{
		"google.com", "google.co.jp", "googleapis.com", "gstatic.com", "googleusercontent.com",
		"pki.goog", "goog", "1e100.net", "youtube.com", "youtu.be", "googlevideo.com", "ytimg.com",
		"ai.google.dev", "gemini.google.com", "openai.com", "chatgpt.com", "oaistatic.com",
		"oaiusercontent.com", "anthropic.com", "claude.ai", "openrouter.ai", "groq.com",
		"together.xyz", "cursor.com", "cursor.sh", "github.com", "githubusercontent.com",
		"githubassets.com", "githubcopilot.com", "open-vsx.org", "npmjs.org", "pypi.org",
		"huggingface.co", "cloudflare.com", "x.com", "twitter.com", "twimg.com", "telegram.org",
		"t.me", "discord.com", "discordapp.com", "reddit.com", "wikipedia.org",
	}
)

// NodeItem represents a single proxy node or smart group entry for the UI.
type NodeItem struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Delay      int    `json:"delay"`
	Current    bool   `json:"current"`
	AIRegionOK bool   `json:"aiRegionOk"`
	IsBanner   bool   `json:"isBanner"`
}

// CoreState summarizes the embedded Mihomo core status, active node, and node list.
type CoreState struct {
	Running      bool       `json:"running"`
	Version      string     `json:"version"`
	MixedPort    int        `json:"mixedPort"`
	SelectedMode string     `json:"selectedMode"` // GroupSelect.Now (e.g. "AI 地区优选", "自动选择", or specific node)
	ActiveNode   string     `json:"activeNode"`   // Resolved leaf node currently handling traffic
	ActiveDelay  int        `json:"activeDelay"`
	Testing      bool       `json:"testing"`
	LastError    string     `json:"lastError,omitempty"`
	Nodes        []NodeItem `json:"nodes"`
}

// Manager controls the embedded Mihomo process and its REST controller API.
type Manager struct {
	store *config.Store

	mu          sync.Mutex
	cmd         *exec.Cmd
	running     bool
	testing     bool
	activePort  int
	ctrlPort    int
	ctrlSecret  string
	lastErr       string
	delays        map[string]int
	serverToNodes map[string][]string
	cachedState   CoreState
	lastFetch     time.Time

	httpClient *http.Client
}

// NewManager creates an embedded Mihomo core manager.
func NewManager(store *config.Store) *Manager {
	tr := &http.Transport{
		Proxy:               nil, // Never proxy loopback controller requests
		MaxIdleConnsPerHost: 12,
		DialContext:         (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
	}
	return &Manager{
		store:         store,
		delays:        make(map[string]int, 128),
		serverToNodes: make(map[string][]string, 128),
		httpClient:    &http.Client{Transport: tr},
	}
}

// EnsureBinary locates a bundled mihomo.exe or extracts the embedded gzip binary into <dataDir>/bin/.
func (m *Manager) EnsureBinary() (string, error) {
	if exe, err := os.Executable(); err == nil {
		bundled := filepath.Join(filepath.Dir(exe), "bin", "mihomo.exe")
		if st, serr := os.Stat(bundled); serr == nil && st.Size() > 1024*1024 {
			return bundled, nil
		}
	}

	binDir := filepath.Join(m.store.DataDir(), "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(binDir, embeddedCoreTag)
	if st, err := os.Stat(target); err == nil && st.Size() > 10*1024*1024 {
		return target, nil
	}

	if len(embeddedMihomoGZ) == 0 {
		return "", errors.New("内置 Mihomo 内核资源为空")
	}

	zr, err := gzip.NewReader(bytes.NewReader(embeddedMihomoGZ))
	if err != nil {
		return "", fmt.Errorf("解压内置内核失败: %w", err)
	}
	defer zr.Close()

	tmp := target + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, zr); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	_ = f.Close()

	if err := os.Rename(tmp, target); err != nil {
		// If another instance already extracted it, accept existing target
		if st, serr := os.Stat(target); serr == nil && st.Size() > 10*1024*1024 {
			_ = os.Remove(tmp)
			return target, nil
		}
		return "", err
	}
	return target, nil
}

// IsInfoNodeName detects airport quota/expiry/notice pseudo-nodes.
func IsInfoNodeName(name string) bool {
	for _, kw := range infoNodeKeywords {
		if strings.Contains(name, kw) {
			return true
		}
	}
	return false
}

// IsAIRegionSuitable checks whether a node name avoids HK/MO/CN/RU regions unsupported by Google Gemini / Antigravity.
func IsAIRegionSuitable(name string) bool {
	if IsInfoNodeName(name) {
		return false
	}
	upper := strings.ToUpper(name)
	for _, kw := range nonAIRegionKeywords {
		kwUp := strings.ToUpper(kw)
		if len(kwUp) <= 2 {
			// For 2-letter codes like HK/CN/MO/RU, require non-letter boundary or flag emoji
			if containsCodeToken(upper, kwUp) {
				return false
			}
		} else if strings.Contains(upper, kwUp) {
			return false
		}
	}
	if strings.Contains(name, "🇭🇰") || strings.Contains(name, "🇲🇴") || strings.Contains(name, "🇨🇳") || strings.Contains(name, "🇷🇺") {
		return false
	}
	return true
}

func containsCodeToken(upper, code string) bool {
	idx := 0
	for {
		pos := strings.Index(upper[idx:], code)
		if pos < 0 {
			return false
		}
		abs := idx + pos
		beforeOK := abs == 0 || !isASCIILetter(upper[abs-1])
		afterPos := abs + len(code)
		afterOK := afterPos >= len(upper) || !isASCIILetter(upper[afterPos])
		if beforeOK && afterOK {
			return true
		}
		idx = abs + 1
	}
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isInvalidProxyServer(p map[string]any) bool {
	name, _ := p["name"].(string)
	server, _ := p["server"].(string)
	port := 0
	switch v := p["port"].(type) {
	case int:
		port = v
	case float64:
		port = int(v)
	case string:
		port, _ = strconv.Atoi(v)
	}
	s := strings.TrimSpace(strings.ToLower(server))
	if s == "" || s == "127.0.0.1" || s == "0.0.0.0" || s == "localhost" || port <= 1 {
		return true
	}
	return IsInfoNodeName(name)
}

// GenerateRuntimeConfig writes <runtimeDir>/mihomo.yaml with TUN disabled, process-scan disabled, and anti-pollution DoH.
func (m *Manager) GenerateRuntimeConfig(cfg config.Config) (string, int, error) {
	if cfg.ActiveSubID == "" {
		return "", 0, errors.New("请先导入订阅链接或节点配置")
	}
	subPath := m.store.SubFilePath(cfg.ActiveSubID)
	proxies, err := sub.LoadNormalizedProxies(subPath)
	if err != nil {
		return "", 0, fmt.Errorf("读取当前订阅节点失败: %w", err)
	}
	if len(proxies) == 0 {
		return "", 0, errors.New("当前订阅内没有可用节点")
	}

	allNames := make([]string, 0, len(proxies))
	validNames := make([]string, 0, len(proxies))
	aiNames := make([]string, 0, len(proxies))
	bannerNames := make([]string, 0, 4)
	srvMap := make(map[string][]string, len(proxies))

	for _, p := range proxies {
		n, _ := p["name"].(string)
		if n == "" {
			continue
		}
		allNames = append(allNames, n)
		if isInvalidProxyServer(p) {
			bannerNames = append(bannerNames, n)
			continue
		}
		if key := proxyServerKey(p); key != "" {
			srvMap[key] = append(srvMap[key], n)
		}
		validNames = append(validNames, n)
		if IsAIRegionSuitable(n) {
			aiNames = append(aiNames, n)
		}
	}
	m.serverToNodes = srvMap
	if len(validNames) == 0 {
		validNames = allNames
		bannerNames = nil
	}
	if len(aiNames) == 0 {
		aiNames = validNames
	}

	selectCandidates := make([]string, 0, 2+len(validNames)+len(bannerNames))
	selectCandidates = append(selectCandidates, GroupAIAuto, GroupAuto)
	selectCandidates = append(selectCandidates, validNames...)
	selectCandidates = append(selectCandidates, bannerNames...)

	proxyGroups := []map[string]any{
		{
			"name":    GroupSelect,
			"type":    "select",
			"proxies": selectCandidates,
		},
		{
			"name":      GroupAIAuto,
			"type":      "url-test",
			"proxies":   aiNames,
			"url":       "https://www.gstatic.com/generate_204",
			"interval":  240,
			"tolerance": 45,
		},
		{
			"name":      GroupAuto,
			"type":      "url-test",
			"proxies":   validNames,
			"url":       "https://www.gstatic.com/generate_204",
			"interval":  240,
			"tolerance": 45,
		},
	}

	ctrlPort := pickAvailablePort(cfg.ControllerPort, 19090)
	proxyDoH := []string{
		"https://8.8.8.8/dns-query#" + GroupSelect,
		"https://1.1.1.1/dns-query#" + GroupSelect,
	}
	nsPolicy := make(map[string][]string, len(overseasDNSDomains)+4)
	for _, d := range overseasDNSDomains {
		nsPolicy["+."+d] = proxyDoH
	}
	nsPolicy["+.googleapis.cn"] = []string{"https://dns.alidns.com/dns-query"}

	doc := map[string]any{
		"mixed-port":          cfg.BuiltinMixedPort,
		"allow-lan":           false,
		"bind-address":        "127.0.0.1",
		"mode":                "rule",
		"log-level":           "warning",
		"ipv6":                false,
		"geodata-mode":        false,
		"find-process-mode":   "off", // Zero CPU process scanning inside Mihomo; FlowGate handles per-app split!
		"tcp-concurrent":      true,
		"unified-delay":       true,
		"keep-alive-interval": 30,
		"external-controller": fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		"secret":              cfg.ControllerSecret,
		"tun": map[string]any{
			"enable": false, // Explicitly disable TUN
		},
		"profile": map[string]any{
			"store-selected": true,
			"store-fake-ip":  false,
		},
		"dns": map[string]any{
			"enable":          true,
			"ipv6":            false,
			"enhanced-mode":   "redir-host",
			"cache-algorithm": "arc",
			"default-nameserver": []string{
				"223.5.5.5",
				"119.29.29.29",
			},
			"proxy-server-nameserver": []string{
				"223.5.5.5",
				"119.29.29.29",
			},
			"nameserver": []string{
				"https://dns.alidns.com/dns-query",
				"https://doh.pub/dns-query",
			},
			"nameserver-policy": nsPolicy,
		},
		"proxies":      proxies,
		"proxy-groups": proxyGroups,
		"rules": []string{
			"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
			"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
			"MATCH," + GroupSelect,
		},
	}

	out, err := yaml.Marshal(doc)
	if err != nil {
		return "", 0, err
	}

	cfgPath := filepath.Join(m.store.RuntimeDir(), "mihomo.yaml")
	tmp := cfgPath + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return "", 0, err
	}
	if err := os.Rename(tmp, cfgPath); err != nil {
		return "", 0, err
	}
	return cfgPath, ctrlPort, nil
}

func pickAvailablePort(preferred, fallback int) int {
	for _, p := range []int{preferred, fallback, 19091, 19092, 29090} {
		if p <= 0 {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			_ = ln.Close()
			return p
		}
	}
	return preferred
}

// StartOrReload starts (or restarts with fresh subscription config) the embedded Mihomo core.
func (m *Manager) StartOrReload() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg := m.store.Get()
	if cfg.UpstreamMode != config.UpstreamBuiltin {
		m.stopLocked()
		return nil
	}
	if cfg.ActiveSubID == "" {
		m.stopLocked()
		m.lastErr = ""
		return nil
	}

	binPath, err := m.EnsureBinary()
	if err != nil {
		m.lastErr = err.Error()
		return err
	}

	m.stopLocked()

	cfgPath, ctrlPort, err := m.GenerateRuntimeConfig(cfg)
	if err != nil {
		m.lastErr = err.Error()
		return err
	}

	logPath := filepath.Join(m.store.RuntimeDir(), "mihomo.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		m.lastErr = err.Error()
		return err
	}

	cmd := exec.Command(binPath, "-d", m.store.RuntimeDir(), "-f", cfgPath)
	configureChildCmd(cmd)
	cmd.Env = append(os.Environ(), "GOGC=60", "GOMEMLIMIT=96MiB", "SAFE_PATHS="+m.store.DataDir())
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		m.lastErr = fmt.Sprintf("启动内置内核失败: %v", err)
		return errors.New(m.lastErr)
	}
	_ = logFile.Close()
	bindChildToKillOnCloseJob(cmd.Process)

	m.cmd = cmd
	m.activePort = cfg.BuiltinMixedPort
	m.ctrlPort = ctrlPort
	m.ctrlSecret = cfg.ControllerSecret

	exited := make(chan struct{})
	go func(c *exec.Cmd) {
		_ = c.Wait()
		close(exited)
	}(cmd)

	// Wait up to 5 seconds for both MixedPort and Controller API to respond
	deadline := time.Now().Add(5 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			m.running = false
			m.cmd = nil
			logTail := readTail(logPath, 512)
			m.lastErr = "内置内核启动异常退出: " + logTail
			return errors.New(m.lastErr)
		default:
		}
		if isPortOpen(m.activePort) && m.apiAliveLocked() {
			ready = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if !ready {
		m.stopLocked()
		m.lastErr = "内置内核监听端口启动超时"
		return errors.New(m.lastErr)
	}

	m.running = true
	m.lastErr = ""
	m.lastFetch = time.Time{}
	m.applySelectedNodeLocked(cfg.SelectedNode)
	return nil
}

func readTail(path string, maxBytes int) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return "无日志输出"
	}
	if len(b) > maxBytes {
		b = b[len(b)-maxBytes:]
	}
	return strings.TrimSpace(string(b))
}

func isPortOpen(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 180*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// Stop terminates the embedded Mihomo process cleanly.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *Manager) stopLocked() {
	m.running = false
	m.lastFetch = time.Time{}
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
		m.cmd = nil
	}
}

func (m *Manager) apiAliveLocked() bool {
	_, code, err := m.ctrlReq(m.ctrlPort, m.ctrlSecret, http.MethodGet, "/version", nil, 1200*time.Millisecond)
	return err == nil && code == 200
}

func (m *Manager) ctrlReq(port int, secret, method, path string, body []byte, timeout time.Duration) ([]byte, int, error) {
	if port <= 0 {
		return nil, 0, errors.New("controller not active")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), r)
	if err != nil {
		return nil, 0, err
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	return data, resp.StatusCode, err
}

func (m *Manager) applySelectedNodeLocked(want string) {
	want = strings.TrimSpace(want)
	if want == "" || IsInfoNodeName(want) {
		want = GroupAIAuto
	}
	payload, _ := json.Marshal(map[string]string{"name": want})
	_, code, err := m.ctrlReq(m.ctrlPort, m.ctrlSecret, http.MethodPut, "/proxies/"+url.PathEscape(GroupSelect), payload, 2500*time.Millisecond)
	if err != nil || code >= 300 {
		// Fallback to GroupAIAuto if the previously saved node name no longer exists in the subscription
		fb, _ := json.Marshal(map[string]string{"name": GroupAIAuto})
		_, _, _ = m.ctrlReq(m.ctrlPort, m.ctrlSecret, http.MethodPut, "/proxies/"+url.PathEscape(GroupSelect), fb, 2500*time.Millisecond)
	}
}

// SelectNode switches the active node or auto-group ("AI 地区优选", "自动选择", or specific node name).
func (m *Manager) SelectNode(nodeName string) error {
	m.mu.Lock()
	running := m.running
	port := m.ctrlPort
	secret := m.ctrlSecret
	m.mu.Unlock()

	_, err := m.store.Update(func(c *config.Config) {
		c.SelectedNode = nodeName
	})
	if err != nil {
		return err
	}
	if !running {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"name": nodeName})
	_, code, rerr := m.ctrlReq(port, secret, http.MethodPut, "/proxies/"+url.PathEscape(GroupSelect), payload, 3*time.Second)
	if rerr != nil {
		return rerr
	}
	if code >= 300 {
		return fmt.Errorf("切换节点失败 (HTTP %d)", code)
	}
	_, _, _ = m.ctrlReq(port, secret, http.MethodDelete, "/connections", nil, 1500*time.Millisecond)
	m.mu.Lock()
	m.lastFetch = time.Time{}
	m.mu.Unlock()
	return nil
}

type ctrlProxyEntry struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	All     []string `json:"all"`
	History []struct {
		Delay int `json:"delay"`
	} `json:"history"`
}

// GetState queries live node state and cached latencies from the embedded Mihomo core (cached for 3.5s during ticks).
func (m *Manager) GetState() CoreState {
	return m.getStateInternal(false)
}

// GetStateFresh bypasses the short controller cache after user mutations.
func (m *Manager) GetStateFresh() CoreState {
	return m.getStateInternal(true)
}

func (m *Manager) getStateInternal(force bool) CoreState {
	cfg := m.store.Get()
	m.mu.Lock()
	running := m.running
	port := m.ctrlPort
	secret := m.ctrlSecret
	testing := m.testing
	lastErr := m.lastErr
	if running && !force && !testing && time.Since(m.lastFetch) < 3500*time.Millisecond && len(m.cachedState.Nodes) > 0 {
		snap := m.cachedState
		snap.Testing = testing
		snap.LastError = lastErr
		m.mu.Unlock()
		return snap
	}
	delaysCopy := make(map[string]int, len(m.delays))
	for k, v := range m.delays {
		delaysCopy[k] = v
	}
	m.mu.Unlock()

	st := CoreState{
		Running:      running,
		Version:      "Mihomo v1.19.36",
		MixedPort:    cfg.BuiltinMixedPort,
		SelectedMode: cfg.SelectedNode,
		Testing:      testing,
		LastError:    lastErr,
		Nodes:        []NodeItem{},
	}
	if !running {
		return st
	}

	data, code, err := m.ctrlReq(port, secret, http.MethodGet, "/proxies", nil, 2200*time.Millisecond)
	if err != nil || code != 200 {
		return st
	}
	var wrap struct {
		Proxies map[string]ctrlProxyEntry `json:"proxies"`
	}
	if json.Unmarshal(data, &wrap) != nil {
		return st
	}

	selGrp, ok := wrap.Proxies[GroupSelect]
	if !ok {
		return st
	}
	st.SelectedMode = selGrp.Now
	leaf := selGrp.Now
	for hop := 0; hop < 3; hop++ {
		if g, exists := wrap.Proxies[leaf]; exists && g.Now != "" {
			leaf = g.Now
		} else {
			break
		}
	}
	st.ActiveNode = leaf

	for _, name := range selGrp.All {
		if name == GroupAIAuto || name == GroupAuto || name == "DIRECT" || name == "REJECT" {
			continue
		}
		p := wrap.Proxies[name]
		d := delaysCopy[name]
		if d <= 0 && len(p.History) > 0 {
			d = p.History[len(p.History)-1].Delay
		}
		if name == leaf && d > 0 {
			st.ActiveDelay = d
		}
		st.Nodes = append(st.Nodes, NodeItem{
			Name:       name,
			Type:       strings.ToUpper(p.Type),
			Delay:      d,
			Current:    name == leaf,
			AIRegionOK: IsAIRegionSuitable(name),
			IsBanner:   IsInfoNodeName(name),
		})
	}
	m.mu.Lock()
	m.cachedState = st
	m.lastFetch = time.Now()
	m.mu.Unlock()
	return st
}

// TestSingleNode measures latency for one node via Mihomo's non-disruptive delay endpoint.
func (m *Manager) TestSingleNode(nodeName string) (int, error) {
	m.mu.Lock()
	running := m.running
	port := m.ctrlPort
	secret := m.ctrlSecret
	m.mu.Unlock()

	if !running {
		return 0, errors.New("内置内核尚未启动")
	}

	d, err := m.measureDelay(port, secret, nodeName, 3500)
	if err == nil && d > 0 {
		m.mu.Lock()
		m.delays[nodeName] = d
		m.lastFetch = time.Time{}
		m.mu.Unlock()
	}
	return d, err
}

// TestAllNodes runs concurrent staggered latency probes across all non-banner nodes.
func (m *Manager) TestAllNodes(onProgress func()) error {
	st := m.GetState()
	if !st.Running {
		return errors.New("内置内核尚未启动，请先导入订阅")
	}

	m.mu.Lock()
	if m.testing {
		m.mu.Unlock()
		return nil
	}
	m.testing = true
	port := m.ctrlPort
	secret := m.ctrlSecret
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.testing = false
		m.lastFetch = time.Time{}
		m.mu.Unlock()
		if onProgress != nil {
			onProgress()
		}
	}()

	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	for idx, n := range st.Nodes {
		if n.IsBanner {
			continue
		}
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			time.Sleep(time.Duration(i%10) * 35 * time.Millisecond)
			sem <- struct{}{}
			defer func() { <-sem }()

			d, err := m.measureDelay(port, secret, name, 3200)
			m.mu.Lock()
			if err == nil && d > 0 {
				m.delays[name] = d
			} else {
				m.delays[name] = -1 // -1 denotes timeout
			}
			m.mu.Unlock()
			if onProgress != nil && i%4 == 0 {
				onProgress()
			}
		}(idx, n.Name)
	}
	wg.Wait()
	return nil
}

func (m *Manager) measureDelay(port int, secret, nodeName string, timeoutMs int) (int, error) {
	q := url.Values{}
	q.Set("url", "https://www.gstatic.com/generate_204")
	q.Set("timeout", strconv.Itoa(timeoutMs))
	path := fmt.Sprintf("/proxies/%s/delay?%s", url.PathEscape(nodeName), q.Encode())
	data, code, err := m.ctrlReq(port, secret, http.MethodGet, path, nil, time.Duration(timeoutMs+1200)*time.Millisecond)
	if err != nil || code != 200 {
		return 0, errors.New("超时")
	}
	var res struct {
		Delay int `json:"delay"`
	}
	if json.Unmarshal(data, &res) != nil || res.Delay <= 0 {
		return 0, errors.New("超时")
	}
	return res.Delay, nil
}
