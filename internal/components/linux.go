package components

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// pkgTool identifies the system package manager used for online installation on Linux.
type pkgTool struct {
	bin    string
	family string // apt | dnf | yum | zypper | apk
}

// detectPkgTool returns the first available package manager on PATH.
func detectPkgTool() (pkgTool, error) {
	for _, t := range []pkgTool{
		{"apt-get", "apt"},
		{"dnf", "dnf"},
		{"yum", "yum"},
		{"zypper", "zypper"},
		{"apk", "apk"},
	} {
		if _, err := exec.LookPath(t.bin); err == nil {
			return t, nil
		}
	}
	return pkgTool{}, fmt.Errorf("未找到可用的系统包管理器（apt-get/dnf/yum/zypper/apk），请手动安装")
}

// installArgs builds the non-interactive install command for the package family.
func (t pkgTool) installArgs(pkgs ...string) []string {
	switch t.family {
	case "apt":
		// Keep existing conffiles so an update never blocks on a dpkg prompt.
		return append([]string{"install", "-y", "--no-install-recommends",
			"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"}, pkgs...)
	case "dnf", "yum":
		return append([]string{"install", "-y"}, pkgs...)
	case "zypper":
		return append([]string{"--non-interactive", "install"}, pkgs...)
	case "apk":
		return append([]string{"add", "--no-cache"}, pkgs...)
	}
	return nil
}

// removeArgs builds the non-interactive removal command for the package family.
func (t pkgTool) removeArgs(pkgs ...string) []string {
	if len(pkgs) == 0 {
		return nil
	}
	switch t.family {
	case "apt":
		return append([]string{"remove", "-y"}, pkgs...)
	case "dnf", "yum":
		return append([]string{"remove", "-y"}, pkgs...)
	case "zypper":
		return append([]string{"--non-interactive", "remove"}, pkgs...)
	case "apk":
		return append([]string{"del"}, pkgs...)
	}
	return nil
}

// packageNames maps a component to the packages that provide it on this family.
func (t pkgTool) packageNames(name string) []string {
	if name == SVN {
		return []string{"subversion"}
	}
	switch t.family {
	case "dnf", "yum":
		return []string{"httpd", "mod_dav_svn"}
	case "zypper":
		// openSUSE: /usr/sbin/httpd ships in apache2, the SVN modules in subversion-server.
		return []string{"apache2", "subversion-server"}
	case "apk":
		// Alpine: the Apache modules are packaged separately as mod_dav_svn.
		return []string{"apache2", "mod_dav_svn"}
	}
	return []string{"apache2", "libapache2-mod-svn"}
}

// removePackageNames lists the packages to remove for a component. For Apache this also
// includes the package that actually ships the httpd/apache2 executable: on Debian and
// Ubuntu it is apache2-bin (not apache2), so removing only the meta package would leave
// /usr/sbin/apache2 behind. dnf removes unneeded dependencies (httpd-core) on its own.
func (t pkgTool) removePackageNames(name string) []string {
	pkgs := append([]string{}, t.packageNames(name)...)
	if name == Apache && t.family == "apt" {
		pkgs = append(pkgs, "apache2-bin")
	}
	return pkgs
}

// lookupPackage is the single package whose candidate version represents a component.
func (t pkgTool) lookupPackage(name string) string {
	if name == SVN {
		return "subversion"
	}
	if t.family == "dnf" || t.family == "yum" {
		return "httpd"
	}
	return "apache2"
}

var (
	aptCandidateRe = regexp.MustCompile(`(?m)^\s*Candidate:\s*(\S+)`)
	zypperVerRe    = regexp.MustCompile(`(?m)^\s*Version\s*:\s*(\S+)`)
	apkVersionRe   = regexp.MustCompile(`^\s*(\d+(?:\.\d+)*)-r\d+:`)
)

// packageCandidate returns the version the system package manager would install for a
// component. On Linux the online installer drives the package manager, so this — not the
// upstream source tarball — is the version the user can actually install or update to.
func packageCandidate(ctx context.Context, t pkgTool, name string) string {
	pkg := t.lookupPackage(name)
	var out string
	switch t.family {
	case "apt":
		out, _ = runLocal(ctx, "apt-cache", "policy", pkg)
		return parseAptCandidate(out)
	case "dnf", "yum":
		out, _ = runLocal(ctx, t.bin, "-q", "list", "--available", pkg)
		return parsePkgList(out, pkg)
	case "zypper":
		out, _ = runLocal(ctx, t.bin, "--non-interactive", "info", pkg)
		return parseZypperInfo(out)
	case "apk":
		out, _ = runLocal(ctx, t.bin, "policy", pkg)
		return parseApkPolicy(out)
	}
	return ""
}

func parseAptCandidate(out string) string {
	m := aptCandidateRe.FindStringSubmatch(out)
	if m == nil || m[1] == "(none)" {
		return ""
	}
	return firstVersion(m[1])
}

// parsePkgList parses `dnf/yum -q list --available pkg` output and returns the highest version.
func parsePkgList(out, pkg string) string {
	best := ""
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		name := f[0]
		if i := strings.IndexAny(name, ".:"); i >= 0 {
			name = name[:i]
		}
		if name != pkg {
			continue
		}
		if v := firstVersion(f[1]); v != "" && (best == "" || compareVersions(v, best) > 0) {
			best = v
		}
	}
	return best
}

func parseZypperInfo(out string) string {
	if m := zypperVerRe.FindStringSubmatch(out); m != nil {
		return firstVersion(m[1])
	}
	return ""
}

func parseApkPolicy(out string) string {
	best := ""
	for _, line := range strings.Split(out, "\n") {
		if m := apkVersionRe.FindStringSubmatch(line); m != nil {
			if v := firstVersion(m[1]); v != "" && (best == "" || compareVersions(v, best) > 0) {
				best = v
			}
		}
	}
	return best
}

// runLocal runs a quick local command (package metadata query) with a timeout.
func runLocal(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	return string(out), err
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
