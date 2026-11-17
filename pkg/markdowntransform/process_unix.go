//go:build unix

package markdowntransform

import (
	"os/exec"
	"syscall"
)

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// processGroupKiller returns a func killing cmd and every descendant.
func processGroupKiller(cmd *exec.Cmd) func() {
	pgid := cmd.Process.Pid
	return func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) }
}
