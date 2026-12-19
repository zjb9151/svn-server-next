// Package core holds the business logic shared by the HTTP API, scheduler and hook-runner.
package core

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/zjb9151/svn-server-next/internal/bundle"
	"github.com/zjb9151/svn-server-next/internal/config"
	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/secret"
	"github.com/zjb9151/svn-server-next/internal/svn"
)

type App struct {
	Cfg    *config.Store
	DB     *gorm.DB
	Box    *secret.Box
	SVN    *svn.Client
	ExeBin string // absolute path of the running svn-server-next binary, used by hook entry scripts

	syncMu    sync.Mutex
	backupMu  sync.Mutex
	backupRun map[uint]bool
	sched     *Scheduler

	// Services is set by the server (service manager); nil inside hook-runner.
	Services ServiceController

	// Bundle is the Subversion/Apache runtime embedded in the binary; nil when the build has none.
	Bundle *bundle.Runtime
}

// UsingBundle reports whether the embedded runtime is active for the given configuration.
func (a *App) UsingBundle(cfg config.Config) bool { return a.Bundle != nil && cfg.SVN.UseBundled }

// SVNBinDir returns the Subversion directory that should be used for the given configuration.
func (a *App) SVNBinDir(cfg config.Config) string {
	if a.UsingBundle(cfg) {
		return a.Bundle.SVNBin
	}
	return cfg.SVN.BinDir
}

// ApacheConfig returns the Apache settings with bundled program paths filled in (managed mode only).
func (a *App) ApacheConfig(cfg config.Config) config.ApacheConfig {
	ac := cfg.Apache
	if a.UsingBundle(cfg) && ac.Mode == "managed" {
		ac.Binary = a.Bundle.ApacheBinary
		ac.ServerRoot = a.Bundle.ApacheRoot
		ac.Modules = a.Bundle.Modules
	}
	return ac
}

// RefreshSVN points the svn client at the directory selected by the current configuration.
func (a *App) RefreshSVN() { a.SVN.BinDir = a.SVNBinDir(a.Cfg.Get()) }

// ServiceController is implemented by the service manager.
type ServiceController interface {
	Apply() error
}

func New(cfg *config.Store, db *gorm.DB, box *secret.Box, exe string) *App {
	return &App{
		Cfg:       cfg,
		DB:        db,
		Box:       box,
		SVN:       &svn.Client{BinDir: cfg.Get().SVN.BinDir},
		ExeBin:    exe,
		backupRun: map[uint]bool{},
	}
}

// Actor identifies who performed an operation, for audit logging.
type Actor struct {
	Name string
	Type string // admin | system
	IP   string
}

var System = Actor{Name: "system", Type: "system"}

func (a *App) Audit(act Actor, category, action, target, detail string, ok bool) {
	rec := model.SysAuditLog{
		Actor: act.Name, ActorType: act.Type, Category: category, Action: action,
		Target: target, Detail: detail, IP: act.IP, Success: ok,
	}
	if err := a.DB.Create(&rec).Error; err != nil {
		slog.Error("写入审计日志失败", "err", err)
	}
}

// Alert records an alert (deduplicated while unresolved) and pushes it to the configured webhook.
func (a *App) Alert(level, source, msg string) {
	var n int64
	a.DB.Model(&model.SysAlert{}).Where("source = ? AND message = ? AND resolved = ?", source, msg, false).Count(&n)
	if n > 0 {
		return
	}
	a.DB.Create(&model.SysAlert{Level: level, Source: source, Message: msg})
	slog.Warn("告警", "source", source, "msg", msg)
	if url := a.Cfg.Get().Alert.WebhookURL; url != "" {
		go func() {
			body, _ := json.Marshal(map[string]any{"level": level, "source": source, "message": msg, "time": time.Now().Format(time.RFC3339)})
			cl := &http.Client{Timeout: 10 * time.Second}
			resp, err := cl.Post(url, "application/json", bytes.NewReader(body))
			if err != nil {
				slog.Warn("告警推送失败", "err", err)
				return
			}
			resp.Body.Close()
		}()
	}
}

// ResolveAlerts marks alerts of a source as resolved once the condition clears.
func (a *App) ResolveAlerts(source string) {
	a.DB.Model(&model.SysAlert{}).Where("source = ? AND resolved = ?", source, false).Update("resolved", true)
}
