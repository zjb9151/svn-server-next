package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The bind address used to live under svnserve.listen_host; it must migrate into the
// shared network.listen_host so Apache honours it as well.
func TestLoadMigratesSvnserveListenHost(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	legacy := `svnserve:
  enabled: true
  listen_host: "192.168.1.10"
  port: 3690
apache:
  http_enabled: true
  http_port: 8081
`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Get()
	if cfg.Network.ListenHost != "192.168.1.10" {
		t.Errorf("network.listen_host = %q, want migrated value", cfg.Network.ListenHost)
	}
	if cfg.Svnserve.ListenHost != "" {
		t.Errorf("svnserve.listen_host should be cleared, got %q", cfg.Svnserve.ListenHost)
	}
	// The migrated value must drive the Apache directives too.
	if got := ListenDirective(cfg.Network.ListenHost, cfg.Apache.HTTPPort); got != "192.168.1.10:8081" {
		t.Errorf("Listen directive = %q", got)
	}
	if got := VirtualHostAddr(cfg.Network.ListenHost, cfg.Apache.HTTPPort); got != "192.168.1.10:8081" {
		t.Errorf("VirtualHost address = %q", got)
	}
}

// An explicit network.listen_host wins over a stale svnserve.listen_host, and the legacy
// key must not be written back to disk.
func TestLoadKeepsExplicitNetworkListenHost(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	cfgYAML := `network:
  listen_host: "10.0.0.5"
svnserve:
  listen_host: "192.168.1.10"
  port: 3690
`
	if err := os.WriteFile(path, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get().Network.ListenHost; got != "10.0.0.5" {
		t.Errorf("network.listen_host = %q, want explicit value", got)
	}
	// Re-saving must drop the deprecated key.
	if _, err := s.Update(func(c *Config) { c.Svnserve.Port = 3691 }); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "listen_host: 192.168.1.10") {
		t.Errorf("legacy svnserve.listen_host written back:\n%s", text)
	}
	if !strings.Contains(text, "listen_host: 10.0.0.5") {
		t.Errorf("network.listen_host missing from saved file:\n%s", text)
	}
}

// A fresh config binds every interface so both protocols are reachable by default.
func TestDefaultListenHostIsWildcard(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Get()
	if cfg.Network.ListenHost != "0.0.0.0" {
		t.Errorf("default listen_host = %q, want 0.0.0.0", cfg.Network.ListenHost)
	}
	if !ListenAll(cfg.Network.ListenHost) {
		t.Error("default listen_host should be a wildcard address")
	}
	// Apache keeps its bare-port notation for the wildcard address.
	if got := ListenDirective(cfg.Network.ListenHost, 80); got != "80" {
		t.Errorf("Listen = %q, want bare port", got)
	}
	if got := VirtualHostAddr(cfg.Network.ListenHost, 80); got != "*:80" {
		t.Errorf("VirtualHost = %q, want *:80", got)
	}
}

func TestListenHostHelpers(t *testing.T) {
	cases := []struct {
		host        string
		listen      string
		virtualHost string
		probe       string
		all         bool
	}{
		{"", "80", "*:80", "127.0.0.1", true},
		{"0.0.0.0", "80", "*:80", "127.0.0.1", true},
		{"::", "80", "*:80", "127.0.0.1", true},
		{"127.0.0.1", "127.0.0.1:80", "127.0.0.1:80", "127.0.0.1", false},
		{"192.168.1.10", "192.168.1.10:80", "192.168.1.10:80", "192.168.1.10", false},
		{"::1", "[::1]:80", "[::1]:80", "::1", false},
		{"[fe80::1]", "[fe80::1]:80", "[fe80::1]:80", "fe80::1", false},
	}
	for _, c := range cases {
		if got := ListenDirective(c.host, 80); got != c.listen {
			t.Errorf("ListenDirective(%q) = %q, want %q", c.host, got, c.listen)
		}
		if got := VirtualHostAddr(c.host, 80); got != c.virtualHost {
			t.Errorf("VirtualHostAddr(%q) = %q, want %q", c.host, got, c.virtualHost)
		}
		if got := ProbeHost(c.host); got != c.probe {
			t.Errorf("ProbeHost(%q) = %q, want %q", c.host, got, c.probe)
		}
		if got := ListenAll(c.host); got != c.all {
			t.Errorf("ListenAll(%q) = %v, want %v", c.host, got, c.all)
		}
	}
}

func TestValidateListenHost(t *testing.T) {
	for _, ok := range []string{"", "0.0.0.0", "::", "127.0.0.1", "192.168.1.10", "localhost", "[::1]"} {
		if err := ValidateListenHost(ok); err != nil {
			t.Errorf("ValidateListenHost(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:3690", "127.0.0.1:80", "192.168.1.10/24", "a b"} {
		if err := ValidateListenHost(bad); err == nil {
			t.Errorf("ValidateListenHost(%q) should fail", bad)
		}
	}
}

// A configured address must survive the Web UI save path (Update -> applyDefaults).
func TestUpdateKeepsNetworkListenHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.Update(func(c *Config) { c.Network.ListenHost = "127.0.0.1" })
	if err != nil {
		t.Fatal(err)
	}
	if next.Network.ListenHost != "127.0.0.1" {
		t.Errorf("listen_host = %q after update", next.Network.ListenHost)
	}
	if s.Get().Network.ListenHost != "127.0.0.1" {
		t.Errorf("store not updated: %q", s.Get().Network.ListenHost)
	}
}
