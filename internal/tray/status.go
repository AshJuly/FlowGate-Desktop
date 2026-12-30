package tray

import "strings"

// Status represents the three visual and operational states of the system tray icon.
type Status int

const (
	// StatusOff indicates split-tunneling is disabled (monochrome grey icon).
	StatusOff Status = iota
	// StatusOn indicates split-tunneling is running normally (color icon + green dot).
	StatusOn
	// StatusError indicates an active error such as port conflict or proxy override (color icon + yellow badge).
	StatusError
)

// Callbacks connects system tray menu actions back to the main FlowGate app.
type Callbacks struct {
	OnShow       func()
	OnToggle     func()
	OnSelectNode func(mode string)
	OnQuit       func()
	OnEndSession func()
}

// FormatTooltip formats the single-line hover tooltip for the Windows notification area icon.
func FormatTooltip(status Status, activeNode string, errReason string) string {
	clean := func(s string) string {
		s = strings.ReplaceAll(s, "\r", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		return strings.TrimSpace(s)
	}

	switch status {
	case StatusOn:
		node := clean(activeNode)
		if node != "" {
			return "FlowGate · 分流开启 · " + node
		}
		return "FlowGate · 分流开启"
	case StatusError:
		reason := clean(errReason)
		if reason != "" {
			return "FlowGate · 异常：" + reason
		}
		return "FlowGate · 异常：请检查运行状态"
	default:
		return "FlowGate · 分流关闭"
	}
}
