//go:build !windows

package api

import "os/exec"

func hideWindow(*exec.Cmd) {}
