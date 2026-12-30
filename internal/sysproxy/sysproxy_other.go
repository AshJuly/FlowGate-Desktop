//go:build !windows

package sysproxy

type Manager struct{}

func NewManager(runtimeDir string) *Manager                              { return &Manager{} }
func ReadCurrentProxy() (bool, string, error)                            { return false, "", nil }
func IsSystemDarkTheme() bool                                            { return false }
func DetectUpstreamCandidate(ownListenPort int) string                   { return "127.0.0.1:7890" }
func (m *Manager) RecoverOnStartup(cfgEnabled bool, port int) string     { return "" }
func (m *Manager) Enable(listenPort int) error                           { return nil }
func (m *Manager) Disable() error                                        { return nil }
func (m *Manager) RestoreForShutdown() error                             { return nil }
func (m *Manager) SetUserEnv(enabled bool, listenPort int) error         { return nil }
func (m *Manager) CheckExternalOverride(port int) (bool, string)         { return false, "" }
func SetAutoStart(enabled bool, exePath string) error                    { return nil }
