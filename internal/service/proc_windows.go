//go:build windows

package service

import (
	"os/exec"
	"strconv"
)

func sysAttr(cmd *exec.Cmd, uid, gid int, setUser bool) {}

func terminate(cmd *exec.Cmd) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}
