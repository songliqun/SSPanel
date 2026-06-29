//go:build unix

package xray

import (
	"os/exec"
	"syscall"
)

func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func signal0(pid int) error {
	return syscall.Kill(pid, syscall.Signal(0))
}
