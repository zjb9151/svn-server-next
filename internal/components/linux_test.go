package components

import "testing"

func TestParseAptCandidate(t *testing.T) {
	out := `apache2:
  Installed: 2.4.71-1~deb12u1
  Candidate: 2.4.72-1~deb12u1
  Version table:
 *** 2.4.71-1~deb12u1 100
        100 /var/lib/dpkg/status
     2.4.72-1~deb12u1 500
        500 https://mirrors.ustc.edu.cn/debian-security bookworm-security/main amd64 Packages
`
	if got := parseAptCandidate(out); got != "2.4.72" {
		t.Fatalf("parseAptCandidate = %q, want 2.4.72", got)
	}
	if got := parseAptCandidate("apache2:\n  Installed: (none)\n  Candidate: (none)\n"); got != "" {
		t.Fatalf("parseAptCandidate none = %q, want empty", got)
	}
	if got := parseAptCandidate("subversion:\n  Candidate: 1:1.14.2-1build2\n"); got != "1.14.2" {
		t.Fatalf("parseAptCandidate epoch = %q, want 1.14.2", got)
	}
}

func TestParsePkgList(t *testing.T) {
	out := `httpd.x86_64       2.4.57-5.el9       baseos
httpd.x86_64       2.4.59-1.el9       appstream
httpd-tools.x86_64 2.4.59-1.el9       appstream
`
	if got := parsePkgList(out, "httpd"); got != "2.4.59" {
		t.Fatalf("parsePkgList = %q, want 2.4.59", got)
	}
}

func TestParseZypperInfo(t *testing.T) {
	out := `Information for package apache2:
-------------------------------
Repository     : Main Repository
Name           : apache2
Version        : 2.4.59-1.1
Arch           : x86_64
`
	if got := parseZypperInfo(out); got != "2.4.59" {
		t.Fatalf("parseZypperInfo = %q, want 2.4.59", got)
	}
}

func TestParseApkPolicy(t *testing.T) {
	out := `apache2 policy:
  2.4.59-r0:
    lib/apk/db/installed
  2.4.62-r1:
    http://dl-cdn.alpinelinux.org/alpine/v3.20/main
`
	if got := parseApkPolicy(out); got != "2.4.62" {
		t.Fatalf("parseApkPolicy = %q, want 2.4.62", got)
	}
}

func TestTailOutput(t *testing.T) {
	long := ""
	for i := 0; i < 40; i++ {
		long += "line of apt noise\n"
	}
	long += "E: Unable to locate package apache2"
	got := tailOutput(long)
	if len(got) > 4000 {
		t.Fatalf("tailOutput length %d, want <= 4000", len(got))
	}
	if !contains(got, "Unable to locate package") {
		t.Fatalf("tailOutput dropped the error line: %q", got)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestPkgToolCommands(t *testing.T) {
	apt := pkgTool{bin: "apt-get", family: "apt"}
	got := apt.installArgs("apache2", "libapache2-mod-svn")
	if len(got) != 9 || got[0] != "install" || got[1] != "-y" || got[len(got)-2] != "apache2" {
		t.Fatalf("apt installArgs = %v", got)
	}
	if names := apt.packageNames(Apache); len(names) != 2 || names[0] != "apache2" || names[1] != "libapache2-mod-svn" {
		t.Fatalf("apt packageNames(Apache) = %v", names)
	}
	dnf := pkgTool{bin: "dnf", family: "dnf"}
	if names := dnf.packageNames(Apache); len(names) != 2 || names[0] != "httpd" || names[1] != "mod_dav_svn" {
		t.Fatalf("dnf packageNames(Apache) = %v", names)
	}
	if names := dnf.packageNames(SVN); len(names) != 1 || names[0] != "subversion" {
		t.Fatalf("dnf packageNames(SVN) = %v", names)
	}
	zypper := pkgTool{bin: "zypper", family: "zypper"}
	if names := zypper.packageNames(Apache); len(names) != 2 || names[0] != "apache2" || names[1] != "subversion-server" {
		t.Fatalf("zypper packageNames(Apache) = %v", names)
	}
	apk := pkgTool{bin: "apk", family: "apk"}
	if names := apk.packageNames(Apache); len(names) != 2 || names[0] != "apache2" || names[1] != "mod_dav_svn" {
		t.Fatalf("apk packageNames(Apache) = %v", names)
	}
}

// The Apache executable (/usr/sbin/apache2 on Debian/Ubuntu, /usr/sbin/httpd on
// Fedora/RHEL 9) is shipped by a separate package; uninstalling only the meta package
// leaves the binary behind, which is exactly what the "卸载后仍检测到 Apache" failure
// was caused by.
func TestRemovePackageNamesIncludeBinaryPackage(t *testing.T) {
	has := func(names []string, want string) bool {
		for _, n := range names {
			if n == want {
				return true
			}
		}
		return false
	}
	apt := pkgTool{bin: "apt-get", family: "apt"}
	names := apt.removePackageNames(Apache)
	for _, want := range []string{"apache2", "libapache2-mod-svn", "apache2-bin"} {
		if !has(names, want) {
			t.Fatalf("apt removePackageNames(Apache) = %v, missing %q", names, want)
		}
	}
	dnf := pkgTool{bin: "dnf", family: "dnf"}
	names = dnf.removePackageNames(Apache)
	for _, want := range []string{"httpd", "mod_dav_svn"} {
		if !has(names, want) {
			t.Fatalf("dnf removePackageNames(Apache) = %v, missing %q", names, want)
		}
	}
	if names := dnf.removePackageNames(SVN); len(names) != 1 || names[0] != "subversion" {
		t.Fatalf("dnf removePackageNames(SVN) = %v", names)
	}
}
