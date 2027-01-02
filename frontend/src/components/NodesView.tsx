import React, { useMemo, useState } from 'react';
import { bridge, getLatencyGrade } from '../bridge';
import type { DashboardState } from '../types';
import { FluentPulseIcon, FluentRefreshIcon, FluentSearchIcon } from './Icons';

interface NodesViewProps {
  state: DashboardState;
  onStateChange: (next: DashboardState) => void;
  onGoSubscriptions: () => void;
}

type NodeFilter = 'all' | 'ai' | 'fast';

export const NodesView: React.FC<NodesViewProps> = ({
  state,
  onStateChange,
  onGoSubscriptions,
}) => {
  const { config, builtinCore, nodeHealth } = state;
  const [nodeQuery, setNodeQuery] = useState('');
  const [nodeFilter, setNodeFilter] = useState<NodeFilter>('all');
  const [testingNode, setTestingNode] = useState<string | null>(null);
  const [togglingAuto, setTogglingAuto] = useState(false);

  const isBuiltin = config.upstreamMode === 'builtin';
  const autoSwitchOn = config.autoSwitchOnFail !== false;
  const selectedMode = builtinCore.selectedMode || config.selectedNode || 'AI 地区优选';
  const activeLatency = getLatencyGrade(builtinCore.activeDelay);

  const realNodes = useMemo(() => {
    const list = builtinCore.nodes.filter((n) => !n.isBanner);
    const q = nodeQuery.trim().toLowerCase();
    const filtered = list.filter((n) => {
      if (nodeFilter === 'ai' && !n.aiRegionOk) return false;
      if (q && !n.name.toLowerCase().includes(q) && !n.type.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });

    if (nodeFilter === 'fast') {
      return [...filtered].sort((a, b) => {
        const da = a.delay > 0 ? a.delay : 999999;
        const db = b.delay > 0 ? b.delay : 999999;
        return da - db;
      });
    }
    return filtered;
  }, [builtinCore.nodes, nodeQuery, nodeFilter]);

  async function handleSelectModeOrNode(target: string) {
    const next = await bridge.selectProxyNode(target);
    onStateChange(next);
  }

  async function handleTestAll() {
    const next = await bridge.testAllProxyNodes();
    onStateChange(next);
  }

  async function handleTestSingle(e: React.MouseEvent, name: string) {
    e.stopPropagation();
    setTestingNode(name);
    try {
      const next = await bridge.testSingleProxyNode(name);
      onStateChange(next);
    } finally {
      setTestingNode(null);
    }
  }

  async function handleToggleAutoSwitch(enabled: boolean) {
    setTogglingAuto(true);
    try {
      const next = await bridge.setAutoSwitchOnFail(enabled);
      onStateChange(next);
    } finally {
      setTogglingAuto(false);
    }
  }

  return (
    <section className="fg-page fg-page-enter" aria-labelledby="nodes-page-heading">
      <div className="fg-page-header">
        <div>
          <h2 id="nodes-page-heading" className="fg-page-title">
            节点
          </h2>
          <p className="fg-page-subtitle">
            {isBuiltin
              ? `${builtinCore.version || 'Mihomo'}（${builtinCore.running ? '运行中' : '未启动'}）· 共 ${builtinCore.nodes.filter((n) => !n.isBanner).length} 个可用节点`
              : `当前处于外部上游代理模式（${config.upstreamAddr}）`}
          </p>
        </div>

        <div className="fg-page-actions">
          <button
            type="button"
            className="fg-btn fg-btn-subtle"
            onClick={onGoSubscriptions}
          >
            管理订阅
          </button>
          <button
            type="button"
            className="fg-btn fg-btn-primary"
            disabled={!isBuiltin || !builtinCore.running || builtinCore.testing}
            onClick={handleTestAll}
          >
            <FluentRefreshIcon size={14} className={builtinCore.testing ? 'fg-spin' : ''} />
            <span>{builtinCore.testing ? '测速中...' : '全部测速'}</span>
          </button>
        </div>
      </div>

      {/* Active node summary + Auto-failover inline card */}
      <div className="fg-card fg-nodes-summary-card">
        <div className="fg-nodes-summary-left">
          <span className="fg-meta-label">当前出站节点</span>
          <div className="fg-nodes-summary-main">
            <strong className="fg-nodes-summary-name">
              {isBuiltin
                ? builtinCore.activeNode || selectedMode
                : config.upstreamAddr || '未配置外部上游'}
            </strong>
            {isBuiltin && (
              <span className={`fg-latency-badge fg-num is-${activeLatency.tier}`}>
                <FluentPulseIcon size={13} />
                {activeLatency.label}
              </span>
            )}
          </div>
          {nodeHealth?.switchedTo && (
            <p className="fg-meta-hint">
              上次故障自动切换：{nodeHealth.switchedFrom} → <strong>{nodeHealth.switchedTo}</strong>
              {nodeHealth.switchedAt
                ? `（${new Date(nodeHealth.switchedAt).toLocaleTimeString('zh-CN', { hour12: false })}）`
                : ''}
            </p>
          )}
        </div>

        {isBuiltin && (
          <label className="fg-inline-switch-card">
            <div>
              <div className="fg-inline-switch-title">节点故障自动切换</div>
              <div className="fg-inline-switch-desc">
                {autoSwitchOn ? '已开启 · 异常探活失败时自动切至同组健康节点' : '已关闭 · 节点异常仅在托盘与概览提示'}
              </div>
            </div>
            <input
              type="checkbox"
              role="switch"
              className="fg-fluent-switch"
              checked={autoSwitchOn}
              disabled={togglingAuto}
              onChange={(e) => void handleToggleAutoSwitch(e.target.checked)}
              aria-label="节点故障自动切换"
            />
          </label>
        )}
      </div>

      {/* Strategy & Search Bar */}
      <div className="fg-card fg-nodes-card">
        <div className="fg-toolbar-row">
          <div className="fg-segmented" role="radiogroup" aria-label="选点模式">
            <label className={`fg-seg-item ${selectedMode === 'AI 地区优选' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="nodeSelectStrategy"
                checked={selectedMode === 'AI 地区优选'}
                onChange={() => void handleSelectModeOrNode('AI 地区优选')}
              />
              <span>AI 地区优选</span>
            </label>
            <label className={`fg-seg-item ${selectedMode === '自动选择' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="nodeSelectStrategy"
                checked={selectedMode === '自动选择'}
                onChange={() => void handleSelectModeOrNode('自动选择')}
              />
              <span>最低延迟自动</span>
            </label>
            {selectedMode !== 'AI 地区优选' && selectedMode !== '自动选择' && (
              <span className="fg-seg-item is-active">手动指定</span>
            )}
          </div>

          <div className="fg-toolbar-controls">
            <div className="fg-search-field">
              <FluentSearchIcon className="fg-search-icon" />
              <input
                type="search"
                className="fg-input fg-search-input"
                placeholder="搜索节点名或协议..."
                value={nodeQuery}
                onChange={(e) => setNodeQuery(e.target.value)}
              />
            </div>

            <select
              className="fg-select fg-select-sm"
              value={nodeFilter}
              onChange={(e) => setNodeFilter(e.target.value as NodeFilter)}
              aria-label="节点筛选排序"
            >
              <option value="all">全部节点 ({realNodes.length})</option>
              <option value="ai">仅 AI 可用地区</option>
              <option value="fast">按延迟升序</option>
            </select>
          </div>
        </div>

        {realNodes.length > 0 ? (
          <div className="fg-node-grid">
            {realNodes.map((n) => {
              const isPinned = selectedMode === n.name;
              const isActiveLeaf = n.current;
              const grade = getLatencyGrade(n.delay);

              return (
                <div
                  key={n.name}
                  className={`fg-node-tile ${isActiveLeaf ? 'is-selected' : ''}`}
                  onClick={() => void handleSelectModeOrNode(n.name)}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      void handleSelectModeOrNode(n.name);
                    }
                  }}
                >
                  <div className="fg-node-tile-main">
                    <div className="fg-node-tile-title-row">
                      {isActiveLeaf && <span className="fg-status-dot is-on" aria-hidden="true" />}
                      <span className="fg-node-tile-name" title={n.name}>
                        {n.name}
                      </span>
                    </div>
                    <div className="fg-node-tile-meta">
                      <span>{n.type}</span>
                      <span>·</span>
                      <span>{n.aiRegionOk ? 'AI 地区可用' : '常规地区'}</span>
                      {isPinned && (
                        <>
                          <span>·</span>
                          <span className="fg-text-accent">已固定</span>
                        </>
                      )}
                      {!isPinned && isActiveLeaf && (
                        <>
                          <span>·</span>
                          <span className="fg-text-accent">当前命中</span>
                        </>
                      )}
                    </div>
                  </div>

                  <button
                    type="button"
                    className={`fg-latency-btn fg-num is-${grade.tier}`}
                    onClick={(e) => void handleTestSingle(e, n.name)}
                    title="点击单独测速"
                  >
                    {testingNode === n.name ? '测速中' : n.delay === 0 ? '测速' : grade.label}
                  </button>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="fg-empty-panel">
            <p className="fg-empty-title">
              {config.subs.length === 0 ? '尚未导入订阅配置' : '没有匹配当前筛选条件的节点'}
            </p>
            <p className="fg-empty-desc">
              {config.subs.length === 0
                ? '前往订阅页导入在线订阅链接或本地 YAML 文件后，即可由内置 Mihomo 内核加载并测速节点。'
                : '请清空搜索词或切换为「全部节点」查看。'}
            </p>
            {config.subs.length === 0 && (
              <button type="button" className="fg-btn fg-btn-primary" onClick={onGoSubscriptions}>
                前往导入订阅
              </button>
            )}
          </div>
        )}
      </div>
    </section>
  );
};
