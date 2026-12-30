import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  applyThemeToDOM,
  bridge,
  formatBytes,
  formatExpireDate,
  formatRate,
  getLatencyGrade,
  normalizeDomainToken,
} from './bridge';
import { ConnectionsView, type ConnRateInfo } from './components/ConnectionsView';
import { RuleEditorModal } from './components/RuleEditorModal';
import { SettingsView } from './components/SettingsView';
import { SubscriptionsView } from './components/SubscriptionsView';
import type { AppRule, DashboardState, RunningApp, SubItem, TelemetryState } from './types';

type ActiveTab = 'dashboard' | 'apps' | 'nodes' | 'connections' | 'settings';

interface SpeedPoint {
  down: number;
  up: number;
}

// Clean vector SVG matching Refined Concept C (F-Circuit)
function FlowGateLogoSVG() {
  return (
    <svg width="28" height="28" viewBox="0 0 1024 1024" aria-hidden="true" className="fg-logo-svg">
      <rect x="16" y="16" width="992" height="992" rx="220" fill="#1E222B" stroke="#384254" strokeWidth="24" />
      <rect x="332" y="244" width="384" height="104" fill="#22D3EE" />
      <circle cx="716" cy="296" r="88" fill="#22D3EE" />
      <rect x="332" y="508" width="316" height="104" fill="#FB923C" />
      <circle cx="648" cy="560" r="88" fill="#FB923C" />
      <path
        d="M 268 244 H 348 V 796 A 24 24 0 0 1 324 820 H 268 A 24 24 0 0 1 244 796 V 268 A 24 24 0 0 1 268 244 Z"
        fill="#F8FAFC"
      />
    </svg>
  );
}

function renderAppIcon(app: AppRule, compact = false) {
  if (app.iconDataUrl) {
    return (
      <img
        src={app.iconDataUrl}
        alt=""
        className={compact ? 'fg-app-real-icon is-compact' : 'fg-app-real-icon'}
      />
    );
  }
  const initial = (app.name.trim()[0] || 'A').toUpperCase();
  return (
    <div
      className={compact ? 'fg-app-icon is-compact' : 'fg-app-icon'}
      style={{ color: app.accent, backgroundColor: `${app.accent}18` }}
      aria-hidden="true"
    >
      <span className="fg-app-initial">{initial}</span>
    </div>
  );
}

function getAppModeBadge(app: AppRule): { label: string; tone: 'blue' | 'yellow' | 'gray' } {
  if (!app.enabled) {
    return { label: '直连', tone: 'gray' };
  }
  if (app.mode === 'all') {
    return { label: '整个应用走代理', tone: 'blue' };
  }
  return { label: '仅指定域名', tone: 'yellow' };
}

function SpeedSparkline({ history }: { history: SpeedPoint[] }) {
  if (history.length < 2) return null;
  const maxVal = Math.max(...history.map((p) => Math.max(p.down, p.up)));
  if (maxVal <= 0) return null;

  const width = 280;
  const height = 46;
  const padY = 4;
  const usableH = height - padY * 2;
  const stepX = width / (history.length - 1);

  const downCoords = history.map((p, i) => {
    const x = i * stepX;
    const y = height - padY - (p.down / maxVal) * usableH;
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  });

  const upCoords = history.map((p, i) => {
    const x = i * stepX;
    const y = height - padY - (p.up / maxVal) * usableH;
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  });

  const areaPath = `M 0,${height} L ${downCoords.join(' L ')} L ${width},${height} Z`;

  return (
    <div className="fg-sparkline-wrap" aria-hidden="true">
      <svg
        viewBox={`0 0 ${width} ${height}`}
        preserveAspectRatio="none"
        className="fg-sparkline-svg"
      >
        <defs>
          <linearGradient id="fgSparkDownGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="currentColor" stopOpacity="0.24" />
            <stop offset="100%" stopColor="currentColor" stopOpacity="0.01" />
          </linearGradient>
        </defs>
        <path d={areaPath} fill="url(#fgSparkDownGrad)" className="fg-spark-area" />
        <polyline
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinejoin="round"
          strokeLinecap="round"
          points={downCoords.join(' ')}
          className="fg-spark-down"
        />
        <polyline
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeDasharray="3 3"
          strokeLinejoin="round"
          strokeLinecap="round"
          points={upCoords.join(' ')}
          className="fg-spark-up"
        />
      </svg>
    </div>
  );
}

export default function App() {
  const [state, setState] = useState<DashboardState | null>(null);
  const [activeTab, setActiveTab] = useState<ActiveTab>('dashboard');
  const [appSearch, setAppSearch] = useState('');
  const [runningApps, setRunningApps] = useState<RunningApp[]>([]);
  const [speedHistory, setSpeedHistory] = useState<SpeedPoint[]>([]);
  const [connRates, setConnRates] = useState<Record<number, ConnRateInfo>>({});

  const [editorOpen, setEditorOpen] = useState(false);
  const [editingRule, setEditingRule] = useState<AppRule | null>(null);
  const [busyToggle, setBusyToggle] = useState(false);
  const [refreshingSub, setRefreshingSub] = useState(false);
  const [ruleToast, setRuleToast] = useState('');
  const [actionError, setActionError] = useState('');
  const [focusDirectDomains, setFocusDirectDomains] = useState(false);

  const prevConnBytesRef = useRef<Map<number, { up: number; down: number; ts: number }>>(new Map());

  const showToast = useCallback((msg: string) => {
    setRuleToast(msg);
    window.setTimeout(() => setRuleToast(''), 3200);
  }, []);

  const refreshRunningApps = useCallback(async () => {
    try {
      const list = await bridge.listRunningProcesses(false);
      setRunningApps(list);
    } catch {
      // ignore non-fatal process enumeration error
    }
  }, []);

  useEffect(() => {
    let mounted = true;
    bridge.getState().then((s) => {
      if (!mounted) return;
      applyThemeToDOM(s.config.theme || 'system');
      setState(s);
    });
    void refreshRunningApps();

    const procTimer = window.setInterval(() => {
      if (mounted) void refreshRunningApps();
    }, 12000);

    // P0-4: Telemetry ticks update live metrics ONLY without replacing state.config!
    const unsubTel = bridge.subscribeTelemetry((tel: TelemetryState) => {
      if (!mounted) return;
      setState((prev) => (prev ? { ...prev, ...tel } : prev));

      // Record real throughput samples (never fabricated)
      setSpeedHistory((prev) => {
        const next = [
          ...prev,
          {
            down: Math.max(0, tel.connections.speedDown || 0),
            up: Math.max(0, tel.connections.speedUp || 0),
          },
        ];
        return next.length > 30 ? next.slice(next.length - 30) : next;
      });

      // Compute real per-connection transfer rates from consecutive telemetry snapshots
      const now = Date.now();
      const prevMap = prevConnBytesRef.current;
      const nextMap = new Map<number, { up: number; down: number; ts: number }>();
      const nextRates: Record<number, ConnRateInfo> = {};
      for (const c of tel.connections.recentConns) {
        if (!c.active) continue;
        nextMap.set(c.id, { up: c.bytesUp, down: c.bytesDown, ts: now });
        const old = prevMap.get(c.id);
        if (old && now > old.ts) {
          const dt = (now - old.ts) / 1000;
          if (dt > 0.1) {
            nextRates[c.id] = {
              up: Math.max(0, Math.round((c.bytesUp - old.up) / dt)),
              down: Math.max(0, Math.round((c.bytesDown - old.down) / dt)),
            };
          }
        }
      }
      prevConnBytesRef.current = nextMap;
      setConnRates(nextRates);
    });

    // Explicit external config updates (e.g. from system tray menu or background sub refresh)
    const unsubCfg = bridge.subscribeConfigUpdated((full) => {
      if (!mounted) return;
      applyThemeToDOM(full.config.theme || 'system');
      setState(full);
    });

    return () => {
      mounted = false;
      window.clearInterval(procTimer);
      unsubTel();
      unsubCfg();
    };
  }, [refreshRunningApps]);

  const runningExeSet = useMemo(() => {
    const s = new Set<string>();
    for (const r of runningApps) {
      s.add(r.name.toLowerCase());
    }
    return s;
  }, [runningApps]);

  const activeConnAppIds = useMemo(() => {
    const ids = new Set<string>();
    const procs = new Set<string>();
    if (state) {
      for (const c of state.connections.recentConns) {
        if (!c.active) continue;
        if (c.appId) ids.add(c.appId);
        if (c.process) procs.add(c.process.toLowerCase());
      }
    }
    return { ids, procs };
  }, [state]);

  const isAppRunning = useCallback(
    (app: AppRule): boolean => {
      if (activeConnAppIds.ids.has(app.id)) return true;
      for (const exe of app.executables) {
        const low = exe.toLowerCase();
        if (runningExeSet.has(low) || activeConnAppIds.procs.has(low)) {
          return true;
        }
      }
      return false;
    },
    [runningExeSet, activeConnAppIds]
  );

  if (!state) {
    return (
      <main className="fg-loading">
        <p>正在加载 FlowGate 分流控制台...</p>
      </main>
    );
  }

  const {
    config,
    builtinCore,
    nodeHealth,
    chromeQuic,
    divert,
    connections,
    upstreamOk,
    upstreamLatency,
    coreRunning,
    sysProxyOverridden,
    sysProxyCurrent,
    portConflict,
    systemNotice,
    lastError,
  } = state;

  const isBuiltin = config.upstreamMode === 'builtin';
  const missingSub = isBuiltin && config.subs.length === 0;
  const activeSub: SubItem | undefined =
    config.subs.find((s) => s.id === config.activeSubId) ?? config.subs[0];

  const activeNodeName = isBuiltin
    ? builtinCore.activeNode || builtinCore.selectedMode || config.selectedNode || '未选择节点'
    : config.upstreamAddr || '未配置外部代理';

  const activeNodeItem = isBuiltin
    ? builtinCore.nodes.find((n) => n.name === builtinCore.activeNode || n.current)
    : undefined;

  const activeDelay = isBuiltin
    ? builtinCore.activeDelay
    : upstreamOk
    ? upstreamLatency
    : -1;
  const activeLatencyGrade = getLatencyGrade(activeDelay);

  const interceptLabel = divert.active
    ? '系统代理 + WinDivert QUIC 阻断'
    : chromeQuic?.policyDisabled
    ? '系统代理 · Chrome 已禁 QUIC'
    : '系统代理（QUIC 未接管）';

  const nodeUnhealthy =
    config.enabled && isBuiltin && nodeHealth?.status === 'unhealthy';
  const nodeAutoSwitched =
    config.enabled && isBuiltin && nodeHealth?.status === 'switched' && nodeHealth.autoSwitched;

  // Compute unified hero state (on / off / error) — shares exact signal with system tray icon
  let heroTone: 'on' | 'off' | 'error' = config.enabled ? 'on' : 'off';
  let heroTitle = config.enabled ? '分流开启中' : '分流已关闭';
  let heroErrorDetail = '';
  let heroAction: { label: string; onClick: () => void } | null = null;

  if (portConflict) {
    heroTone = 'error';
    heroTitle = '异常：端口冲突';
    heroErrorDetail = portConflict.message;
    heroAction = {
      label: `一键切换至空闲端口 ${portConflict.suggestedPort}`,
      onClick: async () => {
        const next = await bridge.applySuggestedPort(
          portConflict.role,
          portConflict.suggestedPort
        );
        setState(next);
        showToast(`已切换至空闲端口 ${portConflict.suggestedPort}`);
      },
    };
  } else if (config.enabled && sysProxyOverridden) {
    heroTone = 'error';
    heroTitle = '异常：系统代理被修改';
    heroErrorDetail = `当前系统代理指向 ${sysProxyCurrent || '其他程序'}，分流未生效`;
    heroAction = {
      label: '恢复 FlowGate 接管',
      onClick: () => void handleRepairSysProxy(),
    };
  } else if (config.enabled && missingSub) {
    heroTone = 'error';
    heroTitle = '异常：尚未导入订阅';
    heroErrorDetail = '导入订阅后即可由内置 Mihomo 内核提供代理节点';
    heroAction = {
      label: '前往导入订阅',
      onClick: () => setActiveTab('nodes'),
    };
  } else if (config.enabled && !coreRunning) {
    heroTone = 'error';
    heroTitle = '异常：本地服务未启动';
    heroErrorDetail = `本地分流监听端口 ${config.listenPort} 未就绪`;
    heroAction = {
      label: '前往设置检查',
      onClick: () => setActiveTab('settings'),
    };
  } else if (config.enabled && isBuiltin && !builtinCore.running) {
    heroTone = 'error';
    heroTitle = '异常：内置内核未运行';
    heroErrorDetail = builtinCore.lastError || '内置 Mihomo 内核未处于运行状态';
    heroAction = {
      label: '前往节点页检查',
      onClick: () => setActiveTab('nodes'),
    };
  } else if (config.enabled && !isBuiltin && !upstreamOk) {
    heroTone = 'error';
    heroTitle = '异常：上游代理不可达';
    heroErrorDetail = `外部上游 ${config.upstreamAddr} 当前无响应`;
    heroAction = {
      label: '检查上游设置',
      onClick: () => setActiveTab('settings'),
    };
  } else if (nodeUnhealthy && nodeHealth) {
    heroTone = 'error';
    heroTitle = nodeHealth.allNodesUnhealthy
      ? '异常：已探测候选节点均不可用'
      : '异常：当前节点拨号失败';
    heroErrorDetail = [
      nodeHealth.suggestion,
      nodeHealth.lastErrorSummary ? `最近错误：${nodeHealth.lastErrorSummary}` : '',
    ]
      .filter(Boolean)
      .join(' · ');
    heroAction = {
      label: '前往节点页切换',
      onClick: () => setActiveTab('nodes'),
    };
  } else if (config.enabled && lastError) {
    heroTone = 'error';
    heroTitle = '异常：运行出错';
    heroErrorDetail = lastError;
    heroAction = {
      label: '前往节点页检查',
      onClick: () => setActiveTab('nodes'),
    };
  }

  const heroSubtitleParts: string[] = [];
  if (missingSub) {
    heroSubtitleParts.push('待导入订阅');
  } else {
    heroSubtitleParts.push(activeNodeName);
    if (activeDelay > 0) {
      heroSubtitleParts.push(`${activeDelay} ms`);
    } else if (activeDelay < 0) {
      heroSubtitleParts.push('延迟超时');
    }
  }
  heroSubtitleParts.push(`${interceptLabel} (:${config.listenPort})`);

  async function handleMasterToggle(enabled: boolean) {
    if (enabled && missingSub) {
      setActiveTab('nodes');
      showToast('请先在节点页导入订阅后再开启分流');
      return;
    }
    setBusyToggle(true);
    try {
      const next = await bridge.setRoutingEnabled(enabled);
      setState(next);
    } catch {
      const s = await bridge.getState();
      setState(s);
    } finally {
      setBusyToggle(false);
    }
  }

  async function handleSaveRule(rule: AppRule, moveConflicts: boolean): Promise<string[]> {
    const res = await bridge.saveAppRule(rule, moveConflicts);
    setState(res.state);
    if (res.warnings && res.warnings.length > 0) {
      showToast(res.warnings.join('；'));
    }
    return res.warnings ?? [];
  }

  async function handleQuickDomainAction(
    appId: string,
    processName: string,
    host: string,
    action: 'proxy' | 'direct'
  ) {
    const norm = normalizeDomainToken(host);
    if (!norm.valid) return;
    const next = await bridge.quickAddDomainRule(appId, processName, norm.domain, action);
    setState(next);
    showToast(
      `已将 ${norm.domain} 加入${action === 'proxy' ? '代理' : '直连'}名单并断开旧连接重连`
    );
  }

  async function handleAppToggle(appId: string, enabled: boolean) {
    setActionError('');
    try {
      const next = await bridge.toggleAppRule(appId, enabled);
      setState(next);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      setActionError(msg || '无法切换该规则状态');
      const latest = await bridge.getState();
      setState(latest);
    }
  }

  async function handleDeleteApp(appId: string) {
    const next = await bridge.deleteAppRule(appId);
    setState(next);
  }

  async function handleRepairSysProxy() {
    const next = await bridge.repairSystemProxy();
    setState(next);
    showToast('已恢复 FlowGate 系统代理接管');
  }

  async function handleRefreshActiveSub() {
    if (!activeSub || !activeSub.url) return;
    setRefreshingSub(true);
    try {
      const next = await bridge.refreshSubscription(activeSub.id);
      setState(next);
      showToast(`订阅「${activeSub.name}」已更新`);
    } catch {
      const s = await bridge.getState();
      setState(s);
      showToast('订阅更新失败，已保留原有节点');
    } finally {
      setRefreshingSub(false);
    }
  }

  async function handleCloseConnection(id: number) {
    await bridge.closeConnection(id);
    const next = await bridge.getState();
    setState(next);
    showToast('已断开该连接');
  }

  async function handleCloseAllConnections() {
    const n = await bridge.closeActiveConnections();
    const next = await bridge.getState();
    setState(next);
    showToast(`已断开 ${n} 条活跃连接，后续请求将按最新规则重连`);
  }

  async function handleUpdateDirectDomains(domains: string[]) {
    const next = await bridge.updateDirectDomains(domains);
    setState(next);
    showToast(`全局直连豁免名单已更新（共 ${next.config.directDomains.length} 条）`);
  }

  async function handleClearHistory() {
    const next = await bridge.clearConnectionHistory();
    setState(next);
    showToast('已清空已结束的连接历史');
  }

  const appSearchLower = appSearch.trim().toLowerCase();
  const filteredApps = config.apps.filter((app) => {
    if (!appSearchLower) return true;
    return (
      app.name.toLowerCase().includes(appSearchLower) ||
      app.executables.some((e) => e.toLowerCase().includes(appSearchLower)) ||
      app.subtitle.toLowerCase().includes(appSearchLower)
    );
  });

  const realNodeCount = builtinCore.nodes.filter((n) => !n.isBanner).length;

  return (
    <div className="fg-shell">
      <header className="fg-topbar">
        <div className="fg-brand-cluster">
          <FlowGateLogoSVG />
          <div className="fg-brand-meta">
            <h1 className="fg-wordmark">FlowGate</h1>
            <span className="fg-version-pill fg-num">v{state.version}</span>
          </div>
        </div>

        <div className="fg-topbar-right">
          <label className="fg-autostart-check">
            <input
              type="checkbox"
              checked={config.autoStart}
              onChange={async (e) => {
                const next = await bridge.setAutoStart(e.target.checked);
                setState(next);
              }}
            />
            <span>开机静默自启</span>
          </label>
        </div>
      </header>

      {systemNotice && (
        <div className="fg-alert-bar" role="status">
          <span>{systemNotice}</span>
          <button
            type="button"
            className="fg-btn-quiet fg-btn-sm"
            onClick={async () => {
              const next = await bridge.dismissNotice();
              setState(next);
            }}
          >
            知道了
          </button>
        </div>
      )}

      {activeTab !== 'dashboard' && portConflict && (
        <div className="fg-alert-bar fg-alert-error" role="alert">
          <span>{portConflict.message}</span>
          <button
            type="button"
            className="fg-btn-quiet fg-btn-sm"
            onClick={async () => {
              const next = await bridge.applySuggestedPort(
                portConflict.role,
                portConflict.suggestedPort
              );
              setState(next);
              showToast(`已切换至空闲端口 ${portConflict.suggestedPort}`);
            }}
          >
            一键切换至空闲端口 {portConflict.suggestedPort}
          </button>
        </div>
      )}

      {activeTab !== 'dashboard' && sysProxyOverridden && config.enabled && (
        <div className="fg-alert-bar" role="status">
          <span>
            检测到 Windows 系统代理被其他程序修改为 <strong className="fg-num">{sysProxyCurrent}</strong>。
          </span>
          <button type="button" className="fg-btn-quiet fg-btn-sm" onClick={handleRepairSysProxy}>
            恢复 FlowGate 接管
          </button>
        </div>
      )}

      {nodeAutoSwitched && nodeHealth && (
        <div className="fg-alert-bar" role="status">
          <span>
            已从故障节点「<strong>{nodeHealth.switchedFrom}</strong>」临时自动切换至「
            <strong>{nodeHealth.switchedTo}</strong>」
            {nodeHealth.switchReason ? `（${nodeHealth.switchReason}）` : ''}；您的固定选点配置仍为「
            <strong>{nodeHealth.userSelectedMode || config.selectedNode}</strong>」（刷新订阅、改设置或重启内核后会恢复原选点）。
          </span>
          <div className="fg-driver-actions">
            {nodeHealth.switchedTo && (
              <button
                type="button"
                className="fg-btn-quiet fg-btn-sm"
                onClick={async () => {
                  const next = await bridge.selectProxyNode(nodeHealth.switchedTo!);
                  setState(next);
                  showToast(`已将固定节点更新为「${nodeHealth.switchedTo}」`);
                }}
              >
                固定使用此健康节点
              </button>
            )}
            <button
              type="button"
              className="fg-btn-quiet fg-btn-sm"
              onClick={async () => {
                const next = await bridge.dismissNodeHealthNotice();
                setState(next);
              }}
            >
              知道了
            </button>
          </div>
        </div>
      )}

      {actionError && (
        <div className="fg-alert-bar fg-alert-error" role="alert">
          <span>{actionError}</span>
          <button
            type="button"
            className="fg-btn-quiet fg-btn-sm"
            onClick={() => setActionError('')}
          >
            知道了
          </button>
        </div>
      )}

      {ruleToast && (
        <div className="fg-toast-float" role="status">
          <span>{ruleToast}</span>
        </div>
      )}

      <main className="fg-workspace">
        {activeTab === 'dashboard' && (
          <div className="fg-page-container fg-dashboard-page">
            {/* Hero Status Card */}
            <section
              className={`fg-hero-card is-${heroTone}`}
              aria-label="分流总控状态"
            >
              <div className="fg-hero-main">
                <div className="fg-hero-left">
                  <div className="fg-hero-title-row">
                    <span className={`fg-hero-indicator is-${heroTone}`} aria-hidden="true" />
                    <h2 className="fg-hero-status">{heroTitle}</h2>
                  </div>
                  <p className="fg-hero-sub fg-num">{heroSubtitleParts.join(' · ')}</p>
                  {heroErrorDetail && <p className="fg-hero-err-detail">{heroErrorDetail}</p>}
                  {heroAction && (
                    <div className="fg-hero-action-row">
                      <button
                        type="button"
                        className="fg-hero-action-btn"
                        onClick={heroAction.onClick}
                      >
                        {heroAction.label}
                      </button>
                    </div>
                  )}
                </div>

                <div className="fg-hero-right">
                  <label className="fg-hero-switch-wrap">
                    <input
                      type="checkbox"
                      role="switch"
                      className="fg-hero-switch"
                      checked={config.enabled}
                      disabled={busyToggle}
                      onChange={(e) => void handleMasterToggle(e.target.checked)}
                      aria-label="总分流开关"
                    />
                  </label>
                </div>
              </div>
            </section>

            {/* Dashboard 2-column Card Grid */}
            <div className="fg-dash-grid">
              {/* Card 1: Real-time Speed */}
              <article className="fg-card fg-speed-card" aria-label="实时速率">
                <div className="fg-card-head">
                  <span className="fg-card-title">实时速率</span>
                  <span className="fg-card-head-meta fg-num">
                    活跃 {connections.activeTotal} 连接
                  </span>
                </div>

                <div className="fg-speed-primary fg-num">
                  <span className="fg-speed-arrow is-down" aria-hidden="true">↓</span>
                  <span className="fg-speed-big">{formatRate(connections.speedDown)}</span>
                </div>

                <div className="fg-speed-meta-row fg-num">
                  <span className="fg-speed-up">
                    ↑ 上传 {formatRate(connections.speedUp)}
                  </span>
                  <span className="fg-speed-total">
                    本次累计 ↓ {formatBytes(connections.totalDown)} · ↑ {formatBytes(connections.totalUp)}
                  </span>
                </div>

                <SpeedSparkline history={speedHistory} />
              </article>

              {/* Card 2: Current Node (clickable -> Nodes tab) */}
              <article
                className="fg-card fg-node-card is-clickable"
                role="button"
                tabIndex={0}
                onClick={() => setActiveTab('nodes')}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    setActiveTab('nodes');
                  }
                }}
                aria-label="当前节点，点击进入节点页"
              >
                <div className="fg-card-head">
                  <span className="fg-card-title">当前节点</span>
                  <span className="fg-card-link-cue">切换节点 →</span>
                </div>

                <div className="fg-node-card-body">
                  <div className="fg-node-card-name" title={activeNodeName}>
                    {activeNodeName}
                  </div>

                  <div className="fg-node-card-meta-row">
                    <span className="fg-node-card-group">
                      {isBuiltin
                        ? `策略组：${builtinCore.selectedMode || config.selectedNode || '自动选择'}${
                            activeNodeItem?.type ? ` · ${activeNodeItem.type}` : ''
                          }`
                        : '外部上游代理模式'}
                    </span>

                    <span className={`fg-latency-pill fg-num is-${activeLatencyGrade.tier}`}>
                      {activeLatencyGrade.label}
                    </span>
                  </div>

                  {isBuiltin && nodeHealth?.aggregatedErrors && nodeHealth.aggregatedErrors.length > 0 && (
                    <div className="fg-agg-error-pill" title={nodeHealth.aggregatedErrors[0].summary}>
                      <span className="fg-agg-count fg-num">
                        ×{nodeHealth.aggregatedErrors[0].count}
                      </span>
                      <span className="fg-agg-text">
                        {nodeHealth.aggregatedErrors[0].node} ·{' '}
                        {new Date(nodeHealth.aggregatedErrors[0].lastSeenAt).toLocaleTimeString('zh-CN', {
                          hour12: false,
                        })}{' '}
                        · {nodeHealth.aggregatedErrors[0].summary}
                      </span>
                    </div>
                  )}
                </div>
              </article>

              {/* Card 3: App Split-Tunneling (Full Row) */}
              <article className="fg-card fg-apps-dash-card is-full-row" aria-label="应用分流">
                <div className="fg-card-head">
                  <div className="fg-card-head-group">
                    <span className="fg-card-title">应用分流</span>
                    <span className="fg-card-head-meta fg-num">
                      {config.apps.filter((a) => a.enabled).length} / {config.apps.length} 启用
                    </span>
                  </div>

                  <div className="fg-card-head-actions">
                    <button
                      type="button"
                      className="fg-text-action"
                      onClick={() => setActiveTab('apps')}
                    >
                      管理全部
                    </button>
                    <button
                      type="button"
                      className="fg-btn-primary fg-btn-sm"
                      onClick={() => {
                        setEditingRule(null);
                        setEditorOpen(true);
                      }}
                    >
                      + 添加应用
                    </button>
                  </div>
                </div>

                {config.apps.length > 0 ? (
                  <div className="fg-dash-app-list">
                    {config.apps.map((app) => {
                      const badge = getAppModeBadge(app);
                      const running = isAppRunning(app);
                      return (
                        <div
                          key={app.id}
                          className={`fg-dash-app-item ${!app.enabled ? 'is-paused' : ''}`}
                          role="button"
                          tabIndex={0}
                          onClick={() => {
                            setEditingRule(app);
                            setEditorOpen(true);
                          }}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault();
                              setEditingRule(app);
                              setEditorOpen(true);
                            }
                          }}
                        >
                          <div className="fg-dash-app-left">
                            <div className="fg-app-icon-status-wrap">
                              {renderAppIcon(app, true)}
                              <span
                                className={`fg-run-dot ${running ? 'is-running' : 'is-idle'}`}
                                title={running ? '运行中' : '未运行'}
                                aria-label={running ? '运行中' : '未运行'}
                              />
                            </div>
                            <div className="fg-dash-app-texts">
                              <div className="fg-dash-app-title-line">
                                <span className="fg-app-name">{app.name}</span>
                                <span className={`fg-mode-badge is-${badge.tone}`}>
                                  {badge.label}
                                </span>
                              </div>
                              <span className="fg-app-sub" title={app.executables.join(', ')}>
                                {app.executables.slice(0, 2).join(', ')}
                                {app.executables.length > 2
                                  ? ` 等 ${app.executables.length} 个进程`
                                  : ''}
                              </span>
                            </div>
                          </div>

                          <div
                            className="fg-dash-app-right"
                            onClick={(e) => e.stopPropagation()}
                          >
                            <input
                              type="checkbox"
                              role="switch"
                              className="fg-switch"
                              checked={app.enabled}
                              onChange={(e) => void handleAppToggle(app.id, e.target.checked)}
                              aria-label={`启用 ${app.name} 分流规则`}
                            />
                          </div>
                        </div>
                      );
                    })}
                  </div>
                ) : (
                  <div className="fg-empty-box">
                    <p>当前未配置任何应用规则，所有应用连接均保持直连。</p>
                    <button
                      type="button"
                      className="fg-btn-quiet"
                      onClick={async () => {
                        const next = await bridge.restoreBuiltinPresets();
                        setState(next);
                      }}
                    >
                      恢复默认应用预设
                    </button>
                  </div>
                )}
              </article>

              {/* Card 4: Subscription Card */}
              <article className="fg-card fg-sub-dash-card is-full-row" aria-label="订阅信息">
                <div className="fg-card-head">
                  <span className="fg-card-title">当前订阅</span>
                  <button
                    type="button"
                    className="fg-text-action"
                    onClick={() => setActiveTab(isBuiltin ? 'nodes' : 'settings')}
                  >
                    {isBuiltin ? '管理订阅 →' : '上游设置 →'}
                  </button>
                </div>

                {!isBuiltin ? (
                  <div className="fg-sub-dash-body">
                    <div>
                      <div className="fg-sub-dash-name">串联外部上游代理</div>
                      <p className="fg-app-sub fg-num">
                        当前使用外部代理地址 {config.upstreamAddr}（{upstreamOk ? '可达' : '无响应'}）
                      </p>
                    </div>
                    <button
                      type="button"
                      className="fg-btn-quiet"
                      onClick={() => setActiveTab('settings')}
                    >
                      修改上游配置
                    </button>
                  </div>
                ) : activeSub ? (
                  <div className="fg-sub-dash-body">
                    <div className="fg-sub-dash-info">
                      <div className="fg-sub-dash-title-line">
                        <span className="fg-sub-dash-name">{activeSub.name}</span>
                        <span className="fg-pill-badge is-gray fg-num">
                          {activeSub.nodeCount} 个节点
                        </span>
                      </div>
                      <div className="fg-sub-dash-meta fg-num">
                        {activeSub.totalBytes > 0 && (
                          <span>
                            剩余流量{' '}
                            <strong>
                              {formatBytes(
                                Math.max(
                                  0,
                                  activeSub.totalBytes -
                                    (activeSub.uploadBytes + activeSub.downloadBytes)
                                )
                              )}
                            </strong>{' '}
                            / {formatBytes(activeSub.totalBytes)}
                          </span>
                        )}
                        {activeSub.expireUnix > 0 && (
                          <span>{formatExpireDate(activeSub.expireUnix)}</span>
                        )}
                        <span>更新于 {activeSub.updatedAt}</span>
                      </div>
                      {activeSub.lastError && (
                        <p className="fg-inline-err">{activeSub.lastError}</p>
                      )}
                    </div>

                    <div className="fg-sub-dash-actions">
                      {activeSub.url && (
                        <button
                          type="button"
                          className="fg-btn-quiet"
                          disabled={refreshingSub}
                          onClick={() => void handleRefreshActiveSub()}
                        >
                          {refreshingSub ? '更新中...' : '更新订阅'}
                        </button>
                      )}
                    </div>
                  </div>
                ) : (
                  <div className="fg-sub-dash-body">
                    <div>
                      <div className="fg-sub-dash-name">尚未导入订阅</div>
                      <p className="fg-app-sub">
                        导入在线订阅链接或本地 YAML 配置后，即可自动拉取节点并开启分流。
                      </p>
                    </div>
                    <button
                      type="button"
                      className="fg-btn-primary fg-btn-sm"
                      onClick={() => setActiveTab('nodes')}
                    >
                      + 导入订阅
                    </button>
                  </div>
                )}
              </article>
            </div>
          </div>
        )}

        {activeTab === 'apps' && (
          <section className="fg-page-container fg-apps-page" aria-labelledby="apps-page-heading">
            <div className="fg-page-header">
              <div>
                <h2 id="apps-page-heading" className="fg-page-title">
                  应用分流规则
                </h2>
                <p className="fg-page-subtitle">
                  按进程配置「整个应用走代理」或「仅指定域名走代理」，未列出的应用全部保持直连。
                </p>
              </div>

              <div className="fg-page-actions">
                <button
                  type="button"
                  className="fg-btn-quiet"
                  onClick={async () => {
                    const next = await bridge.restoreBuiltinPresets();
                    setState(next);
                    showToast('已补全默认应用预设');
                  }}
                >
                  补全默认预设
                </button>
                <button
                  type="button"
                  className="fg-btn-primary"
                  onClick={() => {
                    setEditingRule(null);
                    setEditorOpen(true);
                  }}
                >
                  + 添加应用
                </button>
              </div>
            </div>

            <div className="fg-card fg-apps-full-card">
              <div className="fg-apps-toolbar">
                <div className="fg-search-box">
                  <svg
                    className="fg-search-icon"
                    width="15"
                    height="15"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="2"
                    aria-hidden="true"
                  >
                    <circle cx="11" cy="11" r="8" />
                    <path d="m21 21-4.3-4.3" strokeLinecap="round" />
                  </svg>
                  <input
                    type="search"
                    className="fg-input fg-search-input"
                    placeholder="按应用名称或进程名筛选..."
                    value={appSearch}
                    onChange={(e) => setAppSearch(e.target.value)}
                  />
                </div>
                <span className="fg-card-head-meta fg-num">
                  共 {filteredApps.length} 条规则
                </span>
              </div>

              <div className="fg-app-list">
                {filteredApps.map((app) => {
                  const badge = getAppModeBadge(app);
                  const running = isAppRunning(app);
                  return (
                    <div
                      key={app.id}
                      className={`fg-app-row ${!app.enabled ? 'is-paused' : ''}`}
                    >
                      <div className="fg-app-icon-status-wrap">
                        {renderAppIcon(app)}
                        <span
                          className={`fg-run-dot ${running ? 'is-running' : 'is-idle'}`}
                          title={running ? '运行中' : '未运行'}
                        />
                      </div>

                      <div className="fg-app-info">
                        <div className="fg-app-title-line">
                          <span className="fg-app-name">{app.name}</span>
                          <span className={`fg-mode-badge is-${badge.tone}`}>{badge.label}</span>
                          <span className="fg-app-exes" title={app.executables.join(', ')}>
                            {app.executables.slice(0, 2).join(', ')}
                            {app.executables.length > 2
                              ? ` 等 ${app.executables.length} 个进程`
                              : ''}
                          </span>
                        </div>
                        <p className="fg-app-sub">
                          {app.mode === 'scoped'
                            ? app.fallbackAction === 'direct'
                              ? `仅指定域名走代理（共 ${app.subRules.reduce(
                                  (n, r) => n + r.domains.length,
                                  0
                                )} 个域名，其余直连）`
                              : '按域名子规则分流（其余默认走代理）'
                            : '整个应用走代理（全局直连豁免名单除外）'}
                        </p>
                      </div>

                      <div className="fg-app-actions">
                        <button
                          type="button"
                          className="fg-row-action"
                          onClick={() => {
                            setEditingRule(app);
                            setEditorOpen(true);
                          }}
                        >
                          编辑规则
                        </button>
                        <button
                          type="button"
                          className="fg-row-action fg-row-remove"
                          onClick={() => void handleDeleteApp(app.id)}
                          aria-label={`移除 ${app.name}`}
                        >
                          移除
                        </button>
                        <input
                          type="checkbox"
                          role="switch"
                          className="fg-switch"
                          checked={app.enabled}
                          onChange={(e) => void handleAppToggle(app.id, e.target.checked)}
                          aria-label={`启用 ${app.name} 分流规则`}
                        />
                      </div>
                    </div>
                  );
                })}

                {filteredApps.length === 0 && (
                  <div className="fg-empty-box">
                    <p>
                      {appSearchLower
                        ? '没有匹配当前关键词的应用规则。'
                        : '当前列表为空，所有应用连接均保持直连。'}
                    </p>
                    {!appSearchLower && (
                      <button
                        type="button"
                        className="fg-btn-quiet"
                        onClick={async () => {
                          const next = await bridge.restoreBuiltinPresets();
                          setState(next);
                        }}
                      >
                        恢复默认应用预设
                      </button>
                    )}
                  </div>
                )}
              </div>

              <footer className="fg-card-footer">
                <span>
                  Windows x64 v{state.version} · {state.portable ? '便携模式' : '安装模式'} · 关窗驻留托盘
                </span>
                <button
                  type="button"
                  className="fg-text-action"
                  onClick={() => {
                    setFocusDirectDomains(true);
                    setActiveTab('settings');
                  }}
                >
                  管理全局直连豁免名单 →
                </button>
              </footer>
            </div>
          </section>
        )}

        {activeTab === 'nodes' && (
          <SubscriptionsView state={state} onStateChange={setState} />
        )}

        {activeTab === 'connections' && (
          <ConnectionsView
            state={state}
            connRates={connRates}
            runningApps={runningApps}
            onQuickDomainAction={handleQuickDomainAction}
            onCloseConnection={handleCloseConnection}
            onCloseAllConnections={handleCloseAllConnections}
            onClearHistory={handleClearHistory}
            onGoDashboard={() => setActiveTab('dashboard')}
          />
        )}

        {activeTab === 'settings' && (
          <SettingsView
            state={state}
            onStateChange={setState}
            focusDirectDomains={focusDirectDomains}
            onClearFocusDirectDomains={() => setFocusDirectDomains(false)}
          />
        )}
      </main>

      {/* Floating Bottom Capsule Navigation */}
      <nav className="fg-capsule-dock" aria-label="主导航">
        <div className="fg-capsule-nav" role="tablist">
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'dashboard'}
            className={`fg-capsule-item ${activeTab === 'dashboard' ? 'is-active' : ''}`}
            onClick={() => setActiveTab('dashboard')}
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
              <rect x="3" y="3" width="8" height="8" rx="2" />
              <rect x="13" y="3" width="8" height="5" rx="2" />
              <rect x="13" y="10" width="8" height="11" rx="2" />
              <rect x="3" y="13" width="8" height="8" rx="2" />
            </svg>
            <span>仪表盘</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'apps'}
            className={`fg-capsule-item ${activeTab === 'apps' ? 'is-active' : ''}`}
            onClick={() => setActiveTab('apps')}
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
              <rect x="3" y="4" width="18" height="16" rx="3" />
              <path d="M8 10h8M8 14h5" strokeLinecap="round" />
            </svg>
            <span>应用</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'nodes'}
            className={`fg-capsule-item ${activeTab === 'nodes' ? 'is-active' : ''}`}
            onClick={() => setActiveTab('nodes')}
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
              <circle cx="12" cy="12" r="9" />
              <path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" />
            </svg>
            <span>节点</span>
            {realNodeCount > 0 && <span className="fg-capsule-count fg-num">{realNodeCount}</span>}
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'connections'}
            className={`fg-capsule-item ${activeTab === 'connections' ? 'is-active' : ''}`}
            onClick={() => setActiveTab('connections')}
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
              <path d="M4 12h4l3-7 4 14 3-7h2" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>连接</span>
            {connections.activeTotal > 0 && (
              <span className="fg-capsule-count fg-num">{connections.activeTotal}</span>
            )}
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'settings'}
            className={`fg-capsule-item ${activeTab === 'settings' ? 'is-active' : ''}`}
            onClick={() => setActiveTab('settings')}
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
              <circle cx="12" cy="12" r="3" />
              <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z" />
            </svg>
            <span>设置</span>
          </button>
        </div>
      </nav>

      <RuleEditorModal
        open={editorOpen}
        initialRule={editingRule}
        allRules={config.apps}
        directDomains={config.directDomains}
        bypassLan={config.bypassLan}
        onClose={() => setEditorOpen(false)}
        onSave={handleSaveRule}
        onUpdateDirectDomains={handleUpdateDirectDomains}
        onManageDirectDomains={() => {
          setFocusDirectDomains(true);
          setActiveTab('settings');
        }}
      />
    </div>
  );
}
