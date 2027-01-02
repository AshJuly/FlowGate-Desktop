import type {
  AppRule,
  DashboardState,
  PreviewResult,
  RouteAction,
  RunningApp,
  SaveRuleResult,
  SettingsPatch,
  TelemetryState,
  ThemeMode,
} from './types';

interface WailsAppBindings {
  GetDashboardState(): Promise<DashboardState>;
  SetTheme(theme: string): Promise<DashboardState>;
  DismissNotice(): Promise<DashboardState>;
  ApplySuggestedPort(role: string, newPort: number): Promise<DashboardState>;
  SetRoutingEnabled(enabled: boolean): Promise<DashboardState>;
  SetAutoSwitchOnFail?(enabled: boolean): Promise<DashboardState>;
  UpdateSubRuleAction?(appId: string, subRuleId: string, action: string): Promise<DashboardState>;
  SetAutoStart(enabled: boolean): Promise<DashboardState>;
  UpdateSettings(patch: SettingsPatch): Promise<DashboardState>;
  RepairSystemProxy(): Promise<DashboardState>;
  AutoDetectUpstream(): Promise<DashboardState>;
  ImportSubscriptionURL(name: string, rawURL: string): Promise<DashboardState>;
  ImportSubscriptionContent(name: string, rawContent: string): Promise<DashboardState>;
  ImportSubscriptionFile(): Promise<DashboardState>;
  RefreshSubscription(subId: string): Promise<DashboardState>;
  ActivateSubscription(subId: string): Promise<DashboardState>;
  DeleteSubscription(subId: string): Promise<DashboardState>;
  SelectProxyNode(nodeName: string): Promise<DashboardState>;
  TestAllProxyNodes(): Promise<DashboardState>;
  TestSingleProxyNode(nodeName: string): Promise<DashboardState>;
  PreviewAppRule(rule: AppRule, rawHost: string): Promise<PreviewResult>;
  QuickAddDomainRule(appId: string, processName: string, rawHost: string, action: string): Promise<DashboardState>;
  SaveAppRuleWithOptions(rule: AppRule, moveConflicts: boolean): Promise<SaveRuleResult>;
  ToggleAppRule(appId: string, enabled: boolean): Promise<DashboardState>;
  DeleteAppRule(appId: string): Promise<DashboardState>;
  RestoreBuiltinPresets(): Promise<DashboardState>;
  ListRunningProcesses(includeSystem: boolean): Promise<RunningApp[]>;
  PickExecutableFile(): Promise<RunningApp>;
  CloseConnection?(id: number): Promise<boolean>;
  CloseActiveConnections(): Promise<number>;
  ClearConnectionHistory(): Promise<DashboardState>;
  OpenDataFolder(): Promise<void>;
  OpenLogFolder?(): Promise<void>;
  OpenDriverFolder(): Promise<void>;
  SetChromeQUICPolicy?(disable: boolean): Promise<DashboardState>;
  UpdateDirectDomains?(domains: string[]): Promise<DashboardState>;
  DismissNodeHealthNotice?(): Promise<DashboardState>;
  RequestAdminRestart(): Promise<void>;
  QuitApp(): Promise<void>;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppBindings;
      };
    };
    runtime?: {
      EventsOn<T = unknown>(eventName: string, callback: (data: T) => void): () => void;
    };
  }
}

function getBackend(): WailsAppBindings | null {
  return window.go?.main?.App ?? null;
}

function makeSvgDataUrl(bg: string, label: string): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0 0 48 48"><rect x="2" y="2" width="44" height="44" rx="11" fill="${bg}"/><text x="24" y="31" text-anchor="middle" font-family="Segoe UI,sans-serif" font-size="22" font-weight="700" fill="#ffffff">${label}</text></svg>`;
  return `data:image/svg+xml;utf8,${encodeURIComponent(svg)}`;
}

// Standalone Vite browser preview mock state (only used when outside Wails exe)
let mockState: DashboardState = {
  version: '0.3.0',
  portable: true,
  micaSupported: true,
  dataDir: 'C:\\FlowGate\\data',
  logDir: 'C:\\FlowGate\\data\\logs',
  config: {
    schemaVersion: 3,
    theme: 'system',
    enabled: true,
    listenPort: 17897,
    upstreamMode: 'builtin',
    builtinMixedPort: 17890,
    controllerPort: 19090,
    selectedNode: 'AI 地区优选',
    autoSwitchOnFail: true,
    connLogMode: 'managed',
    disableChromeQuic: false,
    activeSubId: 'sub-demo',
    subRefreshHours: 24,
    subs: [
      {
        id: 'sub-demo',
        name: '主力订阅',
        url: 'https://example.com/api/v1/subscribe',
        updatedAt: '2026-12-29 17:30',
        updatedUnix: Math.floor(Date.now() / 1000) - 600,
        nodeCount: 66,
        uploadBytes: 18246579808,
        downloadBytes: 234695877513,
        totalBytes: 4007484587756,
        expireUnix: 0,
      },
    ],
    upstreamAddr: '127.0.0.1:7890',
    interceptMode: 'sysproxy',
    blockQuic: false,
    followProcessTree: true,
    autoStart: false,
    syncUserProxyEnv: true,
    bypassLan: true,
    directDomains: [
      'localhost', '127.0.0.1', 'local', 'cn',
      'baidu.com', 'qq.com', 'weixin.qq.com', 'bilibili.com', 'douyin.com',
      'bytedance.com', 'aliyun.com', 'taobao.com', 'jd.com',
      '163.com', 'zhihu.com', 'xiaohongshu.com', 'meituan.com', 'deepseek.com',
    ],
    apps: [
      {
        id: 'antigravity',
        name: 'Antigravity',
        subtitle: '主进程、Language Server 子进程与 Google 模型接口走代理',
        executables: ['Antigravity.exe', 'language_server_windows_x64.exe', 'agy.exe'],
        iconDataUrl: makeSvgDataUrl('#1D4ED8', 'A'),
        accent: '#1D4ED8',
        enabled: true,
        pinned: false,
        mode: 'all',
        fallbackAction: 'proxy',
        subRules: [],
      },
      {
        id: 'codex',
        name: 'Codex & AI CLI',
        subtitle: '仅指定域名走代理（其余直连）',
        executables: ['codex.exe', 'claude.exe', 'gemini.exe'],
        iconDataUrl: makeSvgDataUrl('#0F766E', 'C'),
        accent: '#0F766E',
        enabled: true,
        pinned: false,
        mode: 'scoped',
        fallbackAction: 'direct',
        subRules: [
          { id: 'codex-official', name: '官方模型接口', domains: ['openai.com', 'chatgpt.com', 'anthropic.com', 'googleapis.com'], action: 'proxy' },
          { id: 'codex-3p', name: '第三方 API 网关', domains: ['openrouter.ai', 'groq.com', 'together.xyz'], action: 'proxy' },
        ],
      },
      {
        id: 'chrome',
        name: 'Google Chrome',
        subtitle: '仅指定域名走代理（其余直连）',
        executables: ['chrome.exe'],
        iconDataUrl: makeSvgDataUrl('#D97706', 'G'),
        accent: '#B45309',
        enabled: true,
        pinned: false,
        mode: 'scoped',
        fallbackAction: 'direct',
        subRules: [
          { id: 'chrome-google', name: 'Google 与 YouTube', domains: ['google.com', 'google.com.hk', 'google.cn', 'googleapis.com', 'gstatic.com', 'googleusercontent.com', 'gvt1.com', 'gvt2.com', 'ggpht.com', 'google.dev', 'youtube.com', 'youtu.be', 'googlevideo.com', 'ytimg.com'], action: 'proxy' },
          { id: 'chrome-dev', name: 'GitHub 与开发资源', domains: ['github.com', 'githubusercontent.com', 'githubassets.com', 'github.io', 'githubcopilot.com', 'scriptcat.org', 'stackoverflow.com', 'npmjs.org', 'docker.com'], action: 'proxy' },
          { id: 'chrome-ai', name: 'AI 网站', domains: ['openai.com', 'chatgpt.com', 'oaistatic.com', 'anthropic.com', 'claude.ai', 'huggingface.co', 'copilot.microsoft.com', 'login.microsoftonline.com'], action: 'proxy' },
        ],
      },
      {
        id: 'muse',
        name: 'Muse',
        subtitle: '整个应用走代理（全局直连豁免名单除外）',
        executables: ['Muse.Root.exe', 'Muse.ChromeHost.exe'],
        iconDataUrl: makeSvgDataUrl('#0866FF', 'M'),
        accent: '#0866FF',
        enabled: true,
        pinned: false,
        mode: 'all',
        fallbackAction: 'proxy',
        subRules: [],
      },
    ],
  },
  builtinCore: {
    running: true,
    version: 'Mihomo v1.19.36',
    mixedPort: 17890,
    selectedMode: 'AI 地区优选',
    activeNode: '新加坡 01 | 三网推荐',
    activeDelay: 89,
    testing: false,
    nodes: [
      { name: '新加坡 01 | 三网推荐', type: 'VLESS', delay: 89, current: true, aiRegionOk: true, isBanner: false },
      { name: '日本东京 01 | 三网推荐', type: 'VLESS', delay: 136, current: false, aiRegionOk: true, isBanner: false },
      { name: '美国圣何塞 01 | Hysteria2', type: 'HYSTERIA2', delay: 172, current: false, aiRegionOk: true, isBanner: false },
      { name: '香港专线 | HKT', type: 'HYSTERIA2', delay: 42, current: false, aiRegionOk: false, isBanner: false },
    ],
  },
  coreRunning: true,
  nodeHealth: {
    status: 'healthy',
    nodeName: '新加坡 01 | 三网推荐',
    windowFailures: 0,
    consecutiveFails: 0,
  },
  chromeQuic: {
    supported: true,
    policyDisabled: false,
    policyScope: 'none',
    managedByUs: false,
    message: '未禁用 Chrome QUIC：Chrome 访问支持 HTTP/3 的站点（如 Google/YouTube）可能经 UDP/443 直连漏出',
  },
  upstreamOk: true,
  upstreamLatency: 1,
  sysProxyActive: true,
  sysProxyOverridden: false,
  sysProxyCurrent: '127.0.0.1:17897',
  routingEnabledSince: Date.now() - 180000,
  divert: {
    elevated: false,
    dllFound: false,
    driverDir: 'C:\\FlowGate\\data\\driver',
    active: false,
    blockedQuicCount: 0,
    trackedSockets: 0,
    message: '未检测到 WinDivert.dll（需自备 WinDivert.dll 与 WinDivert64.sys 放入驱动目录并以管理员运行）',
  },
  connections: {
    activeTotal: 22,
    proxiedActive: 13,
    directActive: 9,
    totalUp: 12420900,
    totalDown: 184910400,
    speedUp: 14200,
    speedDown: 362000,
    sessionStartedAt: Date.now() - 180000,
    appHits: {
      antigravity: { hitCount: 14, lastHitAt: Date.now() - 2000 },
      chrome: { hitCount: 45, lastHitAt: Date.now() - 800 },
      codex: { hitCount: 6, lastHitAt: Date.now() - 15000 },
    },
    procHits: {
      'language_server_windows_x64.exe': { hitCount: 14, lastHitAt: Date.now() - 2000 },
      'chrome.exe': { hitCount: 45, lastHitAt: Date.now() - 800 },
      'codex.exe': { hitCount: 6, lastHitAt: Date.now() - 15000 },
    },
    groups: [
      {
        key: 'agy-1',
        appId: 'antigravity',
        appName: 'Antigravity',
        ruleLabel: '全应用代理',
        displayTitle: 'Antigravity · 全应用代理',
        processes: ['language_server_windows_x64.exe'],
        action: 'proxy',
        activeCount: 5,
        totalCount: 14,
        bytesUp: 4240000,
        bytesDown: 31200000,
        sampleHosts: ['daily-cloudcode-pa.googleapis.com', 'generativelanguage.googleapis.com'],
        lastSeenAt: Date.now(),
      },
      {
        key: 'chrome-1',
        appId: 'chrome',
        appName: 'Google Chrome',
        ruleLabel: 'GitHub 与开发资源',
        displayTitle: 'Google Chrome · GitHub 与开发资源',
        processes: ['chrome.exe'],
        action: 'proxy',
        activeCount: 8,
        totalCount: 26,
        bytesUp: 3120000,
        bytesDown: 98400000,
        sampleHosts: ['github.com', 'objects.githubusercontent.com'],
        lastSeenAt: Date.now() - 800,
      },
      {
        key: 'chrome-2',
        appId: 'chrome',
        appName: 'Google Chrome',
        ruleLabel: '未命中子规则（其余直连）',
        displayTitle: 'Google Chrome · 未命中子规则（其余直连）',
        processes: ['chrome.exe'],
        action: 'direct',
        activeCount: 9,
        totalCount: 19,
        bytesUp: 1920000,
        bytesDown: 55310400,
        sampleHosts: ['www.bilibili.com', 'www.xiaohongshu.com'],
        lastSeenAt: Date.now() - 1200,
      },
    ],
    recentConns: [
      {
        id: 101,
        appId: 'antigravity',
        appName: 'Antigravity',
        ruleLabel: '全应用代理',
        process: 'language_server_windows_x64.exe',
        pid: 14820,
        protocol: 'CONNECT',
        targetHost: 'daily-cloudcode-pa.googleapis.com',
        targetPort: '443',
        action: 'proxy',
        bytesUp: 428100,
        bytesDown: 3912400,
        startedAt: Date.now() - 9000,
        active: true,
      },
      {
        id: 102,
        appId: 'chrome',
        appName: 'Google Chrome',
        ruleLabel: 'GitHub 与开发资源',
        process: 'chrome.exe',
        pid: 8820,
        protocol: 'CONNECT',
        targetHost: 'github.com',
        targetPort: '443',
        action: 'proxy',
        bytesUp: 91400,
        bytesDown: 1842000,
        startedAt: Date.now() - 11000,
        active: true,
      },
      {
        id: 103,
        appId: 'chrome',
        appName: 'Google Chrome',
        ruleLabel: '未命中子规则（其余直连）',
        process: 'chrome.exe',
        pid: 8820,
        protocol: 'CONNECT',
        targetHost: 'www.xiaohongshu.com',
        targetPort: '443',
        action: 'direct',
        bytesUp: 44200,
        bytesDown: 5420000,
        startedAt: Date.now() - 14000,
        active: true,
      },
    ],
  },
  lastError: '',
};

const mockProcesses: RunningApp[] = [
  {
    name: 'Muse.Root.exe',
    displayTitle: 'Muse.Root',
    exePath: 'C:\\Program Files\\WindowsApps\\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\\Muse.Root.exe',
    groupKey: 'c:\\program files\\windowsapps\\facebook.muse_7.19.0.0_x64__8xx8rvfyw5nnt',
    groupLabel: 'Facebook.Muse',
    processCount: 1,
    parentName: 'explorer.exe',
    iconDataUrl: makeSvgDataUrl('#0866FF', 'M'),
    isSystem: false,
  },
  {
    name: 'Muse.ChromeHost.exe',
    displayTitle: 'Muse.ChromeHost',
    exePath: 'C:\\Program Files\\WindowsApps\\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\\Muse.ChromeHost.exe',
    groupKey: 'c:\\program files\\windowsapps\\facebook.muse_7.19.0.0_x64__8xx8rvfyw5nnt',
    groupLabel: 'Facebook.Muse',
    processCount: 1,
    parentName: 'cmd.exe',
    iconDataUrl: makeSvgDataUrl('#0866FF', 'M'),
    isSystem: false,
  },
  {
    name: 'Antigravity.exe',
    displayTitle: 'Antigravity',
    exePath: 'C:\\Users\\AppData\\Local\\Programs\\Antigravity\\Antigravity.exe',
    groupKey: 'c:\\users\\appdata\\local\\programs\\antigravity',
    groupLabel: 'Antigravity',
    processCount: 6,
    parentName: 'explorer.exe',
    iconDataUrl: makeSvgDataUrl('#1D4ED8', 'A'),
    isSystem: false,
  },
  {
    name: 'chrome.exe',
    displayTitle: 'chrome',
    exePath: 'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
    groupKey: 'c:\\program files\\google\\chrome\\application',
    groupLabel: 'Application',
    processCount: 12,
    parentName: 'explorer.exe',
    iconDataUrl: makeSvgDataUrl('#D97706', 'G'),
    isSystem: false,
  },
  {
    name: 'Code.exe',
    displayTitle: 'Code',
    exePath: 'C:\\Users\\AppData\\Local\\Programs\\Microsoft VS Code\\Code.exe',
    groupKey: 'c:\\users\\appdata\\local\\programs\\microsoft vs code',
    groupLabel: 'Microsoft VS Code',
    processCount: 8,
    parentName: 'explorer.exe',
    iconDataUrl: makeSvgDataUrl('#0284C7', 'V'),
    isSystem: false,
  },
  {
    name: 'msedgewebview2.exe',
    displayTitle: 'msedgewebview2',
    exePath: 'C:\\Program Files (x86)\\Microsoft\\EdgeWebView\\Application\\msedgewebview2.exe',
    groupKey: 'c:\\program files (x86)\\microsoft\\edgewebview\\application',
    groupLabel: 'EdgeWebView',
    processCount: 9,
    parentName: 'Muse.Root.exe',
    iconDataUrl: makeSvgDataUrl('#475569', 'W'),
    isSystem: true,
  },
];

// Client-side domain normalizer & previewer mirroring Go's router.NormalizeDomainPattern & PreviewRuleDecision
export function normalizeDomainToken(raw: string): { domain: string; valid: boolean } {
  let s = raw.trim();
  if (!s) return { domain: '', valid: false };

  if (s.includes('://')) {
    try {
      const u = new URL(s);
      if (!u.hostname) return { domain: '', valid: false };
      s = u.hostname;
    } catch {
      return { domain: '', valid: false };
    }
  } else {
    const cut = s.search(/[/?#]/);
    if (cut >= 0) s = s.slice(0, cut);
  }

  s = s.trim();
  if (s.includes(':') && !s.startsWith('[')) {
    const [h] = s.split(':');
    if (h) s = h;
  }
  s = s.replace(/^\[|\]$/g, '').toLowerCase();

  while (s.startsWith('+.') || s.startsWith('*.') || s.startsWith('.')) {
    s = s.startsWith('+.') || s.startsWith('*.') ? s.slice(2) : s.slice(1);
  }
  s = s.replace(/\.$/, '');
  if (!s) return { domain: '', valid: false };

  if (s === 'localhost' || s === 'local' || s === 'cn' || /^\d{1,3}(\.\d{1,3}){3}$/.test(s)) {
    return { domain: s, valid: true };
  }

  if (/[\s@*$!%^&()=+[\]{}\\|;:'",<>?]/.test(s)) {
    return { domain: '', valid: false };
  }

  // Convert Chinese/IDN domains to canonical ASCII Punycode per-label (preserving underscores in labels)
  if (/[^\x00-\x7f]/.test(s)) {
    const normalizedDots = s.replace(/[。．｡]/g, '.');
    const parts = normalizedDots.split('.');
    const convertedParts: string[] = [];
    for (const part of parts) {
      if (!part) {
        convertedParts.push('');
        continue;
      }
      if (!/[^\x00-\x7f]/.test(part)) {
        convertedParts.push(part.toLowerCase());
        continue;
      }
      try {
        const converted = new URL(`http://${part}.invalid`).hostname
          .toLowerCase()
          .replace(/\.invalid$/, '');
        if (!converted) return { domain: '', valid: false };
        convertedParts.push(converted);
      } catch {
        return { domain: '', valid: false };
      }
    }
    s = convertedParts.join('.').replace(/\.$/, '');
  }

  if (s.length > 253 || /[\s@*$!%^&()=+[\]{}\\|;:'",<>?]/.test(s)) {
    return { domain: '', valid: false };
  }
  const labels = s.split('.');
  if (labels.length < 2) return { domain: '', valid: false };
  for (const lbl of labels) {
    if (!lbl || lbl.length > 63 || lbl.startsWith('-') || lbl.endsWith('-') || !/^[a-z0-9_-]+$/.test(lbl)) {
      return { domain: '', valid: false };
    }
  }
  return { domain: s, valid: true };
}

export function parseDomainText(rawText: string): { valid: string[]; invalid: string[] } {
  const tokens = rawText.split(/[,;\n\r\t ，；]+/);
  const seen = new Set<string>();
  const valid: string[] = [];
  const invalid: string[] = [];
  for (const tok of tokens) {
    const t = tok.trim();
    if (!t) continue;
    const res = normalizeDomainToken(t);
    if (!res.valid) {
      invalid.push(t);
      continue;
    }
    if (!seen.has(res.domain)) {
      seen.add(res.domain);
      valid.push(res.domain);
    }
  }
  return { valid, invalid };
}

function matchSuffix(host: string, patterns: string[]): string {
  for (const raw of patterns) {
    const { domain, valid } = normalizeDomainToken(raw);
    if (!valid) continue;
    if (host === domain || host.endsWith('.' + domain)) {
      return domain;
    }
  }
  return '';
}

export function previewRuleLocal(
  rule: AppRule,
  directDomains: string[],
  bypassLan: boolean,
  rawInput: string
): PreviewResult {
  const norm = normalizeDomainToken(rawInput);
  if (!norm.valid) {
    return {
      host: rawInput.trim(),
      valid: false,
      action: 'direct',
      ruleLabel: '',
      explanation: '请输入有效域名或网址（如 youtube.com 或 https://github.com/path）',
    };
  }
  const host = norm.domain;
  if (bypassLan && (host === 'localhost' || host.endsWith('.local') || host.startsWith('127.') || host.startsWith('192.168.') || host.startsWith('10.'))) {
    return {
      host,
      valid: true,
      action: 'direct',
      ruleLabel: '局域网直连',
      explanation: '本地或局域网地址始终走直连',
    };
  }

  if (rule.mode === 'scoped') {
    for (const sr of rule.subRules) {
      const hit = matchSuffix(host, sr.domains);
      if (hit) {
        const act: RouteAction = sr.action || 'proxy';
        return {
          host,
          valid: true,
          action: act,
          ruleLabel: sr.name,
          explanation: `命中子规则「${sr.name}」(${hit})`,
        };
      }
    }
    const fb = rule.fallbackAction === 'proxy' ? 'proxy' : 'direct';
    if (fb === 'proxy') {
      const dHit = matchSuffix(host, directDomains);
      if (dHit) {
        return {
          host,
          valid: true,
          action: 'direct',
          ruleLabel: '直连豁免域名',
          explanation: `命中全局直连豁免域名 (${dHit})`,
        };
      }
      return {
        host,
        valid: true,
        action: 'proxy',
        ruleLabel: '未命中子规则（默认代理）',
        explanation: '未命中任何子规则，按兜底策略走代理',
      };
    }
    return {
      host,
      valid: true,
      action: 'direct',
      ruleLabel: '未命中子规则（其余直连）',
      explanation: '不在指定域名名单内，按策略走直连',
    };
  }

  const dHit = matchSuffix(host, directDomains);
  if (dHit) {
    return {
      host,
      valid: true,
      action: 'direct',
      ruleLabel: '直连豁免域名',
      explanation: `命中全局直连豁免域名 (${dHit})，保持直连`,
    };
  }
  return {
    host,
    valid: true,
    action: 'proxy',
    ruleLabel: '全应用代理',
    explanation: '整个应用走代理，且该域名不在直连豁免名单内',
  };
}

export function applyThemeToDOM(theme: ThemeMode) {
  document.documentElement.setAttribute('data-theme', theme);
  try {
    localStorage.setItem('flowgate-theme', theme);
  } catch {
    // ignore storage errors
  }
}

export function applyBackdropToDOM(micaSupported: boolean) {
  document.documentElement.setAttribute('data-backdrop', micaSupported ? 'mica' : 'opaque');
}

export const bridge = {
  async getState(): Promise<DashboardState> {
    const b = getBackend();
    return b ? b.GetDashboardState() : structuredClone(mockState);
  },

  subscribeTelemetry(onTelemetry: (tel: TelemetryState) => void): () => void {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn<TelemetryState>('telemetry:tick', onTelemetry);
    }
    const timer = window.setInterval(() => {
      onTelemetry(structuredClone(mockState));
    }, 1800);
    return () => window.clearInterval(timer);
  },

  subscribeConfigUpdated(onUpdated: (state: DashboardState) => void): () => void {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn<DashboardState>('dashboard:updated', onUpdated);
    }
    return () => {};
  },

  async setTheme(theme: ThemeMode): Promise<DashboardState> {
    applyThemeToDOM(theme);
    const b = getBackend();
    if (b) return b.SetTheme(theme);
    mockState.config.theme = theme;
    return structuredClone(mockState);
  },

  async dismissNotice(): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.DismissNotice();
    mockState.systemNotice = '';
    return structuredClone(mockState);
  },

  async applySuggestedPort(role: 'listen' | 'builtin', newPort: number): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.ApplySuggestedPort(role, newPort);
    if (role === 'builtin') mockState.config.builtinMixedPort = newPort;
    else mockState.config.listenPort = newPort;
    mockState.portConflict = undefined;
    return structuredClone(mockState);
  },

  async setRoutingEnabled(enabled: boolean): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.SetRoutingEnabled(enabled);
    mockState.config.enabled = enabled;
    mockState.routingEnabledSince = enabled ? Date.now() : 0;
    return structuredClone(mockState);
  },

  async setAutoSwitchOnFail(enabled: boolean): Promise<DashboardState> {
    const b = getBackend();
    if (b?.SetAutoSwitchOnFail) return b.SetAutoSwitchOnFail(enabled);
    if (b) {
      return b.UpdateSettings({
        theme: mockState.config.theme,
        listenPort: mockState.config.listenPort,
        upstreamMode: mockState.config.upstreamMode,
        builtinMixedPort: mockState.config.builtinMixedPort,
        upstreamAddr: mockState.config.upstreamAddr,
        interceptMode: mockState.config.interceptMode,
        blockQuic: mockState.config.blockQuic,
        followProcessTree: mockState.config.followProcessTree,
        autoStart: mockState.config.autoStart,
        syncUserProxyEnv: mockState.config.syncUserProxyEnv,
        bypassLan: mockState.config.bypassLan,
        subRefreshHours: mockState.config.subRefreshHours,
        autoSwitchOnFail: enabled,
        connLogMode: mockState.config.connLogMode,
        directDomains: mockState.config.directDomains,
      });
    }
    mockState.config.autoSwitchOnFail = enabled;
    return structuredClone(mockState);
  },

  async updateSubRuleAction(appId: string, subRuleId: string, action: RouteAction): Promise<DashboardState> {
    const b = getBackend();
    if (b?.UpdateSubRuleAction) return b.UpdateSubRuleAction(appId, subRuleId, action);
    const app = mockState.config.apps.find((a) => a.id === appId);
    const sr = app?.subRules.find((r) => r.id === subRuleId);
    if (sr) sr.action = action;
    return structuredClone(mockState);
  },

  async setAutoStart(enabled: boolean): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.SetAutoStart(enabled);
    mockState.config.autoStart = enabled;
    return structuredClone(mockState);
  },

  async updateSettings(patch: SettingsPatch): Promise<DashboardState> {
    applyThemeToDOM(patch.theme);
    const b = getBackend();
    if (b) return b.UpdateSettings(patch);
    mockState.config = { ...mockState.config, ...patch };
    return structuredClone(mockState);
  },

  async repairSystemProxy(): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.RepairSystemProxy();
    mockState.sysProxyOverridden = false;
    return structuredClone(mockState);
  },

  async autoDetectUpstream(): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.AutoDetectUpstream();
    return structuredClone(mockState);
  },

  async importSubscriptionURL(name: string, rawURL: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.ImportSubscriptionURL(name, rawURL);
    return structuredClone(mockState);
  },

  async importSubscriptionContent(name: string, rawContent: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.ImportSubscriptionContent(name, rawContent);
    return structuredClone(mockState);
  },

  async importSubscriptionFile(): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.ImportSubscriptionFile();
    return structuredClone(mockState);
  },

  async refreshSubscription(subId: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.RefreshSubscription(subId);
    return structuredClone(mockState);
  },

  async activateSubscription(subId: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.ActivateSubscription(subId);
    mockState.config.activeSubId = subId;
    return structuredClone(mockState);
  },

  async deleteSubscription(subId: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.DeleteSubscription(subId);
    mockState.config.subs = mockState.config.subs.filter((s) => s.id !== subId);
    return structuredClone(mockState);
  },

  async selectProxyNode(nodeName: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.SelectProxyNode(nodeName);
    mockState.config.selectedNode = nodeName;
    mockState.builtinCore.selectedMode = nodeName;
    return structuredClone(mockState);
  },

  async testAllProxyNodes(): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.TestAllProxyNodes();
    return structuredClone(mockState);
  },

  async testSingleProxyNode(nodeName: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.TestSingleProxyNode(nodeName);
    return structuredClone(mockState);
  },

  async quickAddDomainRule(
    appId: string,
    processName: string,
    rawHost: string,
    action: 'proxy' | 'direct'
  ): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.QuickAddDomainRule(appId, processName, rawHost, action);
    return structuredClone(mockState);
  },

  async saveAppRule(rule: AppRule, moveConflicts: boolean): Promise<SaveRuleResult> {
    const b = getBackend();
    if (b) return b.SaveAppRuleWithOptions(rule, moveConflicts);
    const next = { ...rule, id: rule.id || `app-${Date.now()}` };
    const idx = mockState.config.apps.findIndex((a) => a.id === next.id);
    if (idx >= 0) mockState.config.apps[idx] = next;
    else mockState.config.apps.push(next);
    return { state: structuredClone(mockState), warnings: [] };
  },

  async toggleAppRule(appId: string, enabled: boolean): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.ToggleAppRule(appId, enabled);
    const item = mockState.config.apps.find((a) => a.id === appId);
    if (item) item.enabled = enabled;
    return structuredClone(mockState);
  },

  async deleteAppRule(appId: string): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.DeleteAppRule(appId);
    mockState.config.apps = mockState.config.apps.filter((a) => a.id !== appId);
    return structuredClone(mockState);
  },

  async restoreBuiltinPresets(): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.RestoreBuiltinPresets();
    return structuredClone(mockState);
  },

  async listRunningProcesses(includeSystem: boolean): Promise<RunningApp[]> {
    const b = getBackend();
    if (b) return b.ListRunningProcesses(includeSystem);
    return includeSystem ? mockProcesses : mockProcesses.filter((p) => !p.isSystem);
  },

  async pickExecutableFile(): Promise<RunningApp | null> {
    const b = getBackend();
    if (!b) return null;
    const res = await b.PickExecutableFile();
    return res && res.name ? res : null;
  },

  async closeConnection(id: number): Promise<boolean> {
    const b = getBackend();
    if (b) {
      if (typeof b.CloseConnection === 'function') {
        return b.CloseConnection(id);
      }
      await b.CloseActiveConnections();
      return true;
    }
    const target = mockState.connections.recentConns.find((c) => c.id === id);
    if (target && target.active) {
      target.active = false;
      mockState.connections.activeTotal = Math.max(0, mockState.connections.activeTotal - 1);
      if (target.action === 'proxy') {
        mockState.connections.proxiedActive = Math.max(0, mockState.connections.proxiedActive - 1);
      } else if (target.action === 'direct') {
        mockState.connections.directActive = Math.max(0, mockState.connections.directActive - 1);
      }
      return true;
    }
    return false;
  },

  async closeActiveConnections(): Promise<number> {
    const b = getBackend();
    return b ? b.CloseActiveConnections() : 6;
  },

  async clearConnectionHistory(): Promise<DashboardState> {
    const b = getBackend();
    if (b) return b.ClearConnectionHistory();
    return structuredClone(mockState);
  },

  async openDataFolder(): Promise<void> {
    const b = getBackend();
    if (b) await b.OpenDataFolder();
  },

  async openLogFolder(): Promise<void> {
    const b = getBackend();
    if (b?.OpenLogFolder) await b.OpenLogFolder();
    else if (b) await b.OpenDataFolder();
  },

  async setChromeQUICPolicy(disable: boolean): Promise<DashboardState> {
    const b = getBackend();
    if (b?.SetChromeQUICPolicy) return b.SetChromeQUICPolicy(disable);
    mockState.chromeQuic = {
      supported: true,
      policyDisabled: disable,
      policyScope: disable ? 'hkcu' : 'none',
      managedByUs: disable,
      message: disable
        ? '已写入用户级策略禁用 Chrome QUIC (HKCU QuicAllowed=0)，重启 Chrome 后生效（可随时一键还原）'
        : '未禁用 Chrome QUIC：Chrome 访问支持 HTTP/3 的站点可能经 UDP/443 直连漏出',
    };
    return structuredClone(mockState);
  },

  async updateDirectDomains(domains: string[]): Promise<DashboardState> {
    const b = getBackend();
    if (b?.UpdateDirectDomains) return b.UpdateDirectDomains(domains);
    mockState.config.directDomains = [...domains];
    return structuredClone(mockState);
  },

  async dismissNodeHealthNotice(): Promise<DashboardState> {
    const b = getBackend();
    if (b?.DismissNodeHealthNotice) return b.DismissNodeHealthNotice();
    if (mockState.nodeHealth) {
      mockState.nodeHealth.autoSwitched = false;
      if (mockState.nodeHealth.status === 'switched') mockState.nodeHealth.status = 'healthy';
    }
    return structuredClone(mockState);
  },

  async openDriverFolder(): Promise<void> {
    const b = getBackend();
    if (b) await b.OpenDriverFolder();
  },

  async requestAdminRestart(): Promise<void> {
    const b = getBackend();
    if (b) await b.RequestAdminRestart();
  },

  async quitApp(): Promise<void> {
    const b = getBackend();
    if (b) await b.QuitApp();
  },
};

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val >= 100 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`;
}

export function formatRate(bytesPerSec: number): string {
  return `${formatBytes(bytesPerSec)}/s`;
}

export function formatExpireDate(expireUnix: number): string {
  if (!expireUnix || expireUnix <= 0) return '长期有效';
  const d = new Date(expireUnix * 1000);
  if (Number.isNaN(d.getTime())) return '长期有效';
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} 到期`;
}

export type LatencyTier = 'good' | 'medium' | 'slow' | 'timeout' | 'untested';

export function getLatencyGrade(delay: number): { label: string; tier: LatencyTier } {
  if (delay < 0) return { label: '超时', tier: 'timeout' };
  if (!delay || delay === 0) return { label: '未测速', tier: 'untested' };
  if (delay < 100) return { label: `${delay} ms`, tier: 'good' };
  if (delay <= 200) return { label: `${delay} ms`, tier: 'medium' };
  return { label: `${delay} ms`, tier: 'slow' };
}
