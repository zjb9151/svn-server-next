package components

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/zjb9151/svn-server-next/internal/config"
)

// Task describes an in-flight or finished install/update job.
type Task struct {
	Component  string     `json:"component"`
	Action     string     `json:"action"` // install | update
	Running    bool       `json:"running"`
	Phase      string     `json:"phase"` // download | extract | verify | done
	Percent    int        `json:"percent"`
	Message    string     `json:"message"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// Status is the per-component view consumed by the settings page and dashboard.
type Status struct {
	Component       string `json:"component"`
	Label           string `json:"label"`
	Path            string `json:"path"`
	Installed       bool   `json:"installed"`
	LocalVersion    string `json:"local_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	DownloadURL     string `json:"download_url,omitempty"`
	DownloadSize    int64  `json:"download_size,omitempty"`
	LocalError      string `json:"local_error,omitempty"`
	CheckError      string `json:"check_error,omitempty"`
	Task            *Task  `json:"task,omitempty"`
}

// Manager owns component status, version checks and online install/update tasks.
type Manager struct {
	cfg     *config.Store
	checker *Checker

	mu         sync.Mutex
	tasks      map[string]*Task
	refreshing bool
	before     func(name string)
	after      func(name string)

	localMu    sync.Mutex
	localCache map[string]localVersion
}

type localVersion struct {
	version string
	err     error
	at      time.Time
}

func NewManager(cfg *config.Store, checker *Checker) *Manager {
	return &Manager{cfg: cfg, checker: checker, tasks: map[string]*Task{}, localCache: map[string]localVersion{}}
}

// SetBeforeInstall registers a callback invoked before a component is installed/updated
// (used to stop the running service so Windows does not lock the executables).
func (m *Manager) SetBeforeInstall(fn func(name string)) { m.before = fn }

// SetAfterInstall registers a callback invoked after a component is installed/updated.
func (m *Manager) SetAfterInstall(fn func(name string)) { m.after = fn }

// Checker exposes the latest-version cache.
func (m *Manager) Checker() *Checker { return m.checker }

// RefreshLatest forces a fresh online lookup for both components.
func (m *Manager) RefreshLatest(ctx context.Context) {
	if m.checker != nil {
		m.checker.Refresh(ctx)
	}
}

// Paths ---------------------------------------------------------------------

// SVNTargetDir is the directory Subversion binaries are installed to and read from.
func (m *Manager) SVNTargetDir() string {
	cfg := m.cfg.Get()
	if p := strings.TrimSpace(cfg.SVN.BinDir); p != "" {
		return p
	}
	return filepath.Join(cfg.Storage.DataDir, "runtime", "svn")
}

// ApacheTargetRoot is the installation root Apache is installed to and read from.
func (m *Manager) ApacheTargetRoot() string {
	cfg := m.cfg.Get()
	if p := strings.TrimSpace(cfg.Apache.ServerRoot); p != "" {
		return p
	}
	return filepath.Join(cfg.Storage.DataDir, "runtime", "apache")
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// Local versions -------------------------------------------------------------

var apacheVerRe = regexp.MustCompile(`Apache/(\d+\.\d+(?:\.\d+)?)`)

// LocalSVNVersion returns the version of svnadmin found in binDir (or PATH when empty).
func LocalSVNVersion(binDir string) (string, error) {
	bin := exeName("svnadmin")
	if binDir != "" {
		bin = filepath.Join(binDir, bin)
		if _, err := os.Stat(bin); err != nil {
			return "", fmt.Errorf("未找到 %s", bin)
		}
	} else if p, err := exec.LookPath(bin); err == nil {
		bin = p
	} else {
		return "", errors.New("未找到 svnadmin，请配置 Subversion 目录")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version", "--quiet").Output()
	if err != nil {
		return "", fmt.Errorf("执行 %s 失败: %v", bin, err)
	}
	v := firstVersion(strings.TrimSpace(string(out)))
	if v == "" {
		return "", fmt.Errorf("无法解析 Subversion 版本: %s", strings.TrimSpace(string(out)))
	}
	return v, nil
}

// LocalApacheVersion returns the version reported by the httpd/apache2 executable.
func LocalApacheVersion(binary string) (string, error) {
	if strings.TrimSpace(binary) == "" {
		return "", errors.New("未配置 Apache 程序路径")
	}
	bin := binary
	if p, err := exec.LookPath(bin); err == nil {
		bin = p
	} else if !filepath.IsAbs(bin) && !strings.ContainsAny(bin, `/\`) {
		return "", fmt.Errorf("未找到 Apache 程序 %q", binary)
	} else if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("未找到 Apache 程序 %s", binary)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-v").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("执行 %s 失败: %v", bin, err)
	}
	if m := apacheVerRe.FindStringSubmatch(string(out)); m != nil {
		return m[1], nil
	}
	return "", fmt.Errorf("无法解析 Apache 版本: %s", strings.TrimSpace(string(out)))
}

func (m *Manager) cachedLocal(name string, fn func() (string, error)) (string, error) {
	m.localMu.Lock()
	c, ok := m.localCache[name]
	if ok && time.Since(c.at) < 20*time.Second {
		m.localMu.Unlock()
		return c.version, c.err
	}
	m.localMu.Unlock()
	v, err := fn()
	m.localMu.Lock()
	m.localCache[name] = localVersion{version: v, err: err, at: time.Now()}
	m.localMu.Unlock()
	return v, err
}

// Status ---------------------------------------------------------------------

// Status returns the current state of one component (svn or apache).
func (m *Manager) Status(name string) Status {
	cfg := m.cfg.Get()
	st := Status{Component: name}
	switch name {
	case SVN:
		st.Label = "Subversion"
		dir := config.NormalizeSVNBinDir(cfg.SVN.BinDir)
		st.Path = dir
		if st.Path == "" {
			st.Path = m.SVNTargetDir()
		}
		v, err := m.cachedLocal(SVN, func() (string, error) { return LocalSVNVersion(dir) })
		if err != nil {
			st.LocalError = err.Error()
		} else {
			st.Installed = true
			st.LocalVersion = v
			if found := svnAdminPath(dir); found != "" {
				st.Path = filepath.Dir(found)
			}
		}
	case Apache:
		st.Label = "Apache"
		ac := config.ResolveApache(cfg.Apache)
		st.Path = m.ApacheTargetRoot()
		if ac.ServerRoot != "" {
			st.Path = ac.ServerRoot
		}
		v, err := m.cachedLocal(Apache, func() (string, error) { return LocalApacheVersion(ac.Binary) })
		if err != nil {
			st.LocalError = err.Error()
		} else {
			st.Installed = true
			st.LocalVersion = v
		}
	}
	info := LatestFrom(m.checker, name)
	st.LatestVersion = info.Version
	st.DownloadURL = info.URL
	st.DownloadSize = info.Size
	if info.Error != "" && info.Version == "" {
		st.CheckError = info.Error
	}
	if st.Installed && st.LatestVersion != "" && compareVersions(st.LocalVersion, st.LatestVersion) < 0 {
		st.UpdateAvailable = true
	}
	m.mu.Lock()
	if t, ok := m.tasks[name]; ok {
		cp := *t
		st.Task = &cp
	}
	m.mu.Unlock()
	return st
}

// svnAdminPath returns the svnadmin executable path from dir or PATH (empty when absent).
func svnAdminPath(dir string) string {
	bin := exeName("svnadmin")
	if dir != "" {
		p := filepath.Join(dir, bin)
		if _, err := os.Stat(p); err == nil {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath(bin); err == nil {
		return p
	}
	return ""
}

// AllStatus returns status for both components and triggers a background refresh if stale.
func (m *Manager) AllStatus() []Status {
	m.ensureFresh()
	return []Status{m.Status(SVN), m.Status(Apache)}
}

// UpdateAvailable reports whether an update is ready for the given component.
func (m *Manager) UpdateAvailable(name string) bool { return m.Status(name).UpdateAvailable }

func (m *Manager) ensureFresh() {
	if m.checker == nil {
		return
	}
	info := m.checker.Get(SVN)
	ttl := 6 * time.Hour
	if info.Error != "" {
		ttl = 5 * time.Minute // retry sooner after a failed lookup
	}
	if !info.CheckedAt.IsZero() && time.Since(info.CheckedAt) < ttl {
		return
	}
	m.mu.Lock()
	if m.refreshing {
		m.mu.Unlock()
		return
	}
	m.refreshing = true
	m.mu.Unlock()
	go func() {
		defer func() {
			m.mu.Lock()
			m.refreshing = false
			m.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		m.checker.Refresh(ctx)
	}()
}

// Install / update tasks -----------------------------------------------------

// InvalidateLocal forgets cached local version probes, e.g. after the settings page
// changed a component path.
func (m *Manager) InvalidateLocal() {
	m.localMu.Lock()
	m.localCache = map[string]localVersion{}
	m.localMu.Unlock()
}

// Task returns a copy of the latest task for the component (nil when never started).
func (m *Manager) Task(name string) *Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tasks[name]; ok {
		cp := *t
		return &cp
	}
	return nil
}

func (m *Manager) setTask(name string, fn func(t *Task)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tasks[name]; ok {
		fn(t)
	}
}

func (m *Manager) progress(name string, pct int, phase, msg string) {
	m.setTask(name, func(t *Task) {
		if pct >= 0 {
			t.Percent = pct
		}
		if phase != "" {
			t.Phase = phase
		}
		if msg != "" {
			t.Message = msg
		}
	})
}

// Start launches an install (action=install) or update (action=update) for the component.
func (m *Manager) Start(name, action string) error {
	if name != SVN && name != Apache {
		return fmt.Errorf("未知组件: %s", name)
	}
	if action != "install" && action != "update" {
		return fmt.Errorf("未知操作: %s", action)
	}
	m.mu.Lock()
	if t, ok := m.tasks[name]; ok && t.Running {
		m.mu.Unlock()
		return fmt.Errorf("%s 正在处理中，请稍候", name)
	}
	t := &Task{Component: name, Action: action, Running: true, Phase: "prepare", Message: "准备中...", StartedAt: time.Now()}
	m.tasks[name] = t
	m.mu.Unlock()

	go func() {
		slog.Info("开始组件安装/更新", "component", name, "action", action)
		// Stop the running service first: on Windows a running svnserve/httpd locks its executables.
		if m.before != nil {
			m.before(name)
		}
		var err error
		switch name {
		case SVN:
			err = m.installSVN(action)
		case Apache:
			err = m.installApache(action)
		}
		now := time.Now()
		m.mu.Lock()
		t.Running = false
		t.FinishedAt = &now
		if err != nil {
			t.Error = err.Error()
			t.Message = "失败: " + err.Error()
			t.Phase = "error"
		} else {
			t.Percent = 100
			t.Phase = "done"
			t.Message = "完成"
		}
		m.mu.Unlock()
		if err != nil {
			slog.Error("组件安装/更新失败", "component", name, "err", err)
			return
		}
		slog.Info("组件安装/更新完成", "component", name)
		m.localMu.Lock()
		delete(m.localCache, name)
		m.localMu.Unlock()
		m.persistPaths(name)
		if m.after != nil {
			m.after(name)
		}
	}()
	return nil
}

// persistPaths writes the default installation directory into the configuration when it was empty.
// Target dirs are resolved before taking the config write lock: they read the config themselves.
func (m *Manager) persistPaths(name string) {
	svnDir := m.SVNTargetDir()
	apacheRoot := m.ApacheTargetRoot()
	_, err := m.cfg.Update(func(c *config.Config) {
		switch name {
		case SVN:
			if strings.TrimSpace(c.SVN.BinDir) == "" {
				c.SVN.BinDir = svnDir
			}
			c.SVN.BinDir = config.NormalizeSVNBinDir(c.SVN.BinDir)
		case Apache:
			if strings.TrimSpace(c.Apache.ServerRoot) == "" {
				c.Apache.ServerRoot = apacheRoot
			}
			c.Apache = config.ResolveApache(c.Apache)
		}
	})
	if err != nil {
		slog.Warn("保存组件路径失败", "component", name, "err", err)
	}
}
