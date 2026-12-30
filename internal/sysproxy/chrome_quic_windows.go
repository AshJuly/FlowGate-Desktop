//go:build windows

package sysproxy

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

const chromePolicySubKey = `SOFTWARE\Policies\Google\Chrome`

func readChromeQuicAllowed(root registry.Key) (val uint32, exists bool) {
	k, err := registry.OpenKey(root, chromePolicySubKey, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("QuicAllowed")
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

func writeHKCUChromeQuicAllowed(val uint32) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, chromePolicySubKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("写入 Chrome 策略失败: %w", err)
	}
	defer k.Close()
	if err := k.SetDWordValue("QuicAllowed", val); err != nil {
		return fmt.Errorf("设置 QuicAllowed=%d 失败: %w", val, err)
	}
	return nil
}

func deleteHKCUChromeQuicAllowed() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, chromePolicySubKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("打开 Chrome 策略键失败: %w", err)
	}
	if err := k.DeleteValue("QuicAllowed"); err != nil && !errors.Is(err, registry.ErrNotExist) {
		_ = k.Close()
		return fmt.Errorf("移除 QuicAllowed 策略失败: %w", err)
	}
	// If the Chrome policy key has no remaining values or subkeys, clean up the empty key
	// so Chrome does not keep displaying "由您的组织管理".
	info, ierr := k.Stat()
	_ = k.Close()
	if ierr == nil && info.ValueCount == 0 && info.SubKeyCount == 0 {
		_ = registry.DeleteKey(registry.CURRENT_USER, chromePolicySubKey)
	}
	return nil
}

func windowsChromeQuicIO() chromeQuicRegIO {
	return chromeQuicRegIO{
		readHKLM:  func() (uint32, bool) { return readChromeQuicAllowed(registry.LOCAL_MACHINE) },
		readHKCU:  func() (uint32, bool) { return readChromeQuicAllowed(registry.CURRENT_USER) },
		writeHKCU: writeHKCUChromeQuicAllowed,
		delHKCU:   deleteHKCUChromeQuicAllowed,
	}
}

// GetChromeQUICStatus inspects HKLM/HKCU Chrome policies (HKLM > HKCU) and FlowGate ownership snapshot.
func GetChromeQUICStatus(runtimeDir string) ChromeQUICStatus {
	return computeChromeQUICStatus(runtimeDir, true, windowsChromeQuicIO())
}

// EnableChromeQUICDisable records original HKCU QuicAllowed in chrome-quic-snapshot.json and writes 0.
func EnableChromeQUICDisable(runtimeDir string) error {
	return enableChromeQUICDisableWithIO(runtimeDir, windowsChromeQuicIO())
}

// RestoreChromeQUICFromSnapshot restores HKCU QuicAllowed from snapshot if FlowGate still owns it.
func RestoreChromeQUICFromSnapshot(runtimeDir string) (bool, error) {
	return restoreChromeQUICWithIO(runtimeDir, windowsChromeQuicIO())
}
