//go:build !windows

package proc

type ProcessInfo struct {
	PID          uint32   `json:"pid"`
	ParentPID    uint32   `json:"parentPid"`
	CreationTime uint64   `json:"creationTime"`
	Name         string   `json:"name"`
	ExePath      string   `json:"exePath"`
	Chain        []string `json:"chain,omitempty"`
	ChainPaths   []string `json:"chainPaths,omitempty"`
}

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

type Resolver struct{}

func NewResolver(cacheDir ...string) *Resolver                                      { return &Resolver{} }
func (r *Resolver) ExtractIcon(exePath string) string                               { return "" }
func (r *Resolver) Refresh() error                                                  { return nil }
func (r *Resolver) ResolvePID(pid uint32) ProcessInfo                               { return ProcessInfo{PID: pid} }
func (r *Resolver) ResolveLocalProxyClient(addr string, port uint16) ProcessInfo    { return ProcessInfo{} }
func (r *Resolver) ActivePIDsForExecutables(exes []string, tree bool) map[uint32]string {
	return map[uint32]string{}
}
func (r *Resolver) ListRunningApps(includeSystem bool) []RunningApp                 { return nil }
func ComputeInstallGroup(exePath string) (string, string)                           { return "", "" }
