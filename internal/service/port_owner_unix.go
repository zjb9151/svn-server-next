//go:build !windows

package service

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// portListeners returns the PIDs of local processes that hold a listening TCP socket on
// port. It scans /proc and may return an empty slice when the process table is not
// readable (for example for processes owned by other users).
func portListeners(port int) []int {
	inodes := listenInodes(port)
	if len(inodes) == 0 {
		return nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	seen := map[int]bool{}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self || seen[pid] {
			continue
		}
		fdDir := filepath.Join("/proc", e.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			for inode := range inodes {
				if link == "socket:["+inode+"]" {
					seen[pid] = true
					pids = append(pids, pid)
					break
				}
			}
			if seen[pid] {
				break
			}
		}
	}
	return pids
}

// listenInodes returns the socket inodes of TCP sockets in LISTEN state on port.
func listenInodes(port int) map[string]struct{} {
	out := map[string]struct{}{}
	for _, file := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 10 || fields[3] != "0A" { // 0A = LISTEN
				continue
			}
			local := fields[1]
			i := strings.LastIndexByte(local, ':')
			if i < 0 {
				continue
			}
			p, err := strconv.ParseInt(local[i+1:], 16, 32)
			if err != nil || int(p) != port {
				continue
			}
			out[fields[9]] = struct{}{}
		}
		f.Close()
	}
	return out
}

// processName returns the short executable name of pid, or "" when unavailable.
func processName(pid int) string {
	if pid <= 0 {
		return ""
	}
	if b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm")); err == nil {
		if name := strings.TrimSpace(string(b)); name != "" {
			// A shebang launcher script (e.g. /opt/.../svn/svnserve) reports the
			// interpreter as comm until exec; check cmdline for the script name.
			if name != "sh" && name != "bash" && name != "dash" && name != "ash" {
				return name
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline")); err == nil {
		args := strings.Split(string(b), "\x00")
		if len(args) >= 2 && args[1] != "" {
			return filepath.Base(args[1])
		}
		if len(args) > 0 && args[0] != "" {
			return filepath.Base(args[0])
		}
	}
	return ""
}

// killPID terminates a process outside the supervised child list (for example a stale
// svnserve left behind by a previous run of this server). It targets the process group
// when possible so per-connection children holding the listening socket die as well.
func killPID(pid int) {
	if pid <= 0 || pid == os.Getpid() {
		return
	}
	// A supervised svnserve was started with Setpgid, so its PID is the group ID.
	group := syscall.Kill(-pid, syscall.SIGTERM) == nil
	if !group {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	if group {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
}
