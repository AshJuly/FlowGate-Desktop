import React, { useState } from 'react';
import { bridge, formatBytes, formatExpireDate } from '../bridge';
import type { DashboardState, SubItem } from '../types';
import { FluentPlusIcon, FluentRefreshIcon } from './Icons';
import { ModalDialog } from './ModalDialog';

interface SubscriptionsViewProps {
  state: DashboardState;
  onStateChange: (next: DashboardState) => void;
  onGoNodes?: () => void;
}

type ImportMode = 'url' | 'paste';

export const SubscriptionsView: React.FC<SubscriptionsViewProps> = ({
  state,
  onStateChange,
  onGoNodes,
}) => {
  const { config, builtinCore } = state;

  const [importOpen, setImportOpen] = useState(false);
  const [importMode, setImportMode] = useState<ImportMode>('url');
  const [subName, setSubName] = useState('');
  const [subURL, setSubURL] = useState('');
  const [subRaw, setSubRaw] = useState('');
  const [importing, setImporting] = useState(false);
  const [importError, setImportError] = useState('');
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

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

  return (
    <section className="fg-page fg-page-enter" aria-labelledby="subs-page-heading">
      <div className="fg-page-header">
        <div>
          <h2 id="subs-page-heading" className="fg-page-title">
            订阅
          </h2>
          <p className="fg-page-subtitle">
            内置 {builtinCore.version || 'Mihomo'} 核心 ·{' '}
            {config.subRefreshHours > 0
              ? `每 ${config.subRefreshHours} 小时自动更新（失败自动保留原有节点）`
              : '仅手动刷新订阅'}
          </p>
        </div>

        <div className="fg-page-actions">
          <button
            type="button"
            className="fg-btn fg-btn-subtle"
            onClick={() => void bridge.openDataFolder()}
          >
            打开数据目录
          </button>
          <button
            type="button"
            className="fg-btn fg-btn-primary"
            onClick={() => {
              setImportError('');
              setImportOpen(true);
            }}
          >
            <FluentPlusIcon size={14} />
            <span>导入订阅</span>
          </button>
        </div>
      </div>

      {config.subs.length === 0 ? (
        <div className="fg-card fg-sub-empty-card">
          <form className="fg-inline-import" onSubmit={handleQuickInlineImport}>
            <h3 className="fg-section-title">导入首个订阅源</h3>
            <p className="fg-section-desc">
              粘贴在线订阅链接或导入本地 Clash YAML / 节点分享文本，导入后即由内置 Mihomo 核心接管代理出站。
            </p>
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
              <button
                type="submit"
                className="fg-btn fg-btn-primary"
                disabled={importing || !subURL.trim()}
              >
                {importing ? '正在拉取并加载节点...' : '导入并启用'}
              </button>
              <button
                type="button"
                className="fg-btn fg-btn-subtle"
                onClick={handleImportLocalFile}
              >
                导入本地 YAML / TXT
              </button>
            </div>
          </form>
        </div>
      ) : (
        <div className="fg-subs-grid">
          {config.subs.map((s) => {
            const isActive = s.id === config.activeSubId;
            const usedBytes = s.uploadBytes + s.downloadBytes;
            const remainBytes = s.totalBytes > 0 ? Math.max(0, s.totalBytes - usedBytes) : 0;
            const quotaPct =
              s.totalBytes > 0 ? Math.min(100, Math.round((usedBytes / s.totalBytes) * 100)) : 0;

            return (
              <article
                key={s.id}
                className={`fg-card fg-sub-card ${isActive ? 'is-active-sub' : ''}`}
              >
                <div className="fg-sub-card-head">
                  <div className="fg-sub-card-title-row">
                    <span className={`fg-status-dot ${isActive ? 'is-on' : 'is-off'}`} aria-hidden="true" />
                    <h3 className="fg-sub-card-name">{s.name}</h3>
                    {isActive && <span className="fg-pill is-accent">当前启用</span>}
                  </div>
                  <span className="fg-pill fg-num">{s.nodeCount} 节点</span>
                </div>

                <div className="fg-sub-card-meta fg-num">
                  <span>更新于 {s.updatedAt}</span>
                  <span>·</span>
                  <span>{s.url ? '在线订阅' : '本地导入'}</span>
                  {s.expireUnix > 0 && (
                    <>
                      <span>·</span>
                      <span>{formatExpireDate(s.expireUnix)}</span>
                    </>
                  )}
                </div>

                {s.totalBytes > 0 && (
                  <div className="fg-quota-wrap">
                    <div className="fg-quota-track" aria-hidden="true">
                      <div className="fg-quota-fill" style={{ width: `${quotaPct}%` }} />
                    </div>
                    <div className="fg-quota-labels fg-num">
                      <span>已用 {formatBytes(usedBytes)} ({quotaPct}%)</span>
                      <span>
                        剩余 <strong>{formatBytes(remainBytes)}</strong> / {formatBytes(s.totalBytes)}
                      </span>
                    </div>
                  </div>
                )}

                {s.lastError && <p className="fg-inline-err">{s.lastError}</p>}

                <div className="fg-sub-card-footer">
                  <div className="fg-sub-card-actions-left">
                    {!isActive ? (
                      <button
                        type="button"
                        className="fg-btn fg-btn-primary fg-btn-sm"
                        onClick={async () => {
                          const next = await bridge.activateSubscription(s.id);
                          onStateChange(next);
                        }}
                      >
                        切换启用
                      </button>
                    ) : (
                      onGoNodes && (
                        <button
                          type="button"
                          className="fg-btn fg-btn-subtle fg-btn-sm"
                          onClick={onGoNodes}
                        >
                          查看节点
                        </button>
                      )
                    )}
                    {s.url && (
                      <button
                        type="button"
                        className="fg-btn fg-btn-subtle fg-btn-sm"
                        disabled={refreshingId === s.id}
                        onClick={() => void handleRefreshSub(s)}
                      >
                        <FluentRefreshIcon size={13} className={refreshingId === s.id ? 'fg-spin' : ''} />
                        <span>{refreshingId === s.id ? '更新中...' : '立即更新'}</span>
                      </button>
                    )}
                  </div>

                  <button
                    type="button"
                    className="fg-btn-text is-danger"
                    onClick={async () => {
                      const next = await bridge.deleteSubscription(s.id);
                      onStateChange(next);
                    }}
                  >
                    删除
                  </button>
                </div>
              </article>
            );
          })}
        </div>
      )}

      <ModalDialog
        open={importOpen}
        title="导入订阅或节点配置"
        onClose={() => setImportOpen(false)}
      >
        <form className="fg-rule-form" onSubmit={handleImportSubmit}>
          <div className="fg-segmented" role="radiogroup" aria-label="导入方式">
            <label className={`fg-seg-item ${importMode === 'url' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="subImportMode"
                checked={importMode === 'url'}
                onChange={() => setImportMode('url')}
              />
              <span>在线订阅链接</span>
            </label>
            <label className={`fg-seg-item ${importMode === 'paste' ? 'is-active' : ''}`}>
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
            <button type="button" className="fg-btn fg-btn-subtle" onClick={handleImportLocalFile}>
              从本地文件导入...
            </button>
            <button type="button" className="fg-btn fg-btn-subtle" onClick={() => setImportOpen(false)}>
              取消
            </button>
            <button type="submit" className="fg-btn fg-btn-primary" disabled={importing}>
              {importing ? '导入中...' : '确认导入'}
            </button>
          </div>
        </form>
      </ModalDialog>
    </section>
  );
};
