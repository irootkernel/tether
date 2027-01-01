//go:build darwin

package daemon

import (
	"os"
	"os/exec"
	"syscall"
)

func configureDetachedCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func configureHiddenCmd(_ *exec.Cmd) {}

func acquireSleepPrevention() func() {
	return func() {}
}

func terminateDaemonPIDFallback(pid int) {
	_ = syscall.Kill(pid, syscall.SIGTERM)
}

func shutdownSignals() []os.Signal {
	return []os.Signal{syscall.SIGINT, syscall.SIGTERM}
}
