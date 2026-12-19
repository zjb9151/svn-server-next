//go:build windows

package core

// RunIDs is not supported on Windows; services run as the current user.
func (a *App) RunIDs() (uid, gid int, ok bool) { return 0, 0, false }

// Chown is a no-op on Windows.
func (a *App) Chown(path string, recursive bool) {}
