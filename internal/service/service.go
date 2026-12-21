// Package service controls the svnserve and Apache processes and keeps them in sync with the configuration.
package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/zjb9151/svn-server-next/internal/components"
	"github.com/zjb9151/svn-server-next/internal/core"
)

// proc is a supervised child process.
type proc struct {
	name    string
	cmd     *exec.Cmd
	done    chan struct{}
	started time.Time
	lastErr string
	logFile string
}

func (p *proc) running() bool {
	if p == nil || p.cmd == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func startProc(name, logFile string, uid, gid int, setUser bool, bin string, args ...string) (*proc, error) {
	if err := os.MkdirAll(filepath.Dir(logFile), 0o755); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr = lf, lf
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "LANG=C.UTF-8")
	sysAttr(cmd, uid, gid, setUser)
	if err := cmd.Start(); err != nil {
		lf.Close()
		return nil, fmt.Errorf("启动 %s 失败: %w", name, err)
	}
	p := &proc{name: name, cmd: cmd, done: make(chan struct{}), started: time.Now(), logFile: logFile}
	go func() {
		err := cmd.Wait()
		lf.Close()
		if err != nil {
			p.lastErr = err.Error()
		}
		close(p.done)
	}()
	return p, nil
}

func (p *proc) stop() {
	if !p.running() {
		return
	}
	terminate(p.cmd)
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

// waitPort waits until the port accepts connections, the process exits, or timeout.
func waitPort(p *proc, port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !p.running() {
			return fmt.Errorf("%s 启动后立即退出: %s，详见 %s", p.name, p.lastErr, p.logFile)
		}
		if PortOpen(port) {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("%s 端口 %d 在 %s 内未开始监听", p.name, port, timeout)
}

func PortOpen(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

type Manager struct {
	app *core.App
	mu  sync.Mutex

	svnserve  *proc
	svnSig    string // signature of the args svnserve was started with
	svnArgs   []string
	apache    *proc
	apSig     string
	apacheErr string

	ctx    context.Context
	cancel context.CancelFunc
}

func New(app *core.App) *Manager {
	m := &Manager{app: app}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	app.Services = m
	return m
}

func (m *Manager) runDir() string { return filepath.Join(m.app.Cfg.Get().Storage.DataDir, "run") }
func (m *Manager) logDir() string { return filepath.Join(filepath.Dir(m.app.Cfg.Get().Log.File)) }

// Apply regenerates access/config files and reconciles the processes with the configuration.
func (m *Manager) Apply() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.app.SyncAccess(); err != nil {
		return err
	}
	errs := []error{}
	if err := m.applySvnserve(); err != nil {
		errs = append(errs, err)
	}
	if err := m.applyApache(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (m *Manager) Stop() {
	m.cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.svnserve.stop()
	m.stopApache()
}

// StopComponent stops the running process of a component so its binaries can be replaced.
// It is called before an online install/update; Apply() restarts the service afterwards.
func (m *Manager) StopComponent(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch name {
	case "svn":
		if m.svnserve.running() {
			slog.Info("停止 svnserve 以安装/更新组件")
			m.svnserve.stop()
		}
		m.svnserve = nil
		m.svnSig = ""
	case "apache":
		if m.apache.running() {
			slog.Info("停止 Apache 以安装/更新组件")
			m.stopApache()
		}
		m.apache = nil
		m.apSig = ""
	}
}

// svnserve ------------------------------------------------------------------

func (m *Manager) svnserveConf() string { return filepath.Join(m.app.ConfDir(), "svnserve.conf") }

func (m *Manager) writeSvnserveConf() error {
	cfg := m.app.Cfg.Get()
	var b bytes.Buffer
	b.WriteString("### 此文件由 svn-server-next 自动生成，请勿手动修改\n[general]\nanon-access = none\nauth-access = write\n")
	fmt.Fprintf(&b, "password-db = %s\nauthz-db = %s\nrealm = %s\n", filepath.ToSlash(m.app.PasswdFile()),
		filepath.ToSlash(m.app.AuthzSvnFile()), cfg.SVN.Realm)
	b.WriteString("\n[sasl]\nuse-sasl = false\n")
	return m.app.WriteFile(m.svnserveConf(), b.Bytes(), 0o640)
}

func (m *Manager) applySvnserve() error {
	cfg := m.app.Cfg.Get()
	if !cfg.Svnserve.Enabled {
		if m.svnserve.running() {
			slog.Info("停止 svnserve")
			m.svnserve.stop()
		}
		m.svnserve = nil
		m.app.ResolveAlerts("svnserve")
		return nil
	}
	if err := m.writeSvnserveConf(); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.Storage.ReposDir, 0o755); err != nil {
		return err
	}
	args := []string{"-d", "--foreground", "-r", cfg.Storage.ReposDir, "--config-file", m.svnserveConf(),
		"--listen-port", strconv.Itoa(cfg.Svnserve.Port)}
	if cfg.Svnserve.ListenHost != "" {
		args = append(args, "--listen-host", cfg.Svnserve.ListenHost)
	}
	sig := fmt.Sprint(args)
	if m.svnserve.running() && sig == m.svnSig {
		return nil // passwd/authz changes are picked up by svnserve automatically
	}
	oldArgs := m.svnArgs
	m.svnserve.stop()
	err := m.startSvnserve(args)
	if err == nil {
		m.svnSig, m.svnArgs = sig, args
		m.app.ResolveAlerts("svnserve")
		return nil
	}
	// roll back to the previous arguments so the service stays available
	if oldArgs != nil && fmt.Sprint(oldArgs) != sig {
		slog.Warn("svnserve 新配置启动失败，回滚到旧配置", "err", err)
		if m.startSvnserve(oldArgs) == nil {
			err = fmt.Errorf("%w（已回滚到原端口配置继续运行）", err)
		}
	}
	m.app.Alert("error", "svnserve", err.Error())
	return err
}

func (m *Manager) startSvnserve(args []string) error {
	uid, gid, setUser := m.app.RunIDs()
	var err error
	for i, a := range args {
		if a == "--listen-port" && i+1 < len(args) {
			if pt, _ := strconv.Atoi(args[i+1]); PortOpen(pt) {
				return fmt.Errorf("svnserve 端口 %d 已被其它程序占用", pt)
			}
		}
	}
	for attempt := 1; attempt <= 3; attempt++ {
		var p *proc
		p, err = startProc("svnserve", filepath.Join(m.logDir(), "svnserve.log"), uid, gid, setUser, m.app.SVN.Bin("svnserve"), args...)
		if err == nil {
			port := m.app.Cfg.Get().Svnserve.Port
			for i, a := range args {
				if a == "--listen-port" && i+1 < len(args) {
					port, _ = strconv.Atoi(args[i+1])
				}
			}
			if err = waitPort(p, port, 10*time.Second); err == nil {
				m.svnserve = p
				slog.Info("svnserve 已启动", "port", port, "pid", p.cmd.Process.Pid)
				return nil
			}
			p.stop()
		}
		slog.Warn("svnserve 启动失败，重试", "attempt", attempt, "err", err)
		time.Sleep(time.Second)
	}
	return err
}

// Status ----------------------------------------------------------------------

type ProcStatus struct {
	Name      string     `json:"name"`
	Enabled   bool       `json:"enabled"`
	Running   bool       `json:"running"`
	Pid       int        `json:"pid"`
	StartedAt *time.Time `json:"started_at"`
	Ports     []PortStat `json:"ports"`
	Mode      string     `json:"mode,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	Version   string     `json:"version,omitempty"`
}

type PortStat struct {
	Proto     string `json:"proto"`
	Port      int    `json:"port"`
	Listening bool   `json:"listening"`
}

func procInfo(p *proc, st *ProcStatus) {
	if p == nil {
		return
	}
	st.Running = p.running()
	st.LastError = p.lastErr
	if st.Running {
		st.Pid = p.cmd.Process.Pid
		t := p.started
		st.StartedAt = &t
	}
}

func (m *Manager) Status() []ProcStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.app.Cfg.Get()
	sv := ProcStatus{Name: "svnserve", Enabled: cfg.Svnserve.Enabled,
		Ports: []PortStat{{"svn", cfg.Svnserve.Port, cfg.Svnserve.Enabled && PortOpen(cfg.Svnserve.Port)}}}
	procInfo(m.svnserve, &sv)

	// First check SVN version detection
	if v, err := m.app.SVN.Version(); err == nil {
		sv.Version = v
	} else {
		// Prepend SVN version error to LastError if available, otherwise set it
		errMsg := "未检测到 subversion: " + err.Error()
		if sv.LastError == "" {
			sv.LastError = errMsg
		} else {
			sv.LastError = errMsg + "; " + sv.LastError
		}
	}

	// Only set port-listening warning if no other error was recorded
	if cfg.Svnserve.Enabled && len(sv.Ports) > 0 && sv.Ports[0].Listening && !sv.Running && sv.LastError == "" {
		sv.Running = true
		sv.LastError = "进程管理信息异常，但端口正常监听中"
	}
	ap := ProcStatus{Name: "apache", Enabled: cfg.Apache.HTTPEnabled || cfg.Apache.HTTPSEnabled, Mode: cfg.Apache.Mode}
	if cfg.Apache.HTTPEnabled {
		ap.Ports = append(ap.Ports, PortStat{"http", cfg.Apache.HTTPPort, PortOpen(cfg.Apache.HTTPPort)})
	}
	if cfg.Apache.HTTPSEnabled {
		ap.Ports = append(ap.Ports, PortStat{"https", cfg.Apache.HTTPSPort, PortOpen(cfg.Apache.HTTPSPort)})
	}
	if cfg.Apache.Mode == "managed" {
		procInfo(m.apache, &ap)
		if v, err := components.LocalApacheVersion(m.app.ApacheConfig(cfg).Binary); err == nil {
			ap.Version = v
		} else if ap.Enabled && ap.LastError == "" {
			ap.LastError = "未检测到 Apache: " + err.Error()
		}
		// 如果端口在监听但进程记录未运行，标记为运行但添加警告信息
		if ap.Enabled && len(ap.Ports) > 0 && ap.Ports[0].Listening && !ap.Running {
			ap.Running = true
			if ap.LastError == "" {
				ap.LastError = "进程管理信息异常，但端口正常监听中"
			}
		}
	} else {
		ap.Running = len(ap.Ports) > 0 && ap.Ports[0].Listening
	}
	if ap.LastError == "" {
		ap.LastError = m.apacheErr
	}
	return []ProcStatus{sv, ap}
}

// Monitor restarts crashed managed processes and raises alerts. Called periodically by the scheduler.
func (m *Manager) Monitor() {
	if m.ctx.Err() != nil {
		return
	}
	cfg := m.app.Cfg.Get()
	m.mu.Lock()
	needSvn := cfg.Svnserve.Enabled && !m.svnserve.running()
	needAp := cfg.Apache.Mode == "managed" && (cfg.Apache.HTTPEnabled || cfg.Apache.HTTPSEnabled) && !m.apache.running()
	m.mu.Unlock()
	if needSvn || needAp {
		slog.Warn("检测到服务异常退出，尝试自动恢复", "svnserve", needSvn, "apache", needAp)
		m.mu.Lock()
		if needSvn {
			m.svnSig = ""
			if err := m.applySvnserve(); err != nil {
				m.app.Alert("error", "svnserve", "svnserve 异常退出且自动重启失败: "+err.Error())
			}
		}
		if needAp {
			m.apSig = ""
			if err := m.applyApache(); err != nil {
				m.app.Alert("error", "apache", "Apache 异常退出且自动重启失败: "+err.Error())
			}
		}
		m.mu.Unlock()
	}
	if cfg.Apache.Mode == "external" && cfg.Apache.HTTPEnabled && !PortOpen(cfg.Apache.HTTPPort) {
		m.app.Alert("warning", "apache", fmt.Sprintf("外部 Apache 的 HTTP 端口 %d 未监听", cfg.Apache.HTTPPort))
	}
}

// ControlService controls a service: start, stop, or restart
func (m *Manager) ControlService(name, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg := m.app.Cfg.Get()

	switch name {
	case "svnserve":
		if !cfg.Svnserve.Enabled {
			return fmt.Errorf("svnserve 未启用")
		}
		switch action {
		case "start":
			if m.svnserve != nil && m.svnserve.running() {
				return fmt.Errorf("svnserve 已在运行")
			}
			return m.applySvnserve()
		case "stop":
			if m.svnserve == nil || !m.svnserve.running() {
				return fmt.Errorf("svnserve 未运行")
			}
			slog.Info("停止 svnserve")
			m.svnserve.stop()
			return nil
		case "restart":
			slog.Info("重启 svnserve")
			if m.svnserve != nil && m.svnserve.running() {
				m.svnserve.stop()
			}
			m.svnSig = ""
			return m.applySvnserve()
		default:
			return fmt.Errorf("未知操作: %s", action)
		}

	case "apache":
		if cfg.Apache.Mode != "managed" {
			return fmt.Errorf("Apache 不受此系统管理")
		}
		if !cfg.Apache.HTTPEnabled && !cfg.Apache.HTTPSEnabled {
			return fmt.Errorf("Apache 未启用")
		}
		switch action {
		case "start":
			if m.apache != nil && m.apache.running() {
				return fmt.Errorf("Apache 已在运行")
			}
			return m.applyApache()
		case "stop":
			if m.apache == nil || !m.apache.running() {
				return fmt.Errorf("Apache 未运行")
			}
			slog.Info("停止 Apache")
			m.stopApache()
			return nil
		case "restart":
			slog.Info("重启 Apache")
			if m.apache != nil && m.apache.running() {
				m.stopApache()
			}
			m.apSig = ""
			return m.applyApache()
		default:
			return fmt.Errorf("未知操作: %s", action)
		}

	default:
		return fmt.Errorf("未知服务: %s", name)
	}
}
