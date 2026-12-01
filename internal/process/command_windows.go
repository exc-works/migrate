//go:build windows

package process

import (
	"context"
	"os/exec"
	"strconv"
	"time"
)

// Configure arranges for cancellation to terminate the command and its children.
func Configure(cmd *exec.Cmd, waitDelay time.Duration) func() {
	cmd.WaitDelay = waitDelay
	killTree := func() error {
		if cmd.Process == nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), waitDelay)
		defer cancel()
		_ = exec.CommandContext(ctx, "taskkill", "-T", "-F", "-PID", strconv.Itoa(cmd.Process.Pid)).Run()
		_ = cmd.Process.Kill()
		return nil
	}
	cmd.Cancel = killTree
	return func() {
		_ = killTree()
	}
}
