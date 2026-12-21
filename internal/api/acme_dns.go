package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
)

// ===== ACME Accounts =====

func (s *Server) listAcmeAccounts(c *gin.Context) {
	var list []model.AcmeAccount
	s.app.DB.Order("id desc").Find(&list)
	for i := range list {
		list[i].PrivateKey = ""
		list[i].Registration = ""
	}
	ok(c, list)
}

func (s *Server) saveAcmeAccount(c *gin.Context) {
	var in struct {
		Email        string `json:"email" binding:"required"`
		CAType       string `json:"ca_type"`
		KeyType      string `json:"key_type"`
		DirectoryURL string `json:"directory_url"`
	}
	if !bind(c, &in) {
		return
	}
	in.Email = strings.TrimSpace(in.Email)
	in.CAType = strings.TrimSpace(in.CAType)
	if in.CAType == "" {
		in.CAType = "Let's Encrypt"
	}
	if in.KeyType == "" {
		in.KeyType = "RSA2048"
	}

	var acc model.AcmeAccount
	if idStr := c.Param("id"); idStr != "" && idStr != "/" {
		id, okk := idParam(c, "id")
		if !okk {
			return
		}
		if s.app.DB.First(&acc, id).Error != nil {
			failErr(c, core.ErrNotFound)
			return
		}
	}

	acc.Email = in.Email
	acc.CAType = in.CAType
	acc.KeyType = in.KeyType
	if in.DirectoryURL != "" {
		acc.DirectoryURL = in.DirectoryURL
	}
	if acc.DirectoryURL == "" {
		switch acc.CAType {
		case "Let's Encrypt":
			acc.DirectoryURL = "https://acme-v02.api.letsencrypt.org/directory"
		case "ZeroSSL":
			acc.DirectoryURL = "https://acme.zerossl.com/v2/DV90"
		}
	}

	if acc.ID == 0 {
		s.app.DB.Create(&acc)
		s.app.Audit(actor(c), "acme_account", "create", acc.Email, "", true)
	} else {
		s.app.DB.Save(&acc)
		s.app.Audit(actor(c), "acme_account", "update", acc.Email, "", true)
	}
	acc.PrivateKey = ""
	acc.Registration = ""
	ok(c, acc)
}

func (s *Server) deleteAcmeAccount(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var acc model.AcmeAccount
	if s.app.DB.First(&acc, id).Error != nil {
		failErr(c, core.ErrNotFound)
		return
	}
	s.app.DB.Delete(&acc)
	s.app.Audit(actor(c), "acme_account", "delete", acc.Email, "", true)
	ok(c, nil)
}

// ===== DNS Accounts =====

func (s *Server) listDnsAccounts(c *gin.Context) {
	var list []model.DnsAccount
	s.app.DB.Order("id desc").Find(&list)
	for i := range list {
		list[i].SecretKey = ""
	}
	ok(c, list)
}

func (s *Server) saveDnsAccount(c *gin.Context) {
	var in struct {
		Name         string `json:"name" binding:"required"`
		ProviderType string `json:"provider_type"`
		AccessKey    string `json:"access_key"`
		SecretKey    string `json:"secret_key"`
		Config       string `json:"config"`
	}
	if !bind(c, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.ProviderType == "" {
		in.ProviderType = "阿里云"
	}

	var acc model.DnsAccount
	if idStr := c.Param("id"); idStr != "" && idStr != "/" {
		id, okk := idParam(c, "id")
		if !okk {
			return
		}
		if s.app.DB.First(&acc, id).Error != nil {
			failErr(c, core.ErrNotFound)
			return
		}
	}

	acc.Name = in.Name
	acc.ProviderType = in.ProviderType
	if in.AccessKey != "" {
		acc.AccessKey = in.AccessKey
	}
	if in.SecretKey != "" {
		acc.SecretKey = in.SecretKey
	}
	if in.Config != "" {
		acc.Config = in.Config
	}

	if acc.ID == 0 {
		if acc.AccessKey == "" || acc.SecretKey == "" {
			fail(c, http.StatusBadRequest, "请提供 Access Key 和 Secret Key")
			return
		}
		s.app.DB.Create(&acc)
		s.app.Audit(actor(c), "dns_account", "create", acc.Name, "", true)
	} else {
		s.app.DB.Save(&acc)
		s.app.Audit(actor(c), "dns_account", "update", acc.Name, "", true)
	}
	acc.SecretKey = ""
	ok(c, acc)
}

func (s *Server) deleteDnsAccount(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var acc model.DnsAccount
	if s.app.DB.First(&acc, id).Error != nil {
		failErr(c, core.ErrNotFound)
		return
	}
	s.app.DB.Delete(&acc)
	s.app.Audit(actor(c), "dns_account", "delete", acc.Name, "", true)
	ok(c, nil)
}
