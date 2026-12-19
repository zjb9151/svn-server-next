//go:build !windows

package service

import (
	"os/exec"
	"syscall"
)

func sysAttr(cmd *exec.Cmd, uid, gid int, setUser bool) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if setUser {
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	}
}

func terminate(cmd *exec.Cmd) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}
