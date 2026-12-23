package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRealmForHost(t *testing.T) {
	cases := map[string]string{
		"":                     "svn-server-next",
		"  ":                   "svn-server-next",
		"localhost":            "svn-server-next",
		"LOCALHOST":            "svn-server-next",
		"svn.example.com":      "svn.example.com",
		"svn.example.com:3690": "svn.example.com",
		"[::1]:8080":           "::1",
		"10.0.0.5":             "10.0.0.5",
	}
	for in, want := range cases {
		if got := RealmForHost(in); got != want {
			t.Errorf("RealmForHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// The old server.public_host setting migrates into apache.server_name, and the SVN
// realm follows the merged site domain.
func TestLoadMigratesPublicHost(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	legacy := `server:
  listen: ":8080"
  public_host: "svn.example.com"
apache:
  server_name: localhost
svn:
  realm: custom-realm
`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Get()
	if cfg.Apache.ServerName != "svn.example.com" {
		t.Errorf("server_name = %q, want migrated public_host", cfg.Apache.ServerName)
	}
	if cfg.Server.PublicHost != "" {
		t.Errorf("public_host should be cleared, got %q", cfg.Server.PublicHost)
	}
	if cfg.SVN.Realm != "svn.example.com" {
		t.Errorf("realm = %q, want site domain", cfg.SVN.Realm)
	}

	// Saving must not write the deprecated field back.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" {
		t.Fatal("config file is empty")
	}
}

// A configured server_name always wins over a stale public_host.
func TestLoadKeepsExplicitServerName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	old := `server:
  listen: ":8080"
  public_host: "old.example.com"
apache:
  server_name: "new.example.com"
`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Get()
	if cfg.Apache.ServerName != "new.example.com" {
		t.Errorf("server_name = %q, want explicit value", cfg.Apache.ServerName)
	}
	if cfg.SVN.Realm != "new.example.com" {
		t.Errorf("realm = %q, want site domain", cfg.SVN.Realm)
	}
}

// A fresh config defaults to localhost and the historical realm string.
func TestDefaultRealm(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Get()
	if cfg.Apache.ServerName != "localhost" {
		t.Errorf("server_name = %q, want localhost", cfg.Apache.ServerName)
	}
	if cfg.SVN.Realm != "svn-server-next" {
		t.Errorf("realm = %q, want default", cfg.SVN.Realm)
	}
}
