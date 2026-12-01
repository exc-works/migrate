//go:build !unix && !windows

package process

import (
	"os/exec"
	"time"
)

// Configure arranges for cancellation to terminate the command and its children.
func Configure(cmd *exec.Cmd, waitDelay time.Duration) func() {
	cmd.WaitDelay = waitDelay
	return nil
}
