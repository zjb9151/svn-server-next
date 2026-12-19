package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
)

func (s *Server) listCerts(c *gin.Context) {
	var list []model.SslCert
	s.app.DB.Order("bound desc, id desc").Find(&list)
	ok(c, list)
}

func (s *Server) getCert(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var cert model.SslCert
	if s.app.DB.First(&cert, id).Error != nil {
		failErr(c, core.ErrNotFound)
		return
	}
	ok(c, cert)
}

type certInput struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	Cert string `json:"cert" binding:"required"`
	Key  string `json:"key"`
}

func (s *Server) previewCert(c *gin.Context) {
	var in certInput
	if !bind(c, &in) {
		return
	}
	info, err := core.ParseCertPEM([]byte(in.Cert))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, info)
}

func (s *Server) uploadCert(c *gin.Context) {
	var in certInput
	if !bind(c, &in) {
		return
	}
	if in.Key == "" {
		fail(c, http.StatusBadRequest, "请提供私钥")
		return
	}
	cert, err := s.app.UploadCert(in.ID, strings.TrimSpace(in.Name), []byte(in.Cert), []byte(in.Key), actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, cert)
}

func (s *Server) requestACME(c *gin.Context) {
	var in struct {
		Name      string   `json:"name"`
		Domains   []string `json:"domains" binding:"required"`
		AutoRenew bool     `json:"auto_renew"`
	}
	if !bind(c, &in) {
		return
	}
	cert, err := s.app.RequestACME(strings.TrimSpace(in.Name), in.Domains, in.AutoRenew, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, cert)
}

func (s *Server) renewCert(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if err := s.app.RenewACME(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) bindCert(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in struct {
		Bind bool `json:"bind"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.app.BindCert(id, in.Bind, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) updateCert(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in struct {
		Name      string `json:"name"`
		AutoRenew bool   `json:"auto_renew"`
	}
	if !bind(c, &in) {
		return
	}
	var cert model.SslCert
	if s.app.DB.First(&cert, id).Error != nil {
		failErr(c, core.ErrNotFound)
		return
	}
	if n := strings.TrimSpace(in.Name); n != "" {
		cert.Name = n
	}
	cert.AutoRenew = in.AutoRenew && cert.Source == "acme"
	s.app.DB.Save(&cert)
	s.app.Audit(actor(c), "cert", "update", cert.Name, "", true)
	ok(c, cert)
}

func (s *Server) deleteCert(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if err := s.app.DeleteCert(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}
