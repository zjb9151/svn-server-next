//go:build windows

package core

import (
	"os"
	"os/exec"
	"strings"
)

// createDirLink makes link a directory link pointing at dir. A junction is used because
// creating a symbolic link on Windows needs administrator rights or Developer Mode,
// while a junction works for any user and for local directories.
func createDirLink(dir, link string) error {
	if err := os.Symlink(dir, link); err == nil {
		return nil
	}
	out, err := exec.Command("cmd.exe", "/C", "mklink", "/J", link, dir).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return &linkError{msg: msg}
	}
	return nil
}

type linkError struct{ msg string }

func (e *linkError) Error() string { return e.msg }

// removeDirLink removes a directory link (junction) without touching its target.
func removeDirLink(link string) error {
	if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// isDirLink reports whether path is a directory link (junction or symlink). Go reports a
// junction through Lstat as a reparse point whose Readlink succeeds, so both are probed.
func isDirLink(path string) bool {
	st, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if st.IsDir() {
		return false
	}
	_, err = os.Readlink(path)
	return err == nil
}

// linkTarget returns the directory a link points at ("" when path is not a link).
func linkTarget(path string) string {
	if !isDirLink(path) {
		return ""
	}
	target, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	return target
}
