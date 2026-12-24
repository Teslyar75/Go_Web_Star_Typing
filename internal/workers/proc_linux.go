package workers

import (
	"os/exec"
	"syscall"
)

// prepare: Ctrl+C получает только сервер, а если его убили — процессы Python уходят вместе с ним.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}
