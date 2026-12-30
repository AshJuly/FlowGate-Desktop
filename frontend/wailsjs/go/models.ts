export namespace config {
	
	export class SubRule {
	    id: string;
	    name: string;
	    domains: string[];
	    action: string;
	
	    static createFrom(source: any = {}) {
	        return new SubRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.domains = source["domains"];
	        this.action = source["action"];
	    }
	}
	export class AppRule {
	    id: string;
	    name: string;
	    subtitle: string;
	    executables: string[];
	    executablePaths?: string[];
	    iconDataUrl?: string;
	    accent: string;
	    enabled: boolean;
	    pinned: boolean;
	    mode: string;
	    fallbackAction: string;
	    subRules: SubRule[];
	
	    static createFrom(source: any = {}) {
	        return new AppRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.subtitle = source["subtitle"];
	        this.executables = source["executables"];
	        this.executablePaths = source["executablePaths"];
	        this.iconDataUrl = source["iconDataUrl"];
	        this.accent = source["accent"];
	        this.enabled = source["enabled"];
	        this.pinned = source["pinned"];
	        this.mode = source["mode"];
	        this.fallbackAction = source["fallbackAction"];
	        this.subRules = this.convertValues(source["subRules"], SubRule);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SubItem {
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
	
	    static createFrom(source: any = {}) {
	        return new SubItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.url = source["url"];
	        this.updatedAt = source["updatedAt"];
	        this.updatedUnix = source["updatedUnix"];
	        this.nodeCount = source["nodeCount"];
	        this.uploadBytes = source["uploadBytes"];
	        this.downloadBytes = source["downloadBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.expireUnix = source["expireUnix"];
	        this.lastError = source["lastError"];
	    }
	}
	export class Config {
	    schemaVersion: number;
	    theme: string;
	    enabled: boolean;
	    listenPort: number;
	    upstreamMode: string;
	    builtinMixedPort: number;
	    controllerPort: number;
	    controllerSecret: string;
	    selectedNode: string;
	    autoSwitchOnFail?: boolean;
	    connLogMode?: string;
	    disableChromeQuic?: boolean;
	    activeSubId: string;
	    subRefreshHours: number;
	    subs: SubItem[];
	    upstreamAddr: string;
	    interceptMode: string;
	    blockQuic: boolean;
	    followProcessTree: boolean;
	    autoStart: boolean;
	    syncUserProxyEnv: boolean;
	    bypassLan: boolean;
	    directDomains: string[];
	    apps: AppRule[];
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.schemaVersion = source["schemaVersion"];
	        this.theme = source["theme"];
	        this.enabled = source["enabled"];
	        this.listenPort = source["listenPort"];
	        this.upstreamMode = source["upstreamMode"];
	        this.builtinMixedPort = source["builtinMixedPort"];
	        this.controllerPort = source["controllerPort"];
	        this.controllerSecret = source["controllerSecret"];
	        this.selectedNode = source["selectedNode"];
	        this.autoSwitchOnFail = source["autoSwitchOnFail"];
	        this.connLogMode = source["connLogMode"];
	        this.disableChromeQuic = source["disableChromeQuic"];
	        this.activeSubId = source["activeSubId"];
	        this.subRefreshHours = source["subRefreshHours"];
	        this.subs = this.convertValues(source["subs"], SubItem);
	        this.upstreamAddr = source["upstreamAddr"];
	        this.interceptMode = source["interceptMode"];
	        this.blockQuic = source["blockQuic"];
	        this.followProcessTree = source["followProcessTree"];
	        this.autoStart = source["autoStart"];
	        this.syncUserProxyEnv = source["syncUserProxyEnv"];
	        this.bypassLan = source["bypassLan"];
	        this.directDomains = source["directDomains"];
	        this.apps = this.convertValues(source["apps"], AppRule);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace core {
	
	export class AggregatedCoreError {
	    node: string;
	    summary: string;
	    sampleTarget: string;
	    count: number;
	    firstSeenAt: number;
	    lastSeenAt: number;
	
	    static createFrom(source: any = {}) {
	        return new AggregatedCoreError(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.node = source["node"];
	        this.summary = source["summary"];
	        this.sampleTarget = source["sampleTarget"];
	        this.count = source["count"];
	        this.firstSeenAt = source["firstSeenAt"];
	        this.lastSeenAt = source["lastSeenAt"];
	    }
	}
	export class NodeItem {
	    name: string;
	    type: string;
	    delay: number;
	    current: boolean;
	    aiRegionOk: boolean;
	    isBanner: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NodeItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.delay = source["delay"];
	        this.current = source["current"];
	        this.aiRegionOk = source["aiRegionOk"];
	        this.isBanner = source["isBanner"];
	    }
	}
	export class CoreState {
	    running: boolean;
	    version: string;
	    mixedPort: number;
	    selectedMode: string;
	    activeNode: string;
	    activeDelay: number;
	    testing: boolean;
	    lastError?: string;
	    nodes: NodeItem[];
	
	    static createFrom(source: any = {}) {
	        return new CoreState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.version = source["version"];
	        this.mixedPort = source["mixedPort"];
	        this.selectedMode = source["selectedMode"];
	        this.activeNode = source["activeNode"];
	        this.activeDelay = source["activeDelay"];
	        this.testing = source["testing"];
	        this.lastError = source["lastError"];
	        this.nodes = this.convertValues(source["nodes"], NodeItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NodeHealthState {
	    status: string;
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
	
	    static createFrom(source: any = {}) {
	        return new NodeHealthState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.nodeName = source["nodeName"];
	        this.windowFailures = source["windowFailures"];
	        this.consecutiveFails = source["consecutiveFails"];
	        this.lastErrorSummary = source["lastErrorSummary"];
	        this.lastErrorAt = source["lastErrorAt"];
	        this.suggestion = source["suggestion"];
	        this.allNodesUnhealthy = source["allNodesUnhealthy"];
	        this.probedCandidates = source["probedCandidates"];
	        this.totalCandidates = source["totalCandidates"];
	        this.autoSwitched = source["autoSwitched"];
	        this.switchedFrom = source["switchedFrom"];
	        this.switchedTo = source["switchedTo"];
	        this.switchReason = source["switchReason"];
	        this.switchedAt = source["switchedAt"];
	        this.userSelectedMode = source["userSelectedMode"];
	        this.aggregatedErrors = this.convertValues(source["aggregatedErrors"], AggregatedCoreError);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace divert {
	
	export class Status {
	    elevated: boolean;
	    dllFound: boolean;
	    driverDir: string;
	    active: boolean;
	    blockedQuicCount: number;
	    trackedSockets: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.elevated = source["elevated"];
	        this.dllFound = source["dllFound"];
	        this.driverDir = source["driverDir"];
	        this.active = source["active"];
	        this.blockedQuicCount = source["blockedQuicCount"];
	        this.trackedSockets = source["trackedSockets"];
	        this.message = source["message"];
	    }
	}

}

export namespace main {
	
	export class PortConflictInfo {
	    role: string;
	    conflictPort: number;
	    suggestedPort: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new PortConflictInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.conflictPort = source["conflictPort"];
	        this.suggestedPort = source["suggestedPort"];
	        this.message = source["message"];
	    }
	}
	export class DashboardState {
	    version: string;
	    portable: boolean;
	    dataDir: string;
	    logDir: string;
	    config: config.Config;
	    builtinCore: core.CoreState;
	    nodeHealth: core.NodeHealthState;
	    chromeQuic: sysproxy.ChromeQUICStatus;
	    coreRunning: boolean;
	    upstreamOk: boolean;
	    upstreamLatency: number;
	    sysProxyActive: boolean;
	    sysProxyOverridden: boolean;
	    sysProxyCurrent: string;
	    divert: divert.Status;
	    connections: tracker.Snapshot;
	    portConflict?: PortConflictInfo;
	    systemNotice?: string;
	    lastError: string;
	
	    static createFrom(source: any = {}) {
	        return new DashboardState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.portable = source["portable"];
	        this.dataDir = source["dataDir"];
	        this.logDir = source["logDir"];
	        this.config = this.convertValues(source["config"], config.Config);
	        this.builtinCore = this.convertValues(source["builtinCore"], core.CoreState);
	        this.nodeHealth = this.convertValues(source["nodeHealth"], core.NodeHealthState);
	        this.chromeQuic = this.convertValues(source["chromeQuic"], sysproxy.ChromeQUICStatus);
	        this.coreRunning = source["coreRunning"];
	        this.upstreamOk = source["upstreamOk"];
	        this.upstreamLatency = source["upstreamLatency"];
	        this.sysProxyActive = source["sysProxyActive"];
	        this.sysProxyOverridden = source["sysProxyOverridden"];
	        this.sysProxyCurrent = source["sysProxyCurrent"];
	        this.divert = this.convertValues(source["divert"], divert.Status);
	        this.connections = this.convertValues(source["connections"], tracker.Snapshot);
	        this.portConflict = this.convertValues(source["portConflict"], PortConflictInfo);
	        this.systemNotice = source["systemNotice"];
	        this.lastError = source["lastError"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SaveRuleResult {
	    state: DashboardState;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new SaveRuleResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = this.convertValues(source["state"], DashboardState);
	        this.warnings = source["warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SettingsPatch {
	    theme: string;
	    listenPort: number;
	    upstreamMode: string;
	    builtinMixedPort: number;
	    upstreamAddr: string;
	    interceptMode: string;
	    blockQuic: boolean;
	    followProcessTree: boolean;
	    autoStart: boolean;
	    syncUserProxyEnv: boolean;
	    bypassLan: boolean;
	    subRefreshHours: number;
	    autoSwitchOnFail?: boolean;
	    connLogMode?: string;
	    directDomains: string[];
	
	    static createFrom(source: any = {}) {
	        return new SettingsPatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.theme = source["theme"];
	        this.listenPort = source["listenPort"];
	        this.upstreamMode = source["upstreamMode"];
	        this.builtinMixedPort = source["builtinMixedPort"];
	        this.upstreamAddr = source["upstreamAddr"];
	        this.interceptMode = source["interceptMode"];
	        this.blockQuic = source["blockQuic"];
	        this.followProcessTree = source["followProcessTree"];
	        this.autoStart = source["autoStart"];
	        this.syncUserProxyEnv = source["syncUserProxyEnv"];
	        this.bypassLan = source["bypassLan"];
	        this.subRefreshHours = source["subRefreshHours"];
	        this.autoSwitchOnFail = source["autoSwitchOnFail"];
	        this.connLogMode = source["connLogMode"];
	        this.directDomains = source["directDomains"];
	    }
	}

}

export namespace proc {
	
	export class RunningApp {
	    name: string;
	    displayTitle: string;
	    exePath: string;
	    groupKey: string;
	    groupLabel: string;
	    processCount: number;
	    parentName: string;
	    iconDataUrl: string;
	    isSystem: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RunningApp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.displayTitle = source["displayTitle"];
	        this.exePath = source["exePath"];
	        this.groupKey = source["groupKey"];
	        this.groupLabel = source["groupLabel"];
	        this.processCount = source["processCount"];
	        this.parentName = source["parentName"];
	        this.iconDataUrl = source["iconDataUrl"];
	        this.isSystem = source["isSystem"];
	    }
	}

}

export namespace router {
	
	export class PreviewResult {
	    host: string;
	    valid: boolean;
	    action: string;
	    ruleLabel: string;
	    explanation: string;
	
	    static createFrom(source: any = {}) {
	        return new PreviewResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.valid = source["valid"];
	        this.action = source["action"];
	        this.ruleLabel = source["ruleLabel"];
	        this.explanation = source["explanation"];
	    }
	}

}

export namespace sysproxy {
	
	export class ChromeQUICStatus {
	    supported: boolean;
	    policyDisabled: boolean;
	    policyScope: string;
	    managedByUs: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ChromeQUICStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.supported = source["supported"];
	        this.policyDisabled = source["policyDisabled"];
	        this.policyScope = source["policyScope"];
	        this.managedByUs = source["managedByUs"];
	        this.message = source["message"];
	    }
	}

}

export namespace tracker {
	
	export class ConnRecord {
	    id: number;
	    appId: string;
	    appName: string;
	    ruleLabel: string;
	    process: string;
	    pid: number;
	    protocol: string;
	    targetHost: string;
	    targetPort: string;
	    action: string;
	    bytesUp: number;
	    bytesDown: number;
	    startedAt: number;
	    active: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ConnRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.appId = source["appId"];
	        this.appName = source["appName"];
	        this.ruleLabel = source["ruleLabel"];
	        this.process = source["process"];
	        this.pid = source["pid"];
	        this.protocol = source["protocol"];
	        this.targetHost = source["targetHost"];
	        this.targetPort = source["targetPort"];
	        this.action = source["action"];
	        this.bytesUp = source["bytesUp"];
	        this.bytesDown = source["bytesDown"];
	        this.startedAt = source["startedAt"];
	        this.active = source["active"];
	    }
	}
	export class GroupSummary {
	    key: string;
	    appId: string;
	    appName: string;
	    ruleLabel: string;
	    displayTitle: string;
	    processes: string[];
	    action: string;
	    activeCount: number;
	    totalCount: number;
	    bytesUp: number;
	    bytesDown: number;
	    sampleHosts: string[];
	    lastSeenAt: number;
	
	    static createFrom(source: any = {}) {
	        return new GroupSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.appId = source["appId"];
	        this.appName = source["appName"];
	        this.ruleLabel = source["ruleLabel"];
	        this.displayTitle = source["displayTitle"];
	        this.processes = source["processes"];
	        this.action = source["action"];
	        this.activeCount = source["activeCount"];
	        this.totalCount = source["totalCount"];
	        this.bytesUp = source["bytesUp"];
	        this.bytesDown = source["bytesDown"];
	        this.sampleHosts = source["sampleHosts"];
	        this.lastSeenAt = source["lastSeenAt"];
	    }
	}
	export class Snapshot {
	    activeTotal: number;
	    proxiedActive: number;
	    directActive: number;
	    totalUp: number;
	    totalDown: number;
	    speedUp: number;
	    speedDown: number;
	    groups: GroupSummary[];
	    recentConns: ConnRecord[];
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.activeTotal = source["activeTotal"];
	        this.proxiedActive = source["proxiedActive"];
	        this.directActive = source["directActive"];
	        this.totalUp = source["totalUp"];
	        this.totalDown = source["totalDown"];
	        this.speedUp = source["speedUp"];
	        this.speedDown = source["speedDown"];
	        this.groups = this.convertValues(source["groups"], GroupSummary);
	        this.recentConns = this.convertValues(source["recentConns"], ConnRecord);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

