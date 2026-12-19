package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gorm.io/gorm"

	"github.com/zjb9151/svn-server-next/internal/model"
)

var NameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

var ErrNotFound = errors.New("记录不存在")

func validName(kind, n string) error {
	if !NameRe.MatchString(n) || strings.HasSuffix(n, ".") {
		return fmt.Errorf("%s名称只能包含字母、数字、下划线、点和短横线，长度 1-64，且以字母或数字开头", kind)
	}
	return nil
}

func (a *App) RepoPath(name string) string {
	return filepath.Join(a.Cfg.Get().Storage.ReposDir, name)
}

func (a *App) GetRepo(id uint) (*model.SvnRepo, error) {
	var r model.SvnRepo
	if err := a.DB.First(&r, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &r, nil
}

func (a *App) GetRepoByName(name string) (*model.SvnRepo, error) {
	var r model.SvnRepo
	if err := a.DB.Where("name = ?", name).First(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &r, nil
}

type RepoInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Layout creates trunk/branches/tags in r1 when true.
	Layout bool `json:"layout"`
}

// CreateRepo runs svnadmin create, installs hook entry scripts and records the repository.
func (a *App) CreateRepo(in RepoInput, act Actor) (*model.SvnRepo, error) {
	if err := validName("仓库", in.Name); err != nil {
		return nil, err
	}
	var n int64
	a.DB.Model(&model.SvnRepo{}).Where("name = ?", in.Name).Count(&n)
	path := a.RepoPath(in.Name)
	if n > 0 {
		return nil, errors.New("仓库名称已存在")
	}
	if _, err := os.Stat(path); err == nil {
		return nil, errors.New("仓库目录已存在，可使用“导入已有仓库”功能")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := a.SVN.Create(path); err != nil {
		return nil, err
	}
	r := &model.SvnRepo{
		Name: in.Name, Description: in.Description, Path: path, Enabled: true,
		SvnEnabled: true, HTTPEnabled: true,
		AllowRevpropChange: a.Cfg.Get().Hooks.DefaultAllowRevpropChange,
	}
	// The layout commit is made before hook entries exist, so user hooks never see it.
	if in.Layout {
		if err := a.SVN.Mkdirs(path, act.Name, "初始化标准目录结构", "trunk", "branches", "tags"); err != nil {
			_ = os.RemoveAll(path)
			return nil, fmt.Errorf("初始化目录结构失败: %w", err)
		}
	}
	if err := a.DB.Create(r).Error; err != nil {
		_ = os.RemoveAll(path)
		return nil, err
	}
	if err := a.InstallHookEntries(r); err != nil {
		return nil, err
	}
	a.Chown(path, true)
	a.Audit(act, "repo", "create", in.Name, in.Description, true)
	return r, a.SyncAccess()
}

// ScanResult holds the result of scanning repositories.
type ScanResult struct {
	Found    []ScanRepo `json:"found"`     // repositories found on disk
	Imported []string   `json:"imported"`  // successfully imported
	Existing []string   `json:"existing"`  // already registered
	Failed   []ScanError `json:"failed"`    // import failed
}

type ScanRepo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type ScanError struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ScanRepos scans a directory for native repositories.
func (a *App) ScanRepos(dir string, act Actor) (*ScanResult, error) {
	if dir == "" {
		dir = a.Cfg.Get().Storage.ReposDir
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	result := &ScanResult{Found: []ScanRepo{}, Imported: []string{}, Existing: []string{}, Failed: []ScanError{}}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		path := filepath.Join(dir, name)
		// Check if it's a valid SVN repo
		if _, err := os.Stat(filepath.Join(path, "format")); err != nil {
			continue
		}
		result.Found = append(result.Found, ScanRepo{Name: name, Path: path})
	}
	return result, nil
}

// ImportRepos registers existing native repositories found in repos_dir that are not yet managed.
func (a *App) ImportRepos(act Actor) ([]string, error) {
	result, err := a.ScanRepos("", act)
	if err != nil {
		return nil, err
	}
	imported := []string{}
	for _, repo := range result.Found {
		if err := validName("仓库", repo.Name); err != nil {
			continue
		}
		if _, err := a.GetRepoByName(repo.Name); err == nil {
			continue
		}
		if _, err := a.SVN.Youngest(repo.Path); err != nil {
			continue
		}
		r := &model.SvnRepo{Name: repo.Name, Path: repo.Path, Enabled: true, SvnEnabled: true, HTTPEnabled: true,
			AllowRevpropChange: a.Cfg.Get().Hooks.DefaultAllowRevpropChange}
		if err := a.DB.Create(r).Error; err != nil {
			return imported, err
		}
		if err := a.InstallHookEntries(r); err != nil {
			return imported, err
		}
		a.Chown(repo.Path, true)
		imported = append(imported, repo.Name)
		a.Audit(act, "repo", "import", repo.Name, "", true)
	}
	return imported, a.SyncAccess()
}

// ImportReposDetailed scans and imports repositories with detailed results.
func (a *App) ImportReposDetailed(dir string, act Actor) (*ScanResult, error) {
	if dir == "" {
		dir = a.Cfg.Get().Storage.ReposDir
	}
	result, err := a.ScanRepos(dir, act)
	if err != nil {
		return nil, err
	}
	for _, repo := range result.Found {
		// Validate name
		if err := validName("仓库", repo.Name); err != nil {
			result.Failed = append(result.Failed, ScanError{Name: repo.Name, Reason: "无效的仓库名称"})
			continue
		}
		// Check if already exists
		if _, err := a.GetRepoByName(repo.Name); err == nil {
			result.Existing = append(result.Existing, repo.Name)
			continue
		}
		// Check if valid SVN repo
		if _, err := a.SVN.Youngest(repo.Path); err != nil {
			result.Failed = append(result.Failed, ScanError{Name: repo.Name, Reason: "无效的 SVN 仓库"})
			continue
		}
		// Create record
		r := &model.SvnRepo{Name: repo.Name, Path: repo.Path, Enabled: true, SvnEnabled: true, HTTPEnabled: true,
			AllowRevpropChange: a.Cfg.Get().Hooks.DefaultAllowRevpropChange}
		if err := a.DB.Create(r).Error; err != nil {
			result.Failed = append(result.Failed, ScanError{Name: repo.Name, Reason: "数据库错误: " + err.Error()})
			continue
		}
		if err := a.InstallHookEntries(r); err != nil {
			result.Failed = append(result.Failed, ScanError{Name: repo.Name, Reason: "钩子安装失败: " + err.Error()})
			a.DB.Delete(r)
			continue
		}
		a.Chown(repo.Path, true)
		result.Imported = append(result.Imported, repo.Name)
		a.Audit(act, "repo", "import", repo.Name, "", true)
	}
	a.SyncAccess()
	return result, nil
}

type RepoUpdate struct {
	Description        *string `json:"description"`
	Enabled            *bool   `json:"enabled"`
	SvnEnabled         *bool   `json:"svn_enabled"`
	HTTPEnabled        *bool   `json:"http_enabled"`
	AllowRevpropChange *bool   `json:"allow_revprop_change"`
}

func (a *App) UpdateRepo(id uint, in RepoUpdate, act Actor) (*model.SvnRepo, error) {
	r, err := a.GetRepo(id)
	if err != nil {
		return nil, err
	}
	changes := []string{}
	if in.Description != nil {
		r.Description = *in.Description
	}
	set := func(dst *bool, v *bool, label string) {
		if v != nil && *dst != *v {
			*dst = *v
			changes = append(changes, fmt.Sprintf("%s=%v", label, *v))
		}
	}
	set(&r.Enabled, in.Enabled, "enabled")
	set(&r.SvnEnabled, in.SvnEnabled, "svn_enabled")
	set(&r.HTTPEnabled, in.HTTPEnabled, "http_enabled")
	set(&r.AllowRevpropChange, in.AllowRevpropChange, "allow_revprop_change")
	if err := a.DB.Save(r).Error; err != nil {
		return nil, err
	}
	a.Audit(act, "repo", "update", r.Name, strings.Join(changes, ", "), true)
	return r, a.SyncAccess()
}

// RenameRepo moves the repository directory and updates every name based reference.
func (a *App) RenameRepo(id uint, newName string, act Actor) (*model.SvnRepo, error) {
	if err := validName("仓库", newName); err != nil {
		return nil, err
	}
	r, err := a.GetRepo(id)
	if err != nil {
		return nil, err
	}
	if r.Name == newName {
		return r, nil
	}
	if _, err := a.GetRepoByName(newName); err == nil {
		return nil, errors.New("仓库名称已存在")
	}
	newPath := a.RepoPath(newName)
	if _, err := os.Stat(newPath); err == nil {
		return nil, errors.New("目标目录已存在")
	}
	unlock, err := a.lockBackup(r.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := os.Rename(r.Path, newPath); err != nil {
		return nil, fmt.Errorf("重命名仓库目录失败（可能有客户端正在访问）: %w", err)
	}
	old := r.Name
	r.Name, r.Path = newName, newPath
	if err := a.DB.Save(r).Error; err != nil {
		_ = os.Rename(newPath, filepath.Join(filepath.Dir(newPath), old))
		return nil, err
	}
	a.Audit(act, "repo", "rename", old, "新名称: "+newName, true)
	return r, a.SyncAccess()
}

// DeleteRepo removes the repository and its metadata. Backup files are kept unless deleteBackups.
func (a *App) DeleteRepo(id uint, deleteBackups bool, act Actor) error {
	r, err := a.GetRepo(id)
	if err != nil {
		return err
	}
	unlock, err := a.lockBackup(r.ID)
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.RemoveAll(r.Path); err != nil {
		return fmt.Errorf("删除仓库目录失败: %w", err)
	}
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		var hookIDs []uint
		tx.Model(&model.SvnRepoHook{}).Where("repo_id = ?", r.ID).Pluck("id", &hookIDs)
		if len(hookIDs) > 0 {
			tx.Where("hook_id IN ?", hookIDs).Delete(&model.SvnHookHistory{})
		}
		tx.Where("repo_id = ?", r.ID).Delete(&model.SvnRepoHook{})
		tx.Where("repo_id = ?", r.ID).Delete(&model.SvnRepoPermission{})
		tx.Where("repo_id = ?", r.ID).Delete(&model.SvnBackupTask{})
		if deleteBackups {
			var recs []model.SvnBackupRecord
			tx.Where("repo_id = ?", r.ID).Find(&recs)
			for _, rec := range recs {
				_ = os.Remove(rec.File)
			}
			tx.Where("repo_id = ?", r.ID).Delete(&model.SvnBackupRecord{})
		}
		return tx.Delete(r).Error
	})
	if err != nil {
		return err
	}
	a.Unschedule(r.ID)
	a.Audit(act, "repo", "delete", r.Name, fmt.Sprintf("删除备份: %v", deleteBackups), true)
	return a.SyncAccess()
}
