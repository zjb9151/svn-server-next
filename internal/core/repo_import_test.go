package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zjb9151/svn-server-next/internal/config"
	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/secret"
)

func newTestApp(t *testing.T, reposDir string) *App {
	t.Helper()
	base := t.TempDir()
	cfgPath := filepath.Join(base, "config.yaml")
	store, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if _, err := store.Update(func(c *config.Config) {
		c.Storage.ReposDir = reposDir
		c.SVN.BinDir = ""
	}); err != nil {
		t.Fatalf("store.Update: %v", err)
	}
	db, err := model.Open(store.Get().Database, true)
	if err != nil {
		t.Fatalf("model.Open: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	box, err := secret.Open(store.Get().Storage.SecretDir, true)
	if err != nil {
		t.Fatalf("secret.Open: %v", err)
	}
	app := New(store, db, box, filepath.Join(base, "svn-server-next"))
	if err := os.MkdirAll(reposDir, 0o755); err != nil {
		t.Fatalf("mkdir reposDir: %v", err)
	}
	return app
}

// createNativeRepo makes a real native SVN repository outside of any configured directory.
func createNativeRepo(t *testing.T, app *App, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatalf("mkdir parent: %v", err)
	}
	if err := app.SVN.Create(dir); err != nil {
		t.Fatalf("svnadmin create: %v", err)
	}
	if err := app.SVN.Mkdirs(dir, "admin", "init", "trunk"); err != nil {
		t.Fatalf("svn mkdir: %v", err)
	}
}

func TestImportKeepInPlaceLeavesOriginalDirectory(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	external := filepath.Join(t.TempDir(), "external", "legacy")
	createNativeRepo(t, app, external)

	res, err := app.ScanRepos(filepath.Dir(external), System)
	if err != nil {
		t.Fatalf("ScanRepos: %v", err)
	}
	if len(res.Found) != 1 {
		t.Fatalf("found %d repos, want 1", len(res.Found))
	}
	if !res.Found[0].Outside {
		t.Fatal("repository outside repos_dir must be flagged as outside")
	}

	repo, err := app.ImportRepo(external, RepoInput{Name: "legacy", KeepInPlace: true}, System)
	if err != nil {
		t.Fatalf("ImportRepo: %v", err)
	}
	if !sameDir(repo.Path, external) {
		t.Fatalf("path = %q, want original %q", repo.Path, external)
	}
	if !repo.External {
		t.Fatal("external flag not set")
	}
	if _, err := os.Stat(filepath.Join(external, "format")); err != nil {
		t.Fatalf("original repository was moved: %v", err)
	}
	// repos_dir must not contain a directory link to the external repository: a link there
	// looks like a duplicate copy and invites accidental deletion from a file manager.
	if _, err := os.Lstat(filepath.Join(reposDir, "legacy")); !os.IsNotExist(err) {
		t.Fatalf("repos_dir contains an entry for the kept-in-place repository: %v", err)
	}
	// The internal serve root carries the link that exposes the repository to svnserve/Apache.
	serveLink := filepath.Join(app.ServeRoot(), "legacy")
	if !isDirLink(serveLink) {
		t.Fatalf("serve link %q is not a directory link", serveLink)
	}
	if !sameDir(linkTarget(serveLink), external) {
		t.Fatalf("serve link target = %q, want %q", linkTarget(serveLink), external)
	}
	// The serve link resolves to the same repository (rev 1 from Mkdirs).
	if rev, err := app.SVN.Youngest(serveLink); err != nil || rev != 1 {
		t.Fatalf("Youngest(serveLink) = %d, %v; want 1", rev, err)
	}
	// Hook entries are installed into the original directory's hooks folder.
	if _, err := os.Stat(filepath.Join(external, "hooks", "pre-commit")); err != nil {
		if _, werr := os.Stat(filepath.Join(external, "hooks", "pre-commit.bat")); werr != nil {
			t.Fatalf("hook entry missing: %v", err)
		}
	}
	// A rescan of the original directory reports the repository as already registered.
	res2, err := app.ScanRepos(filepath.Dir(external), System)
	if err != nil {
		t.Fatalf("ScanRepos(external): %v", err)
	}
	if len(res2.Existing) != 1 || res2.Existing[0] != "legacy" {
		t.Fatalf("existing = %v, want [legacy]", res2.Existing)
	}
}

func TestImportCopyMovesRepositoryIntoReposDir(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	external := filepath.Join(t.TempDir(), "external", "copied")
	createNativeRepo(t, app, external)

	repo, err := app.ImportRepo(external, RepoInput{Name: "copied"}, System)
	if err != nil {
		t.Fatalf("ImportRepo: %v", err)
	}
	want := filepath.Join(reposDir, "copied")
	if !sameDir(repo.Path, want) {
		t.Fatalf("path = %q, want %q", repo.Path, want)
	}
	if repo.External {
		t.Fatal("copied repository must not be flagged external")
	}
	if _, err := os.Stat(external); !os.IsNotExist(err) {
		t.Fatalf("source directory still exists after copy: %v", err)
	}
	if isDirLink(want) {
		t.Fatal("copied repository must be a real directory, not a link")
	}
}

func TestDeleteExternalRepoKeepsOriginalDirectory(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	external := filepath.Join(t.TempDir(), "external", "keepme")
	createNativeRepo(t, app, external)

	repo, err := app.ImportRepo(external, RepoInput{Name: "keepme", KeepInPlace: true}, System)
	if err != nil {
		t.Fatalf("ImportRepo: %v", err)
	}
	if err := app.DeleteRepo(repo.ID, false, false, System); err != nil {
		t.Fatalf("DeleteRepo: %v", err)
	}
	if isDirLink(filepath.Join(app.ServeRoot(), "keepme")) {
		t.Fatal("serve link still exists after delete")
	}
	if _, err := os.Lstat(filepath.Join(reposDir, "keepme")); !os.IsNotExist(err) {
		t.Fatalf("repos_dir must stay free of links: %v", err)
	}
	if _, err := os.Stat(filepath.Join(external, "format")); err != nil {
		t.Fatalf("original repository was removed: %v", err)
	}
}

func TestPermanentDeleteRemovesRepositoryDirectory(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	external := filepath.Join(t.TempDir(), "external", "gone")
	createNativeRepo(t, app, external)

	repo, err := app.ImportRepo(external, RepoInput{Name: "gone", KeepInPlace: true}, System)
	if err != nil {
		t.Fatalf("ImportRepo: %v", err)
	}
	if err := app.DeleteRepo(repo.ID, true, false, System); err != nil {
		t.Fatalf("DeleteRepo: %v", err)
	}
	if _, err := os.Stat(external); !os.IsNotExist(err) {
		t.Fatalf("repository directory still exists after permanent delete: %v", err)
	}
	if isDirLink(filepath.Join(app.ServeRoot(), "gone")) {
		t.Fatal("serve link still exists after delete")
	}
}

func TestDeleteManagedRepoKeepsDirectoryWhenNotPermanent(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	external := filepath.Join(t.TempDir(), "external", "managed")
	createNativeRepo(t, app, external)

	repo, err := app.ImportRepo(external, RepoInput{Name: "managed"}, System)
	if err != nil {
		t.Fatalf("ImportRepo: %v", err)
	}
	if err := app.DeleteRepo(repo.ID, false, false, System); err != nil {
		t.Fatalf("DeleteRepo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo.Path, "format")); err != nil {
		t.Fatalf("repository data was removed although permanent=false: %v", err)
	}
}

func TestRenameExternalRepoMovesOnlyServeLink(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	external := filepath.Join(t.TempDir(), "external", "oldname")
	createNativeRepo(t, app, external)

	repo, err := app.ImportRepo(external, RepoInput{Name: "oldname", KeepInPlace: true}, System)
	if err != nil {
		t.Fatalf("ImportRepo: %v", err)
	}
	renamed, err := app.RenameRepo(repo.ID, "newname", System)
	if err != nil {
		t.Fatalf("RenameRepo: %v", err)
	}
	if renamed.Name != "newname" || !sameDir(renamed.Path, external) {
		t.Fatalf("renamed = %s at %s, want newname at %s", renamed.Name, renamed.Path, external)
	}
	if isDirLink(filepath.Join(app.ServeRoot(), "oldname")) {
		t.Fatal("old serve link still exists")
	}
	if !isDirLink(filepath.Join(app.ServeRoot(), "newname")) {
		t.Fatal("new serve link missing")
	}
	if _, err := os.Lstat(filepath.Join(reposDir, "oldname")); !os.IsNotExist(err) {
		t.Fatal("repos_dir must not contain a link for the renamed repository")
	}
	if _, err := os.Stat(filepath.Join(external, "format")); err != nil {
		t.Fatalf("original repository was moved: %v", err)
	}
}

func TestSyncServeLinksReplacesLegacyRepoDirLink(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	external := filepath.Join(t.TempDir(), "external", "legacy")
	createNativeRepo(t, app, external)

	// Simulate a repository imported by an older version: the link lived inside repos_dir.
	if err := createDirLink(external, filepath.Join(reposDir, "legacy")); err != nil {
		t.Fatalf("createDirLink: %v", err)
	}
	repo := model.SvnRepo{Name: "legacy", Path: external, External: true, Enabled: true, SvnEnabled: true, HTTPEnabled: true}
	if err := app.DB.Create(&repo).Error; err != nil {
		t.Fatalf("create repo: %v", err)
	}
	if err := app.SyncServeLinks(); err != nil {
		t.Fatalf("SyncServeLinks: %v", err)
	}
	if !isDirLink(filepath.Join(app.ServeRoot(), "legacy")) {
		t.Fatal("serve link missing after sync")
	}
	if _, err := os.Lstat(filepath.Join(reposDir, "legacy")); !os.IsNotExist(err) {
		t.Fatalf("legacy link inside repos_dir still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(external, "format")); err != nil {
		t.Fatalf("repository data was removed: %v", err)
	}
}

func TestInsideReposDir(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	inside := filepath.Join(reposDir, "inside")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if !app.insideReposDir(inside) {
		t.Fatal("repository directly inside repos_dir must be inside")
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if app.insideReposDir(outside) {
		t.Fatal("repository outside repos_dir must not be inside")
	}
	// A link inside repos_dir pointing elsewhere is considered outside.
	link := filepath.Join(reposDir, "linked")
	if err := createDirLink(outside, link); err != nil {
		t.Fatalf("createDirLink: %v", err)
	}
	if app.insideReposDir(link) {
		t.Fatal("directory link pointing elsewhere must count as outside")
	}
}
