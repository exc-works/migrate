//go:build unix

package process

import (
	"os/exec"
	"syscall"
	"time"
)

// Configure arranges for cancellation to terminate the command and its children.
func Configure(cmd *exec.Cmd, waitDelay time.Duration) func() {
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
