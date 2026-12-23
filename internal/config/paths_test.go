package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func exe(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeSVNBinDir(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "svn")
	writeFile(t, filepath.Join(bin, exe("svnadmin")))
	if got := NormalizeSVNBinDir(bin); got != filepath.Clean(bin) {
		t.Errorf("dir: got %q want %q", got, bin)
	}
	if got := NormalizeSVNBinDir(filepath.Join(bin, exe("svnadmin"))); got != filepath.Clean(bin) {
		t.Errorf("exe: got %q want %q", got, bin)
	}
	if got := NormalizeSVNBinDir("  "); got != "" {
		t.Errorf("blank: got %q want empty", got)
	}
}

func TestHasSVNBin(t *testing.T) {
	dir := t.TempDir()
	if HasSVNBin(dir) {
		t.Fatal("empty directory reported as holding svnadmin")
	}
	writeFile(t, filepath.Join(dir, exe("svnadmin")))
	if !HasSVNBin(dir) {
		t.Fatal("svnadmin was not detected")
	}
	if HasSVNBin("") {
		t.Fatal("blank directory must not hold svnadmin")
	}
}

func TestFallbackSVNBinDirKeepsValidPath(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, exe("svnadmin")))
	if got := FallbackSVNBinDir(dir); got != filepath.Clean(dir) {
		t.Fatalf("FallbackSVNBinDir = %q want %q", got, dir)
	}
	if got := FallbackSVNBinDir("  "); got != "" {
		t.Fatalf("empty configuration must stay empty, got %q", got)
	}
}

func TestApacheRootFor(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin", exe("httpd"))
	writeFile(t, bin)
	if got := ApacheRootFor(bin); got != root {
		t.Fatalf("ApacheRootFor(bin/httpd) = %q want %q", got, root)
	}
	libexec := filepath.Join(root, "libexec", exe("apache2"))
	writeFile(t, libexec)
	if got := ApacheRootFor(libexec); got != root {
		t.Fatalf("ApacheRootFor(libexec/apache2) = %q want %q", got, root)
	}
	if got := ApacheRootFor("httpd"); got != "" {
		t.Fatalf("bare command name must not resolve a root, got %q", got)
	}
}

func TestResolveApacheFromRoot(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "bin", exe("httpd")))
	for _, n := range []string{"authn_core", "authn_file", "authz_core", "authz_user", "auth_basic", "dav", "dav_svn"} {
		writeFile(t, filepath.Join(root, "modules", "mod_"+n+".so"))
	}
	ac := ResolveApache(ApacheConfig{Mode: "managed", Binary: "httpd", ServerRoot: root})
	if ac.ServerRoot != root {
		t.Errorf("server root %q", ac.ServerRoot)
	}
	if ac.Binary != filepath.Join(root, "bin", exe("httpd")) {
		t.Errorf("binary %q", ac.Binary)
	}
	if len(ac.Modules) == 0 {
		t.Error("no modules discovered")
	}
}

func TestResolveApacheFromBinary(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin", exe("httpd"))
	writeFile(t, bin)
	ac := ResolveApache(ApacheConfig{Mode: "managed", Binary: bin})
	if ac.ServerRoot != root {
		t.Errorf("server root %q want %q", ac.ServerRoot, root)
	}
}

func TestResolveApacheExternalUntouched(t *testing.T) {
	ac := ResolveApache(ApacheConfig{Mode: "external", Binary: "httpd"})
	if ac.Binary != "httpd" || ac.ServerRoot != "" {
		t.Errorf("external mode was modified: %+v", ac)
	}
}

func TestDiscoverLocalRuntime(t *testing.T) {
	data := t.TempDir()
	run := filepath.Join(data, "runtime", "abc")
	svnDir := filepath.Join(run, "svn")
	apacheRoot := filepath.Join(run, "apache")
	writeFile(t, filepath.Join(svnDir, exe("svnadmin")))
	writeFile(t, filepath.Join(apacheRoot, "bin", exe("httpd")))
	manifest := `{"svn_dir":"svn","apache_root":"apache","apache_binary":"apache/bin/httpd"}`
	if err := os.WriteFile(filepath.Join(run, "bundle.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	gotSvn, gotApache := DiscoverLocalRuntime(data)
	// The probe executables are not runnable, so nothing should be adopted.
	if gotSvn != "" || gotApache != "" {
		t.Fatalf("adopted unrunnable runtime: svn=%q apache=%q", gotSvn, gotApache)
	}
}

func TestApacheMissingModulesReportsAbsentFiles(t *testing.T) {
	missing := ApacheMissingModules(nil)
	if len(missing) == 0 {
		t.Fatal("no modules missing for an empty module list")
	}
	has := func(names []string, want string) bool {
		for _, n := range names {
			if n == want {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"mod_log_config.so", "mod_dav_svn.so"} {
		if !has(missing, want) {
			t.Errorf("missing modules %v does not include %s", missing, want)
		}
	}
}

func TestApacheMissingModulesAcceptsExistingFiles(t *testing.T) {
	root := t.TempDir()
	mods := make([]ApacheModule, 0, len(ApacheModuleNames()))
	for _, n := range ApacheModuleNames() {
		f := filepath.Join(root, "mod_"+n+".so")
		writeFile(t, f)
		mods = append(mods, ApacheModule{Name: n + "_module", File: f})
	}
	if missing := ApacheMissingModules(mods, filepath.Join(root, "not-an-elf")); len(missing) != 0 {
		t.Fatalf("unexpected missing modules %v", missing)
	}
}
