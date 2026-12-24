//go:build !windows

package workers

import (
	"os/exec"
	"syscall"
)

func stop(cmd *exec.Cmd) error { return cmd.Process.Signal(syscall.SIGTERM) }
func adopt(*exec.Cmd)          {}
