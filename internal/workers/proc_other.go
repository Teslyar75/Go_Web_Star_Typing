//go:build !windows && !linux

package workers

import "os/exec"

func prepare(*exec.Cmd) {}
