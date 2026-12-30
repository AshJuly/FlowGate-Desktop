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

  // Initialize form draft ONCE on mount so background telemetry ticks never overwrite user typing (P0-4)
  const initializedRef = useRef(false);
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
  const [autoSwitchOnFail, setAutoSwitchOnFail] = useState(config.autoSwitchOnFail === true);
  const [connLogMode, setConnLogMode] = useState<ConnLogMode>(config.connLogMode || 'managed');
  const [directDomainsText, setDirectDomainsText] = useState(config.directDomains.join(', '));
  const [confirmChromeQuic, setConfirmChromeQuic] = useState(false);
  const [busyChromeQuic, setBusyChromeQuic] = useState(false);

  const [savedNotice, setSavedNotice] = useState('');
  const [saveError, setSaveError] = useState('');
  initializedRef.current = true;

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
    <section className="fg-page-container fg-settings-page" aria-labelledby="settings-heading">
      <div className="fg-page-header">
        <div>
          <h2 id="settings-heading" className="fg-page-title">
            设置与链路参数
          </h2>
          <p className="fg-page-subtitle">
            FlowGate Desktop v{version}（Windows 10/11 x64）· 关闭窗口默认最小化至系统托盘继续运行。
          </p>
        </div>
        <div className="fg-page-actions">
          {savedNotice && <span className="fg-save-toast">{savedNotice}</span>}
          <button
            type="button"
            className="fg-btn-quiet"
            onClick={() => bridge.quitApp()}
          >
            退出程序并恢复代理
          </button>
        </div>
      </div>

      <form className="fg-card fg-settings-form" onSubmit={handleSave}>
        <div className="fg-form-row-split">
          <div className="fg-field">
            <span className="fg-field-label">界面外观主题（点击即时切换）</span>
            <div className="fg-segmented" role="radiogroup" aria-label="界面外观主题">
              <label className={`fg-seg-option ${theme === 'system' ? 'is-active' : ''}`}>
                <input
                  type="radio"
                  name="themeMode"
                  checked={theme === 'system'}
                  onChange={() => handleInstantThemeChange('system')}
                />
                <span>跟随系统</span>
              </label>
              <label className={`fg-seg-option ${theme === 'light' ? 'is-active' : ''}`}>
                <input
                  type="radio"
                  name="themeMode"
                  checked={theme === 'light'}
                  onChange={() => handleInstantThemeChange('light')}
                />
                <span>浅色</span>
              </label>
              <label className={`fg-seg-option ${theme === 'dark' ? 'is-active' : ''}`}>
                <input
                  type="radio"
                  name="themeMode"
                  checked={theme === 'dark'}
                  onChange={() => handleInstantThemeChange('dark')}
                />
                <span>深色</span>
              </label>
            </div>
          </div>

          <label className="fg-field">
            <span className="fg-field-label">在线订阅自动更新间隔（更新失败时自动保留旧节点）</span>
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

        <div className="fg-driver-strip">
          <div>
            <div className="fg-switch-title">
              存储模式：{portable ? '便携模式（数据随程序目录 ./data 保存）' : '安装模式（数据保存在用户配置目录）'}
            </div>
            <div className="fg-switch-desc">
              数据目录：{dataDir} · 应用日志：{logDir || `${dataDir}\\logs`}（异步缓冲写入，单文件 5MB 轮转保留 3 个，自动脱敏订阅链接与密钥）。
              注意：开启连接判定日志后，本地 <code>flowgate.log</code> 会明文记录目标域名与进程名，可按需在下方仅记受管应用或关闭。
            </div>
          </div>
          <div className="fg-driver-actions">
            <button type="button" className="fg-btn-quiet" onClick={() => bridge.openLogFolder()}>
              打开日志目录
            </button>
            <button type="button" className="fg-btn-quiet" onClick={() => bridge.openDataFolder()}>
              打开数据目录
            </button>
          </div>
        </div>

        <div className="fg-field">
          <span className="fg-field-label">代理节点来源</span>
          <div className="fg-segmented" role="radiogroup" aria-label="代理节点来源">
            <label className={`fg-seg-option ${upstreamMode === 'builtin' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="upstreamMode"
                value="builtin"
                checked={upstreamMode === 'builtin'}
                onChange={() => setUpstreamMode('builtin')}
              />
              <span>内置 Mihomo 订阅内核（独立运行，不依赖其他代理软件）</span>
            </label>
            <label className={`fg-seg-option ${upstreamMode === 'external' ? 'is-active' : ''}`}>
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
            <span className="fg-field-label">FlowGate 本地分流监听端口 (HTTP / SOCKS5 混合)</span>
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
                <button type="button" className="fg-btn-quiet" onClick={handleAutoDetect}>
                  探测本机端口
                </button>
              </div>
            </div>
          )}
        </div>

        <div className="fg-field">
          <span className="fg-field-label">流量接管方式</span>
          <div className="fg-segmented" role="radiogroup" aria-label="流量接管方式">
            <label className={`fg-seg-option ${interceptMode === 'sysproxy' ? 'is-active' : ''}`}>
              <input
                type="radio"
                name="interceptMode"
                value="sysproxy"
                checked={interceptMode === 'sysproxy'}
                onChange={() => setInterceptMode('sysproxy')}
              />
              <span>系统代理（免驱动、免管理员）</span>
            </label>
            <label className={`fg-seg-option ${interceptMode === 'hybrid' ? 'is-active' : ''}`}>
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
              <span>系统代理 + QUIC 阻断（需自备 WinDivert 驱动并以管理员运行）</span>
            </label>
          </div>
        </div>

        <div className="fg-switch-list">
          <label className="fg-switch-row">
            <div>
              <div className="fg-switch-title">节点故障自动切换</div>
              <div className="fg-switch-desc">
                当前节点 60 秒内 ≥10 条或连续 ≥5 条连接失败且主动连通性探活不通过时，自动在同地区/同订阅组内临时切至低延迟健康节点（同一节点 5 分钟内仅触发一次，不覆盖固定选点，刷新订阅或重启内核后会恢复原选点并提示）。
              </div>
            </div>
            <input
              type="checkbox"
              role="switch"
              className="fg-switch"
              checked={autoSwitchOnFail}
              onChange={(e) => setAutoSwitchOnFail(e.target.checked)}
            />
          </label>

          <label className="fg-field">
            <span className="fg-field-label">连接判定日志范围（明文记录于本地 flowgate.log，满载时自动丢弃连接 INFO 优先保留告警/错误）</span>
            <select
              className="fg-select"
              value={connLogMode}
              onChange={(e) => setConnLogMode(e.target.value as ConnLogMode)}
            >
              <option value="managed">仅记录已配置分流规则的应用（默认，减少磁盘明文域名与 IO）</option>
              <option value="all">记录全部经过本地代理的应用连接（排查未知进程分流时使用）</option>
              <option value="off">关闭连接明细日志（仅记录启动/开关/节点切换与告警错误）</option>
            </select>
          </label>

          <label className="fg-switch-row">
            <div>
              <div className="fg-switch-title">自动包含应用派生的子进程</div>
              <div className="fg-switch-desc">
                主程序启动的子进程（如 language_server、Node、Git）继承所属应用的分流规则；遇到 explorer.exe 等系统外壳边界自动截断。
              </div>
            </div>
            <input
              type="checkbox"
              role="switch"
              className="fg-switch"
              checked={followProcessTree}
              onChange={(e) => setFollowProcessTree(e.target.checked)}
            />
          </label>

          <label className="fg-switch-row">
            <div>
              <div className="fg-switch-title">同步用户级 HTTP_PROXY / HTTPS_PROXY 环境变量</div>
              <div className="fg-switch-desc">
                供不读取系统代理设置的命令行工具与后台服务使用；开启前自动备份用户原有变量值，停用或退出时按原值恢复。
              </div>
            </div>
            <input
              type="checkbox"
              role="switch"
              className="fg-switch"
              checked={syncUserProxyEnv}
              onChange={(e) => setSyncUserProxyEnv(e.target.checked)}
            />
          </label>

          <label className="fg-switch-row">
            <div>
              <div className="fg-switch-title">局域网与本地环回地址直连</div>
              <div className="fg-switch-desc">
                自动跳过 localhost、127.0.0.1、192.168.0.0/16 与 10.0.0.0/8 等本地及内网地址。
              </div>
            </div>
            <input
              type="checkbox"
              role="switch"
              className="fg-switch"
              checked={bypassLan}
              onChange={(e) => setBypassLan(e.target.checked)}
            />
          </label>

          <label className="fg-switch-row">
            <div>
              <div className="fg-switch-title">登录 Windows 时静默启动到系统托盘</div>
              <div className="fg-switch-desc">
                以 --autostart 参数写入当前用户启动项，登录系统后后台静默驻留托盘，不直接弹出主窗口。
              </div>
            </div>
            <input
              type="checkbox"
              role="switch"
              className="fg-switch"
              checked={autoStart}
              onChange={(e) => setAutoStart(e.target.checked)}
            />
          </label>
        </div>

        <div className="fg-driver-strip fg-quic-strip">
          <div>
            <div className="fg-switch-title">
              QUIC (UDP/443) 漏出防护：{divert.active
                ? 'WinDivert 阻断运行中'
                : chromeQuic?.policyDisabled
                ? 'Chrome 已禁用 QUIC（其他应用 QUIC 未接管）'
                : 'QUIC 未接管（纯系统代理）'}
            </div>
            <div className="fg-switch-desc">
              {chromeQuic?.message || '系统代理不接管 UDP/443（HTTP/3 QUIC），Chrome 访问 Google/YouTube 等站点可能经 QUIC 直连漏出。'}
              {' '}也可通过命令行参数 <code>chrome.exe --disable-quic</code> 临时禁用。
            </div>
          </div>
          {chromeQuic?.supported && (
            <div className="fg-driver-actions">
              {chromeQuic.policyDisabled ? (
                chromeQuic.managedByUs && (
                  <button
                    type="button"
                    className="fg-btn-quiet"
                    disabled={busyChromeQuic}
                    onClick={() => void handleChromeQuicToggle(false)}
                  >
                    {busyChromeQuic ? '还原中...' : '还原 Chrome QUIC 策略'}
                  </button>
                )
              ) : (
                <button
                  type="button"
                  className="fg-btn-quiet"
                  disabled={busyChromeQuic}
                  onClick={() => setConfirmChromeQuic(true)}
                >
                  一键禁用 Chrome QUIC
                </button>
              )}
            </div>
          )}
        </div>

        {confirmChromeQuic && (
          <div className="fg-confirm-banner" role="alertdialog" aria-label="确认写入 Chrome 禁用 QUIC 策略">
            <div className="fg-confirm-banner-title">确认写入 Chrome 禁用 QUIC 策略？</div>
            <ul className="fg-confirm-list">
              <li>将先保存原值快照至 <code>runtime\chrome-quic-snapshot.json</code>，再在当前用户注册表写入 <code>HKCU\SOFTWARE\Policies\Google\Chrome\QuicAllowed = 0</code>（无需管理员权限）。</li>
              <li>写入后需<strong>完全重启 Chrome</strong> 生效，强制 Chrome 回退 TCP/443 走系统代理，防止 Google/Gemini 等站点经 UDP/443 漏出直连。</li>
              <li>注意：写入注册表策略后，Chrome 菜单底部可能显示「由您的组织管理」；<strong>关闭分流、退出程序、卸载程序</strong>或点击本页还原按钮时，均会按快照自动还原原值（非 FlowGate 写入的策略不会被误删）。</li>
            </ul>
            <div className="fg-confirm-actions">
              <button
                type="button"
                className="fg-btn-quiet"
                disabled={busyChromeQuic}
                onClick={() => setConfirmChromeQuic(false)}
              >
                取消
              </button>
              <button
                type="button"
                className="fg-btn-primary"
                disabled={busyChromeQuic}
                onClick={() => void handleChromeQuicToggle(true)}
              >
                {busyChromeQuic ? '写入中...' : '确认写入并禁用 QUIC'}
              </button>
            </div>
          </div>
        )}

        <div className="fg-driver-strip">
          <div>
            <div className="fg-switch-title">
              WinDivert QUIC 阻断驱动状态：{divert.active ? '运行中' : '未启用'}
              {divert.active && divert.blockedQuicCount > 0
                ? `（已丢弃 ${divert.blockedQuicCount} 个 UDP 443 数据包）`
                : ''}
            </div>
            <div className="fg-switch-desc">
              {divert.message}（注意：该驱动仅用于阻断列管应用的 UDP 443 使其回退 TCP，不提供无系统代理的 TCP 透明重定向，且发行包不捆绑第三方驱动文件。）
            </div>
          </div>
          <div className="fg-driver-actions">
            <button type="button" className="fg-btn-quiet" onClick={() => bridge.openDriverFolder()}>
              打开驱动目录
            </button>
            {divert.dllFound && !divert.elevated && (
              <button
                type="button"
                className="fg-btn-quiet"
                onClick={() => bridge.requestAdminRestart()}
              >
                以管理员身份重启
              </button>
            )}
          </div>
        </div>

        <label className="fg-field" htmlFor="fg-direct-domains-input">
          <span className="fg-field-label">
            直连豁免域名（仅名单内域名在「整个应用走代理」模式下走直连，逗号或换行分隔）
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
          <button type="submit" className="fg-btn-primary">
            保存参数修改
          </button>
        </div>
      </form>
    </section>
  );
};
