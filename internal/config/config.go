// Package config loads and persists the main yaml configuration file.
package config

import (
	"fmt"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server     ServerConfig     `yaml:"server" json:"server"`
	Network    NetworkConfig    `yaml:"network" json:"network"`
	Log        LogConfig        `yaml:"log" json:"log"`
	Storage    StorageConfig    `yaml:"storage" json:"storage"`
	Database   DatabaseConfig   `yaml:"database" json:"database"`
	SVN        SVNConfig        `yaml:"svn" json:"svn"`
	Svnserve   SvnserveConfig   `yaml:"svnserve" json:"svnserve"`
	Apache     ApacheConfig     `yaml:"apache" json:"apache"`
	Components ComponentsConfig `yaml:"components" json:"components"`
	Runtime    RuntimeConfig    `yaml:"runtime" json:"runtime"`
	ACME       ACMEConfig       `yaml:"acme" json:"acme"`
	Hooks      HooksConfig      `yaml:"hooks" json:"hooks"`
	Retention  RetentionConfig  `yaml:"retention" json:"retention"`
	Alert      AlertConfig      `yaml:"alert" json:"alert"`
}

// ComponentsConfig controls optional online installation/update of third-party components.
type ComponentsConfig struct {
	// DownloadMirror is an optional URL prefix tried when the primary download fails,
	// e.g. https://gh-proxy.com/ for GitHub-hosted archives.
	DownloadMirror string `yaml:"download_mirror" json:"download_mirror"`
}

type AlertConfig struct {
	// WebhookURL receives JSON POSTs for service failures and certificate expiry. Empty disables push.
	WebhookURL string `yaml:"webhook_url" json:"webhook_url"`
}

// NetworkConfig holds settings shared by every protocol service.
// ListenHost is the local IP used by both svnserve (svn://) and Apache (http/https):
// "0.0.0.0" (or empty) binds all IPv4 interfaces, "::" all interfaces, or a specific
// local address restricts both protocols to that interface.
// LocationPath is the URL prefix shared by svn:// and http(s):// checkout URLs, e.g. /svn.
type NetworkConfig struct {
	ListenHost   string `yaml:"listen_host" json:"listen_host"`
	LocationPath string `yaml:"location_path" json:"location_path"`
}

type ServerConfig struct {
	Listen                string `yaml:"listen" json:"listen"`
	SessionTimeoutMinutes int    `yaml:"session_timeout_minutes" json:"session_timeout_minutes"`
	// Autostart keeps the Web management service registered to start at boot/logon.
	Autostart bool `yaml:"autostart" json:"autostart"`
	// InitAdminPassword is only used when no admin exists yet. Empty means a random one is generated and logged.
	InitAdminPassword string `yaml:"init_admin_password" json:"-"`
	// PublicHost is deprecated: apache.server_name is now the single "site domain" setting
	// used for Apache ServerName, checkout URLs and the SVN realm. Kept only so old
	// config.yaml files migrate on load; it is never written back.
	PublicHost string `yaml:"public_host,omitempty" json:"-"`
}

type LogConfig struct {
	Level      string `yaml:"level" json:"level"`
	File       string `yaml:"file" json:"file"`
	MaxSizeMB  int    `yaml:"max_size_mb" json:"max_size_mb"`
	MaxBackups int    `yaml:"max_backups" json:"max_backups"`
	MaxAgeDays int    `yaml:"max_age_days" json:"max_age_days"`
}

type StorageConfig struct {
	DataDir   string `yaml:"data_dir" json:"data_dir"`
	ReposDir  string `yaml:"repos_dir" json:"repos_dir"`
	BackupDir string `yaml:"backup_dir" json:"backup_dir"`
	CertDir   string `yaml:"cert_dir" json:"cert_dir"`
	SecretDir string `yaml:"secret_dir" json:"secret_dir"`
}

type DatabaseConfig struct {
	// Driver: sqlite | mysql | postgres
	Driver string `yaml:"driver" json:"driver"`
	// DSN for mysql/postgres; for sqlite a file path (default <data_dir>/svn-server-next.db).
	DSN string `yaml:"dsn" json:"-"`
}

type SVNConfig struct {
	// BinDir containing svnadmin/svnlook/svn/svnserve. Empty means use PATH.
	BinDir string `yaml:"bin_dir" json:"bin_dir"`
	// Realm is derived from apache.server_name (see applyDefaults) and is no longer a
	// separate setting; kept in the file for readers that inspect svn.realm.
	Realm string `yaml:"realm" json:"realm"`
}

type SvnserveConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
	Port    int  `yaml:"port" json:"port"`
	// ListenHost is deprecated: network.listen_host is now the bind address shared with
	// Apache. It is only read so older config.yaml files migrate on load and never written back.
	ListenHost string `yaml:"listen_host,omitempty" json:"-"`
}

type ApacheModule struct {
	Name string `yaml:"name" json:"name"`
	File string `yaml:"file" json:"file"`
}

type ApacheConfig struct {
	HTTPEnabled  bool   `yaml:"http_enabled" json:"http_enabled"`
	HTTPPort     int    `yaml:"http_port" json:"http_port"`
	HTTPSEnabled bool   `yaml:"https_enabled" json:"https_enabled"`
	HTTPSPort    int    `yaml:"https_port" json:"https_port"`
	ForceHTTPS   bool   `yaml:"force_https" json:"force_https"`
	ServerName   string `yaml:"server_name" json:"server_name"`
	// LocationPath is deprecated: network.location_path is now the shared URL prefix
	// for svn:// and http(s)://. It is only read so older config.yaml files migrate
	// on load and is never written back.
	LocationPath string `yaml:"location_path,omitempty" json:"location_path,omitempty"`
	// Mode: managed (svn-server-next runs httpd with a generated config) or external
	// (config is written to IncludeFile and ReloadCommand is executed).
	Mode          string         `yaml:"mode" json:"mode"`
	Binary        string         `yaml:"binary" json:"binary"`
	ServerRoot    string         `yaml:"server_root" json:"server_root"`
	Modules       []ApacheModule `yaml:"modules" json:"modules"`
	IncludeFile   string         `yaml:"include_file" json:"include_file"`
	ReloadCommand []string       `yaml:"reload_command" json:"reload_command"`
	TestCommand   []string       `yaml:"test_command" json:"test_command"`
}

type RuntimeConfig struct {
	// RunUser/RunGroup: identity used for svnserve/httpd and repository files (Linux, when started as root).
	RunUser  string `yaml:"run_user" json:"run_user"`
	RunGroup string `yaml:"run_group" json:"run_group"`
}

type ACMEConfig struct {
	// Enabled=false for offline environments: only manual upload is available.
	Enabled         bool   `yaml:"enabled" json:"enabled"`
	Email           string `yaml:"email" json:"email"`
	DirectoryURL    string `yaml:"directory_url" json:"directory_url"`
	RenewBeforeDays int    `yaml:"renew_before_days" json:"renew_before_days"`
	AlertBeforeDays int    `yaml:"alert_before_days" json:"alert_before_days"`
}

type HooksConfig struct {
	DefaultTimeoutSeconds int `yaml:"default_timeout_seconds" json:"default_timeout_seconds"`
	MaxOutputKB           int `yaml:"max_output_kb" json:"max_output_kb"`
	// DefaultAllowRevpropChange: default policy for new repositories (allow editing svn:log).
	DefaultAllowRevpropChange bool `yaml:"default_allow_revprop_change" json:"default_allow_revprop_change"`
}

type RetentionConfig struct {
	AuditLogDays      int `yaml:"audit_log_days" json:"audit_log_days"`
	HookLogDays       int `yaml:"hook_log_days" json:"hook_log_days"`
	BackupKeepDefault int `yaml:"backup_keep_default" json:"backup_keep_default"`
}

func Default() *Config {
	c := &Config{
		Server:   ServerConfig{Listen: ":8080", SessionTimeoutMinutes: 120},
		Network:  NetworkConfig{ListenHost: "0.0.0.0", LocationPath: "/svn"},
		Log:      LogConfig{Level: "info", MaxSizeMB: 50, MaxBackups: 10, MaxAgeDays: 30},
		Storage:  StorageConfig{DataDir: "data"},
		Database: DatabaseConfig{Driver: "sqlite"},
		SVN:      SVNConfig{Realm: "svn-server-next"},
		Svnserve: SvnserveConfig{Enabled: true, Port: 3690},
		Apache: ApacheConfig{
			HTTPEnabled: false, HTTPPort: 80, HTTPSEnabled: false, HTTPSPort: 443,
			Mode: "managed", ServerName: "localhost",
		},
		ACME:      ACMEConfig{DirectoryURL: "https://acme-v02.api.letsencrypt.org/directory", RenewBeforeDays: 30, AlertBeforeDays: 15},
		Hooks:     HooksConfig{DefaultTimeoutSeconds: 30, MaxOutputKB: 64},
		Retention: RetentionConfig{AuditLogDays: 180, HookLogDays: 30, BackupKeepDefault: 7},
	}
	if runtime.GOOS == "linux" {
		c.Apache.Binary = "/usr/sbin/apache2"
		c.Apache.ServerRoot = "/etc/apache2"
		// Only list modules that physically exist: the settings page reports what was
		// actually detected, and ResolveApache re-discovers them after an install.
		c.Apache.Modules = ModulesFromDir("/usr/lib/apache2/modules", ApacheModuleNames())
	} else {
		c.Apache.Binary = "httpd"
	}
	return c
}

// NormalizeListenHost trims the configured bind address and turns empty into the
// wildcard "0.0.0.0" so both svnserve and Apache always receive an explicit address.
func NormalizeListenHost(host string) string {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if h == "" {
		return "0.0.0.0"
	}
	return h
}

// ListenAll reports whether the configured bind address accepts connections on every
// interface ("" / "0.0.0.0" / "::").
func ListenAll(host string) bool {
	h := NormalizeListenHost(host)
	if h == "0.0.0.0" || h == "::" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsUnspecified()
}

// HostPort renders host:port for a specific address, bracketing IPv6 literals.
func HostPort(host string, port int) string {
	return net.JoinHostPort(NormalizeListenHost(host), fmt.Sprintf("%d", port))
}

// ListenDirective returns the value for an Apache "Listen" directive: the bare port for
// a wildcard address (Apache's own notation for every interface) or host:port otherwise.
func ListenDirective(host string, port int) string {
	if ListenAll(host) {
		return fmt.Sprintf("%d", port)
	}
	return HostPort(host, port)
}

// VirtualHostAddr returns the address for "<VirtualHost ...>": "*:<port>" for a wildcard
// address, host:port for a specific one.
func VirtualHostAddr(host string, port int) string {
	if ListenAll(host) {
		return fmt.Sprintf("*:%d", port)
	}
	return HostPort(host, port)
}

// ProbeHost returns a loopback address usable for checking that a service bound to the
// configured address is listening.
func ProbeHost(host string) string {
	if ListenAll(host) {
		return "127.0.0.1"
	}
	return NormalizeListenHost(host)
}

// NormalizeLocationPath trims the shared repository URL prefix and turns empty into "/svn".
func NormalizeLocationPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, `/`))
	if p == "" {
		return "/svn"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == "" {
		return "/svn"
	}
	return cleaned
}

// AccessPathPrefix returns the shared URL prefix without a trailing slash, e.g. "/svn".
func (c Config) AccessPathPrefix() string {
	p := strings.TrimSpace(c.Network.LocationPath)
	if p == "" {
		p = c.Apache.LocationPath
	}
	return strings.TrimRight(NormalizeLocationPath(p), "/")
}

// ValidateLocationPath checks the shared repository URL prefix used by svn:// and http(s)://.
func ValidateLocationPath(p string) error {
	raw := strings.TrimSpace(strings.ReplaceAll(p, `\`, `/`))
	if raw == "" {
		raw = "/svn"
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	if raw == "/" {
		return fmt.Errorf("访问路径前缀必须以 / 开头，且不能为根路径")
	}
	for _, seg := range strings.Split(strings.Trim(raw, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `:*?"<>|`) {
			return fmt.Errorf("访问路径前缀无效: %s", p)
		}
	}
	n := NormalizeLocationPath(p)
	if n == "/" || !strings.HasPrefix(n, "/") {
		return fmt.Errorf("访问路径前缀必须以 / 开头，且不能为根路径")
	}
	return nil
}

// ValidateListenHost checks the shared bind address used by svnserve and Apache.
// An IP literal (v4 or v6) or a resolvable host name is accepted; a port, space or path
// is not, because the address is combined with each protocol's own port.
func ValidateListenHost(host string) error {
	h := NormalizeListenHost(host)
	if ip := net.ParseIP(h); ip != nil {
		return nil
	}
	if strings.ContainsAny(h, "/\\ :@") {
		return fmt.Errorf("network.listen_host 无效: %q（请填写本机 IP 地址，或 0.0.0.0 表示监听全部网卡，不要带端口）", host)
	}
	return nil
}

// RealmForHost derives the SVN authentication realm from the site domain.
// A configured domain is used verbatim; the placeholder "localhost" keeps the
// historical default so existing clients keep their cached credentials.
func RealmForHost(host string) string {
	h := strings.TrimSpace(host)
	if h == "" || strings.EqualFold(h, "localhost") {
		return "svn-server-next"
	}
	if hostPart, _, err := net.SplitHostPort(h); err == nil {
		h = hostPart
	}
	h = strings.Trim(h, "[]")
	if h == "" {
		return "svn-server-next"
	}
	return h
}

func (c *Config) applyDefaults(baseDir string) {
	d := Default()
	abs := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(baseDir, p)
	}
	if c.Server.Listen == "" {
		c.Server.Listen = d.Server.Listen
	}
	if c.Server.SessionTimeoutMinutes <= 0 {
		c.Server.SessionTimeoutMinutes = d.Server.SessionTimeoutMinutes
	}
	// The bind address is shared by svnserve and Apache. Older files kept it under
	// svnserve.listen_host, so migrate that value once and drop the duplicate; an
	// explicitly configured network.listen_host always wins.
	if h := strings.TrimSpace(c.Svnserve.ListenHost); h != "" {
		if strings.TrimSpace(c.Network.ListenHost) == "" {
			c.Network.ListenHost = h
		}
		c.Svnserve.ListenHost = ""
	}
	c.Network.ListenHost = NormalizeListenHost(c.Network.ListenHost)
	// The URL prefix used to live under apache.location_path. Promote that value
	// when network.location_path is empty so older installations keep their prefix
	// for both svn:// and http(s)://.
	if strings.TrimSpace(c.Network.LocationPath) == "" {
		c.Network.LocationPath = c.Apache.LocationPath
	}
	c.Network.LocationPath = NormalizeLocationPath(c.Network.LocationPath)
	c.Apache.LocationPath = ""
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	if c.Log.MaxSizeMB <= 0 {
		c.Log.MaxSizeMB = d.Log.MaxSizeMB
	}
	if c.Storage.DataDir == "" {
		c.Storage.DataDir = d.Storage.DataDir
	}
	c.Storage.DataDir = abs(c.Storage.DataDir)
	def := func(p *string, sub string) {
		if *p == "" {
			*p = filepath.Join(c.Storage.DataDir, sub)
		}
		*p = abs(*p)
	}
	def(&c.Storage.ReposDir, "repos")
	def(&c.Storage.BackupDir, "backups")
	def(&c.Storage.CertDir, "certs")
	def(&c.Storage.SecretDir, "secrets")
	def(&c.Log.File, filepath.Join("logs", "svn-server-next.log"))
	if c.Database.Driver == "" {
		c.Database.Driver = "sqlite"
	}
	if c.Database.Driver == "sqlite" {
		def(&c.Database.DSN, "svn-server-next.db")
	}
	// The site domain (apache.server_name) is the single "access address" setting:
	// it drives Apache ServerName, checkout URLs and the SVN authentication realm.
	// Migrate the old server.public_host value into it, then drop the duplicate.
	if h := strings.TrimSpace(c.Server.PublicHost); h != "" {
		if s := strings.TrimSpace(c.Apache.ServerName); s == "" || strings.EqualFold(s, "localhost") {
			c.Apache.ServerName = h
		}
		c.Server.PublicHost = ""
	}
	c.Apache.ServerName = strings.TrimSpace(c.Apache.ServerName)
	if c.Apache.ServerName == "" {
		c.Apache.ServerName = "localhost"
	}
	c.SVN.Realm = RealmForHost(c.Apache.ServerName)
	if c.Svnserve.Port <= 0 {
		c.Svnserve.Port = 3690
	}
	if c.Apache.HTTPPort <= 0 {
		c.Apache.HTTPPort = 80
	}
	if c.Apache.HTTPSPort <= 0 {
		c.Apache.HTTPSPort = 443
	}
	if c.Apache.Mode == "" {
		c.Apache.Mode = "managed"
	}
	// Binaries and modules are no longer bundled: normalise the configured paths and
	// discover what is actually present on disk instead of pointing at missing files.
	c.SVN.BinDir = NormalizeSVNBinDir(c.SVN.BinDir)
	if c.Apache.Mode == "managed" {
		c.Apache = ResolveApache(c.Apache)
		if c.Apache.Binary == "" {
			c.Apache.Binary = d.Apache.Binary
		}
	} else if c.Apache.Binary == "" {
		c.Apache.Binary = d.Apache.Binary
	}
	if c.ACME.DirectoryURL == "" {
		c.ACME.DirectoryURL = d.ACME.DirectoryURL
	}
	if c.ACME.RenewBeforeDays <= 0 {
		c.ACME.RenewBeforeDays = 30
	}
	if c.ACME.AlertBeforeDays <= 0 {
		c.ACME.AlertBeforeDays = 15
	}
	if c.Hooks.DefaultTimeoutSeconds <= 0 {
		c.Hooks.DefaultTimeoutSeconds = 30
	}
	if c.Hooks.MaxOutputKB <= 0 {
		c.Hooks.MaxOutputKB = 64
	}
	if c.Retention.AuditLogDays <= 0 {
		c.Retention.AuditLogDays = 180
	}
	if c.Retention.HookLogDays <= 0 {
		c.Retention.HookLogDays = 30
	}
	if c.Retention.BackupKeepDefault <= 0 {
		c.Retention.BackupKeepDefault = 7
	}
}

// Validate checks values that can be edited from the Web UI.
func (c *Config) Validate() error {
	ports := map[string]int{"svnserve.port": c.Svnserve.Port, "apache.http_port": c.Apache.HTTPPort, "apache.https_port": c.Apache.HTTPSPort}
	for k, p := range ports {
		if p < 1 || p > 65535 {
			return fmt.Errorf("%s 端口无效: %d", k, p)
		}
	}
	if err := ValidateListenHost(c.Network.ListenHost); err != nil {
		return err
	}
	if err := ValidateLocationPath(c.Network.LocationPath); err != nil {
		return err
	}
	if c.Apache.HTTPEnabled && c.Apache.HTTPSEnabled && c.Apache.HTTPPort == c.Apache.HTTPSPort {
		return fmt.Errorf("HTTP 与 HTTPS 端口不能相同")
	}
	if c.Apache.Mode != "managed" && c.Apache.Mode != "external" {
		return fmt.Errorf("apache.mode 只能是 managed 或 external")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("日志等级无效: %s", c.Log.Level)
	}
	return nil
}

// Store holds the active configuration and persists changes to disk.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  *Config
}

func Load(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cfg := Default()
	data, err := os.ReadFile(abs)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("解析配置文件失败: %w", err)
		}
	case os.IsNotExist(err):
		// first start: write defaults so the operator has a file to edit
	default:
		return nil, err
	}
	raw := *cfg
	// The bind address used to live under svnserve.listen_host. Detect whether the file
	// already carries an explicit network.listen_host; when it does not, the legacy value
	// is promoted so older installations keep their configured interface for both protocols.
	var probe struct {
		Network *struct {
			ListenHost *string `yaml:"listen_host"`
		} `yaml:"network"`
	}
	if err == nil {
		_ = yaml.Unmarshal(data, &probe)
	}
	if probe.Network == nil || probe.Network.ListenHost == nil {
		if h := strings.TrimSpace(cfg.Svnserve.ListenHost); h != "" {
			cfg.Network.ListenHost = h
		}
	}
	var prefixProbe struct {
		Network *struct {
			LocationPath *string `yaml:"location_path"`
		} `yaml:"network"`
	}
	if err == nil {
		_ = yaml.Unmarshal(data, &prefixProbe)
	}
	if prefixProbe.Network == nil || prefixProbe.Network.LocationPath == nil {
		if p := strings.TrimSpace(cfg.Apache.LocationPath); p != "" {
			cfg.Network.LocationPath = p
		}
	}
	cfg.applyDefaults(filepath.Dir(abs))
	AdoptLocalRuntime(cfg)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	s := &Store{path: abs, cfg: cfg}
	if os.IsNotExist(err) {
		if err := s.write(&raw); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Path() string { return s.path }

// Get returns a copy of the current configuration.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := *s.cfg
	c.Apache.Modules = append([]ApacheModule(nil), s.cfg.Apache.Modules...)
	c.Apache.ReloadCommand = append([]string(nil), s.cfg.Apache.ReloadCommand...)
	c.Apache.TestCommand = append([]string(nil), s.cfg.Apache.TestCommand...)
	return c
}

// Update applies fn to a copy, validates and persists it.
func (s *Store) Update(fn func(c *Config)) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := *s.cfg
	fn(&next)
	next.applyDefaults(filepath.Dir(s.path))
	if err := next.Validate(); err != nil {
		return *s.cfg, err
	}
	if err := s.write(&next); err != nil {
		return *s.cfg, err
	}
	s.cfg = &next
	return next, nil
}

func (s *Store) write(c *Config) error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	header := []byte("# svn-server-next 主配置文件。Web 页面保存设置时会重写此文件。\n")
	if err := os.WriteFile(tmp, append(header, data...), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
