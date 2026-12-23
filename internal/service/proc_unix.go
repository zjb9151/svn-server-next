//go:build !windows

package service

import (
	"os/exec"
	"syscall"
)

func sysAttr(cmd *exec.Cmd, uid, gid int, setUser bool) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
		// Kill the child when the server process dies (even on SIGKILL/crash) so a
		// stale svnserve/httpd never keeps holding its port after a restart.
		Pdeathsig: syscall.SIGTERM,
	}
	if setUser {
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	}
}

// attachProc is a no-op on Unix: Pdeathsig is already set in sysAttr before exec.
func attachProc(cmd *exec.Cmd) {}

func terminate(cmd *exec.Cmd) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}
