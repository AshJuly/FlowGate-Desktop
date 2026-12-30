//go:build windows

package proc

import (
	"encoding/binary"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modIphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
	procGetExtendedUdpTable = modIphlpapi.NewProc("GetExtendedUdpTable")
)

const (
	afInet                  = 2
	afInet6                 = 23
	tcpTableOwnerPIDAll     = 5
	udpTableOwnerPID        = 1
	mibTCPStateEstab        = 5
	mibTCPStateSynSent      = 3
	processSnapshotCacheTTL = 1500 * time.Millisecond
)

// Shell/system boundary roots where parent-process tree walking MUST truncate
// so an app launched from Explorer or Windows Services never inherits unrelated ancestors.
var ancestorBoundaryRoots = map[string]bool{
	"explorer.exe":                true,
	"services.exe":                true,
	"svchost.exe":                 true,
	"wininit.exe":                 true,
	"winlogon.exe":                true,
	"userinit.exe":                true,
	"sihost.exe":                  true,
	"taskhostw.exe":               true,
	"runtimebroker.exe":           true,
	"dllhost.exe":                 true,
	"startmenuexperiencehost.exe": true,
	"searchhost.exe":              true,
}

var defaultNoiseProcs = map[string]bool{
	"svchost.exe": true, "conhost.exe": true, "csrss.exe": true, "smss.exe": true,
	"wininit.exe": true, "services.exe": true, "lsass.exe": true, "winlogon.exe": true,
	"fontdrvhost.exe": true, "dwm.exe": true, "sihost.exe": true, "taskhostw.exe": true,
	"runtimebroker.exe": true, "dllhost.exe": true, "wmiprvse.exe": true,
	"spoolsv.exe": true, "searchindexer.exe": true, "audiodg.exe": true, "registry": true,
	"system": true, "idle": true, "secure system": true, "memory compression": true,
	"msedgewebview2.exe": true, "flowgate.exe": true, "flowgatedesktop.exe": true,
}

type mibTCPRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPid  uint32
}

type mibTCP6RowOwnerPID struct {
	LocalAddr     [16]byte
	LocalScopeId  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeId uint32
	RemotePort    uint32
	State         uint32
	OwningPid     uint32
}

// ProcessInfo holds resolved metadata for a running Windows process.
type ProcessInfo struct {
	PID          uint32   `json:"pid"`
	ParentPID    uint32   `json:"parentPid"`
	CreationTime uint64   `json:"creationTime"`
	Name         string   `json:"name"`
	ExePath      string   `json:"exePath"`
	Chain        []string `json:"chain,omitempty"`
	ChainPaths   []string `json:"chainPaths,omitempty"`
}

// RunningApp represents a deduplicated running executable for the Add App picker.
type RunningApp struct {
	Name         string `json:"name"`
	DisplayTitle string `json:"displayTitle"`
	ExePath      string `json:"exePath"`
	GroupKey     string `json:"groupKey"`
	GroupLabel   string `json:"groupLabel"`
	ProcessCount int    `json:"processCount"`
	ParentName   string `json:"parentName"`
	IconDataURL  string `json:"iconDataUrl"`
	IsSystem     bool   `json:"isSystem"`
}

type cachedProcMeta struct {
	nameLower    string
	creationTime uint64
	exePath      string
}

// Resolver caches process snapshots, guards against PID reuse via CreationTime, and extracts exe icons.
type Resolver struct {
	mu        sync.RWMutex
	lastSnap  time.Time
	byPID     map[uint32]ProcessInfo
	metaMemo  map[uint32]cachedProcMeta
	iconCache *IconCache
}

// NewResolver creates a new Windows process & socket resolver with optional icon cache directory.
func NewResolver(cacheDir ...string) *Resolver {
	cdir := ""
	if len(cacheDir) > 0 {
		cdir = cacheDir[0]
	}
	r := &Resolver{
		byPID:     make(map[uint32]ProcessInfo),
		metaMemo:  make(map[uint32]cachedProcMeta),
		iconCache: NewIconCache(cdir),
	}
	_ = r.Refresh()
	return r
}

// ExtractIcon returns a cached 32/48px PNG data URL for any Windows executable path.
func (r *Resolver) ExtractIcon(exePath string) string {
	if r == nil || r.iconCache == nil {
		return extractExeIconDataURL(exePath)
	}
	out := r.iconCache.GetOrExtract(exePath)
	r.iconCache.Flush()
	return out
}

func ntohs(port uint32) uint16 {
	return uint16((port&0xFF)<<8 | ((port >> 8) & 0xFF))
}

func filetimeToUint64(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

// Refresh updates the cached Windows process snapshot while validating creation times against PID reuse.
func (r *Resolver) Refresh() error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return err
	}

	r.mu.RLock()
	oldMemo := r.metaMemo
	r.mu.RUnlock()

	nextMap := make(map[uint32]ProcessInfo, 256)
	newMemo := make(map[uint32]cachedProcMeta, 256)

	for {
		pid := entry.ProcessID
		name := windows.UTF16ToString(entry.ExeFile[:])
		nameLower := strings.ToLower(name)

		var exePath string
		var ctime uint64

		if pid > 4 {
			exePath, ctime = queryProcessMeta(pid, nameLower, oldMemo[pid])
			if exePath != "" || ctime != 0 {
				newMemo[pid] = cachedProcMeta{
					nameLower:    nameLower,
					creationTime: ctime,
					exePath:      exePath,
				}
			}
		}

		nextMap[pid] = ProcessInfo{
			PID:          pid,
			ParentPID:    entry.ParentProcessID,
			CreationTime: ctime,
			Name:         name,
			ExePath:      exePath,
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	r.mu.Lock()
	r.byPID = nextMap
	r.metaMemo = newMemo
	r.lastSnap = time.Now()
	r.mu.Unlock()
	return nil
}

func queryProcessMeta(pid uint32, currentNameLower string, prev cachedProcMeta) (exePath string, creationTime uint64) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", 0
	}
	defer windows.CloseHandle(h)

	var cFt, eFt, kFt, uFt windows.Filetime
	if terr := windows.GetProcessTimes(h, &cFt, &eFt, &kFt, &uFt); terr == nil {
		creationTime = filetimeToUint64(cFt)
	}

	// Reuse cached ExePath ONLY if both CreationTime (non-zero) and exe basename match!
	if prev.exePath != "" && prev.nameLower == currentNameLower && creationTime != 0 && prev.creationTime == creationTime {
		return prev.exePath, creationTime
	}

	buf := make([]uint16, windows.MAX_PATH*2)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", creationTime
	}
	return windows.UTF16ToString(buf[:size]), creationTime
}

// IsBoundaryAncestor reports whether a process name is a Windows shell/service root that must not propagate rules.
func IsBoundaryAncestor(procName string) bool {
	return ancestorBoundaryRoots[strings.ToLower(strings.TrimSpace(procName))]
}

// ResolvePID returns ProcessInfo including cycle-safe, PID-reuse-safe, shell-truncated ancestor chains.
func (r *Resolver) ResolvePID(pid uint32) ProcessInfo {
	if pid == 0 {
		return ProcessInfo{}
	}
	r.mu.RLock()
	stale := time.Since(r.lastSnap) > processSnapshotCacheTTL
	_, ok := r.byPID[pid]
	r.mu.RUnlock()

	if !ok || stale {
		_ = r.Refresh()
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	info, exists := r.byPID[pid]
	if !exists {
		return ProcessInfo{PID: pid, Name: fmt.Sprintf("pid:%d", pid)}
	}

	chain := make([]string, 0, 6)
	chainPaths := make([]string, 0, 6)
	visited := make(map[uint32]struct{}, 8)
	curr := pid
	var childCreation uint64

	for depth := 0; depth < 12 && curr > 4; depth++ {
		if _, seen := visited[curr]; seen {
			break
		}
		visited[curr] = struct{}{}
		p, found := r.byPID[curr]
		if !found || p.Name == "" {
			break
		}
		// Depth > 0 checks: stop at shell/service roots and stop if "parent" was created AFTER child (PID reuse!)
		if depth > 0 {
			if IsBoundaryAncestor(p.Name) {
				break
			}
			if childCreation != 0 && p.CreationTime != 0 && p.CreationTime > childCreation {
				break
			}
		}
		chain = append(chain, p.Name)
		if p.ExePath != "" {
			chainPaths = append(chainPaths, p.ExePath)
		}
		if p.ParentPID == 0 || p.ParentPID == curr {
			break
		}
		childCreation = p.CreationTime
		curr = p.ParentPID
	}
	info.Chain = chain
	info.ChainPaths = chainPaths
	return info
}

// ResolveLocalProxyClient finds the process owning a local client socket connected to FlowGate's listener.
func (r *Resolver) ResolveLocalProxyClient(clientAddr string, proxyPort uint16) ProcessInfo {
	host, portStr, err := net.SplitHostPort(clientAddr)
	if err != nil {
		return ProcessInfo{}
	}
	var portNum int
	_, _ = fmt.Sscanf(portStr, "%d", &portNum)
	if portNum <= 0 || portNum > 65535 {
		return ProcessInfo{}
	}
	localPort := uint16(portNum)

	ip := net.ParseIP(host)
	var pid uint32
	if ip != nil && ip.To4() == nil {
		pid = lookupTCP6OwnerPID(localPort, proxyPort)
	} else {
		pid = lookupTCP4OwnerPID(localPort, proxyPort)
		if pid == 0 {
			pid = lookupTCP6OwnerPID(localPort, proxyPort)
		}
	}
	if pid == 0 {
		return ProcessInfo{}
	}
	return r.ResolvePID(pid)
}

func lookupTCP4OwnerPID(clientPort uint16, serverPort uint16) uint32 {
	rows, err := getTCP4Rows()
	if err != nil {
		return 0
	}
	var fallbackPID uint32
	for i := range rows {
		lp := ntohs(rows[i].LocalPort)
		if lp != clientPort {
			continue
		}
		rp := ntohs(rows[i].RemotePort)
		if serverPort != 0 && rp == serverPort {
			if rows[i].OwningPid != 0 {
				return rows[i].OwningPid
			}
		}
		if fallbackPID == 0 && rows[i].OwningPid != 0 {
			fallbackPID = rows[i].OwningPid
		}
	}
	return fallbackPID
}

func lookupTCP6OwnerPID(clientPort uint16, serverPort uint16) uint32 {
	rows, err := getTCP6Rows()
	if err != nil {
		return 0
	}
	var fallbackPID uint32
	for i := range rows {
		lp := ntohs(rows[i].LocalPort)
		if lp != clientPort {
			continue
		}
		rp := ntohs(rows[i].RemotePort)
		if serverPort != 0 && rp == serverPort {
			if rows[i].OwningPid != 0 {
				return rows[i].OwningPid
			}
		}
		if fallbackPID == 0 && rows[i].OwningPid != 0 {
			fallbackPID = rows[i].OwningPid
		}
	}
	return fallbackPID
}

func getTCP4Rows() ([]mibTCPRowOwnerPID, error) {
	var size uint32 = 16384
	for attempt := 0; attempt < 4; attempt++ {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedTcpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0,
			afInet,
			tcpTableOwnerPIDAll,
			0,
		)
		if ret == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			size += 8192
			continue
		}
		if ret != 0 {
			return nil, fmt.Errorf("GetExtendedTcpTable v4 error: %d", ret)
		}
		if len(buf) < 4 {
			return nil, nil
		}
		count := binary.LittleEndian.Uint32(buf[:4])
		rowSize := uint32(unsafe.Sizeof(mibTCPRowOwnerPID{}))
		maxCount := uint32(len(buf)-4) / rowSize
		if count > maxCount {
			count = maxCount
		}
		if count == 0 {
			return nil, nil
		}
		ptr := (*mibTCPRowOwnerPID)(unsafe.Pointer(&buf[4]))
		slice := unsafe.Slice(ptr, count)
		out := make([]mibTCPRowOwnerPID, count)
		copy(out, slice)
		return out, nil
	}
	return nil, fmt.Errorf("GetExtendedTcpTable v4 buffer exhausted")
}

func getTCP6Rows() ([]mibTCP6RowOwnerPID, error) {
	var size uint32 = 16384
	for attempt := 0; attempt < 4; attempt++ {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedTcpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0,
			afInet6,
			tcpTableOwnerPIDAll,
			0,
		)
		if ret == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			size += 8192
			continue
		}
		if ret != 0 {
			return nil, fmt.Errorf("GetExtendedTcpTable v6 error: %d", ret)
		}
		if len(buf) < 4 {
			return nil, nil
		}
		count := binary.LittleEndian.Uint32(buf[:4])
		rowSize := uint32(unsafe.Sizeof(mibTCP6RowOwnerPID{}))
		maxCount := uint32(len(buf)-4) / rowSize
		if count > maxCount {
			count = maxCount
		}
		if count == 0 {
			return nil, nil
		}
		ptr := (*mibTCP6RowOwnerPID)(unsafe.Pointer(&buf[4]))
		slice := unsafe.Slice(ptr, count)
		out := make([]mibTCP6RowOwnerPID, count)
		copy(out, slice)
		return out, nil
	}
	return nil, fmt.Errorf("GetExtendedTcpTable v6 buffer exhausted")
}

// ActivePIDsForExecutables returns the current set of PIDs matching any target executable or full path.
func (r *Resolver) ActivePIDsForExecutables(exeSpecs []string, followTree bool) map[uint32]string {
	_ = r.Refresh()
	baseSet := make(map[string]struct{}, len(exeSpecs))
	pathSet := make(map[string]struct{}, len(exeSpecs))
	for _, spec := range exeSpecs {
		s := strings.ToLower(strings.TrimSpace(spec))
		if s == "" {
			continue
		}
		if strings.ContainsAny(s, `\/`) {
			pathSet[filepath.Clean(s)] = struct{}{}
		}
		base := filepath.Base(s)
		if base != "" {
			baseSet[base] = struct{}{}
		}
	}

	r.mu.RLock()
	pids := make([]uint32, 0, len(r.byPID))
	for pid := range r.byPID {
		pids = append(pids, pid)
	}
	r.mu.RUnlock()

	matched := make(map[uint32]string)
	for _, pid := range pids {
		pinfo := r.ResolvePID(pid)
		if matchesProcessSpec(pinfo, baseSet, pathSet, followTree) {
			matched[pid] = pinfo.Name
		}
	}
	return matched
}

func matchesProcessSpec(pinfo ProcessInfo, baseSet, pathSet map[string]struct{}, followTree bool) bool {
	if pinfo.ExePath != "" {
		if _, ok := pathSet[filepath.Clean(strings.ToLower(pinfo.ExePath))]; ok {
			return true
		}
	}
	if _, ok := baseSet[strings.ToLower(pinfo.Name)]; ok {
		return true
	}
	if !followTree {
		return false
	}
	for _, ancPath := range pinfo.ChainPaths {
		if _, ok := pathSet[filepath.Clean(strings.ToLower(ancPath))]; ok {
			return true
		}
	}
	for _, anc := range pinfo.Chain {
		if _, ok := baseSet[strings.ToLower(anc)]; ok {
			return true
		}
	}
	return false
}

// ComputeInstallGroup derives a stable directory/package grouping key & friendly label
// so multi-process apps like Facebook.Muse (Muse.Root.exe + Muse.ChromeHost.exe) group together naturally.
func ComputeInstallGroup(exePath string) (groupKey, groupLabel string) {
	clean := filepath.Clean(strings.TrimSpace(exePath))
	if clean == "" || clean == "." {
		return "", ""
	}
	lower := strings.ToLower(clean)

	// Detect WindowsApps\<PackageFullName>\...
	const winAppsMarker = `\windowsapps\`
	if idx := strings.Index(lower, winAppsMarker); idx >= 0 {
		after := clean[idx+len(winAppsMarker):]
		parts := strings.Split(after, string(filepath.Separator))
		if len(parts) >= 2 && parts[0] != "" {
			pkgFolder := parts[0]
			groupKey = strings.ToLower(clean[:idx+len(winAppsMarker)] + pkgFolder)
			// Friendly package name before version underscore: "Facebook.Muse_7.19..." -> "Facebook.Muse"
			label := pkgFolder
			if u := strings.IndexByte(pkgFolder, '_'); u > 0 {
				label = pkgFolder[:u]
			}
			return groupKey, label
		}
	}

	dir := filepath.Dir(clean)
	dirLower := strings.ToLower(dir)
	// Avoid grouping everything dumped straight into C:\Windows or C:\Program Files root
	if strings.HasSuffix(dirLower, `:\windows`) ||
		strings.HasSuffix(dirLower, `:\program files`) ||
		strings.HasSuffix(dirLower, `:\program files (x86)`) {
		return dirLower + `\` + strings.ToLower(filepath.Base(clean)), filepath.Base(clean)
	}
	return dirLower, filepath.Base(dir)
}

// ListRunningApps returns deduplicated running executables (grouped by full ExePath when distinct,
// with real extracted PNG icons, parent process name, install-directory group key, and optional system/WebView2 processes).
func (r *Resolver) ListRunningApps(includeSystem bool) []RunningApp {
	_ = r.Refresh()

	r.mu.RLock()
	grouped := make(map[string]*RunningApp)
	for _, p := range r.byPID {
		if p.PID <= 4 || p.Name == "" {
			continue
		}
		lowerName := strings.ToLower(p.Name)
		lowerPath := strings.ToLower(strings.TrimSpace(p.ExePath))
		isSys := defaultNoiseProcs[lowerName] ||
			strings.HasPrefix(lowerPath, `c:\windows\system32`) ||
			strings.HasPrefix(lowerPath, `c:\windows\syswow64`)

		if isSys && !includeSystem {
			continue
		}
		// Always exclude FlowGate itself and its embedded mihomo binary
		if lowerName == "flowgate.exe" || lowerName == "flowgatedesktop.exe" || strings.HasPrefix(lowerName, "mihomo-v1.") {
			continue
		}

		// Key by normalized full ExePath (falling back to lowercase Name if path is unreadable)
		// so two distinct executables sharing the same filename at different paths stay distinguishable!
		dedupKey := lowerPath
		if dedupKey == "" {
			dedupKey = lowerName
		}

		parentName := ""
		if parent, ok := r.byPID[p.ParentPID]; ok && parent.PID > 4 {
			parentName = parent.Name
		}

		item, exists := grouped[dedupKey]
		if !exists {
			gKey, gLabel := ComputeInstallGroup(p.ExePath)
			title := strings.TrimSuffix(p.Name, filepath.Ext(p.Name))
			grouped[dedupKey] = &RunningApp{
				Name:         p.Name,
				DisplayTitle: title,
				ExePath:      p.ExePath,
				GroupKey:     gKey,
				GroupLabel:   gLabel,
				ProcessCount: 1,
				ParentName:   parentName,
				IsSystem:     isSys,
			}
		} else {
			item.ProcessCount++
			if item.ParentName == "" && parentName != "" {
				item.ParentName = parentName
			}
		}
	}
	r.mu.RUnlock()

	out := make([]RunningApp, 0, len(grouped))
	for _, v := range grouped {
		if v.ExePath != "" && r.iconCache != nil {
			v.IconDataURL = r.iconCache.GetOrExtract(v.ExePath)
		}
		out = append(out, *v)
	}
	if r.iconCache != nil {
		r.iconCache.Flush()
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsSystem != out[j].IsSystem {
			return !out[i].IsSystem
		}
		return strings.ToLower(out[i].DisplayTitle) < strings.ToLower(out[j].DisplayTitle)
	})
	return out
}
