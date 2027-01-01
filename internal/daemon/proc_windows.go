//go:build windows

package daemon

import (
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	esContinuous     uintptr = 0x80000000
	esSystemRequired uintptr = 0x00000001
)

var procSetThreadExecutionState = kernel32DLL.NewProc("SetThreadExecutionState")

func configureDetachedCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
		HideWindow:    true,
	}
}

func configureHiddenCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true,
	}
}

func acquireSleepPrevention() func() {
	runtime.LockOSThread()
	_, _, _ = procSetThreadExecutionState.Call(esContinuous | esSystemRequired)
	var once sync.Once
	return func() {
		once.Do(func() {
			_, _, _ = procSetThreadExecutionState.Call(esContinuous)
			runtime.UnlockOSThread()
		})
	}
}

func terminateDaemonPIDFallback(pid int) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(h) }()
	_ = windows.TerminateProcess(h, 1)
}

func shutdownSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}
