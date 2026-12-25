package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/zjb9151/svn-server-next/internal/config"
)

// newListenTestManager builds a Manager backed by a temporary configuration/database so the
// generated svnserve arguments and Apache configuration can be inspected directly.
func newListenTestManager(t *testing.T, mutate func(c *config.Config)) *Manager {
	t.Helper()
	m := newLoginTestManager(t)
	if _, err := m.app.Cfg.Update(mutate); err != nil {
		t.Fatal(err)
	}
	return m
}

// The bind address is global: a configured address must reach svnserve's arguments.
func TestSvnserveUsesGlobalListenHost(t *testing.T) {
	m := newListenTestManager(t, func(c *config.Config) { c.Network.ListenHost = "192.168.1.10" })
	cfg := m.app.Cfg.Get()
	args := svnserveArgs(cfg, m.app.ServeRoot(), m.svnserveConf(), "/logs/svnserve-access.log")
	if !strings.Contains(strings.Join(args, " "), "--listen-host 192.168.1.10") {
		t.Fatalf("svnserve args missing global listen host: %v", args)
	}
	if got := listenHostFromArgs(args); got != "192.168.1.10" {
		t.Fatalf("listenHostFromArgs = %q, want 192.168.1.10", got)
	}
}

// The wildcard address is passed explicitly so svnserve binds every interface even when
// the previous run had been restricted to a single interface.
func TestSvnserveUsesWildcardListenHost(t *testing.T) {
	m := newListenTestManager(t, func(c *config.Config) { c.Network.ListenHost = "" })
	cfg := m.app.Cfg.Get()
	args := svnserveArgs(cfg, m.app.ServeRoot(), m.svnserveConf(), "/log")
	if got := listenHostFromArgs(args); got != "0.0.0.0" {
		t.Fatalf("listenHostFromArgs = %q, want 0.0.0.0", got)
	}
}

// A specific listen host must be written into the generated Apache configuration,
// both as Listen directives and in the VirtualHost addresses.
func TestManagedConfUsesGlobalListenHost(t *testing.T) {
	m := newListenTestManager(t, func(c *config.Config) {
		c.Network.ListenHost = "192.168.1.10"
		c.Apache.HTTPEnabled = true
		c.Apache.HTTPPort = 8180
		c.Apache.HTTPSEnabled = true
		c.Apache.HTTPSPort = 8443
	})
	cfg := m.app.Cfg.Get()
	conf := m.managedConf(cfg, "### site\n")
	for _, want := range []string{"Listen 192.168.1.10:8180", "Listen 192.168.1.10:8443"} {
		if !strings.Contains(conf, want) {
			t.Errorf("managedConf missing %q:\n%s", want, conf)
		}
	}

	site := m.siteConf(cfg, "/cert.pem", "/key.pem")
	if !strings.Contains(site, "<VirtualHost 192.168.1.10:8180>") {
		t.Errorf("HTTP VirtualHost not bound to the configured address:\n%s", site)
	}
	if !strings.Contains(site, "<VirtualHost 192.168.1.10:8443>") {
		t.Errorf("HTTPS VirtualHost not bound to the configured address:\n%s", site)
	}
}

// With the default wildcard address Apache keeps its historical output: a bare port
// and "*:<port>" virtual hosts, so existing installations are unaffected.
func TestManagedConfWildcardUnchanged(t *testing.T) {
	m := newListenTestManager(t, func(c *config.Config) {
		c.Network.ListenHost = "0.0.0.0"
		c.Apache.HTTPEnabled = true
		c.Apache.HTTPPort = 80
		c.Apache.HTTPSEnabled = true
		c.Apache.HTTPSPort = 443
	})
	cfg := m.app.Cfg.Get()
	conf := m.managedConf(cfg, "")
	if !strings.Contains(conf, "Listen 80\n") {
		t.Errorf("wildcard HTTP port should use bare port:\n%s", conf)
	}
	if !strings.Contains(conf, "Listen 443\n") {
		t.Errorf("wildcard HTTPS port should use bare port:\n%s", conf)
	}
	site := m.siteConf(cfg, "/cert.pem", "/key.pem")
	if !strings.Contains(site, "<VirtualHost *:80>") || !strings.Contains(site, "<VirtualHost *:443>") {
		t.Errorf("wildcard virtual hosts changed:\n%s", site)
	}
}

// In external mode a specific address must always be emitted, even for the default ports,
// because the system Apache is probably already listening on the wildcard address.
func TestExternalConfBindsSpecificHostOnDefaultPorts(t *testing.T) {
	m := newListenTestManager(t, func(c *config.Config) {
		c.Network.ListenHost = "127.0.0.1"
		c.Apache.HTTPEnabled = true
		c.Apache.HTTPPort = 80
		c.Apache.HTTPSEnabled = false
	})
	cfg := m.app.Cfg.Get()
	var b bytes.Buffer
	appendListenDirectives(&b, cfg)
	if got := b.String(); !strings.Contains(got, "Listen 127.0.0.1:80") {
		t.Fatalf("external include missing bound address: %q", got)
	}

	m2 := newListenTestManager(t, func(c *config.Config) {
		c.Network.ListenHost = "0.0.0.0"
		c.Apache.HTTPEnabled = true
		c.Apache.HTTPPort = 80
		c.Apache.HTTPSEnabled = false
	})
	b.Reset()
	appendListenDirectives(&b, m2.app.Cfg.Get())
	if b.Len() != 0 {
		t.Fatalf("wildcard default port should not emit Listen, got %q", b.String())
	}
}
