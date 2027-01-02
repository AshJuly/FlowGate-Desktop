import React, { useEffect, useRef, useState } from 'react';
import { bridge, parseDomainText } from '../bridge';
import type { ConnLogMode, DashboardState, InterceptMode, ThemeMode, UpstreamMode } from '../types';

interface SettingsViewProps {
  state: DashboardState;
  onStateChange: (next: DashboardState) => void;
  focusDirectDomains?: boolean;
  onClearFocusDirectDomains?: () => void;
}

export const SettingsView: React.FC<SettingsViewProps> = ({
  state,
  onStateChange,
  focusDirectDomains,
  onClearFocusDirectDomains,
}) => {
  const { config, divert, chromeQuic, portable, dataDir, logDir, version } = state;

  const directDomainsRef = useRef<HTMLTextAreaElement>(null);
  const [theme, setTheme] = useState<ThemeMode>(config.theme || 'system');
  const [listenPort, setListenPort] = useState(String(config.listenPort));
  const [upstreamMode, setUpstreamMode] = useState<UpstreamMode>(config.upstreamMode);
  const [builtinMixedPort, setBuiltinMixedPort] = useState(String(config.builtinMixedPort));
  const [upstreamAddr, setUpstreamAddr] = useState(config.upstreamAddr);
  const [interceptMode, setInterceptMode] = useState<InterceptMode>(config.interceptMode);
  const [blockQuic, setBlockQuic] = useState(config.blockQuic);
  const [followProcessTree, setFollowProcessTree] = useState(config.followProcessTree);
  const [syncUserProxyEnv, setSyncUserProxyEnv] = useState(config.syncUserProxyEnv);
  const [bypassLan, setBypassLan] = useState(config.bypassLan);
  const [autoStart, setAutoStart] = useState(config.autoStart);
  const [subRefreshHours, setSubRefreshHours] = useState(config.subRefreshHours);
  const [autoSwitchOnFail, setAutoSwitchOnFail] = useState(config.autoSwitchOnFail !== false);
  const [connLogMode, setConnLogMode] = useState<ConnLogMode>(config.connLogMode || 'managed');
  const [directDomainsText, setDirectDomainsText] = useState(config.directDomains.join(', '));
  const [confirmChromeQuic, setConfirmChromeQuic] = useState(false);
  const [busyChromeQuic, setBusyChromeQuic] = useState(false);
  const [busyAutoSwitch, setBusyAutoSwitch] = useState(false);

  const [savedNotice, setSavedNotice] = useState('');
  const [saveError, setSaveError] = useState('');

  // Keep instant-sync switches consistent whenever config changes externally (e.g., Overview toggle or file hot-reload)
  useEffect(() => {
    setTheme(config.theme || 'system');
  }, [config.theme]);

  useEffect(() => {
    setAutoSwitchOnFail(config.autoSwitchOnFail !== false);
  }, [config.autoSwitchOnFail]);

  useEffect(() => {
    setAutoStart(config.autoStart);
  }, [config.autoStart]);

  useEffect(() => {
    if (!focusDirectDomains) return;
    const el = directDomainsRef.current;
    if (el) {
      el.scrollIntoView({ behavior: 'smooth', block: 'center' });
      el.focus();
    }
    onClearFocusDirectDomains?.();
  }, [focusDirectDomains, onClearFocusDirectDomains]);

  async function handleInstantThemeChange(nextTheme: ThemeMode) {
    setTheme(nextTheme);
    const next = await bridge.setTheme(nextTheme);
    onStateChange(next);
  }

  async function handleInstantAutoSwitch(enabled: boolean) {
    const prev = autoSwitchOnFail;
    setSaveError('');
    setAutoSwitchOnFail(enabled);
    setBusyAutoSwitch(true);
    try {
      const next = await bridge.setAutoSwitchOnFail(enabled);
      onStateChange(next);
      setSavedNotice(enabled ? '节点故障自动切换已立即开启' : '节点故障自动切换已立即关闭');
      window.setTimeout(() => setSavedNotice(''), 2500);
    } catch (err: unknown) {
      setAutoSwitchOnFail(prev);
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyAutoSwitch(false);
    }
  }

  function handleNormalizeDirectBlur() {
    const { valid, invalid } = parseDomainText(directDomainsText);
    if (invalid.length === 0) {
      setDirectDomainsText(valid.join(', '));
    }
  }

  async function handleSave(e: React.FormEvent) {
    e.preventDefault();
    setSaveError('');
    setSavedNotice('');

    const { valid, invalid } = parseDomainText(directDomainsText);
    if (invalid.length > 0) {
      setSaveError(`直连豁免域名中存在格式错误的条目：${invalid.join(', ')}`);
      return;
    }

    const portNum = Number.parseInt(listenPort, 10) || 17897;
    const builtinPortNum = Number.parseInt(builtinMixedPort, 10) || 17890;

    try {
      const next = await bridge.updateSettings({
        theme,
        listenPort: portNum,
        upstreamMode,
        builtinMixedPort: builtinPortNum,
        upstreamAddr: upstreamAddr.trim(),
        interceptMode,
        blockQuic: interceptMode === 'hybrid' ? true : blockQuic,
        followProcessTree,
        autoStart,
        syncUserProxyEnv,
        bypassLan,
        subRefreshHours,
        autoSwitchOnFail,
        connLogMode,
        directDomains: valid,
      });
      setDirectDomainsText(valid.join(', '));
      onStateChange(next);
      setSavedNotice('设置已保存并生效');
      window.setTimeout(() => setSavedNotice(''), 2500);
    } catch (err: unknown) {
      setSaveError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleAutoDetect() {
    const next = await bridge.autoDetectUpstream();
    onStateChange(next);
    setUpstreamAddr(next.config.upstreamAddr);
    setSavedNotice(`已识别本机端口 ${next.config.upstreamAddr}`);
    window.setTimeout(() => setSavedNotice(''), 2500);
  }

  async function handleChromeQuicToggle(disable: boolean) {
    setBusyChromeQuic(true);
    setSaveError('');
    try {
      const next = await bridge.setChromeQUICPolicy(disable);
      onStateChange(next);
      setConfirmChromeQuic(false);
      setSavedNotice(
        disable
          ? '已写入 Chrome 禁用 QUIC 策略（请重启 Chrome 生效）'
          : '已还原 Chrome QUIC 策略（请重启 Chrome 生效）'
      );
      window.setTimeout(() => setSavedNotice(''), 3500);
    } catch (err: unknown) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyChromeQuic(false);
    }
  }

  return (
    <section className="fg-page fg-page-enter" aria-labelledby="settings-heading">
      <div className="fg-page-header">
        <div>
          <h2 id="settings-heading" className="fg-page-title">
            设置
          </h2>
          <p className="fg-page-subtitle">
            FlowGate Desktop v{version}（仅支持 Windows 10/11 x64，系统代理层分流）· 关闭窗口默认最小化至托盘。
          </p>
        </div>
        <div className="fg-page-actions">
          {savedNotice && <span className="fg-save-pill">{savedNotice}</span>}
          <button
            type="button"
            className="fg-btn fg-btn-subtle"
            onClick={() => void bridge.quitApp()}
          >
            退出并恢复代理
          </button>
        </div>
      </div>

      <form className="fg-settings-stack" onSubmit={handleSave}>
        {/* Section 1: Appearance & Updates */}
        <div className="fg-card fg-settings-section">
          <h3 className="fg-section-title">外观与常规</h3>
          <div className="fg-form-row-split">
            <div className="fg-field">
              <span className="fg-field-label">界面主题（点击即时生效）</span>
              <div className="fg-segmented" role="radiogroup" aria-label="界面外观主题">
                <label className={`fg-seg-item ${theme === 'system' ? 'is-active' : ''}`}>
                  <input
                    type="radio"
                    name="themeMode"
                    checked={theme === 'system'}
                    onChange={() => void handleInstantThemeChange('system')}
                  />
                  <span>跟随系统</span>
                </label>
                <label className={`fg-seg-item ${theme === 'light' ? 'is-active' : ''}`}>
                  <input
                    type="radio"
                    name="themeMode"
                    checked={theme === 'light'}
                    onChange={() => void handleInstantThemeChange('light')}
                  />
                  <span>浅色</span>
                </label>
                <label className={`fg-seg-item ${theme === 'dark' ? 'is-active' : ''}`}>
                  <input
                    type="radio"
                    name="themeMode"
                    checked={theme === 'dark'}
                    onChange={() => void handleInstantThemeChange('dark')}
                  />
                  <span>深色</span>
                </label>
              </div>
            </div>

            <label className="fg-field">
              <span className="fg-field-label">在线订阅自动更新间隔</span>
              <select
                className="fg-select"
                value={subRefreshHours}
                onChange={(e) => setSubRefreshHours(Number.parseInt(e.target.value, 10))}
              >
                <option value={6}>每 6 小时自动更新</option>
                <option value={12}>每 12 小时自动更新</option>
                <option value={24}>每 24 小时自动更新（默认）</option>
                <option value={0}>关闭自动更新（仅手动刷新）</option>
              </select>
            </label>
          </div>

          <div className="fg-setting-strip">
            <div>
              <div className="fg-switch-title">
                存储模式：{portable ? '便携模式（数据位于程序目录 ./data）' : '安装模式（数据位于用户 Roaming 目录）'}
              </div>
              <div className="fg-switch-desc">
                数据目录：{dataDir} · 日志目录：{logDir || `${dataDir}\\logs`}。外部编辑 desktop-config.json 会自动检测并热加载或合并，避免静默覆盖。
              </div>
            </div>
            <div className="fg-strip-actions">
              <button type="button" className="fg-btn fg-btn-subtle fg-btn-sm" onClick={() => void bridge.openLogFolder()}>
                打开日志目录
              </button>
              <button type="button" className="fg-btn fg-btn-subtle fg-btn-sm" onClick={() => void bridge.openDataFolder()}>
                打开数据目录
              </button>
            </div>
          </div>
        </div>

        {/* Section 2: Failover & Logging */}
        <div className="fg-card fg-settings-section">
          <h3 className="fg-section-title">故障自愈与连接日志</h3>
          <div className="fg-switch-list">
            <label className="fg-switch-row">
              <div>
                <div className="fg-switch-title">节点故障自动切换（即时生效）</div>
                <div className="fg-switch-desc">
                  当前节点 60 秒内 ≥10 条或连续 ≥5 条连接失败且主动连通性探活不通过时，自动切至同组健康节点（单节点 5 分钟冷却，不覆盖原固定选点配置）。
                </div>
              </div>
              <input
                type="checkbox"
                role="switch"
                className="fg-fluent-switch"
                checked={autoSwitchOnFail}
                disabled={busyAutoSwitch}
                onChange={(e) => void handleInstantAutoSwitch(e.target.checked)}
              />
            </label>
          </div>

          <label className="fg-field">
            <span className="fg-field-label">
              连接判定日志范围（高频重复的「进程 + 目标 + 动作」自动按 30 秒 / 200 次聚合计数，单文件 5MB 轮转保留 3 份，自动脱敏密钥与订阅链接）
            </span>
            <select
              className="fg-select"
              value={connLogMode}
              onChange={(e) => setConnLogMode(e.target.value as ConnLogMode)}
            >
              <option value="managed">仅记录已配置分流规则的应用（默认）</option>
              <option value="all">记录全部经过本地代理的应用连接（排查未知进程时使用）</option>
              <option value="off">关闭连接明细日志（仅记事件、切换与告警/错误）</option>
            </select>
          </label>
        </div>

        {/* Section 3: Core, Ports & Interception */}
        <div className="fg-card fg-settings-section">
          <h3 className="fg-section-title">核心、端口与系统代理</h3>

          <div className="fg-field">
            <span className="fg-field-label">代理节点来源</span>
            <div className="fg-segmented" role="radiogroup" aria-label="代理节点来源">
              <label className={`fg-seg-item ${upstreamMode === 'builtin' ? 'is-active' : ''}`}>
                <input
                  type="radio"
                  name="upstreamMode"
                  value="builtin"
                  checked={upstreamMode === 'builtin'}
                  onChange={() => setUpstreamMode('builtin')}
                />
                <span>内置 Mihomo 核心（独立运行）</span>
              </label>
              <label className={`fg-seg-item ${upstreamMode === 'external' ? 'is-active' : ''}`}>
                <input
                  type="radio"
                  name="upstreamMode"
                  value="external"
                  checked={upstreamMode === 'external'}
                  onChange={() => setUpstreamMode('external')}
                />
                <span>串联外部代理端口</span>
              </label>
            </div>
          </div>

          <div className="fg-form-row-split">
            <label className="fg-field">
              <span className="fg-field-label">本地分流监听端口 (HTTP / SOCKS5)</span>
              <input
                type="number"
                min={1024}
                max={65535}
                className="fg-input fg-num"
                value={listenPort}
                onChange={(e) => setListenPort(e.target.value)}
              />
            </label>

            {upstreamMode === 'builtin' ? (
              <label className="fg-field">
                <span className="fg-field-label">内置 Mihomo 本地出口端口</span>
                <input
                  type="number"
                  min={1024}
                  max={65535}
                  className="fg-input fg-num"
                  value={builtinMixedPort}
                  onChange={(e) => setBuiltinMixedPort(e.target.value)}
                />
              </label>
            ) : (
              <div className="fg-field">
                <span className="fg-field-label">外部上游代理地址</span>
                <div className="fg-input-group">
                  <input
                    type="text"
                    className="fg-input fg-num"
                    placeholder="127.0.0.1:7890"
                    value={upstreamAddr}
                    onChange={(e) => setUpstreamAddr(e.target.value)}
                  />
                  <button type="button" className="fg-btn fg-btn-subtle" onClick={() => void handleAutoDetect()}>
                    探测端口
                  </button>
                </div>
              </div>
            )}
          </div>

          <div className="fg-field">
            <span className="fg-field-label">流量接管方式（不读取系统代理也不读取环境变量的程序会直连绕过）</span>
            <div className="fg-segmented" role="radiogroup" aria-label="流量接管方式">
              <label className={`fg-seg-item ${interceptMode === 'sysproxy' ? 'is-active' : ''}`}>
                <input
                  type="radio"
                  name="interceptMode"
                  value="sysproxy"
                  checked={interceptMode === 'sysproxy'}
                  onChange={() => setInterceptMode('sysproxy')}
                />
                <span>系统代理（免驱动、免管理员）</span>
              </label>
              <label className={`fg-seg-item ${interceptMode === 'hybrid' ? 'is-active' : ''}`}>
                <input
                  type="radio"
                  name="interceptMode"
                  value="hybrid"
                  checked={interceptMode === 'hybrid'}
                  onChange={() => {
                    setInterceptMode('hybrid');
                    setBlockQuic(true);
                  }}
                />
                <span>系统代理 + WinDivert QUIC 阻断（需自备驱动并提权）</span>
              </label>
            </div>
          </div>

          <div className="fg-switch-list">
            <label className="fg-switch-row">
              <div>
                <div className="fg-switch-title">自动包含应用派生的子进程</div>
                <div className="fg-switch-desc">
                  主程序派生的子进程（如 language_server、Node、Git）继承应用规则，遇到 explorer.exe 等外壳进程自动截断。
                </div>
              </div>
              <input
                type="checkbox"
                role="switch"
                className="fg-fluent-switch"
                checked={followProcessTree}
                onChange={(e) => setFollowProcessTree(e.target.checked)}
              />
            </label>

            <label className="fg-switch-row">
              <div>
                <div className="fg-switch-title">同步用户级 HTTP_PROXY / HTTPS_PROXY 环境变量</div>
                <div className="fg-switch-desc">
                  供读取环境变量的 CLI 与后台工具使用；开启前快照原值，关闭、退出或注销时自动还原。
                </div>
              </div>
              <input
                type="checkbox"
                role="switch"
                className="fg-fluent-switch"
                checked={syncUserProxyEnv}
                onChange={(e) => setSyncUserProxyEnv(e.target.checked)}
              />
            </label>

            <label className="fg-switch-row">
              <div>
                <div className="fg-switch-title">局域网与本地环回地址直连</div>
                <div className="fg-switch-desc">
                  跳过 localhost、127.0.0.1、192.168.0.0/16 与 10.0.0.0/8 等私有地址。
                </div>
              </div>
              <input
                type="checkbox"
                role="switch"
                className="fg-fluent-switch"
                checked={bypassLan}
                onChange={(e) => setBypassLan(e.target.checked)}
              />
            </label>

            <label className="fg-switch-row">
              <div>
                <div className="fg-switch-title">登录 Windows 时静默启动到系统托盘</div>
                <div className="fg-switch-desc">
                  以 --autostart 参数写入当前用户启动项，登录后在托盘静默运行。
                </div>
              </div>
              <input
                type="checkbox"
                role="switch"
                className="fg-fluent-switch"
                checked={autoStart}
                onChange={(e) => setAutoStart(e.target.checked)}
              />
            </label>
          </div>
        </div>

        {/* Section 4: QUIC & Direct Domains */}
        <div className="fg-card fg-settings-section">
          <h3 className="fg-section-title">QUIC 策略与全局直连豁免</h3>

          <div className="fg-setting-strip">
            <div>
              <div className="fg-switch-title">
                Chrome QUIC 策略：{divert.active
                  ? 'WinDivert 阻断运行中'
                  : chromeQuic?.policyDisabled
                  ? 'Chrome 已禁用 QUIC（其他应用 QUIC 未接管）'
                  : '未禁用（纯系统代理）'}
              </div>
              <div className="fg-switch-desc">
                {chromeQuic?.message || '系统代理不接管 UDP/443（HTTP/3 QUIC），Chrome 可通过用户策略禁用 QUIC 以回退 TCP/443。'}
              </div>
            </div>
            {chromeQuic?.supported && (
              <div className="fg-strip-actions">
                {chromeQuic.policyDisabled ? (
                  chromeQuic.managedByUs && (
                    <button
                      type="button"
                      className="fg-btn fg-btn-subtle fg-btn-sm"
                      disabled={busyChromeQuic}
                      onClick={() => void handleChromeQuicToggle(false)}
                    >
                      {busyChromeQuic ? '还原中...' : '还原 QUIC 策略'}
                    </button>
                  )
                ) : (
                  <button
                    type="button"
                    className="fg-btn fg-btn-subtle fg-btn-sm"
                    disabled={busyChromeQuic}
                    onClick={() => setConfirmChromeQuic(true)}
                  >
                    禁用 Chrome QUIC
                  </button>
                )}
              </div>
            )}
          </div>

          {confirmChromeQuic && (
            <div className="fg-confirm-banner" role="alertdialog" aria-label="确认写入 Chrome 禁用 QUIC 策略">
              <div className="fg-confirm-banner-title">确认写入 Chrome 禁用 QUIC 策略？</div>
              <ul className="fg-confirm-list">
                <li>先保存原值快照至 <code>runtime\chrome-quic-snapshot.json</code>，再写入 <code>HKCU\SOFTWARE\Policies\Google\Chrome\QuicAllowed = 0</code>（无需管理员）。</li>
                <li>需<strong>完全重启 Chrome</strong> 生效，强制回退 TCP/443 走系统代理；关闭分流、退出或卸载时按快照还原，不动非 FlowGate 写入的值。</li>
              </ul>
              <div className="fg-confirm-actions">
                <button type="button" className="fg-btn fg-btn-subtle fg-btn-sm" disabled={busyChromeQuic} onClick={() => setConfirmChromeQuic(false)}>
                  取消
                </button>
                <button type="button" className="fg-btn fg-btn-primary fg-btn-sm" disabled={busyChromeQuic} onClick={() => void handleChromeQuicToggle(true)}>
                  {busyChromeQuic ? '写入中...' : '确认写入'}
                </button>
              </div>
            </div>
          )}

          <div className="fg-setting-strip">
            <div>
              <div className="fg-switch-title">
                WinDivert 驱动状态：{divert.active ? '运行中' : '未启用'}
                {divert.active && divert.blockedQuicCount > 0 ? `（已丢弃 ${divert.blockedQuicCount} 个 UDP/443 包）` : ''}
              </div>
              <div className="fg-switch-desc">
                {divert.message}（仅用于阻断列管应用的 UDP 443，不捆绑第三方驱动。）
              </div>
            </div>
            <div className="fg-strip-actions">
              <button type="button" className="fg-btn fg-btn-subtle fg-btn-sm" onClick={() => void bridge.openDriverFolder()}>
                打开驱动目录
              </button>
              {divert.dllFound && !divert.elevated && (
                <button type="button" className="fg-btn fg-btn-subtle fg-btn-sm" onClick={() => void bridge.requestAdminRestart()}>
                  管理员重启
                </button>
              )}
            </div>
          </div>

          <label className="fg-field" htmlFor="fg-direct-domains-input">
            <span className="fg-field-label">
              全局直连豁免域名（在「整个应用走代理」模式下直连；按后缀匹配，支持粘贴网址、*.example.com 与中文域名自动转 Punycode）
            </span>
            <textarea
              id="fg-direct-domains-input"
              ref={directDomainsRef}
              rows={3}
              className="fg-textarea"
              placeholder="例如 localhost, cn, baidu.com, qq.com, bilibili.com"
              value={directDomainsText}
              onChange={(e) => setDirectDomainsText(e.target.value)}
              onBlur={handleNormalizeDirectBlur}
            />
          </label>

          {saveError && <p className="fg-inline-err">{saveError}</p>}

          <div className="fg-settings-submit">
            <button type="submit" className="fg-btn fg-btn-primary">
              保存参数修改
            </button>
          </div>
        </div>
      </form>
    </section>
  );
};
