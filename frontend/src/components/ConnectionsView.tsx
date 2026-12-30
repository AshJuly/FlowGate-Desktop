import React, { useMemo, useState } from 'react';
import { bridge, formatBytes, formatRate } from '../bridge';
import type { AppRule, ConnRecord, DashboardState, RouteAction, RunningApp } from '../types';

export interface ConnRateInfo {
  up: number;
  down: number;
}

interface ConnectionsViewProps {
  state: DashboardState;
  connRates: Record<number, ConnRateInfo>;
  runningApps: RunningApp[];
  onQuickDomainAction: (
    appId: string,
    processName: string,
    host: string,
    action: 'proxy' | 'direct'
  ) => Promise<void>;
  onCloseConnection: (id: number) => Promise<void>;
  onCloseAllConnections: () => Promise<void>;
  onClearHistory: () => Promise<void>;
  onGoDashboard: () => void;
}

type ActionFilter = 'all' | RouteAction;

function resolveAppIcon(
  conn: ConnRecord,
  appById: Map<string, AppRule>,
  appByExe: Map<string, AppRule>,
  runningByExe: Map<string, RunningApp>
): { iconUrl?: string; accent: string; initial: string } {
  const byId = conn.appId ? appById.get(conn.appId) : undefined;
  const procKey = (conn.process || '').toLowerCase();
  const app = byId ?? (procKey ? appByExe.get(procKey) : undefined);
  if (app?.iconDataUrl) {
    return {
      iconUrl: app.iconDataUrl,
      accent: app.accent || '#1D4ED8',
      initial: (app.name[0] || 'A').toUpperCase(),
    };
  }
  const running = procKey ? runningByExe.get(procKey) : undefined;
  if (running?.iconDataUrl) {
    return {
      iconUrl: running.iconDataUrl,
      accent: '#1D4ED8',
      initial: (running.displayTitle[0] || 'A').toUpperCase(),
    };
  }
  const label = conn.appName || conn.process || 'A';
  return {
    accent: app?.accent || '#475569',
    initial: (label.trim()[0] || 'A').toUpperCase(),
  };
}

function formatDecisionLabel(action: RouteAction): string {
  if (action === 'proxy') return '走代理';
  if (action === 'block') return '拦截';
  return '直连';
}

function formatDecisionReason(c: ConnRecord): string {
  if (c.ruleLabel) return c.ruleLabel;
  if (c.action === 'proxy') return '命中应用代理规则';
  if (c.action === 'block') return '命中规则拦截';
  return '默认直连';
}

export const ConnectionsView: React.FC<ConnectionsViewProps> = ({
  state,
  connRates,
  runningApps,
  onQuickDomainAction,
  onCloseConnection,
  onCloseAllConnections,
  onClearHistory,
  onGoDashboard,
}) => {
  const { config, connections } = state;
  const [search, setSearch] = useState('');
  const [actionFilter, setActionFilter] = useState<ActionFilter>('all');
  const [closingId, setClosingId] = useState<number | null>(null);

  const appById = useMemo(() => {
    const m = new Map<string, AppRule>();
    for (const a of config.apps) m.set(a.id, a);
    return m;
  }, [config.apps]);

  const appByExe = useMemo(() => {
    const m = new Map<string, AppRule>();
    for (const a of config.apps) {
      for (const exe of a.executables) {
        m.set(exe.toLowerCase(), a);
      }
    }
    return m;
  }, [config.apps]);

  const runningByExe = useMemo(() => {
    const m = new Map<string, RunningApp>();
    for (const r of runningApps) {
      m.set(r.name.toLowerCase(), r);
    }
    return m;
  }, [runningApps]);

  const searchLower = search.trim().toLowerCase();

  const filteredConns = useMemo(() => {
    return connections.recentConns.filter((c) => {
      if (actionFilter !== 'all' && c.action !== actionFilter) return false;
      if (!searchLower) return true;
      return (
        c.targetHost.toLowerCase().includes(searchLower) ||
        c.process.toLowerCase().includes(searchLower) ||
        c.appName.toLowerCase().includes(searchLower) ||
        c.ruleLabel.toLowerCase().includes(searchLower)
      );
    });
  }, [connections.recentConns, actionFilter, searchLower]);

  async function handleCloseOne(id: number) {
    setClosingId(id);
    try {
      await onCloseConnection(id);
    } finally {
      setClosingId(null);
    }
  }

  return (
    <section className="fg-page-container" aria-labelledby="connections-heading">
      <div className="fg-page-header">
        <div>
          <h2 id="connections-heading" className="fg-page-title">
            实时连接
          </h2>
          <p className="fg-page-subtitle fg-num">
            活跃 {connections.activeTotal} 条 · 走代理 {connections.proxiedActive} 条 · 直连{' '}
            {connections.directActive} 条 · 实时 ↓ {formatRate(connections.speedDown)} ↑{' '}
            {formatRate(connections.speedUp)}
          </p>
        </div>

        <div className="fg-page-actions">
          <button
            type="button"
            className="fg-btn-quiet"
            onClick={() => void bridge.openLogFolder()}
          >
            打开日志目录
          </button>
          <button
            type="button"
            className="fg-btn-quiet"
            onClick={() => void onClearHistory()}
          >
            清空已结束
          </button>
          <button
            type="button"
            className="fg-btn-quiet"
            onClick={() => void onCloseAllConnections()}
          >
            断开全部连接
          </button>
        </div>
      </div>

      <div className="fg-card fg-conn-card">
        <div className="fg-conn-toolbar">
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
              placeholder="按目标域名、进程名、应用名或命中原因过滤..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>

          <div className="fg-segmented fg-segmented-compact" role="radiogroup" aria-label="判定筛选">
            {(
              [
                ['all', '全部'],
                ['proxy', '走代理'],
                ['direct', '直连'],
                ['block', '拦截'],
              ] as const
            ).map(([val, label]) => (
              <label
                key={val}
                className={`fg-seg-option ${actionFilter === val ? 'is-active' : ''}`}
              >
                <input
                  type="radio"
                  name="connActionFilter"
                  checked={actionFilter === val}
                  onChange={() => setActionFilter(val)}
                />
                <span>{label}</span>
              </label>
            ))}
          </div>
        </div>

        {filteredConns.length > 0 ? (
          <div className="fg-conn-table-wrap">
            <table className="fg-table fg-conn-table">
              <thead>
                <tr>
                  <th>应用</th>
                  <th>目标域名</th>
                  <th>判定</th>
                  <th>实时速率</th>
                  <th>累计流量</th>
                  <th className="fg-th-actions">操作</th>
                </tr>
              </thead>
              <tbody>
                {filteredConns.map((c) => {
                  const iconInfo = resolveAppIcon(c, appById, appByExe, runningByExe);
                  const rate = connRates[c.id];
                  return (
                    <tr key={c.id} className={!c.active ? 'is-closed-row' : ''}>
                      <td>
                        <div className="fg-conn-app-cell">
                          {iconInfo.iconUrl ? (
                            <img src={iconInfo.iconUrl} alt="" className="fg-conn-app-icon" />
                          ) : (
                            <span
                              className="fg-conn-app-avatar"
                              style={{
                                color: iconInfo.accent,
                                backgroundColor: `${iconInfo.accent}18`,
                              }}
                              aria-hidden="true"
                            >
                              {iconInfo.initial}
                            </span>
                          )}
                          <div className="fg-conn-app-meta">
                            <span className="fg-td-strong">
                              {c.appName || c.process || '未知应用'}
                            </span>
                            <span className="fg-td-muted fg-num">
                              {c.process || '未知进程'}
                              {c.pid ? ` · PID ${c.pid}` : ''}
                            </span>
                          </div>
                        </div>
                      </td>

                      <td>
                        <div className="fg-conn-host fg-num" title={`${c.targetHost}:${c.targetPort}`}>
                          <span className="fg-conn-hostname">{c.targetHost}</span>
                          {c.targetPort && <span className="fg-td-muted">:{c.targetPort}</span>}
                        </div>
                        <div className="fg-td-muted fg-conn-proto">{c.protocol || 'TCP'}</div>
                      </td>

                      <td>
                        <div className="fg-decision-cell">
                          <span
                            className={`fg-route-tag ${
                              c.action === 'proxy'
                                ? 'is-proxy'
                                : c.action === 'block'
                                ? 'is-block'
                                : 'is-direct'
                            }`}
                          >
                            {formatDecisionLabel(c.action)}
                          </span>
                          <span className="fg-decision-reason" title={formatDecisionReason(c)}>
                            {formatDecisionReason(c)}
                          </span>
                        </div>
                      </td>

                      <td className="fg-num">
                        {c.active ? (
                          <div className="fg-traffic-cell">
                            <span className="fg-rate-down">
                              ↓ {rate ? formatRate(rate.down) : '0 B/s'}
                            </span>
                            <span className="fg-td-muted">
                              ↑ {rate ? formatRate(rate.up) : '0 B/s'}
                            </span>
                          </div>
                        ) : (
                          <span className="fg-td-muted">已结束</span>
                        )}
                      </td>

                      <td className="fg-num">
                        <div className="fg-traffic-cell">
                          <span>↓ {formatBytes(c.bytesDown)}</span>
                          <span className="fg-td-muted">↑ {formatBytes(c.bytesUp)}</span>
                        </div>
                      </td>

                      <td className="fg-td-actions">
                        <div className="fg-conn-row-actions">
                          {c.targetHost && c.action !== 'proxy' && (
                            <button
                              type="button"
                              className="fg-quick-rule-btn"
                              onClick={() =>
                                void onQuickDomainAction(c.appId, c.process, c.targetHost, 'proxy')
                              }
                            >
                              + 走代理
                            </button>
                          )}
                          {c.targetHost && c.action !== 'direct' && (
                            <button
                              type="button"
                              className="fg-quick-rule-btn"
                              onClick={() =>
                                void onQuickDomainAction(c.appId, c.process, c.targetHost, 'direct')
                              }
                            >
                              + 直连
                            </button>
                          )}
                          {c.active && (
                            <button
                              type="button"
                              className="fg-quick-rule-btn is-danger"
                              disabled={closingId === c.id}
                              onClick={() => void handleCloseOne(c.id)}
                            >
                              {closingId === c.id ? '断开中' : '断开'}
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="fg-empty-state">
            <div className="fg-empty-icon" aria-hidden="true">
              <svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6">
                <path d="M4 12h4l3-7 4 14 3-7h2" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
            </div>
            {searchLower || actionFilter !== 'all' ? (
              <>
                <p className="fg-empty-title">没有找到符合条件的连接记录</p>
                <p className="fg-empty-desc">
                  试试清空顶部的域名/进程搜索词，或切回「全部」流向查看所有连接。
                </p>
                <button
                  type="button"
                  className="fg-btn-quiet"
                  onClick={() => {
                    setSearch('');
                    setActionFilter('all');
                  }}
                >
                  重置筛选条件
                </button>
              </>
            ) : !config.enabled ? (
              <>
                <p className="fg-empty-title">分流总开关当前处于关闭状态</p>
                <p className="fg-empty-desc">
                  开启首页分流开关后，经过本地分流端口的应用请求会实时出现在这里，方便查看去向并一键加规则。
                </p>
                <button type="button" className="fg-btn-primary" onClick={onGoDashboard}>
                  返回仪表盘开启分流
                </button>
              </>
            ) : (
              <>
                <p className="fg-empty-title">暂时还没有捕获到新的应用连接</p>
                <p className="fg-empty-desc">
                  打开浏览器或已配置分流规则的应用访问任意网页后，这里会实时列出目标域名、分流判定原因和流量速率。
                </p>
              </>
            )}
          </div>
        )}
      </div>
    </section>
  );
};
