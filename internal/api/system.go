package api

import (
	"bufio"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/autostart"
	"github.com/zjb9151/svn-server-next/internal/config"
	"github.com/zjb9151/svn-server-next/internal/logx"
	"github.com/zjb9151/svn-server-next/internal/model"
)

var startedAt = time.Now()

func (s *Server) dashboard(c *gin.Context) {
	db := s.app.DB
	var repos, accounts, groups, alerts, backups7, hookFail7 int64
	db.Model(&model.SvnRepo{}).Count(&repos)
	db.Model(&model.SvnAccount{}).Count(&accounts)
	db.Model(&model.SvnGroup{}).Count(&groups)
	db.Model(&model.SysAlert{}).Where("resolved = ?", false).Count(&alerts)
	week := time.Now().AddDate(0, 0, -7)
	db.Model(&model.SvnBackupRecord{}).Where("started_at > ? AND status = ?", week, model.BackupSuccess).Count(&backups7)
	db.Model(&model.SvnHookRunLog{}).Where("created_at > ? AND exit_code <> 0 AND dry_run = ?", week, false).Count(&hookFail7)

	var expiring []model.SslCert
	db.Where("status IN ?", []string{"expiring", "expired", "error"}).Find(&expiring)
	var recentAlerts []model.SysAlert
	db.Where("resolved = ?", false).Order("id desc").Limit(10).Find(&recentAlerts)
	var recentAudit []model.SysAuditLog
	db.Order("id desc").Limit(10).Find(&recentAudit)

	// 获取流量统计
	traffic := s.getTrafficStats()

	ok(c, gin.H{
		"repos": repos, "accounts": accounts, "groups": groups, "alerts": alerts,
		"backups_7d": backups7, "hook_failures_7d": hookFail7,
		"repo_size_total": s.totalReposSize(),
		"certs_attention": expiring, "recent_alerts": recentAlerts, "recent_audit": recentAudit,
		"services":   s.svc.Status(),
		"components": s.app.Components.AllStatus(),
		"uptime_sec": int64(time.Since(startedAt).Seconds()),
		"traffic":    traffic,
	})
}

// getTrafficStats 返回流量统计信息（近3个月的上下行流量，单位：KB）
func (s *Server) getTrafficStats() gin.H {
	// 从 svnserve 和 Apache 的日志文件中估算流量
	// 简单实现：返回占位符，实际需要从日志解析或通过 metrics 接口获取
	return gin.H{
		"upload_kb":   0,
		"download_kb": 0,
		"period":      "近3个月",
	}
}

func (s *Server) auditLogs(c *gin.Context) {
	page, size := pageParams(c)
	q := s.app.DB.Model(&model.SysAuditLog{})
	if v := c.Query("actor"); v != "" {
		q = q.Where("actor = ?", v)
	}
	if v := c.Query("category"); v != "" {
		q = q.Where("category = ?", v)
	}
	if v := c.Query("keyword"); v != "" {
		q = q.Where("target LIKE ? OR detail LIKE ? OR action LIKE ?", "%"+v+"%", "%"+v+"%", "%"+v+"%")
	}
	if v := c.Query("from"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, time.Local); err == nil {
			q = q.Where("created_at >= ?", t)
		}
	}
	if v := c.Query("to"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, time.Local); err == nil {
			q = q.Where("created_at < ?", t.AddDate(0, 0, 1))
		}
	}
	var total int64
	q.Count(&total)
	var list []model.SysAuditLog
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	ok(c, gin.H{"total": total, "list": list})
}

func (s *Server) listAlerts(c *gin.Context) {
	q := s.app.DB.Model(&model.SysAlert{})
	if c.Query("all") != "true" {
		q = q.Where("resolved = ?", false)
	}
	var list []model.SysAlert
	q.Order("id desc").Limit(200).Find(&list)
	ok(c, list)
}

func (s *Server) resolveAlerts(c *gin.Context) {
	var in struct {
		IDs []uint `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	q := s.app.DB.Model(&model.SysAlert{}).Where("resolved = ?", false)
	if len(in.IDs) > 0 {
		q = q.Where("id IN ?", in.IDs)
	}
	q.Update("resolved", true)
	s.app.Audit(actor(c), "system", "resolve-alerts", "", "", true)
	ok(c, nil)
}

func (s *Server) getSettings(c *gin.Context) {
	ok(c, gin.H{"config": s.app.Cfg.Get(), "config_file": s.app.Cfg.Path(), "components": s.app.Components.AllStatus(), "os": runtime.GOOS})
}

// settingsInput is the subset of configuration editable from the Web UI.
// Storage paths, database DSN and listen address require editing the config file and a restart.
type settingsInput struct {
	Server struct {
		SessionTimeoutMinutes int `json:"session_timeout_minutes"`
	} `json:"server"`
	Storage    StorageInput            `json:"storage"`
	Log        config.LogConfig        `json:"log"`
	SVN        config.SVNConfig        `json:"svn"`
	Svnserve   config.SvnserveConfig   `json:"svnserve"`
	Apache     config.ApacheConfig     `json:"apache"`
	Components config.ComponentsConfig `json:"components"`
	ACME       config.ACMEConfig       `json:"acme"`
	Hooks      config.HooksConfig      `json:"hooks"`
	Retention  config.RetentionConfig  `json:"retention"`
	Alert      config.AlertConfig      `json:"alert"`
}

type StorageInput struct {
	ReposDir  string `json:"repos_dir"`
	BackupDir string `json:"backup_dir"`
}

func (s *Server) saveSettings(c *gin.Context) {
	var in settingsInput
	if !bind(c, &in) {
		return
	}
	old := s.app.Cfg.Get()
	next, err := s.app.Cfg.Update(func(cfg *config.Config) {
		cfg.Server.SessionTimeoutMinutes = in.Server.SessionTimeoutMinutes
		cfg.Storage.ReposDir = strings.TrimSpace(in.Storage.ReposDir)
		cfg.Storage.BackupDir = strings.TrimSpace(in.Storage.BackupDir)
		in.Log.File = cfg.Log.File
		cfg.Log = in.Log
		in.SVN.BinDir = config.NormalizeSVNBinDir(in.SVN.BinDir)
		cfg.SVN = in.SVN
		cfg.Svnserve = in.Svnserve
		cfg.Apache = in.Apache
		cfg.Components = in.Components
		cfg.ACME = in.ACME
		cfg.Hooks = in.Hooks
		cfg.Retention = in.Retention
		cfg.Alert = in.Alert
	})
	if err != nil {
		failErr(c, err)
		return
	}
	logx.SetLevel(next.Log.Level)
	s.app.RefreshSVN()
	s.app.Components.InvalidateLocal()
	_ = s.app.SyncExternalLinks()
	s.app.Audit(actor(c), "system", "settings", "config", "", true)
	if err := s.svc.Apply(); err != nil {
		// keep the saved settings but surface the service error so the admin can fix or revert
		s.app.Audit(actor(c), "system", "apply-services", "", err.Error(), false)
		ok(c, gin.H{"applied": false, "error": err.Error(), "previous_ports": gin.H{
			"svnserve": old.Svnserve.Port, "http": old.Apache.HTTPPort, "https": old.Apache.HTTPSPort}})
		return
	}
	ok(c, gin.H{"applied": true})
}

func (s *Server) applyServices(c *gin.Context) {
	if err := s.svc.Apply(); err != nil {
		s.app.Audit(actor(c), "system", "apply-services", "", err.Error(), false)
		failErr(c, err)
		return
	}
	s.app.Audit(actor(c), "system", "apply-services", "", "", true)
	ok(c, gin.H{"services": s.svc.Status(), "autostart": autostart.Query(s.app.ExeBin, s.app.Cfg.Path())})
}

// getAutostart reports whether the Web management service is registered to start at boot/logon.
func (s *Server) getAutostart(c *gin.Context) {
	ok(c, autostart.Query(s.app.ExeBin, s.app.Cfg.Path()))
}

// setAutostart enables or disables boot/logon auto start of the Web management service.
func (s *Server) setAutostart(c *gin.Context) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !bind(c, &in) {
		return
	}
	exe, cfg := s.app.ExeBin, s.app.Cfg.Path()
	var st autostart.Status
	var err error
	if in.Enabled {
		st, err = autostart.Enable(exe, cfg)
	} else {
		err = autostart.Disable(exe, cfg)
		st = autostart.Query(exe, cfg)
	}
	if err != nil {
		st.Error = err.Error()
		s.app.Audit(actor(c), "system", "autostart", autostart.Name, err.Error(), false)
		fail(c, http.StatusInternalServerError, "设置开机自启失败: "+err.Error())
		return
	}
	_, _ = s.app.Cfg.Update(func(cc *config.Config) { cc.Server.Autostart = in.Enabled })
	s.app.Audit(actor(c), "system", "autostart", autostart.Name, map[bool]string{true: "开启开机自启", false: "关闭开机自启"}[in.Enabled], true)
	ok(c, st)
}

func (s *Server) controlService(c *gin.Context) {
	name := c.Param("name")
	action := c.Param("action")
	if name == "" || action == "" {
		fail(c, http.StatusBadRequest, "服务名称和操作不能为空")
		return
	}
	if err := s.svc.ControlService(name, action); err != nil {
		s.app.Audit(actor(c), "system", "control-service", name, err.Error(), false)
		failErr(c, err)
		return
	}
	s.app.Audit(actor(c), "system", "control-service", name, action, true)
	ok(c, s.svc.Status())
}

func (s *Server) systemStatus(c *gin.Context) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	host, _ := os.Hostname()
	ok(c, gin.H{
		"services":   s.svc.Status(),
		"hostname":   host,
		"os":         runtime.GOOS + "/" + runtime.GOARCH,
		"go":         runtime.Version(),
		"version":    Version,
		"goroutines": runtime.NumGoroutine(),
		"mem_mb":     m.Alloc / 1024 / 1024,
		"uptime_sec": int64(time.Since(startedAt).Seconds()),
		"started_at": startedAt,
	})
}

// Version is set by main from build flags.
var Version = "dev"

// systemLogs returns the last N lines of the application log, optionally filtered by keyword.
func (s *Server) systemLogs(c *gin.Context) {
	n, _ := strconv.Atoi(c.DefaultQuery("lines", "500"))
	if n <= 0 || n > 5000 {
		n = 500
	}
	kw := c.Query("keyword")
	f, err := os.Open(s.app.Cfg.Get().Log.File)
	if err != nil {
		ok(c, []string{})
		return
	}
	defer f.Close()
	// read at most the last 4 MiB to bound memory
	const maxRead = 4 << 20
	if st, err := f.Stat(); err == nil && st.Size() > maxRead {
		_, _ = f.Seek(st.Size()-maxRead, 0)
	}
	ring := make([]string, 0, n)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if kw != "" && !strings.Contains(line, kw) {
			continue
		}
		if len(ring) == n {
			ring = ring[1:]
		}
		ring = append(ring, line)
	}
	ok(c, ring)
}
