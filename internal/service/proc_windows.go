//go:build windows

package service

import (
	"os/exec"
	"strconv"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

func sysAttr(cmd *exec.Cmd, uid, gid int, setUser bool) {}

var (
	jobOnce sync.Once
	jobObj  windows.Handle
)

// serviceJob lazily creates a job object whose KILL_ON_JOB_CLOSE flag terminates every
// assigned child when this process exits (including forced termination), preventing
// orphaned svnserve/httpd processes from holding their ports across restarts.
func serviceJob() windows.Handle {
	jobOnce.Do(func() {
		h, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return
		}
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			_ = windows.CloseHandle(h)
			return
		}
		jobObj = h
	})
	return jobObj
}

// attachProc assigns a freshly started child process to the service job object.
func attachProc(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	job := serviceJob()
	if job == 0 {
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_ = windows.AssignProcessToJobObject(job, h)
}

func terminate(cmd *exec.Cmd) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}
