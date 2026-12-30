//go:build !windows

package divert

import (
	"errors"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
)

type Status struct {
	Elevated         bool   `json:"elevated"`
	DLLFound         bool   `json:"dllFound"`
	DriverDir        string `json:"driverDir"`
	Active           bool   `json:"active"`
	BlockedQUICCount uint64 `json:"blockedQuicCount"`
	TrackedSockets   int    `json:"trackedSockets"`
	Message          string `json:"message"`
}

type Engine struct{}

func NewEngine(store *config.Store, resolver *proc.Resolver) *Engine { return &Engine{} }
func IsElevated() bool                                               { return false }
func DriverDir() string                                              { return "." }
func (e *Engine) GetStatus() Status                                  { return Status{Message: "仅 Windows 支持 WinDivert"} }
func (e *Engine) Start() error                                       { return errors.New("unsupported platform") }
func (e *Engine) Stop()                                              {}
func RelaunchElevated() error                                        { return errors.New("unsupported platform") }
