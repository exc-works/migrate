//go:build !unix && !windows

package main

import (
	"os/exec"
	"time"
)

func configureHookCommandProcess(cmd *exec.Cmd, waitDelay time.Duration) func() {
	cmd.WaitDelay = waitDelay
	return nil
}
