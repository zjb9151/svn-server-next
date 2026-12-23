package components

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zjb9151/svn-server-next/internal/config"
)

// unixSVNBins are the Subversion executables shipped by the distribution packages.
var unixSVNBins = []string{"svn", "svnadmin", "svnlook", "svnserve", "svnsync", "svnrdump", "svnmucc", "svnversion", "svndumpfilter"}

// svnRuntimeDLLPrefixes match the Windows runtime libraries an online Subversion install
// drops next to the executables. Only these are removed from a shared directory, so an
// operator-supplied folder never loses unrelated DLLs.
var svnRuntimeDLLPrefixes = []string{"libsvn_", "libapr", "libserf", "libsqlite3", "libexpat", "libiconv", "libxml2", "libssl-", "libcrypto-", "vcruntime", "z.dll"}

// apacheTopDirs are the sub-directories of a standard Apache installation layout.
var apacheTopDirs = map[string]bool{
	"bin": true, "conf": true, "modules": true, "htdocs": true, "icons": true,
	"include": true, "lib": true, "libexec": true, "logs": true, "manual": true, "cgi-bin": true,
	"error": true, "build": true, "docs": true, "licenses": true, "support": true,
}

// svnStandaloneDirs are the sub-directories an independent (standalone) Subversion install
// creates next to its launcher scripts.
var svnStandaloneDirs = map[string]bool{"bin": true, "lib": true, "libexec": true, "share": true, "deps": true}

// uninstallPlan is the validated target of an uninstall, computed before any service is
// stopped so an impossible request fails fast with a clear message.
type uninstallPlan struct {
	dir    string // Subversion bin dir or Apache installation root
	binary string // Apache httpd/apache2 executable
	shared bool   // system/shared location: try the package manager, remove own files only
	whole  bool   // dedicated directory: delete the directory as a whole
}

// planUninstall validates that name is installed in a location this program manages and
// that its directory can be removed. On Linux a component found in a shared system
// directory (for example /usr/sbin, where the distribution packages install it) is
// uninstallable through the package manager; a component only found through PATH on
// Windows (for example TortoiseSVN's command line tools), or an unmanaged copy found on
// PATH in a non-system directory on Unix, is not ours to delete.
func (m *Manager) planUninstall(name string) (uninstallPlan, error) {
	var p uninstallPlan
	var err error
	cfgDir := "" // explicitly configured directory, if any
	switch name {
	case SVN:
		cfgDir = config.NormalizeSVNBinDir(m.cfg.Get().SVN.BinDir)
		p.dir = m.resolveSVNDir()
		if p.dir == "" || svnAdminPath(p.dir) == "" {
			return p, fmt.Errorf("未检测到可卸载的 Subversion（未找到 svnadmin），请先确认组件已安装或在系统设置中填写正确路径")
		}
	case Apache:
		if m.cfg.Get().Apache.Mode == "external" {
			return p, fmt.Errorf("Apache 当前为外部模式，不受本程序管理，无法卸载")
		}
		ac := config.ResolveApache(m.cfg.Get().Apache)
		cfgDir = ac.ServerRoot
		p.dir, p.binary = m.resolvedApache()
		if p.dir == "" {
			// Only an explicit executable path identifies an installation root; a bare
			// command name ("httpd") may resolve to an unrelated PATH binary.
			if !strings.ContainsAny(p.binary, `/\`) {
				return p, fmt.Errorf("未检测到由本程序安装或配置的 Apache，PATH 中的组件不受本程序管理，无法卸载")
			}
			p.dir = filepath.Dir(p.binary)
		}
		if findApacheExe(p.dir) == "" && !isRegularFile(p.binary) {
			return p, fmt.Errorf("路径 %s 下未找到 Apache 程序，无法卸载", p.dir)
		}
	default:
		return p, fmt.Errorf("未知组件: %s", name)
	}
	if p.shared, err = m.checkRemovable(p.dir); err != nil {
		return p, err
	}
	// On Unix a PATH fallback outside the system directories (for example a copy under
	// the operator's home directory) is not a package-managed install and not a
	// directory this program created: leave it alone.
	if runtime.GOOS != "windows" && !p.shared &&
		!(cfgDir != "" && samePath(cfgDir, p.dir)) && !m.isRuntimeDir(p.dir) {
		return p, fmt.Errorf("组件 %s 位于 %s，不是本程序安装或配置的目录，不受管理，无法在线卸载", name, p.dir)
	}
	// Remove the directory as a whole only when it is the default runtime dir or holds
	// nothing but this component's own files. A directory with other files only loses
	// our own files.
	switch name {
	case SVN:
		p.whole = !p.shared && (m.isRuntimeDir(p.dir) || svnDirDedicated(p.dir))
	case Apache:
		p.whole = !p.shared && (m.isRuntimeDir(p.dir) || apacheDirDedicated(p.dir))
	}
	return p, nil
}

// resolveSVNDir returns the directory the installed Subversion is actually read from:
// the configured bin dir when it holds svnadmin, else the directory found on PATH (the
// same fallback Status uses on Unix), else the configured/runtime dir. On Windows PATH
// copies (for example TortoiseSVN's command line tools) are never adopted: they are not
// this program's to remove.
func (m *Manager) resolveSVNDir() string {
	dir := config.NormalizeSVNBinDir(m.cfg.Get().SVN.BinDir)
	if runtime.GOOS == "windows" {
		if dir != "" {
			return dir
		}
		return m.SVNTargetDir()
	}
	if dir == "" {
		if p := svnAdminPath(""); p != "" {
			return filepath.Dir(p)
		}
		return m.SVNTargetDir()
	}
	if svnAdminPath(dir) != "" {
		return dir
	}
	if alt := config.FallbackSVNBinDir(dir); alt != "" && svnAdminPath(alt) != "" {
		return alt
	}
	return dir
}

// resolvedApache returns the Apache installation actually in use: the configured
// binary/root, or the system binary found on PATH when the configured paths are stale.
// It mirrors the fallback in Status so a component that is reported as installed is
// also offered for uninstall.
func (m *Manager) resolvedApache() (root, binary string) {
	ac := config.ResolveApache(m.cfg.Get().Apache)
	root, binary = ac.ServerRoot, ac.Binary
	if binary != "" && isRegularFile(binary) {
		return root, binary
	}
	if runtime.GOOS != "windows" {
		if alt := systemApacheBinary(); alt != "" {
			// The system binary's parent is a shared directory (for example /usr/bin
			// or /usr/sbin); ApacheRootFor would return /usr, which contains the
			// application's own executable and would be rejected by checkRemovable.
			return filepath.Dir(alt), alt
		}
	}
	return root, binary
}

// uninstallSVN removes the installed Subversion program files. Repository data and
// configuration are untouched. A system install (shared directory) is removed through
// the distribution package manager only: deleting files under /usr by hand would
// corrupt the package database and still leave the package recorded as installed.
func (m *Manager) uninstallSVN(p uninstallPlan) error {
	m.progress(SVN, 15, "uninstall", "正在卸载 Subversion...")
	if runtime.GOOS != "windows" && p.shared {
		m.progress(SVN, 40, "uninstall", "正在通过系统包管理器卸载 Subversion...")
		if err := removeUnixPackages(SVN); err != nil {
			return err
		}
	} else if svnAdminPath(p.dir) != "" {
		m.progress(SVN, 60, "uninstall", "正在删除 Subversion 程序文件...")
		if err := removeComponentDir(p.dir, p.whole, removeSVNFiles); err != nil {
			return err
		}
	}
	m.progress(SVN, 90, "verify", "正在校验卸载结果...")
	if found := svnAdminPath(p.dir); found != "" {
		return fmt.Errorf("卸载后仍检测到 Subversion: %s%s", found, sharedHint(p.shared))
	}
	slog.Info("Subversion 已卸载", "dir", p.dir, "shared", p.shared, "removed_dir", p.whole)
	return nil
}

// uninstallApache removes the installed Apache program files.
func (m *Manager) uninstallApache(p uninstallPlan) error {
	m.progress(Apache, 15, "uninstall", "正在卸载 Apache...")
	if runtime.GOOS != "windows" && p.shared {
		m.progress(Apache, 40, "uninstall", "正在通过系统包管理器卸载 Apache...")
		if err := removeUnixPackages(Apache); err != nil {
			return err
		}
	} else if p.dir != "" && findApacheExe(p.dir) != "" {
		m.progress(Apache, 60, "uninstall", "正在删除 Apache 程序文件...")
		if err := removeComponentDir(p.dir, p.whole, removeApacheFiles); err != nil {
			return err
		}
	}
	m.progress(Apache, 90, "verify", "正在校验卸载结果...")
	if v, err := LocalApacheVersion(p.binary); err == nil && v != "" {
		return fmt.Errorf("卸载后仍检测到 Apache %s (%s)%s", v, p.binary, sharedHint(p.shared))
	}
	if p.dir != "" {
		if b := findApacheExe(p.dir); b != "" {
			return fmt.Errorf("卸载后仍检测到 Apache 程序: %s%s", b, sharedHint(p.shared))
		}
	}
	slog.Info("Apache 已卸载", "binary", p.binary, "root", p.dir, "shared", p.shared, "removed_dir", p.whole)
	return nil
}

// sharedHint adds guidance when a component in a system directory survived an uninstall:
// the distribution package was not removed by the package manager (for example because
// the process lacks root/sudo rights), so the operator has to remove it manually.
func sharedHint(shared bool) string {
	if shared {
		return "（该组件由系统软件包提供，包管理器未能移除，请以 root 身份手动卸载对应软件包）"
	}
	return ""
}

// isRuntimeDir reports whether dir is one of the default runtime install directories
// (<data_dir>/runtime/...).
func (m *Manager) isRuntimeDir(dir string) bool {
	base := filepath.Join(m.cfg.Get().Storage.DataDir, "runtime")
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	return withinDir(abs, base) && !samePath(abs, filepath.Clean(base))
}

// svnDirDedicated reports whether dir contains only Subversion files (executables, launcher
// scripts, libraries and the bin/lib sub-directories an independent install creates), so
// removing the whole directory is safe.
func svnDirDedicated(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	if len(entries) == 0 {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			if !svnStandaloneDirs[strings.ToLower(e.Name())] {
				return false
			}
			continue
		}
		if !isSVNFileName(e.Name()) {
			return false
		}
	}
	return true
}

// apacheDirDedicated reports whether dir has the standard Apache installation layout and
// nothing unrelated at its top level, so removing the whole directory is safe.
func apacheDirDedicated(dir string) bool {
	if findApacheExe(dir) == "" {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		if e.IsDir() {
			if apacheTopDirs[name] {
				continue
			}
			return false
		}
		if !isApacheDoc(name) {
			return false
		}
	}
	return true
}

func isApacheDoc(name string) bool {
	for _, kw := range []string{"readme", "license", "notice", "changes", "about", "welcome"} {
		if strings.Contains(name, kw) {
			return true
		}
	}
	return false
}

// removeUnixPackages removes the distribution packages that provide a component from a
// system (shared) location. Unlike a standalone install, the files under /usr or /etc
// may not be deleted by hand: they belong to the package manager and deleting them would
// corrupt its database while the package stays recorded as installed. The error is
// returned to the caller so the UI shows why the uninstall could not be completed
// (most commonly: missing root/sudo rights or an unavailable package manager).
func removeUnixPackages(name string) error {
	t, err := detectPkgTool()
	if err != nil {
		return fmt.Errorf("组件位于系统目录，需通过系统包管理器卸载，但%v", err)
	}
	args := t.removeArgs(t.removePackageNames(name)...)
	if len(args) == 0 {
		return fmt.Errorf("不支持通过 %s 卸载组件", t.bin)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out, err := runPkgCmd(ctx, t.bin, args...)
	if err != nil {
		msg := strings.TrimSpace(tailOutput(out))
		if msg != "" {
			return fmt.Errorf("系统包管理器卸载失败（%s %s）: %v\n%s", t.bin, strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("系统包管理器卸载失败（%s %s）: %v", t.bin, strings.Join(args, " "), err)
	}
	slog.Info("已通过系统包管理器卸载组件", "component", name, "manager", t.bin)
	return nil
}

// removeComponentDir removes the component located in dir. A dedicated directory
// (whole=true) is deleted as a whole; any other directory only loses the component's own
// files, because it may hold unrelated files the operator put there.
func removeComponentDir(dir string, whole bool, filesOnly func(string) error) error {
	if whole {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("删除 %s 失败: %w", dir, err)
		}
		return nil
	}
	if err := filesOnly(dir); err != nil {
		return fmt.Errorf("删除 %s 中的组件文件失败: %w", dir, err)
	}
	return nil
}

// checkRemovable validates that dir may be deleted. It refuses the filesystem root and any
// directory that contains the application's data, configuration or executable. shared
// reports whether dir is a system/shared location where only the component's own files may
// be removed.
func (m *Manager) checkRemovable(dir string) (shared bool, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false, err
	}
	if samePath(abs, filepath.Dir(abs)) {
		return false, fmt.Errorf("拒绝删除根目录 %s", abs)
	}
	cfg := m.cfg.Get()
	for _, keep := range []string{cfg.Storage.DataDir, cfg.Storage.ReposDir, cfg.Storage.BackupDir, cfg.Storage.CertDir, cfg.Storage.SecretDir, filepath.Dir(m.cfg.Path())} {
		if strings.TrimSpace(keep) == "" {
			continue
		}
		// The component directory must never contain application data (or the config).
		if withinDir(keep, abs) {
			return false, fmt.Errorf("目录 %s 包含应用数据 %s，拒绝删除", abs, keep)
		}
	}
	if exe, err := os.Executable(); err == nil {
		exe = filepath.Clean(exe)
		if withinDir(exe, abs) {
			return false, fmt.Errorf("目录 %s 包含本程序，拒绝删除", abs)
		}
	}
	if runtime.GOOS == "windows" {
		for _, sys := range []string{os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramData")} {
			if sys != "" && withinDir(abs, sys) {
				return true, nil
			}
		}
		if up := os.Getenv("USERPROFILE"); up != "" && samePath(abs, up) {
			return true, nil
		}
		return false, nil
	}
	for _, sys := range []string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/boot", "/dev", "/proc", "/sys", "/run"} {
		if withinDir(abs, sys) {
			return true, nil
		}
	}
	for _, sys := range []string{"/opt", "/var", "/tmp", "/home", "/root", "/srv", "/mnt", "/media"} {
		if samePath(abs, sys) {
			return true, nil
		}
	}
	return false, nil
}

// removeSVNFiles deletes the Subversion executables (and on Windows the runtime DLLs copied
// next to them) from a directory without removing the directory itself. An install created
// by the standalone installer also keeps the real binaries under bin/ and the copied
// libraries under lib/; those two directories are only touched when that layout is present,
// so a shared directory with unrelated sub-directories is never damaged.
func removeSVNFiles(dir string) error {
	if err := removeMatching(dir, isSVNFileName); err != nil {
		return err
	}
	standalone := isRegularFile(filepath.Join(dir, "bin", exeName("svnadmin")))
	if !standalone {
		return nil
	}
	if err := removeMatching(filepath.Join(dir, "bin"), isSVNFileName); err != nil {
		return err
	}
	return removeAllEntries(filepath.Join(dir, "lib"))
}

// removeAllEntries deletes every file (and symlink) directly inside dir.
func removeAllEntries(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// removeMatching deletes the regular files in dir whose name satisfies match.
func removeMatching(dir string, match func(string) bool) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !match(e.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// isSVNFileName reports whether name is one of the Subversion executables or (on Windows)
// a runtime library shipped next to them.
func isSVNFileName(name string) bool {
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(name)
		for _, e := range winSVNExes {
			if lower == strings.ToLower(e) {
				return true
			}
		}
		return isSVNRuntimeDLL(lower)
	}
	for _, e := range unixSVNBins {
		if name == e {
			return true
		}
	}
	return false
}

func isSVNRuntimeDLL(lowerName string) bool {
	if !strings.HasSuffix(lowerName, ".dll") {
		return false
	}
	for _, p := range svnRuntimeDLLPrefixes {
		if strings.HasPrefix(lowerName, p) {
			return true
		}
	}
	return false
}

// removeApacheFiles deletes the Apache executables and the SVN modules copied into a shared
// directory without removing the directory itself. An independent install keeps the real
// binary in libexec/ and its libraries in lib/, both created by the installer.
func removeApacheFiles(dir string) error {
	targets := []string{
		filepath.Join(dir, exeName("httpd")),
		filepath.Join(dir, exeName("apache2")),
		filepath.Join(dir, "bin", exeName("httpd")),
		filepath.Join(dir, "bin", exeName("apache2")),
		filepath.Join(dir, "sbin", exeName("apache2")),
		filepath.Join(dir, "libexec", exeName("httpd")),
		filepath.Join(dir, "libexec", exeName("apache2")),
		filepath.Join(dir, "modules", "mod_dav_svn.so"),
		filepath.Join(dir, "modules", "mod_authz_svn.so"),
	}
	for _, t := range targets {
		if err := os.Remove(t); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	// A standalone install keeps the real binary in libexec/ and its libraries in lib/;
	// only clean those when that layout is present.
	if isRegularFile(filepath.Join(dir, "libexec", exeName("apache2"))) || isRegularFile(filepath.Join(dir, "libexec", exeName("httpd"))) {
		_ = os.Remove(filepath.Join(dir, "libexec", exeName("apache2")))
		_ = os.Remove(filepath.Join(dir, "libexec", exeName("httpd")))
		return removeAllEntries(filepath.Join(dir, "lib"))
	}
	return nil
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// withinDir reports whether p is dir itself or inside dir.
func withinDir(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// findApacheExe locates the httpd/apache2 executable inside an Apache installation root.
func findApacheExe(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	for _, p := range []string{
		filepath.Join(root, "bin", exeName("httpd")),
		filepath.Join(root, "bin", exeName("apache2")),
		filepath.Join(root, "sbin", exeName("apache2")),
		filepath.Join(root, exeName("httpd")),
		filepath.Join(root, exeName("apache2")),
	} {
		if isRegularFile(p) {
			return p
		}
	}
	return ""
}
