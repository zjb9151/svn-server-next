package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
)

const cookieName = "ssn_session"

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// loginLimiter blocks an IP+username after repeated failures.
type loginLimiter struct {
	mu   sync.Mutex
	fail map[string][]time.Time
}

func newLoginLimiter() *loginLimiter { return &loginLimiter{fail: map[string][]time.Time{}} }

const (
	maxFailures = 5
	failureSpan = 15 * time.Minute
)

func (l *loginLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.fail[key][:0]
	for _, t := range l.fail[key] {
		if time.Since(t) < failureSpan {
			recent = append(recent, t)
		}
	}
	l.fail[key] = recent
	return len(recent) >= maxFailures
}

func (l *loginLimiter) record(key string, success bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if success {
		delete(l.fail, key)
		return
	}
	l.fail[key] = append(l.fail[key], time.Now())
}

type loginReq struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (s *Server) login(c *gin.Context) {
	var in loginReq
	if !bind(c, &in) {
		return
	}
	key := c.ClientIP() + "|" + in.Username
	act := core.Actor{Name: in.Username, Type: "admin", IP: c.ClientIP()}
	if s.lim.blocked(key) {
		fail(c, http.StatusTooManyRequests, "登录失败次数过多，请 15 分钟后再试")
		return
	}
	var u model.SysUser
	err := s.app.DB.Where("username = ?", in.Username).First(&u).Error
	if err != nil || !u.Enabled || !core.CheckPassword(u.PasswordHash, in.Password) {
		s.lim.record(key, false)
		s.app.Audit(act, "auth", "login", in.Username, "用户名或密码错误", false)
		fail(c, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	s.lim.record(key, true)
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	token := hex.EncodeToString(buf)
	timeout := time.Duration(s.app.Cfg.Get().Server.SessionTimeoutMinutes) * time.Minute
	sess := model.SysSession{TokenHash: hashToken(token), UserID: u.ID, Username: u.Username, IP: c.ClientIP(),
		ExpiresAt: time.Now().Add(timeout)}
	if err := s.app.DB.Create(&sess).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now()
	s.app.DB.Model(&u).Updates(map[string]any{"last_login_at": &now, "last_login_ip": c.ClientIP()})
	s.app.Audit(act, "auth", "login", u.Username, "", true)
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(cookieName, token, 0, "/", "", c.Request.TLS != nil, true)
	ok(c, gin.H{"username": u.Username, "role": u.Role})
}

func (s *Server) logout(c *gin.Context) {
	if t, err := c.Cookie(cookieName); err == nil {
		s.app.DB.Where("token_hash = ?", hashToken(t)).Delete(&model.SysSession{})
	}
	s.app.Audit(actor(c), "auth", "logout", actor(c).Name, "", true)
	c.SetCookie(cookieName, "", -1, "/", "", false, true)
	ok(c, nil)
}

// authRequired validates the session cookie and slides its expiry (idle timeout).
// State-changing requests must carry X-Requested-With to block cross-site form posts.
func (s *Server) authRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.GetHeader("X-Requested-With") != "XMLHttpRequest" {
			fail(c, http.StatusForbidden, "非法请求")
			return
		}
		t, err := c.Cookie(cookieName)
		if err != nil || t == "" {
			fail(c, http.StatusUnauthorized, "请先登录")
			return
		}
		var sess model.SysSession
		if err := s.app.DB.Where("token_hash = ?", hashToken(t)).First(&sess).Error; err != nil || time.Now().After(sess.ExpiresAt) {
			fail(c, http.StatusUnauthorized, "登录已过期，请重新登录")
			return
		}
		var u model.SysUser
		if err := s.app.DB.First(&u, sess.UserID).Error; err != nil || !u.Enabled {
			fail(c, http.StatusUnauthorized, "账号不可用")
			return
		}
		timeout := time.Duration(s.app.Cfg.Get().Server.SessionTimeoutMinutes) * time.Minute
		if time.Until(sess.ExpiresAt) < timeout-time.Minute {
			s.app.DB.Model(&sess).Update("expires_at", time.Now().Add(timeout))
		}
		c.Set("username", u.Username)
		c.Set("user_id", u.ID)
		c.Set("role", u.Role)
		c.Next()
	}
}

func (s *Server) adminOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString("role") != "admin" {
			fail(c, http.StatusForbidden, "只读账号无权执行此操作")
			return
		}
		c.Next()
	}
}

func (s *Server) me(c *gin.Context) {
	ok(c, gin.H{"username": c.GetString("username"), "role": c.GetString("role"),
		"session_timeout_minutes": s.app.Cfg.Get().Server.SessionTimeoutMinutes})
}

func (s *Server) publicInfo(c *gin.Context) {
	ok(c, gin.H{"name": "svn-server-next", "realm": s.app.Cfg.Get().SVN.Realm})
}

type pwReq struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

func validAdminPassword(pw string) error {
	if len(pw) < 8 {
		return errors.New("密码长度不能少于 8 位")
	}
	return nil
}

func (s *Server) changeAdminPassword(c *gin.Context) {
	var in pwReq
	if !bind(c, &in) {
		return
	}
	var u model.SysUser
	if err := s.app.DB.First(&u, c.GetUint("user_id")).Error; err != nil {
		fail(c, http.StatusInternalServerError, "读取用户信息失败: "+err.Error())
		return
	}
	if !core.CheckPassword(u.PasswordHash, in.OldPassword) {
		s.app.Audit(actor(c), "auth", "password", u.Username, "原密码错误", false)
		fail(c, http.StatusBadRequest, "原密码错误")
		return
	}
	if err := validAdminPassword(in.NewPassword); err != nil {
		failErr(c, err)
		return
	}
	h, err := core.HashPassword(in.NewPassword)
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.app.DB.Model(&u).Update("password_hash", h).Error; err != nil {
		fail(c, http.StatusInternalServerError, "保存密码失败: "+err.Error())
		return
	}
	// invalidate other sessions of this user
	cur, _ := c.Cookie(cookieName)
	s.app.DB.Where("user_id = ? AND token_hash <> ?", u.ID, hashToken(cur)).Delete(&model.SysSession{})
	s.app.Audit(actor(c), "auth", "password", u.Username, "修改管理员密码", true)
	ok(c, nil)
}

// selfPassword lets an SVN account change its own password (public endpoint, rate limited).
func (s *Server) selfPassword(c *gin.Context) {
	var in struct {
		Username    string `json:"username" binding:"required"`
		OldPassword string `json:"old_password" binding:"required"`
		NewPassword string `json:"new_password" binding:"required"`
	}
	if c.GetHeader("X-Requested-With") != "XMLHttpRequest" {
		fail(c, http.StatusForbidden, "非法请求")
		return
	}
	if !bind(c, &in) {
		return
	}
	key := "svn|" + c.ClientIP() + "|" + in.Username
	if s.lim.blocked(key) {
		fail(c, http.StatusTooManyRequests, "失败次数过多，请 15 分钟后再试")
		return
	}
	if err := s.app.ChangeOwnPassword(in.Username, in.OldPassword, in.NewPassword, c.ClientIP()); err != nil {
		s.lim.record(key, false)
		failErr(c, err)
		return
	}
	s.lim.record(key, true)
	ok(c, nil)
}

// Platform admin management --------------------------------------------------

func (s *Server) listAdmins(c *gin.Context) {
	var list []model.SysUser
	s.app.DB.Order("id").Find(&list)
	ok(c, list)
}

func (s *Server) saveAdmin(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
		Enabled  bool   `json:"enabled"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Role != "admin" && in.Role != "viewer" {
		fail(c, http.StatusBadRequest, "角色只能是 admin 或 viewer")
		return
	}
	var u model.SysUser
	if c.Param("id") != "" {
		id, okk := idParam(c, "id")
		if !okk {
			return
		}
		if err := s.app.DB.First(&u, id).Error; err != nil {
			fail(c, http.StatusNotFound, "管理员不存在")
			return
		}
		if u.ID == c.GetUint("user_id") && (!in.Enabled || in.Role != "admin") {
			fail(c, http.StatusBadRequest, "不能禁用或降级当前登录账号")
			return
		}
	} else {
		in.Username = strings.TrimSpace(in.Username)
		if !core.NameRe.MatchString(in.Username) {
			fail(c, http.StatusBadRequest, "用户名格式无效")
			return
		}
		var n int64
		s.app.DB.Model(&model.SysUser{}).Where("username = ?", in.Username).Count(&n)
		if n > 0 {
			fail(c, http.StatusBadRequest, "用户名已存在")
			return
		}
		u.Username = in.Username
		if in.Password == "" {
			fail(c, http.StatusBadRequest, "请设置密码")
			return
		}
	}
	if in.Password != "" {
		if err := validAdminPassword(in.Password); err != nil {
			failErr(c, err)
			return
		}
		u.PasswordHash, _ = core.HashPassword(in.Password)
	}
	u.Role, u.Enabled = in.Role, in.Enabled
	if err := s.app.DB.Save(&u).Error; err != nil {
		failErr(c, err)
		return
	}
	if !u.Enabled || in.Password != "" {
		s.app.DB.Where("user_id = ?", u.ID).Delete(&model.SysSession{})
	}
	s.app.Audit(actor(c), "admin", "save", u.Username, "role="+u.Role, true)
	ok(c, u)
}

func (s *Server) deleteAdmin(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if id == c.GetUint("user_id") {
		fail(c, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	var u model.SysUser
	if err := s.app.DB.First(&u, id).Error; err != nil {
		fail(c, http.StatusNotFound, "管理员不存在")
		return
	}
	s.app.DB.Where("user_id = ?", id).Delete(&model.SysSession{})
	s.app.DB.Delete(&u)
	s.app.Audit(actor(c), "admin", "delete", u.Username, "", true)
	ok(c, nil)
}
