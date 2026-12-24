package workers

import (
	"log/slog"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Job Windows: закрылся сервер, как угодно, — система сама закроет его процессы Python.
var job = sync.OnceValue(func() windows.Handle {
	h, err := windows.CreateJobObject(nil, nil)
	if err == nil {
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		_, err = windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	}
	if err != nil {
		slog.Warn("job Windows не создан", "err", err)
		return 0
	}
	return h
})

func prepare(*exec.Cmd)        {}
func stop(cmd *exec.Cmd) error { return cmd.Process.Kill() }

func adopt(cmd *exec.Cmd) {
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	if j := job(); j != 0 {
		_ = windows.AssignProcessToJobObject(j, h)
	}
}
