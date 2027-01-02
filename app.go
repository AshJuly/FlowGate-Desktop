package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows/registry"

	"FlowGateDesktop/internal/applog"
	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/core"
	"FlowGateDesktop/internal/divert"
	"FlowGateDesktop/internal/proc"
	"FlowGateDesktop/internal/proxy"
	"FlowGateDesktop/internal/router"
	"FlowGateDesktop/internal/sub"
	"FlowGateDesktop/internal/sysproxy"
	"FlowGateDesktop/internal/tracker"
	"FlowGateDesktop/internal/tray"
	"FlowGateDesktop/internal/version"
)

// PortConflictInfo describes an occupied local port and a verified free replacement port.
type PortConflictInfo struct {
	Role          string `json:"role"` // "listen" | "builtin"
	ConflictPort  int    `json:"conflictPort"`
	SuggestedPort int    `json:"suggestedPort"`
	Message       string `json:"message"`
}

// TelemetryState is the lightweight 1.5s live push payload (never includes Config, secrets, or sub URLs).
type TelemetryState struct {
	BuiltinCore         core.CoreState            `json:"builtinCore"`
	NodeHealth          core.NodeHealthState      `json:"nodeHealth"`
	ChromeQUIC          sysproxy.ChromeQUICStatus `json:"chromeQuic"`
	CoreRunning         bool                      `json:"coreRunning"`
	UpstreamOK          bool                      `json:"upstreamOk"`
	UpstreamLatency     int64                     `json:"upstreamLatency"`
	SysProxyActive      bool                      `json:"sysProxyActive"`
	SysProxyOverridden  bool                      `json:"sysProxyOverridden"`
	SysProxyCurrent     string                    `json:"sysProxyCurrent"`
	RoutingEnabledSince int64                     `json:"routingEnabledSince"`
	Divert              divert.Status             `json:"divert"`
	Connections         tracker.Snapshot          `json:"connections"`
	PortConflict        *PortConflictInfo         `json:"portConflict,omitempty"`
	SystemNotice        string                    `json:"systemNotice,omitempty"`
	LastError           string                    `json:"lastError"`
}

// DashboardState is the full state queried on initial load and after explicit configuration mutations.
type DashboardState struct {
	Version             string                    `json:"version"`
	Portable            bool                      `json:"portable"`
	MicaSupported       bool                      `json:"micaSupported"`
	DataDir             string                    `json:"dataDir"`
	LogDir              string                    `json:"logDir"`
	Config              config.Config             `json:"config"`
	BuiltinCore         core.CoreState            `json:"builtinCore"`
	NodeHealth          core.NodeHealthState      `json:"nodeHealth"`
	ChromeQUIC          sysproxy.ChromeQUICStatus `json:"chromeQuic"`
	CoreRunning         bool                      `json:"coreRunning"`
	UpstreamOK          bool                      `json:"upstreamOk"`
	UpstreamLatency     int64                     `json:"upstreamLatency"`
	SysProxyActive      bool                      `json:"sysProxyActive"`
	SysProxyOverridden  bool                      `json:"sysProxyOverridden"`
	SysProxyCurrent     string                    `json:"sysProxyCurrent"`
	RoutingEnabledSince int64                     `json:"routingEnabledSince"`
	Divert              divert.Status             `json:"divert"`
	Connections         tracker.Snapshot          `json:"connections"`
	PortConflict        *PortConflictInfo         `json:"portConflict,omitempty"`
	SystemNotice        string                    `json:"systemNotice,omitempty"`
	LastError           string                    `json:"lastError"`
}

// SaveRuleResult returns the updated state plus any non-blocking path disambiguation warnings.
type SaveRuleResult struct {
	State    DashboardState `json:"state"`
	Warnings []string       `json:"warnings"`
}

// SettingsPatch carries user updates to global routing & interception settings.
type SettingsPatch struct {
	Theme             string   `json:"theme"`
	ListenPort        int      `json:"listenPort"`
	UpstreamMode      string   `json:"upstreamMode"`
	BuiltinMixedPort  int      `json:"builtinMixedPort"`
	UpstreamAddr      string   `json:"upstreamAddr"`
	InterceptMode     string   `json:"interceptMode"`
	BlockQUIC         bool     `json:"blockQuic"`
	FollowProcessTree bool     `json:"followProcessTree"`
	AutoStart         bool     `json:"autoStart"`
	SyncUserProxyEnv  bool     `json:"syncUserProxyEnv"`
	BypassLAN         bool     `json:"bypassLan"`
	SubRefreshHours   int      `json:"subRefreshHours"`
	AutoSwitchOnFail  *bool    `json:"autoSwitchOnFail,omitempty"`
	ConnLogMode       string   `json:"connLogMode,omitempty"`
	DirectDomains     []string `json:"directDomains"`
}

type sysProxyController interface {
	RecoverOnStartup(cfgEnabled bool, ownListenPort int) string
	Enable(listenPort int) error
	Disable() error
	RestoreForShutdown() error
	SetUserEnv(enabled bool, listenPort int) error
	CheckExternalOverride(listenPort int) (bool, string)
}

// App coordinates FlowGate Desktop's backend engines, system tray, and Wails frontend bindings.
type App struct {
	ctx context.Context

	store        *config.Store
	logger       *applog.Logger
	coreMgr      *core.Manager
	nodeHealth   *core.NodeHealthTracker
	mihomoTailer *core.MihomoLogTailer
	resolver     *proc.Resolver
	tracker      *tracker.Tracker
	proxySrv     *proxy.Server
	sysProxy     sysProxyController
	divertEng    *divert.Engine
	trayCtrl     *tray.Controller

	isQuitting          atomic.Bool
	autoSwitching       atomic.Bool
	routingEnabledSince atomic.Int64
	appliedListenPort   atomic.Int32
	micaEnabled         bool
	mu                  sync.Mutex
	lastError           string
	systemNotice        string
	extConfigErr        string
	extConfigErrCount   int
	extConfigNotice     string
	portConflict        *PortConflictInfo
	subRetryAfter       map[string]int64
	subRetryBackoff     time.Duration
	stopTick            chan struct{}
}

// NewApp initializes FlowGate Desktop services and performs startup crash self-recovery.
func NewApp() *App {
	return newAppWithConfigPath("")
}

func newAppWithConfigPath(customPath string) *App {
	detected := sysproxy.DetectUpstreamCandidate(17897)
	var fallbackNotice string
	store, err := config.LoadOrInit(customPath, detected)
	if err != nil {
		origPath := customPath
		if origPath == "" {
			if d, _, derr := config.ResolveDataDir(); derr == nil {
				origPath = filepath.Join(d, "desktop-config.json")
			}
		}
		tmpPath := filepath.Join(os.TempDir(), "flowgate-desktop-config.json")
		var tmpErr error
		store, tmpErr = config.LoadOrInit(tmpPath, detected)
		if store == nil {
			store = config.NewMemoryStore(tmpPath, detected)
		}
		if origPath != "" {
			fallbackNotice = fmt.Sprintf("原配置文件读取失败（原文件位置：%s；原因：%v），已改用临时默认配置（%s）启动，原文件未被覆盖。", origPath, err, tmpPath)
		} else {
			fallbackNotice = fmt.Sprintf("原配置文件读取失败（原因：%v），已改用临时默认配置（%s）启动。", err, tmpPath)
		}
		if tmpErr != nil {
			fallbackNotice += fmt.Sprintf("（临时配置写入异常：%v）", tmpErr)
		}
	}

	appLogger, _ := applog.New(store.LogsDir())
	coreMgr := core.NewManager(store)
	nodeHealth := core.NewNodeHealthTracker()
	mihomoTailer := core.NewMihomoLogTailer(filepath.Join(store.RuntimeDir(), "mihomo.log"))
	resolver := proc.NewResolver(store.CacheDir())
	tr := tracker.New()
	srv := proxy.NewServer(store, resolver, tr)
	sysMgr := sysproxy.NewManager(store.RuntimeDir())
	divEng := divert.NewEngine(store, resolver)

	app := &App{
		store:           store,
		logger:          appLogger,
		coreMgr:         coreMgr,
		nodeHealth:      nodeHealth,
		mihomoTailer:    mihomoTailer,
		resolver:        resolver,
		tracker:         tr,
		proxySrv:        srv,
		sysProxy:        sysMgr,
		divertEng:       divEng,
		micaEnabled:     supportsMicaBackdrop(),
		systemNotice:    store.LoadWarning(),
		subRetryAfter:   make(map[string]int64),
		subRetryBackoff: time.Hour,
	}
	app.refreshLogRedactions()
	store.SetExternalReloadHook(func(reason string, newCfg config.Config) {
		if reason == "merge_before_write" {
			app.logger.Info("config", "检测到 desktop-config.json 被外部修改，写回前已先重新加载外部配置并合并写入 (autoSwitch=%v, apps=%d)",
				newCfg.AutoSwitchEnabled(), len(newCfg.Apps))
		} else {
			app.logger.Info("config", "检测到 desktop-config.json 被外部修改，已热加载最新配置 (enabled=%v, autoSwitch=%v, apps=%d)",
				newCfg.Enabled, newCfg.AutoSwitchEnabled(), len(newCfg.Apps))
		}
	})

	srv.SetDecisionLogger(func(dec router.Decision, proto, targetHost, targetPort, actualAction string) {
		mode := app.store.Get().ConnLogMode
		if mode == config.ConnLogOff {
			return
		}
		if mode == config.ConnLogManaged && dec.AppID == "" {
			return
		}
		reason := dec.Reason
		if reason == "" {
			reason = dec.RuleLabel
		}
		app.logger.LogDecision(dec.Process, dec.PID, proto, targetHost, targetPort, actualAction, dec.AppName, reason)
	})
	srv.SetProxySuccessHook(func() {
		cfg := app.store.Get()
		if cfg.UpstreamMode != config.UpstreamBuiltin {
			return
		}
		st := app.coreMgr.GetState()
		if st.ActiveNode != "" {
			app.nodeHealth.RecordDialSuccess(st.ActiveNode, time.Now())
		}
	})

	if fallbackNotice != "" {
		app.appendNotice(fallbackNotice)
		app.logger.Warn("config", "%s", fallbackNotice)
	}
	if migNotice := store.MigrationNotice(); migNotice != "" {
		app.appendNotice(migNotice)
		app.logger.Info("config", "配置已自动升级至 Schema v%d：%s", config.CurrentSchemaVersion, migNotice)
	}

	// P0-3: Immediate crash/force-kill proxy recovery before binding UI
	cfg := store.Get()
	if cfg.Enabled {
		app.routingEnabledSince.Store(time.Now().UnixMilli())
	}
	app.logger.Info("app", "启动 FlowGate Desktop v%s (portable=%v, mica=%v, listenPort=%d, upstreamMode=%s, autoSwitch=%v, connLogMode=%s)",
		version.Version, store.IsPortable(), app.micaEnabled, cfg.ListenPort, cfg.UpstreamMode, cfg.AutoSwitchEnabled(), cfg.ConnLogMode)
	if recNotice := sysMgr.RecoverOnStartup(cfg.Enabled, cfg.ListenPort); recNotice != "" {
		app.appendNotice(recNotice)
		app.logger.Warn("sysproxy", "启动崩溃自恢复: %s", recNotice)
	}
	if !cfg.Enabled {
		if restored, rerr := sysproxy.RestoreChromeQUICFromSnapshot(store.RuntimeDir()); rerr == nil && restored {
			app.logger.Info("quic", "启动时检测到分流已关闭，已按快照还原 Chrome QUIC 策略")
		}
	}

	return app
}

// InitialTheme returns the persisted theme setting ("system" | "light" | "dark").
func (a *App) InitialTheme() string {
	return a.store.Get().Theme
}

// InitialEffectiveDark resolves whether the initial window background should be dark before frame 0.
func (a *App) InitialEffectiveDark() bool {
	switch a.store.Get().Theme {
	case config.ThemeDark:
		return true
	case config.ThemeLight:
		return false
	default:
		return sysproxy.IsSystemDarkTheme()
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	cfg := a.store.Get()
	a.applyWindowTheme(cfg.Theme)

	// Start native Windows system tray
	a.trayCtrl = tray.New(a.store.RuntimeDir(), tray.FormatTooltip(tray.StatusOff, "", ""), tray.Callbacks{
		OnShow: func() {
			a.ShowMainWindow()
		},
		OnToggle: func() {
			cur := a.store.Get()
			if _, err := a.SetRoutingEnabled(!cur.Enabled); err == nil {
				a.emitFullConfigChanged()
			}
		},
		OnSelectNode: func(mode string) {
			if _, err := a.SelectProxyNode(mode); err == nil {
				a.emitFullConfigChanged()
			}
		},
		OnQuit: func() {
			a.QuitApp()
		},
		OnEndSession: func() {
			// Fast synchronous proxy/env restoration on Windows logoff or shutdown (WM_ENDSESSION).
			if err := a.sysProxy.RestoreForShutdown(); err != nil {
				a.logger.Warn("sysproxy", "系统注销/关机恢复代理异常: %v", err)
			} else {
				a.logger.Info("sysproxy", "系统注销/关机已按快照快速恢复原系统代理与环境变量")
			}
			if restored, rerr := sysproxy.RestoreChromeQUICFromSnapshot(a.store.RuntimeDir()); rerr == nil && restored {
				a.logger.Info("quic", "系统注销/关机已按快照还原 Chrome QUIC 策略")
			}
			a.logger.FlushAggregated()
		},
	})

	go a.hydratePresetIcons()

	if cfg.UpstreamMode == config.UpstreamBuiltin && cfg.ActiveSubID != "" {
		if err := a.coreMgr.StartOrReload(); err != nil {
			a.recordPortOrRuntimeError("builtin", cfg.BuiltinMixedPort, err)
		}
	} else {
		go func() { _, _ = a.coreMgr.EnsureBinary() }()
	}

	if err := a.proxySrv.Start(cfg.ListenPort); err != nil {
		a.recordPortOrRuntimeError("listen", cfg.ListenPort, err)
	}
	if cfg.Enabled {
		_ = a.applyInterception(cfg)
	}
	a.proxySrv.CheckUpstreamNow()
	a.syncTrayStatus()

	a.stopTick = make(chan struct{})
	go a.telemetryLoop(a.stopTick)
	go a.subAutoRefreshLoop(a.stopTick)
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	if a.isQuitting.Load() {
		return false
	}
	// Close button minimizes to tray so split-tunneling keeps running uninterrupted
	runtime.WindowHide(ctx)
	return true
}

func (a *App) shutdown(ctx context.Context) {
	a.logger.Info("app", "正在退出 FlowGate Desktop 并恢复系统代理")
	if a.stopTick != nil {
		close(a.stopTick)
		a.stopTick = nil
	}
	if a.trayCtrl != nil {
		a.trayCtrl.Close()
	}
	if err := a.sysProxy.Disable(); err != nil {
		a.logger.Warn("sysproxy", "退出恢复系统代理异常: %v", err)
	} else {
		a.logger.Info("sysproxy", "退出时已按快照恢复原系统代理")
	}
	if restored, rerr := sysproxy.RestoreChromeQUICFromSnapshot(a.store.RuntimeDir()); rerr != nil {
		a.logger.Warn("quic", "退出还原 Chrome QUIC 策略异常: %v", rerr)
	} else if restored {
		a.logger.Info("quic", "退出时已按快照还原 Chrome QUIC 策略")
	}
	cleanupPort := int(a.appliedListenPort.Load())
	if cleanupPort <= 0 {
		cleanupPort = a.store.Get().ListenPort
	}
	_ = a.sysProxy.SetUserEnv(false, cleanupPort)
	a.divertEng.Stop()
	a.tracker.CloseAllActive()
	a.proxySrv.Stop()
	a.coreMgr.Stop()
	_ = a.logger.Close()
}

// ShowMainWindow unminimizes, shows, and brings FlowGate to the foreground.
func (a *App) ShowMainWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
}

// QuitApp performs a full clean exit (restoring system proxy & stopping core).
func (a *App) QuitApp() {
	a.isQuitting.Store(true)
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

func (a *App) applyWindowTheme(theme string) {
	if a.ctx == nil {
		return
	}
	alpha := uint8(255)
	if a.micaEnabled {
		alpha = 0
	}
	switch theme {
	case config.ThemeDark:
		runtime.WindowSetDarkTheme(a.ctx)
		runtime.WindowSetBackgroundColour(a.ctx, 17, 22, 31, alpha)
	case config.ThemeLight:
		runtime.WindowSetLightTheme(a.ctx)
		runtime.WindowSetBackgroundColour(a.ctx, 243, 246, 250, alpha)
	default:
		runtime.WindowSetSystemDefaultTheme(a.ctx)
		if sysproxy.IsSystemDarkTheme() {
			runtime.WindowSetBackgroundColour(a.ctx, 17, 22, 31, alpha)
		} else {
			runtime.WindowSetBackgroundColour(a.ctx, 243, 246, 250, alpha)
		}
	}
}

func (a *App) refreshLogRedactions() {
	if a.logger == nil || a.store == nil {
		return
	}
	cfg := a.store.Get()
	secrets := make([]string, 0, len(cfg.Subs)+2)
	if cfg.ControllerSecret != "" {
		secrets = append(secrets, cfg.ControllerSecret)
	}
	for _, s := range cfg.Subs {
		if s.URL != "" {
			secrets = append(secrets, s.URL)
		}
	}
	a.logger.SetRedactions(secrets...)
}

func (a *App) currentNodeHealth(cfg config.Config, coreSt core.CoreState) core.NodeHealthState {
	if a.nodeHealth == nil {
		return core.NodeHealthState{Status: "healthy"}
	}
	if cfg.UpstreamMode != config.UpstreamBuiltin {
		return core.NodeHealthState{Status: "healthy"}
	}
	activeNode := coreSt.ActiveNode
	if activeNode == "" {
		activeNode = coreSt.SelectedMode
	}
	if activeNode == "" {
		activeNode = cfg.SelectedNode
	}
	return a.nodeHealth.Snapshot(activeNode, time.Now())
}

func (a *App) pollMihomoHealth() {
	if a.mihomoTailer == nil || a.nodeHealth == nil {
		return
	}
	cfg := a.store.Get()
	if cfg.UpstreamMode != config.UpstreamBuiltin {
		return
	}
	st := a.coreMgr.GetState()
	if !st.Running {
		return
	}

	lines := a.mihomoTailer.ReadNewLines()
	if len(lines) == 0 {
		return
	}

	activeNode := st.ActiveNode
	if activeNode == "" {
		activeNode = st.SelectedMode
	}
	if activeNode == "" {
		activeNode = cfg.SelectedNode
	}

	switchedFrom, _, _, _ := a.nodeHealth.LastSwitchContext()
	now := time.Now()
	unhealthyNow := false
	var latestSnap core.NodeHealthState

	for _, line := range lines {
		parsed, ok := core.ParseMihomoLogLine(line, now)
		if !ok || parsed.IsProbe {
			continue
		}

		// P1-1: Resolve failing node by server:port when present; otherwise guard with 10s post-switch grace window
		// so leftover in-flight errors from the old failing node NEVER blame or log under the healthy new node.
		resolvedNode, exact := a.coreMgr.ResolveNodeFromError(parsed.Summary, activeNode, switchedFrom)
		if !exact && a.nodeHealth.IsInSwitchGrace(activeNode, parsed.Timestamp) {
			continue
		}

		affectActive := resolvedNode == activeNode
		targetInfo := parsed.Target
		if targetInfo == "" {
			targetInfo = "-"
		}
		a.logger.RecordAggregated(
			"WARN",
			"mihomo",
			resolvedNode+"|"+parsed.Summary,
			fmt.Sprintf("节点「%s」拨号失败 (示例目标 %s): %s", resolvedNode, targetInfo, parsed.Summary),
		)
		u, snap := a.nodeHealth.RecordConnectionFailure(
			resolvedNode,
			parsed.ConnKey,
			parsed.Target,
			parsed.Summary,
			parsed.Timestamp,
			affectActive,
		)
		if affectActive && u {
			unhealthyNow = true
			latestSnap = snap
		}
	}

	if unhealthyNow && cfg.Enabled && cfg.AutoSwitchEnabled() && a.nodeHealth.CanAutoSwitch(activeNode, now) {
		if a.autoSwitching.CompareAndSwap(false, true) {
			go a.triggerAutoSwitch(activeNode, st.SelectedMode, cfg.SelectedNode, latestSnap)
		}
	}
}

func (a *App) triggerAutoSwitch(fromNode, selectedMode, userSelectedMode string, snap core.NodeHealthState) {
	defer a.autoSwitching.Store(false)

	now := time.Now()
	a.nodeHealth.MarkAutoSwitchAttempt(fromNode, now)

	// P1-2: Actively verify fromNode via measureDelay BEFORE switching so unreachable webpage subresources
	// never trigger an unnecessary exit-region change when the node itself is healthy.
	if delay, perr := a.coreMgr.TestSingleNode(fromNode); perr == nil && delay > 0 {
		a.nodeHealth.MarkProbeVerifiedHealthy(fromNode, time.Now())
		a.logger.Info("node", "节点「%s」虽触发连接失败计数（60秒内 %d 条 / 连续 %d 条），但主动连通性探活通过 (%d ms)，判定为目标站点不可达而非节点故障，不执行自动切换",
			fromNode, snap.WindowFailures, snap.ConsecutiveFails, delay)
		a.emitTelemetry()
		return
	}

	a.logger.Warn("node", "节点「%s」主动探活确认异常（60秒内失败 %d 条连接 / 连续 %d 条，最近错误: %s），开始在同组内寻找低延迟健康节点",
		fromNode, snap.WindowFailures, snap.ConsecutiveFails, snap.LastErrorSummary)

	probeRes, err := a.coreMgr.FindBestHealthyCandidate(fromNode, selectedMode, func(name string) bool {
		return a.nodeHealth.IsNodeRecentlyFailed(name, now)
	})
	if err != nil || probeRes.BestNode == "" {
		a.nodeHealth.MarkAllNodesUnhealthy(fromNode, probeRes.ProbedCount, probeRes.TotalCandidates, time.Now())
		a.logger.Error("node", "自动切换中止：节点「%s」已探测 %d/%d 个同组候选节点均不可用（%v），保持现状不乱切",
			fromNode, probeRes.ProbedCount, probeRes.TotalCandidates, err)
		a.emitTelemetry()
		return
	}

	if err := a.coreMgr.AutoSwitchNode(probeRes.BestNode); err != nil {
		a.logger.Error("node", "自动切换至节点「%s」失败: %v", probeRes.BestNode, err)
		a.emitTelemetry()
		return
	}

	reason := fmt.Sprintf("原节点探活失败且 60秒内 %d 条连接失败，已临时切换至健康节点 (%d ms)",
		snap.WindowFailures, probeRes.BestDelay)
	a.nodeHealth.MarkAutoSwitched(fromNode, probeRes.BestNode, reason, userSelectedMode, time.Now())
	a.logger.Warn("node", "节点故障自动切换完成: 「%s」 -> 「%s」 (%d ms)，原因: %s；保留用户选点配置 %q（原节点恢复后不自动切回）",
		fromNode, probeRes.BestNode, probeRes.BestDelay, reason, userSelectedMode)
	a.emitTelemetry()
}

func (a *App) notifyIfAutoSwitchResetOnReload(trigger string) {
	if a.nodeHealth == nil {
		return
	}
	_, toNode, _, active := a.nodeHealth.LastSwitchContext()
	if !active || toNode == "" {
		return
	}
	cfg := a.store.Get()
	msg := fmt.Sprintf("%s触发内核重载，已恢复使用您配置的选点策略「%s」（此前曾临时自动切换至「%s」；若原节点仍异常，建议前往节点页手动固定健康节点）。",
		trigger, cfg.SelectedNode, toNode)
	a.appendNotice(msg)
	a.logger.Info("node", "%s", msg)
}

func (a *App) computeTrayStatus() (status tray.Status, cfgEnabled bool, selectedNode string, nodeName string, errReason string) {
	cfg := a.store.Get()
	st := a.coreMgr.GetState()
	upOK, _ := a.proxySrv.UpstreamHealth()
	health := a.currentNodeHealth(cfg, st)

	sysOverridden := false
	if cfg.Enabled {
		sysOverridden, _ = a.sysProxy.CheckExternalOverride(cfg.ListenPort)
	}

	a.mu.Lock()
	var pc *PortConflictInfo
	if a.portConflict != nil {
		tmp := *a.portConflict
		pc = &tmp
	}
	errMsg := a.lastError
	a.mu.Unlock()

	status = tray.StatusOff
	switch {
	case pc != nil:
		status = tray.StatusError
		errReason = fmt.Sprintf("端口 %d 冲突", pc.ConflictPort)
	case cfg.Enabled && sysOverridden:
		status = tray.StatusError
		errReason = "系统代理被外部修改"
	case cfg.Enabled && !a.proxySrv.IsRunning():
		status = tray.StatusError
		errReason = "本地分流服务未运行"
	case cfg.Enabled && cfg.UpstreamMode == config.UpstreamBuiltin && cfg.ActiveSubID == "":
		status = tray.StatusError
		errReason = "尚未导入订阅"
	case cfg.Enabled && cfg.UpstreamMode == config.UpstreamBuiltin && !st.Running:
		status = tray.StatusError
		if st.LastError != "" {
			errReason = st.LastError
		} else {
			errReason = "内置内核未运行"
		}
	case cfg.Enabled && cfg.UpstreamMode == config.UpstreamExternal && !upOK:
		status = tray.StatusError
		errReason = "外部上游代理不可达"
	case cfg.Enabled && cfg.UpstreamMode == config.UpstreamBuiltin && health.Status == "unhealthy":
		status = tray.StatusError
		if health.AllNodesUnhealthy {
			errReason = "所有候选节点均异常"
		} else {
			errReason = fmt.Sprintf("节点 %s 拨号异常（失败 %d 次）", health.NodeName, maxInt(health.WindowFailures, health.ConsecutiveFails))
		}
	case cfg.Enabled && errMsg != "":
		status = tray.StatusError
		errReason = errMsg
	case cfg.Enabled:
		status = tray.StatusOn
	default:
		status = tray.StatusOff
	}

	if cfg.UpstreamMode == config.UpstreamBuiltin {
		nodeName = st.ActiveNode
		if nodeName == "" {
			nodeName = st.SelectedMode
		}
		if nodeName == "" {
			nodeName = cfg.SelectedNode
		}
	} else {
		nodeName = cfg.UpstreamAddr
	}
	return status, cfg.Enabled, cfg.SelectedNode, nodeName, errReason
}

func (a *App) syncTrayStatus() {
	if a.trayCtrl == nil {
		return
	}
	status, enabled, selNode, nodeName, errReason := a.computeTrayStatus()
	tip := tray.FormatTooltip(status, nodeName, errReason)
	a.trayCtrl.UpdateState(status, enabled, selNode, tip)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (a *App) emitTelemetry() {
	a.syncTrayStatus()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "telemetry:tick", a.buildTelemetry(false))
	}
}

func (a *App) emitFullConfigChanged() {
	a.syncTrayStatus()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "dashboard:updated", a.GetDashboardState())
	}
}

func (a *App) checkExternalConfigReload() {
	if a.store == nil {
		return
	}
	changed, prevCfg, nextCfg, err := a.store.CheckExternalReloadDiff()
	if err != nil {
		errText := err.Error()
		a.mu.Lock()
		isNewErr := a.extConfigErr != errText
		if isNewErr {
			a.extConfigErr = errText
			a.extConfigErrCount = 1
			a.extConfigNotice = "检测到 desktop-config.json 外部编辑后格式异常或无法读取，已保留原文件未覆盖；修复并保存后将自动恢复热加载。"
		} else {
			a.extConfigErrCount++
		}
		a.mu.Unlock()
		if isNewErr {
			a.logger.Warn("config", "检测外部配置文件变更异常（修复前相同错误不再重复记录）: %s", errText)
			a.emitTelemetry()
		}
		return
	}

	// Recover cleanly once a previously broken external JSON is fixed
	a.mu.Lock()
	recoveredFrom := a.extConfigErr
	suppressedCount := a.extConfigErrCount
	if recoveredFrom != "" {
		a.extConfigErr = ""
		a.extConfigErrCount = 0
		a.extConfigNotice = ""
	}
	a.mu.Unlock()
	if recoveredFrom != "" {
		a.logger.Info("config", "外部配置文件已恢复正常并重新加载（异常期间共拦截 %d 次重复告警）", suppressedCount)
	}

	if !changed {
		if recoveredFrom != "" {
			a.emitFullConfigChanged()
		}
		return
	}

	a.applyExternalConfigDelta(prevCfg, nextCfg)
}

func (a *App) applyExternalConfigDelta(prev, next config.Config) {
	if prev.Theme != next.Theme {
		a.applyWindowTheme(next.Theme)
	}
	if prev.AutoStart != next.AutoStart {
		if exe, err := os.Executable(); err == nil {
			_ = sysproxy.SetAutoStart(next.AutoStart, exe)
		}
	}
	if prev.SyncUserProxyEnv && (!next.SyncUserProxyEnv || prev.ListenPort != next.ListenPort || !next.Enabled) {
		_ = a.sysProxy.SetUserEnv(false, prev.ListenPort)
	}
	if prev.DisableChromeQUIC && !next.DisableChromeQUIC {
		if restored, rerr := sysproxy.RestoreChromeQUICFromSnapshot(a.store.RuntimeDir()); rerr == nil && restored {
			a.logger.Info("quic", "外部配置关闭了 Chrome QUIC 禁用项，已按快照还原策略")
		}
	}

	coreReloadNeeded := prev.UpstreamMode != next.UpstreamMode ||
		prev.BuiltinMixedPort != next.BuiltinMixedPort ||
		prev.ControllerPort != next.ControllerPort ||
		prev.ActiveSubID != next.ActiveSubID

	if coreReloadNeeded {
		if next.UpstreamMode == config.UpstreamBuiltin && next.ActiveSubID != "" {
			if a.mihomoTailer != nil {
				a.mihomoTailer.Reset()
			}
			if a.nodeHealth != nil {
				a.nodeHealth.ResetForManualSelection("")
			}
			if rerr := a.coreMgr.StartOrReload(); rerr != nil {
				a.recordPortOrRuntimeError("builtin", next.BuiltinMixedPort, rerr)
				a.logger.Error("config", "热加载配置后内置 Mihomo 内核重载失败: %v", rerr)
			} else {
				a.clearPortConflict("builtin")
			}
		} else {
			a.coreMgr.Stop()
			a.clearPortConflict("builtin")
		}
	} else if prev.SelectedNode != next.SelectedNode && next.UpstreamMode == config.UpstreamBuiltin && a.coreMgr.GetState().Running {
		if serr := a.coreMgr.AutoSwitchNode(next.SelectedNode); serr != nil {
			a.logger.Warn("config", "热加载配置切换节点至 %q 失败: %v", next.SelectedNode, serr)
		} else {
			if a.nodeHealth != nil {
				a.nodeHealth.ResetForManualSelection(next.SelectedNode)
			}
			a.tracker.CloseAllActive()
			a.logger.Info("config", "热加载配置已将运行中节点切换至 %q", next.SelectedNode)
		}
	}

	interceptChanged := prev.Enabled != next.Enabled ||
		prev.ListenPort != next.ListenPort ||
		prev.InterceptMode != next.InterceptMode ||
		prev.BlockQUIC != next.BlockQUIC ||
		prev.SyncUserProxyEnv != next.SyncUserProxyEnv ||
		prev.DisableChromeQUIC != next.DisableChromeQUIC ||
		prev.UpstreamMode != next.UpstreamMode ||
		prev.UpstreamAddr != next.UpstreamAddr

	if next.Enabled {
		if !prev.Enabled || a.routingEnabledSince.Load() == 0 {
			a.routingEnabledSince.Store(time.Now().UnixMilli())
		}
	} else {
		a.routingEnabledSince.Store(0)
	}

	if interceptChanged {
		if err := a.applyInterception(next); err != nil {
			a.logger.Warn("config", "热加载配置应用到运行态时发生异常: %v", err)
		}
		if prev.Enabled != next.Enabled || prev.ListenPort != next.ListenPort || prev.UpstreamMode != next.UpstreamMode || coreReloadNeeded {
			a.tracker.CloseAllActive()
		}
		a.proxySrv.CheckUpstreamNow()
	}

	a.refreshLogRedactions()
	a.emitFullConfigChanged()
}

func (a *App) telemetryLoop(stopCh <-chan struct{}) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	ticks := 0
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			ticks++
			if ticks%2 == 0 {
				a.checkExternalConfigReload()
			}
			a.pollMihomoHealth()
			a.emitTelemetry()
		}
	}
}

func (a *App) subAutoRefreshLoop(stopCh <-chan struct{}) {
	// Initial delayed check 25s after startup, then every 10 minutes
	timer := time.NewTimer(25 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-timer.C:
			a.checkDueSubscriptions()
			timer.Reset(10 * time.Minute)
		}
	}
}

func (a *App) getSubRetryAfter(subID string) int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.subRetryAfter == nil {
		return 0
	}
	return a.subRetryAfter[subID]
}

func (a *App) setSubRetryAfter(subID string, unixTs int64) {
	a.mu.Lock()
	if a.subRetryAfter == nil {
		a.subRetryAfter = make(map[string]int64)
	}
	a.subRetryAfter[subID] = unixTs
	a.mu.Unlock()
}

func (a *App) clearSubRetryAfter(subID string) {
	a.mu.Lock()
	delete(a.subRetryAfter, subID)
	a.mu.Unlock()
}

func (a *App) checkDueSubscriptions() {
	cfg := a.store.Get()
	if cfg.SubRefreshHours <= 0 {
		return
	}
	intervalSec := int64(cfg.SubRefreshHours) * 3600
	backoffSec := int64(a.subRetryBackoff.Seconds())
	if backoffSec <= 0 {
		backoffSec = 3600
	}
	now := time.Now().Unix()
	changed := false
	for _, s := range cfg.Subs {
		if s.URL == "" {
			continue
		}
		if retryAfter := a.getSubRetryAfter(s.ID); retryAfter > now {
			continue
		}
		if s.UpdatedUnix <= 0 || now-s.UpdatedUnix >= intervalSec {
			if _, err := a.RefreshSubscription(s.ID); err == nil {
				a.clearSubRetryAfter(s.ID)
				changed = true
			} else {
				a.setSubRetryAfter(s.ID, now+backoffSec)
				changed = true // emit updated LastError on subscription row
			}
		}
	}
	if changed {
		a.emitFullConfigChanged()
	}
}

func (a *App) hydratePresetIcons() {
	cfg := a.store.Get()
	running := a.resolver.ListRunningApps(false)
	runByBase := make(map[string]proc.RunningApp, len(running))
	for _, r := range running {
		runByBase[strings.ToLower(r.Name)] = r
	}

	modified := false
	for i := range cfg.Apps {
		if cfg.Apps[i].IconDataURL != "" {
			continue
		}
		// 1. Check stored ExecutablePaths
		for _, p := range cfg.Apps[i].ExecutablePaths {
			if ic := a.resolver.ExtractIcon(p); ic != "" {
				cfg.Apps[i].IconDataURL = ic
				modified = true
				break
			}
		}
		if cfg.Apps[i].IconDataURL != "" {
			continue
		}
		// 2. Check currently running processes or Windows App Paths registry
		for _, exe := range cfg.Apps[i].Executables {
			low := strings.ToLower(filepath.Base(exe))
			if rp, ok := runByBase[low]; ok && rp.IconDataURL != "" {
				cfg.Apps[i].IconDataURL = rp.IconDataURL
				if rp.ExePath != "" && len(cfg.Apps[i].ExecutablePaths) == 0 {
					cfg.Apps[i].ExecutablePaths = []string{rp.ExePath}
				}
				modified = true
				break
			}
			if diskPath := lookupInstalledExePath(exe); diskPath != "" {
				if ic := a.resolver.ExtractIcon(diskPath); ic != "" {
					cfg.Apps[i].IconDataURL = ic
					if len(cfg.Apps[i].ExecutablePaths) == 0 {
						cfg.Apps[i].ExecutablePaths = []string{diskPath}
					}
					modified = true
					break
				}
			}
		}
	}

	if modified {
		_, _ = a.store.Update(func(c *config.Config) {
			iconByID := make(map[string]string, len(cfg.Apps))
			pathsByID := make(map[string][]string, len(cfg.Apps))
			for _, app := range cfg.Apps {
				iconByID[app.ID] = app.IconDataURL
				pathsByID[app.ID] = app.ExecutablePaths
			}
			for i := range c.Apps {
				if c.Apps[i].IconDataURL == "" && iconByID[c.Apps[i].ID] != "" {
					c.Apps[i].IconDataURL = iconByID[c.Apps[i].ID]
				}
				if len(c.Apps[i].ExecutablePaths) == 0 && len(pathsByID[c.Apps[i].ID]) > 0 {
					c.Apps[i].ExecutablePaths = pathsByID[c.Apps[i].ID]
				}
			}
		})
		a.emitFullConfigChanged()
	}
}

func lookupInstalledExePath(exeName string) string {
	base := filepath.Base(strings.TrimSpace(exeName))
	if base == "" {
		return ""
	}
	subKey := `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\` + base
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE); err == nil {
			val, _, verr := k.GetStringValue("")
			_ = k.Close()
			val = strings.Trim(val, `"`)
			if verr == nil && val != "" {
				if st, serr := os.Stat(val); serr == nil && !st.IsDir() {
					return val
				}
			}
		}
	}
	// Common per-user install folders
	localApp := os.Getenv("LOCALAPPDATA")
	progFiles := os.Getenv("ProgramFiles")
	guesses := []string{
		filepath.Join(progFiles, "Google", "Chrome", "Application", base),
		filepath.Join(localApp, "Programs", "Antigravity", base),
		filepath.Join(progFiles, "Antigravity", base),
	}
	for _, g := range guesses {
		if st, err := os.Stat(g); err == nil && !st.IsDir() {
			return g
		}
	}
	return ""
}

func suggestFreeTCPPort(startPort int, avoidPort int) int {
	for p := startPort + 1; p < startPort+100 && p <= 65535; p++ {
		if p == avoidPort {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			_ = ln.Close()
			return p
		}
	}
	return startPort + 10
}

func (a *App) recordPortOrRuntimeError(role string, port int, err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.Contains(strings.ToLower(msg), "bind") ||
		strings.Contains(strings.ToLower(msg), "only one usage") ||
		strings.Contains(strings.ToLower(msg), "address already in use") ||
		strings.Contains(msg, "只允许使用一次") ||
		strings.Contains(msg, "启动超时") ||
		strings.Contains(msg, "启动失败") {
		cfg := a.store.Get()
		avoid := cfg.BuiltinMixedPort
		roleLabel := "本地分流监听端口"
		if role == "builtin" {
			avoid = cfg.ListenPort
			roleLabel = "内置 Mihomo 节点出口端口"
		}
		sug := suggestFreeTCPPort(port, avoid)
		a.portConflict = &PortConflictInfo{
			Role:          role,
			ConflictPort:  port,
			SuggestedPort: sug,
			Message:       fmt.Sprintf("%s %d 被其他程序占用（%v）", roleLabel, port, err),
		}
	}
	a.lastError = msg
}

func (a *App) clearPortConflict(role string) {
	a.mu.Lock()
	if a.portConflict != nil && (role == "" || a.portConflict.Role == role) {
		a.portConflict = nil
	}
	a.mu.Unlock()
}

func (a *App) appendNotice(msg string) {
	if msg == "" {
		return
	}
	a.mu.Lock()
	if a.systemNotice == "" {
		a.systemNotice = msg
	} else if !strings.Contains(a.systemNotice, msg) {
		a.systemNotice = a.systemNotice + " " + msg
	}
	a.mu.Unlock()
}

// DismissNotice clears the top system recovery/backup notice banner.
func (a *App) DismissNotice() DashboardState {
	a.mu.Lock()
	a.systemNotice = ""
	a.mu.Unlock()
	return a.GetDashboardState()
}

func (a *App) setError(msg string) {
	a.mu.Lock()
	a.lastError = msg
	a.mu.Unlock()
}

func (a *App) restoreProxyOnListenFailure(listenPort int) {
	_ = a.sysProxy.Disable()
	_ = a.sysProxy.SetUserEnv(false, listenPort)
	a.divertEng.Stop()
	a.logger.Warn("sysproxy", "本地端口 %d 启动失败，已按快照恢复原系统代理与环境变量", listenPort)
	a.mu.Lock()
	if a.portConflict != nil && a.portConflict.Role == "listen" {
		if !strings.Contains(a.portConflict.Message, "已按快照恢复原系统代理") {
			a.portConflict.Message += "；已按快照恢复原系统代理设置，请一键切换至空闲端口"
		}
	}
	a.mu.Unlock()
}

func (a *App) applyInterception(cfg config.Config) error {
	if cfg.UpstreamMode == config.UpstreamBuiltin {
		if cfg.ActiveSubID != "" {
			if st := a.coreMgr.GetState(); !st.Running {
				if a.mihomoTailer != nil {
					a.mihomoTailer.Reset()
				}
				if err := a.coreMgr.StartOrReload(); err != nil {
					a.recordPortOrRuntimeError("builtin", cfg.BuiltinMixedPort, err)
					a.logger.Error("core", "内置 Mihomo 内核启动失败 (port=%d): %v", cfg.BuiltinMixedPort, err)
					if cfg.Enabled && !a.proxySrv.IsRunning() {
						_ = a.sysProxy.Disable()
						_ = a.sysProxy.SetUserEnv(false, cfg.ListenPort)
						a.divertEng.Stop()
					}
					return err
				}
				a.clearPortConflict("builtin")
				a.logger.Info("core", "内置 Mihomo 内核已就绪 (mixedPort=%d)", cfg.BuiltinMixedPort)
			}
		}
	} else {
		a.coreMgr.Stop()
		a.clearPortConflict("builtin")
	}

	if err := a.proxySrv.Start(cfg.ListenPort); err != nil {
		a.recordPortOrRuntimeError("listen", cfg.ListenPort, err)
		a.logger.Error("port", "本地分流监听端口 %d 启动失败: %v", cfg.ListenPort, err)
		if cfg.Enabled {
			a.restoreProxyOnListenFailure(cfg.ListenPort)
		}
		return err
	}
	a.clearPortConflict("listen")

	if !cfg.Enabled {
		if err := a.sysProxy.Disable(); err != nil {
			a.logger.Warn("sysproxy", "停用分流恢复系统代理异常: %v", err)
		} else {
			a.logger.Info("sysproxy", "分流已关闭，已按快照恢复原系统代理")
		}
		if restored, rerr := sysproxy.RestoreChromeQUICFromSnapshot(a.store.RuntimeDir()); rerr != nil {
			a.logger.Warn("quic", "关闭分流还原 Chrome QUIC 策略异常: %v", rerr)
		} else if restored {
			a.logger.Info("quic", "关闭分流时已按快照还原 Chrome QUIC 策略")
		}
		_ = a.sysProxy.SetUserEnv(false, cfg.ListenPort)
		a.divertEng.Stop()
		a.setError("")
		return nil
	}

	if cfg.UpstreamMode == config.UpstreamBuiltin && cfg.ActiveSubID == "" {
		a.setError("请先在「订阅与节点」页导入订阅链接后再开启分流")
	} else {
		a.setError("")
	}

	// Both ModeSysProxy and ModeHybrid manage Windows System Proxy cleanly
	if err := a.sysProxy.Enable(cfg.ListenPort); err != nil {
		a.setError("设置系统代理失败: " + err.Error())
		a.logger.Error("sysproxy", "写入系统代理 127.0.0.1:%d 失败: %v", cfg.ListenPort, err)
		return err
	}
	a.appliedListenPort.Store(int32(cfg.ListenPort))
	a.logger.Info("sysproxy", "已写入系统代理 127.0.0.1:%d (syncEnv=%v)", cfg.ListenPort, cfg.SyncUserProxyEnv)

	_ = a.sysProxy.SetUserEnv(cfg.SyncUserProxyEnv, cfg.ListenPort)

	if cfg.DisableChromeQUIC {
		if err := sysproxy.EnableChromeQUICDisable(a.store.RuntimeDir()); err != nil {
			a.logger.Warn("quic", "开启分流重新应用 Chrome QUIC 禁用策略失败: %v", err)
		}
	}

	if cfg.InterceptMode == config.ModeHybrid && cfg.BlockQUIC {
		if err := a.divertEng.Start(); err != nil {
			a.logger.Warn("quic", "WinDivert QUIC 阻断未激活（降级为纯系统代理）: %v", err)
		} else {
			a.logger.Info("quic", "WinDivert QUIC (UDP/443) 阻断已启动")
		}
	} else {
		a.divertEng.Stop()
	}

	return nil
}

func (a *App) buildTelemetry(freshCore bool) TelemetryState {
	cfg := a.store.Get()
	upOK, upLat := a.proxySrv.UpstreamHealth()
	var coreSt core.CoreState
	if freshCore {
		coreSt = a.coreMgr.GetStateFresh()
	} else {
		coreSt = a.coreMgr.GetState()
	}

	sysActive := false
	sysOverridden := false
	sysCur := ""
	if en, srv, err := sysproxy.ReadCurrentProxy(); err == nil {
		if en {
			sysCur = srv
		} else {
			sysCur = "未启用"
		}
		expected := fmt.Sprintf("127.0.0.1:%d", cfg.ListenPort)
		sysActive = en && srv == expected
		if cfg.Enabled {
			sysOverridden, _ = a.sysProxy.CheckExternalOverride(cfg.ListenPort)
		}
	}

	a.mu.Lock()
	errMsg := a.lastError
	notice := a.systemNotice
	if a.extConfigNotice != "" {
		if notice == "" {
			notice = a.extConfigNotice
		} else if !strings.Contains(notice, a.extConfigNotice) {
			notice = notice + " " + a.extConfigNotice
		}
	}
	var pcCopy *PortConflictInfo
	if a.portConflict != nil {
		tmp := *a.portConflict
		pcCopy = &tmp
	}
	a.mu.Unlock()

	if errMsg == "" && coreSt.LastError != "" && !coreSt.Running && cfg.UpstreamMode == config.UpstreamBuiltin {
		errMsg = coreSt.LastError
	}

	return TelemetryState{
		BuiltinCore:         coreSt,
		NodeHealth:          a.currentNodeHealth(cfg, coreSt),
		ChromeQUIC:          sysproxy.GetChromeQUICStatus(a.store.RuntimeDir()),
		CoreRunning:         a.proxySrv.IsRunning(),
		UpstreamOK:          upOK,
		UpstreamLatency:     upLat,
		SysProxyActive:      sysActive,
		SysProxyOverridden:  sysOverridden,
		SysProxyCurrent:     sysCur,
		RoutingEnabledSince: a.routingEnabledSince.Load(),
		Divert:              a.divertEng.GetStatus(),
		Connections:         a.tracker.Snapshot(),
		PortConflict:        pcCopy,
		SystemNotice:        notice,
		LastError:           errMsg,
	}
}

// GetDashboardState returns the full sanitized configuration and live telemetry for the UI.
func (a *App) GetDashboardState() DashboardState {
	cfg := a.store.Get().SanitizedForFrontend()
	tel := a.buildTelemetry(true)
	return DashboardState{
		Version:             version.Version,
		Portable:            a.store.IsPortable(),
		MicaSupported:       a.micaEnabled,
		DataDir:             a.store.DataDir(),
		LogDir:              a.store.LogsDir(),
		Config:              cfg,
		BuiltinCore:         tel.BuiltinCore,
		NodeHealth:          tel.NodeHealth,
		ChromeQUIC:          tel.ChromeQUIC,
		CoreRunning:         tel.CoreRunning,
		UpstreamOK:          tel.UpstreamOK,
		UpstreamLatency:     tel.UpstreamLatency,
		SysProxyActive:      tel.SysProxyActive,
		SysProxyOverridden:  tel.SysProxyOverridden,
		SysProxyCurrent:     tel.SysProxyCurrent,
		RoutingEnabledSince: tel.RoutingEnabledSince,
		Divert:              tel.Divert,
		Connections:         tel.Connections,
		PortConflict:        tel.PortConflict,
		SystemNotice:        tel.SystemNotice,
		LastError:           tel.LastError,
	}
}

// ApplySuggestedPort resolves a port conflict with one click by migrating to the suggested available port.
func (a *App) ApplySuggestedPort(role string, newPort int) (DashboardState, error) {
	if newPort <= 1024 || newPort > 65535 {
		return a.GetDashboardState(), errors.New("无效端口号")
	}
	next, err := a.store.Update(func(c *config.Config) {
		if role == "builtin" {
			c.BuiltinMixedPort = newPort
		} else {
			c.ListenPort = newPort
		}
	})
	if err != nil {
		return a.GetDashboardState(), err
	}
	a.clearPortConflict(role)
	a.setError("")
	if role == "builtin" && next.UpstreamMode == config.UpstreamBuiltin && next.ActiveSubID != "" {
		if rerr := a.coreMgr.StartOrReload(); rerr != nil {
			a.recordPortOrRuntimeError("builtin", newPort, rerr)
			return a.GetDashboardState(), rerr
		}
	}
	applyErr := a.applyInterception(next)
	a.proxySrv.CheckUpstreamNow()
	a.syncTrayStatus()
	return a.GetDashboardState(), applyErr
}

// SetTheme updates the persisted theme ("system" | "light" | "dark") and applies it to the native window immediately.
func (a *App) SetTheme(theme string) (DashboardState, error) {
	switch theme {
	case config.ThemeLight, config.ThemeDark, config.ThemeSystem:
	default:
		theme = config.ThemeSystem
	}
	_, err := a.store.Update(func(c *config.Config) {
		c.Theme = theme
	})
	a.applyWindowTheme(theme)
	return a.GetDashboardState(), err
}

// --- Subscription & Node Management ---

func (a *App) activeFetchProxyPort() int {
	cfg := a.store.Get()
	if cfg.UpstreamMode == config.UpstreamBuiltin && a.coreMgr.GetState().Running {
		return cfg.BuiltinMixedPort
	}
	return 0
}

// ImportSubscriptionURL downloads, parses, saves, and activates an online airport subscription link.
func (a *App) ImportSubscriptionURL(name, rawURL string) (DashboardState, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return a.GetDashboardState(), errors.New("订阅链接不能为空")
	}

	fr, err := sub.FetchURL(rawURL, a.activeFetchProxyPort())
	if err != nil {
		return a.GetDashboardState(), err
	}
	pr, err := sub.ParseContent(fr.Content)
	if err != nil {
		return a.GetDashboardState(), err
	}

	resolvedURL, deepName := sub.ResolveDeepLinkWithName(rawURL)
	finalName := strings.TrimSpace(name)
	if finalName == "" {
		finalName = fr.SuggestedName
	}
	if finalName == "" {
		finalName = deepName
	}
	if finalName == "" {
		finalName = "订阅配置"
	}

	cfg := a.store.Get()
	subID := ""
	for _, existing := range cfg.Subs {
		if existing.URL != "" && strings.EqualFold(existing.URL, resolvedURL) {
			subID = existing.ID
			break
		}
	}
	if subID == "" {
		subID = fmt.Sprintf("sub-%d", time.Now().UnixMilli())
	}

	if err := sub.SaveNormalizedProxies(a.store.SubFilePath(subID), pr.Proxies); err != nil {
		return a.GetDashboardState(), err
	}

	now := time.Now()
	item := config.SubItem{
		ID:            subID,
		Name:          finalName,
		URL:           resolvedURL,
		UpdatedAt:     now.Format("2006-01-02 15:04"),
		UpdatedUnix:   now.Unix(),
		NodeCount:     len(pr.Proxies),
		UploadBytes:   fr.Quota.UploadBytes,
		DownloadBytes: fr.Quota.DownloadBytes,
		TotalBytes:    fr.Quota.TotalBytes,
		ExpireUnix:    fr.Quota.ExpireUnix,
	}

	next, err := a.store.Update(func(c *config.Config) {
		c.UpstreamMode = config.UpstreamBuiltin
		c.ActiveSubID = subID
		found := false
		for i := range c.Subs {
			if c.Subs[i].ID == subID {
				c.Subs[i] = item
				found = true
				break
			}
		}
		if !found {
			c.Subs = append([]config.SubItem{item}, c.Subs...)
		}
	})
	if err != nil {
		return a.GetDashboardState(), err
	}

	a.refreshLogRedactions()
	if a.mihomoTailer != nil {
		a.mihomoTailer.Reset()
	}
	if a.nodeHealth != nil {
		a.nodeHealth.ResetForManualSelection("")
	}
	reloadErr := a.coreMgr.StartOrReload()
	if reloadErr != nil {
		a.recordPortOrRuntimeError("builtin", next.BuiltinMixedPort, reloadErr)
		a.logger.Error("sub", "导入订阅「%s」后内核重载失败: %v", finalName, reloadErr)
	} else {
		a.clearPortConflict("builtin")
		a.logger.Info("sub", "已导入并启用订阅「%s」（%d 个节点）", finalName, len(pr.Proxies))
	}
	a.clearSubRetryAfter(subID)
	if next.Enabled {
		_ = a.applyInterception(next)
	}
	a.proxySrv.CheckUpstreamNow()
	return a.GetDashboardState(), reloadErr
}

// ImportSubscriptionContent parses raw pasted YAML, Base64, or share links.
func (a *App) ImportSubscriptionContent(name, rawContent string) (DashboardState, error) {
	pr, err := sub.ParseContent([]byte(rawContent))
	if err != nil {
		return a.GetDashboardState(), err
	}

	subID := fmt.Sprintf("sub-%d", time.Now().UnixMilli())
	if err := sub.SaveNormalizedProxies(a.store.SubFilePath(subID), pr.Proxies); err != nil {
		return a.GetDashboardState(), err
	}

	finalName := strings.TrimSpace(name)
	if finalName == "" {
		finalName = fmt.Sprintf("手动导入 (%d 节点)", len(pr.Proxies))
	}

	now := time.Now()
	item := config.SubItem{
		ID:          subID,
		Name:        finalName,
		UpdatedAt:   now.Format("2006-01-02 15:04"),
		UpdatedUnix: now.Unix(),
		NodeCount:   len(pr.Proxies),
	}

	next, err := a.store.Update(func(c *config.Config) {
		c.UpstreamMode = config.UpstreamBuiltin
		c.ActiveSubID = subID
		c.Subs = append([]config.SubItem{item}, c.Subs...)
	})
	if err != nil {
		return a.GetDashboardState(), err
	}

	reloadErr := a.coreMgr.StartOrReload()
	if next.Enabled {
		_ = a.applyInterception(next)
	}
	a.proxySrv.CheckUpstreamNow()
	return a.GetDashboardState(), reloadErr
}

// ImportSubscriptionFile opens a native file dialog to import a local Clash YAML or node text file.
func (a *App) ImportSubscriptionFile() (DashboardState, error) {
	if a.ctx == nil {
		return a.GetDashboardState(), errors.New("context not ready")
	}
	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择本地订阅配置文件 (.yaml / .yml / .txt)",
		Filters: []runtime.FileFilter{
			{DisplayName: "订阅配置文件 (*.yaml;*.yml;*.txt;*.conf)", Pattern: "*.yaml;*.yml;*.txt;*.conf"},
		},
	})
	if err != nil || selected == "" {
		return a.GetDashboardState(), err
	}
	raw, err := os.ReadFile(selected)
	if err != nil {
		return a.GetDashboardState(), err
	}
	base := filepath.Base(selected)
	title := strings.TrimSuffix(base, filepath.Ext(base))
	return a.ImportSubscriptionContent(title, string(raw))
}

// RefreshSubscription updates an online subscription by ID; on failure, preserves existing cached nodes intact.
func (a *App) RefreshSubscription(subID string) (DashboardState, error) {
	cfg := a.store.Get()
	var target *config.SubItem
	for i := range cfg.Subs {
		if cfg.Subs[i].ID == subID {
			target = &cfg.Subs[i]
			break
		}
	}
	if target == nil || target.URL == "" {
		return a.GetDashboardState(), errors.New("该订阅无在线更新地址")
	}

	recordSubErr := func(failErr error) (DashboardState, error) {
		a.logger.Warn("sub", "刷新订阅「%s」失败: %v（保留原有 %d 节点）", target.Name, failErr, target.NodeCount)
		msg := fmt.Sprintf("更新失败 (%s): %v（已保留原有 %d 个可用节点）", time.Now().Format("15:04"), failErr, target.NodeCount)
		_, _ = a.store.Update(func(c *config.Config) {
			for i := range c.Subs {
				if c.Subs[i].ID == subID {
					c.Subs[i].LastError = msg
				}
			}
		})
		return a.GetDashboardState(), failErr
	}

	fr, err := sub.FetchURL(target.URL, a.activeFetchProxyPort())
	if err != nil {
		return recordSubErr(err)
	}
	pr, err := sub.ParseContent(fr.Content)
	if err != nil {
		return recordSubErr(err)
	}
	if err := sub.SaveNormalizedProxies(a.store.SubFilePath(subID), pr.Proxies); err != nil {
		return recordSubErr(err)
	}

	now := time.Now()
	next, err := a.store.Update(func(c *config.Config) {
		for i := range c.Subs {
			if c.Subs[i].ID == subID {
				c.Subs[i].UpdatedAt = now.Format("2006-01-02 15:04")
				c.Subs[i].UpdatedUnix = now.Unix()
				c.Subs[i].NodeCount = len(pr.Proxies)
				c.Subs[i].UploadBytes = fr.Quota.UploadBytes
				c.Subs[i].DownloadBytes = fr.Quota.DownloadBytes
				c.Subs[i].TotalBytes = fr.Quota.TotalBytes
				c.Subs[i].ExpireUnix = fr.Quota.ExpireUnix
				c.Subs[i].LastError = ""
			}
		}
	})
	if err != nil {
		return a.GetDashboardState(), err
	}

	a.refreshLogRedactions()
	if next.ActiveSubID == subID {
		a.notifyIfAutoSwitchResetOnReload("刷新订阅「" + target.Name + "」")
		if a.mihomoTailer != nil {
			a.mihomoTailer.Reset()
		}
		if a.nodeHealth != nil {
			a.nodeHealth.ResetForManualSelection("")
		}
		_ = a.coreMgr.StartOrReload()
		a.proxySrv.CheckUpstreamNow()
	}
	a.logger.Info("sub", "已刷新订阅「%s」（%d 个节点）", target.Name, len(pr.Proxies))
	a.clearSubRetryAfter(subID)
	return a.GetDashboardState(), nil
}

// ActivateSubscription switches the active subscription profile and reloads the embedded Mihomo core.
func (a *App) ActivateSubscription(subID string) (DashboardState, error) {
	_, err := a.store.Update(func(c *config.Config) {
		c.UpstreamMode = config.UpstreamBuiltin
		c.ActiveSubID = subID
	})
	if err != nil {
		return a.GetDashboardState(), err
	}
	reloadErr := a.coreMgr.StartOrReload()
	a.tracker.CloseAllActive()
	a.proxySrv.CheckUpstreamNow()
	return a.GetDashboardState(), reloadErr
}

// DeleteSubscription deletes a subscription and its cached node file.
func (a *App) DeleteSubscription(subID string) (DashboardState, error) {
	_ = os.Remove(a.store.SubFilePath(subID))
	a.clearSubRetryAfter(subID)

	next, err := a.store.Update(func(c *config.Config) {
		kept := make([]config.SubItem, 0, len(c.Subs))
		for _, s := range c.Subs {
			if s.ID != subID {
				kept = append(kept, s)
			}
		}
		c.Subs = kept
		if c.ActiveSubID == subID {
			if len(kept) > 0 {
				c.ActiveSubID = kept[0].ID
			} else {
				c.ActiveSubID = ""
			}
		}
	})
	if err != nil {
		return a.GetDashboardState(), err
	}

	a.refreshLogRedactions()
	if next.ActiveSubID != "" {
		if a.mihomoTailer != nil {
			a.mihomoTailer.Reset()
		}
		if a.nodeHealth != nil {
			a.nodeHealth.ResetForManualSelection("")
		}
		_ = a.coreMgr.StartOrReload()
	} else {
		a.coreMgr.Stop()
	}
	a.proxySrv.CheckUpstreamNow()
	return a.GetDashboardState(), nil
}

// SelectProxyNode switches the active outbound node or auto-select group.
func (a *App) SelectProxyNode(nodeName string) (DashboardState, error) {
	err := a.coreMgr.SelectNode(nodeName)
	if err == nil {
		if a.nodeHealth != nil {
			a.nodeHealth.ResetForManualSelection(nodeName)
		}
		a.setError("")
		a.logger.Info("node", "用户手动切换节点/策略组 -> %q", nodeName)
	} else {
		a.logger.Warn("node", "用户手动切换节点 %q 失败: %v", nodeName, err)
	}
	a.tracker.CloseAllActive()
	a.syncTrayStatus()
	return a.GetDashboardState(), err
}

// DismissNodeHealthNotice hides the informational banner after an automatic failover.
func (a *App) DismissNodeHealthNotice() DashboardState {
	if a.nodeHealth != nil {
		a.nodeHealth.ClearAutoSwitchBanner()
	}
	a.syncTrayStatus()
	return a.GetDashboardState()
}

// TestAllProxyNodes runs concurrent speed tests across all nodes in the active subscription.
func (a *App) TestAllProxyNodes() (DashboardState, error) {
	err := a.coreMgr.TestAllNodes(func() {
		a.emitTelemetry()
	})
	return a.GetDashboardState(), err
}

// TestSingleProxyNode tests latency for a single node.
func (a *App) TestSingleProxyNode(nodeName string) (DashboardState, error) {
	_, err := a.coreMgr.TestSingleNode(nodeName)
	return a.GetDashboardState(), err
}

// --- Routing, Domain Preview & App Rules ---

// PreviewAppRule evaluates how a domain/URL would be routed by the candidate AppRule during editing.
func (a *App) PreviewAppRule(rule config.AppRule, rawHost string) router.PreviewResult {
	cfg := a.store.Get()
	return router.PreviewRuleDecision(rule, cfg.DirectDomains, cfg.BypassLAN, rawHost)
}

// QuickAddDomainRule adds a connection's domain to the specified app's proxy or direct sub-rule list with one click.
func (a *App) QuickAddDomainRule(appID, processName, rawHost, action string) (DashboardState, error) {
	domain, ok := router.NormalizeDomainPattern(rawHost)
	if !ok {
		return a.GetDashboardState(), fmt.Errorf("无法将 %q 识别为有效域名", rawHost)
	}
	if action != config.ActionProxy && action != config.ActionDirect {
		action = config.ActionProxy
	}

	subRuleTitle := "快捷添加代理域名"
	if action == config.ActionDirect {
		subRuleTitle = "快捷添加直连域名"
	}

	_, err := a.store.Update(func(c *config.Config) {
		targetIdx := -1
		for i := range c.Apps {
			if appID != "" && c.Apps[i].ID == appID {
				targetIdx = i
				break
			}
		}
		if targetIdx < 0 && processName != "" {
			lowProc := strings.ToLower(filepath.Base(processName))
			for i := range c.Apps {
				for _, exe := range c.Apps[i].Executables {
					if strings.ToLower(filepath.Base(exe)) == lowProc {
						targetIdx = i
						break
					}
				}
				if targetIdx >= 0 {
					break
				}
			}
		}

		// If the connection came from an unlisted process, create a new scoped AppRule automatically
		if targetIdx < 0 {
			procBase := filepath.Base(strings.TrimSpace(processName))
			if procBase == "" {
				return
			}
			appName := strings.TrimSuffix(procBase, filepath.Ext(procBase))
			newApp := config.AppRule{
				ID:             fmt.Sprintf("app-%d", time.Now().UnixMilli()),
				Name:           appName,
				Subtitle:       "仅指定域名走代理（其余直连）",
				Executables:    []string{procBase},
				Accent:         "#1D4ED8",
				Enabled:        true,
				Mode:           config.AppModeScoped,
				FallbackAction: config.ActionDirect,
			}
			c.Apps = append(c.Apps, newApp)
			targetIdx = len(c.Apps) - 1
		}

		app := &c.Apps[targetIdx]
		// If app was in whole-app proxy mode and user clicked "加入直连", either switch to scoped with fallback=proxy
		// or add a direct sub-rule in scoped mode so per-app direct override works deterministically!
		if app.Mode == config.AppModeAll {
			app.Mode = config.AppModeScoped
			app.FallbackAction = config.ActionProxy
			app.Subtitle = "整个应用默认走代理（含自定义域名例外）"
		}

		// Remove domain from other sub-rules in this app so the new rule wins unambiguously
		for si := range app.SubRules {
			kept := make([]string, 0, len(app.SubRules[si].Domains))
			for _, d := range app.SubRules[si].Domains {
				if !strings.EqualFold(d, domain) {
					kept = append(kept, d)
				}
			}
			app.SubRules[si].Domains = kept
		}

		// Prepend/insert into matching quick sub-rule at high priority (index 0)
		foundSR := -1
		for si := range app.SubRules {
			if app.SubRules[si].Action == action && app.SubRules[si].Name == subRuleTitle {
				foundSR = si
				break
			}
		}
		if foundSR >= 0 {
			app.SubRules[foundSR].Domains = append([]string{domain}, app.SubRules[foundSR].Domains...)
		} else {
			sr := config.SubRule{
				ID:      fmt.Sprintf("sr-%d", time.Now().UnixMilli()),
				Name:    subRuleTitle,
				Domains: []string{domain},
				Action:  action,
			}
			app.SubRules = append([]config.SubRule{sr}, app.SubRules...)
		}
	})

	a.tracker.CloseAllActive()
	return a.GetDashboardState(), err
}

// SetRoutingEnabled toggles split-tunneling on or off.
func (a *App) SetRoutingEnabled(enabled bool) (DashboardState, error) {
	cfg := a.store.Get()
	if enabled && cfg.UpstreamMode == config.UpstreamBuiltin && cfg.ActiveSubID == "" {
		a.setError("请先导入订阅链接或节点配置后再开启分流")
		return a.GetDashboardState(), errors.New("尚未导入订阅配置")
	}

	next, err := a.store.Update(func(c *config.Config) {
		c.Enabled = enabled
	})
	if err != nil {
		return a.GetDashboardState(), err
	}
	if enabled {
		a.routingEnabledSince.Store(time.Now().UnixMilli())
	} else {
		a.routingEnabledSince.Store(0)
	}
	a.logger.Info("routing", "分流总开关切换为: %v", enabled)
	applyErr := a.applyInterception(next)
	a.tracker.CloseAllActive()
	a.proxySrv.CheckUpstreamNow()
	a.syncTrayStatus()
	return a.GetDashboardState(), applyErr
}

// SetAutoSwitchOnFail toggles node-failure automatic failover immediately and persists the explicit choice.
func (a *App) SetAutoSwitchOnFail(enabled bool) (DashboardState, error) {
	_, err := a.store.Update(func(c *config.Config) {
		c.AutoSwitchOnFail = config.BoolPtr(enabled)
	})
	if err == nil {
		a.logger.Info("node", "节点故障自动切换已设置为: %v", enabled)
	}
	a.syncTrayStatus()
	return a.GetDashboardState(), err
}

// UpdateSubRuleAction updates the outbound action ("proxy" | "direct" | "block") of a single sub-rule inline.
func (a *App) UpdateSubRuleAction(appID, subRuleID, action string) (DashboardState, error) {
	if action != config.ActionProxy && action != config.ActionDirect && action != config.ActionBlock {
		return a.GetDashboardState(), fmt.Errorf("无效的子规则动作: %s", action)
	}
	found := false
	_, err := a.store.Update(func(c *config.Config) {
		for i := range c.Apps {
			if c.Apps[i].ID != appID {
				continue
			}
			for j := range c.Apps[i].SubRules {
				if c.Apps[i].SubRules[j].ID == subRuleID {
					c.Apps[i].SubRules[j].Action = action
					found = true
					return
				}
			}
		}
	})
	if err != nil {
		return a.GetDashboardState(), err
	}
	if !found {
		return a.GetDashboardState(), fmt.Errorf("未找到对应的子规则 (%s / %s)", appID, subRuleID)
	}
	a.tracker.CloseAllActive()
	a.syncTrayStatus()
	return a.GetDashboardState(), nil
}

// SetAutoStart toggles launch-on-login quickly from the header bar.
func (a *App) SetAutoStart(enabled bool) (DashboardState, error) {
	exe, _ := os.Executable()
	if err := sysproxy.SetAutoStart(enabled, exe); err != nil {
		return a.GetDashboardState(), err
	}
	_, err := a.store.Update(func(c *config.Config) {
		c.AutoStart = enabled
	})
	return a.GetDashboardState(), err
}

// UpdateSettings saves global proxy/interception settings, normalizes direct domains, and applies them live.
func (a *App) UpdateSettings(patch SettingsPatch) (DashboardState, error) {
	var cleanedDirect []string
	if patch.DirectDomains != nil {
		joined := strings.Join(patch.DirectDomains, ",")
		valid, invalid := router.ParseDomainList(joined)
		if len(invalid) > 0 {
			return a.GetDashboardState(), fmt.Errorf("直连豁免域名包含无效项：%s", strings.Join(invalid, ", "))
		}
		cleanedDirect = valid
	}

	prev := a.store.Get()
	next, err := a.store.Update(func(c *config.Config) {
		if patch.Theme != "" {
			c.Theme = patch.Theme
		}
		if patch.ListenPort > 0 && patch.ListenPort <= 65535 {
			c.ListenPort = patch.ListenPort
		}
		if patch.UpstreamMode == config.UpstreamBuiltin || patch.UpstreamMode == config.UpstreamExternal {
			c.UpstreamMode = patch.UpstreamMode
		}
		if patch.BuiltinMixedPort > 0 && patch.BuiltinMixedPort <= 65535 && patch.BuiltinMixedPort != c.ListenPort {
			c.BuiltinMixedPort = patch.BuiltinMixedPort
		}
		if strings.TrimSpace(patch.UpstreamAddr) != "" {
			c.UpstreamAddr = strings.TrimSpace(patch.UpstreamAddr)
		}
		c.InterceptMode = patch.InterceptMode
		c.BlockQUIC = patch.BlockQUIC
		c.FollowProcessTree = patch.FollowProcessTree
		c.AutoStart = patch.AutoStart
		c.SyncUserProxyEnv = patch.SyncUserProxyEnv
		c.BypassLAN = patch.BypassLAN
		if patch.SubRefreshHours >= 0 {
			c.SubRefreshHours = patch.SubRefreshHours
		}
		if patch.AutoSwitchOnFail != nil {
			c.AutoSwitchOnFail = config.BoolPtr(*patch.AutoSwitchOnFail)
		}
		if patch.ConnLogMode != "" {
			c.ConnLogMode = patch.ConnLogMode
		}
		if cleanedDirect != nil {
			c.DirectDomains = cleanedDirect
		}
	})
	if err != nil {
		return a.GetDashboardState(), err
	}

	if prev.Theme != next.Theme {
		a.applyWindowTheme(next.Theme)
	}
	if prev.AutoStart != next.AutoStart {
		exe, _ := os.Executable()
		_ = sysproxy.SetAutoStart(next.AutoStart, exe)
	}
	if prev.SyncUserProxyEnv && (!next.SyncUserProxyEnv || prev.ListenPort != next.ListenPort) {
		_ = a.sysProxy.SetUserEnv(false, prev.ListenPort)
	}
	if prev.UpstreamMode != next.UpstreamMode || prev.BuiltinMixedPort != next.BuiltinMixedPort {
		if next.UpstreamMode == config.UpstreamBuiltin && next.ActiveSubID != "" {
			a.notifyIfAutoSwitchResetOnReload("修改内置内核设置")
			if a.nodeHealth != nil {
				a.nodeHealth.ResetForManualSelection("")
			}
			if rerr := a.coreMgr.StartOrReload(); rerr != nil {
				a.recordPortOrRuntimeError("builtin", next.BuiltinMixedPort, rerr)
			} else {
				a.clearPortConflict("builtin")
			}
		} else if next.UpstreamMode == config.UpstreamExternal {
			a.coreMgr.Stop()
			a.clearPortConflict("builtin")
		}
	}

	applyErr := a.applyInterception(next)
	a.proxySrv.CheckUpstreamNow()
	a.syncTrayStatus()
	return a.GetDashboardState(), applyErr
}

// UpdateDirectDomains updates the global direct-exemption domain list directly (used by RuleEditorModal).
func (a *App) UpdateDirectDomains(domains []string) (DashboardState, error) {
	joined := strings.Join(domains, ",")
	valid, invalid := router.ParseDomainList(joined)
	if len(invalid) > 0 {
		return a.GetDashboardState(), fmt.Errorf("直连豁免域名包含无效项：%s", strings.Join(invalid, ", "))
	}
	_, err := a.store.Update(func(c *config.Config) {
		c.DirectDomains = valid
	})
	if err == nil {
		a.logger.Info("config", "已更新全局直连豁免名单（共 %d 条）", len(valid))
	}
	return a.GetDashboardState(), err
}

// SetChromeQUICPolicy writes (with original-value snapshot) or restores HKCU Chrome QuicAllowed policy.
func (a *App) SetChromeQUICPolicy(disable bool) (DashboardState, error) {
	if disable {
		if err := sysproxy.EnableChromeQUICDisable(a.store.RuntimeDir()); err != nil {
			a.logger.Warn("quic", "写入 Chrome QUIC 禁用策略失败: %v", err)
			return a.GetDashboardState(), err
		}
		_, _ = a.store.Update(func(c *config.Config) {
			c.DisableChromeQUIC = true
		})
		a.logger.Info("quic", "已记录快照并写入 Chrome 用户策略禁用 QUIC (HKCU QuicAllowed=0)，重启 Chrome 后生效；关闭分流/退出/卸载时将自动还原")
		return a.GetDashboardState(), nil
	}

	restored, err := sysproxy.RestoreChromeQUICFromSnapshot(a.store.RuntimeDir())
	if err != nil {
		a.logger.Warn("quic", "还原 Chrome QUIC 策略失败: %v", err)
		return a.GetDashboardState(), err
	}
	_, _ = a.store.Update(func(c *config.Config) {
		c.DisableChromeQUIC = false
	})
	if restored {
		a.logger.Info("quic", "已按快照还原 Chrome QUIC 策略")
	} else {
		a.logger.Info("quic", "Chrome QUIC 策略非 FlowGate 写入或已被外部修改，保持原状未改动")
	}
	return a.GetDashboardState(), nil
}

// RepairSystemProxy re-applies FlowGate's local listener to Windows System Proxy if overwritten externally.
func (a *App) RepairSystemProxy() (DashboardState, error) {
	cfg := a.store.Get()
	err := a.sysProxy.Enable(cfg.ListenPort)
	if err == nil {
		a.logger.Info("sysproxy", "已手动修复并恢复 FlowGate 系统代理接管 (127.0.0.1:%d)", cfg.ListenPort)
	}
	a.syncTrayStatus()
	return a.GetDashboardState(), err
}

// AutoDetectUpstream scans local external proxy ports and updates UpstreamAddr if found.
func (a *App) AutoDetectUpstream() (DashboardState, error) {
	cfg := a.store.Get()
	detected := sysproxy.DetectUpstreamCandidate(cfg.ListenPort)
	_, err := a.store.Update(func(c *config.Config) {
		c.UpstreamAddr = detected
	})
	a.proxySrv.CheckUpstreamNow()
	return a.GetDashboardState(), err
}

// SaveAppRuleWithOptions validates domains & duplicate executables, extracts & caches app icons, and saves the rule.
func (a *App) SaveAppRuleWithOptions(rule config.AppRule, moveConflicts bool) (SaveRuleResult, error) {
	rule.Name = strings.TrimSpace(rule.Name)
	if rule.ID == "" {
		rule.ID = fmt.Sprintf("app-%d", time.Now().UnixMilli())
	}

	// Validate & normalize sub-rule domains
	if rule.Mode == config.AppModeScoped {
		cleanedSR := make([]config.SubRule, 0, len(rule.SubRules))
		for _, sr := range rule.SubRules {
			valid, invalid := router.ParseDomainList(strings.Join(sr.Domains, ","))
			if len(invalid) > 0 {
				return SaveRuleResult{State: a.GetDashboardState()}, fmt.Errorf("子规则「%s」包含无效域名：%s", sr.Name, strings.Join(invalid, ", "))
			}
			if len(valid) == 0 {
				continue
			}
			sr.Name = strings.TrimSpace(sr.Name)
			if sr.Name == "" {
				sr.Name = "指定域名组"
			}
			sr.Domains = valid
			cleanedSR = append(cleanedSR, sr)
		}
		rule.SubRules = cleanedSR
	} else {
		rule.SubRules = []config.SubRule{}
	}

	// Hydrate icon from ExecutablePaths (or running process list) so icon persists when app is closed
	if len(rule.ExecutablePaths) > 0 {
		for _, p := range rule.ExecutablePaths {
			if ic := a.resolver.ExtractIcon(p); ic != "" {
				rule.IconDataURL = ic
				break
			}
		}
	}
	if rule.IconDataURL == "" {
		for _, exe := range rule.Executables {
			if dp := lookupInstalledExePath(exe); dp != "" {
				if ic := a.resolver.ExtractIcon(dp); ic != "" {
					rule.IconDataURL = ic
					break
				}
			}
		}
	}

	if rule.Name == "" {
		if len(rule.Executables) > 0 {
			base := filepath.Base(rule.Executables[0])
			rule.Name = strings.TrimSuffix(base, filepath.Ext(base))
		} else if len(rule.ExecutablePaths) > 0 {
			base := filepath.Base(rule.ExecutablePaths[0])
			rule.Name = strings.TrimSuffix(base, filepath.Ext(base))
		}
	}

	if strings.TrimSpace(rule.Subtitle) == "" {
		if rule.Mode == config.AppModeScoped {
			if rule.FallbackAction == config.ActionDirect {
				rule.Subtitle = "仅指定域名走代理（其余直连）"
			} else {
				rule.Subtitle = "按子规则分流（其余默认走代理）"
			}
		} else {
			rule.Subtitle = "整个应用走代理（全局直连豁免名单除外）"
		}
	}

	curCfg := a.store.Get()
	nextApps, warnings, verr := config.ValidateAndApplyAppRule(curCfg.Apps, rule, moveConflicts)
	if verr != nil {
		return SaveRuleResult{State: a.GetDashboardState()}, verr
	}

	_, err := a.store.Update(func(c *config.Config) {
		c.Apps = nextApps
	})
	return SaveRuleResult{
		State:    a.GetDashboardState(),
		Warnings: warnings,
	}, err
}

// ToggleAppRule enables or pauses routing for a specific app rule, enforcing duplicate-exe checks on re-enable.
func (a *App) ToggleAppRule(appID string, enabled bool) (DashboardState, error) {
	curCfg := a.store.Get()
	var target *config.AppRule
	for i := range curCfg.Apps {
		if curCfg.Apps[i].ID == appID {
			cp := curCfg.Apps[i]
			target = &cp
			break
		}
	}
	if target == nil {
		return a.GetDashboardState(), nil
	}
	if enabled {
		target.Enabled = true
		nextApps, _, verr := config.ValidateAndApplyAppRule(curCfg.Apps, *target, false)
		if verr != nil {
			return a.GetDashboardState(), verr
		}
		_, err := a.store.Update(func(c *config.Config) {
			c.Apps = nextApps
		})
		return a.GetDashboardState(), err
	}
	_, err := a.store.Update(func(c *config.Config) {
		for i := range c.Apps {
			if c.Apps[i].ID == appID {
				c.Apps[i].Enabled = false
				break
			}
		}
	})
	return a.GetDashboardState(), err
}

// DeleteAppRule removes an application rule by ID.
func (a *App) DeleteAppRule(appID string) (DashboardState, error) {
	_, err := a.store.Update(func(c *config.Config) {
		filtered := make([]config.AppRule, 0, len(c.Apps))
		for _, item := range c.Apps {
			if item.ID != appID {
				filtered = append(filtered, item)
			}
		}
		c.Apps = filtered
	})
	return a.GetDashboardState(), err
}

// RestoreBuiltinPresets merges missing built-in presets back into the list.
func (a *App) RestoreBuiltinPresets() (DashboardState, error) {
	presets := config.DefaultPresets()
	_, err := a.store.Update(func(c *config.Config) {
		existing := make(map[string]bool, len(c.Apps))
		for _, item := range c.Apps {
			existing[item.ID] = true
		}
		for _, p := range presets {
			if !existing[p.ID] {
				c.Apps = append([]config.AppRule{p}, c.Apps...)
			}
		}
	})
	go a.hydratePresetIcons()
	return a.GetDashboardState(), err
}

// ListRunningProcesses lists running executables on Windows (with optional system/WebView2 inclusion).
func (a *App) ListRunningProcesses(includeSystem bool) []proc.RunningApp {
	return a.resolver.ListRunningApps(includeSystem)
}

// PickExecutableFile opens a native Windows file picker for .exe selection and extracts its real icon.
func (a *App) PickExecutableFile() (proc.RunningApp, error) {
	if a.ctx == nil {
		return proc.RunningApp{}, fmt.Errorf("context not ready")
	}
	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择需要分流的应用程序 (.exe)",
		Filters: []runtime.FileFilter{
			{DisplayName: "Windows 应用程序 (*.exe)", Pattern: "*.exe"},
		},
	})
	if err != nil || selected == "" {
		return proc.RunningApp{}, err
	}
	base := filepath.Base(selected)
	gKey, gLabel := proc.ComputeInstallGroup(selected)
	return proc.RunningApp{
		Name:         base,
		DisplayTitle: strings.TrimSuffix(base, filepath.Ext(base)),
		ExePath:      selected,
		GroupKey:     gKey,
		GroupLabel:   gLabel,
		ProcessCount: 1,
		IconDataURL:  a.resolver.ExtractIcon(selected),
	}, nil
}

// CloseConnection disconnects a single active connection by its tracker ID.
func (a *App) CloseConnection(id uint64) bool {
	return a.tracker.CloseConnection(id)
}

// CloseActiveConnections disconnects open sockets so applications reconnect using the updated rules.
func (a *App) CloseActiveConnections() int {
	return a.tracker.CloseAllActive()
}

// ClearConnectionHistory clears closed connections from the live panel.
func (a *App) ClearConnectionHistory() DashboardState {
	a.tracker.ClearRecent()
	return a.GetDashboardState()
}

// OpenDataFolder opens the active data storage directory in Windows Explorer.
func (a *App) OpenDataFolder() error {
	return exec.Command("explorer.exe", a.store.DataDir()).Start()
}

// OpenLogFolder opens the FlowGate application logs directory (<dataDir>/logs) in Windows Explorer.
func (a *App) OpenLogFolder() error {
	return exec.Command("explorer.exe", a.store.LogsDir()).Start()
}

// OpenDriverFolder opens the WinDivert driver directory in Windows Explorer.
func (a *App) OpenDriverFolder() error {
	dir := divert.DriverDir()
	return exec.Command("explorer.exe", dir).Start()
}

// RequestAdminRestart launches an elevated instance of FlowGate and exits cleanly.
func (a *App) RequestAdminRestart() error {
	if err := divert.RelaunchElevated(); err != nil {
		return err
	}
	a.QuitApp()
	return nil
}
