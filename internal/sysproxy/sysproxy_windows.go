//go:build windows

package sysproxy

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	autoRunKey          = `Software\Microsoft\Windows\CurrentVersion\Run`
	personalizeKey      = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	envKey              = `Environment`
	autoRunValueName    = "FlowGateDesktop"

	internetOptionSettingsChanged = 39
	internetOptionRefresh         = 37
	wmSettingChange               = 0x001A
	hwndBroadcast                 = 0xFFFF
	smtoAbortIfHung               = 0x0002
)

var (
	modWininet            = windows.NewLazySystemDLL("wininet.dll")
	procInternetSetOption = modWininet.NewProc("InternetSetOptionW")

	modUser32              = windows.NewLazySystemDLL("user32.dll")
	procSendMessageTimeout = modUser32.NewProc("SendMessageTimeoutW")
)

// Manager controls Windows Internet Settings proxy, startup registry, and user HTTP_PROXY environment sync
// with persistent on-disk snapshot restoration.
type Manager struct {
	mu       sync.Mutex
	snapPath string
}

// NewManager creates a new Windows system integration manager backed by <runtimeDir>/sysproxy-snapshot.json.
func NewManager(runtimeDir string) *Manager {
	p := ""
	if runtimeDir != "" {
		p = filepath.Join(runtimeDir, "sysproxy-snapshot.json")
	}
	return &Manager{snapPath: p}
}

// ReadProxyState reads the complete proxy state from HKCU Internet Settings.
func ReadProxyState() (ProxyState, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return ProxyState{}, err
	}
	defer k.Close()

	en, _, _ := k.GetIntegerValue("ProxyEnable")
	srv, _, _ := k.GetStringValue("ProxyServer")
	ovr, _, _ := k.GetStringValue("ProxyOverride")
	pac, _, _ := k.GetStringValue("AutoConfigURL")
	return ProxyState{
		ProxyEnable:   uint32(en),
		ProxyServer:   srv,
		ProxyOverride: ovr,
		AutoConfigURL: pac,
	}, nil
}

func writeProxyState(st ProxyState) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if err := k.SetDWordValue("ProxyEnable", st.ProxyEnable); err != nil {
		return err
	}
	if st.ProxyServer != "" {
		if err := k.SetStringValue("ProxyServer", st.ProxyServer); err != nil {
			return err
		}
	} else {
		_ = k.DeleteValue("ProxyServer")
	}
	if st.ProxyOverride != "" {
		_ = k.SetStringValue("ProxyOverride", st.ProxyOverride)
	} else {
		_ = k.DeleteValue("ProxyOverride")
	}
	if st.AutoConfigURL != "" {
		_ = k.SetStringValue("AutoConfigURL", st.AutoConfigURL)
	} else {
		_ = k.DeleteValue("AutoConfigURL")
	}
	notifyWinInetRefresh()
	return nil
}

// ReadEnvState reads HTTP_PROXY, HTTPS_PROXY, and NO_PROXY from HKCU\Environment.
func ReadEnvState() (EnvState, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, envKey, registry.QUERY_VALUE)
	if err != nil {
		return EnvState{}, err
	}
	defer k.Close()

	readOne := func(name string) EnvVarState {
		v, _, verr := k.GetStringValue(name)
		if verr != nil {
			return EnvVarState{Existed: false}
		}
		return EnvVarState{Existed: true, Value: v}
	}
	return EnvState{
		HTTPProxy:  readOne("HTTP_PROXY"),
		HTTPSProxy: readOne("HTTPS_PROXY"),
		NoProxy:    readOne("NO_PROXY"),
	}, nil
}

func writeEnvVar(k registry.Key, name string, st EnvVarState) error {
	if st.Existed {
		return k.SetStringValue(name, st.Value)
	}
	err := k.DeleteValue(name)
	if err == registry.ErrNotExist {
		return nil
	}
	return err
}

func applyEnvRestore(plan EnvRestorePlan, broadcast bool) error {
	if !plan.RestoreHTTP && !plan.RestoreHTTPS && !plan.RestoreNoPrx {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, envKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if plan.RestoreHTTP {
		_ = writeEnvVar(k, "HTTP_PROXY", plan.HTTP)
	}
	if plan.RestoreHTTPS {
		_ = writeEnvVar(k, "HTTPS_PROXY", plan.HTTPS)
	}
	if plan.RestoreNoPrx {
		_ = writeEnvVar(k, "NO_PROXY", plan.NoProxy)
	}
	if broadcast {
		broadcastEnvironmentChange()
	}
	return nil
}

// ReadCurrentProxy returns simple enabled + normalized server string for status display.
func ReadCurrentProxy() (enabled bool, server string, err error) {
	st, err := ReadProxyState()
	if err != nil {
		return false, "", err
	}
	return st.ProxyEnable != 0, ParseSimpleProxyAddr(st.ProxyServer), nil
}

// IsSystemDarkTheme checks Windows AppsUseLightTheme registry preference.
func IsSystemDarkTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return false
	}
	return val == 0
}

// DetectUpstreamCandidate auto-detects an existing local proxy port while ignoring FlowGate's own port.
func DetectUpstreamCandidate(ownListenPort int) string {
	ownAddr := fmt.Sprintf("127.0.0.1:%d", ownListenPort)
	_, curSrv, err := ReadCurrentProxy()
	if err == nil && curSrv != "" && curSrv != ownAddr && !strings.HasSuffix(curSrv, fmt.Sprintf(":%d", ownListenPort)) {
		if isTCPReachable(curSrv, 180*time.Millisecond) {
			return curSrv
		}
	}

	candidates := []string{
		"127.0.0.1:7890",
		"127.0.0.1:7897",
		"127.0.0.1:7891",
		"127.0.0.1:10808",
		"127.0.0.1:10809",
	}
	for _, c := range candidates {
		if c == ownAddr {
			continue
		}
		if isTCPReachable(c, 120*time.Millisecond) {
			return c
		}
	}
	return "127.0.0.1:7890"
}

func isTCPReachable(addr string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// RecoverOnStartup performs P0-3 crash/force-kill self-healing before normal operation begins.
func (m *Manager) RecoverOnStartup(cfgEnabled bool, ownListenPort int) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	curProxy, perr := ReadProxyState()
	if perr != nil {
		return ""
	}
	curEnv, _ := ReadEnvState()
	snap, _ := loadSnapshotFile(m.snapPath)

	plan := PlanStartupRecovery(cfgEnabled, ownListenPort, curProxy, curEnv, snap)
	if plan.RestoreProxy {
		_ = writeProxyState(plan.ProxyTarget)
	}
	_ = applyEnvRestore(plan.EnvPlan, true)
	if plan.ClearSnap && m.snapPath != "" {
		_ = os.Remove(m.snapPath)
	}
	return plan.Notice
}

// Enable sets Windows System Proxy to 127.0.0.1:<listenPort> after persisting original settings to disk.
func (m *Manager) Enable(listenPort int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return enableProxyWithIO(m.snapPath, listenPort, ReadProxyState, writeProxyState)
}

// Disable restores the exact pre-FlowGate Windows System Proxy state (including original ProxyEnable 0 or 1)
// if FlowGate still owns it.
func (m *Manager) Disable() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return disableProxyWithIO(m.snapPath, ReadProxyState, writeProxyState)
}

// SetUserEnv enables or restores user-level HTTP_PROXY / HTTPS_PROXY / NO_PROXY with disk-backed snapshot safety.
func (m *Manager) SetUserEnv(enabled bool, listenPort int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cur, err := ReadEnvState()
	if err != nil {
		return err
	}
	existing, _ := loadSnapshotFile(m.snapPath)

	if enabled {
		targetURL := fmt.Sprintf("http://127.0.0.1:%d", listenPort)
		nextSnap, toApply := PlanEnableEnv(cur, existing, targetURL, defaultNoProxyList)
		if err := saveSnapshotFile(m.snapPath, nextSnap); err != nil {
			return err
		}
		k, err := registry.OpenKey(registry.CURRENT_USER, envKey, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		_ = writeEnvVar(k, "HTTP_PROXY", toApply.HTTPProxy)
		_ = writeEnvVar(k, "HTTPS_PROXY", toApply.HTTPSProxy)
		_ = writeEnvVar(k, "NO_PROXY", toApply.NoProxy)
		broadcastEnvironmentChange()
		return nil
	}

	plan, nextSnap := PlanDisableEnv(cur, existing)
	if err := applyEnvRestore(plan, true); err != nil {
		return err
	}
	return saveSnapshotFile(m.snapPath, nextSnap)
}

// RestoreForShutdown quickly restores system proxy and user env vars from snapshot during Windows logoff/shutdown
// without waiting on a slow HWND_BROADCAST WM_SETTINGCHANGE timeout.
func (m *Manager) RestoreForShutdown() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, _ := loadSnapshotFile(m.snapPath)
	if existing == nil {
		return nil
	}

	nextSnap := *existing
	var firstErr error

	if existing.OwnedProxy {
		if cur, err := ReadProxyState(); err == nil {
			shouldRestore, restoreSt, updated := PlanDisableProxy(cur, &nextSnap)
			nextSnap = updated
			if shouldRestore {
				if werr := writeProxyState(restoreSt); werr != nil && firstErr == nil {
					firstErr = werr
				}
			}
		}
	}

	if existing.OwnedEnv {
		if curEnv, err := ReadEnvState(); err == nil {
			plan, updated := PlanDisableEnv(curEnv, &nextSnap)
			nextSnap = updated
			if werr := applyEnvRestore(plan, false); werr != nil && firstErr == nil {
				firstErr = werr
			}
		}
	}

	if serr := saveSnapshotFile(m.snapPath, nextSnap); serr != nil && firstErr == nil {
		firstErr = serr
	}
	return firstErr
}

// CheckExternalOverride detects if another client overwrote FlowGate's system proxy.
func (m *Manager) CheckExternalOverride(listenPort int) (overridden bool, current string) {
	en, srv, err := ReadCurrentProxy()
	if err != nil {
		return false, ""
	}
	expected := fmt.Sprintf("127.0.0.1:%d", listenPort)
	if !en {
		return true, "已关闭"
	}
	if srv != expected {
		return true, srv
	}
	return false, expected
}

// SetAutoStart manages HKCU\...\Run\FlowGateDesktop with --autostart flag.
func SetAutoStart(enabled bool, exePath string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autoRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if !enabled {
		err := k.DeleteValue(autoRunValueName)
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	if exePath == "" {
		return nil
	}
	quoted := fmt.Sprintf(`"%s" --autostart`, exePath)
	return k.SetStringValue(autoRunValueName, quoted)
}

func notifyWinInetRefresh() {
	_, _, _ = procInternetSetOption.Call(0, internetOptionSettingsChanged, 0, 0)
	_, _, _ = procInternetSetOption.Call(0, internetOptionRefresh, 0, 0)
}

func broadcastEnvironmentChange() {
	envPtr, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = procSendMessageTimeout.Call(
		hwndBroadcast,
		wmSettingChange,
		0,
		uintptr(unsafe.Pointer(envPtr)),
		smtoAbortIfHung,
		1000,
		uintptr(unsafe.Pointer(&result)),
	)
}
