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
	alias := filepath.Join(reposDir, "legacy")
	if !isDirLink(alias) {
		t.Fatalf("alias %q is not a directory link", alias)
	}
	// The alias exposes the same repository (rev 1 from Mkdirs).
	if rev, err := app.SVN.Youngest(alias); err != nil || rev != 1 {
		t.Fatalf("Youngest(alias) = %d, %v; want 1", rev, err)
	}
	// Hook entries are installed into the original directory's hooks folder.
	if _, err := os.Stat(filepath.Join(external, "hooks", "pre-commit")); err != nil {
		if _, werr := os.Stat(filepath.Join(external, "hooks", "pre-commit.bat")); werr != nil {
			t.Fatalf("hook entry missing: %v", err)
		}
	}
	// A second scan must still see the alias, and report the repo as already registered.
	res2, err := app.ScanRepos(reposDir, System)
	if err != nil {
		t.Fatalf("ScanRepos(reposDir): %v", err)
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
	if err := app.DeleteRepo(repo.ID, false, System); err != nil {
		t.Fatalf("DeleteRepo: %v", err)
	}
	if isDirLink(filepath.Join(reposDir, "keepme")) {
		t.Fatal("alias link still exists after delete")
	}
	if _, err := os.Stat(filepath.Join(external, "format")); err != nil {
		t.Fatalf("original repository was removed: %v", err)
	}
}

func TestRenameExternalRepoMovesOnlyAlias(t *testing.T) {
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
	if isDirLink(filepath.Join(reposDir, "oldname")) {
		t.Fatal("old alias link still exists")
	}
	if !isDirLink(filepath.Join(reposDir, "newname")) {
		t.Fatal("new alias link missing")
	}
	if _, err := os.Stat(filepath.Join(external, "format")); err != nil {
		t.Fatalf("original repository was moved: %v", err)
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
