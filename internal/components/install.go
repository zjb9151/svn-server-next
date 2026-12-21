package components

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zjb9151/svn-server-next/internal/config"
)

func extractZip(src, dst string) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("压缩包包含非法路径 %q", f.Name)
		}
		target := filepath.Join(dst, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if f.Mode()&0o111 != 0 {
			mode = 0o755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			rc.Close()
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			return err
		}
		out.Close()
		rc.Close()
	}
	return nil
}

func extractTarGz(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(hdr.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("压缩包包含非法路径 %q", hdr.Name)
		}
		target := filepath.Join(dst, name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode)
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			_ = os.Symlink(hdr.Linkname, target)
		}
	}
}

func copyFile(src, dst string) error {
	if s, err := os.Stat(src); err == nil {
		if d, err := os.Stat(dst); err == nil && os.SameFile(s, d) {
			return nil // source and destination are the same file
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if st, err := in.Stat(); err == nil && st.Mode()&0o111 != 0 {
		mode = 0o755
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyMatching copies files whose base name matches the filter from srcDir into dstDir.
func copyMatching(srcDir, dstDir string, match func(name string) bool) (int, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !match(e.Name()) {
			continue
		}
		if err := copyFile(filepath.Join(srcDir, e.Name()), filepath.Join(dstDir, e.Name())); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Windows installation ------------------------------------------------------

var winSVNExes = []string{"svn.exe", "svnadmin.exe", "svnlook.exe", "svnserve.exe", "svnsync.exe",
	"svnrdump.exe", "svnmucc.exe", "svnversion.exe", "svndumpfilter.exe"}

// modDavSVNDLLs are the Subversion runtime libraries mod_dav_svn needs next to httpd.exe.
var modDavSVNDLLs = []string{"libsvn_repos-1.dll", "libsvn_fs-1.dll", "libsvn_fs_fs-1.dll", "libsvn_fs_x-1.dll",
	"libsvn_fs_util-1.dll", "libsvn_delta-1.dll", "libsvn_subr-1.dll", "libsqlite3.dll", "z.dll", "vcruntime140.dll"}

func (m *Manager) installSVN(action string) error {
	if runtime.GOOS != "windows" {
		return m.installSVNUnix(action)
	}
	info := m.checker.RefreshOne(context.Background(), SVN)
	if info.Error != "" || info.URL == "" {
		msg := info.Error
		if msg == "" {
			msg = "未找到 Subversion 下载地址"
		}
		return fmt.Errorf("%s", msg)
	}
	tmp, err := os.MkdirTemp("", "svn-install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	m.progress(SVN, -1, "download", fmt.Sprintf("正在下载 Subversion %s (%s)...", info.Version, parseSize(info.Size)))
	zipPath := filepath.Join(tmp, "svn.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if err := m.checker.download(ctx, info.URL, zipPath, func(p int) {
		m.progress(SVN, p*70/100, "download", fmt.Sprintf("正在下载 Subversion %s (%d%%)", info.Version, p))
	}); err != nil {
		return err
	}
	m.progress(SVN, 70, "extract", "正在解压 Subversion...")
	extracted := filepath.Join(tmp, "svn")
	if err := extractZip(zipPath, extracted); err != nil {
		return fmt.Errorf("解压失败: %w", err)
	}
	m.progress(SVN, 85, "install", "正在安装 Subversion 到目标目录...")
	dst := m.SVNTargetDir()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	// The archive puts the executables and DLLs at its root; find the directory holding svnadmin.exe.
	src := extracted
	if _, err := os.Stat(filepath.Join(src, "svnadmin.exe")); err != nil {
		if found := findDirWithFile(extracted, "svnadmin.exe"); found != "" {
			src = found
		} else {
			return fmt.Errorf("压缩包中未找到 svnadmin.exe")
		}
	}
	// Copy executables.
	for _, e := range winSVNExes {
		if _, err := os.Stat(filepath.Join(src, e)); err == nil {
			if err := copyFile(filepath.Join(src, e), filepath.Join(dst, e)); err != nil {
				return err
			}
		}
	}
	// Copy Subversion libraries and their dependencies (skip debug symbols).
	if _, err := copyMatching(src, dst, func(n string) bool {
		return strings.HasSuffix(strings.ToLower(n), ".dll")
	}); err != nil {
		return err
	}
	if _, err := copyMatching(filepath.Join(src, "deps"), dst, func(n string) bool {
		return strings.HasSuffix(strings.ToLower(n), ".dll")
	}); err != nil && !os.IsNotExist(err) {
		return err
	}
	m.progress(SVN, 95, "verify", "正在验证 Subversion...")
	if v, err := LocalSVNVersion(dst); err != nil {
		return fmt.Errorf("安装后验证失败: %w", err)
	} else {
		slog.Info("Subversion 安装完成", "version", v, "dir", dst)
	}
	return nil
}

func findDirWithFile(root, name string) string {
	found := ""
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), name) {
			found = filepath.Dir(p)
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func (m *Manager) installApache(action string) error {
	if runtime.GOOS != "windows" {
		return m.installApacheUnix(action)
	}
	info := m.checker.RefreshOne(context.Background(), Apache)
	if info.Error != "" || info.URL == "" {
		msg := info.Error
		if msg == "" {
			msg = "未找到 Apache 下载地址"
		}
		return fmt.Errorf("%s", msg)
	}
	tmp, err := os.MkdirTemp("", "apache-install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	m.progress(Apache, -1, "download", fmt.Sprintf("正在下载 Apache %s...", info.Version))
	zipPath := filepath.Join(tmp, "httpd.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if err := m.checker.download(ctx, info.URL, zipPath, func(p int) {
		m.progress(Apache, p*60/100, "download", fmt.Sprintf("正在下载 Apache %s (%d%%)", info.Version, p))
	}); err != nil {
		return err
	}
	m.progress(Apache, 60, "extract", "正在解压 Apache...")
	extracted := filepath.Join(tmp, "httpd")
	if err := extractZip(zipPath, extracted); err != nil {
		return fmt.Errorf("解压失败: %w", err)
	}
	apSrc := extracted
	if _, err := os.Stat(filepath.Join(apSrc, "bin", "httpd.exe")); err != nil {
		if d := findDirWithFile(extracted, "httpd.exe"); d != "" {
			apSrc = filepath.Dir(d) // d is the bin directory, step up to the installation root
		}
	}
	if _, err := os.Stat(filepath.Join(apSrc, "bin", "httpd.exe")); err != nil {
		return fmt.Errorf("压缩包中未找到 httpd.exe")
	}
	dst := m.ApacheTargetRoot()
	m.progress(Apache, 70, "install", "正在安装 Apache 到目标目录...")
	if err := os.MkdirAll(filepath.Join(dst, "bin"), 0o755); err != nil {
		return err
	}
	// Copy the whole bin directory (httpd + its DLL dependencies).
	if _, err := copyMatching(filepath.Join(apSrc, "bin"), filepath.Join(dst, "bin"), func(n string) bool {
		return !strings.HasSuffix(strings.ToLower(n), ".pdb")
	}); err != nil {
		return err
	}
	// Copy modules and mime.types.
	if _, err := copyMatching(filepath.Join(apSrc, "modules"), filepath.Join(dst, "modules"), func(n string) bool {
		return strings.HasSuffix(strings.ToLower(n), ".so")
	}); err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Join(dst, "conf"), 0o755)
	if _, err := os.Stat(filepath.Join(apSrc, "conf", "mime.types")); err == nil {
		_ = copyFile(filepath.Join(apSrc, "conf", "mime.types"), filepath.Join(dst, "conf", "mime.types"))
	}
	// mod_dav_svn + the Subversion libraries it loads must sit next to httpd.exe.
	m.progress(Apache, 80, "install", "正在安装 mod_dav_svn 模块...")
	if err := m.installDavSvnModules(tmp, dst); err != nil {
		return err
	}
	m.progress(Apache, 95, "verify", "正在验证 Apache...")
	if v, err := LocalApacheVersion(filepath.Join(dst, "bin", "httpd.exe")); err != nil {
		return fmt.Errorf("安装后验证失败: %w", err)
	} else {
		slog.Info("Apache 安装完成", "version", v, "root", dst)
	}
	return nil
}

// moduleSourceDirs lists local directories that may already hold mod_dav_svn.so and
// the Subversion runtime DLLs (the configured Subversion dir, the Apache target root,
// and previously unpacked runtime folders under <data_dir>/runtime).
func (m *Manager) moduleSourceDirs(svnDir, apacheRoot string) []string {
	dirs := []string{}
	add := func(d string) {
		if d == "" {
			return
		}
		for _, x := range dirs {
			if x == d {
				return
			}
		}
		dirs = append(dirs, d)
	}
	add(svnDir)
	add(filepath.Join(apacheRoot, "modules"))
	add(filepath.Join(apacheRoot, "bin"))
	// Sibling directories of the configured Subversion dir.
	if svnDir != "" {
		parent := filepath.Dir(svnDir)
		add(filepath.Join(parent, "apache", "modules"))
		add(filepath.Join(parent, "apache", "bin"))
		add(filepath.Join(parent, "modules"))
	}
	// Previously unpacked runtime folders (data/runtime/<id>/{svn,apache}).
	cfg := m.cfg.Get()
	base := filepath.Join(cfg.Storage.DataDir, "runtime")
	if entries, err := os.ReadDir(base); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(base, e.Name())
			add(filepath.Join(dir, "apache", "modules"))
			add(filepath.Join(dir, "apache", "bin"))
			add(filepath.Join(dir, "svn"))
		}
	}
	return dirs
}

// installDavSvnModules copies mod_dav_svn.so/mod_authz_svn.so and the Subversion runtime DLLs
// into the Apache installation. It reuses local copies when present, otherwise downloads
// the Subversion archive to extract them.
func (m *Manager) installDavSvnModules(tmp, apacheRoot string) error {
	svnDir := m.SVNTargetDir()
	// have reports a usable (non-empty) file: a zero-byte leftover from an interrupted
	// earlier attempt must never be treated as a source for copying.
	have := func(dir, name string) bool {
		st, err := os.Stat(filepath.Join(dir, name))
		return err == nil && !st.IsDir() && st.Size() > 0
	}
	srcDirs := m.moduleSourceDirs(svnDir, apacheRoot)

	// Look for a local copy first: any directory holding mod_dav_svn.so + libsvn_repos-1.dll
	// can supply the modules, the libraries may live in a sibling bin directory.
	copyFrom := func(dir string) error {
		_ = os.MkdirAll(filepath.Join(apacheRoot, "modules"), 0o755)
		for _, mod := range []string{"mod_dav_svn.so", "mod_authz_svn.so"} {
			src := filepath.Join(dir, mod)
			dst := filepath.Join(apacheRoot, "modules", mod)
			if have(dir, mod) {
				if err := copyFile(src, dst); err != nil {
					return err
				}
			} else if _, err := os.Stat(dst); err == nil && !have(filepath.Dir(dst), mod) {
				_ = os.Remove(dst) // drop a zero-byte leftover so Apache does not load it
			}
		}
		for _, dll := range modDavSVNDLLs {
			for _, cand := range []string{dir, filepath.Join(dir, "bin"), filepath.Join(dir, "deps"), svnDir} {
				if have(cand, dll) {
					if err := copyFile(filepath.Join(cand, dll), filepath.Join(apacheRoot, "bin", dll)); err != nil {
						return err
					}
					break
				}
			}
		}
		return nil
	}
	modsOK := false
	for _, d := range srcDirs {
		if have(d, "mod_dav_svn.so") && have(d, "mod_authz_svn.so") {
			if err := copyFrom(d); err != nil {
				return err
			}
			modsOK = true
			break
		}
	}
	if modsOK {
		return nil
	}

	// No local modules found: download Subversion and extract them.
	info := m.checker.RefreshOne(context.Background(), SVN)
	if info.Error != "" || info.URL == "" {
		return fmt.Errorf("需要下载 Subversion 以获取 mod_dav_svn 模块: %s", info.Error)
	}
	zipPath := filepath.Join(tmp, "svn.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	m.progress(Apache, 80, "download", "正在下载 mod_dav_svn 模块...")
	if err := m.checker.download(ctx, info.URL, zipPath, nil); err != nil {
		return err
	}
	svnTmp := filepath.Join(tmp, "svn")
	if err := extractZip(zipPath, svnTmp); err != nil {
		return err
	}
	src := svnTmp
	if !have(src, "mod_dav_svn.so") {
		if d := findDirWithFile(svnTmp, "mod_dav_svn.so"); d != "" {
			src = d
		}
	}
	return copyFrom(src)
}

// Unix installation ---------------------------------------------------------

// pkgManager returns the available package manager command and its install arguments.
func pkgManager(pkgs ...string) (string, []string, error) {
	type pm struct {
		bin  string
		args []string
	}
	candidates := []pm{
		{"apt-get", append([]string{"install", "-y", "--no-install-recommends"}, pkgs...)},
		{"dnf", append([]string{"install", "-y"}, pkgs...)},
		{"yum", append([]string{"install", "-y"}, pkgs...)},
		{"zypper", append([]string{"--non-interactive", "install"}, pkgs...)},
		{"apk", append([]string{"add", "--no-cache"}, pkgs...)},
	}
	for _, c := range candidates {
		if p, err := exec.LookPath(c.bin); err == nil {
			return p, c.args, nil
		}
	}
	return "", nil, fmt.Errorf("未找到可用的系统包管理器（apt-get/dnf/yum/zypper/apk），请手动安装")
}

func runPackageInstall(pkgs ...string) (string, error) {
	bin, args, err := pkgManager(pkgs...)
	if err != nil {
		return "", err
	}
	if os.Geteuid() != 0 {
		if sudo, err := exec.LookPath("sudo"); err == nil {
			args = append([]string{"-n", bin}, args...)
			bin = sudo
		} else {
			return "", fmt.Errorf("需要 root 权限执行 %s %s", bin, strings.Join(args, " "))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (m *Manager) installSVNUnix(action string) error {
	m.progress(SVN, 10, "install", "正在通过系统包管理器安装 Subversion...")
	out, err := runPackageInstall("subversion")
	if err != nil {
		return fmt.Errorf("安装 Subversion 失败: %v\n%s", err, out)
	}
	// Persist the discovered bin directory when the user left it empty.
	m.progress(SVN, 80, "verify", "正在验证 Subversion...")
	if p, err := exec.LookPath("svnadmin"); err == nil {
		v, verr := LocalSVNVersion(filepath.Dir(p))
		if verr != nil {
			return verr
		}
		_, _ = m.cfg.Update(func(c *config.Config) {
			if strings.TrimSpace(c.SVN.BinDir) == "" {
				c.SVN.BinDir = filepath.Dir(p)
			}
		})
		slog.Info("Subversion 安装完成", "version", v, "dir", filepath.Dir(p))
		return nil
	}
	return fmt.Errorf("安装完成但未找到 svnadmin，请检查 PATH")
}

func (m *Manager) installApacheUnix(action string) error {
	m.progress(Apache, 10, "install", "正在通过系统包管理器安装 Apache 与 mod_dav_svn...")
	// Debian/Ubuntu use libapache2-mod-svn, RHEL family uses mod_dav_svn.
	pkgs := []string{"apache2", "libapache2-mod-svn"}
	if _, err := exec.LookPath("apt-get"); err != nil {
		pkgs = []string{"httpd", "mod_dav_svn"}
	}
	out, err := runPackageInstall(pkgs...)
	if err != nil {
		return fmt.Errorf("安装 Apache 失败: %v\n%s", err, out)
	}
	m.progress(Apache, 80, "verify", "正在验证 Apache...")
	binary := ""
	for _, c := range []string{"/usr/sbin/apache2", "/usr/sbin/httpd"} {
		if _, err := os.Stat(c); err == nil {
			binary = c
			break
		}
	}
	if binary == "" {
		if p, err := exec.LookPath("apache2"); err == nil {
			binary = p
		} else if p, err := exec.LookPath("httpd"); err == nil {
			binary = p
		}
	}
	if binary == "" {
		return fmt.Errorf("安装完成但未找到 Apache 程序")
	}
	v, verr := LocalApacheVersion(binary)
	if verr != nil {
		return verr
	}
	_, _ = m.cfg.Update(func(c *config.Config) {
		if strings.TrimSpace(c.Apache.Binary) == "" || c.Apache.Binary == "httpd" || c.Apache.Binary == "apache2" {
			c.Apache.Binary = binary
		}
		c.Apache = config.ResolveApache(c.Apache)
	})
	slog.Info("Apache 安装完成", "version", v, "binary", binary)
	return nil
}
