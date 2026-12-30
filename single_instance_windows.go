//go:build windows

package main

import (
	"encoding/json"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmCopyDataSingleInstance = 1542
	wmCopyDataMsg            = 0x004A
	wmCommandMsg             = 0x0111
	trayCmdShowWindow        = 1001
	hwndMessage              = ^uintptr(2) // (HWND)-3
)

var (
	siUser32           = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW    = siUser32.NewProc("FindWindowW")
	procFindWindowExW  = siUser32.NewProc("FindWindowExW")
	procSendMessageW   = siUser32.NewProc("SendMessageW")
	procPostMessageSIW = siUser32.NewProc("PostMessageW")
)

type copyDataStruct struct {
	dwData uintptr
	cbData uint32
	lpData uintptr
}

// acquireEarlySingleInstance checks for an already-running FlowGate instance BEFORE config loading
// or startup crash recovery runs. If another instance exists, it wakes that instance's window and
// returns alreadyRunning=true so the caller can exit immediately.
func acquireEarlySingleInstance(uniqueID string) (release func(), alreadyRunning bool) {
	mutexName, err := windows.UTF16PtrFromString("Local\\FlowGate-EarlyLock-" + uniqueID)
	if err != nil {
		return func() {}, false
	}
	handle, err := windows.CreateMutex(nil, false, mutexName)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			if handle != 0 {
				_ = windows.CloseHandle(handle)
			}
			signalExistingInstance(uniqueID)
			return func() {}, true
		}
		return func() {}, false
	}
	return func() {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
	}, false
}

func signalExistingInstance(uniqueID string) {
	wailsPrefix := "wails-app-" + uniqueID
	clsPtr, _ := windows.UTF16PtrFromString(wailsPrefix + "-sic")
	wndPtr, _ := windows.UTF16PtrFromString(wailsPrefix + "-siw")
	trayPtr, _ := windows.UTF16PtrFromString("FlowGateTrayHiddenWnd")

	// Retry briefly in case the primary instance is still finishing Wails startup.
	deadline := time.Now().Add(1500 * time.Millisecond)
	for {
		hwnd := findSingleInstanceWindow(clsPtr, wndPtr)
		if hwnd != 0 {
			sendWailsSecondInstancePayload(hwnd)
			return
		}
		trayHwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(trayPtr)), uintptr(unsafe.Pointer(trayPtr)))
		if trayHwnd != 0 {
			_, _, _ = procPostMessageSIW.Call(trayHwnd, wmCommandMsg, trayCmdShowWindow, 0)
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func findSingleInstanceWindow(clsPtr, wndPtr *uint16) uintptr {
	hwnd, _, _ := procFindWindowExW.Call(hwndMessage, 0, uintptr(unsafe.Pointer(clsPtr)), uintptr(unsafe.Pointer(wndPtr)))
	if hwnd != 0 {
		return hwnd
	}
	hwnd, _, _ = procFindWindowW.Call(uintptr(unsafe.Pointer(clsPtr)), uintptr(unsafe.Pointer(wndPtr)))
	return hwnd
}

func sendWailsSecondInstancePayload(hwnd uintptr) {
	wd, _ := os.Getwd()
	payload := struct {
		Args             []string
		WorkingDirectory string
	}{
		Args:             os.Args[1:],
		WorkingDirectory: wd,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	u16, err := syscall.UTF16FromString(string(raw))
	if err != nil || len(u16) == 0 {
		return
	}
	cds := copyDataStruct{
		dwData: wmCopyDataSingleInstance,
		cbData: uint32(len(u16) * 2),
		lpData: uintptr(unsafe.Pointer(&u16[0])),
	}
	_, _, _ = procSendMessageW.Call(hwnd, wmCopyDataMsg, 0, uintptr(unsafe.Pointer(&cds)))
}
