package components

import (
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// 独立安装（standalone）使用的软件包下载与解包帮助函数。
//
// Linux 上的「把组件安装到指定目录」并不走系统软件源安装：程序先从软件源下载
// 覆盖该组件及其依赖的发行版安装包（deb/rpm/apk），再把它们解包到目标目录，
// 因此既不需要 root，也不会改动 /usr、/etc。

// runTool 运行一个本地辅助命令并返回合并后的输出（命令缺失时返回 exec.ErrNotFound）。
func runTool(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// runToolIn 在指定工作目录中运行本地辅助命令（apt-get download 会把包下载到当前目录）。
func runToolIn(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// runMaybeSudoIn 与 runMaybeSudo 相同，但在指定工作目录中运行。
func runMaybeSudoIn(ctx context.Context, dir, bin string, args ...string) (string, error) {
	out, err := runToolIn(ctx, dir, bin, args...)
	if err == nil || os.Geteuid() == 0 {
		return out, err
	}
	sudo, serr := exec.LookPath("sudo")
	if serr != nil {
		return out, err
	}
	out2, err2 := runToolIn(ctx, dir, sudo, append([]string{"-n", bin}, args...)...)
	if err2 == nil {
		return out2, nil
	}
	return strings.TrimSpace(out + "\n" + out2), err2
}

// runMaybeSudo 先以当前身份运行，失败后（非 root 时）再尝试非交互式 sudo。
// 软件源元数据与缓存目录通常属于 root，查询类命令也常常需要提权。
func runMaybeSudo(ctx context.Context, bin string, args ...string) (string, error) {
	out, err := runTool(ctx, bin, args...)
	if err == nil || os.Geteuid() == 0 {
		return out, err
	}
	sudo, serr := exec.LookPath("sudo")
	if serr != nil {
		return out, err
	}
	out2, err2 := runTool(ctx, sudo, append([]string{"-n", bin}, args...)...)
	if err2 == nil {
		return out2, nil
	}
	return strings.TrimSpace(out + "\n" + out2), err2
}

// hasTool 报告 PATH 中是否存在可执行命令。
func hasTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// collectPackages 返回 dir（含子目录）下所有可识别的安装包文件。
func collectPackages(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if isPackageFile(d.Name()) {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func isPackageFile(name string) bool {
	ln := strings.ToLower(name)
	return strings.HasSuffix(ln, ".deb") || strings.HasSuffix(ln, ".rpm") || strings.HasSuffix(ln, ".apk")
}

// fetchPackages 下载提供该组件的安装包（含依赖）到 dir，返回包文件列表与命令日志。
func (m *Manager) fetchPackages(ctx context.Context, t pkgTool, name, dir string) ([]string, string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", err
	}
	pkgs := t.packageNames(name)
	// Debian/Ubuntu 把 Apache 的模块（mpm_event、authz_core、dav …）放在 apache2-bin 里：
	// 独立安装需要这些模块文件，因此显式请求该包，无论主机是否已装过。
	if t.family == "apt" && name == Apache {
		pkgs = append(pkgs, "apache2-bin")
	}
	var log strings.Builder
	var err error
	switch t.family {
	case "apt":
		err = m.aptFetch(ctx, t, pkgs, dir, &log)
	case "dnf", "yum":
		err = m.dnfFetch(ctx, t, pkgs, dir, &log)
	case "zypper":
		err = m.zypperFetch(ctx, t, pkgs, dir, &log)
	case "apk":
		err = m.apkFetch(ctx, pkgs, dir, &log)
	default:
		err = fmt.Errorf("不支持的包管理器: %s", t.family)
	}
	if err != nil {
		return nil, log.String(), err
	}
	files, ferr := collectPackages(dir)
	if ferr != nil {
		return nil, log.String(), ferr
	}
	if len(files) == 0 {
		return nil, log.String(), fmt.Errorf("软件源未提供 %s 的安装包", strings.Join(pkgs, " "))
	}
	return files, log.String(), nil
}

var aptURIsRe = regexp.MustCompile(`'([^']+?\.deb)'`)

// aptFetch 通过 apt-get --print-uris 取得安装包及其依赖的下载地址，再用内置 HTTP 客户端
// 下载（该命令只做依赖解析，不写入系统）。先带 --reinstall，使已安装的依赖也能列出下载
// 地址，从而把整套运行库收进目标目录；C 运行库仍由宿主提供（见 isCoreLib）。
func (m *Manager) aptFetch(ctx context.Context, t pkgTool, pkgs []string, dir string, log *strings.Builder) error {
	resolve := func() [][]string {
		for _, extra := range [][]string{
			{"install", "--print-uris", "--reinstall", "-y", "--no-install-recommends"},
			{"install", "--print-uris", "-y", "--no-install-recommends"},
		} {
			args := append(append([]string{}, extra...), pkgs...)
			out, _ := runMaybeSudo(ctx, t.bin, args...)
			log.WriteString("\n== " + t.bin + " " + strings.Join(args, " ") + " ==\n" + out + "\n")
			if m := aptURIsRe.FindAllStringSubmatch(out, -1); len(m) > 0 {
				return m
			}
		}
		return nil
	}
	urls := resolve()
	if len(urls) == 0 {
		// 索引可能尚未刷新（镜像轮换后旧索引会返回 404）：刷新后重试。
		if err := updatePackageIndex(ctx, t, log); err == nil {
			urls = resolve()
		}
	}
	if len(urls) == 0 {
		// 组件已是最新（无新包可下载）：只取该包本身用于解包，运行库由系统提供。
		args := append([]string{"download"}, pkgs...)
		out, derr := runMaybeSudoIn(ctx, dir, t.bin, args...)
		log.WriteString("\n== " + t.bin + " " + strings.Join(args, " ") + " ==\n" + out + "\n")
		if files, _ := collectPackages(dir); len(files) > 0 {
			return nil
		}
		return fmt.Errorf("软件源未提供 %s 的安装包，请先在系统上执行 %s update 并确认已启用 main/updates 源（%v）",
			strings.Join(pkgs, " "), t.bin, derr)
	}
	for _, match := range urls {
		u := match[1]
		dst := filepath.Join(dir, filepath.Base(u))
		if st, serr := os.Stat(dst); serr == nil && st.Size() > 0 {
			continue
		}
		if strings.HasPrefix(u, "file:") {
			// 本地缓存中的安装包（/var/cache/apt/archives）直接复制。
			if err := copyFile(strings.TrimPrefix(u, "file:"), dst); err != nil {
				return fmt.Errorf("复制本地安装包失败: %w", err)
			}
			continue
		}
		if err := m.checker.download(ctx, u, dst, nil); err != nil {
			return fmt.Errorf("下载 %s 失败: %w", filepath.Base(u), err)
		}
	}
	return nil
}

// dnfFetch 用 dnf/yum 的 download 插件（或 --downloadonly）取得安装包及依赖。
func (m *Manager) dnfFetch(ctx context.Context, t pkgTool, pkgs []string, dir string, log *strings.Builder) error {
	attempts := [][]string{
		append([]string{"download", "--resolve", "--destdir", dir}, pkgs...),
		append([]string{"install", "--downloadonly", "--destdir", dir, "-y"}, pkgs...),
	}
	var lastErr error
	for _, args := range attempts {
		out, err := runMaybeSudo(ctx, t.bin, args...)
		log.WriteString("\n== " + t.bin + " " + strings.Join(args, " ") + " ==\n" + out + "\n")
		if files, _ := collectPackages(dir); len(files) > 0 {
			return nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return fmt.Errorf("%s 下载安装包失败: %v", t.bin, lastErr)
	}
	return fmt.Errorf("%s 未下载到 %s 的安装包", t.bin, strings.Join(pkgs, " "))
}

// zypperFetch 用 zypper download 把安装包及其依赖下载到私有缓存目录。
func (m *Manager) zypperFetch(ctx context.Context, t pkgTool, pkgs []string, dir string, log *strings.Builder) error {
	args := append([]string{"--non-interactive", "--pkg-cache-dir", dir, "download", "--recursive"}, pkgs...)
	out, err := runMaybeSudo(ctx, t.bin, args...)
	log.WriteString("\n== " + t.bin + " " + strings.Join(args, " ") + " ==\n" + out + "\n")
	if files, _ := collectPackages(dir); len(files) > 0 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s 下载安装包失败: %v", t.bin, err)
	}
	return fmt.Errorf("%s 未下载到 %s 的安装包", t.bin, strings.Join(pkgs, " "))
}

// apkFetch 用 apk fetch 下载安装包及其依赖。
func (m *Manager) apkFetch(ctx context.Context, pkgs []string, dir string, log *strings.Builder) error {
	args := append([]string{"fetch", "--recursive", "--output", dir}, pkgs...)
	out, err := runMaybeSudo(ctx, "apk", args...)
	log.WriteString("\n== apk " + strings.Join(args, " ") + " ==\n" + out + "\n")
	if files, _ := collectPackages(dir); len(files) > 0 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("apk 下载安装包失败: %v", err)
	}
	return fmt.Errorf("apk 未下载到 %s 的安装包", strings.Join(pkgs, " "))
}

// extractPackage 把安装包内容按 FHS 路径解包到 dir。
func (m *Manager) extractPackage(ctx context.Context, file, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	switch ln := strings.ToLower(file); {
	case strings.HasSuffix(ln, ".deb"):
		return extractDeb(ctx, file, dir)
	case strings.HasSuffix(ln, ".rpm"):
		return extractRPM(ctx, file, dir)
	case strings.HasSuffix(ln, ".apk"):
		return extractAPK(file, dir)
	default:
		return fmt.Errorf("不支持的安装包格式: %s", filepath.Base(file))
	}
}

func extractDeb(ctx context.Context, file, dir string) error {
	for _, tool := range [][]string{
		{"dpkg-deb", "-x", file, dir},
		{"dpkg", "--extract", file, dir},
	} {
		if !hasTool(tool[0]) {
			continue
		}
		if out, err := runTool(ctx, tool[0], tool[1:]...); err != nil {
			return fmt.Errorf("解压 %s 失败: %v\n%s", filepath.Base(file), err, tailOutput(out))
		}
		return nil
	}
	return fmt.Errorf("当前系统缺少 dpkg-deb/dpkg，无法解压 %s", filepath.Base(file))
}

func extractRPM(ctx context.Context, file, dir string) error {
	// rpm2archive 属于 rpm 包管理自身，兼容性最好：它生成 tar.gz，可交给 tar 解包。
	if hasTool("rpm2archive") {
		_, err := runTool(ctx, "rpm2archive", file)
		tgz := file + ".tgz"
		if st, serr := os.Stat(tgz); serr == nil && st.Size() > 0 {
			defer os.Remove(tgz)
			if tout, terr := runTool(ctx, "tar", "-xzf", tgz, "-C", dir, "--no-same-owner", "--no-same-permissions"); terr != nil {
				return fmt.Errorf("解压 %s 失败: %v\n%s", filepath.Base(file), terr, tailOutput(tout))
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("解压 %s 失败: %v", filepath.Base(file), err)
		}
	}
	if hasTool("rpm2cpio") && hasTool("cpio") {
		cmd := exec.CommandContext(ctx, "sh", "-c", `rpm2cpio "$0" | cpio -idmu --quiet`, file)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("解压 %s 失败: %v\n%s", filepath.Base(file), err, tailOutput(string(out)))
		}
		return nil
	}
	return fmt.Errorf("当前系统缺少 rpm2archive 或 rpm2cpio+cpio，无法解压 %s", filepath.Base(file))
}

// extractAPK 解包 Alpine 的 .apk：它是多段 gzip 流拼接的 tar（先签名，后文件）。
func extractAPK(file, dir string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	// 必须是 bufio.Reader：gzip 在同一缓冲上连续读取多段成员时不会越过成员边界。
	br := bufio.NewReaderSize(f, 1<<20)
	for {
		gz, gerr := gzip.NewReader(br)
		if gerr == io.EOF {
			return nil
		}
		if gerr != nil {
			return fmt.Errorf("解压 %s 失败（可能是不受支持的 apk 包格式）: %w", filepath.Base(file), gerr)
		}
		gz.Multistream(false)
		terr := extractTarStream(gz, dir)
		gz.Close()
		if terr != nil {
			return terr
		}
		if _, perr := br.Peek(1); perr != nil {
			return nil
		}
	}
}
