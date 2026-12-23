package core

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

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
	// Path registers an existing on-disk repository instead of creating a new one.
	Path string `json:"path,omitempty"`
	// KeepInPlace registers the repository in its current directory instead of moving a
	// copy into repos_dir. svnserve and Apache still reach it because a directory link is
	// created at <repos_dir>/<name> pointing at the original location.
	KeepInPlace bool `json:"keep_in_place,omitempty"`
}

// CreateRepo runs svnadmin create, installs hook entry scripts and records the repository.
// When in.Path points at an existing native repository it is imported (see ImportRepo).
func (a *App) CreateRepo(in RepoInput, act Actor) (*model.SvnRepo, error) {
	if strings.TrimSpace(in.Path) != "" {
		return a.ImportRepo(in.Path, in, act)
	}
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

// isEmptyRepo reports whether path is a readable native SVN repository with no commits.
func (a *App) isEmptyRepo(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	rev, err := a.SVN.Youngest(path)
	return err == nil && rev == 0
}

func (a *App) hasCommits(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	rev, err := a.SVN.Youngest(path)
	return err == nil && rev > 0
}

// validRepoDir reports whether dir is a readable native SVN repository.
func (a *App) validRepoDir(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "format")); err != nil {
		return errors.New("指定的目录不是有效的 SVN 仓库")
	}
	if _, err := a.SVN.Youngest(dir); err != nil {
		return fmt.Errorf("指定的目录不是有效的 SVN 仓库: %w", err)
	}
	return nil
}

// ImportRepo registers an existing native repository found on disk. svnserve and Apache
// expose repositories from <repos_dir>/<name>, so a repository located elsewhere (or
// renamed on import) is either copied/moved into that location or, when in.KeepInPlace is
// set, left where it is and reached through a directory link. An empty placeholder left by
// an earlier failed import (revision 0) is replaced by the real repository.
func (a *App) ImportRepo(srcPath string, in RepoInput, act Actor) (*model.SvnRepo, error) {
	if err := validName("仓库", in.Name); err != nil {
		return nil, err
	}
	srcAbs, err := filepath.Abs(strings.TrimSpace(srcPath))
	if err != nil {
		return nil, fmt.Errorf("仓库路径无效: %w", err)
	}
	// A scan of repos_dir can also report a kept-in-place repository through its alias
	// link; when the admin re-imports or keeps it, make sure the path is recognized.
	viaLink := false
	if target := linkTarget(srcAbs); target != "" {
		if abs, err := filepath.Abs(target); err == nil {
			srcAbs = abs
			viaLink = true
		}
	}
	if err := a.validRepoDir(srcAbs); err != nil {
		return nil, err
	}
	if (in.KeepInPlace || viaLink) && !sameDir(srcAbs, a.RepoPath(in.Name)) {
		in.KeepInPlace = true
		return a.importRepoInPlace(srcAbs, in, act)
	}
	dest := a.RepoPath(in.Name)

	r, regErr := a.GetRepoByName(in.Name)
	replacing := false
	prevPath := ""
	if regErr == nil {
		if !sameDir(r.Path, dest) || !a.isEmptyRepo(r.Path) || sameDir(srcAbs, r.Path) {
			return nil, errors.New("仓库名称已存在")
		}
		replacing = true
		prevPath = r.Path
	}
	if !sameDir(srcAbs, dest) {
		if _, err := os.Stat(dest); err == nil && !replacing && !a.isEmptyRepo(dest) {
			return nil, errors.New("目标位置已存在同名目录: " + dest)
		}
	}

	type displacedDir struct{ orig, backup string }
	var backups []displacedDir
	displace := func(p string) error {
		if _, err := os.Stat(p); err != nil {
			return nil
		}
		bak := p + ".empty-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(p, bak); err != nil {
			return err
		}
		backups = append(backups, displacedDir{p, bak})
		return nil
	}
	restore := func() {
		for i := len(backups) - 1; i >= 0; i-- {
			_ = os.Rename(backups[i].backup, backups[i].orig)
		}
	}
	restoreSource := func() {
		if sameDir(srcAbs, dest) {
			return
		}
		if _, err := os.Stat(dest); err != nil {
			return
		}
		if err := os.Rename(dest, srcAbs); err != nil {
			if cerr := copyDir(dest, srcAbs); cerr == nil {
				_ = os.RemoveAll(dest)
			}
		}
	}

	if !sameDir(srcAbs, dest) {
		if err := displace(dest); err != nil {
			return nil, fmt.Errorf("无法替换空仓库目录: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			restore()
			return nil, err
		}
		if err := os.Rename(srcAbs, dest); err != nil {
			// Different volume: copy the tree and remove the source on success.
			if cerr := copyDir(srcAbs, dest); cerr != nil {
				_ = os.RemoveAll(dest)
				restore()
				return nil, fmt.Errorf("移动仓库目录失败: %w", cerr)
			}
			_ = os.RemoveAll(srcAbs)
		}
	}

	if replacing {
		r.Path = dest
		r.External = false
		if in.Description != "" {
			r.Description = in.Description
		}
	} else {
		r = &model.SvnRepo{
			Name: in.Name, Description: in.Description, Path: dest, Enabled: true,
			SvnEnabled: true, HTTPEnabled: true,
			AllowRevpropChange: a.Cfg.Get().Hooks.DefaultAllowRevpropChange,
		}
	}
	if err := a.DB.Save(r).Error; err != nil {
		if replacing {
			r.Path = prevPath
		}
		restoreSource()
		restore()
		return nil, err
	}
	if err := a.InstallHookEntries(r); err != nil {
		if replacing {
			r.Path = prevPath
		} else {
			a.DB.Delete(r)
		}
		restoreSource()
		restore()
		return nil, err
	}
	for _, b := range backups {
		_ = os.RemoveAll(b.backup)
	}
	a.Chown(dest, true)
	detail := dest
	if replacing {
		detail = "替换空仓库: " + dest
	}
	a.Audit(act, "repo", "import", in.Name, detail, true)
	return r, a.SyncAccess()
}

// importRepoInPlace registers a repository that stays in its original directory. The
// service configuration only exposes <repos_dir> to svnserve (and mod_dav_svn), so a
// directory link at <repos_dir>/<name> keeps the repository reachable under its URL
// without copying (or moving) the data.
func (a *App) importRepoInPlace(srcAbs string, in RepoInput, act Actor) (*model.SvnRepo, error) {
	dest := a.RepoPath(in.Name)

	var displaced []struct{ orig, backup string } // empty placeholders moved aside
	restore := func() {
		for i := len(displaced) - 1; i >= 0; i-- {
			_ = os.Rename(displaced[i].backup, displaced[i].orig)
		}
	}
	discard := func() {
		for _, d := range displaced {
			_ = removeDirLink(d.backup)
			_ = os.RemoveAll(d.backup)
		}
	}

	r, regErr := a.GetRepoByName(in.Name)
	replacing := false
	prevPath := ""
	prevExternal := false
	if regErr == nil {
		// An empty placeholder created by an earlier failed import may be replaced; a
		// registered repository that already holds commits keeps its name.
		if !a.isEmptyRepo(r.Path) || sameDir(r.Path, srcAbs) {
			return nil, errors.New("仓库名称已存在")
		}
		replacing = true
		prevPath = r.Path
		prevExternal = r.External
	}

	linked := false
	if !sameDir(srcAbs, dest) {
		if _, err := os.Stat(dest); err == nil {
			// The alias location must be free. A link that already points at this very
			// repository (found through a repos_dir scan) is kept as-is; an empty
			// placeholder from a failed import is moved aside; anything else is refused.
			if isDirLink(dest) && sameDir(linkTarget(dest), srcAbs) {
				// already aliased
			} else if !a.isEmptyRepo(dest) {
				return nil, errors.New("目标位置已存在同名目录: " + dest)
			} else {
				bak := dest + ".empty-" + strconv.FormatInt(time.Now().UnixNano(), 10)
				if err := os.Rename(dest, bak); err != nil {
					return nil, fmt.Errorf("无法替换空仓库目录: %w", err)
				}
				displaced = append(displaced, struct{ orig, backup string }{dest, bak})
				if err := createDirLink(srcAbs, dest); err != nil {
					restore()
					return nil, fmt.Errorf("创建仓库目录链接失败: %w", err)
				}
				linked = true
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				restore()
				return nil, err
			}
			if err := createDirLink(srcAbs, dest); err != nil {
				restore()
				return nil, fmt.Errorf("创建仓库目录链接失败: %w", err)
			}
			linked = true
		}
	}

	if replacing {
		r.Path = srcAbs
		r.External = true
		if in.Description != "" {
			r.Description = in.Description
		}
	} else {
		r = &model.SvnRepo{
			Name: in.Name, Description: in.Description, Path: srcAbs, Enabled: true, External: true,
			SvnEnabled: true, HTTPEnabled: true,
			AllowRevpropChange: a.Cfg.Get().Hooks.DefaultAllowRevpropChange,
		}
	}
	fail := func(err error) (*model.SvnRepo, error) {
		if replacing {
			r.Path = prevPath
			r.External = prevExternal
			a.DB.Save(r)
		} else {
			a.DB.Delete(r)
		}
		if linked {
			_ = removeDirLink(dest)
		}
		restore()
		return nil, err
	}
	if err := a.DB.Save(r).Error; err != nil {
		return fail(err)
	}
	if err := a.InstallHookEntries(r); err != nil {
		return fail(err)
	}
	discard()
	a.Chown(srcAbs, true)
	detail := srcAbs + "（保留原目录，已创建目录链接 " + dest + "）"
	if replacing {
		detail = "替换空仓库: " + detail
	}
	a.Audit(act, "repo", "import", in.Name, detail, true)
	return r, a.SyncAccess()
}

// SyncExternalLinks ensures every kept-in-place repository has a directory link at
// <repos_dir>/<name>. It is called after storage settings change so changed repos_dir
// locations keep exposing external repositories.
func (a *App) SyncExternalLinks() error {
	var repos []model.SvnRepo
	if err := a.DB.Where("external = ?", true).Find(&repos).Error; err != nil {
		return err
	}
	for _, r := range repos {
		dest := a.RepoPath(r.Name)
		if sameDir(dest, r.Path) || (isDirLink(dest) && sameDir(linkTarget(dest), r.Path)) {
			continue
		}
		if _, err := os.Stat(dest); err == nil {
			continue // never overwrite an unrelated entry
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := createDirLink(r.Path, dest); err != nil {
			return fmt.Errorf("创建仓库目录链接失败 (%s): %w", r.Name, err)
		}
	}
	return nil
}

func sameDir(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// copyDir recursively copies src into dst (used when a move crosses filesystems).
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil // skip symlinks / special files
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		info, err := d.Info()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// ScanResult holds the result of scanning repositories.
type ScanResult struct {
	Found    []ScanRepo  `json:"found"`    // repositories found on disk
	Imported []string    `json:"imported"` // successfully imported
	Existing []string    `json:"existing"` // already registered
	Failed   []ScanError `json:"failed"`   // import failed
}

type ScanRepo struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Outside reports that the repository lives outside the configured repos_dir, so
	// importing it requires choosing between copying it in and keeping it in place.
	Outside bool `json:"outside"`
}

type ScanError struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ScanRepos scans a directory for native repositories.
func (a *App) ScanRepos(dir string, act Actor) (*ScanResult, error) {
	reposDir := a.Cfg.Get().Storage.ReposDir
	if dir == "" {
		dir = reposDir
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	result := &ScanResult{Found: []ScanRepo{}, Imported: []string{}, Existing: []string{}, Failed: []ScanError{}}
	for _, e := range ents {
		name := e.Name()
		path := filepath.Join(dir, name)
		// Directory links (a kept-in-place repository's alias in repos_dir) are not
		// reported as directories by ReadDir on every platform, so check the link too.
		if !e.IsDir() && !isDirLink(path) {
			continue
		}
		// Check if it's a valid SVN repo
		if _, err := os.Stat(filepath.Join(path, "format")); err != nil {
			continue
		}
		result.Found = append(result.Found, ScanRepo{Name: name, Path: path, Outside: !a.insideReposDir(path)})
		if reg, err := a.GetRepoByName(name); err == nil {
			// An empty registered placeholder may be replaced by a real repository found
			// elsewhere; only mark it existing when the scanned path itself is registered,
			// the registered repository has commits, or the scanned copy is also empty.
			if a.registeredAt(reg, path) || !a.isEmptyRepo(reg.Path) || !a.hasCommits(path) {
				result.Existing = append(result.Existing, name)
			}
		}
	}
	return result, nil
}

// registeredAt reports whether a scanned path already refers to the registered repository,
// following directory links so an external repository found through its alias still counts
// as registered.
func (a *App) registeredAt(reg *model.SvnRepo, path string) bool {
	if sameDir(reg.Path, path) {
		return true
	}
	if target := linkTarget(path); target != "" && sameDir(reg.Path, target) {
		return true
	}
	return false
}

// insideReposDir reports whether path is a repository located directly inside repos_dir.
// A directory link inside repos_dir that points elsewhere counts as outside: such a
// repository is only reachable through its link and is best kept in its original place.
func (a *App) insideReposDir(path string) bool {
	dir := a.Cfg.Get().Storage.ReposDir
	if strings.TrimSpace(dir) == "" {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	parent, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	return sameDir(filepath.Dir(abs), parent) && linkTarget(abs) == ""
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
		if containsString(result.Existing, repo.Name) {
			continue
		}
		if _, err := a.ImportRepo(repo.Path, RepoInput{Name: repo.Name}, act); err != nil {
			continue
		}
		imported = append(imported, repo.Name)
	}
	return imported, nil
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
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
		// Already registered: result.Existing was populated by ScanRepos.
		if containsString(result.Existing, repo.Name) {
			continue
		}
		if _, err := a.ImportRepo(repo.Path, RepoInput{Name: repo.Name}, act); err != nil {
			result.Failed = append(result.Failed, ScanError{Name: repo.Name, Reason: err.Error()})
			continue
		}
		result.Imported = append(result.Imported, repo.Name)
	}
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
// An external repository is only re-aliased: its data stays in the original directory and
// the directory link inside repos_dir is renamed so the checkout URL follows the new name.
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
	old := r.Name
	if r.External {
		link := a.RepoPath(old)
		moved := false
		if isDirLink(link) {
			if err := os.Rename(link, newPath); err != nil {
				return nil, fmt.Errorf("重命名仓库目录链接失败: %w", err)
			}
			moved = true
		} else if err := createDirLink(r.Path, newPath); err != nil {
			return nil, fmt.Errorf("创建仓库目录链接失败: %w", err)
		}
		r.Name = newName
		if err := a.DB.Save(r).Error; err != nil {
			if moved {
				_ = os.Rename(newPath, link)
			} else {
				_ = removeDirLink(newPath)
			}
			return nil, err
		}
		a.Audit(act, "repo", "rename", old, "新名称: "+newName+"（保留原目录 "+r.Path+"）", true)
		return r, a.SyncAccess()
	}
	if err := os.Rename(r.Path, newPath); err != nil {
		return nil, fmt.Errorf("重命名仓库目录失败（可能有客户端正在访问）: %w", err)
	}
	r.Name, r.Path = newName, newPath
	if err := a.DB.Save(r).Error; err != nil {
		_ = os.Rename(newPath, filepath.Join(filepath.Dir(newPath), old))
		return nil, err
	}
	a.Audit(act, "repo", "rename", old, "新名称: "+newName, true)
	return r, a.SyncAccess()
}

// DeleteRepo removes the repository and its metadata. Backup files are kept unless deleteBackups.
// An external repository is only unregistered: its data lives in a directory this program
// did not create, so only the alias inside repos_dir is removed and the original directory
// is left untouched.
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
	detail := fmt.Sprintf("删除备份: %v", deleteBackups)
	if r.External {
		if err := removeDirLink(a.RepoPath(r.Name)); err != nil {
			return fmt.Errorf("删除仓库目录链接失败: %w", err)
		}
		detail = "仅解除管理，原目录保留: " + r.Path
	} else if err := os.RemoveAll(r.Path); err != nil {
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
	a.Audit(act, "repo", "delete", r.Name, detail, true)
	return a.SyncAccess()
}
