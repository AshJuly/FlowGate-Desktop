//go:build windows

package tray

import (
	"sync/atomic"
	"testing"
	"time"
)

var procSendMessageTestW = modUser32.NewProc("SendMessageW")

func TestTrayWindowAndIconCreation(t *testing.T) {
	quitCalled := make(chan struct{}, 1)
	ctrl := New(t.TempDir(), "FlowGate Tray Test", Callbacks{
		OnQuit: func() {
			select {
			case quitCalled <- struct{}{}:
			default:
			}
		},
	})
	defer ctrl.Close()

	ctrl.mu.RLock()
	hwnd := ctrl.hwnd
	hIcon := ctrl.hIcon
	hIconOff := ctrl.hIconOff
	hIconOn := ctrl.hIconOn
	hIconError := ctrl.hIconError
	ctrl.mu.RUnlock()

	if hwnd == 0 {
		t.Fatal("expected non-zero Win32 tray HWND")
	}
	if hIcon == 0 || hIconOff == 0 || hIconOn == 0 || hIconError == 0 {
		t.Fatalf("expected all three state tray HICONs loaded, got cur=%v off=%v on=%v err=%v", hIcon, hIconOff, hIconOn, hIconError)
	}
	if hIcon != hIconOff {
		t.Fatalf("expected initial HICON to be off icon, got %v != %v", hIcon, hIconOff)
	}

	ctrl.UpdateState(StatusOn, true, "AI 地区优选", FormatTooltip(StatusOn, "新加坡 01", ""))
	ctrl.mu.RLock()
	if ctrl.nid.hIcon != hIconOn || ctrl.status != StatusOn {
		ctrl.mu.RUnlock()
		t.Fatalf("expected StatusOn to switch nid.hIcon to hIconOn")
	}
	ctrl.mu.RUnlock()

	ctrl.UpdateState(StatusError, true, "AI 地区优选", FormatTooltip(StatusError, "", "端口冲突"))
	ctrl.mu.RLock()
	if ctrl.nid.hIcon != hIconError || ctrl.status != StatusError {
		ctrl.mu.RUnlock()
		t.Fatalf("expected StatusError to switch nid.hIcon to hIconError")
	}
	ctrl.mu.RUnlock()

	ctrl.UpdateState(StatusOff, false, "AI 地区优选", FormatTooltip(StatusOff, "", ""))
	ctrl.mu.RLock()
	if ctrl.nid.hIcon != hIconOff || ctrl.status != StatusOff {
		ctrl.mu.RUnlock()
		t.Fatalf("expected StatusOff to switch nid.hIcon back to hIconOff")
	}
	ctrl.mu.RUnlock()

	// Send WM_COMMAND cmdQuit and verify callback fires
	_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmCommand, cmdQuit, 0)
	select {
	case <-quitCalled:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tray cmdQuit callback")
	}
}

func TestTrayEndSessionCallbacks(t *testing.T) {
	var endCalls atomic.Int32
	ctrl := New(t.TempDir(), "FlowGate EndSession Test", Callbacks{
		OnEndSession: func() {
			endCalls.Add(1)
		},
	})
	defer ctrl.Close()

	ctrl.mu.RLock()
	hwnd := ctrl.hwnd
	ctrl.mu.RUnlock()
	if hwnd == 0 {
		t.Fatal("expected non-zero Win32 tray HWND")
	}

	// WM_QUERYENDSESSION must immediately return TRUE (1)
	ret, _, _ := procSendMessageTestW.Call(uintptr(hwnd), wmQueryEndSession, 0, 0)
	if ret != 1 {
		t.Fatalf("expected WM_QUERYENDSESSION to return 1, got %d", ret)
	}

	// WM_ENDSESSION with wParam=0 (session end canceled) must NOT run cleanup
	_, _, _ = procSendMessageTestW.Call(uintptr(hwnd), wmEndSession, 0, 0)
	if endCalls.Load() != 0 {
		t.Fatalf("expected OnEndSession not to fire when wParam=0, got %d", endCalls.Load())
	}

	// WM_ENDSESSION with wParam=1 must invoke OnEndSession synchronously and fast
	start := time.Now()
	_, _, _ = procSendMessageTestW.Call(uintptr(hwnd), wmEndSession, 1, 0)
	elapsed := time.Since(start)
	if endCalls.Load() != 1 {
		t.Fatalf("expected OnEndSession to fire once on wParam=1, got %d", endCalls.Load())
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("WM_ENDSESSION handler took too long: %v", elapsed)
	}
}
