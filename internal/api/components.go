package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/components"
	"github.com/zjb9151/svn-server-next/internal/config"
)

// componentStatus returns the installed/latest versions and task state of both components.
func (s *Server) componentStatus(c *gin.Context) {
	ok(c, s.app.Components.AllStatus())
}

// componentRefresh forces a fresh online lookup of the latest versions.
// When paths are supplied (the values currently typed in the settings form) they are
// persisted first so local detection reflects the path the operator just entered.
func (s *Server) componentRefresh(c *gin.Context) {
	var in struct {
		SVNPath    *string `json:"svn_path"`
		ApachePath *string `json:"apache_path"`
	}
	_ = c.ShouldBindJSON(&in)
	if in.SVNPath != nil || in.ApachePath != nil {
		_, err := s.app.Cfg.Update(func(cfg *config.Config) {
			if in.SVNPath != nil {
				cfg.SVN.BinDir = config.NormalizeSVNBinDir(*in.SVNPath)
			}
			if in.ApachePath != nil {
				cfg.Apache.ServerRoot = strings.TrimSpace(*in.ApachePath)
				cfg.Apache = config.ResolveApache(cfg.Apache)
			}
		})
		if err != nil {
			failErr(c, err)
			return
		}
		s.app.RefreshSVN()
		s.app.Components.InvalidateLocal()
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	s.app.Components.RefreshLatest(ctx)
	ok(c, s.app.Components.AllStatus())
}

// componentInstall starts an online install, update or uninstall for one component.
func (s *Server) componentInstall(c *gin.Context) {
	name := c.Param("name")
	var in struct {
		Action string `json:"action"`
		Path   string `json:"path"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || (in.Action != "install" && in.Action != "update" && in.Action != "uninstall") {
		in.Action = "install"
	}
	// Persist the path entered in the settings form before installing: the components
	// manager resolves its target directory from the configuration. Uninstall always
	// acts on the configured path, never on a client-supplied one.
	if in.Action != "uninstall" {
		if p := strings.TrimSpace(in.Path); p != "" {
			if _, err := s.app.Cfg.Update(func(cfg *config.Config) {
				switch name {
				case components.SVN:
					cfg.SVN.BinDir = config.NormalizeSVNBinDir(p)
				case components.Apache:
					cfg.Apache.ServerRoot = p
					cfg.Apache = config.ResolveApache(cfg.Apache)
				}
			}); err != nil {
				failErr(c, err)
				return
			}
			s.app.Components.InvalidateLocal()
		}
	}
	// Capture the path being acted on before Start: an uninstall clears the configured
	// component path as soon as its task completes, so reading Status afterwards could
	// report the default target directory instead of the installation that was removed.
	// Install/update keep the operator-entered path, falling back to the resolved path.
	detail := strings.TrimSpace(in.Path)
	if in.Action == "uninstall" || detail == "" {
		detail = strings.TrimSpace(s.app.Components.Status(name).Path)
	}
	if err := s.app.Components.Start(name, in.Action); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	s.app.Audit(actor(c), "system", "component-"+in.Action, name, detail, true)
	ok(c, s.app.Components.Status(name))
}

// componentTask returns the progress of the running/last task for one component.
func (s *Server) componentTask(c *gin.Context) {
	name := c.Param("name")
	if name != components.SVN && name != components.Apache {
		fail(c, http.StatusBadRequest, "未知组件: "+name)
		return
	}
	t := s.app.Components.Task(name)
	if t == nil {
		ok(c, nil)
		return
	}
	ok(c, t)
}
