//go:build unix

package main

import (
	"os/exec"
	"syscall"
	"time"
)

func configureHookCommandProcess(cmd *exec.Cmd, waitDelay time.Duration) func() {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
	cmd.WaitDelay = waitDelay
	killGroup := func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}
	cmd.Cancel = killGroup
	return func() {
		_ = killGroup()
	}
}
