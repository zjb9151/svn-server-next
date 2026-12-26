package service

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zjb9151/svn-server-next/internal/config"
)

func q(p string) string { return `"` + filepath.ToSlash(p) + `"` }

// siteConf renders the virtual hosts serving all repositories via mod_dav_svn.
// The same htpasswd/authz files as svnserve are used, so one account set covers both protocols.
func (m *Manager) siteConf(cfg config.Config, certFile, keyFile string) string {
	var b strings.Builder
	loc := cfg.AccessPathPrefix()
	location := func() {
		fmt.Fprintf(&b, `    <Location %s>
        DAV svn
        SVNParentPath %s
        SVNListParentPath On
        SVNAdvertiseV2Protocol On
        SVNAutoversioning Off
        AuthType Basic
        AuthName %q
        AuthBasicProvider file
        AuthUserFile %s
        AuthzSVNAccessFile %s
        Require valid-user
    </Location>
`, loc, q(m.app.ServeRoot()), cfg.SVN.Realm, q(m.app.HtpasswdFile()), q(m.app.AuthzHTTPFile()))
	}
	acme := func() {
		fmt.Fprintf(&b, `    Alias /.well-known/acme-challenge/ %s
    <Directory %s>
        Require all granted
    </Directory>
`, q(filepath.Join(m.app.ACMEWebroot(), ".well-known", "acme-challenge")+"/"), q(filepath.Join(m.app.ACMEWebroot(), ".well-known", "acme-challenge")))
	}
	https := cfg.Apache.HTTPSEnabled && certFile != ""
	if cfg.Apache.HTTPEnabled {
		fmt.Fprintf(&b, "<VirtualHost %s>\n    ServerName %s\n", config.VirtualHostAddr(cfg.Network.ListenHost, cfg.Apache.HTTPPort), cfg.Apache.ServerName)
		acme()
		if https && cfg.Apache.ForceHTTPS {
			fmt.Fprintf(&b, `    RewriteEngine On
    RewriteCond %%{REQUEST_URI} !^/\.well-known/acme-challenge/
    RewriteRule ^/?(.*)$ https://%%{SERVER_NAME}:%d/$1 [R=301,L]
`, cfg.Apache.HTTPSPort)
		} else {
			location()
		}
		b.WriteString("</VirtualHost>\n")
	}
	if https {
		fmt.Fprintf(&b, `<VirtualHost %s>
    ServerName %s
    SSLEngine on
    SSLCertificateFile %s
    SSLCertificateKeyFile %s
    SSLProtocol all -SSLv3 -TLSv1 -TLSv1.1
`, config.VirtualHostAddr(cfg.Network.ListenHost, cfg.Apache.HTTPSPort), cfg.Apache.ServerName, q(certFile), q(keyFile))
		location()
		b.WriteString("</VirtualHost>\n")
	}
	return b.String()
}

// managedConf renders a self-contained httpd.conf that runs only the SVN sites.
func (m *Manager) managedConf(cfg config.Config, site string) string {
	var b strings.Builder
	b.WriteString("### 此文件由 svn-server-next 自动生成，请勿手动修改\n")
	if cfg.Apache.ServerRoot != "" {
		fmt.Fprintf(&b, "ServerRoot %s\n", q(cfg.Apache.ServerRoot))
	}
	run := m.runDir()
	fmt.Fprintf(&b, "PidFile %s\nDefaultRuntimeDir %s\n", q(filepath.Join(run, "httpd.pid")), q(run))
	if runtime.GOOS != "windows" { // Windows httpd only supports the default mutex mechanism
		fmt.Fprintf(&b, "Mutex file:%s default\n", filepath.ToSlash(run))
	}
	for _, mod := range cfg.Apache.Modules {
		fmt.Fprintf(&b, "LoadModule %s %s\n", mod.Name, q(mod.File))
	}
	if runtime.GOOS != "windows" {
		if rc := cfg.Runtime; rc.RunUser != "" && os.Geteuid() == 0 {
			b.WriteString("<IfModule unixd_module>\n")
			fmt.Fprintf(&b, "User %s\n", rc.RunUser)
			if rc.RunGroup != "" {
				fmt.Fprintf(&b, "Group %s\n", rc.RunGroup)
			}
			b.WriteString("</IfModule>\n")
		}
	}
	if cfg.Apache.HTTPEnabled {
		fmt.Fprintf(&b, "Listen %s\n", config.ListenDirective(cfg.Network.ListenHost, cfg.Apache.HTTPPort))
	}
	if cfg.Apache.HTTPSEnabled {
		fmt.Fprintf(&b, "Listen %s\nSSLSessionCache shmcb:%s(512000)\n", config.ListenDirective(cfg.Network.ListenHost, cfg.Apache.HTTPSPort), filepath.ToSlash(filepath.Join(run, "ssl_scache")))
	}
	logs := m.logDir()
	fmt.Fprintf(&b, `ServerName %s
ServerTokens Prod
ServerSignature Off
TraceEnable Off
Timeout 3600
KeepAlive On
LimitRequestBody 0
ErrorLog %s
LogLevel warn
LogFormat "%%h %%l %%u %%t \"%%r\" %%>s %%b" common
CustomLog %s common
LogFormat "%%t %%u %%h \"%%U\" \"%%{SVN-ACTION}e\"" svnaction
CustomLog %s svnaction env=SVN-ACTION
TypesConfig %s
<Directory />
    AllowOverride None
    Require all denied
</Directory>
`, cfg.Apache.ServerName, q(filepath.Join(logs, "apache-error.log")), q(filepath.Join(logs, "apache-access.log")), q(filepath.Join(logs, apacheSVNActionLogName)), q(m.mimeTypes(cfg)))
	b.WriteString(site)
	return b.String()
}

func (m *Manager) mimeTypes(cfg config.Config) string {
	for _, p := range []string{"/etc/mime.types", filepath.Join(cfg.Apache.ServerRoot, "conf", "mime.types"), filepath.Join(cfg.Apache.ServerRoot, "mime.types")} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	p := filepath.Join(m.runDir(), "mime.types")
	_ = os.WriteFile(p, []byte("text/plain txt\n"), 0o644)
	return p
}

func (m *Manager) managedConfFile() string { return filepath.Join(m.app.ConfDir(), "httpd.conf") }

func (m *Manager) certPaths(cfg config.Config) (string, string) {
	if !cfg.Apache.HTTPSEnabled {
		return "", ""
	}
	c := m.app.BoundCert()
	if c == nil || c.CertFile == "" {
		return "", ""
	}
	return c.CertFile, c.KeyFile
}

func runCmd(timeout time.Duration, argv ...string) (string, error) {
	if len(argv) == 0 {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (m *Manager) stopApache() {
	if m.apache.running() {
		slog.Info("停止 Apache")
		m.apache.stop()
	}
	m.apache = nil
}

// applyApache writes the Apache configuration, validates it and (re)starts or reloads Apache.
// An invalid new configuration is rolled back to the previous file so the running service is not broken.
func (m *Manager) applyApache() error {
	cfg := m.app.Cfg.Get()
	cfg.Apache = m.app.ApacheConfig(cfg)
	m.apacheErr = ""
	certFile, keyFile := m.certPaths(cfg)
	if cfg.Apache.HTTPSEnabled && certFile == "" {
		m.apacheErr = "HTTPS 已开启，但尚未绑定有效证书，HTTPS 站点未生效"
		m.app.Alert("warning", "apache", m.apacheErr)
	}
	enabled := cfg.Apache.HTTPEnabled || (cfg.Apache.HTTPSEnabled && certFile != "")
	if err := os.MkdirAll(m.runDir(), 0o755); err != nil {
		return err
	}
	if cfg.Apache.Mode == "external" {
		return m.applyExternal(cfg, enabled, certFile, keyFile)
	}
	if !enabled {
		m.stopApache()
		m.apSig = ""
		return nil
	}
	if cfg.Apache.HTTPSEnabled && certFile == "" {
		cfg.Apache.HTTPSEnabled = false
	}
	conf := m.managedConf(cfg, m.siteConf(cfg, certFile, keyFile))
	path := m.managedConfFile()
	old, _ := os.ReadFile(path)
	if m.apache.running() && string(old) == conf && m.apSig == conf {
		return nil
	}
	if err := m.app.WriteFile(path, []byte(conf), 0o644); err != nil {
		return err
	}
	if _, err := exec.LookPath(cfg.Apache.Binary); err != nil {
		m.apacheErr = fmt.Sprintf("未找到 Apache 程序 %q，请安装 Apache（含 mod_dav_svn）并在设置中配置 Apache 程序路径和模块，或关闭 HTTP/HTTPS 协议", cfg.Apache.Binary)
		m.app.Alert("error", "apache", m.apacheErr)
		return fmt.Errorf("%s", m.apacheErr)
	}
	if out, err := runCmd(30*time.Second, cfg.Apache.Binary, "-t", "-f", path); err != nil {
		if len(old) > 0 {
			_ = os.WriteFile(path, old, 0o644)
		}
		if out == "" {
			out = err.Error()
		}
		m.apacheErr = "Apache 配置校验失败，已回滚: " + out
		m.app.Alert("error", "apache", m.apacheErr)
		return fmt.Errorf("%s", m.apacheErr)
	}
	m.stopApache()
	if err := m.startApache(cfg, path); err != nil {
		// roll back to the previous working config
		if len(old) > 0 && string(old) != conf {
			_ = os.WriteFile(path, old, 0o644)
			if m.startApache(cfg, path) == nil {
				err = fmt.Errorf("%w（已回滚到原配置继续运行）", err)
			}
		}
		m.apacheErr = err.Error()
		m.app.Alert("error", "apache", err.Error())
		return err
	}
	m.apSig = conf
	m.app.ResolveAlerts("apache")
	return nil
}

func (m *Manager) startApache(cfg config.Config, path string) error {
	port := cfg.Apache.HTTPPort
	if !cfg.Apache.HTTPEnabled {
		port = cfg.Apache.HTTPSPort
	}
	host := config.ProbeHost(cfg.Network.ListenHost)
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		var p *proc
		p, err = startProc("apache", filepath.Join(m.logDir(), "apache-stdout.log"), 0, 0, false,
			cfg.Apache.Binary, "-f", path, "-DFOREGROUND")
		if err == nil {
			if err = waitPortHost(p, host, port, 15*time.Second); err == nil {
				m.apache = p
				slog.Info("Apache 已启动", "port", port, "pid", p.cmd.Process.Pid)
				return nil
			}
			p.stop()
		}
		slog.Warn("Apache 启动失败，重试", "attempt", attempt, "err", err)
		time.Sleep(time.Second)
	}
	return err
}

// appendListenDirectives writes the Listen lines for the generated Apache include file.
// A specific bind address is always emitted (even on ports 80/443) because the external
// Apache would otherwise keep listening on every interface; for the wildcard address only
// non-default ports are added, matching the historical output.
func appendListenDirectives(b *bytes.Buffer, cfg config.Config) {
	all := config.ListenAll(cfg.Network.ListenHost)
	if cfg.Apache.HTTPEnabled && (cfg.Apache.HTTPPort != 80 || !all) {
		fmt.Fprintf(b, "Listen %s\n", config.ListenDirective(cfg.Network.ListenHost, cfg.Apache.HTTPPort))
	}
	if cfg.Apache.HTTPSEnabled && (cfg.Apache.HTTPSPort != 443 || !all) {
		fmt.Fprintf(b, "Listen %s\n", config.ListenDirective(cfg.Network.ListenHost, cfg.Apache.HTTPSPort))
	}
}

// applyExternal writes an include file for a system Apache and runs the configured test/reload commands.
func (m *Manager) applyExternal(cfg config.Config, enabled bool, certFile, keyFile string) error {
	if cfg.Apache.IncludeFile == "" {
		m.apacheErr = "external 模式需要配置 apache.include_file"
		return fmt.Errorf("%s", m.apacheErr)
	}
	var content string
	if enabled {
		if cfg.Apache.HTTPSEnabled && certFile == "" {
			cfg.Apache.HTTPSEnabled = false
		}
		var b bytes.Buffer
		b.WriteString("### 此文件由 svn-server-next 自动生成，请勿手动修改\n")
		appendListenDirectives(&b, cfg)
		fmt.Fprintf(&b, "LogFormat \"%%t %%u %%h \\\"%%U\\\" \\\"%%{SVN-ACTION}e\\\"\" svnaction\nCustomLog %s svnaction env=SVN-ACTION\n", q(filepath.Join(m.logDir(), apacheSVNActionLogName)))
		b.WriteString(m.siteConf(cfg, certFile, keyFile))
		content = b.String()
	} else {
		content = "### 此文件由 svn-server-next 自动生成：HTTP/HTTPS 协议已关闭\n"
	}
	old, _ := os.ReadFile(cfg.Apache.IncludeFile)
	if string(old) == content {
		return nil
	}
	if err := m.app.WriteFile(cfg.Apache.IncludeFile, []byte(content), 0o644); err != nil {
		return err
	}
	if out, err := runCmd(30*time.Second, cfg.Apache.TestCommand...); err != nil {
		_ = os.WriteFile(cfg.Apache.IncludeFile, old, 0o644)
		if out == "" {
			out = err.Error()
		}
		m.apacheErr = "Apache 配置校验失败，已回滚: " + out
		m.app.Alert("error", "apache", m.apacheErr)
		return fmt.Errorf("%s", m.apacheErr)
	}
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		var out string
		if out, err = runCmd(60*time.Second, cfg.Apache.ReloadCommand...); err == nil {
			m.app.ResolveAlerts("apache")
			return nil
		} else {
			err = fmt.Errorf("Apache 重载失败: %s %v", out, err)
		}
		time.Sleep(time.Second)
	}
	_ = os.WriteFile(cfg.Apache.IncludeFile, old, 0o644)
	_, _ = runCmd(60*time.Second, cfg.Apache.ReloadCommand...)
	m.apacheErr = err.Error() + "（已回滚配置）"
	m.app.Alert("error", "apache", m.apacheErr)
	return err
}
