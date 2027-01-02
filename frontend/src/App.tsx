import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  applyBackdropToDOM,
  applyThemeToDOM,
  bridge,
  formatBytes,
  formatRate,
  getLatencyGrade,
  normalizeDomainToken,
} from './bridge';
import { ConnectionsView, type ConnRateInfo } from './components/ConnectionsView';
import {
  FluentArrowDownIcon,
  FluentArrowUpIcon,
  FluentChevronIcon,
  FluentChevronRightIcon,
  FluentConnectionsIcon,
  FluentLayersIcon,
  FluentMoreIcon,
  FluentNodesIcon,
  FluentOverviewIcon,
  FluentPlusIcon,
  FluentPulseIcon,
  FluentRefreshIcon,
  FluentRulesIcon,
  FluentSearchIcon,
  FluentSettingsIcon,
  FluentShieldIcon,
  FluentSubscriptionsIcon,
  FluentSunMoonIcon,
} from './components/Icons';
import { NodesView } from './components/NodesView';
import { RuleEditorModal } from './components/RuleEditorModal';
import { SettingsView } from './components/SettingsView';
import { SubscriptionsView } from './components/SubscriptionsView';
import type {
  AppRule,
  DashboardState,
  RouteAction,
  RuleHitStats,
  RunningApp,
  SubRule,
  TelemetryState,
} from './types';

type ActiveTab = 'overview' | 'nodes' | 'rules' | 'connections' | 'subscriptions' | 'settings';

interface SpeedPoint {
  down: number;
  up: number;
}

function FlowGateLogoSVG() {
  return (
    <svg width="26" height="26" viewBox="0 0 1024 1024" aria-hidden="true" className="fg-logo-svg">
      <defs>
        <linearGradient id="fgLogoBg" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#0078D4" />
          <stop offset="100%" stopColor="#2563EB" />
        </linearGradient>
      </defs>
      <rect x="24" y="24" width="976" height="976" rx="220" fill="url(#fgLogoBg)" />
      <rect x="348" y="264" width="356" height="96" rx="48" fill="#67E8F9" />
      <circle cx="720" cy="312" r="72" fill="#67E8F9" />
      <rect x="348" y="512" width="280" height="96" rx="48" fill="#FFFFFF" fillOpacity="0.92" />
      <circle cx="640" cy="560" r="68" fill="#FDBA74" />
      <path
        d="M 276 264 H 360 V 780 A 32 32 0 0 1 328 812 H 276 A 32 32 0 0 1 244 780 V 296 A 32 32 0 0 1 276 264 Z"
        fill="#FFFFFF"
      />
    </svg>
  );
}

function renderAppIcon(app: AppRule, size: 'md' | 'sm' = 'md') {
  if (app.iconDataUrl) {
    return (
      <img
        src={app.iconDataUrl}
        alt=""
        className={`fg-app-real-icon is-${size}`}
      />
    );
  }
  const initial = (app.name.trim()[0] || 'A').toUpperCase();
  const color = app.accent || '#0067C0';
  return (
    <div
      className={`fg-app-fallback-icon is-${size}`}
      style={{ color, backgroundColor: `${color}1C` }}
      aria-hidden="true"
    >
      <span>{initial}</span>
    </div>
  );
}

function getSubGroupBadgeColor(sr: SubRule): { bg: string; fg: string; glyph: string } {
  const n = sr.name.toLowerCase();
  if (n.includes('google') || n.includes('youtube')) {
    return { bg: 'rgba(234, 67, 53, 0.14)', fg: '#EA4335', glyph: 'G' };
  }
  if (n.includes('github') || n.includes('开发')) {
    return { bg: 'rgba(99, 102, 241, 0.16)', fg: '#818CF8', glyph: '</>' };
  }
  if (n.includes('ai') || n.includes('模型') || n.includes('接口')) {
    return { bg: 'rgba(139, 92, 246, 0.16)', fg: '#A78BFA', glyph: '✦' };
  }
  if (n.includes('社交') || n.includes('资讯')) {
    return { bg: 'rgba(14, 165, 233, 0.16)', fg: '#38BDF8', glyph: '@' };
  }
  return { bg: 'rgba(0, 103, 192, 0.14)', fg: '#3B82F6', glyph: '◎' };
}

function buildSmoothCurvePath(
  points: { x: number; y: number }[],
  minY: number,
  maxY: number
): string {
  if (points.length === 0) return '';
  if (points.length === 1) return `M ${points[0].x.toFixed(1)},${points[0].y.toFixed(1)}`;
  const clampY = (y: number) => Math.min(maxY, Math.max(minY, y));
  let d = `M ${points[0].x.toFixed(1)},${points[0].y.toFixed(1)}`;
  for (let i = 0; i < points.length - 1; i++) {
    const p0 = points[Math.max(0, i - 1)];
    const p1 = points[i];
    const p2 = points[i + 1];
    const p3 = points[Math.min(points.length - 1, i + 2)];
    const cp1x = p1.x + (p2.x - p0.x) / 6;
    const cp1y = clampY(p1.y + (p2.y - p0.y) / 6);
    const cp2x = p2.x - (p3.x - p1.x) / 6;
    const cp2y = clampY(p2.y - (p3.y - p1.y) / 6);
    d += ` C ${cp1x.toFixed(1)},${cp1y.toFixed(1)} ${cp2x.toFixed(1)},${cp2y.toFixed(1)} ${p2.x.toFixed(1)},${p2.y.toFixed(1)}`;
  }
  return d;
}

function TrafficAreaChart({ history }: { history: SpeedPoint[] }) {
  const padded = useMemo(() => {
    const targetLen = 30;
    if (history.length >= targetLen) return history.slice(history.length - targetLen);
    const padCount = targetLen - history.length;
    const zeros: SpeedPoint[] = Array.from({ length: padCount }, () => ({ down: 0, up: 0 }));
    return [...zeros, ...history];
  }, [history]);

  const rawMax = Math.max(...padded.map((p) => Math.max(p.down, p.up)), 0);
  // Nice dynamic upper scale (minimum 100 KB/s so zero traffic renders as a calm flat baseline)
  const scaleMax = rawMax > 0 ? Math.max(rawMax * 1.25, 16 * 1024) : 100 * 1024;

  const width = 680;
  const height = 148;
  const padTop = 14;
  const padBottom = 10;
  const usableH = height - padTop - padBottom;
  const stepX = width / (padded.length - 1);

  const downPts = padded.map((p, i) => ({
    x: i * stepX,
    y: height - padBottom - Math.min(1, p.down / scaleMax) * usableH,
  }));
  const upPts = padded.map((p, i) => ({
    x: i * stepX,
    y: height - padBottom - Math.min(1, p.up / scaleMax) * usableH,
  }));

  const baseY = height - padBottom;
  const downLine = buildSmoothCurvePath(downPts, padTop, baseY);
  const upLine = buildSmoothCurvePath(upPts, padTop, baseY);
  const downArea = `${downLine} L ${width},${baseY} L 0,${baseY} Z`;
  const upArea = `${upLine} L ${width},${baseY} L 0,${baseY} Z`;

  return (
    <div className="fg-chart-shell">
      <div className="fg-chart-y-labels fg-num" aria-hidden="true">
        <span>{formatRate(Math.round(scaleMax))}</span>
        <span>{formatRate(Math.round(scaleMax / 2))}</span>
        <span>0 B/s</span>
      </div>
      <div className="fg-chart-canvas-wrap">
        <svg
          viewBox={`0 0 ${width} ${height}`}
          preserveAspectRatio="none"
          className="fg-chart-svg"
          role="img"
          aria-label="最近 60 秒实时上传与下载速率趋势"
        >
          <defs>
            <linearGradient id="fgDownAreaGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--chart-down)" stopOpacity="0.32" />
              <stop offset="100%" stopColor="var(--chart-down)" stopOpacity="0.01" />
            </linearGradient>
            <linearGradient id="fgUpAreaGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--chart-up)" stopOpacity="0.22" />
              <stop offset="100%" stopColor="var(--chart-up)" stopOpacity="0.01" />
            </linearGradient>
          </defs>

          {/* Subtle horizontal gridlines */}
          <line x1="0" y1={padTop} x2={width} y2={padTop} className="fg-chart-grid" />
          <line
            x1="0"
            y1={padTop + usableH / 2}
            x2={width}
            y2={padTop + usableH / 2}
            className="fg-chart-grid"
          />
          <line x1="0" y1={baseY} x2={width} y2={baseY} className="fg-chart-grid is-base" />

          <path d={downArea} fill="url(#fgDownAreaGrad)" />
          <path d={upArea} fill="url(#fgUpAreaGrad)" />

          <path d={downLine} fill="none" stroke="var(--chart-down)" strokeWidth="2.2" vectorEffect="non-scaling-stroke" />
          <path d={upLine} fill="none" stroke="var(--chart-up)" strokeWidth="1.8" vectorEffect="non-scaling-stroke" />
        </svg>

        <div className="fg-chart-x-labels fg-num" aria-hidden="true">
          <span>-60s</span>
          <span>-45s</span>
          <span>-30s</span>
          <span>-15s</span>
          <span>现在</span>
        </div>
      </div>
    </div>
  );
}

function getAppSessionHitInfo(
  app: AppRule,
  appHits?: Record<string, RuleHitStats>,
  procHits?: Record<string, RuleHitStats>
): { hitCount: number; lastHitAt: number } {
  let count = appHits?.[app.id]?.hitCount ?? 0;
  let lastAt = appHits?.[app.id]?.lastHitAt ?? 0;
  if (procHits) {
    let procSum = 0;
    let procMaxAt = 0;
    for (const exe of app.executables) {
      const st = procHits[exe.toLowerCase()];
      if (st) {
        procSum += st.hitCount;
        if (st.lastHitAt > procMaxAt) procMaxAt = st.lastHitAt;
      }
    }
    if (procSum > count) count = procSum;
    if (procMaxAt > lastAt) lastAt = procMaxAt;
  }
  return { hitCount: count, lastHitAt: lastAt };
}

function formatRelativeHit(ts: number): string {
  if (!ts) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 15) return '刚刚';
  if (diffSec < 60) return `${diffSec} 秒前`;
  const min = Math.floor(diffSec / 60);
  if (min < 60) return `${min} 分钟前`;
  return `${Math.floor(min / 60)} 小时前`;
}

export default function App() {
  const [state, setState] = useState<DashboardState | null>(null);
  const [activeTab, setActiveTab] = useState<ActiveTab>(() => {
    const params = new URLSearchParams(window.location.search);
    const t = params.get('tab') as ActiveTab | null;
    if (t && ['overview', 'nodes', 'rules', 'connections', 'subscriptions', 'settings'].includes(t)) {
      return t;
    }
    return 'overview';
  });
  const [ruleSearch, setRuleSearch] = useState('');
  const [runningApps, setRunningApps] = useState<RunningApp[]>([]);
  const [speedHistory, setSpeedHistory] = useState<SpeedPoint[]>([]);
  const [connRates, setConnRates] = useState<Record<number, ConnRateInfo>>({});

  const [expandedApps, setExpandedApps] = useState<Record<string, boolean>>({ chrome: true });
  const [expandedSubRules, setExpandedSubRules] = useState<Record<string, boolean>>({});

  const [editorOpen, setEditorOpen] = useState(false);
  const [editingRule, setEditingRule] = useState<AppRule | null>(null);
  const [busyToggle, setBusyToggle] = useState(false);
  const [busyAutoSwitch, setBusyAutoSwitch] = useState(false);
  const [testingActive, setTestingActive] = useState(false);
  const [ruleToast, setRuleToast] = useState('');
  const [actionError, setActionError] = useState('');
  const [focusDirectDomains, setFocusDirectDomains] = useState(false);

  const ruleSearchRef = useRef<HTMLInputElement>(null);
  const prevConnBytesRef = useRef<Map<number, { up: number; down: number; ts: number }>>(new Map());
  const procFirstSeenRef = useRef<Map<string, number>>(new Map());
  const hasInitialProcPollRef = useRef(false);
  const routingEnabledSinceRef = useRef<number>(0);

  const showToast = useCallback((msg: string) => {
    setRuleToast(msg);
    window.setTimeout(() => setRuleToast(''), 3200);
  }, []);

  const refreshRunningApps = useCallback(async () => {
    try {
      const list = await bridge.listRunningProcesses(false);
      const now = Date.now();
      const seenMap = procFirstSeenRef.current;
      const alive = new Set<string>();
      const initialAnchor =
        !hasInitialProcPollRef.current && routingEnabledSinceRef.current > 0
          ? Math.min(now, routingEnabledSinceRef.current)
          : now;
      for (const item of list) {
        const key = item.name.toLowerCase();
        alive.add(key);
        if (!seenMap.has(key)) {
          seenMap.set(key, initialAnchor);
        }
      }
      for (const key of Array.from(seenMap.keys())) {
        if (!alive.has(key)) {
          seenMap.delete(key);
        }
      }
      hasInitialProcPollRef.current = true;
      setRunningApps(list);
    } catch {
      // ignore non-fatal process enumeration error
    }
  }, []);

  // Global Ctrl+K shortcut focuses Rules search box
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (activeTab !== 'rules') {
          setActiveTab('rules');
          window.setTimeout(() => ruleSearchRef.current?.focus(), 60);
        } else {
          ruleSearchRef.current?.focus();
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [activeTab]);

  useEffect(() => {
    let mounted = true;
    const params = new URLSearchParams(window.location.search);
    const urlTheme = params.get('theme');
    const urlBackdrop = params.get('backdrop');

    bridge.getState().then((s) => {
      if (!mounted) return;
      const effectiveTheme =
        urlTheme === 'light' || urlTheme === 'dark' || urlTheme === 'system'
          ? urlTheme
          : s.config.theme || 'system';
      applyThemeToDOM(effectiveTheme);
      const effectiveMica =
        urlBackdrop === 'opaque'
          ? false
          : urlBackdrop === 'mica'
          ? true
          : s.micaSupported !== false;
      applyBackdropToDOM(effectiveMica);
      routingEnabledSinceRef.current = s.routingEnabledSince || 0;
      setState(
        urlTheme && effectiveTheme !== s.config.theme
          ? { ...s, config: { ...s.config, theme: effectiveTheme } }
          : s
      );
      // Seed initial point from live state so first paint has accurate baseline
      if ((s.connections.speedDown || 0) > 0 || (s.connections.speedUp || 0) > 0) {
        setSpeedHistory([
          { down: Math.round((s.connections.speedDown || 0) * 0.72), up: Math.round((s.connections.speedUp || 0) * 0.8) },
          { down: Math.round((s.connections.speedDown || 0) * 0.88), up: Math.round((s.connections.speedUp || 0) * 0.9) },
          { down: s.connections.speedDown || 0, up: s.connections.speedUp || 0 },
        ]);
      }
      void refreshRunningApps();
    });

    const procTimer = window.setInterval(() => {
      if (mounted) void refreshRunningApps();
    }, 12000);

    const unsubTel = bridge.subscribeTelemetry((tel: TelemetryState) => {
      if (!mounted) return;
      routingEnabledSinceRef.current = tel.routingEnabledSince || 0;
      setState((prev) => (prev ? { ...prev, ...tel } : prev));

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

    const unsubCfg = bridge.subscribeConfigUpdated((full) => {
      if (!mounted) return;
      applyThemeToDOM(full.config.theme || 'system');
      if (urlBackdrop !== 'opaque' && urlBackdrop !== 'mica') {
        applyBackdropToDOM(full.micaSupported !== false);
      }
      routingEnabledSinceRef.current = full.routingEnabledSince || 0;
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
    routingEnabledSince,
    portConflict,
    systemNotice,
    lastError,
  } = state;

  const isBuiltin = config.upstreamMode === 'builtin';
  const missingSub = isBuiltin && config.subs.length === 0;
  const autoSwitchOn = config.autoSwitchOnFail !== false;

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

  const interceptShortLabel = divert.active
    ? `系统代理 + QUIC 阻断 :${config.listenPort}`
    : chromeQuic?.policyDisabled
    ? `系统代理 · Chrome 禁 QUIC :${config.listenPort}`
    : `系统代理 :${config.listenPort}`;

  const nodeUnhealthy =
    config.enabled && isBuiltin && nodeHealth?.status === 'unhealthy';
  const nodeAutoSwitched =
    config.enabled && isBuiltin && nodeHealth?.status === 'switched' && nodeHealth.autoSwitched;

  // Unified status matching the system tray 3-state icon
  let statusTone: 'on' | 'off' | 'error' = config.enabled ? 'on' : 'off';
  let statusBadgeLabel = config.enabled ? '已连接' : '已关闭';
  let statusDetail = '';
  let statusRepairAction: { label: string; onClick: () => void } | null = null;

  if (portConflict) {
    statusTone = 'error';
    statusBadgeLabel = '端口冲突';
    statusDetail = portConflict.message;
    statusRepairAction = {
      label: `切换至空闲端口 ${portConflict.suggestedPort}`,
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
    statusTone = 'error';
    statusBadgeLabel = '系统代理被修改';
    statusDetail = `当前指向 ${sysProxyCurrent || '其他程序'}，分流未生效`;
    statusRepairAction = {
      label: '恢复接管',
      onClick: () => void handleRepairSysProxy(),
    };
  } else if (config.enabled && missingSub) {
    statusTone = 'error';
    statusBadgeLabel = '尚未导入订阅';
    statusDetail = '导入订阅后即可由内置 Mihomo 内核提供出站节点';
    statusRepairAction = {
      label: '前往导入订阅',
      onClick: () => setActiveTab('subscriptions'),
    };
  } else if (config.enabled && !coreRunning) {
    statusTone = 'error';
    statusBadgeLabel = '本地服务未就绪';
    statusDetail = `本地监听端口 ${config.listenPort} 未启动`;
    statusRepairAction = {
      label: '前往设置',
      onClick: () => setActiveTab('settings'),
    };
  } else if (config.enabled && isBuiltin && !builtinCore.running) {
    statusTone = 'error';
    statusBadgeLabel = '内置内核未运行';
    statusDetail = builtinCore.lastError || '内置 Mihomo 内核未运行';
    statusRepairAction = {
      label: '检查订阅与节点',
      onClick: () => setActiveTab('nodes'),
    };
  } else if (config.enabled && !isBuiltin && !upstreamOk) {
    statusTone = 'error';
    statusBadgeLabel = '上游代理不可达';
    statusDetail = `外部上游 ${config.upstreamAddr} 当前无响应`;
    statusRepairAction = {
      label: '检查上游设置',
      onClick: () => setActiveTab('settings'),
    };
  } else if (nodeUnhealthy && nodeHealth) {
    statusTone = 'error';
    statusBadgeLabel = nodeHealth.allNodesUnhealthy ? '候选节点均不可用' : '节点拨号异常';
    statusDetail = nodeHealth.suggestion || nodeHealth.lastErrorSummary || '';
    statusRepairAction = {
      label: '切换节点',
      onClick: () => setActiveTab('nodes'),
    };
  } else if (config.enabled && lastError) {
    statusTone = 'error';
    statusBadgeLabel = '运行异常';
    statusDetail = lastError;
  }

  const isDarkActive =
    config.theme === 'dark' ||
    (config.theme === 'system' &&
      typeof window !== 'undefined' &&
      window.matchMedia?.('(prefers-color-scheme: dark)').matches);

  const shouldShowZeroHitHint = (app: AppRule, running: boolean, hitCount: number): boolean => {
    if (!config.enabled || !app.enabled || !running || hitCount > 0) {
      return false;
    }
    const enabledSince = routingEnabledSince || 0;
    if (enabledSince <= 0) {
      return false;
    }
    const seenMap = procFirstSeenRef.current;
    let procSince = 0;
    for (const exe of app.executables) {
      const ts = seenMap.get(exe.toLowerCase());
      if (ts && (procSince === 0 || ts < procSince)) {
        procSince = ts;
      }
    }
    const effectiveSince = Math.max(enabledSince, procSince || enabledSince);
    return Date.now() - effectiveSince >= 60000;
  };

  async function handleMasterToggle(enabled: boolean) {
    if (enabled && missingSub) {
      setActiveTab('subscriptions');
      showToast('请先导入订阅后再开启分流');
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

  async function handleToggleAutoSwitch() {
    setBusyAutoSwitch(true);
    try {
      const next = await bridge.setAutoSwitchOnFail(!autoSwitchOn);
      setState(next);
      showToast(!autoSwitchOn ? '已开启节点故障自动切换' : '已关闭节点故障自动切换');
    } finally {
      setBusyAutoSwitch(false);
    }
  }

  async function handleQuickThemeCycle() {
    const nextTheme = isDarkActive ? 'light' : 'dark';
    const next = await bridge.setTheme(nextTheme);
    setState(next);
  }

  async function handleTestActiveNode() {
    if (!isBuiltin || !builtinCore.running) return;
    setTestingActive(true);
    try {
      const target = builtinCore.activeNode || config.selectedNode;
      const next = target
        ? await bridge.testSingleProxyNode(target)
        : await bridge.testAllProxyNodes();
      setState(next);
    } finally {
      setTestingActive(false);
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

  async function handleSubRuleActionChange(appId: string, subRuleId: string, action: RouteAction) {
    const next = await bridge.updateSubRuleAction(appId, subRuleId, action);
    setState(next);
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

  const ruleSearchLower = ruleSearch.trim().toLowerCase();
  const filteredApps = config.apps.filter((app) => {
    if (!ruleSearchLower) return true;
    return (
      app.name.toLowerCase().includes(ruleSearchLower) ||
      app.executables.some((e) => e.toLowerCase().includes(ruleSearchLower)) ||
      app.subtitle.toLowerCase().includes(ruleSearchLower) ||
      app.subRules.some(
        (sr) =>
          sr.name.toLowerCase().includes(ruleSearchLower) ||
          sr.domains.some((d) => d.toLowerCase().includes(ruleSearchLower))
      )
    );
  });

  const realNodeCount = builtinCore.nodes.filter((n) => !n.isBanner).length;
  const enabledRulesCount = config.apps.filter((a) => a.enabled).length;
  const totalSubGroupsCount = config.apps.reduce((acc, a) => acc + a.subRules.length, 0);
  const totalRuleDomainsCount = config.apps.reduce(
    (acc, a) => acc + a.subRules.reduce((s, r) => s + r.domains.length, 0),
    0
  );

  const navItems: {
    id: ActiveTab;
    label: string;
    icon: React.ReactNode;
    badge?: number;
  }[] = [
    { id: 'overview', label: '概览', icon: <FluentOverviewIcon /> },
    { id: 'nodes', label: '节点', icon: <FluentNodesIcon />, badge: realNodeCount > 0 ? realNodeCount : undefined },
    { id: 'rules', label: '分流规则', icon: <FluentRulesIcon /> },
    { id: 'connections', label: '连接', icon: <FluentConnectionsIcon />, badge: connections.activeTotal > 0 ? connections.activeTotal : undefined },
    { id: 'subscriptions', label: '订阅', icon: <FluentSubscriptionsIcon /> },
    { id: 'settings', label: '设置', icon: <FluentSettingsIcon /> },
  ];

  return (
    <div className="fg-app-frame">
      {/* Left Mica Navigation Rail */}
      <aside className="fg-sidebar" aria-label="主导航栏">
        <div className="fg-sidebar-brand">
          <FlowGateLogoSVG />
          <div className="fg-brand-texts">
            <span className="fg-brand-title">FlowGate</span>
            <span className="fg-brand-ver fg-num">v{state.version}</span>
          </div>
        </div>

        <nav className="fg-nav-list" role="tablist" aria-orientation="vertical">
          {navItems.map((item) => {
            const active = activeTab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                className={`fg-nav-item ${active ? 'is-active' : ''}`}
                onClick={() => setActiveTab(item.id)}
              >
                <span className="fg-nav-indicator" aria-hidden="true" />
                <span className="fg-nav-icon">{item.icon}</span>
                <span className="fg-nav-label">{item.label}</span>
                {item.badge !== undefined && (
                  <span className="fg-nav-badge fg-num">{item.badge}</span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="fg-sidebar-footer">
          <button
            type="button"
            className={`fg-sidebar-status-card is-${statusTone}`}
            onClick={() => setActiveTab('nodes')}
            title="点击查看节点详情"
          >
            <div className="fg-sidebar-status-head">
              <span className={`fg-status-dot is-${statusTone}`} aria-hidden="true" />
              <span className="fg-sidebar-status-title">
                {statusTone === 'on'
                  ? '代理已运行'
                  : statusTone === 'error'
                  ? statusBadgeLabel
                  : '分流已关闭'}
              </span>
              <FluentChevronRightIcon size={13} className="fg-sidebar-status-arrow" />
            </div>
            <div className="fg-sidebar-status-node" title={activeNodeName}>
              {missingSub ? '尚未导入订阅' : activeNodeName}
            </div>
            <div className="fg-sidebar-status-rates fg-num">
              <span className="is-down">↓ {formatRate(connections.speedDown)}</span>
              <span className="is-up">↑ {formatRate(connections.speedUp)}</span>
            </div>
          </button>

          <button
            type="button"
            className="fg-sidebar-mode-row"
            onClick={() => setActiveTab('settings')}
            title="打开设置与存储目录"
          >
            <span className="fg-sidebar-mode-icon">
              <FluentShieldIcon size={14} />
            </span>
            <div className="fg-sidebar-mode-texts">
              <span className="fg-sidebar-mode-name">
                {state.portable ? '便携模式' : '安装模式'}
              </span>
              <span className="fg-sidebar-mode-sub fg-num">
                Windows x64 · v{state.version}
              </span>
            </div>
            <FluentChevronRightIcon size={13} className="fg-sidebar-status-arrow" />
          </button>
        </div>
      </aside>

      {/* Right Content Canvas */}
      <div className="fg-main-column">
        {/* Global Alerts / Notices */}
        {(systemNotice || portConflict || (sysProxyOverridden && config.enabled) || nodeAutoSwitched || actionError) && (
          <div className="fg-banner-stack">
            {systemNotice && (
              <div className="fg-alert-bar" role="status">
                <span>{systemNotice}</span>
                <button
                  type="button"
                  className="fg-btn fg-btn-subtle fg-btn-sm"
                  onClick={async () => {
                    const next = await bridge.dismissNotice();
                    setState(next);
                  }}
                >
                  知道了
                </button>
              </div>
            )}

            {portConflict && (
              <div className="fg-alert-bar is-error" role="alert">
                <span>{portConflict.message}</span>
                <button
                  type="button"
                  className="fg-btn fg-btn-primary fg-btn-sm"
                  onClick={async () => {
                    const next = await bridge.applySuggestedPort(
                      portConflict.role,
                      portConflict.suggestedPort
                    );
                    setState(next);
                    showToast(`已切换至空闲端口 ${portConflict.suggestedPort}`);
                  }}
                >
                  切换至空闲端口 {portConflict.suggestedPort}
                </button>
              </div>
            )}

            {sysProxyOverridden && config.enabled && (
              <div className="fg-alert-bar is-error" role="status">
                <span>
                  Windows 系统代理被其他程序修改为 <strong className="fg-num">{sysProxyCurrent}</strong>。
                </span>
                <button
                  type="button"
                  className="fg-btn fg-btn-primary fg-btn-sm"
                  onClick={() => void handleRepairSysProxy()}
                >
                  恢复 FlowGate 接管
                </button>
              </div>
            )}

            {nodeAutoSwitched && nodeHealth && (
              <div className="fg-alert-bar is-info" role="status">
                <span>
                  故障自动切换：已从「<strong>{nodeHealth.switchedFrom}</strong>」临时切至「
                  <strong>{nodeHealth.switchedTo}</strong>」
                  {nodeHealth.switchReason ? `（${nodeHealth.switchReason}）` : ''}；固定选点仍为「
                  <strong>{nodeHealth.userSelectedMode || config.selectedNode}</strong>」。
                </span>
                <div className="fg-strip-actions">
                  {nodeHealth.switchedTo && (
                    <button
                      type="button"
                      className="fg-btn fg-btn-subtle fg-btn-sm"
                      onClick={async () => {
                        const next = await bridge.selectProxyNode(nodeHealth.switchedTo!);
                        setState(next);
                        showToast(`已将固定节点更新为「${nodeHealth.switchedTo}」`);
                      }}
                    >
                      固定此节点
                    </button>
                  )}
                  <button
                    type="button"
                    className="fg-btn fg-btn-subtle fg-btn-sm"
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
              <div className="fg-alert-bar is-error" role="alert">
                <span>{actionError}</span>
                <button
                  type="button"
                  className="fg-btn fg-btn-subtle fg-btn-sm"
                  onClick={() => setActionError('')}
                >
                  关闭
                </button>
              </div>
            )}
          </div>
        )}

        {ruleToast && (
          <div className="fg-toast-float" role="status">
            <span>{ruleToast}</span>
          </div>
        )}

        <main className="fg-workspace">
          {activeTab === 'overview' && (
            <section className="fg-page fg-page-enter" aria-labelledby="overview-heading">
              <div className="fg-page-header">
                <div>
                  <h2 id="overview-heading" className="fg-page-title">
                    概览
                  </h2>
                  <p className="fg-page-subtitle">
                    查看当前代理节点、自动故障切换状态与实时分流流量
                  </p>
                </div>

                <div className="fg-page-actions">
                  <button
                    type="button"
                    className="fg-btn-icon"
                    title={isDarkActive ? '切换为浅色主题' : '切换为深色主题'}
                    aria-label="切换深浅色主题"
                    onClick={() => void handleQuickThemeCycle()}
                  >
                    <FluentSunMoonIcon dark={isDarkActive} />
                  </button>
                  <button
                    type="button"
                    className="fg-btn fg-btn-subtle"
                    disabled={!isBuiltin || !builtinCore.running || testingActive}
                    onClick={() => void handleTestActiveNode()}
                  >
                    <FluentRefreshIcon size={14} className={testingActive ? 'fg-spin' : ''} />
                    <span>{testingActive ? '测速中...' : '测速'}</span>
                  </button>
                </div>
              </div>

              {/* Hero Visual Center: Current Node + Fluent Master Switch + Real-time Rates */}
              <div className={`fg-card fg-hero-node-card is-${statusTone}`}>
                <div className="fg-hero-left">
                  <span className="fg-meta-label">当前节点</span>
                  <h3 className="fg-hero-node-name" title={activeNodeName}>
                    {missingSub ? '尚未导入订阅' : activeNodeName}
                  </h3>

                  <div className="fg-hero-node-specs fg-num">
                    <span>
                      {isBuiltin
                        ? activeNodeItem?.type || 'Mihomo v1.19.36'
                        : '外部上游代理'}
                    </span>
                    <span>·</span>
                    <span>
                      {isBuiltin
                        ? builtinCore.selectedMode || config.selectedNode || 'AI 地区优选'
                        : config.upstreamAddr}
                    </span>
                    <span>·</span>
                    <span>{interceptShortLabel}</span>
                  </div>

                  <div className="fg-hero-status-pills">
                    <span className={`fg-status-pill is-${statusTone}`}>
                      <span className={`fg-status-dot is-${statusTone}`} aria-hidden="true" />
                      {statusBadgeLabel}
                    </span>

                    {!missingSub && (
                      <span className={`fg-latency-badge fg-num is-${activeLatencyGrade.tier}`}>
                        <FluentPulseIcon size={13} />
                        {activeLatencyGrade.label}
                      </span>
                    )}

                    {isBuiltin && (
                      <button
                        type="button"
                        className={`fg-autoswitch-pill ${autoSwitchOn ? 'is-enabled' : 'is-disabled'}`}
                        disabled={busyAutoSwitch}
                        onClick={() => void handleToggleAutoSwitch()}
                        title="点击切换节点故障自动切换"
                      >
                        <span>自动切换：{autoSwitchOn ? '已开启' : '已关闭'}</span>
                      </button>
                    )}
                  </div>

                  {statusDetail && <p className="fg-hero-error-line">{statusDetail}</p>}

                  {isBuiltin && nodeHealth?.switchedTo && (
                    <div className="fg-hero-last-switch">
                      <span>
                        上次自动切换：{nodeHealth.switchedFrom} → <strong>{nodeHealth.switchedTo}</strong>
                        {nodeHealth.switchedAt
                          ? `（${new Date(nodeHealth.switchedAt).toLocaleTimeString('zh-CN', { hour12: false })}）`
                          : ''}
                      </span>
                    </div>
                  )}

                  <div className="fg-hero-actions">
                    {statusRepairAction ? (
                      <button
                        type="button"
                        className="fg-btn fg-btn-primary"
                        onClick={statusRepairAction.onClick}
                      >
                        {statusRepairAction.label}
                      </button>
                    ) : (
                      <button
                        type="button"
                        className="fg-btn fg-btn-primary"
                        disabled={busyToggle}
                        onClick={() => void handleMasterToggle(!config.enabled)}
                      >
                        {config.enabled ? '关闭分流' : '开启分流'}
                      </button>
                    )}
                    <button
                      type="button"
                      className="fg-btn fg-btn-subtle"
                      onClick={() => setActiveTab('nodes')}
                    >
                      <span>切换节点</span>
                      <FluentChevronRightIcon size={13} />
                    </button>
                  </div>
                </div>

                <div className="fg-hero-right">
                  <label className="fg-master-switch-box">
                    <div className="fg-master-switch-texts">
                      <span className="fg-master-switch-title">分流总开关</span>
                      <span className="fg-master-switch-sub">
                        {config.enabled ? '已启用 · 按应用与域名规则分流' : '已暂停 · 全部流量直连'}
                      </span>
                    </div>
                    <input
                      type="checkbox"
                      role="switch"
                      className="fg-fluent-switch is-lg"
                      checked={config.enabled}
                      disabled={busyToggle}
                      onChange={(e) => void handleMasterToggle(e.target.checked)}
                      aria-label="分流总开关"
                    />
                  </label>

                  <div className="fg-hero-rates-row">
                    <div className="fg-rate-metric">
                      <span className="fg-rate-icon is-down" aria-hidden="true">
                        <FluentArrowDownIcon size={16} />
                      </span>
                      <div className="fg-rate-texts">
                        <span className="fg-rate-label">下载</span>
                        <span className="fg-rate-value fg-num">
                          {formatRate(connections.speedDown)}
                        </span>
                        <span className="fg-rate-total fg-num">
                          本次 {formatBytes(connections.totalDown)}
                        </span>
                      </div>
                    </div>

                    <div className="fg-rate-metric">
                      <span className="fg-rate-icon is-up" aria-hidden="true">
                        <FluentArrowUpIcon size={16} />
                      </span>
                      <div className="fg-rate-texts">
                        <span className="fg-rate-label">上传</span>
                        <span className="fg-rate-value fg-num">
                          {formatRate(connections.speedUp)}
                        </span>
                        <span className="fg-rate-total fg-num">
                          本次 {formatBytes(connections.totalUp)}
                        </span>
                      </div>
                    </div>
                  </div>
                </div>
              </div>

              {/* Real-time Traffic Gradient Area Chart */}
              <div className="fg-card fg-traffic-card">
                <div className="fg-card-head">
                  <div>
                    <h3 className="fg-section-title">实时流量</h3>
                    <p className="fg-section-desc fg-num">
                      活跃 {connections.activeTotal} 条连接（代理 {connections.proxiedActive} · 直连{' '}
                      {connections.directActive}）
                    </p>
                  </div>

                  <div className="fg-chart-legend">
                    <span className="fg-legend-item">
                      <span className="fg-legend-dot is-down" aria-hidden="true" />
                      下载
                    </span>
                    <span className="fg-legend-item">
                      <span className="fg-legend-dot is-up" aria-hidden="true" />
                      上传
                    </span>
                  </div>
                </div>

                <TrafficAreaChart history={speedHistory} />
              </div>

              {/* Bottom App Split-Tunneling Cards Grid */}
              <div className="fg-apps-overview-section">
                <div className="fg-section-header-row">
                  <div>
                    <h3 className="fg-section-title">应用分流</h3>
                    <p className="fg-section-desc">
                      为指定应用设置代理或直连策略，未列管应用默认直连
                    </p>
                  </div>
                  <div className="fg-section-header-actions">
                    <button
                      type="button"
                      className="fg-btn-text"
                      onClick={() => setActiveTab('rules')}
                    >
                      管理全部规则 <FluentChevronRightIcon size={13} />
                    </button>
                  </div>
                </div>

                {config.apps.length > 0 ? (
                  <div className="fg-overview-app-grid">
                    {config.apps.map((app) => {
                      const running = isAppRunning(app);
                      const hitInfo = getAppSessionHitInfo(
                        app,
                        connections.appHits,
                        connections.procHits
                      );
                      const showZeroHint = shouldShowZeroHitHint(app, running, hitInfo.hitCount);

                      return (
                        <article
                          key={app.id}
                          className={`fg-card fg-overview-app-card ${!app.enabled ? 'is-direct' : ''}`}
                        >
                          <div className="fg-overview-app-top">
                            <div className="fg-app-icon-wrap">
                              {renderAppIcon(app, 'md')}
                              <span
                                className={`fg-run-dot ${running ? 'is-running' : 'is-idle'}`}
                                title={running ? '进程运行中' : '未检测到运行中进程'}
                              />
                            </div>

                            <div className="fg-overview-app-info">
                              <div className="fg-overview-app-name" title={app.name}>
                                {app.name}
                              </div>
                              <div className="fg-overview-app-exe fg-num" title={app.executables.join(', ')}>
                                {app.executables[0]}
                                {app.executables.length > 1 ? ` +${app.executables.length - 1}` : ''}
                              </div>
                            </div>

                            <div className="fg-overview-app-right">
                              <button
                                type="button"
                                className="fg-btn-icon is-sm"
                                title={`编辑 ${app.name} 分流规则`}
                                aria-label={`编辑 ${app.name}`}
                                onClick={() => {
                                  setEditingRule(app);
                                  setEditorOpen(true);
                                }}
                              >
                                <FluentMoreIcon size={15} />
                              </button>
                              <span
                                className={`fg-mini-status-pill ${
                                  app.enabled ? 'is-proxy' : 'is-direct'
                                }`}
                              >
                                {app.enabled
                                  ? app.mode === 'scoped'
                                    ? '按域名'
                                    : '代理'
                                  : '直连'}
                              </span>
                            </div>
                          </div>

                          <div className="fg-overview-app-hit-line">
                            {hitInfo.hitCount > 0 ? (
                              <span className="fg-hit-meta fg-num">
                                本次命中 {hitInfo.hitCount} 次 · {formatRelativeHit(hitInfo.lastHitAt)}
                              </span>
                            ) : showZeroHint ? (
                              <span
                                className="fg-zero-hit-inline"
                                title="该进程正在运行且分流已开启超 1 分钟，但本次会话 0 命中。FlowGate 工作在系统代理层，不读系统代理或环境变量的程序会直连绕过"
                              >
                                本次会话 0 命中 · 若不读系统代理将直连
                              </span>
                            ) : (
                              <span className="fg-hit-meta is-muted">
                                {app.mode === 'scoped'
                                  ? `${app.subRules.length} 个域名组`
                                  : '整应用规则'}
                              </span>
                            )}
                          </div>

                          <div
                            className="fg-segmented fg-segmented-card"
                            role="radiogroup"
                            aria-label={`${app.name} 代理或直连切换`}
                          >
                            <label className={`fg-seg-item ${app.enabled ? 'is-active' : ''}`}>
                              <input
                                type="radio"
                                name={`ov-app-${app.id}`}
                                checked={app.enabled}
                                onChange={() => void handleAppToggle(app.id, true)}
                              />
                              <span>代理</span>
                            </label>
                            <label className={`fg-seg-item ${!app.enabled ? 'is-active is-neutral' : ''}`}>
                              <input
                                type="radio"
                                name={`ov-app-${app.id}`}
                                checked={!app.enabled}
                                onChange={() => void handleAppToggle(app.id, false)}
                              />
                              <span>直连</span>
                            </label>
                          </div>
                        </article>
                      );
                    })}
                  </div>
                ) : (
                  <div className="fg-card fg-empty-panel">
                    <p className="fg-empty-title">当前未配置任何应用分流规则</p>
                    <button
                      type="button"
                      className="fg-btn fg-btn-subtle"
                      onClick={async () => {
                        const next = await bridge.restoreBuiltinPresets();
                        setState(next);
                      }}
                    >
                      恢复默认应用预设
                    </button>
                  </div>
                )}
              </div>
            </section>
          )}

          {activeTab === 'nodes' && (
            <NodesView
              state={state}
              onStateChange={setState}
              onGoSubscriptions={() => setActiveTab('subscriptions')}
            />
          )}

          {activeTab === 'rules' && (
            <section className="fg-page fg-page-enter" aria-labelledby="rules-page-heading">
              <div className="fg-page-header fg-rules-header">
                <div>
                  <h2 id="rules-page-heading" className="fg-page-title">
                    分流规则
                  </h2>
                  <p className="fg-page-subtitle">
                    按应用与域名配置代理分流，未列管应用默认直连。
                  </p>
                </div>

                <div className="fg-rules-header-controls">
                  <div className="fg-search-field fg-rules-search">
                    <FluentSearchIcon className="fg-search-icon" />
                    <input
                      ref={ruleSearchRef}
                      type="search"
                      className="fg-input fg-search-input"
                      placeholder="搜索规则、应用或域名..."
                      value={ruleSearch}
                      onChange={(e) => setRuleSearch(e.target.value)}
                    />
                    <kbd className="fg-kbd-hint">Ctrl + K</kbd>
                  </div>
                  <button
                    type="button"
                    className="fg-btn fg-btn-primary"
                    onClick={() => {
                      setEditingRule(null);
                      setEditorOpen(true);
                    }}
                  >
                    <FluentPlusIcon size={15} />
                    <span>添加规则</span>
                  </button>
                </div>
              </div>

              {/* Summary Metrics Strip */}
              <div className="fg-rules-summary-strip fg-num">
                <span className="fg-summary-item">
                  <FluentLayersIcon size={14} />
                  {config.apps.length} 条应用规则
                </span>
                <span className="fg-summary-sep" aria-hidden="true">|</span>
                <span className="fg-summary-item">{totalSubGroupsCount} 个域名组</span>
                <span className="fg-summary-sep" aria-hidden="true">|</span>
                <span className="fg-summary-item">{totalRuleDomainsCount} 个域名</span>
                <span className="fg-summary-sep" aria-hidden="true">|</span>
                <span className="fg-summary-item">
                  <span className={`fg-status-dot is-${statusTone}`} aria-hidden="true" />
                  当前生效：
                  <strong className="fg-text-accent">
                    {config.enabled ? '系统代理分流' : '分流已关闭'}
                  </strong>
                </span>
              </div>

              {/* Expandable App Rule Cards */}
              <div className="fg-rules-list">
                {filteredApps.map((app) => {
                  const isScoped = app.mode === 'scoped';
                  const hasSubRules = isScoped && app.subRules.length > 0;
                  const isExpanded =
                    expandedApps[app.id] !== undefined
                      ? expandedApps[app.id]
                      : app.id === 'chrome';
                  const running = isAppRunning(app);
                  const hitInfo = getAppSessionHitInfo(
                    app,
                    connections.appHits,
                    connections.procHits
                  );
                  const showZeroHint = shouldShowZeroHitHint(app, running, hitInfo.hitCount);

                  return (
                    <article
                      key={app.id}
                      className={`fg-card fg-rule-card ${
                        isExpanded && hasSubRules && app.enabled ? 'is-featured-expanded' : ''
                      } ${!app.enabled ? 'is-paused' : ''}`}
                    >
                      <div className="fg-rule-card-head">
                        <div
                          className={`fg-rule-card-identity ${hasSubRules ? 'is-clickable' : ''}`}
                          onClick={() => {
                            if (hasSubRules) {
                              setExpandedApps((prev) => ({ ...prev, [app.id]: !isExpanded }));
                            }
                          }}
                        >
                          <div className="fg-app-icon-wrap">
                            {renderAppIcon(app, 'md')}
                            <span
                              className={`fg-run-dot ${running ? 'is-running' : 'is-idle'}`}
                              title={running ? '进程运行中' : '未运行'}
                            />
                          </div>

                          <div className="fg-rule-card-texts">
                            <div className="fg-rule-title-line">
                              <h3 className="fg-rule-name">{app.name}</h3>
                              {hitInfo.hitCount > 0 && (
                                <span className="fg-hit-chip is-hit fg-num">
                                  已命中 {hitInfo.hitCount} 次
                                </span>
                              )}
                              {showZeroHint && (
                                <span
                                  className="fg-hit-chip is-zero-warn"
                                  title="该进程正在运行且分流已开启超 1 分钟，但本次会话 0 命中；若应用不读取系统代理则规则不会生效"
                                >
                                  本次会话 0 命中（可能未走系统代理）
                                </span>
                              )}
                            </div>

                            <div className="fg-rule-sub-line">
                              <span>
                                {isScoped
                                  ? app.fallbackAction === 'direct'
                                    ? '按域名分流 · 仅匹配下方域名组'
                                    : '按域名分流 · 其余默认走代理'
                                  : '整个应用走代理 · 全局直连豁免除外'}
                              </span>
                              <span className="fg-tag-chip is-accent-soft">
                                {isScoped ? '应用规则' : '进程匹配'}
                              </span>
                              <span className="fg-rule-exes fg-num" title={app.executables.join(', ')}>
                                {app.executables.join(' · ')}
                              </span>
                            </div>
                          </div>
                        </div>

                        <div className="fg-rule-card-controls">
                          <input
                            type="checkbox"
                            role="switch"
                            className="fg-fluent-switch"
                            checked={app.enabled}
                            onChange={(e) => void handleAppToggle(app.id, e.target.checked)}
                            aria-label={`启用 ${app.name} 分流规则`}
                          />

                          {!isScoped && (
                            <div
                              className="fg-segmented fg-segmented-sm"
                              role="radiogroup"
                              aria-label={`${app.name} 代理或直连`}
                            >
                              <label className={`fg-seg-item ${app.enabled ? 'is-active' : ''}`}>
                                <input
                                  type="radio"
                                  name={`rule-act-${app.id}`}
                                  checked={app.enabled}
                                  onChange={() => void handleAppToggle(app.id, true)}
                                />
                                <span>代理</span>
                              </label>
                              <label className={`fg-seg-item ${!app.enabled ? 'is-active is-neutral' : ''}`}>
                                <input
                                  type="radio"
                                  name={`rule-act-${app.id}`}
                                  checked={!app.enabled}
                                  onChange={() => void handleAppToggle(app.id, false)}
                                />
                                <span>直连</span>
                              </label>
                            </div>
                          )}

                          {hasSubRules && (
                            <button
                              type="button"
                              className={`fg-btn-icon is-sm fg-chevron-btn ${isExpanded ? 'is-open' : ''}`}
                              aria-expanded={isExpanded}
                              aria-label={isExpanded ? '收起域名子规则' : '展开域名子规则'}
                              onClick={() =>
                                setExpandedApps((prev) => ({ ...prev, [app.id]: !isExpanded }))
                              }
                            >
                              <FluentChevronIcon size={15} />
                            </button>
                          )}

                          <button
                            type="button"
                            className="fg-btn-icon is-sm"
                            title={`编辑 ${app.name}`}
                            aria-label={`编辑 ${app.name}`}
                            onClick={() => {
                              setEditingRule(app);
                              setEditorOpen(true);
                            }}
                          >
                            <FluentMoreIcon size={15} />
                          </button>
                          <button
                            type="button"
                            className="fg-btn-text is-danger fg-rule-del-btn"
                            title={`移除 ${app.name}`}
                            aria-label={`移除 ${app.name}`}
                            onClick={() => void handleDeleteApp(app.id)}
                          >
                            移除
                          </button>
                        </div>
                      </div>

                      {/* Expandable Sub-rule Domain Groups */}
                      {hasSubRules && (
                        <div className={`fg-subrules-collapse ${isExpanded ? 'is-open' : ''}`}>
                          <div className="fg-subrules-collapse-inner">
                            <div className="fg-subrule-cards">
                              {app.subRules.map((sr) => {
                                const badge = getSubGroupBadgeColor(sr);
                                const srKey = `${app.id}:${sr.id}`;
                                const srOpen = Boolean(expandedSubRules[srKey]);
                                const previewDomains = sr.domains.slice(0, 3).join(' · ');
                                const hasMore = sr.domains.length > 3;

                                return (
                                  <div key={sr.id} className="fg-subrule-card">
                                    <div className="fg-subrule-card-row">
                                      <div
                                        className="fg-subrule-card-left"
                                        role="button"
                                        tabIndex={0}
                                        onClick={() =>
                                          setExpandedSubRules((prev) => ({
                                            ...prev,
                                            [srKey]: !srOpen,
                                          }))
                                        }
                                        onKeyDown={(e) => {
                                          if (e.key === 'Enter' || e.key === ' ') {
                                            e.preventDefault();
                                            setExpandedSubRules((prev) => ({
                                              ...prev,
                                              [srKey]: !srOpen,
                                            }));
                                          }
                                        }}
                                      >
                                        <span
                                          className="fg-subgroup-icon"
                                          style={{ backgroundColor: badge.bg, color: badge.fg }}
                                          aria-hidden="true"
                                        >
                                          {badge.glyph}
                                        </span>
                                        <div className="fg-subrule-card-texts">
                                          <div className="fg-subrule-title-line">
                                            <span className="fg-subrule-name">{sr.name}</span>
                                            <span className="fg-domain-count-pill fg-num">
                                              {sr.domains.length} 个域名
                                            </span>
                                          </div>
                                          <div className="fg-subrule-preview fg-num">
                                            {previewDomains}
                                            {hasMore ? ' 等' : ''}
                                          </div>
                                        </div>
                                      </div>

                                      <div className="fg-subrule-card-right">
                                        <div
                                          className="fg-segmented fg-segmented-sm"
                                          role="radiogroup"
                                          aria-label={`${sr.name} 出站动作`}
                                        >
                                          <label
                                            className={`fg-seg-item ${
                                              (sr.action || 'proxy') === 'proxy' ? 'is-active' : ''
                                            }`}
                                          >
                                            <input
                                              type="radio"
                                              name={`sr-${app.id}-${sr.id}`}
                                              checked={(sr.action || 'proxy') === 'proxy'}
                                              onChange={() =>
                                                void handleSubRuleActionChange(app.id, sr.id, 'proxy')
                                              }
                                            />
                                            <span>代理</span>
                                          </label>
                                          <label
                                            className={`fg-seg-item ${
                                              sr.action === 'direct' ? 'is-active is-neutral' : ''
                                            }`}
                                          >
                                            <input
                                              type="radio"
                                              name={`sr-${app.id}-${sr.id}`}
                                              checked={sr.action === 'direct'}
                                              onChange={() =>
                                                void handleSubRuleActionChange(app.id, sr.id, 'direct')
                                              }
                                            />
                                            <span>直连</span>
                                          </label>
                                        </div>

                                        <button
                                          type="button"
                                          className={`fg-btn-icon is-sm fg-chevron-btn ${srOpen ? 'is-open' : ''}`}
                                          aria-expanded={srOpen}
                                          aria-label={srOpen ? '收起域名列表' : '查看全部域名'}
                                          onClick={() =>
                                            setExpandedSubRules((prev) => ({
                                              ...prev,
                                              [srKey]: !srOpen,
                                            }))
                                          }
                                        >
                                          <FluentChevronIcon size={14} />
                                        </button>
                                      </div>
                                    </div>

                                    {srOpen && (
                                      <div className="fg-subrule-domain-drawer">
                                        <div className="fg-domain-pills-wrap">
                                          {sr.domains.map((dom) => (
                                            <span key={dom} className="fg-domain-chip fg-num">
                                              {dom}
                                            </span>
                                          ))}
                                        </div>
                                        <div className="fg-subrule-drawer-foot">
                                          <span>按域名后缀匹配（同时匹配主域名与子域名）</span>
                                          <button
                                            type="button"
                                            className="fg-btn-text"
                                            onClick={() => {
                                              setEditingRule(app);
                                              setEditorOpen(true);
                                            }}
                                          >
                                            编辑域名组
                                          </button>
                                        </div>
                                      </div>
                                    )}
                                  </div>
                                );
                              })}
                            </div>
                          </div>
                        </div>
                      )}
                    </article>
                  );
                })}

                {filteredApps.length === 0 && (
                  <div className="fg-card fg-empty-panel">
                    <p className="fg-empty-title">
                      {ruleSearchLower ? '没有匹配当前关键词的规则或域名' : '当前应用规则列表为空'}
                    </p>
                    <p className="fg-empty-desc">
                      {ruleSearchLower
                        ? '请尝试其他应用名、进程名或域名关键词。'
                        : '点击右上角「添加规则」或恢复内置应用预设。'}
                    </p>
                    {!ruleSearchLower && (
                      <button
                        type="button"
                        className="fg-btn fg-btn-subtle"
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

              {/* Footer strip matching Dark Concept Image */}
              <footer className="fg-rules-footer">
                <span>
                  规则按从上到下顺序匹配；域名条目按后缀匹配（如 google.com 同时匹配子域名），不读系统代理的应用会直连绕过。
                </span>
                <div className="fg-rules-footer-actions">
                  <button
                    type="button"
                    className="fg-btn fg-btn-subtle fg-btn-sm"
                    onClick={async () => {
                      const next = await bridge.restoreBuiltinPresets();
                      setState(next);
                      showToast('已补全缺失的默认应用预设');
                    }}
                  >
                    补全预设
                  </button>
                  <button
                    type="button"
                    className="fg-btn fg-btn-subtle fg-btn-sm"
                    onClick={() => {
                      setFocusDirectDomains(true);
                      setActiveTab('settings');
                    }}
                  >
                    全局直连豁免
                  </button>
                </div>
              </footer>
            </section>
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
              onGoDashboard={() => setActiveTab('overview')}
            />
          )}

          {activeTab === 'subscriptions' && (
            <SubscriptionsView
              state={state}
              onStateChange={setState}
              onGoNodes={() => setActiveTab('nodes')}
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

        {/* Compact Bottom Status Bar (honest system proxy telemetry, no fake TUN) */}
        <footer className="fg-bottom-bar fg-num">
          <div className="fg-bottom-bar-left">
            <span className={`fg-status-dot is-${statusTone}`} aria-hidden="true" />
            <span>
              {statusTone === 'on'
                ? `分流运行中 · 启用 ${enabledRulesCount}/${config.apps.length} 条规则 · 活跃 ${connections.activeTotal} 连接`
                : statusTone === 'error'
                ? `${statusBadgeLabel}${statusDetail ? ` · ${statusDetail}` : ''}`
                : `分流已关闭 · 已配置 ${config.apps.length} 条规则`}
            </span>
          </div>

          <div className="fg-bottom-bar-center">
            <FluentShieldIcon size={13} />
            <span>{interceptShortLabel}</span>
          </div>

          <button
            type="button"
            className="fg-bottom-bar-right"
            onClick={() => setActiveTab('nodes')}
          >
            <span>
              {!missingSub && activeDelay > 0 ? `延迟 ${activeDelay} ms · ` : ''}
              {missingSub ? '未导入订阅' : activeNodeName}
            </span>
            <FluentChevronRightIcon size={13} />
          </button>
        </footer>
      </div>

      <RuleEditorModal
        open={editorOpen}
        initialRule={editingRule}
        allRules={config.apps}
        directDomains={config.directDomains}
        bypassLan={config.bypassLan}
        routingEnabled={config.enabled}
        showZeroHitWarning={
          editingRule
            ? shouldShowZeroHitHint(
                editingRule,
                isAppRunning(editingRule),
                getAppSessionHitInfo(editingRule, connections.appHits, connections.procHits).hitCount
              )
            : false
        }
        appHits={connections.appHits}
        procHits={connections.procHits}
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
