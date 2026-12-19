package core

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/providers/http/webroot"
	"github.com/go-acme/lego/v4/registration"

	"github.com/zjb9151/svn-server-next/internal/model"
)

// CertInfo is the parsed content of a PEM certificate, used for preview.
type CertInfo struct {
	Subject   string    `json:"subject"`
	Issuer    string    `json:"issuer"`
	Domains   []string  `json:"domains"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	Serial    string    `json:"serial"`
	SigAlg    string    `json:"sig_alg"`
	ChainLen  int       `json:"chain_len"`
}

func ParseCertPEM(certPEM []byte) (*CertInfo, error) {
	var certs []*x509.Certificate
	rest := certPEM
	for {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, fmt.Errorf("证书解析失败: %w", err)
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return nil, errors.New("未找到 PEM 格式证书")
	}
	leaf := certs[0]
	domains := append([]string{}, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		domains = append(domains, ip.String())
	}
	if len(domains) == 0 && leaf.Subject.CommonName != "" {
		domains = []string{leaf.Subject.CommonName}
	}
	return &CertInfo{
		Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String(), Domains: domains,
		NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter, Serial: leaf.SerialNumber.Text(16),
		SigAlg: leaf.SignatureAlgorithm.String(), ChainLen: len(certs),
	}, nil
}

func certStatus(notAfter time.Time, alertDays int) string {
	switch {
	case time.Now().After(notAfter):
		return "expired"
	case time.Until(notAfter) < time.Duration(alertDays)*24*time.Hour:
		return "expiring"
	}
	return "valid"
}

func (a *App) certFiles(id uint) (string, string) {
	dir := filepath.Join(a.Cfg.Get().Storage.CertDir, fmt.Sprintf("%d", id))
	return filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
}

func (a *App) storeCertFiles(c *model.SslCert, certPEM, keyPEM []byte) error {
	certFile, keyFile := a.certFiles(c.ID)
	if err := os.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
		return err
	}
	if err := a.WriteFile(certFile, certPEM, 0o644); err != nil {
		return err
	}
	if err := a.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return err
	}
	a.Chown(filepath.Dir(certFile), false)
	c.CertFile, c.KeyFile = certFile, keyFile
	return nil
}

func (a *App) fillCert(c *model.SslCert, certPEM []byte) error {
	info, err := ParseCertPEM(certPEM)
	if err != nil {
		return err
	}
	c.Domains = strings.Join(info.Domains, ",")
	c.Issuer = info.Issuer
	c.NotBefore, c.NotAfter = info.NotBefore, info.NotAfter
	c.Status = certStatus(info.NotAfter, a.Cfg.Get().ACME.AlertBeforeDays)
	c.Message = ""
	return nil
}

// UploadCert validates that the certificate and key match, then stores them.
func (a *App) UploadCert(id uint, name string, certPEM, keyPEM []byte, act Actor) (*model.SslCert, error) {
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return nil, fmt.Errorf("证书与私钥不匹配或格式错误: %w", err)
	}
	var c model.SslCert
	if id > 0 {
		if err := a.DB.First(&c, id).Error; err != nil {
			return nil, ErrNotFound
		}
	}
	if err := a.fillCert(&c, certPEM); err != nil {
		return nil, err
	}
	if name == "" {
		name = strings.Split(c.Domains, ",")[0]
	}
	c.Name = name
	if c.Source == "" {
		c.Source = "upload"
	}
	if err := a.DB.Save(&c).Error; err != nil {
		return nil, err
	}
	if err := a.storeCertFiles(&c, certPEM, keyPEM); err != nil {
		return nil, err
	}
	a.DB.Save(&c)
	a.Audit(act, "cert", "upload", c.Name, c.Domains, true)
	if c.Bound {
		return &c, a.applyServices()
	}
	return &c, nil
}

func (a *App) applyServices() error {
	if a.Services == nil {
		return nil
	}
	return a.Services.Apply()
}

// BindCert makes the certificate the one used by the Apache HTTPS site (single site).
func (a *App) BindCert(id uint, bind bool, act Actor) error {
	var c model.SslCert
	if err := a.DB.First(&c, id).Error; err != nil {
		return ErrNotFound
	}
	if bind {
		if c.CertFile == "" || c.Status == "pending" || c.Status == "error" {
			return errors.New("证书尚未签发成功，无法绑定")
		}
		if c.Status == "expired" {
			return errors.New("证书已过期，无法绑定")
		}
		a.DB.Model(&model.SslCert{}).Where("id <> ?", id).Update("bound", false)
	}
	c.Bound = bind
	a.DB.Save(&c)
	a.Audit(act, "cert", map[bool]string{true: "bind", false: "unbind"}[bind], c.Name, "", true)
	return a.applyServices()
}

func (a *App) DeleteCert(id uint, act Actor) error {
	var c model.SslCert
	if err := a.DB.First(&c, id).Error; err != nil {
		return ErrNotFound
	}
	if c.Bound && a.Cfg.Get().Apache.HTTPSEnabled {
		return errors.New("证书正在被 HTTPS 站点使用，请先解绑或关闭 HTTPS")
	}
	if c.CertFile != "" {
		_ = os.RemoveAll(filepath.Dir(c.CertFile))
	}
	a.DB.Delete(&c)
	a.Audit(act, "cert", "delete", c.Name, "", true)
	return nil
}

// BoundCert returns the certificate bound to the HTTPS site, if any.
func (a *App) BoundCert() *model.SslCert {
	var c model.SslCert
	if a.DB.Where("bound = ?", true).First(&c).Error != nil {
		return nil
	}
	return &c
}

var domainRe = regexp.MustCompile(`^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,63}$`)

// ACMEWebroot is served by Apache at /.well-known/acme-challenge/ on the HTTP port.
func (a *App) ACMEWebroot() string { return filepath.Join(a.Cfg.Get().Storage.CertDir, "acme-webroot") }

type acmeUser struct {
	email string
	reg   *registration.Resource
	key   crypto.PrivateKey
}

func (u *acmeUser) GetEmail() string                        { return u.email }
func (u *acmeUser) GetRegistration() *registration.Resource { return u.reg }
func (u *acmeUser) GetPrivateKey() crypto.PrivateKey        { return u.key }

func (a *App) acmeAccountKey() (crypto.PrivateKey, error) {
	p := filepath.Join(a.Cfg.Get().Storage.CertDir, "acme-account.key")
	if data, err := os.ReadFile(p); err == nil {
		return certcrypto.ParsePEMPrivateKey(data)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, certcrypto.PEMEncode(key), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// RequestACME creates a pending certificate and obtains it in the background (HTTP-01 via Apache webroot).
func (a *App) RequestACME(name string, domains []string, autoRenew bool, act Actor) (*model.SslCert, error) {
	cfg := a.Cfg.Get()
	if !cfg.ACME.Enabled {
		return nil, errors.New("ACME 自动申请未启用（离线环境请使用手动上传）")
	}
	if cfg.ACME.Email == "" {
		return nil, errors.New("请先在系统设置中填写 ACME 账户邮箱")
	}
	if !cfg.Apache.HTTPEnabled || cfg.Apache.HTTPPort != 80 {
		return nil, errors.New("HTTP-01 验证需要开启 HTTP 协议并监听 80 端口")
	}
	clean := []string{}
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if !domainRe.MatchString(d) || strings.HasPrefix(d, "*.") {
			return nil, fmt.Errorf("域名无效或为通配符（HTTP-01 不支持通配符）: %s", d)
		}
		clean = append(clean, d)
	}
	if len(clean) == 0 {
		return nil, errors.New("请填写域名")
	}
	if name == "" {
		name = clean[0]
	}
	c := &model.SslCert{Name: name, Domains: strings.Join(clean, ","), Source: "acme", AutoRenew: autoRenew, Status: "pending"}
	if err := a.DB.Create(c).Error; err != nil {
		return nil, err
	}
	a.Audit(act, "cert", "acme-request", name, c.Domains, true)
	go func() { _ = a.obtainACME(c.ID, act) }()
	return c, nil
}

func (a *App) obtainACME(id uint, act Actor) error {
	var c model.SslCert
	if err := a.DB.First(&c, id).Error; err != nil {
		return err
	}
	fail := func(err error) error {
		c.Message = err.Error()
		if c.CertFile == "" {
			c.Status = "error"
		}
		a.DB.Save(&c)
		a.Audit(act, "cert", "acme-obtain", c.Name, err.Error(), false)
		a.Alert("error", "cert", fmt.Sprintf("证书 %s 申请/续期失败: %s", c.Name, err))
		return err
	}
	cfg := a.Cfg.Get().ACME
	key, err := a.acmeAccountKey()
	if err != nil {
		return fail(err)
	}
	user := &acmeUser{email: cfg.Email, key: key}
	lc := lego.NewConfig(user)
	lc.CADirURL = cfg.DirectoryURL
	lc.Certificate.KeyType = certcrypto.RSA2048
	client, err := lego.NewClient(lc)
	if err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(a.ACMEWebroot(), 0o755); err != nil {
		return fail(err)
	}
	a.Chown(a.ACMEWebroot(), false)
	prov, err := webroot.NewHTTPProvider(a.ACMEWebroot())
	if err != nil {
		return fail(err)
	}
	if err := client.Challenge.SetHTTP01Provider(prov); err != nil {
		return fail(err)
	}
	reg, err := client.Registration.ResolveAccountByKey()
	if err != nil {
		reg, err = client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
		if err != nil {
			return fail(fmt.Errorf("ACME 账户注册失败: %w", err))
		}
	}
	user.reg = reg
	res, err := client.Certificate.Obtain(certificate.ObtainRequest{Domains: strings.Split(c.Domains, ","), Bundle: true})
	if err != nil {
		return fail(err)
	}
	if err := a.fillCert(&c, res.Certificate); err != nil {
		return fail(err)
	}
	if err := a.storeCertFiles(&c, res.Certificate, res.PrivateKey); err != nil {
		return fail(err)
	}
	now := time.Now()
	c.LastRenewAt = &now
	a.DB.Save(&c)
	a.ResolveAlerts("cert")
	a.Audit(act, "cert", "acme-obtain", c.Name, "签发成功，有效期至 "+c.NotAfter.Format("2006-01-02"), true)
	if c.Bound {
		return a.applyServices()
	}
	return nil
}

// RenewACME triggers renewal of one ACME certificate manually.
func (a *App) RenewACME(id uint, act Actor) error {
	var c model.SslCert
	if err := a.DB.First(&c, id).Error; err != nil {
		return ErrNotFound
	}
	if c.Source != "acme" {
		return errors.New("仅 ACME 证书支持续期，上传证书请重新上传")
	}
	if !a.Cfg.Get().ACME.Enabled {
		return errors.New("ACME 未启用")
	}
	go func() { _ = a.obtainACME(id, act) }()
	return nil
}

// CheckCerts refreshes statuses, raises expiry alerts and renews ACME certificates close to expiry.
func (a *App) CheckCerts() {
	cfg := a.Cfg.Get().ACME
	var certs []model.SslCert
	a.DB.Where("cert_file <> ''").Find(&certs)
	for _, c := range certs {
		st := certStatus(c.NotAfter, cfg.AlertBeforeDays)
		if st != c.Status {
			a.DB.Model(&c).Update("status", st)
		}
		days := int(time.Until(c.NotAfter).Hours() / 24)
		switch st {
		case "expired":
			a.Alert("error", "cert", fmt.Sprintf("证书 %s（%s）已过期", c.Name, c.Domains))
		case "expiring":
			a.Alert("warning", "cert", fmt.Sprintf("证书 %s（%s）将在 %d 天后过期", c.Name, c.Domains, days))
		}
		if c.Source == "acme" && c.AutoRenew && cfg.Enabled && time.Until(c.NotAfter) < time.Duration(cfg.RenewBeforeDays)*24*time.Hour {
			_ = a.obtainACME(c.ID, System)
		}
	}
}
