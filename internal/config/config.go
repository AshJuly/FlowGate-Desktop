package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const CurrentSchemaVersion = 3

// Action constants for routing decisions.
const (
	ActionProxy  = "proxy"
	ActionDirect = "direct"
	ActionBlock  = "block"
)

// Intercept modes (honest naming: System Proxy vs System Proxy + WinDivert QUIC block).
const (
	ModeSysProxy = "sysproxy" // Windows System Proxy (+ optional HTTP_PROXY env sync)
	ModeHybrid   = "hybrid"   // Windows System Proxy + WinDivert UDP 443 QUIC block (requires WinDivert DLL & Admin)
)

// Upstream modes.
const (
	UpstreamBuiltin  = "builtin"
	UpstreamExternal = "external"
)

// App routing modes.
const (
	AppModeAll    = "all"    // 整个应用走代理（全局直连豁免名单除外）
	AppModeScoped = "scoped" // 仅指定域名走代理（其余直连）或按子规则处理
)

// Theme constants.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Connection decision log modes.
const (
	ConnLogManaged = "managed" // 仅记录已配置分流规则的应用（默认）
	ConnLogAll     = "all"     // 记录全部经过本地代理的应用连接
	ConnLogOff     = "off"     // 关闭连接明细日志（仅记事件与告警/错误）
)

// SubItem represents an imported airport subscription or local node profile.
type SubItem struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	URL           string `json:"url"`
	UpdatedAt     string `json:"updatedAt"`
	UpdatedUnix   int64  `json:"updatedUnix"`
	NodeCount     int    `json:"nodeCount"`
	UploadBytes   int64  `json:"uploadBytes"`
	DownloadBytes int64  `json:"downloadBytes"`
	TotalBytes    int64  `json:"totalBytes"`
	ExpireUnix    int64  `json:"expireUnix"`
	LastError     string `json:"lastError,omitempty"`
}

// SubRule defines a domain-scoped rule within an application profile.
type SubRule struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
	Action  string   `json:"action"`
}

// AppRule defines per-application routing behavior.
type AppRule struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Subtitle        string    `json:"subtitle"`
	Executables     []string  `json:"executables"`
	ExecutablePaths []string  `json:"executablePaths,omitempty"`
	IconDataURL     string    `json:"iconDataUrl,omitempty"`
	Accent          string    `json:"accent"`
	Enabled         bool      `json:"enabled"`
	Pinned          bool      `json:"pinned"`
	Mode            string    `json:"mode"`
	FallbackAction  string    `json:"fallbackAction"`
	SubRules        []SubRule `json:"subRules"`
}

// Config stores FlowGate Desktop persistent configuration.
type Config struct {
	SchemaVersion     int       `json:"schemaVersion"`
	Theme             string    `json:"theme"` // "system" | "light" | "dark"
	Enabled           bool      `json:"enabled"`
	ListenPort        int       `json:"listenPort"`
	UpstreamMode      string    `json:"upstreamMode"`
	BuiltinMixedPort  int       `json:"builtinMixedPort"`
	ControllerPort    int       `json:"controllerPort"`
	ControllerSecret  string    `json:"controllerSecret"`
	SelectedNode      string    `json:"selectedNode"`
	AutoSwitchOnFail  *bool     `json:"autoSwitchOnFail,omitempty"`
	ConnLogMode       string    `json:"connLogMode,omitempty"`
	DisableChromeQUIC bool      `json:"disableChromeQuic,omitempty"`
	ActiveSubID       string    `json:"activeSubId"`
	SubRefreshHours   int       `json:"subRefreshHours"` // 0 = off, default 24
	Subs              []SubItem `json:"subs"`
	UpstreamAddr      string    `json:"upstreamAddr"`
	InterceptMode     string    `json:"interceptMode"`
	BlockQUIC         bool      `json:"blockQuic"`
	FollowProcessTree bool      `json:"followProcessTree"`
	AutoStart         bool      `json:"autoStart"`
	SyncUserProxyEnv  bool      `json:"syncUserProxyEnv"`
	BypassLAN         bool      `json:"bypassLan"`
	DirectDomains     []string  `json:"directDomains"`
	Apps              []AppRule `json:"apps"`
}

// EffectiveUpstreamAddr returns the active upstream proxy host:port based on UpstreamMode.
func (c Config) EffectiveUpstreamAddr() string {
	if c.UpstreamMode == UpstreamExternal {
		addr := strings.TrimSpace(c.UpstreamAddr)
		if addr != "" {
			return addr
		}
		return "127.0.0.1:7890"
	}
	port := c.BuiltinMixedPort
	if port <= 0 || port > 65535 {
		port = 17890
	}
	return fmt.Sprintf("127.0.0.1:%d", port)
}

// AutoSwitchEnabled reports whether node-failure automatic failover is enabled.
// Fresh installs and upgraded configs without an explicit false default to true.
func (c Config) AutoSwitchEnabled() bool {
	return c.AutoSwitchOnFail == nil || *c.AutoSwitchOnFail
}

// BoolPtr allocates a bool pointer for optional-default config fields.
func BoolPtr(v bool) *bool {
	return &v
}

// SanitizedForFrontend returns a copy of Config with internal secrets omitted.
func (c Config) SanitizedForFrontend() Config {
	out := cloneConfig(c)
	out.ControllerSecret = ""
	return out
}

// Store provides thread-safe access, external-edit detection, and atomic persistence for Config.
type Store struct {
	mu               sync.RWMutex
	dataDir          string
	portable         bool
	path             string
	loadWarning      string
	migrationNotice  string
	cfg              Config
	lastDiskHash     [32]byte
	lastDiskMod      time.Time
	lastDiskSize     int64
	hasDiskSnap      bool
	externalReloadFn func(reason string, cfg Config)
}

// ResolveDataDir determines whether FlowGate is running in Portable mode (portable.flag or ./data/ next to exe)
// or Installed mode (%APPDATA%\FlowGate).
func ResolveDataDir() (dataDir string, portable bool, err error) {
	if exe, eerr := os.Executable(); eerr == nil {
		exeDir := filepath.Dir(exe)
		flagFile := filepath.Join(exeDir, "portable.flag")
		localDataCfg := filepath.Join(exeDir, "data", "desktop-config.json")
		if fileExists(flagFile) || fileExists(localDataCfg) {
			d := filepath.Join(exeDir, "data")
			if merr := os.MkdirAll(d, 0o755); merr == nil {
				return d, true, nil
			}
		}
	}

	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", false, errors.New("unable to determine user config directory")
		}
		dir = filepath.Join(home, ".flowgate")
	} else {
		dir = filepath.Join(dir, "FlowGate")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}
	return dir, false, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "flowgate-local-secret"
	}
	return hex.EncodeToString(b)
}

// DefaultConfig returns standalone defaults for Windows using the built-in Mihomo subscription engine.
func DefaultConfig(detectedExternal string) Config {
	ext := strings.TrimSpace(detectedExternal)
	if ext == "" {
		ext = "127.0.0.1:7890"
	}
	return Config{
		SchemaVersion:     CurrentSchemaVersion,
		Theme:             ThemeSystem,
		Enabled:           false,
		ListenPort:        17897,
		UpstreamMode:      UpstreamBuiltin,
		BuiltinMixedPort:  17890,
		ControllerPort:    19090,
		ControllerSecret:  randomHex(12),
		SelectedNode:      "AI 地区优选",
		AutoSwitchOnFail:  BoolPtr(true),
		ConnLogMode:       ConnLogManaged,
		DisableChromeQUIC: false,
		ActiveSubID:       "",
		SubRefreshHours:   24,
		Subs:              []SubItem{},
		UpstreamAddr:      ext,
		InterceptMode:     ModeSysProxy,
		BlockQUIC:         false,
		FollowProcessTree: true,
		AutoStart:         false,
		SyncUserProxyEnv:  true,
		BypassLAN:         true,
		// NOTE: Domestic .com/.net exemptions for fresh installs only (existing user configs are never overwritten).
		// Global office.com / substrate.office.com are intentionally NOT listed here: China 21Vianet tenants use *.cn
		// (already covered by "cn"), while global M365/Copilot endpoints should remain governed by per-app proxy rules.
		DirectDomains: []string{
			"localhost",
			"127.0.0.1",
			"local",
			"cn",
			"baidu.com",
			"bdstatic.com",
			"bcebos.com",
			"qq.com",
			"weixin.qq.com",
			"wechat.com",
			"gtimg.com",
			"myqcloud.com",
			"bilibili.com",
			"hdslb.com",
			"bilivideo.com",
			"douyin.com",
			"bytedance.com",
			"byteimg.com",
			"toutiao.com",
			"larkoffice.com",
			"aliyun.com",
			"alicdn.com",
			"aliyuncs.com",
			"taobao.com",
			"tmall.com",
			"alipay.com",
			"dingtalk.com",
			"jd.com",
			"360buyimg.com",
			"163.com",
			"126.com",
			"netease.com",
			"126.net",
			"weibo.com",
			"sina.com",
			"zhihu.com",
			"zhimg.com",
			"xiaohongshu.com",
			"xhscdn.com",
			"meituan.com",
			"dianping.com",
			"pinduoduo.com",
			"yangkeduo.com",
			"mi.com",
			"xiaomi.com",
			"huawei.com",
			"huaweicloud.com",
			"kuaishou.com",
			"iqiyi.com",
			"youku.com",
			"mgtv.com",
			"douban.com",
			"csdn.net",
			"cnblogs.com",
			"gitee.com",
			"oschina.net",
			"wps.com",
			"ctrip.com",
			"amap.com",
			"autonavi.com",
			"deepseek.com",
			"baichuan-ai.com",
			"volces.com",
			"msftconnecttest.com",
			"msftncsi.com",
		},
		Apps: DefaultPresets(),
	}
}

// DefaultPresets provides built-in profiles for Antigravity, Codex/CLI, and Chrome (per-domain proxy by default).
func DefaultPresets() []AppRule {
	return []AppRule{
		{
			ID:       "antigravity",
			Name:     "Antigravity",
			Subtitle: "主进程、Language Server 子进程与 Google 模型接口走代理",
			Executables: []string{
				"Antigravity.exe",
				"language_server_windows_x64.exe",
				"agy.exe",
			},
			Accent:         "#1D4ED8",
			Enabled:        true,
			Pinned:         false,
			Mode:           AppModeAll,
			FallbackAction: ActionProxy,
			SubRules:       []SubRule{},
		},
		{
			ID:       "codex",
			Name:     "Codex & AI CLI",
			Subtitle: "仅指定域名走代理（其余直连）",
			Executables: []string{
				"codex.exe",
				"claude.exe",
				"gemini.exe",
			},
			Accent:         "#0F766E",
			Enabled:        true,
			Pinned:         false,
			Mode:           AppModeScoped,
			FallbackAction: ActionDirect,
			SubRules: []SubRule{
				{
					ID:   "codex-official",
					Name: "官方模型接口",
					Domains: []string{
						"openai.com",
						"chatgpt.com",
						"oaistatic.com",
						"oaiusercontent.com",
						"anthropic.com",
						"claude.ai",
						"googleapis.com",
					},
					Action: ActionProxy,
				},
				{
					ID:   "codex-3p",
					Name: "第三方 API 网关",
					Domains: []string{
						"openrouter.ai",
						"together.xyz",
						"groq.com",
						"fireworks.ai",
						"githubcopilot.com",
					},
					Action: ActionProxy,
				},
			},
		},
		{
			ID:       "chrome",
			Name:     "Google Chrome",
			Subtitle: "仅指定域名走代理（其余直连）",
			Executables: []string{
				"chrome.exe",
			},
			Accent:         "#B45309",
			Enabled:        true,
			Pinned:         false,
			Mode:           AppModeScoped,
			FallbackAction: ActionDirect,
			SubRules: []SubRule{
				{
					ID:   "chrome-google",
					Name: "Google 与 YouTube",
					// Note: gemini.google.com is covered by "google.com"; ai.google.dev is covered by "google.dev".
					// googleapis.cn is intentionally excluded (kept direct) because it is Google's mainland China mirror
					// resolved via AliDNS; proxying it overseas would hairpin China-hosted assets.
					Domains: []string{
						"google.com",
						"google.com.hk",
						"google.cn",
						"googleapis.com",
						"gstatic.com",
						"googleusercontent.com",
						"gvt1.com",
						"gvt2.com",
						"ggpht.com",
						"google.dev",
						"youtube.com",
						"youtu.be",
						"googlevideo.com",
						"ytimg.com",
					},
					Action: ActionProxy,
				},
				{
					ID:   "chrome-dev",
					Name: "GitHub 与开发资源",
					Domains: []string{
						"github.com",
						"githubusercontent.com",
						"githubassets.com",
						"github.io",
						"githubcopilot.com",
						"scriptcat.org",
						"stackoverflow.com",
						"npmjs.org",
						"docker.com",
					},
					Action: ActionProxy,
				},
				{
					ID:   "chrome-ai",
					Name: "AI 网站",
					Domains: []string{
						"openai.com",
						"chatgpt.com",
						"oaistatic.com",
						"anthropic.com",
						"claude.ai",
						"huggingface.co",
						"copilot.microsoft.com",
						"login.microsoftonline.com",
					},
					Action: ActionProxy,
				},
				{
					ID:   "chrome-social",
					Name: "社交与国际资讯",
					Domains: []string{
						"x.com",
						"twitter.com",
						"twimg.com",
						"t.co",
						"telegram.org",
						"t.me",
						"discord.com",
						"reddit.com",
						"wikipedia.org",
					},
					Action: ActionProxy,
				},
			},
		},
	}
}

// NewMemoryStore creates a non-nil fallback Store initialized with defaults when disk initialization fails.
func NewMemoryStore(path string, detectedExternal string) *Store {
	return &Store{
		dataDir: filepath.Dir(path),
		path:    path,
		cfg:     DefaultConfig(detectedExternal),
	}
}

// LoadOrInit loads configuration from disk, backs up corrupted files to .bak instead of silently clobbering,
// and migrates v1 schemas without silently changing existing users' Chrome policies.
func LoadOrInit(customPath string, detectedExternal string) (*Store, error) {
	var dataDir string
	var portable bool
	var path string

	if customPath != "" {
		path = customPath
		dataDir = filepath.Dir(customPath)
		_ = os.MkdirAll(dataDir, 0o755)
	} else {
		var err error
		dataDir, portable, err = ResolveDataDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(dataDir, "desktop-config.json")
	}

	s := &Store{
		dataDir:  dataDir,
		portable: portable,
		path:     path,
		cfg:      DefaultConfig(detectedExternal),
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			_ = s.saveLocked()
			return s, nil
		}
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}

	var loaded Config
	if uerr := json.Unmarshal(raw, &loaded); uerr != nil {
		// P2-9: Back up corrupted config file with timestamp before initializing defaults
		bakName := fmt.Sprintf("%s.corrupt-%s.bak", path, time.Now().Format("20060102-150405"))
		_ = os.WriteFile(bakName, raw, 0o600)
		s.loadWarning = fmt.Sprintf("检测到配置文件损坏，原文件已备份为 %s，当前已使用默认配置启动。", filepath.Base(bakName))
		_ = s.saveLocked()
		return s, nil
	}

	migrated, migNotice := migrateLoadedConfig(&loaded, detectedExternal)
	s.cfg = loaded
	s.migrationNotice = migNotice
	s.recordDiskSnapLocked(raw)
	if migrated {
		_ = s.saveLocked()
	}
	return s, nil
}

// migrateLoadedConfig upgrades older config schemas (<3) to schema v3 once:
//   - P0-1: Legacy v1/v2 configs wrote explicit "autoSwitchOnFail": false via old normalizeConfig;
//     both nil and false on schema < 3 are upgraded to true once with a visible user notice.
//     From schema >= 3 onward, explicit false is strictly respected.
//   - P1-2: Backfills newly added Copilot/ScriptCat/Microsoft login domains into existing Chrome
//     preset sub-rules (chrome-dev / chrome-ai) once without overwriting user rules or actions.
func migrateLoadedConfig(c *Config, detectedExternal string) (bool, string) {
	migrated := false
	var notices []string
	if c.SchemaVersion < CurrentSchemaVersion {
		// Schema v1 had no SubRefreshHours field; default to 24h on migration from v1
		if c.SchemaVersion == 0 && c.SubRefreshHours == 0 {
			c.SubRefreshHours = 24
		}
		if c.AutoSwitchOnFail == nil || !*c.AutoSwitchOnFail {
			c.AutoSwitchOnFail = BoolPtr(true)
			notices = append(notices, "已为你开启节点故障自动切换（可在 设置 → 故障自愈 中关闭）")
		}
		if added := backfillLegacyChromeDomains(c); len(added) > 0 {
			notices = append(notices, fmt.Sprintf("已为 Chrome 预设子规则补齐域名：%s", strings.Join(added, "、")))
		}
		c.SchemaVersion = CurrentSchemaVersion
		migrated = true
	}
	normalizeConfig(c, detectedExternal)
	return migrated, strings.Join(notices, "；")
}

func backfillLegacyChromeDomains(c *Config) []string {
	var chrome *AppRule
	for i := range c.Apps {
		if c.Apps[i].ID == "chrome" {
			chrome = &c.Apps[i]
			break
		}
	}
	if chrome == nil || len(chrome.SubRules) == 0 {
		return nil
	}

	existing := make(map[string]struct{}, 64)
	for _, sr := range chrome.SubRules {
		for _, d := range sr.Domains {
			low := strings.ToLower(strings.TrimSpace(d))
			if low != "" {
				existing[low] = struct{}{}
			}
		}
	}

	backfillBySubRule := map[string][]string{
		"chrome-dev": {"githubcopilot.com", "scriptcat.org"},
		"chrome-ai":  {"copilot.microsoft.com", "login.microsoftonline.com"},
	}

	var added []string
	for i := range chrome.SubRules {
		targets, ok := backfillBySubRule[chrome.SubRules[i].ID]
		if !ok {
			continue
		}
		for _, dom := range targets {
			low := strings.ToLower(dom)
			if _, exists := existing[low]; exists {
				continue
			}
			chrome.SubRules[i].Domains = append(chrome.SubRules[i].Domains, dom)
			existing[low] = struct{}{}
			added = append(added, dom)
		}
	}
	return added
}

func normalizeConfig(c *Config, detectedExternal string) {
	if c.SchemaVersion <= 0 {
		c.SchemaVersion = CurrentSchemaVersion
	}
	switch c.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		c.Theme = ThemeSystem
	}
	if c.ListenPort <= 0 || c.ListenPort > 65535 {
		c.ListenPort = 17897
	}
	if c.UpstreamMode != UpstreamBuiltin && c.UpstreamMode != UpstreamExternal {
		c.UpstreamMode = UpstreamBuiltin
	}
	if c.BuiltinMixedPort <= 0 || c.BuiltinMixedPort > 65535 || c.BuiltinMixedPort == c.ListenPort {
		c.BuiltinMixedPort = 17890
	}
	if c.ControllerPort <= 0 || c.ControllerPort > 65535 {
		c.ControllerPort = 19090
	}
	if strings.TrimSpace(c.ControllerSecret) == "" {
		c.ControllerSecret = randomHex(12)
	}
	if strings.TrimSpace(c.SelectedNode) == "" {
		c.SelectedNode = "AI 地区优选"
	}
	// Fresh installs and configs missing autoSwitchOnFail default to true; explicit false is preserved.
	if c.AutoSwitchOnFail == nil {
		c.AutoSwitchOnFail = BoolPtr(true)
	}
	switch c.ConnLogMode {
	case ConnLogManaged, ConnLogAll, ConnLogOff:
	default:
		c.ConnLogMode = ConnLogManaged
	}
	if c.SubRefreshHours < 0 {
		c.SubRefreshHours = 24
	}
	if c.Subs == nil {
		c.Subs = []SubItem{}
	}
	c.UpstreamAddr = strings.TrimSpace(c.UpstreamAddr)
	if c.UpstreamAddr == "" {
		if detectedExternal != "" {
			c.UpstreamAddr = detectedExternal
		} else {
			c.UpstreamAddr = "127.0.0.1:7890"
		}
	}
	// P0-1: Migrate removed fake "divert" mode cleanly to "hybrid" (System Proxy + QUIC block)
	switch c.InterceptMode {
	case ModeSysProxy, ModeHybrid:
	default:
		c.InterceptMode = ModeSysProxy
	}
	if c.Apps == nil {
		c.Apps = DefaultPresets()
	}
	for i := range c.Apps {
		if c.Apps[i].Mode != AppModeAll && c.Apps[i].Mode != AppModeScoped {
			c.Apps[i].Mode = AppModeScoped
		}
		if c.Apps[i].FallbackAction != ActionProxy && c.Apps[i].FallbackAction != ActionDirect {
			c.Apps[i].FallbackAction = ActionDirect
		}
		if c.Apps[i].Accent == "" {
			c.Apps[i].Accent = "#1D4ED8"
		}
		c.Apps[i].Executables = DeduplicateExes(c.Apps[i].Executables)
		c.Apps[i].ExecutablePaths = DeduplicatePaths(c.Apps[i].ExecutablePaths)
	}
}

// DeduplicateExes normalizes and deduplicates executable basenames while preserving order.
func DeduplicateExes(exes []string) []string {
	seen := make(map[string]struct{}, len(exes))
	out := make([]string, 0, len(exes))
	for _, raw := range exes {
		t := strings.TrimSpace(filepath.Base(raw))
		if t == "" || t == "." {
			continue
		}
		if !strings.Contains(t, ".") {
			t += ".exe"
		}
		low := strings.ToLower(t)
		if _, exists := seen[low]; !exists {
			seen[low] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

// DeduplicatePaths cleans and deduplicates full executable paths while preserving order.
func DeduplicatePaths(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		t := strings.TrimSpace(raw)
		if t == "" || !strings.ContainsAny(t, `\/`) {
			continue
		}
		clean := filepath.Clean(t)
		low := strings.ToLower(clean)
		if _, exists := seen[low]; !exists {
			seen[low] = struct{}{}
			out = append(out, clean)
		}
	}
	return out
}

// ValidateAndApplyAppRule deduplicates executables, checks or merges cross-rule duplicate executables,
// and flags same-basename-different-path warnings.
func ValidateAndApplyAppRule(apps []AppRule, incoming AppRule, moveConflicts bool) (nextApps []AppRule, warnings []string, err error) {
	// Ensure any basename from ExecutablePaths is also represented in Executables
	combinedExes := append([]string{}, incoming.Executables...)
	for _, p := range incoming.ExecutablePaths {
		combinedExes = append(combinedExes, filepath.Base(p))
	}
	incoming.Executables = DeduplicateExes(combinedExes)
	incoming.ExecutablePaths = DeduplicatePaths(incoming.ExecutablePaths)

	if len(incoming.Executables) == 0 {
		return nil, nil, errors.New("至少需要填写或勾选一个进程 (.exe)")
	}

	inExeSet := make(map[string]string, len(incoming.Executables))
	for _, e := range incoming.Executables {
		inExeSet[strings.ToLower(e)] = e
	}
	inPathByBase := make(map[string]string, len(incoming.ExecutablePaths))
	for _, p := range incoming.ExecutablePaths {
		base := strings.ToLower(filepath.Base(p))
		if prev, exists := inPathByBase[base]; exists && !strings.EqualFold(prev, p) {
			warnings = append(warnings, fmt.Sprintf("当前规则内包含同名但不同路径的进程：%s 与 %s", prev, p))
		}
		inPathByBase[base] = p
	}

	out := make([]AppRule, 0, len(apps)+1)
	updatedSelf := false

	for _, existing := range apps {
		if existing.ID == incoming.ID {
			out = append(out, incoming)
			updatedSelf = true
			continue
		}

		// Check overlap with other rules
		var conflicts []string
		for _, exe := range existing.Executables {
			low := strings.ToLower(exe)
			if _, hit := inExeSet[low]; hit {
				// Check if both rules specify distinct full paths for the same basename
				existPath := findPathForBase(existing.ExecutablePaths, low)
				inPath := inPathByBase[low]
				if existPath != "" && inPath != "" && !strings.EqualFold(existPath, inPath) {
					warnings = append(warnings, fmt.Sprintf("检测到同名不同路径进程 %s（%s 与 %s），将优先按完整路径区分匹配。", exe, inPath, existPath))
					continue
				}
				conflicts = append(conflicts, exe)
			}
		}

		if len(conflicts) > 0 {
			if !moveConflicts && existing.Enabled && incoming.Enabled {
				return nil, nil, fmt.Errorf("进程 %s 已包含在启用的规则「%s」中；请勾选迁移合并或先从原规则移除", strings.Join(conflicts, ", "), existing.Name)
			}
			if moveConflicts {
				// Remove moved executables from existing rule
				conflictSet := make(map[string]bool, len(conflicts))
				for _, c := range conflicts {
					conflictSet[strings.ToLower(c)] = true
				}
				keptExes := make([]string, 0, len(existing.Executables))
				for _, e := range existing.Executables {
					if !conflictSet[strings.ToLower(e)] {
						keptExes = append(keptExes, e)
					}
				}
				keptPaths := make([]string, 0, len(existing.ExecutablePaths))
				for _, p := range existing.ExecutablePaths {
					if !conflictSet[strings.ToLower(filepath.Base(p))] {
						keptPaths = append(keptPaths, p)
					}
				}
				if len(keptExes) == 0 {
					// Entire old rule was merged into incoming; drop empty shell rule
					warnings = append(warnings, fmt.Sprintf("迁移合并后已删除无剩余进程的旧规则「%s」", existing.Name))
					continue
				}
				existing.Executables = keptExes
				existing.ExecutablePaths = keptPaths
			}
		}

		out = append(out, existing)
	}

	if !updatedSelf {
		out = append(out, incoming)
	}
	return out, warnings, nil
}

func findPathForBase(paths []string, lowerBase string) string {
	for _, p := range paths {
		if strings.ToLower(filepath.Base(p)) == lowerBase {
			return p
		}
	}
	return ""
}

// DataDir returns the active root directory for configs, subscriptions, and runtime files.
func (s *Store) DataDir() string {
	return s.dataDir
}

// CacheDir returns <dataDir>/cache for icon caches.
func (s *Store) CacheDir() string {
	p := filepath.Join(s.dataDir, "cache")
	_ = os.MkdirAll(p, 0o755)
	return p
}

// IsPortable reports whether FlowGate is running in self-contained portable mode.
func (s *Store) IsPortable() bool {
	return s.portable
}

// LoadWarning returns any non-fatal startup warning (such as corrupted config backup).
func (s *Store) LoadWarning() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadWarning
}

// MigrationNotice returns a one-time human-readable summary when an older config schema was migrated on startup.
func (s *Store) MigrationNotice() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.migrationNotice
}

// SubFilePath returns the YAML storage path for a given subscription ID.
func (s *Store) SubFilePath(subID string) string {
	return filepath.Join(s.dataDir, "subs", subID+".yaml")
}

// RuntimeDir returns the runtime working directory for the embedded Mihomo core.
func (s *Store) RuntimeDir() string {
	p := filepath.Join(s.dataDir, "runtime")
	_ = os.MkdirAll(p, 0o755)
	return p
}

// LogsDir returns the dedicated directory for FlowGate application logs (<dataDir>/logs).
func (s *Store) LogsDir() string {
	p := filepath.Join(s.dataDir, "logs")
	_ = os.MkdirAll(p, 0o755)
	return p
}

// SetExternalReloadHook registers a callback invoked whenever an external edit to desktop-config.json is loaded or merged.
func (s *Store) SetExternalReloadHook(fn func(reason string, cfg Config)) {
	s.mu.Lock()
	s.externalReloadFn = fn
	s.mu.Unlock()
}

// CheckExternalReload inspects desktop-config.json for external mtime/size/hash changes and hot-reloads it if valid.
func (s *Store) CheckExternalReload() (bool, Config, error) {
	reloaded, _, nextCfg, err := s.CheckExternalReloadDiff()
	return reloaded, nextCfg, err
}

// CheckExternalReloadDiff atomically detects an external edit and returns both the previous and newly loaded configs.
func (s *Store) CheckExternalReloadDiff() (bool, Config, Config, error) {
	s.mu.Lock()
	prevCopy := cloneConfig(s.cfg)
	reloaded, err := s.syncFromDiskIfChangedLocked(true)
	nextCopy := cloneConfig(s.cfg)
	hook := s.externalReloadFn
	s.mu.Unlock()

	if err != nil {
		return false, prevCopy, nextCopy, err
	}
	if reloaded && hook != nil {
		hook("hot_reload", nextCopy)
	}
	return reloaded, prevCopy, nextCopy, nil
}

// Get returns a deep copy of the current configuration.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

// Update mutates configuration atomically and persists it to disk.
// Before writing back, it checks if desktop-config.json was externally modified; if so, it reloads
// the external file first and applies fn on top so external edits are merged instead of overwritten.
func (s *Store) Update(fn func(*Config)) (Config, error) {
	s.mu.Lock()
	reloaded, syncErr := s.syncFromDiskIfChangedLocked(false)
	if syncErr != nil {
		cfgCopy := cloneConfig(s.cfg)
		s.mu.Unlock()
		return cfgCopy, syncErr
	}

	next := cloneConfig(s.cfg)
	fn(&next)
	normalizeConfig(&next, "")
	s.cfg = next
	err := s.saveLocked()
	cfgCopy := cloneConfig(s.cfg)
	hook := s.externalReloadFn
	s.mu.Unlock()

	if reloaded && hook != nil {
		hook("merge_before_write", cfgCopy)
	}
	return cfgCopy, err
}

func (s *Store) recordDiskSnapLocked(raw []byte) {
	s.lastDiskHash = sha256.Sum256(raw)
	s.hasDiskSnap = true
	if st, err := os.Stat(s.path); err == nil {
		s.lastDiskMod = st.ModTime()
		s.lastDiskSize = st.Size()
	}
}

func (s *Store) syncFromDiskIfChangedLocked(fastStatOnly bool) (bool, error) {
	if s.path == "" {
		return false, nil
	}
	st, err := os.Stat(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("检查配置文件 %s 状态失败: %w", filepath.Base(s.path), err)
	}
	if fastStatOnly && s.hasDiskSnap && st.ModTime().Equal(s.lastDiskMod) && st.Size() == s.lastDiskSize {
		return false, nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return false, fmt.Errorf("读取配置文件 %s 失败: %w", filepath.Base(s.path), err)
	}
	sum := sha256.Sum256(raw)
	if s.hasDiskSnap && sum == s.lastDiskHash {
		s.lastDiskMod = st.ModTime()
		s.lastDiskSize = st.Size()
		return false, nil
	}

	var diskCfg Config
	if uerr := json.Unmarshal(raw, &diskCfg); uerr != nil {
		return false, fmt.Errorf("检测到配置文件 %s 已被外部修改但 JSON 解析失败，已保留外部文件未覆盖: %w", filepath.Base(s.path), uerr)
	}
	_, _ = migrateLoadedConfig(&diskCfg, "")
	s.cfg = diskCfg
	s.lastDiskHash = sum
	s.lastDiskMod = st.ModTime()
	s.lastDiskSize = st.Size()
	s.hasDiskSnap = true
	return true, nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.recordDiskSnapLocked(data)
	return nil
}

func cloneConfig(c Config) Config {
	raw, _ := json.Marshal(c)
	var out Config
	_ = json.Unmarshal(raw, &out)
	return out
}
