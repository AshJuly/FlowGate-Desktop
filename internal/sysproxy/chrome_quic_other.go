//go:build !windows

package sysproxy

func GetChromeQUICStatus(runtimeDir string) ChromeQUICStatus {
	return computeChromeQUICStatus(runtimeDir, false, chromeQuicRegIO{})
}

func EnableChromeQUICDisable(runtimeDir string) error {
	return nil
}

func RestoreChromeQUICFromSnapshot(runtimeDir string) (bool, error) {
	return false, nil
}
