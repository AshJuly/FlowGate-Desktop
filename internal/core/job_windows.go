//go:build windows

package core

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const createNoWindow = 0x08000000

var (
	jobOnce   windows.Handle
	jobInitOK bool
)

func configureChildCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

// bindChildToKillOnCloseJob binds mihomo.exe to a Windows Job Object so it is guaranteed
// to exit automatically even if FlowGate.exe crashes or is terminated from Task Manager.
func bindChildToKillOnCloseJob(proc *os.Process) {
	if proc == nil || proc.Pid <= 0 {
		return
	}
	if !jobInitOK {
		h, err := windows.CreateJobObject(nil, nil)
		if err == nil && h != 0 {
			var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
			info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
			_, serr := windows.SetInformationJobObject(
				h,
				windows.JobObjectExtendedLimitInformation,
				uintptr(unsafe.Pointer(&info)),
				uint32(unsafe.Sizeof(info)),
			)
			if serr == nil {
				jobOnce = h
				jobInitOK = true
			} else {
				_ = windows.CloseHandle(h)
			}
		}
	}
	if !jobInitOK {
		return
	}
	pHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(proc.Pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(pHandle)
	_ = windows.AssignProcessToJobObject(jobOnce, pHandle)
}
