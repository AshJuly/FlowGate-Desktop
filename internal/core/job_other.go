//go:build !windows

package core

import (
	"os"
	"os/exec"
)

func configureChildCmd(cmd *exec.Cmd)           {}
func bindChildToKillOnCloseJob(proc *os.Process) {}
