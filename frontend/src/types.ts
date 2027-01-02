export type RouteAction = 'proxy' | 'direct' | 'block';
export type InterceptMode = 'sysproxy' | 'hybrid';
export type UpstreamMode = 'builtin' | 'external';
export type AppRouteMode = 'all' | 'scoped';
export type ThemeMode = 'system' | 'light' | 'dark';
export type ConnLogMode = 'managed' | 'all' | 'off';

export interface SubItem {
  id: string;
  name: string;
  url: string;
  updatedAt: string;
  updatedUnix: number;
  nodeCount: number;
  uploadBytes: number;
  downloadBytes: number;
  totalBytes: number;
  expireUnix: number;
  lastError?: string;
}

export interface NodeItem {
  name: string;
  type: string;
  delay: number;
  current: boolean;
  aiRegionOk: boolean;
  isBanner: boolean;
}

export interface CoreState {
  running: boolean;
  version: string;
  mixedPort: number;
  selectedMode: string;
  activeNode: string;
  activeDelay: number;
  testing: boolean;
  lastError?: string;
  nodes: NodeItem[];
}

export interface AggregatedCoreError {
  node: string;
  summary: string;
  sampleTarget: string;
  count: number;
  firstSeenAt: number;
  lastSeenAt: number;
}

export interface NodeHealthState {
  status: 'healthy' | 'unhealthy' | 'switched';
  nodeName: string;
  windowFailures: number;
  consecutiveFails: number;
  lastErrorSummary?: string;
  lastErrorAt?: number;
  suggestion?: string;
  allNodesUnhealthy?: boolean;
  probedCandidates?: number;
  totalCandidates?: number;
  autoSwitched?: boolean;
  switchedFrom?: string;
  switchedTo?: string;
  switchReason?: string;
  switchedAt?: number;
  userSelectedMode?: string;
  aggregatedErrors?: AggregatedCoreError[];
}

export interface ChromeQUICStatus {
  supported: boolean;
  policyDisabled: boolean;
  policyScope: 'hkcu' | 'hklm' | 'none';
  managedByUs: boolean;
  message: string;
}

export interface SubRule {
  id: string;
  name: string;
  domains: string[];
  action: RouteAction;
}

export interface AppRule {
  id: string;
  name: string;
  subtitle: string;
  executables: string[];
  executablePaths?: string[];
  iconDataUrl?: string;
  accent: string;
  enabled: boolean;
  pinned: boolean;
  mode: AppRouteMode;
  fallbackAction: 'proxy' | 'direct';
  subRules: SubRule[];
}

export interface AppConfig {
  schemaVersion: number;
  theme: ThemeMode;
  enabled: boolean;
  listenPort: number;
  upstreamMode: UpstreamMode;
  builtinMixedPort: number;
  controllerPort: number;
  selectedNode: string;
  autoSwitchOnFail?: boolean;
  connLogMode?: ConnLogMode;
  disableChromeQuic?: boolean;
  activeSubId: string;
  subRefreshHours: number;
  subs: SubItem[];
  upstreamAddr: string;
  interceptMode: InterceptMode;
  blockQuic: boolean;
  followProcessTree: boolean;
  autoStart: boolean;
  syncUserProxyEnv: boolean;
  bypassLan: boolean;
  directDomains: string[];
  apps: AppRule[];
}

export interface DivertStatus {
  elevated: boolean;
  dllFound: boolean;
  driverDir: string;
  active: boolean;
  blockedQuicCount: number;
  trackedSockets: number;
  message: string;
}

export interface GroupSummary {
  key: string;
  appId: string;
  appName: string;
  ruleLabel: string;
  displayTitle: string;
  processes?: string[];
  action: RouteAction;
  activeCount: number;
  totalCount: number;
  bytesUp: number;
  bytesDown: number;
  sampleHosts: string[];
  lastSeenAt: number;
}

export interface ConnRecord {
  id: number;
  appId: string;
  appName: string;
  ruleLabel: string;
  process: string;
  pid: number;
  protocol: string;
  targetHost: string;
  targetPort: string;
  action: RouteAction;
  bytesUp: number;
  bytesDown: number;
  startedAt: number;
  active: boolean;
}

export interface RuleHitStats {
  hitCount: number;
  lastHitAt: number;
}

export interface TrackerSnapshot {
  activeTotal: number;
  proxiedActive: number;
  directActive: number;
  totalUp: number;
  totalDown: number;
  speedUp: number;
  speedDown: number;
  sessionStartedAt?: number;
  groups: GroupSummary[];
  recentConns: ConnRecord[];
  appHits?: Record<string, RuleHitStats>;
  procHits?: Record<string, RuleHitStats>;
}

export interface PortConflictInfo {
  role: 'listen' | 'builtin';
  conflictPort: number;
  suggestedPort: number;
  message: string;
}

export interface TelemetryState {
  builtinCore: CoreState;
  nodeHealth?: NodeHealthState;
  chromeQuic?: ChromeQUICStatus;
  coreRunning: boolean;
  upstreamOk: boolean;
  upstreamLatency: number;
  sysProxyActive: boolean;
  sysProxyOverridden: boolean;
  sysProxyCurrent: string;
  routingEnabledSince?: number;
  divert: DivertStatus;
  connections: TrackerSnapshot;
  portConflict?: PortConflictInfo;
  systemNotice?: string;
  lastError: string;
}

export interface DashboardState extends TelemetryState {
  version: string;
  portable: boolean;
  micaSupported?: boolean;
  dataDir: string;
  logDir?: string;
  config: AppConfig;
}

export interface SaveRuleResult {
  state: DashboardState;
  warnings: string[];
}

export interface PreviewResult {
  host: string;
  valid: boolean;
  action: RouteAction;
  ruleLabel: string;
  explanation: string;
}

export interface SettingsPatch {
  theme: ThemeMode;
  listenPort: number;
  upstreamMode: UpstreamMode;
  builtinMixedPort: number;
  upstreamAddr: string;
  interceptMode: InterceptMode;
  blockQuic: boolean;
  followProcessTree: boolean;
  autoStart: boolean;
  syncUserProxyEnv: boolean;
  bypassLan: boolean;
  subRefreshHours: number;
  autoSwitchOnFail?: boolean;
  connLogMode?: ConnLogMode;
  directDomains: string[];
}

export interface RunningApp {
  name: string;
  displayTitle: string;
  exePath: string;
  groupKey: string;
  groupLabel: string;
  processCount: number;
  parentName: string;
  iconDataUrl: string;
  isSystem: boolean;
}
