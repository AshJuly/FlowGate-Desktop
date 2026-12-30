//go:build windows

package tray

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed assets/icon.ico
var embeddedTrayIco []byte

//go:embed assets/tray-off.ico
var embeddedTrayOffIco []byte

//go:embed assets/tray-on.ico
var embeddedTrayOnIco []byte

//go:embed assets/tray-error.ico
var embeddedTrayErrorIco []byte

const (
	wmDestroy         = 0x0002
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmCommand         = 0x0111
	wmApp             = 0x8000
	wmTrayCallback    = wmApp + 42

	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	imageIcon      = 1
	lrLoadFromFile = 0x00000010
	smCxSmIcon     = 49
	smCySmIcon     = 50

	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100
	tpmBottomAlign = 0x0020

	cmdShowWindow = 1001
	cmdToggle     = 1002
	cmdNodeAI     = 1003
	cmdNodeAuto   = 1004
	cmdQuit       = 1099
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetModuleHandleW       = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW       = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW        = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW         = modUser32.NewProc("DefWindowProcW")
	procDestroyWindow          = modUser32.NewProc("DestroyWindow")
	procGetMessageW            = modUser32.NewProc("GetMessageW")
	procTranslateMessage       = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW       = modUser32.NewProc("DispatchMessageW")
	procPostMessageW           = modUser32.NewProc("PostMessageW")
	procPostQuitMessage        = modUser32.NewProc("PostQuitMessage")
	procLoadImageW             = modUser32.NewProc("LoadImageW")
	procDestroyIcon            = modUser32.NewProc("DestroyIcon")
	procGetSystemMetrics       = modUser32.NewProc("GetSystemMetrics")
	procCreatePopupMenu        = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW            = modUser32.NewProc("AppendMenuW")
	procDestroyMenu            = modUser32.NewProc("DestroyMenu")
	procTrackPopupMenu         = modUser32.NewProc("TrackPopupMenu")
	procGetCursorPos           = modUser32.NewProc("GetCursorPos")
	procSetForegroundWindow    = modUser32.NewProc("SetForegroundWindow")
	procRegisterWindowMessageW = modUser32.NewProc("RegisterWindowMessageW")

	procShellNotifyIconW = modShell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

type point struct {
	x int32
	y int32
}

type msg struct {
	hwnd    windows.Handle
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             windows.Handle
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            windows.Handle
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeoutOrVer    uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     windows.Handle
}

// Controller manages the native Windows notification area icon and popup menu.
type Controller struct {
	mu             sync.RWMutex
	cb             Callbacks
	runtimeDir     string
	hwnd           windows.Handle
	hIcon          windows.Handle
	hIconOff       windows.Handle
	hIconOn        windows.Handle
	hIconError     windows.Handle
	status         Status
	nid            notifyIconDataW
	msgTaskbar     uint32
	routingEnabled bool
	selectedNode   string
	tooltip        string
	closed         bool
}

var activeTrayInstance *Controller

// New creates and starts a native Windows system tray icon on a dedicated OS thread.
func New(runtimeDir string, initialTooltip string, cb Callbacks) *Controller {
	if initialTooltip == "" {
		initialTooltip = FormatTooltip(StatusOff, "", "")
	}
	c := &Controller{
		cb:           cb,
		runtimeDir:   runtimeDir,
		status:       StatusOff,
		selectedNode: "AI 地区优选",
		tooltip:      initialTooltip,
	}
	activeTrayInstance = c
	ready := make(chan struct{})
	go c.runLoop(ready)
	<-ready
	return c
}

func (c *Controller) iconForStatusLocked(status Status) windows.Handle {
	switch status {
	case StatusOn:
		if c.hIconOn != 0 {
			return c.hIconOn
		}
	case StatusError:
		if c.hIconError != 0 {
			return c.hIconError
		}
	default:
		if c.hIconOff != 0 {
			return c.hIconOff
		}
	}
	if c.hIconOff != 0 {
		return c.hIconOff
	}
	if c.hIconOn != 0 {
		return c.hIconOn
	}
	return c.hIconError
}

// UpdateState updates the tray state icon, hover tooltip, and context-menu state immediately.
func (c *Controller) UpdateState(status Status, enabled bool, selectedNode string, tooltip string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.routingEnabled = enabled
	if selectedNode != "" {
		c.selectedNode = selectedNode
	}
	changedStatus := status != c.status
	if changedStatus {
		c.status = status
		c.hIcon = c.iconForStatusLocked(status)
		c.nid.hIcon = c.hIcon
	}
	changedTip := tooltip != "" && tooltip != c.tooltip
	if changedTip {
		c.tooltip = tooltip
		copyUTF16Tip(&c.nid.szTip, c.tooltip)
	}
	hwnd := c.hwnd
	closed := c.closed
	if (changedStatus || changedTip) && hwnd != 0 && !closed {
		nidCopy := c.nid
		c.mu.Unlock()
		_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nidCopy)))
		return
	}
	c.mu.Unlock()
}

// Close removes the tray icon and stops the Win32 message loop.
func (c *Controller) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	hwnd := c.hwnd
	nidCopy := c.nid
	icons := []windows.Handle{c.hIconOff, c.hIconOn, c.hIconError}
	c.mu.Unlock()

	if hwnd != 0 {
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nidCopy)))
		_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
	}
	seen := make(map[windows.Handle]struct{}, len(icons))
	for _, h := range icons {
		if h == 0 {
			continue
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		_, _, _ = procDestroyIcon.Call(uintptr(h))
	}
}

func (c *Controller) runLoop(ready chan<- struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	tbStr, _ := windows.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbStr)))
	c.msgTaskbar = uint32(tbMsg)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsName, _ := windows.UTF16PtrFromString("FlowGateTrayHiddenWnd")

	wcx := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     windows.Handle(hInst),
		lpszClassName: clsName,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wcx)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(clsName)),
		0,
		0, 0, 0, 0,
		0, 0,
		hInst,
		0,
	)
	if hwnd == 0 {
		close(ready)
		return
	}

	hIconOff := c.loadIconBytes("flowgate-tray-off.ico", embeddedTrayOffIco)
	hIconOn := c.loadIconBytes("flowgate-tray-on.ico", embeddedTrayOnIco)
	hIconError := c.loadIconBytes("flowgate-tray-error.ico", embeddedTrayErrorIco)
	if hIconOff == 0 || hIconOn == 0 || hIconError == 0 {
		fallback := c.loadIconBytes("flowgate-tray.ico", embeddedTrayIco)
		if hIconOff == 0 {
			hIconOff = fallback
		}
		if hIconOn == 0 {
			hIconOn = fallback
		}
		if hIconError == 0 {
			hIconError = fallback
		}
	}

	c.mu.Lock()
	c.hwnd = windows.Handle(hwnd)
	c.hIconOff = hIconOff
	c.hIconOn = hIconOn
	c.hIconError = hIconError
	c.hIcon = c.iconForStatusLocked(c.status)
	c.nid = notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             windows.Handle(hwnd),
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayCallback,
		hIcon:            c.hIcon,
	}
	copyUTF16Tip(&c.nid.szTip, c.tooltip)
	nidCopy := c.nid
	c.mu.Unlock()

	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nidCopy)))
	close(ready)

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (c *Controller) loadIconBytes(fileName string, raw []byte) windows.Handle {
	if len(raw) == 0 {
		return 0
	}
	dir := c.runtimeDir
	if dir == "" {
		dir = os.TempDir()
	}
	_ = os.MkdirAll(dir, 0o755)
	icoPath := filepath.Join(dir, fileName)
	_ = os.WriteFile(icoPath, raw, 0o600)

	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	if cx == 0 {
		cx = 16
	}
	if cy == 0 {
		cy = 16
	}
	p16, err := windows.UTF16PtrFromString(icoPath)
	if err != nil {
		return 0
	}
	h, _, _ := procLoadImageW.Call(
		0,
		uintptr(unsafe.Pointer(p16)),
		imageIcon,
		cx,
		cy,
		lrLoadFromFile,
	)
	return windows.Handle(h)
}

func trayWndProc(hwnd, uMsg, wParam, lParam uintptr) uintptr {
	inst := activeTrayInstance
	if inst != nil && inst.msgTaskbar != 0 && uint32(uMsg) == inst.msgTaskbar {
		inst.mu.RLock()
		nidCopy := inst.nid
		closed := inst.closed
		inst.mu.RUnlock()
		if !closed {
			_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nidCopy)))
		}
		return 0
	}

	switch uMsg {
	case wmTrayCallback:
		ev := uint32(lParam & 0xFFFF)
		switch ev {
		case wmLButtonUp, wmLButtonDblClk:
			if inst != nil && inst.cb.OnShow != nil {
				go inst.cb.OnShow()
			}
			return 0
		case wmRButtonUp, wmContextMenu:
			if inst != nil {
				inst.showContextMenu(windows.Handle(hwnd))
			}
			return 0
		}
	case wmCommand:
		if inst != nil {
			inst.dispatchMenuCmd(wParam)
		}
		return 0
	case wmQueryEndSession:
		// Allow Windows logoff/shutdown immediately without blocking.
		return 1
	case wmEndSession:
		// wParam != 0 means the Windows session is actually ending (not canceled).
		// Restore proxy synchronously before Windows terminates the process.
		if wParam != 0 && inst != nil && inst.cb.OnEndSession != nil {
			inst.cb.OnEndSession()
		}
		return 0
	case wmClose:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uMsg, wParam, lParam)
	return ret
}

func (c *Controller) showContextMenu(hwnd windows.Handle) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	c.mu.RLock()
	enabled := c.routingEnabled
	c.mu.RUnlock()

	appendItem := func(flags uintptr, id uintptr, label string) {
		p, _ := windows.UTF16PtrFromString(label)
		_, _, _ = procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(p)))
	}

	toggleFlags := uintptr(mfString)
	toggleLabel := "开启分流"
	if enabled {
		toggleFlags |= mfChecked
		toggleLabel = "关闭分流"
	}
	appendItem(toggleFlags, cmdToggle, toggleLabel)

	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	appendItem(mfString, cmdShowWindow, "打开主界面")

	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	appendItem(mfString, cmdQuit, "退出")

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(uintptr(hwnd))

	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmRightButton|tpmReturnCmd|tpmBottomAlign,
		uintptr(pt.x),
		uintptr(pt.y),
		0,
		uintptr(hwnd),
		0,
	)
	c.dispatchMenuCmd(cmd)
}

func (c *Controller) dispatchMenuCmd(cmd uintptr) {
	switch cmd {
	case cmdShowWindow:
		if c.cb.OnShow != nil {
			go c.cb.OnShow()
		}
	case cmdToggle:
		if c.cb.OnToggle != nil {
			go c.cb.OnToggle()
		}
	case cmdNodeAI:
		if c.cb.OnSelectNode != nil {
			go c.cb.OnSelectNode("AI 地区优选")
		}
	case cmdNodeAuto:
		if c.cb.OnSelectNode != nil {
			go c.cb.OnSelectNode("自动选择")
		}
	case cmdQuit:
		if c.cb.OnQuit != nil {
			go c.cb.OnQuit()
		}
	}
}

func copyUTF16Tip(dst *[128]uint16, text string) {
	for i := range dst {
		dst[i] = 0
	}
	u16, err := windows.UTF16FromString(text)
	if err != nil {
		return
	}
	limit := len(dst) - 1
	if len(u16) < limit {
		limit = len(u16)
	}
	copy(dst[:limit], u16[:limit])
}
