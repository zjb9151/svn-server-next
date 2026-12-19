package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/secret"
)

func (s *Server) hookKinds(c *gin.Context) {
	ok(c, gin.H{"kinds": core.HookKinds, "interpreters": core.Interpreters})
}

func (s *Server) listHooks(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	list, err := s.app.ListHooks(r.ID)
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, gin.H{"hooks": list, "allow_revprop_change": r.AllowRevpropChange})
}

func (s *Server) saveHook(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in core.HookInput
	if !bind(c, &in) {
		return
	}
	h, err := s.app.SaveHook(id, c.Param("type"), in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, h)
}

func (s *Server) hookHistory(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	list, err := s.app.HookHistory(id, c.Param("type"))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, list)
}

func (s *Server) rollbackHook(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	hid, okk := idParam(c, "hid")
	if !okk {
		return
	}
	h, err := s.app.RollbackHook(id, c.Param("type"), hid, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, h)
}

func (s *Server) dryRunHook(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in core.DryRunInput
	if !bind(c, &in) {
		return
	}
	res, err := s.app.DryRunHook(id, c.Param("type"), in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, res)
}

func (s *Server) hookLogs(c *gin.Context) {
	page, size := pageParams(c)
	q := s.app.DB.Model(&model.SvnHookRunLog{})
	if v := c.Query("repo_id"); v != "" {
		q = q.Where("repo_id = ?", v)
	}
	if v := c.Query("hook_type"); v != "" {
		q = q.Where("hook_type = ?", v)
	}
	switch c.Query("result") {
	case "success":
		q = q.Where("exit_code = 0")
	case "failed":
		q = q.Where("exit_code <> 0")
	}
	switch c.Query("dry_run") {
	case "true":
		q = q.Where("dry_run = ?", true)
	case "false":
		q = q.Where("dry_run = ?", false)
	}
	var total int64
	q.Count(&total)
	var list []model.SvnHookRunLog
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	ok(c, gin.H{"total": total, "list": list})
}

func (s *Server) listTemplates(c *gin.Context) {
	var list []model.HookTemplate
	s.app.DB.Order("builtin desc, category, id").Find(&list)
	ok(c, list)
}

func (s *Server) saveTemplate(c *gin.Context) {
	var id uint
	if c.Param("id") != "" {
		var okk bool
		if id, okk = idParam(c, "id"); !okk {
			return
		}
	}
	var in core.TemplateInput
	if !bind(c, &in) {
		return
	}
	t, err := s.app.SaveTemplate(id, in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, t)
}

func (s *Server) deleteTemplate(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if err := s.app.DeleteTemplate(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

// Secrets: values are write-only through the API and never returned.
func (s *Server) listSecrets(c *gin.Context) {
	var list []model.SvnSecret
	s.app.DB.Order("name").Find(&list)
	ok(c, list)
}

func (s *Server) saveSecret(c *gin.Context) {
	name := c.Param("name")
	if !secret.NameRe.MatchString(name) {
		fail(c, http.StatusBadRequest, "密钥名称只能包含大写字母、数字和下划线，且以字母开头")
		return
	}
	var in struct {
		Description string `json:"description"`
		Value       string `json:"value" binding:"required"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.app.SaveSecret(name, in.Description, in.Value, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) deleteSecret(c *gin.Context) {
	if err := s.app.DeleteSecret(c.Param("name"), actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}
