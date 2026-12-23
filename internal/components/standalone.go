package components

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/zjb9151/svn-server-next/internal/config"
)

// 独立安装（standalone）：把组件安装到用户指定的目录，不写 /usr、/etc，也不需要 root。
//
// 做法：向发行版软件源下载覆盖组件及其依赖的安装包（deb/rpm/apk），解包后按本程序
// 需要的布局重组到目标目录：
//
//	<target>/svnadmin, <target>/svnserve …  启动包装脚本（设置 LD_LIBRARY_PATH）
//	<target>/bin/svnadmin …                 真实的 ELF 可执行文件
//	<target>/lib/*.so*                      运行时共享库
//
// Apache 的布局为 <root>/bin/apache2（包装脚本）、<root>/libexec/apache2（真实程序）、
// <root>/modules/*.so、<root>/lib/*.so*、<root>/conf/mime.types。

// stagedFiles 是按用途归类后的安装包内容。
type stagedFiles struct {
	svnBins   map[string]string // 名称 -> 真实可执行文件
	apacheBin string            // apache2/httpd 真实可执行文件
	modules   map[string]string // mod_*.so 等模块
	libs      map[string]string // 共享库（普通文件）
	libLinks  map[string]string // 共享库符号链接：链接名 -> 链接路径
	mimeTypes string
}

// coreLibPrefixes are the C runtime libraries that must always come from the host: they are
// tied to the kernel and the dynamic loader, so bundling a copy (the package manager may
// list an upgrade for a different patch level) would break the bundled binaries.
var coreLibPrefixes = []string{"ld-linux", "ld64.so", "ld.so", "libc.so", "libc-", "libm.so", "libm-",
	"libdl.so", "libdl-", "libpthread", "librt.so", "libresolv", "libnss_", "libutil.so", "libanl"}

// isCoreLib reports whether the shared library must be provided by the host system.
func isCoreLib(name string) bool {
	for _, p := range coreLibPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// isSharedLibName reports whether name looks like a shared library file name.
func isSharedLibName(name string) bool {
	if !strings.Contains(name, ".so") {
		return false
	}
	return strings.HasSuffix(name, ".so") || strings.Contains(name, ".so.")
}

// hasExecBit reports whether the file is marked executable (packages keep the mode).
func hasExecBit(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode().Perm()&0o111 != 0
}

// isProgramDir reports whether dir holds program files (bin/sbin/libexec) rather than
// documentation or shell completions that happen to share a Subversion executable's name.
func isProgramDir(p string) bool {
	switch strings.ToLower(filepath.Base(filepath.Dir(p))) {
	case "bin", "sbin", "libexec":
		return true
	}
	return false
}

// looksExecutable reports whether p is a plausible program file: it either carries the
// executable bit (posix archives) or sits in a bin/sbin/libexec directory.
func looksExecutable(p string) bool {
	if hasExecBit(p) {
		return true
	}
	return isProgramDir(p) && isRegularFile(p)
}

// isELF reports whether p starts with the ELF magic number. Standalone Linux packages
// ship apache2/httpd as ELF binaries; shell scripts such as Debian's /etc/init.d/apache2
// carry the same base name and must not be mistaken for the server executable.
func isELF(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	if _, err := f.Read(magic[:]); err != nil {
		return false
	}
	return magic == [4]byte{0x7f, 'E', 'L', 'F'}
}

// scanStage walks the unpacked packages and classifies their content.
func scanStage(stage string) (*stagedFiles, error) {
	sf := &stagedFiles{
		svnBins:  map[string]string{},
		modules:  map[string]string{},
		libs:     map[string]string{},
		libLinks: map[string]string{},
	}
	err := filepath.WalkDir(stage, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		parent := strings.ToLower(filepath.Base(filepath.Dir(p)))
		// Debian/Ubuntu keep the modules in <root>/modules; Alpine and openSUSE package
		// them directly under .../lib/apache2 or .../lib64/apache2.
		isModule := parent == "modules" || parent == "apache2"
		isSymlink := d.Type()&os.ModeSymlink != 0
		switch {
		case name == "mime.types" && sf.mimeTypes == "":
			sf.mimeTypes = p
		case isModule && (strings.HasSuffix(name, ".so") || strings.Contains(name, ".so.")):
			// 符号链接指向真实模块：copyFile 会跟随链接复制内容，避免留下悬空链接。
			sf.modules[name] = p
		case !isModule && isSharedLibName(name):
			if isCoreLib(name) {
				return nil // 系统运行库始终由宿主提供
			}
			if isSymlink {
				sf.libLinks[name] = p
			} else {
				sf.libs[name] = p
			}
		case (name == "apache2" || name == "httpd") && !isSymlink && isProgramDir(p) && looksExecutable(p) && isELF(p):
			if sf.apacheBin == "" || (name == "apache2" && filepath.Base(sf.apacheBin) != "apache2") {
				sf.apacheBin = p
			}
		default:
			if !isProgramDir(p) {
				break
			}
			for _, b := range unixSVNBins {
				if name == b {
					sf.svnBins[name] = p
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sf, nil
}

// extractStage downloads and unpacks every package needed by the component.
func (m *Manager) extractStage(ctx context.Context, name, tmp string, progress func(int, string, string)) (string, error) {
	t, err := detectPkgTool()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	stage := filepath.Join(tmp, "stage")
	pkgDir := filepath.Join(tmp, "pkgs")
	progress(10, "download", "正在从软件源下载安装包...")
	files, logOut, err := m.fetchPackages(ctx, t, name, pkgDir)
	if err != nil {
		return "", fmt.Errorf("%v\n%s", err, tailOutput(logOut))
	}
	progress(55, "extract", fmt.Sprintf("正在解压 %d 个安装包...", len(files)))
	for i, f := range files {
		if err := m.extractPackage(ctx, f, filepath.Join(stage, fmt.Sprintf("p%d", i))); err != nil {
			return "", err
		}
	}
	return stage, nil
}

// writeWrapper writes the launcher script at path that executes exePath with
// LD_LIBRARY_PATH pointing at libDir. exePath and libDir are whole paths (usually under
// the same installation root as path); only the part relative to the script directory is
// embedded so the tree stays relocatable.
func writeWrapper(path, exePath, libDir string) error {
	scriptDir := filepath.Dir(path)
	exeRel, err := filepath.Rel(scriptDir, exePath)
	if err != nil {
		return err
	}
	libRel, err := filepath.Rel(scriptDir, libDir)
	if err != nil {
		return err
	}
	exeRel = filepath.ToSlash(exeRel)
	libRel = filepath.ToSlash(libRel)
	if err := os.MkdirAll(scriptDir, 0o755); err != nil {
		return err
	}
	script := fmt.Sprintf(`#!/bin/sh
# 由 svn-server-next 生成的启动包装脚本（在线安装），请勿手动修改。
SELF=$0
case "$SELF" in
  */*) ;;
  *) SELF=$(command -v "$SELF" 2>/dev/null || echo "$SELF") ;;
esac
BASE=$(cd "$(dirname "$SELF")" && pwd)
LIB=$(cd "$BASE/%s" 2>/dev/null && pwd)
if [ -n "$LIB" ]; then
  LD_LIBRARY_PATH="$LIB${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
  export LD_LIBRARY_PATH
fi
exec "$BASE/%s" "$@"
`, libRel, exeRel)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		return err
	}
	return os.Chmod(path, 0o755)
}

// installLibraries copies the shared libraries of the staged packages into libDir.
func installLibraries(sf *stagedFiles, libDir string) error {
	if len(sf.libs) == 0 && len(sf.libLinks) == 0 {
		return nil
	}
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		return err
	}
	for _, name := range sortedKeys(sf.libs) {
		if err := copyFile(sf.libs[name], filepath.Join(libDir, name)); err != nil {
			return err
		}
	}
	for _, name := range sortedKeys(sf.libLinks) {
		target, err := os.Readlink(sf.libLinks[name])
		if err != nil {
			continue
		}
		ref := filepath.Base(target)
		if _, err := os.Stat(filepath.Join(libDir, ref)); err != nil {
			// 链接目标可能以另一个文件名提供；缺失时跳过，避免留下悬空链接。
			if _, ok := sf.libs[name]; !ok {
				continue
			}
			if err := copyFile(sf.libLinks[name], filepath.Join(libDir, name)); err != nil {
				continue
			}
			continue
		}
		link := filepath.Join(libDir, name)
		_ = os.Remove(link)
		_ = os.Symlink(ref, link)
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// safeInstallDir returns a directory the online installer may write to. A configured
// system location (for example the Debian default /etc/apache2, or /usr/bin) is replaced by
// <data_dir>/runtime/<name>: the point of a standalone install is to leave system paths
// untouched, and writing into them would also need root.
func (m *Manager) safeInstallDir(name, dir string) string {
	if runtime.GOOS == "windows" {
		return dir
	}
	cfg := m.cfg.Get()
	fallback := filepath.Join(cfg.Storage.DataDir, "runtime", name)
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fallback
	}
	for _, sys := range []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/proc", "/run", "/sbin", "/sys", "/usr", "/var"} {
		if withinDir(abs, sys) {
			return fallback
		}
	}
	if samePath(abs, string(filepath.Separator)) {
		return fallback
	}
	return dir
}

// installSVNStandalone installs Subversion into target (no root, no system paths).
func (m *Manager) installSVNStandalone(target string) error {
	orig := target
	target = m.safeInstallDir("svn", target)
	if target != orig {
		slog.Warn("Subversion 目标目录位于系统路径，改为独立安装目录", "requested", orig, "target", target)
		m.progress(SVN, 5, "prepare", fmt.Sprintf("%s 属于系统目录，已改用 %s", orig, target))
	}
	tmp, err := os.MkdirTemp("", "svn-standalone-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	stage, err := m.extractStage(context.Background(), SVN, tmp, m.progresser(SVN))
	if err != nil {
		return err
	}
	sf, err := scanStage(stage)
	if err != nil {
		return err
	}
	if len(sf.svnBins) == 0 {
		return fmt.Errorf("安装包中未找到 svnadmin/svnserve 等可执行文件，请确认软件源中的 subversion 包可用")
	}
	m.progress(SVN, 70, "install", "正在安装 Subversion 到 "+target+"...")
	if err := os.MkdirAll(filepath.Join(target, "bin"), 0o755); err != nil {
		return err
	}
	for _, name := range sortedKeys(sf.svnBins) {
		dst := filepath.Join(target, "bin", name)
		if err := copyFile(sf.svnBins[name], dst); err != nil {
			return err
		}
		_ = os.Chmod(dst, 0o755)
	}
	if err := installLibraries(sf, filepath.Join(target, "lib")); err != nil {
		return err
	}
	m.progress(SVN, 85, "install", "正在生成启动脚本...")
	for _, name := range unixSVNBins {
		if _, ok := sf.svnBins[name]; !ok {
			continue
		}
		if err := writeWrapper(filepath.Join(target, name), filepath.Join(target, "bin", name), filepath.Join(target, "lib")); err != nil {
			return err
		}
	}
	m.progress(SVN, 95, "verify", "正在验证 Subversion...")
	v, err := LocalSVNVersion(target)
	if err != nil {
		return fmt.Errorf("安装后验证失败: %w", err)
	}
	if _, err := m.cfg.Update(func(c *config.Config) { c.SVN.BinDir = target }); err != nil {
		return err
	}
	slog.Info("Subversion 已安装到指定目录", "version", v, "dir", target)
	return nil
}

// installApacheStandalone installs Apache and its SVN modules into root.
func (m *Manager) installApacheStandalone(root string) error {
	orig := root
	root = m.safeInstallDir("apache", root)
	if root != orig {
		slog.Warn("Apache 目标目录位于系统路径，改为独立安装目录", "requested", orig, "target", root)
		m.progress(Apache, 5, "prepare", fmt.Sprintf("%s 属于系统目录，已改用 %s", orig, root))
	}
	tmp, err := os.MkdirTemp("", "apache-standalone-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	stage, err := m.extractStage(context.Background(), Apache, tmp, m.progresser(Apache))
	if err != nil {
		return err
	}
	sf, err := scanStage(stage)
	if err != nil {
		return err
	}
	if sf.apacheBin == "" {
		return fmt.Errorf("安装包中未找到 Apache 程序（apache2/httpd）")
	}
	if len(sf.modules) == 0 {
		return fmt.Errorf("安装包中未找到 Apache 模块（mod_dav_svn 等），请确认软件源中的 mod_dav_svn 包可用")
	}
	m.progress(Apache, 70, "install", "正在安装 Apache 到 "+root+"...")
	for _, d := range []string{"bin", "conf", "modules", "libexec"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			return err
		}
	}
	exe := "apache2"
	if filepath.Base(sf.apacheBin) == "httpd" {
		exe = "httpd"
	}
	real := filepath.Join(root, "libexec", exe)
	if err := copyFile(sf.apacheBin, real); err != nil {
		return err
	}
	_ = os.Chmod(real, 0o755)
	if err := writeWrapper(filepath.Join(root, "bin", exe), filepath.Join(root, "libexec", exe), filepath.Join(root, "lib")); err != nil {
		return err
	}
	for _, name := range sortedKeys(sf.modules) {
		if err := copyFile(sf.modules[name], filepath.Join(root, "modules", name)); err != nil {
			return err
		}
	}
	if err := installLibraries(sf, filepath.Join(root, "lib")); err != nil {
		return err
	}
	if sf.mimeTypes != "" {
		_ = copyFile(sf.mimeTypes, filepath.Join(root, "conf", "mime.types"))
	}
	m.progress(Apache, 90, "verify", "正在验证 Apache...")
	binary := filepath.Join(root, "bin", exe)
	v, err := LocalApacheVersion(binary)
	if err != nil {
		return fmt.Errorf("安装后验证失败: %w", err)
	}
	// 先按新布局解析模块并校验，确认可用后再写入配置，避免把不可用的路径保存下来。
	next := config.ResolveApache(config.ApacheConfig{
		Mode: "managed", HTTPPort: m.cfg.Get().Apache.HTTPPort, HTTPSPort: m.cfg.Get().Apache.HTTPSPort,
		LocationPath: m.cfg.Get().Apache.LocationPath, ServerRoot: root, Binary: binary,
	})
	if missing := config.ApacheMissingModules(next.Modules, real); len(missing) > 0 {
		return fmt.Errorf("Apache 已解包到 %s，但缺少模块: %s（请确认软件源提供 mod_dav_svn/libapache2-mod-svn 包）",
			root, strings.Join(missing, ", "))
	}
	if _, err := m.cfg.Update(func(c *config.Config) {
		c.Apache.ServerRoot = root
		c.Apache.Binary = binary
		c.Apache.Modules = next.Modules
		c.Apache = config.ResolveApache(c.Apache)
	}); err != nil {
		return err
	}
	slog.Info("Apache 已安装到指定目录", "version", v, "root", root, "binary", binary)
	return nil
}

// progresser adapts extractStage's callback to a component's progress reporting.
func (m *Manager) progresser(name string) func(int, string, string) {
	return func(pct int, phase, msg string) { m.progress(name, pct, phase, msg) }
}
