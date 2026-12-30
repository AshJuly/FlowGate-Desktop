import React, { useMemo, useState } from 'react';
import { bridge, formatBytes, formatExpireDate, getLatencyGrade } from '../bridge';
import type { DashboardState, SubItem } from '../types';
import { ModalDialog } from './ModalDialog';

interface SubscriptionsViewProps {
  state: DashboardState;
  onStateChange: (next: DashboardState) => void;
}

type ImportMode = 'url' | 'paste';
type NodeFilter = 'all' | 'ai' | 'fast';

export const SubscriptionsView: React.FC<SubscriptionsViewProps> = ({ state, onStateChange }) => {
  const { config, builtinCore } = state;

  const [importOpen, setImportOpen] = useState(false);
  const [importMode, setImportMode] = useState<ImportMode>('url');
  const [subName, setSubName] = useState('');
  const [subURL, setSubURL] = useState('');
  const [subRaw, setSubRaw] = useState('');
  const [importing, setImporting] = useState(false);
  const [importError, setImportError] = useState('');
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

  const [nodeQuery, setNodeQuery] = useState('');
  const [nodeFilter, setNodeFilter] = useState<NodeFilter>('all');
  const [testingNode, setTestingNode] = useState<string | null>(null);

  async function handleImportSubmit(e: React.FormEvent) {
    e.preventDefault();
    setImporting(true);
    setImportError('');
    try {
      const next =
        importMode === 'url'
          ? await bridge.importSubscriptionURL(subName, subURL)
          : await bridge.importSubscriptionContent(subName, subRaw);
      onStateChange(next);
      setSubName('');
      setSubURL('');
      setSubRaw('');
      setImportOpen(false);
    } catch (err: unknown) {
      setImportError(err instanceof Error ? err.message : String(err));
    } finally {
      setImporting(false);
    }
  }

  async function handleQuickInlineImport(e: React.FormEvent) {
    e.preventDefault();
    if (!subURL.trim()) return;
    setImporting(true);
    setImportError('');
    try {
      const next = await bridge.importSubscriptionURL(subName, subURL);
      onStateChange(next);
      setSubName('');
      setSubURL('');
    } catch (err: unknown) {
      setImportError(err instanceof Error ? err.message : String(err));
    } finally {
      setImporting(false);
    }
  }

  async function handleImportLocalFile() {
    setImporting(true);
    setImportError('');
    try {
      const next = await bridge.importSubscriptionFile();
      onStateChange(next);
      setImportOpen(false);
    } catch (err: unknown) {
      setImportError(err instanceof Error ? err.message : String(err));
    } finally {
      setImporting(false);
    }
  }

  async function handleRefreshSub(sub: SubItem) {
    setRefreshingId(sub.id);
    try {
      const next = await bridge.refreshSubscription(sub.id);
      onStateChange(next);
    } catch {
      const s = await bridge.getState();
      onStateChange(s);
    } finally {
      setRefreshingId(null);
    }
  }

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

  const selectedMode = builtinCore.selectedMode || config.selectedNode || 'AI 地区优选';
  const activeLatency = getLatencyGrade(builtinCore.activeDelay);

  return (
    <section className="fg-page-container fg-nodes-page" aria-labelledby="nodes-page-heading">
      <div className="fg-page-header">
        <div>
          <h2 id="nodes-page-heading" className="fg-page-title">
            节点与订阅
          </h2>
          <p className="fg-page-subtitle">
            内核：{builtinCore.version || 'Mihomo'}（{builtinCore.running ? '运行中' : '未启动'}）
            {config.subRefreshHours > 0
              ? ` · 每 ${config.subRefreshHours} 小时自动更新订阅`
              : ' · 仅手动更新订阅'}
          </p>
        </div>
        <div className="fg-page-actions">
          <button
            type="button"
            className="fg-btn-quiet"
            onClick={() => void bridge.openDataFolder()}
          >
            打开数据目录
          </button>
          <button
            type="button"
            className="fg-btn-primary"
            onClick={() => {
              setImportError('');
              setImportOpen(true);
            }}
          >
            + 导入订阅
          </button>
        </div>
      </div>

      {/* Top Section: Subscription Management */}
      <div className="fg-card fg-subs-top-card" aria-labelledby="subs-heading">
        <div className="fg-card-head">
          <div>
            <span id="subs-heading" className="fg-card-title">
              订阅管理
            </span>
            <span className="fg-card-head-meta fg-num">
              {config.subs.length > 0 ? `共 ${config.subs.length} 个订阅源` : '尚未导入订阅'}
            </span>
          </div>
          {config.subs.length > 0 && (
            <button
              type="button"
              className="fg-btn-quiet fg-btn-sm"
              onClick={() => {
                setImportError('');
                setImportOpen(true);
              }}
            >
              + 添加订阅源
            </button>
          )}
        </div>

        {config.subs.length === 0 ? (
          <form className="fg-inline-import" onSubmit={handleQuickInlineImport}>
            <p className="fg-sub-heading">导入订阅链接后即可由内置 Mihomo 内核独立提供节点</p>
            <div className="fg-form-row-split">
              <label className="fg-field">
                <span className="fg-field-label">订阅地址（支持 https://、clash://、sub://）</span>
                <input
                  type="url"
                  className="fg-input"
                  placeholder="粘贴订阅链接..."
                  value={subURL}
                  onChange={(e) => setSubURL(e.target.value)}
                  required
                />
              </label>
              <label className="fg-field">
                <span className="fg-field-label">备注名称（选填，留空自动识别）</span>
                <input
                  type="text"
                  className="fg-input"
                  placeholder="例如 常用订阅"
                  value={subName}
                  onChange={(e) => setSubName(e.target.value)}
                />
              </label>
            </div>
            {importError && <p className="fg-inline-err">{importError}</p>}
            <div className="fg-inline-import-actions">
              <button type="submit" className="fg-btn-primary" disabled={importing || !subURL.trim()}>
                {importing ? '正在拉取并加载节点...' : '导入并启用该订阅'}
              </button>
              <button type="button" className="fg-btn-quiet" onClick={handleImportLocalFile}>
                导入本地 YAML / TXT
              </button>
            </div>
          </form>
        ) : (
          <div className="fg-subs-strip-grid">
            {config.subs.map((s) => {
              const isActive = s.id === config.activeSubId;
              const usedBytes = s.uploadBytes + s.downloadBytes;
              const remainBytes = s.totalBytes > 0 ? Math.max(0, s.totalBytes - usedBytes) : 0;
              const quotaPct =
                s.totalBytes > 0 ? Math.min(100, Math.round((usedBytes / s.totalBytes) * 100)) : 0;

              return (
                <div
                  key={s.id}
                  className={`fg-sub-tile ${isActive ? 'is-active-sub' : ''}`}
                >
                  <button
                    type="button"
                    className="fg-sub-select-area"
                    onClick={async () => {
                      if (!isActive) {
                        const next = await bridge.activateSubscription(s.id);
                        onStateChange(next);
                      }
                    }}
                  >
                    <div className="fg-sub-tile-top">
                      <span className="fg-app-name">{s.name}</span>
                      {isActive && <span className="fg-pill-badge is-blue">当前启用</span>}
                    </div>

                    <div className="fg-sub-tile-meta fg-num">
                      <span>{s.nodeCount} 节点</span>
                      <span>·</span>
                      <span>更新于 {s.updatedAt}</span>
                    </div>

                    {s.totalBytes > 0 && (
                      <div className="fg-quota-wrap">
                        <div className="fg-quota-track" aria-hidden="true">
                          <div className="fg-quota-fill" style={{ width: `${quotaPct}%` }} />
                        </div>
                        <span className="fg-app-sub fg-num">
                          剩余 {formatBytes(remainBytes)} / 共 {formatBytes(s.totalBytes)}
                          {s.expireUnix > 0 ? ` · ${formatExpireDate(s.expireUnix)}` : ''}
                        </span>
                      </div>
                    )}

                    {s.totalBytes <= 0 && s.expireUnix > 0 && (
                      <p className="fg-app-sub fg-num">{formatExpireDate(s.expireUnix)}</p>
                    )}

                    {s.totalBytes <= 0 && s.expireUnix <= 0 && (
                      <p className="fg-app-sub">{s.url ? '在线订阅' : '本地导入节点'}</p>
                    )}

                    {s.lastError && <p className="fg-inline-err">{s.lastError}</p>}
                  </button>

                  <div className="fg-sub-tile-actions">
                    {s.url && (
                      <button
                        type="button"
                        className="fg-btn-quiet fg-btn-sm"
                        disabled={refreshingId === s.id}
                        onClick={() => handleRefreshSub(s)}
                      >
                        {refreshingId === s.id ? '更新中...' : '更新'}
                      </button>
                    )}
                    <button
                      type="button"
                      className="fg-row-action fg-row-remove"
                      onClick={async () => {
                        const next = await bridge.deleteSubscription(s.id);
                        onStateChange(next);
                      }}
                    >
                      删除
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Bottom Section: Node Selector & Latency Testing */}
      <div className="fg-card fg-nodes-list-card" aria-labelledby="nodes-heading">
        <div className="fg-card-head">
          <div className="fg-nodes-head-left">
            <span id="nodes-heading" className="fg-card-title">
              节点列表
            </span>
            <div className="fg-nodes-active-summary fg-num">
              {builtinCore.running ? (
                <>
                  <span>当前：{builtinCore.activeNode || selectedMode}</span>
                  <span className={`fg-latency-pill is-${activeLatency.tier}`}>
                    {activeLatency.label}
                  </span>
                </>
              ) : (
                <span className="fg-td-muted">导入订阅后可自动优选或手动指定线路</span>
              )}
            </div>
          </div>

          <button
            type="button"
            className="fg-btn-quiet"
            disabled={!builtinCore.running || builtinCore.testing}
            onClick={handleTestAll}
          >
            {builtinCore.testing ? '并发测速中...' : '全部节点测速'}
          </button>
        </div>

        <div className="fg-node-toolbar">
          <div className="fg-segmented" role="radiogroup" aria-label="选点模式">
            <label className={`fg-seg-option ${selectedMode === 'AI 地区优选' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="nodeSelectStrategy"
                checked={selectedMode === 'AI 地区优选'}
                onChange={() => handleSelectModeOrNode('AI 地区优选')}
              />
              <span>AI 地区优选（排除港/澳/陆/俄）</span>
            </label>
            <label className={`fg-seg-option ${selectedMode === '自动选择' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="nodeSelectStrategy"
                checked={selectedMode === '自动选择'}
                onChange={() => handleSelectModeOrNode('自动选择')}
              />
              <span>全部节点最低延迟</span>
            </label>
            {selectedMode !== 'AI 地区优选' && selectedMode !== '自动选择' && (
              <span className="fg-seg-option is-active">手动指定节点</span>
            )}
          </div>

          <div className="fg-node-filter-bar">
            <input
              type="search"
              className="fg-input fg-select-compact"
              placeholder="搜索节点名称或协议..."
              value={nodeQuery}
              onChange={(e) => setNodeQuery(e.target.value)}
            />
            <select
              className="fg-select fg-select-compact"
              value={nodeFilter}
              onChange={(e) => setNodeFilter(e.target.value as NodeFilter)}
              aria-label="节点筛选排序"
            >
              <option value="all">默认顺序 ({realNodes.length})</option>
              <option value="ai">仅 AI 可用地区</option>
              <option value="fast">按延迟从低到高</option>
            </select>
          </div>
        </div>

        <div className="fg-node-grid">
          {realNodes.map((n) => {
            const isPinned = selectedMode === n.name;
            const isActiveLeaf = n.current;
            const grade = getLatencyGrade(n.delay);

            return (
              <div
                key={n.name}
                className={`fg-node-row ${isActiveLeaf ? 'is-current-leaf' : ''}`}
                onClick={() => handleSelectModeOrNode(n.name)}
                role="button"
                tabIndex={0}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    void handleSelectModeOrNode(n.name);
                  }
                }}
              >
                <div className="fg-group-main">
                  <div className="fg-node-name-line">
                    {isActiveLeaf && <span className="fg-live-dot is-on" aria-hidden="true" />}
                    <span className="fg-group-title">{n.name}</span>
                  </div>
                  <span className="fg-group-hosts">
                    {n.type}
                    {n.aiRegionOk ? ' · AI 地区可用' : ' · 非 AI 支持地区'}
                    {isPinned ? ' · 已手动选中' : isActiveLeaf ? ' · 自动优选命中' : ''}
                  </span>
                </div>

                <div className="fg-group-stats fg-num">
                  <button
                    type="button"
                    className={`fg-delay-btn is-${grade.tier}`}
                    onClick={(e) => handleTestSingle(e, n.name)}
                    title="点击单独测速此节点"
                  >
                    {testingNode === n.name
                      ? '测速中'
                      : n.delay === 0
                      ? '测速'
                      : grade.label}
                  </button>
                </div>
              </div>
            );
          })}

          {realNodes.length === 0 && (
            <div className="fg-empty-box">
              <p>
                {config.subs.length === 0
                  ? '尚未导入订阅，请在上方粘贴订阅链接或点击「导入订阅」。'
                  : '没有匹配当前筛选条件的节点。'}
              </p>
            </div>
          )}
        </div>
      </div>

      <ModalDialog
        open={importOpen}
        title="导入订阅或节点配置"
        onClose={() => setImportOpen(false)}
      >
        <form className="fg-rule-form" onSubmit={handleImportSubmit}>
          <div className="fg-segmented" role="radiogroup" aria-label="导入方式">
            <label className={`fg-seg-option ${importMode === 'url' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="subImportMode"
                checked={importMode === 'url'}
                onChange={() => setImportMode('url')}
              />
              <span>在线订阅链接</span>
            </label>
            <label className={`fg-seg-option ${importMode === 'paste' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="subImportMode"
                checked={importMode === 'paste'}
                onChange={() => setImportMode('paste')}
              />
              <span>粘贴节点链接 / Clash YAML</span>
            </label>
          </div>

          <label className="fg-field">
            <span className="fg-field-label">订阅名称（选填，留空自动识别）</span>
            <input
              type="text"
              className="fg-input"
              placeholder="例如 常用订阅"
              value={subName}
              onChange={(e) => setSubName(e.target.value)}
            />
          </label>

          {importMode === 'url' ? (
            <label className="fg-field">
              <span className="fg-field-label">订阅 URL</span>
              <input
                type="text"
                className="fg-input"
                placeholder="https://... 或 clash://install-config?url=..."
                value={subURL}
                onChange={(e) => setSubURL(e.target.value)}
                autoFocus
                required
              />
            </label>
          ) : (
            <label className="fg-field">
              <span className="fg-field-label">节点内容（支持 vless/hy2/ss/vmess/trojan、Base64 或 YAML）</span>
              <textarea
                rows={6}
                className="fg-textarea"
                placeholder="粘贴节点分享链接（每行一条）或 Clash YAML 内容..."
                value={subRaw}
                onChange={(e) => setSubRaw(e.target.value)}
                required
              />
            </label>
          )}

          {importError && <p className="fg-inline-err">{importError}</p>}

          <div className="fg-dialog-footer">
            <button type="button" className="fg-btn-quiet" onClick={handleImportLocalFile}>
              从本地文件导入...
            </button>
            <button type="button" className="fg-btn-quiet" onClick={() => setImportOpen(false)}>
              取消
            </button>
            <button type="submit" className="fg-btn-primary" disabled={importing}>
              {importing ? '导入中...' : '确认导入'}
            </button>
          </div>
        </form>
      </ModalDialog>
    </section>
  );
};
