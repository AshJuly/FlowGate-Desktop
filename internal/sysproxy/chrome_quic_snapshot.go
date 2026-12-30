package sysproxy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const chromeQuicSnapshotFileName = "chrome-quic-snapshot.json"

// ChromeQUICStatus describes whether Google Chrome has QUIC/HTTP3 disabled via Windows policy.
type ChromeQUICStatus struct {
	Supported      bool   `json:"supported"`
	PolicyDisabled bool   `json:"policyDisabled"`
	PolicyScope    string `json:"policyScope"` // "hkcu" | "hklm" | "none"
	ManagedByUs    bool   `json:"managedByUs"`
	Message        string `json:"message"`
}

// ChromeQUICSnapshot records the exact pre-FlowGate HKCU QuicAllowed value and ownership flag.
type ChromeQUICSnapshot struct {
	Owned       bool   `json:"owned"`
	AppliedVal  uint32 `json:"appliedVal"`
	PrevExisted bool   `json:"prevExisted"`
	PrevVal     uint32 `json:"prevVal"`
	AppliedAt   string `json:"appliedAt"`
}

type chromeQuicRegIO struct {
	readHKLM  func() (val uint32, exists bool)
	readHKCU  func() (val uint32, exists bool)
	writeHKCU func(val uint32) error
	delHKCU   func() error
}

func chromeQuicSnapPath(runtimeDir string) string {
	return filepath.Join(runtimeDir, chromeQuicSnapshotFileName)
}

func loadChromeQuicSnapshot(runtimeDir string) (ChromeQUICSnapshot, bool) {
	if runtimeDir == "" {
		return ChromeQUICSnapshot{}, false
	}
	raw, err := os.ReadFile(chromeQuicSnapPath(runtimeDir))
	if err != nil {
		return ChromeQUICSnapshot{}, false
	}
	var snap ChromeQUICSnapshot
	if json.Unmarshal(raw, &snap) != nil || !snap.Owned {
		return ChromeQUICSnapshot{}, false
	}
	return snap, true
}

func saveChromeQuicSnapshot(runtimeDir string, snap ChromeQUICSnapshot) error {
	if runtimeDir == "" {
		return nil
	}
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	p := chromeQuicSnapPath(runtimeDir)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func removeChromeQuicSnapshot(runtimeDir string) {
	if runtimeDir == "" {
		return
	}
	_ = os.Remove(chromeQuicSnapPath(runtimeDir))
}

// computeChromeQUICStatus evaluates effective Chrome QUIC policy honoring Windows HKLM > HKCU precedence
// and snapshot-verified ownership (P1-4, P2-10).
func computeChromeQUICStatus(runtimeDir string, supported bool, io chromeQuicRegIO) ChromeQUICStatus {
	st := ChromeQUICStatus{
		Supported:   supported,
		PolicyScope: "none",
	}
	if !supported {
		st.Message = "当前平台不支持 Windows 注册表 Chrome 策略"
		return st
	}

	snap, snapOwned := loadChromeQuicSnapshot(runtimeDir)
	hkcuVal, hkcuExists := io.readHKCU()
	usOwnsCurrentHKCU := snapOwned && hkcuExists && hkcuVal == snap.AppliedVal

	// Chrome Policy precedence on Windows: HKLM (machine policy) ALWAYS overrides HKCU (user policy).
	if hklmVal, hklmExists := io.readHKLM(); hklmExists {
		st.PolicyScope = "hklm"
		if hklmVal == 0 {
			st.PolicyDisabled = true
			st.ManagedByUs = false
			st.Message = "系统级策略已禁用 Chrome QUIC (HKLM QuicAllowed=0)，Chrome 流量将经 TCP 走系统代理"
			return st
		}
		st.PolicyDisabled = false
		st.ManagedByUs = usOwnsCurrentHKCU
		if hkcuExists && hkcuVal == 0 {
			st.Message = "检测到系统级策略 (HKLM QuicAllowed=1) 优先级高于用户级策略，当前 Chrome QUIC 仍处于启用状态"
		} else {
			st.Message = "系统级策略 (HKLM QuicAllowed=1) 已显式允许 Chrome QUIC，当前 QUIC 未接管"
		}
		return st
	}

	if hkcuExists && hkcuVal == 0 {
		st.PolicyDisabled = true
		st.PolicyScope = "hkcu"
		st.ManagedByUs = usOwnsCurrentHKCU
		if usOwnsCurrentHKCU {
			st.Message = "已由 FlowGate 写入用户级策略禁用 Chrome QUIC (HKCU QuicAllowed=0)，重启 Chrome 后生效；关闭分流、退出或卸载时将按快照自动还原"
		} else {
			st.Message = "检测到用户或管理员已自行设置 HKCU QuicAllowed=0（非 FlowGate 写入，FlowGate 退出或卸载时不会改动）"
		}
		return st
	}

	st.Message = "未禁用 Chrome QUIC：Chrome 访问支持 HTTP/3 的站点（如 Google/YouTube）可能经 UDP/443 直连漏出"
	return st
}

// enableChromeQUICDisableWithIO snapshots existing HKCU QuicAllowed before writing 0.
func enableChromeQUICDisableWithIO(runtimeDir string, io chromeQuicRegIO) error {
	if _, alreadyOwned := loadChromeQuicSnapshot(runtimeDir); !alreadyOwned {
		prevVal, prevExisted := io.readHKCU()
		snap := ChromeQUICSnapshot{
			Owned:       true,
			AppliedVal:  0,
			PrevExisted: prevExisted,
			PrevVal:     prevVal,
			AppliedAt:   time.Now().Format(time.RFC3339),
		}
		if err := saveChromeQuicSnapshot(runtimeDir, snap); err != nil {
			return err
		}
	}
	return io.writeHKCU(0)
}

// restoreChromeQUICWithIO restores HKCU QuicAllowed ONLY when FlowGate owns the snapshot AND current value is still 0.
// If the prior value existed (e.g. 1), writes back PrevVal; otherwise deletes the value.
func restoreChromeQUICWithIO(runtimeDir string, io chromeQuicRegIO) (restored bool, err error) {
	snap, owned := loadChromeQuicSnapshot(runtimeDir)
	if !owned {
		return false, nil
	}

	curVal, curExists := io.readHKCU()
	if !curExists || curVal != snap.AppliedVal {
		// User or admin changed HKCU QuicAllowed externally — respect their value and drop stale snapshot.
		removeChromeQuicSnapshot(runtimeDir)
		return false, nil
	}

	if snap.PrevExisted {
		if err := io.writeHKCU(snap.PrevVal); err != nil {
			return false, err
		}
	} else {
		if err := io.delHKCU(); err != nil {
			return false, err
		}
	}
	removeChromeQuicSnapshot(runtimeDir)
	return true, nil
}
