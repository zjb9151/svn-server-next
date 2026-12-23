package components

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/zjb9151/svn-server-next/internal/config"
)

func newTestManager(t *testing.T, dataDir string) *Manager {
	t.Helper()
	path := filepath.Join(dataDir, "config.yaml")
	yaml := "storage:\n  data_dir: " + filepath.ToSlash(dataDir) + "\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return NewManager(store, NewChecker(store))
}

func TestCheckRemovableRefusesDataAndRoot(t *testing.T) {
	data := t.TempDir()
	m := newTestManager(t, data)
	if _, err := m.checkRemovable(filepath.VolumeName(data) + string(filepath.Separator)); err == nil {
		t.Fatal("root directory must be refused")
	}
	if _, err := m.checkRemovable(data); err == nil {
		t.Fatal("data directory must be refused")
	}
	parent := filepath.Dir(data)
	if _, err := m.checkRemovable(parent); err == nil {
		t.Fatal("directory containing the data directory must be refused")
	}
	svn := filepath.Join(data, "runtime", "svn")
	shared, err := m.checkRemovable(svn)
	if err != nil {
		t.Fatalf("dedicated component directory refused: %v", err)
	}
	if shared {
		t.Fatalf("dedicated component directory marked shared: %s", svn)
	}
}

func TestRemoveSVNFilesKeepsOtherFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, exeName("svnadmin")), []byte("x"))
	write(t, filepath.Join(dir, exeName("svnserve")), []byte("x"))
	write(t, filepath.Join(dir, "keep.txt"), []byte("keep"))
	if err := removeSVNFiles(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, exeName("svnadmin"))); !os.IsNotExist(err) {
		t.Fatal("svnadmin was not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "keep.txt")); err != nil {
		t.Fatal("unrelated file was removed")
	}
}

func TestRemoveApacheFilesKeepsOtherFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "bin", exeName("httpd")), []byte("x"))
	write(t, filepath.Join(dir, "modules", "mod_dav_svn.so"), []byte("x"))
	write(t, filepath.Join(dir, "bin", "apachectl"), []byte("keep"))
	if err := removeApacheFiles(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", exeName("httpd"))); !os.IsNotExist(err) {
		t.Fatal("httpd was not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "modules", "mod_dav_svn.so")); !os.IsNotExist(err) {
		t.Fatal("mod_dav_svn.so was not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "apachectl")); err != nil {
		t.Fatal("unrelated file was removed")
	}
}

func TestRemoveComponentDirWhole(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "runtime", "svn")
	write(t, filepath.Join(dir, exeName("svnadmin")), []byte("x"))
	if err := removeComponentDir(dir, true, removeSVNFiles); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("runtime directory was not removed")
	}
}

func TestRemoveComponentDirKeepsUnrelatedFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom-svn")
	write(t, filepath.Join(dir, exeName("svnadmin")), []byte("x"))
	write(t, filepath.Join(dir, "notes.txt"), []byte("mine"))
	if err := removeComponentDir(dir, false, removeSVNFiles); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, exeName("svnadmin"))); !os.IsNotExist(err) {
		t.Fatal("svnadmin was not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatal("unrelated file was removed")
	}
}

func TestIsRuntimeDir(t *testing.T) {
	data := t.TempDir()
	m := newTestManager(t, data)
	if !m.isRuntimeDir(filepath.Join(data, "runtime", "svn")) {
		t.Fatal("runtime/svn should be a runtime dir")
	}
	if m.isRuntimeDir(filepath.Join(data, "runtime")) {
		t.Fatal("runtime base itself must not be treated as a runtime dir")
	}
	if m.isRuntimeDir(filepath.Join(data, "custom-svn")) {
		t.Fatal("custom dir must not be treated as a runtime dir")
	}
}

func TestSvnDirDedicated(t *testing.T) {
	dedicated := t.TempDir()
	write(t, filepath.Join(dedicated, exeName("svnadmin")), []byte("x"))
	write(t, filepath.Join(dedicated, "libsvn_repos-1.dll"), []byte("x"))
	write(t, filepath.Join(dedicated, "deps", "libapriconv-1.dll"), []byte("x"))
	if !svnDirDedicated(dedicated) {
		t.Fatal("svn-only dir should be dedicated")
	}
	write(t, filepath.Join(dedicated, "other-tool.exe"), []byte("x"))
	if svnDirDedicated(dedicated) {
		t.Fatal("dir with unrelated files must not be dedicated")
	}
}

func TestApacheDirDedicated(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "bin", exeName("httpd")), []byte("x"))
	write(t, filepath.Join(root, "modules", "mod_dav_svn.so"), []byte("x"))
	write(t, filepath.Join(root, "README.txt"), []byte("x"))
	if !apacheDirDedicated(root) {
		t.Fatal("apache layout dir should be dedicated")
	}
	write(t, filepath.Join(root, "notes.txt"), []byte("mine"))
	if apacheDirDedicated(root) {
		t.Fatal("dir with unrelated files must not be dedicated")
	}
}

func TestPlanUninstallRejectsMissingComponent(t *testing.T) {
	m := newTestManager(t, t.TempDir())
	if _, err := m.planUninstall("unknown"); err == nil {
		t.Fatal("unknown component must be rejected")
	}
	// Nothing exists under the data directory and nothing is configured: an empty
	// runtime install must not be advertised as uninstallable. (On Unix a component
	// found on PATH is uninstallable through its package manager, so this assertion is
	// only meaningful where PATH lookup is not used for the plan.)
	if runtime.GOOS == "windows" {
		if _, err := m.planUninstall(Apache); err == nil {
			t.Fatal("PATH-only apache must not be uninstallable on Windows")
		}
	}
}

func TestPlanUninstallConfiguredComponent(t *testing.T) {
	data := t.TempDir()
	m := newTestManager(t, data)
	svnDir := filepath.Join(data, "runtime", "svn")
	write(t, filepath.Join(svnDir, exeName("svnadmin")), []byte("x"))
	if _, err := m.cfg.Update(func(c *config.Config) { c.SVN.BinDir = svnDir }); err != nil {
		t.Fatal(err)
	}
	// planUninstall only inspects the filesystem (it must work even if the binary cannot
	// be executed for the local version probe).
	p, err := m.planUninstall(SVN)
	if err != nil {
		t.Fatal(err)
	}
	if !p.whole || p.dir != svnDir {
		t.Fatalf("unexpected plan: %+v", p)
	}
}
