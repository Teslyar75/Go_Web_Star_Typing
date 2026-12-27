package api

import (
	"os/exec"
	"syscall"
)

// hideWindow: у программы без консоли вспомогательный процесс не должен мигать чёрным окном.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
