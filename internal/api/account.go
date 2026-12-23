package api

import (
	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
)

func (s *Server) listAccounts(c *gin.Context) {
	// Refresh recent SVN logins (svn:// and http(s)) from the access logs before listing.
	s.svc.ScanLoginLogs()
	var list []model.SvnAccount
	q := s.app.DB.Preload("Groups").Order("username")
	if kw := c.Query("keyword"); kw != "" {
		q = q.Where("username LIKE ? OR full_name LIKE ? OR email LIKE ?", "%"+kw+"%", "%"+kw+"%", "%"+kw+"%")
	}
	q.Find(&list)
	ok(c, list)
}

func (s *Server) createAccount(c *gin.Context) {
	var in core.AccountInput
	if !bind(c, &in) {
		return
	}
	acc, err := s.app.CreateAccount(in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, acc)
}

func (s *Server) updateAccount(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in core.AccountInput
	if !bind(c, &in) {
		return
	}
	acc, err := s.app.UpdateAccount(id, in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, acc)
}

func (s *Server) deleteAccount(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if err := s.app.DeleteAccount(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) listGroups(c *gin.Context) {
	var list []model.SvnGroup
	s.app.DB.Preload("Members").Order("name").Find(&list)
	ok(c, list)
}

func (s *Server) saveGroup(c *gin.Context) {
	var id uint
	if c.Param("id") != "" {
		var okk bool
		if id, okk = idParam(c, "id"); !okk {
			return
		}
	}
	var in core.GroupInput
	if !bind(c, &in) {
		return
	}
	g, err := s.app.SaveGroup(id, in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, g)
}

func (s *Server) deleteGroup(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if err := s.app.DeleteGroup(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) listPermissions(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	list, err := s.app.ListPermissions(r.ID)
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, list)
}

func (s *Server) savePermission(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in core.PermissionInput
	if !bind(c, &in) {
		return
	}
	if err := s.app.SavePermission(id, in, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) deletePermission(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	pid, okk := idParam(c, "pid")
	if !okk {
		return
	}
	if err := s.app.DeletePermission(id, pid, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) batchGrant(c *gin.Context) {
	var in core.BatchGrantInput
	if !bind(c, &in) {
		return
	}
	if err := s.app.BatchGrant(in, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}
