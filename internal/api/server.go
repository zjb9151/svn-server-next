// Package api exposes the RESTful API and serves the embedded Web UI.
package api

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/service"
)

type Server struct {
	app *core.App
	svc *service.Manager
	ui  fs.FS
	lim *loginLimiter

	repoSizeMu    sync.Mutex
	repoSizeAt    time.Time
	repoSizeTotal int64
}

func New(app *core.App, svc *service.Manager, ui fs.FS) *Server {
	return &Server{app: app, svc: svc, ui: ui, lim: newLoginLimiter()}
}

func ok(c *gin.Context, data any) { c.JSON(http.StatusOK, gin.H{"code": 0, "data": data}) }

func fail(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"code": status, "message": msg})
}

// failErr maps business errors to HTTP status codes.
func failErr(c *gin.Context, err error) {
	if errors.Is(err, core.ErrNotFound) {
		fail(c, http.StatusNotFound, err.Error())
		return
	}
	fail(c, http.StatusBadRequest, err.Error())
}

func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		fail(c, http.StatusBadRequest, "请求参数错误: "+err.Error())
		return false
	}
	return true
}

func idParam(c *gin.Context, name string) (uint, bool) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || v == 0 {
		fail(c, http.StatusBadRequest, "ID 无效")
		return 0, false
	}
	return uint(v), true
}

func pageParams(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 500 {
		size = 20
	}
	return page, size
}

func actor(c *gin.Context) core.Actor {
	name, _ := c.Get("username")
	s, _ := name.(string)
	return core.Actor{Name: s, Type: "admin", IP: c.ClientIP()}
}

func (s *Server) Handler() http.Handler {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery(), accessLog(), securityHeaders())
	_ = r.SetTrustedProxies(nil)

	api := r.Group("/api")
	api.POST("/auth/login", s.login)
	api.GET("/auth/info", s.publicInfo)
	api.POST("/self/password", s.selfPassword)

	a := api.Group("", s.authRequired())
	a.POST("/auth/logout", s.logout)
	a.GET("/auth/me", s.me)
	a.POST("/auth/password", s.changeAdminPassword)

	// read-only endpoints (viewer and admin)
	a.GET("/dashboard", s.dashboard)
	a.GET("/dashboard/traffic-speed", s.trafficSpeed)
	a.GET("/repos", s.listRepos)
	a.GET("/repos/:id", s.getRepo)
	a.GET("/repos/:id/tree", s.repoTree)
	a.GET("/repos/:id/file", s.repoFile)
	a.GET("/repos/:id/download", s.repoDownload)
	a.GET("/repos/:id/log", s.repoLog)
	a.GET("/repos/:id/revision/:rev", s.repoRevision)
	a.GET("/repos/:id/heatmap", s.repoHeatmap)
	a.GET("/repos/:id/locks", s.listLocks)
	a.GET("/repos/:id/permissions", s.listPermissions)
	a.GET("/repos/:id/hooks", s.listHooks)
	a.GET("/repos/:id/hooks/:type/history", s.hookHistory)
	a.GET("/repos/:id/backup-task", s.getBackupTask)
	a.GET("/cron/preview", s.previewCron)
	a.GET("/accounts", s.listAccounts)
	a.GET("/groups", s.listGroups)
	a.GET("/hook-kinds", s.hookKinds)
	a.GET("/hook-logs", s.hookLogs)
	a.GET("/templates", s.listTemplates)
	a.GET("/secrets", s.listSecrets)
	a.GET("/backups", s.listBackups)
	a.GET("/backups/storage", s.getBackupStorage)
	a.GET("/certs", s.listCerts)
	a.GET("/certs/:id", s.getCert)
	a.GET("/audit-logs", s.auditLogs)
	a.GET("/alerts", s.listAlerts)
	a.GET("/alerts/summary", s.alertSummary)
	a.GET("/alerts/:id", s.getAlert)
	a.GET("/system/settings", s.getSettings)
	a.GET("/system/status", s.systemStatus)
	a.GET("/system/logs", s.systemLogs)
	a.GET("/system/components", s.componentStatus)
	a.GET("/system/components/:name/task", s.componentTask)
	a.GET("/system/autostart", s.getAutostart)

	w := a.Group("", s.adminOnly())
	w.POST("/repos", s.createRepo)
	w.POST("/repos/import", s.importRepos)
	w.POST("/repos/scan", s.scanRepos)
	w.POST("/repos/import-detailed", s.importReposDetailed)
	w.PUT("/repos/:id", s.updateRepo)
	w.POST("/repos/:id/rename", s.renameRepo)
	w.DELETE("/repos/:id", s.deleteRepo)
	w.POST("/repos/:id/locks", s.lockPath)
	w.POST("/repos/:id/locks/unlock", s.unlockPath)
	w.POST("/repos/:id/permissions", s.savePermission)
	w.DELETE("/repos/:id/permissions/:pid", s.deletePermission)
	w.POST("/permissions/batch", s.batchGrant)
	w.PUT("/repos/:id/hooks/:type", s.saveHook)
	w.POST("/repos/:id/hooks/:type/rollback/:hid", s.rollbackHook)
	w.POST("/repos/:id/hooks/:type/dry-run", s.dryRunHook)
	w.PUT("/repos/:id/backup-task", s.saveBackupTask)
	w.PUT("/repos/:id/backup-storage", s.saveRepoBackupPath)
	w.PUT("/repos/:id/backup-settings", s.saveRepoBackupSettings)
	w.POST("/repos/:id/backups", s.runBackup)
	w.GET("/backups/:id/download", s.downloadBackup)
	w.POST("/backups/:id/restore", s.restoreBackup)
	w.DELETE("/backups/:id", s.deleteBackup)
	w.POST("/backups/storage", s.createBackupStorage)
	w.PUT("/backups/storage/:sid", s.updateBackupStorage)
	w.DELETE("/backups/storage/:sid", s.deleteBackupStorage)
	w.POST("/backups/storage/:sid/default", s.setDefaultBackupStorage)
	w.POST("/backups/storage/test", s.testBackupStorage)
	w.POST("/accounts", s.createAccount)
	w.PUT("/accounts/:id", s.updateAccount)
	w.DELETE("/accounts/:id", s.deleteAccount)
	w.POST("/groups", s.saveGroup)
	w.PUT("/groups/:id", s.saveGroup)
	w.DELETE("/groups/:id", s.deleteGroup)
	w.POST("/templates", s.saveTemplate)
	w.PUT("/templates/:id", s.saveTemplate)
	w.DELETE("/templates/:id", s.deleteTemplate)
	w.PUT("/secrets/:name", s.saveSecret)
	w.DELETE("/secrets/:name", s.deleteSecret)
	w.POST("/certs/upload", s.uploadCert)
	w.POST("/certs/preview", s.previewCert)
	w.POST("/certs/acme", s.requestACME)
	w.POST("/certs/:id/renew", s.renewCert)
	w.POST("/certs/:id/bind", s.bindCert)
	w.PUT("/certs/:id", s.updateCert)
	w.DELETE("/certs/:id", s.deleteCert)
	w.GET("/acme_accounts", s.listAcmeAccounts)
	w.POST("/acme_accounts", s.saveAcmeAccount)
	w.PUT("/acme_accounts/:id", s.saveAcmeAccount)
	w.DELETE("/acme_accounts/:id", s.deleteAcmeAccount)
	w.GET("/dns_accounts", s.listDnsAccounts)
	w.POST("/dns_accounts", s.saveDnsAccount)
	w.PUT("/dns_accounts/:id", s.saveDnsAccount)
	w.DELETE("/dns_accounts/:id", s.deleteDnsAccount)
	w.PUT("/system/settings", s.saveSettings)
	w.POST("/system/components/refresh", s.componentRefresh)
	w.POST("/system/components/:name/install", s.componentInstall)
	w.POST("/system/services/apply", s.applyServices)
	w.POST("/system/autostart", s.setAutostart)
	w.POST("/system/services/:name/:action", s.controlService)
	w.POST("/alerts/resolve", s.resolveAlerts)
	w.POST("/alerts/read", s.markAlertsRead)
	w.POST("/alerts/:id/read", s.markAlertRead)
	w.POST("/alerts/:id/resolve", s.markAlertResolved)
	w.GET("/admins", s.listAdmins)
	w.POST("/admins", s.saveAdmin)
	w.PUT("/admins/:id", s.saveAdmin)
	w.DELETE("/admins/:id", s.deleteAdmin)

	r.NoRoute(s.serveUI)
	return r
}

// serveUI serves the SPA, falling back to index.html for client-side routes.
func (s *Server) serveUI(c *gin.Context) {
	if strings.HasPrefix(c.Request.URL.Path, "/api/") {
		fail(c, http.StatusNotFound, "接口不存在")
		return
	}
	if s.ui == nil {
		c.String(http.StatusNotFound, "Web UI 未打包")
		return
	}
	p := strings.TrimPrefix(c.Request.URL.Path, "/")
	if p != "" {
		if st, err := fs.Stat(s.ui, p); err == nil && !st.IsDir() {
			if strings.HasPrefix(p, "assets/") {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			}
			c.FileFromFS(p, http.FS(s.ui))
			return
		}
	}
	data, err := fs.ReadFile(s.ui, "index.html")
	if err != nil {
		c.String(http.StatusNotFound, "Web UI 未打包")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", data)
}

func accessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			slog.Debug("http", "method", c.Request.Method, "path", c.Request.URL.Path, "status", c.Writer.Status(),
				"ms", time.Since(start).Milliseconds(), "ip", c.ClientIP())
		}
	}
}

func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		c.Next()
	}
}
