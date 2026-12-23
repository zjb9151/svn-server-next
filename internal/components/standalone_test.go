package components

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// elfStub is the 4-byte ELF magic plus padding: enough for isELF's header probe.
var elfStub = append([]byte{0x7f, 'E', 'L', 'F'}, make([]byte, 60)...)

// makeAPK builds a two-member apk (signature blob + payload), matching the format
// `apk fetch` produces.
func makeAPK(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	writeMember := func(name string, body []byte, mode int64) {
		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		if name != "" {
			if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(body); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// first member: signature placeholder (no entries)
	writeMember("", nil, 0)
	for name, body := range files {
		writeMember(name, []byte(body), 0o755)
	}
}

func TestExtractAPKReadsAllMembers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("apk extraction targets Linux hosts")
	}
	dir := t.TempDir()
	pkg := filepath.Join(dir, "subversion.apk")
	makeAPK(t, pkg, map[string]string{
		"usr/bin/svnadmin":       "admin",
		"usr/lib/libsvn_subr.so": "lib",
	})
	dst := filepath.Join(dir, "out")
	if err := extractAPK(pkg, dst); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"usr/bin/svnadmin", "usr/lib/libsvn_subr.so"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("%s missing after extract: %v", rel, err)
		}
	}
}

func TestScanStageClassifiesContent(t *testing.T) {
	stage := t.TempDir()
	write(t, filepath.Join(stage, "usr", "bin", "svnadmin"), []byte("x"))
	write(t, filepath.Join(stage, "usr", "bin", "svnserve"), []byte("x"))
	write(t, filepath.Join(stage, "usr", "lib", "x86_64-linux-gnu", "libsvn_subr-1.so.0.0.0"), []byte("x"))
	write(t, filepath.Join(stage, "usr", "lib", "apache2", "modules", "mod_dav_svn.so"), []byte("x"))
	write(t, filepath.Join(stage, "etc", "apache2", "mime.types"), []byte("text/plain txt"))
	exe := filepath.Join(stage, "usr", "sbin", "apache2")
	write(t, exe, elfStub)
	if err := os.Chmod(exe, 0o755); err != nil {
		t.Fatal(err)
	}

	sf, err := scanStage(stage)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sf.svnBins["svnadmin"]; !ok {
		t.Fatal("svnadmin not classified")
	}
	if _, ok := sf.svnBins["svnserve"]; !ok {
		t.Fatal("svnserve not classified")
	}
	if _, ok := sf.libs["libsvn_subr-1.so.0.0.0"]; !ok {
		t.Fatal("shared library not classified")
	}
	if _, ok := sf.modules["mod_dav_svn.so"]; !ok {
		t.Fatal("apache module not classified")
	}
	if sf.apacheBin != exe {
		t.Fatalf("apache binary = %q want %q", sf.apacheBin, exe)
	}
	if sf.mimeTypes == "" {
		t.Fatal("mime.types not classified")
	}
}

// Debian ships an executable /etc/init.d/apache2 shell script next to the ELF
// /usr/sbin/apache2; the script must not be adopted as the server executable.
func TestScanStageIgnoresApacheInitScript(t *testing.T) {
	stage := t.TempDir()
	elf := filepath.Join(stage, "usr", "sbin", "apache2")
	write(t, elf, elfStub)
	if err := os.Chmod(elf, 0o755); err != nil {
		t.Fatal(err)
	}
	initScript := filepath.Join(stage, "etc", "init.d", "apache2")
	write(t, initScript, []byte("#!/bin/sh\nexit 0\n"))
	if err := os.Chmod(initScript, 0o755); err != nil {
		t.Fatal(err)
	}

	sf, err := scanStage(stage)
	if err != nil {
		t.Fatal(err)
	}
	if sf.apacheBin != elf {
		t.Fatalf("apacheBin = %q want ELF %q (not the init script)", sf.apacheBin, elf)
	}
}

// Debian's /etc/init.d/apache2 must not be adopted even if no ELF is unpacked at all.
func TestScanStageRejectsScriptOnlyApache(t *testing.T) {
	stage := t.TempDir()
	initScript := filepath.Join(stage, "etc", "init.d", "apache2")
	write(t, initScript, []byte("#!/bin/sh\nexit 0\n"))
	if err := os.Chmod(initScript, 0o755); err != nil {
		t.Fatal(err)
	}
	sf, err := scanStage(stage)
	if err != nil {
		t.Fatal(err)
	}
	if sf.apacheBin != "" {
		t.Fatalf("script %q was adopted as apache binary", sf.apacheBin)
	}
}

func TestWriteWrapperLaunchesRealBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("launcher script is a POSIX shell script")
	}
	dir := t.TempDir()
	real := filepath.Join(dir, "bin", "svnadmin")
	write(t, real, []byte("#!/bin/sh\necho from-real\n"))
	if err := os.Chmod(real, 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "svnadmin")
	if err := writeWrapper(wrapper, real, filepath.Join(dir, "lib")); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("wrapper is not executable: %v", st.Mode())
	}
	data, err := os.ReadFile(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || string(data[:2]) != "#!" {
		t.Fatalf("wrapper is missing a shebang: %q", data)
	}
	out, err := exec.Command(wrapper).Output()
	if err != nil {
		t.Fatalf("wrapper failed: %v (%s)", err, out)
	}
	if strings.TrimSpace(string(out)) != "from-real" {
		t.Fatalf("wrapper output = %q, want from-real", out)
	}
}

// The Apache launcher lives in <root>/bin while the real binary is in <root>/libexec and
// the libraries in <root>/lib. The wrapper must resolve those relative to itself; when it
// looked for <root>/bin/libexec/apache2 the shell reported exit status 127 ("not found").
func TestWriteWrapperApacheLayoutUsesSiblingDirs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("launcher script is a POSIX shell script")
	}
	root := t.TempDir()
	real := filepath.Join(root, "libexec", "apache2")
	write(t, real, []byte("#!/bin/sh\necho \"ld=$LD_LIBRARY_PATH\"\n"))
	if err := os.Chmod(real, 0o755); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(root, "lib")
	write(t, filepath.Join(lib, "libapr-1.so.0"), []byte("x"))
	wrapper := filepath.Join(root, "bin", "apache2")
	if err := writeWrapper(wrapper, real, lib); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "../libexec/apache2") {
		t.Fatalf("wrapper does not point at ../libexec/apache2:\n%s", data)
	}
	out, err := exec.Command(wrapper).Output()
	if err != nil {
		t.Fatalf("wrapper failed: %v (%s)", err, out)
	}
	got := strings.TrimSpace(string(out))
	want := "ld=" + lib
	if got != want {
		t.Fatalf("wrapper env = %q, want %q", got, want)
	}
}

func TestSafeInstallDirRedirectsSystemPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("system path prefixes are POSIX only")
	}
	m := newTestManager(t, t.TempDir())
	dataDir := m.cfg.Get().Storage.DataDir
	for _, p := range []string{"/etc/apache2", "/usr/bin", "/usr/local/lib/x"} {
		if got := m.safeInstallDir("svn", p); got != filepath.Join(dataDir, "runtime", "svn") {
			t.Errorf("safeInstallDir(%q) = %q, want runtime fallback", p, got)
		}
	}
	custom := filepath.Join(t.TempDir(), "opt", "svn")
	if got := m.safeInstallDir("svn", custom); got != custom {
		t.Errorf("safeInstallDir(%q) = %q, want unchanged", custom, got)
	}
}
