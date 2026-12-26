package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zjb9151/svn-server-next/internal/config"
)

func TestServeLinksAndSvnAuthzUsePathPrefix(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	if _, err := app.Cfg.Update(func(c *config.Config) {
		c.Network.LocationPath = "/vcs"
	}); err != nil {
		t.Fatal(err)
	}

	external := filepath.Join(t.TempDir(), "external", "demo")
	createNativeRepo(t, app, external)
	if _, err := app.ImportRepo(external, RepoInput{Name: "demo", KeepInPlace: true}, System); err != nil {
		t.Fatalf("ImportRepo: %v", err)
	}

	wantRoot := filepath.Join(app.ServeBase(), "vcs")
	if !sameDir(app.ServeRoot(), wantRoot) {
		t.Fatalf("ServeRoot = %q, want %q", app.ServeRoot(), wantRoot)
	}
	link := filepath.Join(app.ServeRoot(), "demo")
	if !isDirLink(link) {
		t.Fatalf("prefixed serve link missing: %s", link)
	}
	if isDirLink(filepath.Join(app.ServeBase(), "demo")) {
		t.Fatal("repository must not be published directly under serve-root")
	}

	svnAuthz, err := os.ReadFile(app.AuthzSvnFile())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(svnAuthz), "[vcs/demo:/]") {
		t.Fatalf("svn authz missing prefixed repository key:\n%s", svnAuthz)
	}
	httpAuthz, err := os.ReadFile(app.AuthzHTTPFile())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(httpAuthz), "[demo:/]") {
		t.Fatalf("http authz should keep the repository name:\n%s", httpAuthz)
	}
	if strings.Contains(string(httpAuthz), "[vcs/demo:/]") {
		t.Fatalf("http authz should not include the URL prefix:\n%s", httpAuthz)
	}
}
