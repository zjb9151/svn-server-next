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

// ServeBase is the svnserve virtual root (-r). Checkout URLs include the shared path
// prefix, so repositories are published under ServeBase/<prefix>/<name>.
func (a *App) ServeBase() string {
	return filepath.Join(a.Cfg.Get().Storage.DataDir, "runtime", "serve-root")
}

// ServeRoot is the directory exposed to Apache (SVNParentPath) and holding a directory
// link named after every registered repository. It sits under ServeBase at the shared
// URL prefix so svn:// and http(s):// both resolve <prefix>/<name>.
func (a *App) ServeRoot() string {
	prefix := strings.Trim(a.Cfg.Get().AccessPathPrefix(), "/")
	if prefix == "" {
		return a.ServeBase()
	}
	return filepath.Join(append([]string{a.ServeBase()}, strings.Split(prefix, "/")...)...)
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
	// copy into repos_dir. The repository stays where it is and is exposed through the
	// internal serve root just like every other repository.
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
	if err := a.syncServeLink(r.Name, r.Path); err != nil {
		_ = a.DB.Delete(r)
		_ = os.RemoveAll(path)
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

// ImportRepo registers an existing native repository found on disk. Repositories are
// served through the internal serve root (see ServeRoot), so a repository located elsewhere
// (or renamed on import) is either copied/moved into <repos_dir>/<name> or, when
// in.KeepInPlace is set, left where it is and simply registered. An empty placeholder left
// by an earlier failed import (revision 0) is replaced by the real repository.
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
	if err := a.syncServeLink(r.Name, r.Path); err != nil {
		if replacing {
			r.Path = prevPath
			a.DB.Save(r)
		} else {
			a.DB.Delete(r)
		}
		restoreSource()
		restore()
		return nil, err
	}
	_ = a.removeLegacyRepoLink(r.Name, "")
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
// repository is exposed to svnserve/Apache through a directory link in the internal
// serve root (see ServeRoot); repos_dir stays free of links that look like duplicate
// copies of the same repository.
func (a *App) importRepoInPlace(srcAbs string, in RepoInput, act Actor) (*model.SvnRepo, error) {
	dest := a.RepoPath(in.Name)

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

	// Never overwrite an unrelated real directory that happens to have the same name
	// inside repos_dir. A legacy directory link (created by an older version) pointing
	// at this very repository is harmless and is removed once the serve root link exists.
	// An empty placeholder left by an earlier failed import is cleaned up after success.
	placeholder := ""
	if !sameDir(srcAbs, dest) {
		if _, err := os.Lstat(dest); err == nil {
			legacyLink := isDirLink(dest) && sameDir(linkTarget(dest), srcAbs)
			if !legacyLink && !a.isEmptyRepo(dest) {
				return nil, errors.New("目标位置已存在同名目录: " + dest)
			}
			if !legacyLink {
				placeholder = dest
			}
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
			_ = a.syncServeLink(r.Name, prevPath)
		} else {
			a.DB.Delete(r)
			_ = a.removeServeLink(r.Name)
		}
		return nil, err
	}
	if err := a.DB.Save(r).Error; err != nil {
		return fail(err)
	}
	if err := a.InstallHookEntries(r); err != nil {
		return fail(err)
	}
	if err := a.syncServeLink(r.Name, r.Path); err != nil {
		return fail(err)
	}
	_ = a.removeLegacyRepoLink(r.Name, srcAbs)
	if placeholder != "" && !sameDir(placeholder, r.Path) && a.isEmptyRepo(placeholder) {
		_ = os.RemoveAll(placeholder)
	}
	a.Chown(srcAbs, true)
	detail := srcAbs + "（保留原目录）"
	if replacing {
		detail = "替换空仓库: " + detail
	}
	a.Audit(act, "repo", "import", in.Name, detail, true)
	return r, a.SyncAccess()
}

// serveLinkPath returns the directory link that exposes repository name to svnserve/Apache.
func (a *App) serveLinkPath(name string) string {
	return filepath.Join(a.ServeRoot(), name)
}

// syncServeLink ensures <serve_root>/<name> is a directory link pointing at target.
func (a *App) syncServeLink(name, target string) error {
	link := a.serveLinkPath(name)
	if isDirLink(link) && sameDir(linkTarget(link), target) {
		return nil
	}
	if err := os.MkdirAll(a.ServeRoot(), 0o755); err != nil {
		return err
	}
	// A stale link at this name (for example after the repository directory moved) is
	// replaced; an unrelated entry is never overwritten.
	if isDirLink(link) {
		_ = removeDirLink(link)
	} else if _, err := os.Stat(link); err == nil {
		return fmt.Errorf("内部服务目录已存在同名条目，无法创建仓库链接: %s", link)
	}
	if err := createDirLink(target, link); err != nil {
		return fmt.Errorf("创建仓库服务链接失败 (%s): %w", name, err)
	}
	return nil
}

// removeServeLink removes the serve-root link of a repository without touching its data.
func (a *App) removeServeLink(name string) error {
	return removeDirLink(a.serveLinkPath(name))
}

// removeLegacyRepoLink removes a directory link inside repos_dir left by older versions,
// which exposed kept-in-place repositories through <repos_dir>/<name>. Only a link that
// points at target is removed; real directories and unrelated entries are never touched.
func (a *App) removeLegacyRepoLink(name, target string) error {
	if sameDir(a.RepoPath(name), a.serveLinkPath(name)) {
		return nil
	}
	link := a.RepoPath(name)
	if !isDirLink(link) {
		return nil
	}
	if target != "" && !sameDir(linkTarget(link), target) {
		return nil
	}
	return removeDirLink(link)
}

// SyncServeLinks keeps the internal serve root in sync with the registered repositories:
// every repository gets a directory link <serve_root>/<name> pointing at its real path so
// svnserve (-r) and Apache (SVNParentPath) reach all repositories, including those kept in
// place, while repos_dir itself holds no links to external directories.
func (a *App) SyncServeLinks() error {
	var repos []model.SvnRepo
	if err := a.DB.Order("name").Find(&repos).Error; err != nil {
		return err
	}
	if err := os.MkdirAll(a.ServeRoot(), 0o755); err != nil {
		return err
	}
	if err := a.cleanupServeBase(); err != nil {
		return err
	}
	want := map[string]bool{}
	for _, r := range repos {
		want[r.Name] = true
		// A missing repository directory is reported elsewhere; never create a link to a
		// nonexistent target (junction creation fails on Windows).
		if st, err := os.Stat(r.Path); err != nil || !st.IsDir() {
			continue
		}
		if err := a.syncServeLink(r.Name, r.Path); err != nil {
			return err
		}
		if err := a.removeLegacyRepoLink(r.Name, r.Path); err != nil {
			return err
		}
	}
	ents, err := os.ReadDir(a.ServeRoot())
	if err != nil {
		return err
	}
	for _, e := range ents {
		if want[e.Name()] {
			continue
		}
		p := filepath.Join(a.ServeRoot(), e.Name())
		if isDirLink(p) {
			_ = removeDirLink(p)
		}
	}
	return a.cleanupServeBase()
}

// cleanupServeBase removes leftover serve links from the previous layout, where
// repositories were published directly under serve-root, and from earlier path prefixes.
func (a *App) cleanupServeBase() error {
	base := a.ServeBase()
	root := a.ServeRoot()
	return filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if sameDir(p, base) {
			return nil
		}
		if sameDir(p, root) || pathWithin(p, root) || pathWithin(root, p) {
			if isDirLink(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if isDirLink(p) {
			_ = removeDirLink(p)
			return filepath.SkipDir
		}
		return nil
	})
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
		// 目录链接（旧版本遗留在 repos_dir 中、指向外部真实仓库的别名）在部分平台不会
		// 被 ReadDir 识别为目录，需要额外判断；新版本已不再在 repos_dir 中创建链接。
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
// An external repository is only unregistered under its old name and re-registered under
// the new one: its data stays in the original directory, and the serve-root link (plus
// any legacy repos_dir link) is updated so the checkout URL follows the new name.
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
	unlock, err := a.lockBackup(r.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	old := r.Name
	if r.External {
		r.Name = newName
		if err := a.DB.Save(r).Error; err != nil {
			return nil, err
		}
		_ = a.removeServeLink(old)
		if err := a.syncServeLink(newName, r.Path); err != nil {
			r.Name = old
			_ = a.DB.Save(r)
			_ = a.syncServeLink(old, r.Path)
			return nil, err
		}
		_ = a.removeLegacyRepoLink(old, r.Path)
		a.Audit(act, "repo", "rename", old, "新名称: "+newName+"（保留原目录 "+r.Path+"）", true)
		return r, a.SyncAccess()
	}
	newPath := a.RepoPath(newName)
	if _, err := os.Stat(newPath); err == nil {
		return nil, errors.New("目标目录已存在")
	}
	if err := os.Rename(r.Path, newPath); err != nil {
		return nil, fmt.Errorf("重命名仓库目录失败（可能有客户端正在访问）: %w", err)
	}
	r.Name, r.Path = newName, newPath
	if err := a.DB.Save(r).Error; err != nil {
		_ = os.Rename(newPath, filepath.Join(filepath.Dir(newPath), old))
		return nil, err
	}
	_ = a.removeServeLink(old)
	if err := a.syncServeLink(newName, newPath); err != nil {
		a.Audit(act, "repo", "rename", old, "新名称: "+newName+"（服务链接同步失败）", false)
		return r, err
	}
	a.Audit(act, "repo", "rename", old, "新名称: "+newName, true)
	return r, a.SyncAccess()
}

// DeleteRepo removes a repository from management. When permanent is true the repository
// directory on disk is also deleted; when false only the registration, permissions, hooks,
// backup tasks and serve-root link are removed and the repository data stays on disk.
// Backup files are kept unless deleteBackups.
func (a *App) checkSafeRepoRemoval(p string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return errors.New("仓库存储路径为空，拒绝删除")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return fmt.Errorf("仓库存储路径无效: %w", err)
	}
	cfg := a.Cfg.Get()
	// Refuse the filesystem root, and any directory that is the application's own data
	// root (or an ancestor of it), the storage directory itself, the serve root or a
	// backup/certificate/secret directory: removing those would wipe far more than one
	// repository.
	if sameDir(abs, filepath.Dir(abs)) {
		return fmt.Errorf("拒绝删除根目录 %s", abs)
	}
	for _, protected := range []string{cfg.Storage.DataDir, cfg.Storage.ReposDir, a.ServeBase(), a.ServeRoot(), cfg.Storage.BackupDir, cfg.Storage.CertDir, cfg.Storage.SecretDir} {
		if strings.TrimSpace(protected) == "" {
			continue
		}
		prot := filepath.Clean(protected)
		if sameDir(abs, prot) || pathWithin(prot, abs) {
			return fmt.Errorf("拒绝删除受保护目录 %s", abs)
		}
	}
	return nil
}

// pathWithin reports whether p is inside dir (or equal to it).
func pathWithin(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (a *App) DeleteRepo(id uint, permanent bool, deleteBackups bool, act Actor) error {
	r, err := a.GetRepo(id)
	if err != nil {
		return err
	}
	unlock, err := a.lockBackup(r.ID)
	if err != nil {
		return err
	}
	defer unlock()
	if permanent {
		if err := a.checkSafeRepoRemoval(r.Path); err != nil {
			return err
		}
		if err := os.RemoveAll(r.Path); err != nil {
			return fmt.Errorf("删除仓库目录失败: %w", err)
		}
	}
	if err := a.removeServeLink(r.Name); err != nil {
		return fmt.Errorf("删除仓库服务链接失败: %w", err)
	}
	_ = a.removeLegacyRepoLink(r.Name, r.Path)
	detail := fmt.Sprintf("永久删除: %v, 删除备份: %v", permanent, deleteBackups)
	if !permanent {
		detail = "仅解除管理，仓库目录保留: " + r.Path + fmt.Sprintf(", 删除备份: %v", deleteBackups)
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
				_ = a.removeBackupFile(rec.File, rec.StorageID)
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
