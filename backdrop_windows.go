//go:build windows

package main

import "golang.org/x/sys/windows"

// supportsMicaBackdrop reports whether the host OS is Windows 11 22H2+ (build >= 22621),
// matching Wails win32.SupportsBackdropTypes(). Windows 10 and Win11 21H2 fall back to
// an opaque window so legacy ACCENT_ENABLE_BLURBEHIND does not cause black backdrops or flicker.
func supportsMicaBackdrop() bool {
	v := windows.RtlGetVersion()
	if v == nil {
		return false
	}
	return v.MajorVersion > 10 || (v.MajorVersion == 10 && v.BuildNumber >= 22621)
}
