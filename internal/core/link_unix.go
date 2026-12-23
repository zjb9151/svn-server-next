//go:build !windows

package core

import "os"

// createDirLink makes link a symbolic link pointing at dir.
func createDirLink(dir, link string) error {
	return os.Symlink(dir, link)
}

// removeDirLink removes a directory link without touching its target.
func removeDirLink(link string) error {
	err := os.Remove(link)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// isDirLink reports whether path is a directory link (symlink/junction).
func isDirLink(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}

// linkTarget returns the directory a link points at ("" when path is not a link).
func linkTarget(path string) string {
	target, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	return target
}
