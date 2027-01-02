import React, { useEffect, useMemo, useState } from 'react';
import { bridge, parseDomainText, previewRuleLocal } from '../bridge';
import type { AppRouteMode, AppRule, RouteAction, RuleHitStats, RunningApp } from '../types';
import { ModalDialog } from './ModalDialog';

interface RuleEditorModalProps {
  open: boolean;
  initialRule: AppRule | null;
  allRules: AppRule[];
  directDomains: string[];
  bypassLan: boolean;
  routingEnabled?: boolean;
  showZeroHitWarning?: boolean;
  appHits?: Record<string, RuleHitStats>;
  procHits?: Record<string, RuleHitStats>;
  onClose: () => void;
  onSave: (rule: AppRule, moveConflicts: boolean) => Promise<string[]>;
  onUpdateDirectDomains?: (domains: string[]) => Promise<void>;
  onManageDirectDomains?: () => void;
}

interface SubRuleDraft {
  id: string;
  name: string;
  rawText: string;
  action: RouteAction;
}

const ACCENT_CHOICES = ['#1D4ED8', '#0F766E', '#B45309', '#BE123C', '#334155'];

export const RuleEditorModal: React.FC<RuleEditorModalProps> = ({
  open,
  initialRule,
  allRules,
  directDomains,
  bypassLan,
  routingEnabled = false,
  showZeroHitWarning = false,
  appHits,
  procHits,
  onClose,
  onSave,
  onUpdateDirectDomains,
  onManageDirectDomains,
}) => {
  const isCreating = !initialRule;

  const [runningApps, setRunningApps] = useState<RunningApp[]>([]);
  const [includeSystem, setIncludeSystem] = useState(false);
  const [showPicker, setShowPicker] = useState(true);
  const [searchQuery, setSearchQuery] = useState('');
  const [loadingProcs, setLoadingProcs] = useState(false);

  const [name, setName] = useState('');
  const [subtitle, setSubtitle] = useState('');
  const [exeText, setExeText] = useState('');
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [iconDataUrl, setIconDataUrl] = useState('');
  const [accent, setAccent] = useState('#1D4ED8');
  const [mode, setMode] = useState<AppRouteMode>('scoped');
  const [fallbackAction, setFallbackAction] = useState<'proxy' | 'direct'>('direct');
  const [subDrafts, setSubDrafts] = useState<SubRuleDraft[]>([]);
  const [moveConflicts, setMoveConflicts] = useState(true);

  const [previewInput, setPreviewInput] = useState('youtube.com');
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);
  const [pendingConfirmLines, setPendingConfirmLines] = useState<string[]>([]);
  const [newDirectDomain, setNewDirectDomain] = useState('');
  const [directDomainErr, setDirectDomainErr] = useState('');
  const [savingDirect, setSavingDirect] = useState(false);

  useEffect(() => {
    if (!open) return;
    setFormError('');
    setPendingConfirmLines([]);
    setSearchQuery('');
    if (initialRule) {
      setShowPicker(false);
      setName(initialRule.name);
      setSubtitle(initialRule.subtitle);
      setExeText(initialRule.executables.join(', '));
      setSelectedPaths(initialRule.executablePaths ?? []);
      setIconDataUrl(initialRule.iconDataUrl ?? '');
      setAccent(initialRule.accent || '#1D4ED8');
      setMode(initialRule.mode);
      setFallbackAction(initialRule.fallbackAction || (initialRule.mode === 'scoped' ? 'direct' : 'proxy'));
      setSubDrafts(
        initialRule.subRules.map((sr) => ({
          id: sr.id,
          name: sr.name,
          rawText: sr.domains.join(', '),
          action: sr.action || 'proxy',
        }))
      );
      setPreviewInput(
        initialRule.subRules[0]?.domains[0] || 'youtube.com'
      );
    } else {
      setShowPicker(true);
      setName('');
      setSubtitle('');
      setExeText('');
      setSelectedPaths([]);
      setIconDataUrl('');
      setAccent(ACCENT_CHOICES[0]);
      setMode('scoped');
      setFallbackAction('direct');
      setSubDrafts([
        {
          id: `sr-${Date.now()}`,
          name: '指定代理域名',
          rawText: '',
          action: 'proxy',
        },
      ]);
      setPreviewInput('youtube.com');
    }
    void refreshRunningList(includeSystem);
  }, [open, initialRule]);

  async function refreshRunningList(withSystem: boolean) {
    setLoadingProcs(true);
    try {
      const list = await bridge.listRunningProcesses(withSystem);
      setRunningApps(list);
    } finally {
      setLoadingProcs(false);
    }
  }

  // Map lowercase exe basename -> owning rule name (excluding current rule being edited)
  const externalOwnerByExe = useMemo(() => {
    const map = new Map<string, string>();
    for (const r of allRules) {
      if (initialRule && r.id === initialRule.id) continue;
      for (const exe of r.executables) {
        map.set(exe.toLowerCase(), r.name);
      }
    }
    return map;
  }, [allRules, initialRule]);

  // Parse current selected exe basenames from exeText
  const currentExeList = useMemo(() => {
    const seen = new Set<string>();
    const list: string[] = [];
    for (const raw of exeText.split(/[,;\n]+/)) {
      let t = raw.trim();
      if (!t) continue;
      const slash = Math.max(t.lastIndexOf('\\'), t.lastIndexOf('/'));
      if (slash >= 0) t = t.slice(slash + 1);
      if (!t.includes('.')) t += '.exe';
      const low = t.toLowerCase();
      if (!seen.has(low)) {
        seen.add(low);
        list.push(t);
      }
    }
    return list;
  }, [exeText]);

  const selectedExeSet = useMemo(
    () => new Set(currentExeList.map((e) => e.toLowerCase())),
    [currentExeList]
  );

  // Group running apps by groupKey so same-directory siblings (e.g. Muse.Root.exe + Muse.ChromeHost.exe) can be selected together
  const groupSiblingsMap = useMemo(() => {
    const map = new Map<string, RunningApp[]>();
    for (const p of runningApps) {
      if (!p.groupKey) continue;
      const arr = map.get(p.groupKey) ?? [];
      arr.push(p);
      map.set(p.groupKey, arr);
    }
    return map;
  }, [runningApps]);

  // Find sibling groups where at least 1 process is checked and >= 1 sibling is still unchecked
  const uncheckedSiblingGroups = useMemo(() => {
    const suggestions: { groupKey: string; groupLabel: string; all: RunningApp[]; missing: RunningApp[] }[] = [];
    for (const [gKey, members] of groupSiblingsMap.entries()) {
      if (members.length < 2) continue;
      const hasChecked = members.some((m) => selectedExeSet.has(m.name.toLowerCase()));
      if (!hasChecked) continue;
      const missing = members.filter((m) => !selectedExeSet.has(m.name.toLowerCase()));
      if (missing.length > 0) {
        suggestions.push({
          groupKey: gKey,
          groupLabel: members[0].groupLabel || '同目录应用',
          all: members,
          missing,
        });
      }
    }
    return suggestions;
  }, [groupSiblingsMap, selectedExeSet]);

  // Detect any selected executables that currently belong to another rule
  const conflictingOwners = useMemo(() => {
    const hits: { exe: string; owner: string }[] = [];
    for (const exe of currentExeList) {
      const owner = externalOwnerByExe.get(exe.toLowerCase());
      if (owner) hits.push({ exe, owner });
    }
    return hits;
  }, [currentExeList, externalOwnerByExe]);

  // Detect existing rules that will become empty and be deleted when moving conflicts
  const rulesToBeDeleted = useMemo(() => {
    if (!moveConflicts) return [] as { id: string; name: string; subRuleCount: number }[];
    const inPathByBase = new Map<string, string>();
    for (const p of selectedPaths) {
      const slash = Math.max(p.lastIndexOf('\\'), p.lastIndexOf('/'));
      const base = (slash >= 0 ? p.slice(slash + 1) : p).toLowerCase();
      inPathByBase.set(base, p);
    }
    const deleted: { id: string; name: string; subRuleCount: number }[] = [];
    for (const other of allRules) {
      if (initialRule && other.id === initialRule.id) continue;
      if (other.executables.length === 0) continue;
      const otherPaths = other.executablePaths ?? [];
      const kept = other.executables.filter((exe) => {
        const low = exe.toLowerCase();
        if (!selectedExeSet.has(low)) return true;
        const inPath = inPathByBase.get(low);
        const existPath = otherPaths.find((p) => {
          const slash = Math.max(p.lastIndexOf('\\'), p.lastIndexOf('/'));
          return (slash >= 0 ? p.slice(slash + 1) : p).toLowerCase() === low;
        });
        if (inPath && existPath && inPath.toLowerCase() !== existPath.toLowerCase()) {
          return true;
        }
        return false;
      });
      if (kept.length === 0) {
        deleted.push({
          id: other.id,
          name: other.name,
          subRuleCount: other.subRules.length,
        });
      }
    }
    return deleted;
  }, [moveConflicts, allRules, initialRule, selectedExeSet, selectedPaths]);

  // Count how many existing/configured sub-rules would be cleared when saving in 'all' mode
  const clearedSubRuleCount = useMemo(() => {
    if (mode !== 'all') return 0;
    const fromInitial = initialRule?.subRules?.length ?? 0;
    const fromDrafts = subDrafts.filter((d) => parseDomainText(d.rawText).valid.length > 0).length;
    return Math.max(fromInitial, fromDrafts);
  }, [mode, initialRule, subDrafts]);

  function toggleProcessSelection(proc: RunningApp, forceAdd = false) {
    const low = proc.name.toLowerCase();
    const isChecked = selectedExeSet.has(low);
    if (isChecked && !forceAdd) {
      const nextExes = currentExeList.filter((e) => e.toLowerCase() !== low);
      setExeText(nextExes.join(', '));
      if (proc.exePath) {
        setSelectedPaths((prev) => prev.filter((p) => p.toLowerCase() !== proc.exePath.toLowerCase()));
      }
    } else if (!isChecked) {
      const nextExes = [...currentExeList, proc.name];
      setExeText(nextExes.join(', '));
      if (proc.exePath) {
        setSelectedPaths((prev) =>
          prev.some((p) => p.toLowerCase() === proc.exePath.toLowerCase()) ? prev : [...prev, proc.exePath]
        );
      }
      if (!iconDataUrl && proc.iconDataUrl) {
        setIconDataUrl(proc.iconDataUrl);
      }
      if (!name.trim()) {
        const cleanLabel =
          proc.groupLabel && !proc.groupLabel.toLowerCase().endsWith('.exe')
            ? proc.groupLabel.replace(/^Facebook\./i, '')
            : proc.displayTitle;
        setName(cleanLabel || proc.displayTitle);
      }
    }
  }

  function selectEntireGroup(members: RunningApp[]) {
    const mergedExes = [...currentExeList];
    const seen = new Set(mergedExes.map((e) => e.toLowerCase()));
    const mergedPaths = [...selectedPaths];
    let firstIcon = iconDataUrl;

    for (const m of members) {
      const low = m.name.toLowerCase();
      if (!seen.has(low)) {
        seen.add(low);
        mergedExes.push(m.name);
      }
      if (m.exePath && !mergedPaths.some((p) => p.toLowerCase() === m.exePath.toLowerCase())) {
        mergedPaths.push(m.exePath);
      }
      if (!firstIcon && m.iconDataUrl) {
        firstIcon = m.iconDataUrl;
      }
    }

    setExeText(mergedExes.join(', '));
    setSelectedPaths(mergedPaths);
    if (firstIcon) setIconDataUrl(firstIcon);
    if (!name.trim() && members[0]) {
      const label = (members[0].groupLabel || members[0].displayTitle).replace(/^Facebook\./i, '');
      setName(label);
    }
  }

  async function handlePickDiskExe() {
    const picked = await bridge.pickExecutableFile();
    if (picked) {
      toggleProcessSelection(picked, true);
    }
  }

  function handleAddSubRule() {
    setSubDrafts((prev) => [
      ...prev,
      {
        id: `sr-${Date.now()}-${prev.length}`,
        name: prev.length === 0 ? '指定代理域名' : `域名分组 ${prev.length + 1}`,
        rawText: '',
        action: 'proxy',
      },
    ]);
  }

  function updateSubDraft(idx: number, patch: Partial<SubRuleDraft>) {
    setSubDrafts((prev) => prev.map((item, i) => (i === idx ? { ...item, ...patch } : item)));
  }

  function normalizeSubDraftOnBlur(idx: number) {
    setSubDrafts((prev) =>
      prev.map((item, i) => {
        if (i !== idx) return item;
        const { valid, invalid } = parseDomainText(item.rawText);
        if (invalid.length > 0) {
          // Preserve raw text so user can fix the highlighted invalid tokens without losing characters
          return item;
        }
        return { ...item, rawText: valid.join(', ') };
      })
    );
  }

  function removeSubDraft(idx: number) {
    setSubDrafts((prev) => prev.filter((_, i) => i !== idx));
  }

  // Construct live candidate AppRule for instant 0ms domain preview
  const candidateRule: AppRule = useMemo(() => {
    return {
      id: initialRule?.id ?? 'preview',
      name: name.trim() || '当前应用',
      subtitle: subtitle.trim(),
      executables: currentExeList,
      executablePaths: selectedPaths,
      iconDataUrl,
      accent,
      enabled: true,
      pinned: false,
      mode,
      fallbackAction: mode === 'scoped' ? fallbackAction : 'proxy',
      subRules:
        mode === 'scoped'
          ? subDrafts.map((d) => ({
              id: d.id,
              name: d.name.trim() || '未命名子规则',
              domains: parseDomainText(d.rawText).valid,
              action: d.action,
            }))
          : [],
    };
  }, [initialRule, name, subtitle, currentExeList, selectedPaths, iconDataUrl, accent, mode, fallbackAction, subDrafts]);

  const previewOutcome = useMemo(
    () => previewRuleLocal(candidateRule, directDomains, bypassLan, previewInput),
    [candidateRule, directDomains, bypassLan, previewInput]
  );

  async function performSave() {
    const autoSubtitle =
      mode === 'scoped'
        ? fallbackAction === 'direct'
          ? '仅指定域名走代理（其余直连）'
          : '按域名子规则分流（未命中走代理）'
        : '整个应用走代理（全局直连豁免名单除外）';

    setSaving(true);
    try {
      await onSave(
        {
          ...candidateRule,
          id: initialRule?.id ?? '',
          name: name.trim() || currentExeList[0].replace(/\.exe$/i, ''),
          subtitle: subtitle.trim() || autoSubtitle,
          enabled: initialRule?.enabled ?? true,
        },
        moveConflicts
      );
      setPendingConfirmLines([]);
      onClose();
    } catch (err: unknown) {
      setPendingConfirmLines([]);
      setFormError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setFormError('');

    if (currentExeList.length === 0) {
      setFormError('请至少勾选或输入一个进程 (.exe)');
      return;
    }

    if (mode === 'scoped') {
      for (const d of subDrafts) {
        const { invalid } = parseDomainText(d.rawText);
        if (invalid.length > 0) {
          setFormError(`子规则「${d.name || '未命名'}」包含格式错误的域名：${invalid.join(', ')}`);
          return;
        }
      }
    }

    const confirmLines: string[] = [];
    if (clearedSubRuleCount > 0) {
      confirmLines.push(
        `切换为「整个应用走代理（全局直连豁免名单除外）」保存后，将清空并删除 ${clearedSubRuleCount} 条已有域名子规则。`
      );
    }
    for (const delRule of rulesToBeDeleted) {
      confirmLines.push(
        `将删除规则「${delRule.name}」（含其${delRule.subRuleCount > 0 ? ` ${delRule.subRuleCount} 条` : ''}子规则与图标）。`
      );
    }

    if (confirmLines.length > 0) {
      setPendingConfirmLines(confirmLines);
      return;
    }

    await performSave();
  }

  const filteredProcs = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return runningApps;
    return runningApps.filter(
      (app) =>
        app.name.toLowerCase().includes(q) ||
        app.displayTitle.toLowerCase().includes(q) ||
        app.exePath.toLowerCase().includes(q) ||
        app.groupLabel.toLowerCase().includes(q)
    );
  }, [runningApps, searchQuery]);

  const totalConfiguredDomains = candidateRule.subRules.reduce((acc, s) => acc + s.domains.length, 0);

  return (
    <ModalDialog
      open={open}
      title={isCreating ? '添加分流应用（支持多进程组合）' : `编辑分流规则 · ${initialRule.name}`}
      onClose={onClose}
      wide
    >
      <form className="fg-rule-form" onSubmit={handleSubmit}>
        {!isCreating && (
          <div className="fg-picker-toggle-row">
            <div className="fg-picker-hit-meta">
              <span className="fg-field-label">
                已包含 {currentExeList.length} 个进程：{currentExeList.join(', ')}
              </span>
              <div className="fg-proc-hit-badges">
                {currentExeList.map((exe) => {
                  const st = procHits?.[exe.toLowerCase()];
                  const count = st?.hitCount ?? 0;
                  return (
                    <span
                      key={exe}
                      className={`fg-hit-chip fg-num ${count > 0 ? 'is-hit' : 'is-zero'}`}
                    >
                      {exe} · {count > 0 ? `已命中 ${count} 次` : '本次会话 0 命中'}
                    </span>
                  );
                })}
              </div>
              {routingEnabled &&
                showZeroHitWarning &&
                initialRule?.enabled &&
                (appHits?.[initialRule.id]?.hitCount ?? 0) === 0 &&
                currentExeList.every((e) => (procHits?.[e.toLowerCase()]?.hitCount ?? 0) === 0) && (
                  <p className="fg-zero-hit-hint">
                    提示：该进程正在运行且分流已开启超过 1 分钟，但本次会话 0 命中。FlowGate 工作在系统代理层，若应用不读取 Windows 系统代理或环境变量，流量会直连绕过，此规则可能不会生效。
                  </p>
                )}
            </div>
            <button
              type="button"
              className="fg-btn fg-btn-subtle fg-btn-sm"
              onClick={() => setShowPicker((v) => !v)}
            >
              {showPicker ? '收起进程选择器' : '+ 增补关联进程'}
            </button>
          </div>
        )}

        {(isCreating || showPicker) && (
          <div className="fg-proc-picker">
            <div className="fg-proc-picker-toolbar">
              <input
                type="search"
                className="fg-input"
                placeholder="按应用名、exe 名或完整路径搜索运行中的进程..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                autoFocus={isCreating}
              />
              <button
                type="button"
                className="fg-btn-quiet"
                onClick={() => refreshRunningList(includeSystem)}
              >
                {loadingProcs ? '刷新中' : '刷新'}
              </button>
              <button type="button" className="fg-btn-quiet" onClick={handlePickDiskExe}>
                浏览 .exe
              </button>
            </div>

            <div className="fg-proc-filter-meta">
              <span>共 {filteredProcs.length} 个可选进程，可勾选同一应用的多个进程合并为一条规则</span>
              <label className="fg-autostart-check">
                <input
                  type="checkbox"
                  checked={includeSystem}
                  onChange={(e) => {
                    const nextVal = e.target.checked;
                    setIncludeSystem(nextVal);
                    void refreshRunningList(nextVal);
                  }}
                />
                <span>显示系统与底层组件进程（如 msedgewebview2.exe）</span>
              </label>
            </div>

            {uncheckedSiblingGroups.map((sg) => (
              <div key={sg.groupKey} className="fg-sibling-hint">
                <span>
                  检测到 <strong>{sg.groupLabel}</strong> 同目录下还有关联进程：
                  {sg.missing.map((m) => m.name).join(', ')}
                </span>
                <button
                  type="button"
                  className="fg-btn-quiet"
                  onClick={() => selectEntireGroup(sg.all)}
                >
                  一键全选同目录 {sg.all.length} 个进程
                </button>
              </div>
            ))}

            <div className="fg-proc-list" role="group" aria-label="运行中的程序多选列表">
              {filteredProcs.map((p) => {
                const low = p.name.toLowerCase();
                const checked = selectedExeSet.has(low);
                const ownerName = externalOwnerByExe.get(low);
                const siblings = p.groupKey ? groupSiblingsMap.get(p.groupKey) ?? [] : [];

                return (
                  <div
                    key={p.exePath || p.name}
                    className={`fg-proc-row ${checked ? 'is-selected' : ''}`}
                  >
                    <label className="fg-proc-check-area">
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => toggleProcessSelection(p)}
                      />
                      {p.iconDataUrl ? (
                        <img src={p.iconDataUrl} alt="" className="fg-proc-icon-img" />
                      ) : (
                        <span className="fg-proc-icon-fallback">
                          {(p.displayTitle[0] || 'A').toUpperCase()}
                        </span>
                      )}
                      <div className="fg-proc-texts">
                        <div className="fg-proc-line1">
                          <span className="fg-proc-name">{p.displayTitle}</span>
                          <span className="fg-proc-exe">{p.name}</span>
                          <span className="fg-proc-meta fg-num">
                            {p.processCount} 进程
                            {p.parentName ? ` · 父进程 ${p.parentName}` : ''}
                          </span>
                          {ownerName && (
                            <span className="fg-owner-tag">已归属：{ownerName}</span>
                          )}
                        </div>
                        {p.exePath && (
                          <div className="fg-proc-path" title={p.exePath}>
                            {p.exePath}
                          </div>
                        )}
                      </div>
                    </label>

                    {siblings.length > 1 && (
                      <button
                        type="button"
                        className="fg-text-action fg-group-pick-btn"
                        onClick={() => selectEntireGroup(siblings)}
                      >
                        全选同目录 ({siblings.length})
                      </button>
                    )}
                  </div>
                );
              })}

              {filteredProcs.length === 0 && (
                <p className="fg-empty-note">
                  未匹配到运行中进程，可勾选上方「显示系统与底层组件进程」、浏览本地 .exe 或在下方直接填写进程名。
                </p>
              )}
            </div>
          </div>
        )}

        {conflictingOwners.length > 0 && (
          <div className="fg-conflict-box">
            <label className="fg-autostart-check">
              <input
                type="checkbox"
                checked={moveConflicts}
                onChange={(e) => setMoveConflicts(e.target.checked)}
              />
              <span>
                将已存在于其他规则的进程（
                {conflictingOwners.map((c) => `${c.exe} ← ${c.owner}`).join('；')}
                ）自动移入当前规则
              </span>
            </label>
            {moveConflicts && rulesToBeDeleted.length > 0 && (
              <p className="fg-conflict-delete-warn">
                预告：合并后旧规则无剩余进程，将删除规则
                {rulesToBeDeleted
                  .map(
                    (r) =>
                      `「${r.name}」（含其${r.subRuleCount > 0 ? ` ${r.subRuleCount} 条` : ''}子规则）`
                  )
                  .join('、')}
                。
              </p>
            )}
          </div>
        )}

        <div className="fg-form-row-split">
          <label className="fg-field">
            <span className="fg-field-label">应用规则名称</span>
            <div className="fg-name-with-icon">
              {iconDataUrl && <img src={iconDataUrl} alt="" className="fg-proc-icon-img" />}
              <input
                type="text"
                className="fg-input"
                placeholder="例如 Muse 或 Google Chrome"
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
              />
            </div>
          </label>
          <label className="fg-field">
            <span className="fg-field-label">关联进程名（逗号分隔，保存时自动去重）</span>
            <input
              type="text"
              className="fg-input"
              placeholder="例如 Muse.Root.exe, Muse.ChromeHost.exe"
              value={exeText}
              onChange={(e) => setExeText(e.target.value)}
              required
            />
          </label>
        </div>

        <div className="fg-field">
          <span className="fg-field-label">分流方式</span>
          <div className="fg-mode-tabs" role="radiogroup" aria-label="分流方式">
            <label
              className={`fg-mode-tab is-tone-all ${mode === 'all' ? 'is-active' : ''}`}
            >
              <input
                type="radio"
                name="appRouteModeCard"
                checked={mode === 'all'}
                onChange={() => {
                  setMode('all');
                  setFallbackAction('proxy');
                  setSubtitle('整个应用走代理（全局直连豁免名单除外）');
                }}
              />
              <div className="fg-mode-tab-top">
                <span className="fg-mode-tab-icon is-all" aria-hidden="true">
                  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                    <circle cx="12" cy="12" r="9" />
                    <path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" />
                  </svg>
                </span>
                <span className="fg-mode-tab-check" aria-hidden="true">
                  {mode === 'all' ? '✓ 已选' : '选择'}
                </span>
              </div>
              <span className="fg-mode-card-title">整个应用走代理</span>
              <span className="fg-mode-card-desc">
                该应用全部流量默认走代理，仅全局直连豁免名单中的域名保持直连。
              </span>
            </label>

            <label
              className={`fg-mode-tab is-tone-scoped ${mode === 'scoped' ? 'is-active' : ''}`}
            >
              <input
                type="radio"
                name="appRouteModeCard"
                checked={mode === 'scoped'}
                onChange={() => {
                  setMode('scoped');
                  setFallbackAction('direct');
                  setSubtitle('仅指定域名走代理（其余直连）');
                  if (subDrafts.length === 0) handleAddSubRule();
                }}
              />
              <div className="fg-mode-tab-top">
                <span className="fg-mode-tab-icon is-scoped" aria-hidden="true">
                  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                    <path d="M4 6h16M4 12h10M4 18h6" strokeLinecap="round" />
                    <circle cx="18" cy="15" r="3" />
                  </svg>
                </span>
                <span className="fg-mode-tab-check" aria-hidden="true">
                  {mode === 'scoped' ? '✓ 已选' : '选择'}
                </span>
              </div>
              <span className="fg-mode-card-title">仅指定域名走代理</span>
              <span className="fg-mode-card-desc">
                按下方域名子规则精细分流，未命中的其余网站默认直连（适合浏览器与综合客户端）。
              </span>
            </label>
          </div>
        </div>

        {(mode === 'all' || fallbackAction === 'proxy') && (
          <div className="fg-direct-exempt-card is-expanded">
            <div className="fg-direct-exempt-head">
              <div className="fg-direct-exempt-info">
                <span className="fg-field-label">
                  全局直连豁免名单（完整名单共 {directDomains.length} 条，可直接增删）
                </span>
                <span className="fg-app-sub">
                  以下域名在「整个应用走代理」模式下始终保持直连，修改对所有全应用代理规则同步生效。
                </span>
              </div>
              {onManageDirectDomains && (
                <button
                  type="button"
                  className="fg-btn-quiet fg-btn-sm"
                  onClick={() => {
                    onClose();
                    onManageDirectDomains();
                  }}
                >
                  设置页批量编辑 →
                </button>
              )}
            </div>

            {onUpdateDirectDomains && (
              <div className="fg-direct-add-row">
                <input
                  type="text"
                  className="fg-input fg-select-compact"
                  placeholder="输入要添加的直连域名（逗号分隔，如 weibo.com, 163.com）"
                  value={newDirectDomain}
                  onChange={(e) => {
                    setNewDirectDomain(e.target.value);
                    setDirectDomainErr('');
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      const { valid, invalid } = parseDomainText(newDirectDomain);
                      if (invalid.length > 0) {
                        setDirectDomainErr(`格式无效：${invalid.join(', ')}`);
                        return;
                      }
                      if (valid.length === 0) return;
                      const merged = Array.from(new Set([...directDomains, ...valid]));
                      setSavingDirect(true);
                      void onUpdateDirectDomains(merged)
                        .then(() => setNewDirectDomain(''))
                        .finally(() => setSavingDirect(false));
                    }
                  }}
                />
                <button
                  type="button"
                  className="fg-btn-quiet fg-btn-sm"
                  disabled={savingDirect || !newDirectDomain.trim()}
                  onClick={async () => {
                    const { valid, invalid } = parseDomainText(newDirectDomain);
                    if (invalid.length > 0) {
                      setDirectDomainErr(`格式无效：${invalid.join(', ')}`);
                      return;
                    }
                    if (valid.length === 0) return;
                    const merged = Array.from(new Set([...directDomains, ...valid]));
                    setSavingDirect(true);
                    try {
                      await onUpdateDirectDomains(merged);
                      setNewDirectDomain('');
                      setDirectDomainErr('');
                    } finally {
                      setSavingDirect(false);
                    }
                  }}
                >
                  {savingDirect ? '保存中...' : '+ 添加'}
                </button>
              </div>
            )}

            {directDomainErr && <p className="fg-inline-err">{directDomainErr}</p>}

            <div className="fg-direct-chip-list" aria-label="全局直连豁免完整域名列表">
              {directDomains.length > 0 ? (
                directDomains.map((dom) => (
                  <span key={dom} className="fg-direct-chip fg-num">
                    <span>{dom}</span>
                    {onUpdateDirectDomains && (
                      <button
                        type="button"
                        className="fg-direct-chip-del"
                        disabled={savingDirect}
                        aria-label={`从直连豁免移除 ${dom}`}
                        title={`移除 ${dom}`}
                        onClick={async () => {
                          setSavingDirect(true);
                          try {
                            await onUpdateDirectDomains(directDomains.filter((d) => d !== dom));
                          } finally {
                            setSavingDirect(false);
                          }
                        }}
                      >
                        ×
                      </button>
                    )}
                  </span>
                ))
              ) : (
                <span className="fg-app-sub">当前未配置全局直连豁免域名，所有外网域名都将走代理。</span>
              )}
            </div>
          </div>
        )}

        {mode === 'scoped' && (
          <div className="fg-subrules-block">
            <div className="fg-subrules-head">
              <div>
                <span className="fg-field-label">域名规则列表（逗号、空格或换行分隔）</span>
                <p className="fg-domain-semantics-note">
                  按域名后缀匹配：输入 <code>example.com</code> 或 <code>*.example.com</code> 将自动规范化为 <code>example.com</code>，同时匹配该域名及其全部子域名；支持粘贴完整网址（自动去协议/路径/端口）与中文域名（自动转 Punycode），老配置条目行为不变。
                </p>
              </div>
              <button type="button" className="fg-btn fg-btn-subtle fg-btn-sm" onClick={handleAddSubRule}>
                + 新增域名组
              </button>
            </div>

            {subDrafts.map((sr, idx) => {
              const parsed = parseDomainText(sr.rawText);
              return (
                <div key={sr.id} className="fg-subrule-item">
                  <div className="fg-subrule-row">
                    <input
                      type="text"
                      className="fg-input"
                      placeholder="分组名称，如 海外常用"
                      value={sr.name}
                      onChange={(e) => updateSubDraft(idx, { name: e.target.value })}
                    />
                    <input
                      type="text"
                      className="fg-input"
                      placeholder="例如 google.com, youtube.com, github.com"
                      value={sr.rawText}
                      onChange={(e) => updateSubDraft(idx, { rawText: e.target.value })}
                      onBlur={() => normalizeSubDraftOnBlur(idx)}
                    />
                    <select
                      className="fg-select"
                      value={sr.action}
                      onChange={(e) => updateSubDraft(idx, { action: e.target.value as RouteAction })}
                      aria-label="出站动作"
                    >
                      <option value="proxy">走代理</option>
                      <option value="direct">直连</option>
                      <option value="block">阻断</option>
                    </select>
                    <button
                      type="button"
                      className="fg-link-danger"
                      onClick={() => removeSubDraft(idx)}
                    >
                      删除
                    </button>
                  </div>
                  {parsed.invalid.length > 0 && (
                    <p className="fg-inline-err">
                      无法识别的域名格式：{parsed.invalid.join(', ')}（请填写如 example.com 的有效域名）
                    </p>
                  )}
                </div>
              );
            })}

            {totalConfiguredDomains === 0 && (
              <p className="fg-empty-note">
                提示：当前尚未填写任何域名，未命中的请求将全部按下方默认策略（
                {fallbackAction === 'direct' ? '直连' : '代理'}）处理。
              </p>
            )}

            <div className="fg-fallback-bar">
              <span>未命中上方任何域名规则时：</span>
              <select
                className="fg-select fg-select-compact"
                value={fallbackAction}
                onChange={(e) => setFallbackAction(e.target.value as 'proxy' | 'direct')}
              >
                <option value="direct">一律走直连（仅指定域名走代理）</option>
                <option value="proxy">默认走代理（仅指定子规则或豁免域名直连）</option>
              </select>
            </div>
          </div>
        )}

        <div className="fg-preview-box">
          <div className="fg-preview-head">
            <span className="fg-field-label">规则实时测试预览</span>
            <input
              type="text"
              className="fg-input fg-select-compact fg-preview-input"
              placeholder="输入域名或网址测试，如 youtube.com 或 bilibili.com"
              value={previewInput}
              onChange={(e) => setPreviewInput(e.target.value)}
            />
          </div>
          <div className="fg-preview-result">
            {previewOutcome.valid ? (
              <>
                <span
                  className={`fg-route-tag ${
                    previewOutcome.action === 'proxy'
                      ? 'is-proxy'
                      : previewOutcome.action === 'block'
                      ? 'is-block'
                      : 'is-direct'
                  }`}
                >
                  {previewOutcome.action === 'proxy'
                    ? '走代理'
                    : previewOutcome.action === 'block'
                    ? '阻断'
                    : '走直连'}
                </span>
                <span>
                  访问 <strong>{previewOutcome.host}</strong>：{previewOutcome.explanation}
                </span>
              </>
            ) : (
              <span className="fg-td-muted">{previewOutcome.explanation}</span>
            )}
          </div>
        </div>

        {formError && <p className="fg-inline-err">{formError}</p>}

        {pendingConfirmLines.length > 0 && (
          <div className="fg-confirm-banner" role="alertdialog" aria-label="保存前确认">
            <div className="fg-confirm-banner-title">保存前请确认以下变更：</div>
            <ul className="fg-confirm-list">
              {pendingConfirmLines.map((line, i) => (
                <li key={i}>{line}</li>
              ))}
            </ul>
            <div className="fg-confirm-actions">
              <button
                type="button"
                className="fg-btn-quiet"
                disabled={saving}
                onClick={() => setPendingConfirmLines([])}
              >
                返回修改
              </button>
              <button
                type="button"
                className="fg-btn-primary"
                disabled={saving}
                onClick={() => void performSave()}
              >
                {saving ? '保存中...' : '确认保存'}
              </button>
            </div>
          </div>
        )}

        <div className="fg-dialog-footer">
          <button type="button" className="fg-btn-quiet" onClick={onClose}>
            取消
          </button>
          <button type="submit" className="fg-btn-primary" disabled={saving || currentExeList.length === 0}>
            {saving ? '保存中...' : '保存规则'}
          </button>
        </div>
      </form>
    </ModalDialog>
  );
};
