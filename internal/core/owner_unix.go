//go:build !windows

package core

import (
	"io/fs"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
)

// RunIDs resolves runtime.run_user / run_group. ok=false when not configured or not running as root.
func (a *App) RunIDs() (uid, gid int, ok bool) {
	rc := a.Cfg.Get().Runtime
	if rc.RunUser == "" || os.Geteuid() != 0 {
		return 0, 0, false
	}
	u, err := user.Lookup(rc.RunUser)
	if err != nil {
		slog.Warn("运行用户不存在", "user", rc.RunUser, "err", err)
		return 0, 0, false
	}
	uid, _ = strconv.Atoi(u.Uid)
	gid, _ = strconv.Atoi(u.Gid)
	if rc.RunGroup != "" {
		if g, err := user.LookupGroup(rc.RunGroup); err == nil {
			gid, _ = strconv.Atoi(g.Gid)
		}
	}
	return uid, gid, true
}

// Chown hands path (recursively when recursive) to the configured run user so svnserve/httpd can access it.
func (a *App) Chown(path string, recursive bool) {
	uid, gid, ok := a.RunIDs()
	if !ok {
		return
	}
	if !recursive {
		_ = os.Lchown(path, uid, gid)
		return
	}
	_ = filepath.WalkDir(path, func(p string, _ fs.DirEntry, err error) error {
		if err == nil {
			_ = os.Lchown(p, uid, gid)
		}
		return nil
	})
}
