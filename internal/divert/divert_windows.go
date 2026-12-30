//go:build windows

package divert

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
)

const (
	winDivertLayerNetwork = 0
	winDivertLayerSocket  = 3

	winDivertFlagSniff    = 0x0001
	winDivertFlagRecvOnly = 0x0002
)

// Status describes the runtime capability and activity of the WinDivert engine.
type Status struct {
	Elevated         bool   `json:"elevated"`
	DLLFound         bool   `json:"dllFound"`
	DriverDir        string `json:"driverDir"`
	Active           bool   `json:"active"`
	BlockedQUICCount uint64 `json:"blockedQuicCount"`
	TrackedSockets   int    `json:"trackedSockets"`
	Message          string `json:"message"`
}

// Engine manages optional WinDivert targeted process QUIC blocking and socket tracking.
type Engine struct {
	store    *config.Store
	resolver *proc.Resolver

	mu           sync.Mutex
	active       atomic.Bool
	blockedQUIC  atomic.Uint64
	lastErr      string
	netHandle    windows.Handle
	sockHandle   windows.Handle
	stopCh       chan struct{}

	sockMu       sync.RWMutex
	udpPortToPID map[uint16]uint32
}

// NewEngine creates a WinDivert controller.
func NewEngine(store *config.Store, resolver *proc.Resolver) *Engine {
	return &Engine{
		store:        store,
		resolver:     resolver,
		netHandle:    windows.InvalidHandle,
		sockHandle:   windows.InvalidHandle,
		udpPortToPID: make(map[uint16]uint32, 256),
	}
}

// IsElevated reports whether the current process has Windows Administrator privileges.
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// DriverDir returns the user-writable folder where WinDivert.dll and WinDivert64.sys can be placed.
func DriverDir() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		p := filepath.Join(dir, "FlowGate", "driver")
		_ = os.MkdirAll(p, 0o755)
		return p
	}
	return "."
}

func locateWinDivertDLL() string {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "WinDivert.dll"),
			filepath.Join(exeDir, "driver", "WinDivert.dll"),
		)
	}
	candidates = append(candidates,
		filepath.Join(DriverDir(), "WinDivert.dll"),
		filepath.Join("driver", "WinDivert.dll"),
		"WinDivert.dll",
	)
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			abs, aerr := filepath.Abs(c)
			if aerr == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

// GetStatus returns real-time availability and telemetry for the WinDivert layer.
func (e *Engine) GetStatus() Status {
	elevated := IsElevated()
	dllPath := locateWinDivertDLL()
	e.sockMu.RLock()
	tracked := len(e.udpPortToPID)
	e.sockMu.RUnlock()

	e.mu.Lock()
	lastErr := e.lastErr
	e.mu.Unlock()

	st := Status{
		Elevated:         elevated,
		DLLFound:         dllPath != "",
		DriverDir:        DriverDir(),
		Active:           e.active.Load(),
		BlockedQUICCount: e.blockedQUIC.Load(),
		TrackedSockets:   tracked,
	}

	switch {
	case st.Active:
		st.Message = "WinDivert QUIC (UDP 443) 阻断运行中"
	case !st.DLLFound:
		st.Message = "未检测到 WinDivert.dll（需自备 WinDivert.dll 与 WinDivert64.sys 放入驱动目录并以管理员运行）"
	case !st.Elevated:
		st.Message = "已检测到 WinDivert.dll，需以管理员身份运行方可启用 QUIC 阻断"
	case lastErr != "":
		st.Message = lastErr
	default:
		st.Message = "未启用（选择「系统代理 + QUIC 阻断」并开启分流后生效）"
	}
	return st
}

// Start activates WinDivert targeted socket tracking & QUIC UDP 443 blocking if DLL and elevation are present.
func (e *Engine) Start() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.active.Load() {
		return nil
	}

	dllPath := locateWinDivertDLL()
	if dllPath == "" {
		e.lastErr = "未找到 WinDivert.dll"
		return fmt.Errorf("%s", e.lastErr)
	}
	if !IsElevated() {
		e.lastErr = "需要管理员权限加载 WinDivert 内核驱动"
		return fmt.Errorf("%s", e.lastErr)
	}

	dll := windows.NewLazyDLL(dllPath)
	if err := dll.Load(); err != nil {
		e.lastErr = fmt.Sprintf("加载 WinDivert.dll 失败: %v", err)
		return fmt.Errorf("%s", e.lastErr)
	}

	procOpen := dll.NewProc("WinDivertOpen")
	procRecv := dll.NewProc("WinDivertRecv")
	procSend := dll.NewProc("WinDivertSend")
	procClose := dll.NewProc("WinDivertClose")

	if err := procOpen.Find(); err != nil {
		e.lastErr = "WinDivert.dll 接口不兼容"
		return fmt.Errorf("%s", e.lastErr)
	}

	// 1. Open SOCKET layer in sniff+recv-only mode to map UDP 443 source ports to PIDs immediately
	sockFilter, _ := windows.BytePtrFromString("outbound and udp and remotePort == 443")
	sh, _, serr := procOpen.Call(
		uintptr(unsafe.Pointer(sockFilter)),
		winDivertLayerSocket,
		0,
		winDivertFlagSniff|winDivertFlagRecvOnly,
	)
	if windows.Handle(sh) == windows.InvalidHandle || sh == 0 {
		e.lastErr = fmt.Sprintf("WinDivert SOCKET 层打开失败: %v", serr)
		return fmt.Errorf("%s", e.lastErr)
	}

	// 2. Open NETWORK layer ONLY for outbound UDP DstPort 443 (QUIC) — zero impact on 99.9% of system traffic!
	netFilter, _ := windows.BytePtrFromString("outbound and udp.DstPort == 443")
	nh, _, nerr := procOpen.Call(
		uintptr(unsafe.Pointer(netFilter)),
		winDivertLayerNetwork,
		0,
		0,
	)
	if windows.Handle(nh) == windows.InvalidHandle || nh == 0 {
		_, _, _ = procClose.Call(sh)
		e.lastErr = fmt.Sprintf("WinDivert NETWORK 层打开失败: %v", nerr)
		return fmt.Errorf("%s", e.lastErr)
	}

	e.sockHandle = windows.Handle(sh)
	e.netHandle = windows.Handle(nh)
	e.stopCh = make(chan struct{})
	e.lastErr = ""
	e.active.Store(true)

	go e.socketWatchLoop(e.sockHandle, procRecv)
	go e.quicFilterLoop(e.netHandle, procRecv, procSend)

	_ = procClose // retained via handle close in Stop
	return nil
}

// Stop closes WinDivert handles cleanly so all packets flow natively through the Windows kernel.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.active.Load() {
		return
	}
	e.active.Store(false)
	if e.stopCh != nil {
		close(e.stopCh)
		e.stopCh = nil
	}

	dllPath := locateWinDivertDLL()
	if dllPath != "" {
		dll := windows.NewLazyDLL(dllPath)
		if dll.Load() == nil {
			procClose := dll.NewProc("WinDivertClose")
			if e.sockHandle != windows.InvalidHandle && e.sockHandle != 0 {
				_, _, _ = procClose.Call(uintptr(e.sockHandle))
			}
			if e.netHandle != windows.InvalidHandle && e.netHandle != 0 {
				_, _, _ = procClose.Call(uintptr(e.netHandle))
			}
		}
	}
	e.sockHandle = windows.InvalidHandle
	e.netHandle = windows.InvalidHandle
}

func (e *Engine) socketWatchLoop(h windows.Handle, procRecv *windows.LazyProc) {
	var addr [80]byte
	for e.active.Load() {
		var recvLen uint32
		ret, _, _ := procRecv.Call(
			uintptr(h),
			0,
			0,
			uintptr(unsafe.Pointer(&recvLen)),
			uintptr(unsafe.Pointer(&addr[0])),
		)
		if ret == 0 {
			if !e.active.Load() {
				return
			}
			time.Sleep(15 * time.Millisecond)
			continue
		}
		// WinDivert 2.2 WINDIVERT_DATA_SOCKET inside union at offset 16:
		// ProcessId uint32 at offset 32..35; LocalPort uint16 at offset 68..69
		pid := binary.LittleEndian.Uint32(addr[32:36])
		localPort := binary.LittleEndian.Uint16(addr[68:70])
		if pid != 0 && localPort != 0 {
			e.sockMu.Lock()
			if len(e.udpPortToPID) > 4096 {
				e.udpPortToPID = make(map[uint16]uint32, 512)
			}
			e.udpPortToPID[localPort] = pid
			e.sockMu.Unlock()
		}
	}
}

func (e *Engine) quicFilterLoop(h windows.Handle, procRecv, procSend *windows.LazyProc) {
	pkt := make([]byte, 65535)
	var addr [80]byte

	var cachedPIDs map[uint32]string
	var lastPIDRefresh time.Time

	for e.active.Load() {
		var recvLen uint32
		ret, _, _ := procRecv.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&pkt[0])),
			uintptr(len(pkt)),
			uintptr(unsafe.Pointer(&recvLen)),
			uintptr(unsafe.Pointer(&addr[0])),
		)
		if ret == 0 || recvLen == 0 {
			if !e.active.Load() {
				return
			}
			continue
		}

		cfg := e.store.Get()
		shouldDrop := false
		if cfg.Enabled && cfg.BlockQUIC {
			srcPort := parseUDPSourcePort(pkt[:recvLen])
			if srcPort != 0 {
				e.sockMu.RLock()
				pid := e.udpPortToPID[srcPort]
				e.sockMu.RUnlock()

				if pid != 0 {
					if time.Since(lastPIDRefresh) > 2*time.Second {
						var exes []string
						for _, a := range cfg.Apps {
							if a.Enabled {
								exes = append(exes, a.Executables...)
							}
						}
						cachedPIDs = e.resolver.ActivePIDsForExecutables(exes, cfg.FollowProcessTree)
						lastPIDRefresh = time.Now()
					}
					if _, matched := cachedPIDs[pid]; matched {
						shouldDrop = true
					}
				}
			}
		}

		if shouldDrop {
			e.blockedQUIC.Add(1)
			continue // Drop QUIC packet so target app immediately falls back to TCP 443 via proxy
		}

		var sendLen uint32
		_, _, _ = procSend.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&pkt[0])),
			uintptr(recvLen),
			uintptr(unsafe.Pointer(&sendLen)),
			uintptr(unsafe.Pointer(&addr[0])),
		)
	}
}

func parseUDPSourcePort(pkt []byte) uint16 {
	if len(pkt) < 28 {
		return 0
	}
	ver := pkt[0] >> 4
	switch ver {
	case 4:
		ihl := int(pkt[0]&0x0F) * 4
		if ihl >= 20 && len(pkt) >= ihl+4 && pkt[9] == 17 {
			return binary.BigEndian.Uint16(pkt[ihl : ihl+2])
		}
	case 6:
		if len(pkt) >= 44 && pkt[6] == 17 {
			return binary.BigEndian.Uint16(pkt[40:42])
		}
	}
	return 0
}

// RelaunchElevated spawns an elevated instance of FlowGateDesktop via Windows UAC ("runas").
func RelaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	cwdStr := filepath.Dir(exe)
	cwd, _ := windows.UTF16PtrFromString(cwdStr)

	return windows.ShellExecute(0, verb, file, nil, cwd, windows.SW_SHOWNORMAL)
}
