package core

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/zjb9151/svn-server-next/internal/model"
)

// Generated access files. They are owned exclusively by svn-server-next.
const generatedHeader = "### 此文件由 svn-server-next 自动生成，请勿手动修改，修改将在下次同步时被覆盖。\n"

func (a *App) ConfDir() string { return filepath.Join(a.Cfg.Get().Storage.DataDir, "conf") }

func (a *App) PasswdFile() string    { return filepath.Join(a.ConfDir(), "passwd") }
func (a *App) HtpasswdFile() string  { return filepath.Join(a.ConfDir(), "htpasswd") }
func (a *App) AuthzSvnFile() string  { return filepath.Join(a.ConfDir(), "authz-svn") }
func (a *App) AuthzHTTPFile() string { return filepath.Join(a.ConfDir(), "authz-http") }

// HashPassword returns an Apache compatible bcrypt hash ($2y$).
func HashPassword(pw string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	s := string(h)
	if strings.HasPrefix(s, "$2a$") {
		s = "$2y$" + s[4:]
	}
	return s, nil
}

func CheckPassword(hash, pw string) bool {
	if strings.HasPrefix(hash, "$2y$") {
		hash = "$2a$" + hash[4:]
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// WriteFile writes data atomically (temp file + rename) so readers never see partial content,
// and hands the file to the configured run user. Unchanged files are left untouched.
func (a *App) WriteFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	a.Chown(path, false)
	return nil
}

// SyncAccess regenerates passwd, htpasswd, authz-svn and authz-http from the database.
// svnserve and mod_authz_svn/mod_authn_file re-read these files on change, so no service reload is needed.
func (a *App) SyncAccess() error {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()

	var accounts []model.SvnAccount
	if err := a.DB.Preload("Groups").Order("username").Find(&accounts).Error; err != nil {
		return err
	}
	var groups []model.SvnGroup
	if err := a.DB.Preload("Members").Order("name").Find(&groups).Error; err != nil {
		return err
	}
	var repos []model.SvnRepo
	if err := a.DB.Order("name").Find(&repos).Error; err != nil {
		return err
	}
	var perms []model.SvnRepoPermission
	if err := a.DB.Order("repo_id, path, subject_type, subject_id").Find(&perms).Error; err != nil {
		return err
	}

	var passwd, htpasswd bytes.Buffer
	passwd.WriteString(generatedHeader + "[users]\n")
	userByID := map[uint]model.SvnAccount{}
	for _, acc := range accounts {
		if !acc.Enabled {
			continue
		}
		pw, err := a.Box.Decrypt(acc.PasswordEnc)
		if err != nil {
			return fmt.Errorf("解密账号 %s 密码失败: %w", acc.Username, err)
		}
		userByID[acc.ID] = acc
		fmt.Fprintf(&passwd, "%s = %s\n", acc.Username, pw)
		fmt.Fprintf(&htpasswd, "%s:%s\n", acc.Username, acc.PasswordHash)
	}

	groupByID := map[uint]string{}
	var groupSection bytes.Buffer
	groupSection.WriteString("[groups]\n")
	for _, g := range groups {
		members := []string{}
		for _, m := range g.Members {
			if _, ok := userByID[m.ID]; ok {
				members = append(members, m.Username)
			}
		}
		// Groups without enabled members are omitted, and so are rules referencing them:
		// an undefined group in a rule would make the whole authz file invalid.
		if len(members) == 0 {
			continue
		}
		sort.Strings(members)
		groupByID[g.ID] = g.Name
		fmt.Fprintf(&groupSection, "%s = %s\n", g.Name, strings.Join(members, ", "))
	}

	permsByRepo := map[uint][]model.SvnRepoPermission{}
	for _, p := range perms {
		permsByRepo[p.RepoID] = append(permsByRepo[p.RepoID], p)
	}

	svnPrefix := strings.Trim(a.Cfg.Get().AccessPathPrefix(), "/")
	build := func(protocolOn func(model.SvnRepo) bool, repoKey func(model.SvnRepo) string) []byte {
		var b bytes.Buffer
		b.WriteString(generatedHeader)
		b.Write(groupSection.Bytes())
		for _, r := range repos {
			name := repoKey(r)
			b.WriteString("\n")
			if !r.Enabled || !protocolOn(r) {
				fmt.Fprintf(&b, "# 仓库已禁用或已关闭该协议的访问\n[%s:/]\n* =\n", name)
				continue
			}
			sections := map[string][]string{}
			order := []string{}
			for _, p := range permsByRepo[r.ID] {
				var subj string
				switch p.SubjectType {
				case model.SubjectUser:
					u, ok := userByID[p.SubjectID]
					if !ok {
						continue
					}
					subj = u.Username
				case model.SubjectGroup:
					g, ok := groupByID[p.SubjectID]
					if !ok {
						continue
					}
					subj = "@" + g
				case model.SubjectAll:
					subj = "*"
				default:
					continue
				}
				acc := p.Access
				if acc == model.AccessNone {
					acc = ""
				}
				if _, ok := sections[p.Path]; !ok {
					order = append(order, p.Path)
				}
				sections[p.Path] = append(sections[p.Path], fmt.Sprintf("%s = %s", subj, acc))
			}
			if len(order) == 0 {
				fmt.Fprintf(&b, "[%s:/]\n", name)
				continue
			}
			sort.Strings(order)
			for _, path := range order {
				fmt.Fprintf(&b, "[%s:%s]\n%s\n", name, path, strings.Join(sections[path], "\n"))
			}
		}
		return b.Bytes()
	}

	files := []struct {
		path string
		data []byte
	}{
		{a.PasswdFile(), passwd.Bytes()},
		{a.HtpasswdFile(), htpasswd.Bytes()},
		{a.AuthzSvnFile(), build(func(r model.SvnRepo) bool { return r.SvnEnabled }, func(r model.SvnRepo) string {
			if svnPrefix == "" {
				return r.Name
			}
			return svnPrefix + "/" + r.Name
		})},
		{a.AuthzHTTPFile(), build(func(r model.SvnRepo) bool { return r.HTTPEnabled }, func(r model.SvnRepo) string { return r.Name })},
	}
	for _, f := range files {
		if err := a.WriteFile(f.path, f.data, 0o640); err != nil {
			return err
		}
	}
	return nil
}
