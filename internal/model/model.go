// Package model defines the metadata tables and database bootstrap.
package model

import (
	"time"
)

// SysUser is a Web platform administrator.
type SysUser struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Username     string     `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash string     `gorm:"size:128;not null" json:"-"`
	Role         string     `gorm:"size:16;not null;default:admin" json:"role"` // admin | viewer (read-only)
	Enabled      bool       `gorm:"not null;default:true" json:"enabled"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	LastLoginIP  string     `gorm:"size:64" json:"last_login_ip"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (SysUser) TableName() string { return "sys_user" }

// SysSession stores Web login sessions of platform administrators.
type SysSession struct {
	ID        uint      `gorm:"primaryKey"`
	TokenHash string    `gorm:"size:64;uniqueIndex;not null"`
	UserID    uint      `gorm:"not null;index"`
	Username  string    `gorm:"size:64;not null"`
	IP        string    `gorm:"size:64"`
	ExpiresAt time.Time `gorm:"index"`
	CreatedAt time.Time
}

func (SysSession) TableName() string { return "sys_session" }

// SvnAccount is an SVN access account shared by svnserve (passwd) and Apache (htpasswd).
type SvnAccount struct {
	ID       uint   `gorm:"primaryKey" json:"id"`
	Username string `gorm:"size:64;uniqueIndex;not null" json:"username"`
	FullName string `gorm:"size:128" json:"full_name"`
	Email    string `gorm:"size:128" json:"email"`
	Enabled  bool   `gorm:"not null;default:true" json:"enabled"`
	// PasswordHash is bcrypt ($2y$) for htpasswd; PasswordEnc is AES-GCM encrypted plaintext required by svnserve passwd.
	PasswordHash string     `gorm:"size:128;not null" json:"-"`
	PasswordEnc  string     `gorm:"size:512;not null" json:"-"`
	PasswordAt   *time.Time `json:"password_at"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	Remark       string     `gorm:"size:255" json:"remark"`
	Groups       []SvnGroup `gorm:"many2many:svn_group_member;" json:"groups"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (SvnAccount) TableName() string { return "svn_account" }

type SvnGroup struct {
	ID          uint         `gorm:"primaryKey" json:"id"`
	Name        string       `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Description string       `gorm:"size:255" json:"description"`
	Members     []SvnAccount `gorm:"many2many:svn_group_member;" json:"members"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

func (SvnGroup) TableName() string { return "svn_group" }

type SvnRepo struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"size:128;uniqueIndex;not null" json:"name"`
	Description string `gorm:"size:255" json:"description"`
	Path        string `gorm:"size:512;not null" json:"path"`
	Enabled     bool   `gorm:"not null;default:true" json:"enabled"`
	// External marks a repository kept in its original directory (outside the configured
	// repos_dir). svnserve/Apache reach every repository through the internal serve root,
	// so no link is ever created inside repos_dir itself.
	External bool `gorm:"not null;default:false" json:"external"`
	// Per-repository protocol switches, effective only when the global protocol is on.
	SvnEnabled  bool `gorm:"not null;default:true" json:"svn_enabled"`
	HTTPEnabled bool `gorm:"not null;default:true" json:"http_enabled"`
	// AllowRevpropChange is the built-in pre-revprop-change policy (only svn:log edits) when no custom script is enabled.
	AllowRevpropChange bool      `gorm:"not null;default:false" json:"allow_revprop_change"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func (SvnRepo) TableName() string { return "svn_repo" }

const (
	SubjectUser  = "user"
	SubjectGroup = "group"
	// SubjectAll maps to "*". Both protocols always require authentication, so this means all logged-in accounts.
	SubjectAll = "all"

	AccessNone = "none"
	AccessRead = "r"
	AccessRW   = "rw"
)

type SvnRepoPermission struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	RepoID      uint      `gorm:"not null;index;uniqueIndex:uk_perm" json:"repo_id"`
	Path        string    `gorm:"size:512;not null;uniqueIndex:uk_perm" json:"path"`
	SubjectType string    `gorm:"size:16;not null;uniqueIndex:uk_perm" json:"subject_type"`
	SubjectID   uint      `gorm:"not null;default:0;uniqueIndex:uk_perm" json:"subject_id"`
	Access      string    `gorm:"size:8;not null" json:"access"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (SvnRepoPermission) TableName() string { return "svn_repo_permission" }

type SvnRepoHook struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	RepoID      uint   `gorm:"not null;uniqueIndex:uk_hook" json:"repo_id"`
	HookType    string `gorm:"size:32;not null;uniqueIndex:uk_hook" json:"hook_type"`
	Enabled     bool   `gorm:"not null;default:false" json:"enabled"`
	Interpreter string `gorm:"size:32;not null" json:"interpreter"`
	Script      string `gorm:"type:text" json:"script"`
	TimeoutSec  int    `gorm:"not null;default:30" json:"timeout_sec"`
	// Secrets is a comma separated list of secret names exposed as SECRET_<NAME> env vars.
	Secrets    string    `gorm:"size:512" json:"secrets"`
	TemplateID uint      `json:"template_id"`
	Version    int       `gorm:"not null;default:0" json:"version"`
	UpdatedBy  string    `gorm:"size:64" json:"updated_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (SvnRepoHook) TableName() string { return "svn_repo_hook" }

type SvnHookHistory struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	HookID      uint      `gorm:"not null;index" json:"hook_id"`
	Version     int       `gorm:"not null" json:"version"`
	Interpreter string    `gorm:"size:32" json:"interpreter"`
	Script      string    `gorm:"type:text" json:"script"`
	Comment     string    `gorm:"size:255" json:"comment"`
	CreatedBy   string    `gorm:"size:64" json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

func (SvnHookHistory) TableName() string { return "svn_hook_history" }

type SvnHookRunLog struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	RepoID     uint      `gorm:"index" json:"repo_id"`
	RepoName   string    `gorm:"size:128" json:"repo_name"`
	HookType   string    `gorm:"size:32;index" json:"hook_type"`
	SvnUser    string    `gorm:"size:64" json:"svn_user"`
	Args       string    `gorm:"type:text" json:"args"`
	Stdin      string    `gorm:"type:text" json:"stdin"`
	Stdout     string    `gorm:"type:text" json:"stdout"`
	Stderr     string    `gorm:"type:text" json:"stderr"`
	ExitCode   int       `json:"exit_code"`
	DurationMs int64     `json:"duration_ms"`
	TimedOut   bool      `json:"timed_out"`
	DryRun     bool      `gorm:"index" json:"dry_run"`
	Builtin    bool      `json:"builtin"` // decided by built-in policy instead of a user script
	CreatedAt  time.Time `gorm:"index" json:"created_at"`
}

func (SvnHookRunLog) TableName() string { return "svn_hook_run_log" }

// HookTemplate is a platform-level hook template referenced by repositories.
type HookTemplate struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Key         string    `gorm:"size:64;uniqueIndex" json:"key"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	Category    string    `gorm:"size:32" json:"category"`
	HookTypes   string    `gorm:"size:255" json:"hook_types"` // comma separated suitable hook types
	Description string    `gorm:"size:512" json:"description"`
	Interpreter string    `gorm:"size:32" json:"interpreter"`
	Script      string    `gorm:"type:text" json:"script"`
	Secrets     string    `gorm:"size:255" json:"secrets"` // secrets the template expects
	Builtin     bool      `json:"builtin"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (HookTemplate) TableName() string { return "svn_hook_template" }

// SvnSecret is metadata of an encrypted secret; the value lives in secret_dir/<name>.enc.
type SvnSecret struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Description string    `gorm:"size:255" json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (SvnSecret) TableName() string { return "svn_secret" }

type SvnBackupTask struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	RepoID    uint       `gorm:"not null;uniqueIndex" json:"repo_id"`
	Cron      string     `gorm:"size:256;not null" json:"cron"`
	Enabled   bool       `gorm:"not null;default:true" json:"enabled"`
	Keep      int        `gorm:"not null;default:7" json:"keep"`
	Mode      string     `gorm:"size:16;not null;default:full" json:"mode"` // full | incremental
	StorageID uint       `gorm:"index" json:"storage_id"`                   // selected backup path; 0 means the default path
	LastRunAt *time.Time `json:"last_run_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (SvnBackupTask) TableName() string { return "svn_backup_task" }

const (
	BackupRunning = "running"
	BackupSuccess = "success"
	BackupFailed  = "failed"

	BackupKindFull        = "full"
	BackupKindIncremental = "incremental"
)

type SvnBackupRecord struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	RepoID       uint       `gorm:"index" json:"repo_id"`
	RepoName     string     `gorm:"size:128" json:"repo_name"`
	Trigger      string     `gorm:"size:16" json:"trigger"`                    // manual | scheduled
	Kind         string     `gorm:"size:16;not null;default:full" json:"kind"` // full | incremental
	File         string     `gorm:"size:1024" json:"file"`
	StorageID    uint       `gorm:"index" json:"storage_id"`
	Size         int64      `json:"size"`
	Revision     int64      `json:"revision"`      // youngest revision included in this dump
	BaseRevision int64      `json:"base_revision"` // incremental dumps continue from this revision
	Status       string     `gorm:"size:16" json:"status"`
	Message      string     `gorm:"type:text" json:"message"`
	Operator     string     `gorm:"size:64" json:"operator"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
}

func (SvnBackupRecord) TableName() string { return "svn_backup_record" }

// SysBackupStorage is one named backup destination. Exactly one row is the default path.
type SysBackupStorage struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:128" json:"name"`
	IsDefault   bool      `gorm:"index;not null;default:false" json:"is_default"`
	Protocol    string    `gorm:"size:16;not null;default:local" json:"protocol"`
	Path        string    `gorm:"size:1024;not null" json:"path"`
	Host        string    `gorm:"size:255" json:"host"`
	Port        int       `json:"port"`
	Share       string    `gorm:"size:128" json:"share"`
	Domain      string    `gorm:"size:128" json:"domain"`
	Username    string    `gorm:"size:128" json:"username"`
	PasswordEnc string    `gorm:"size:1024" json:"-"`
	InsecureTLS bool      `json:"insecure_tls"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (SysBackupStorage) TableName() string { return "sys_backup_storage" }

type SslCert struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:128;not null" json:"name"`
	Domains   string    `gorm:"size:1024" json:"domains"` // comma separated
	Source    string    `gorm:"size:16" json:"source"`    // upload | acme
	Issuer    string    `gorm:"size:255" json:"issuer"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	CertFile  string    `gorm:"size:512" json:"-"`
	KeyFile   string    `gorm:"size:512" json:"-"`
	Bound     bool      `gorm:"not null;default:false" json:"bound"`
	AutoRenew bool      `gorm:"not null;default:false" json:"auto_renew"`
	// Status: valid | expiring | expired | pending | error
	Status      string     `gorm:"size:16" json:"status"`
	Message     string     `gorm:"type:text" json:"message"`
	LastRenewAt *time.Time `json:"last_renew_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (SslCert) TableName() string { return "ssl_cert" }

type AcmeAccount struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Email        string    `gorm:"size:128;uniqueIndex;not null" json:"email"`
	CAType       string    `gorm:"size:64;not null;default:Let's Encrypt" json:"ca_type"` // Let's Encrypt | ZeroSSL | custom
	KeyType      string    `gorm:"size:32;not null;default:RSA2048" json:"key_type"`
	DirectoryURL string    `gorm:"size:512" json:"directory_url"`
	PrivateKey   string    `gorm:"type:text" json:"private_key"`  // encrypted PEM
	Registration string    `gorm:"type:text" json:"registration"` // serialized registration resource
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (AcmeAccount) TableName() string { return "acme_account" }

type DnsAccount struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Name         string    `gorm:"size:128;uniqueIndex;not null" json:"name"`
	ProviderType string    `gorm:"size:64;not null" json:"provider_type"` // 阿里云 | 腾讯云 | Cloudflare 等
	AccessKey    string    `gorm:"size:512" json:"access_key"`            // encrypted
	SecretKey    string    `gorm:"size:512" json:"secret_key"`            // encrypted
	Config       string    `gorm:"type:text" json:"config"`               // 其他配置 JSON
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (DnsAccount) TableName() string { return "dns_account" }

type SysAuditLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Actor     string    `gorm:"size:64;index" json:"actor"`
	ActorType string    `gorm:"size:16" json:"actor_type"` // admin | svn | system
	Category  string    `gorm:"size:32;index" json:"category"`
	Action    string    `gorm:"size:64" json:"action"`
	Target    string    `gorm:"size:255" json:"target"`
	Detail    string    `gorm:"type:text" json:"detail"`
	IP        string    `gorm:"size:64" json:"ip"`
	Success   bool      `json:"success"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	// Fingerprint deduplicates SVN client operations imported from access logs.
	Fingerprint *string `gorm:"size:191;uniqueIndex" json:"-"`
}

func (SysAuditLog) TableName() string { return "sys_audit_log" }

// SysAlert records service anomalies and certificate expiry warnings shown on the dashboard.
type SysAlert struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	Level      string     `gorm:"size:16" json:"level"` // warning | error
	Source     string     `gorm:"size:32;index" json:"source"`
	Message    string     `gorm:"type:text" json:"message"`
	Resolved   bool       `gorm:"index" json:"resolved"`
	Read       bool       `gorm:"column:is_read;index;default:false" json:"read"`
	ReadAt     *time.Time `json:"read_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
	ResolvedBy string     `gorm:"size:64" json:"resolved_by"`
	CreatedAt  time.Time  `gorm:"index" json:"created_at"`
}

func (SysAlert) TableName() string { return "sys_alert" }

func All() []any {
	return []any{
		&SysUser{}, &SysSession{}, &SvnAccount{}, &SvnGroup{}, &SvnRepo{}, &SvnRepoPermission{},
		&SvnRepoHook{}, &SvnHookHistory{}, &SvnHookRunLog{}, &HookTemplate{}, &SvnSecret{},
		&SvnBackupTask{}, &SvnBackupRecord{}, &SysBackupStorage{}, &SslCert{}, &AcmeAccount{}, &DnsAccount{}, &SysAuditLog{}, &SysAlert{},
	}
}
