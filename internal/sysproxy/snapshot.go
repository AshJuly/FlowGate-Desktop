package sysproxy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProxyState represents the relevant values under HKCU Internet Settings.
type ProxyState struct {
	ProxyEnable   uint32 `json:"proxyEnable"`
	ProxyServer   string `json:"proxyServer"`
	ProxyOverride string `json:"proxyOverride"`
	AutoConfigURL string `json:"autoConfigUrl"`
}

// EnvVarState captures whether a user environment variable existed and its exact value.
type EnvVarState struct {
	Existed bool   `json:"existed"`
	Value   string `json:"value"`
}

// EnvState captures HTTP_PROXY, HTTPS_PROXY, and NO_PROXY under HKCU\Environment.
type EnvState struct {
	HTTPProxy  EnvVarState `json:"httpProxy"`
	HTTPSProxy EnvVarState `json:"httpsProxy"`
	NoProxy    EnvVarState `json:"noProxy"`
}

// Snapshot persists pre-FlowGate proxy and environment values to disk so normal disable,
// app exit, crash recovery, and uninstallation can restore the user's exact prior setup.
type Snapshot struct {
	OwnedProxy      bool       `json:"ownedProxy"`
	AppliedServer   string     `json:"appliedServer"`
	AppliedOverride string     `json:"appliedOverride"`
	PrevProxy       ProxyState `json:"prevProxy"`

	OwnedEnv      bool     `json:"ownedEnv"`
	AppliedEnvURL string   `json:"appliedEnvUrl"`
	AppliedNoPrx  string   `json:"appliedNoProxy"`
	PrevEnv       EnvState `json:"prevEnv"`

	SavedAtUnix int64 `json:"savedAtUnix"`
}

// ParseSimpleProxyAddr normalizes Windows ProxyServer strings like "http=127.0.0.1:7890;https=..." into "127.0.0.1:7890".
func ParseSimpleProxyAddr(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "=") {
		parts := strings.Split(raw, ";")
		for _, p := range parts {
			kv := strings.SplitN(strings.TrimSpace(p), "=", 2)
			if len(kv) == 2 && (strings.EqualFold(kv[0], "http") || strings.EqualFold(kv[0], "https")) {
				return strings.TrimPrefix(strings.TrimPrefix(kv[1], "http://"), "https://")
			}
		}
	}
	return strings.TrimPrefix(strings.TrimPrefix(raw, "http://"), "https://")
}

// PlanEnableProxy computes the updated Snapshot and target ProxyState when enabling FlowGate's system proxy.
func PlanEnableProxy(current ProxyState, existing *Snapshot, targetServer, targetOverride string) (Snapshot, ProxyState) {
	var snap Snapshot
	if existing != nil {
		snap = *existing
	}

	curNorm := ParseSimpleProxyAddr(current.ProxyServer)
	// Decide whether to capture current as PrevProxy:
	// - If we didn't previously own the proxy, capture current (unless current is ALREADY pointing to targetServer from an untracked crash, in which case PrevProxy defaults to disabled rather than looping to targetServer).
	// - If we DID own the proxy (e.g. crashed while enabled, or changing FlowGate port), keep snap.PrevProxy UNLESS an external client (like FlClash) took over current in the meantime.
	if !snap.OwnedProxy {
		if curNorm == targetServer {
			snap.PrevProxy = ProxyState{
				ProxyEnable:   0,
				ProxyServer:   "",
				ProxyOverride: current.ProxyOverride,
				AutoConfigURL: current.AutoConfigURL,
			}
		} else {
			snap.PrevProxy = current
		}
	} else if curNorm != "" && curNorm != ParseSimpleProxyAddr(snap.AppliedServer) && curNorm != targetServer {
		// Another proxy client overwrote Internet Settings while we were running; respect it as the new baseline to restore later.
		snap.PrevProxy = current
	}

	snap.OwnedProxy = true
	snap.AppliedServer = targetServer
	snap.AppliedOverride = targetOverride
	snap.SavedAtUnix = time.Now().Unix()

	toApply := ProxyState{
		ProxyEnable:   1,
		ProxyServer:   targetServer,
		ProxyOverride: targetOverride,
		AutoConfigURL: "", // Suspend PAC while FlowGate routes via local port; restored from PrevProxy on disable
	}
	return snap, toApply
}

// PlanDisableProxy determines whether current Internet Settings are still owned by FlowGate and what state to restore.
func PlanDisableProxy(current ProxyState, existing *Snapshot) (shouldRestore bool, restore ProxyState, nextSnap Snapshot) {
	if existing == nil {
		return false, ProxyState{}, Snapshot{}
	}
	nextSnap = *existing
	if !existing.OwnedProxy {
		return false, ProxyState{}, nextSnap
	}

	nextSnap.OwnedProxy = false
	curNorm := ParseSimpleProxyAddr(current.ProxyServer)
	appliedNorm := ParseSimpleProxyAddr(existing.AppliedServer)

	// Only write back PrevProxy if Windows Internet Settings still points to the server FlowGate applied.
	if appliedNorm != "" && curNorm == appliedNorm {
		return true, existing.PrevProxy, nextSnap
	}
	return false, ProxyState{}, nextSnap
}

// enableProxyWithIO persists the pre-FlowGate proxy snapshot and writes FlowGate's proxy state.
func enableProxyWithIO(snapPath string, listenPort int, readFn func() (ProxyState, error), writeFn func(ProxyState) error) error {
	cur, err := readFn()
	if err != nil {
		return err
	}
	existing, _ := loadSnapshotFile(snapPath)
	target := fmt.Sprintf("127.0.0.1:%d", listenPort)

	nextSnap, toApply := PlanEnableProxy(cur, existing, target, defaultBypassList)
	if err := saveSnapshotFile(snapPath, nextSnap); err != nil {
		return err
	}
	return writeFn(toApply)
}

// disableProxyWithIO restores the snapshot's exact original ProxyState (preserving ProxyEnable: 1 -> 1, 0 -> 0)
// when FlowGate still owns the active proxy setting.
func disableProxyWithIO(snapPath string, readFn func() (ProxyState, error), writeFn func(ProxyState) error) error {
	cur, err := readFn()
	if err != nil {
		return err
	}
	existing, _ := loadSnapshotFile(snapPath)
	shouldRestore, restoreSt, nextSnap := PlanDisableProxy(cur, existing)
	if shouldRestore {
		if werr := writeFn(restoreSt); werr != nil {
			return werr
		}
	}
	return saveSnapshotFile(snapPath, nextSnap)
}

// PlanEnableEnv computes the updated Snapshot and target EnvState when enabling user environment sync.
func PlanEnableEnv(current EnvState, existing *Snapshot, targetURL, targetNoProxy string) (Snapshot, EnvState) {
	var snap Snapshot
	if existing != nil {
		snap = *existing
	}

	if !snap.OwnedEnv {
		// Avoid capturing our own leftover URL as PrevEnv if recovering from an untracked run
		prev := current
		if strings.TrimSpace(prev.HTTPProxy.Value) == targetURL {
			prev.HTTPProxy = EnvVarState{Existed: false}
		}
		if strings.TrimSpace(prev.HTTPSProxy.Value) == targetURL {
			prev.HTTPSProxy = EnvVarState{Existed: false}
		}
		snap.PrevEnv = prev
	} else {
		if current.HTTPProxy.Existed && current.HTTPProxy.Value != snap.AppliedEnvURL && current.HTTPProxy.Value != targetURL {
			snap.PrevEnv.HTTPProxy = current.HTTPProxy
		}
		if current.HTTPSProxy.Existed && current.HTTPSProxy.Value != snap.AppliedEnvURL && current.HTTPSProxy.Value != targetURL {
			snap.PrevEnv.HTTPSProxy = current.HTTPSProxy
		}
		if current.NoProxy.Existed && current.NoProxy.Value != snap.AppliedNoPrx && current.NoProxy.Value != targetNoProxy {
			snap.PrevEnv.NoProxy = current.NoProxy
		}
	}

	snap.OwnedEnv = true
	snap.AppliedEnvURL = targetURL
	snap.AppliedNoPrx = targetNoProxy
	snap.SavedAtUnix = time.Now().Unix()

	toApply := EnvState{
		HTTPProxy:  EnvVarState{Existed: true, Value: targetURL},
		HTTPSProxy: EnvVarState{Existed: true, Value: targetURL},
		NoProxy:    EnvVarState{Existed: true, Value: targetNoProxy},
	}
	return snap, toApply
}

// EnvRestorePlan specifies per-variable restoration decisions.
type EnvRestorePlan struct {
	RestoreHTTP  bool
	HTTP         EnvVarState
	RestoreHTTPS bool
	HTTPS        EnvVarState
	RestoreNoPrx bool
	NoProxy      EnvVarState
}

// PlanDisableEnv restores only the environment variables that FlowGate modified and still owns.
func PlanDisableEnv(current EnvState, existing *Snapshot) (EnvRestorePlan, Snapshot) {
	if existing == nil {
		return EnvRestorePlan{}, Snapshot{}
	}
	nextSnap := *existing
	if !existing.OwnedEnv {
		return EnvRestorePlan{}, nextSnap
	}
	nextSnap.OwnedEnv = false

	var plan EnvRestorePlan
	if existing.AppliedEnvURL != "" {
		if current.HTTPProxy.Existed && strings.TrimSpace(current.HTTPProxy.Value) == existing.AppliedEnvURL {
			plan.RestoreHTTP = true
			plan.HTTP = existing.PrevEnv.HTTPProxy
		}
		if current.HTTPSProxy.Existed && strings.TrimSpace(current.HTTPSProxy.Value) == existing.AppliedEnvURL {
			plan.RestoreHTTPS = true
			plan.HTTPS = existing.PrevEnv.HTTPSProxy
		}
	}
	if existing.AppliedNoPrx != "" {
		if current.NoProxy.Existed && strings.TrimSpace(current.NoProxy.Value) == existing.AppliedNoPrx {
			plan.RestoreNoPrx = true
			plan.NoProxy = existing.PrevEnv.NoProxy
		}
	}
	return plan, nextSnap
}

// StartupRecoveryPlan describes self-healing actions needed on startup after an abnormal exit.
type StartupRecoveryPlan struct {
	RestoreProxy bool
	ProxyTarget  ProxyState
	EnvPlan      EnvRestorePlan
	ClearSnap    bool
	Notice       string
}

// PlanStartupRecovery checks for leftover proxy/env settings when FlowGate starts up.
func PlanStartupRecovery(cfgEnabled bool, ownListenPort int, currentProxy ProxyState, currentEnv EnvState, snap *Snapshot) StartupRecoveryPlan {
	ownServer := fmt.Sprintf("127.0.0.1:%d", ownListenPort)
	ownEnvURL := fmt.Sprintf("http://127.0.0.1:%d", ownListenPort)

	// If routing is configured as enabled on startup, keep any existing snapshot intact so PrevProxy isn't lost!
	if cfgEnabled {
		return StartupRecoveryPlan{}
	}

	var out StartupRecoveryPlan
	if snap != nil && (snap.OwnedProxy || snap.OwnedEnv) {
		if ok, restoreP, _ := PlanDisableProxy(currentProxy, snap); ok {
			out.RestoreProxy = true
			out.ProxyTarget = restoreP
		}
		ep, _ := PlanDisableEnv(currentEnv, snap)
		out.EnvPlan = ep
		out.ClearSnap = true
		if out.RestoreProxy || ep.RestoreHTTP || ep.RestoreHTTPS || ep.RestoreNoPrx {
			out.Notice = "检测到上次异常退出遗留的代理配置，已自动恢复原有的系统代理与环境变量。"
		}
		return out
	}

	// Fallback self-heal even if snapshot file was deleted: system proxy points to our disabled listenPort
	if currentProxy.ProxyEnable != 0 && ParseSimpleProxyAddr(currentProxy.ProxyServer) == ownServer {
		out.RestoreProxy = true
		out.ProxyTarget = ProxyState{
			ProxyEnable:   0,
			ProxyServer:   currentProxy.ProxyServer,
			ProxyOverride: currentProxy.ProxyOverride,
			AutoConfigURL: currentProxy.AutoConfigURL,
		}
		out.Notice = fmt.Sprintf("检测到系统代理仍指向未启用的本地端口 %s，已自动关闭以免浏览器断网。", ownServer)
	}
	if currentEnv.HTTPProxy.Existed && strings.TrimSpace(currentEnv.HTTPProxy.Value) == ownEnvURL {
		out.EnvPlan.RestoreHTTP = true
		out.EnvPlan.HTTP = EnvVarState{Existed: false}
		if out.Notice == "" {
			out.Notice = "检测到环境变量仍指向未启用的本地分流端口，已自动清理。"
		}
	}
	if currentEnv.HTTPSProxy.Existed && strings.TrimSpace(currentEnv.HTTPSProxy.Value) == ownEnvURL {
		out.EnvPlan.RestoreHTTPS = true
		out.EnvPlan.HTTPS = EnvVarState{Existed: false}
	}
	return out
}

func loadSnapshotFile(path string) (*Snapshot, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func saveSnapshotFile(path string, s Snapshot) error {
	if path == "" {
		return nil
	}
	if !s.OwnedProxy && !s.OwnedEnv {
		_ = os.Remove(path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
