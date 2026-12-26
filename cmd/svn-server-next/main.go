// Command svn-server-next is the single-binary SVN management server.
//
//	svn-server-next [--config path]                      run the server
//	svn-server-next hook-runner --config path TYPE ARGS  invoked by repository hook entry scripts
//	svn-server-next reset-admin --config path            reset the admin password
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/zjb9151/svn-server-next/internal/api"
	"github.com/zjb9151/svn-server-next/internal/autostart"
	"github.com/zjb9151/svn-server-next/internal/components"
	"github.com/zjb9151/svn-server-next/internal/config"
	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/logx"
	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/secret"
	"github.com/zjb9151/svn-server-next/internal/service"
	"github.com/zjb9151/svn-server-next/web"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "hook-runner":
			os.Exit(hookRunner(os.Args[2:]))
		case "reset-admin":
			os.Exit(resetAdmin(os.Args[2:]))
		case "version", "--version", "-v":
			fmt.Println("svn-server-next", version)
			return
		}
	}
	fs := flag.NewFlagSet("svn-server-next", flag.ExitOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "配置文件路径")
	_ = fs.Parse(os.Args[1:])
	if err := serve(*cfgPath); err != nil {
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		os.Exit(1)
	}
}

// defaultConfigPath puts config.yaml next to the executable.
func defaultConfigPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "config.yaml"
	}
	return filepath.Join(filepath.Dir(exe), "config.yaml")
}

func exePath() string {
	exe, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return exe
}

func openApp(cfgPath string, server bool) (*core.App, error) {
	store, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	cfg := store.Get()
	db, err := model.Open(cfg.Database, server)
	if err != nil {
		return nil, err
	}
	box, err := secret.Open(cfg.Storage.SecretDir, server)
	if err != nil {
		return nil, err
	}
	app := core.New(store, db, box, exePath())
	return app, nil
}

func serve(cfgPath string) error {
	store, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	cfg := store.Get()
	if err := logx.Setup(cfg.Log, true); err != nil {
		return err
	}
	for _, d := range []string{cfg.Storage.DataDir, cfg.Storage.ReposDir, cfg.Storage.BackupDir, cfg.Storage.CertDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	app, err := openApp(cfgPath, true)
	if err != nil {
		return err
	}
	slog.Info("svn-server-next 启动", "version", version, "config", store.Path())
	if cfg.Server.Autostart {
		if _, err := autostart.Ensure(store.Path(), exePath()); err != nil {
			slog.Warn("同步开机自启设置失败", "err", err)
		}
	}
	if err := initAdmin(app); err != nil {
		return err
	}
	if err := app.SeedTemplates(); err != nil {
		slog.Warn("初始化钩子模板失败", "err", err)
	}
	if err := app.SyncServeLinks(); err != nil {
		slog.Warn("同步仓库服务目录失败", "err", err)
	}
	if v, err := app.SVN.Version(); err != nil {
		slog.Warn("未检测到 Subversion 命令行工具，仓库相关功能不可用", "err", err)
		app.Alert("error", "subversion", "未检测到 svnadmin/svnlook，请在系统设置中配置 Subversion 路径或使用在线安装")
	} else {
		slog.Info("Subversion", "version", v, "bin", app.SVN.Bin("svnadmin"))
		app.ResolveAlerts("subversion")
		refreshHookEntries(app)
	}

	// Bind the Web port first so a port conflict fails fast before child services are started.
	ln, err := net.Listen("tcp", cfg.Server.Listen)
	if err != nil {
		return err
	}
	svc := service.New(app)
	svc.StartNetSpeedSampler()
	if err := svc.Apply(); err != nil {
		slog.Error("服务启动存在错误", "err", err)
	}
	// Refresh the online component version cache in the background and re-apply the
	// services after an online install/update so new binaries take effect immediately.
	app.Components.SetBeforeInstall(func(name, action string) {
		svc.StopComponent(name)
	})
	app.Components.SetAfterInstall(func(name, action string) {
		app.RefreshSVN()
		if name == components.SVN {
			app.ResolveAlerts("subversion")
		}
		// After an uninstall there is nothing to start: the component's files are gone
		// and its path was cleared. Re-applying would only raise "not found" errors.
		if action == "uninstall" {
			return
		}
		if err := svc.Apply(); err != nil {
			slog.Warn("组件安装后应用服务失败", "component", name, "err", err)
		}
	})
	compCtx, compCancel := context.WithCancel(context.Background())
	defer compCancel()
	app.Components.Checker().Start(compCtx)
	app.StartScheduler()
	app.AddJob("@every 30s", "monitor", svc.Monitor)
	app.AddJob("@every 30s", "svn-login-scan", svc.ScanLoginLogs)
	app.AddJob("@every 30s", "svn-op-scan", svc.ScanSvnClientOps)
	app.AddJob("17 3 * * *", "cert-check", app.CheckCerts)
	app.AddJob("37 4 * * *", "log-cleanup", app.CleanupLogs)
	go app.CheckCerts()

	api.Version = version
	var ui fs.FS
	if sub, err := fs.Sub(web.Dist, "dist"); err == nil {
		if _, err := fs.Stat(sub, "index.html"); err == nil {
			ui = sub
		}
	}
	srv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           api.New(app, svc, ui).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("Web 管理界面监听", "addr", cfg.Server.Listen)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case s := <-sig:
		slog.Info("收到退出信号", "signal", s.String())
	case err := <-errCh:
		slog.Error("Web 服务异常", "err", err)
		svc.Stop()
		app.StopScheduler()
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	app.StopScheduler()
	svc.Stop()
	slog.Info("已退出")
	return nil
}

// initAdmin creates the first admin account. The password comes from server.init_admin_password
// or is generated randomly and printed once to the log.
func initAdmin(app *core.App) error {
	var n int64
	app.DB.Model(&model.SysUser{}).Count(&n)
	if n > 0 {
		return nil
	}
	pw := app.Cfg.Get().Server.InitAdminPassword
	generated := pw == ""
	if generated {
		pw = randomPassword()
	}
	hash, err := core.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := app.DB.Create(&model.SysUser{Username: "admin", PasswordHash: hash, Role: "admin", Enabled: true}).Error; err != nil {
		return err
	}
	if generated {
		slog.Warn("已创建初始管理员，请登录后立即修改密码", "username", "admin", "password", pw)
		fmt.Fprintf(os.Stderr, "\n==== 初始管理员 admin 密码: %s ====\n\n", pw)
	} else {
		slog.Info("已使用配置文件中的初始密码创建管理员 admin")
	}
	return nil
}

func randomPassword() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	return "Svn@" + hex.EncodeToString(b)
}

// refreshHookEntries rewrites hook entry scripts so they point at the current binary and config path.
func refreshHookEntries(app *core.App) {
	var repos []model.SvnRepo
	app.DB.Find(&repos)
	for i := range repos {
		if _, err := os.Stat(repos[i].Path); err != nil {
			app.Alert("warning", "repo", fmt.Sprintf("仓库 %s 的目录不存在: %s", repos[i].Name, repos[i].Path))
			continue
		}
		if err := app.InstallHookEntries(&repos[i]); err != nil {
			slog.Warn("更新钩子入口失败", "repo", repos[i].Name, "err", err)
		}
	}
}

// hookRunner is executed by svn for every hook. The exit code and stderr are returned to the svn client.
// It must never block a commit because of its own infrastructure failure except for pre-* hooks,
// where failing closed is the safer choice.
func hookRunner(args []string) int {
	fs := flag.NewFlagSet("hook-runner", flag.ContinueOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "配置文件路径")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "用法: svn-server-next hook-runner --config <path> <hook-type> <REPOS> [args...]")
		return 2
	}
	hookType, hookArgs := rest[0], rest[1:]
	_, known := core.FindHookKind(hookType)
	blocking := strings.HasPrefix(hookType, "pre-") || hookType == "start-commit"
	failCode := 0
	if blocking {
		failCode = 1
	}
	if !known {
		fmt.Fprintln(os.Stderr, "svn-server-next: 未知钩子类型", hookType)
		return failCode
	}

	// svn passes hook stdin (lock paths, revprop value) and closes it; read before anything else.
	var stdin []byte
	if hookType == "pre-lock" || hookType == "pre-unlock" || hookType == "post-lock" || hookType == "post-unlock" ||
		hookType == "pre-revprop-change" || hookType == "post-revprop-change" {
		stdin, _ = io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	}

	app, err := openApp(*cfgPath, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "svn-server-next: 钩子运行环境初始化失败:", err)
		return failCode
	}
	repoPath := hookArgs[0]
	var repo model.SvnRepo
	if err := app.DB.Where("name = ?", filepath.Base(repoPath)).First(&repo).Error; err != nil {
		fmt.Fprintln(os.Stderr, "svn-server-next: 仓库未在平台登记:", repoPath)
		return failCode
	}
	if !repo.Enabled && blocking {
		fmt.Fprintln(os.Stderr, "仓库已被管理员禁用，拒绝写入操作")
		return 1
	}
	res, err := app.RunHook(&core.HookRequest{Repo: &repo, Type: hookType, Args: hookArgs, Stdin: stdin})
	if err != nil {
		fmt.Fprintln(os.Stderr, "svn-server-next: 钩子执行失败:", err)
		return failCode
	}
	if res.Skipped {
		return 0
	}
	if res.Stdout != "" {
		fmt.Fprint(os.Stdout, res.Stdout)
	}
	if res.Stderr != "" {
		fmt.Fprint(os.Stderr, res.Stderr)
	}
	if !blocking {
		return 0 // post-* hook results are informational; svn ignores them anyway
	}
	return res.ExitCode
}

func resetAdmin(args []string) int {
	fs := flag.NewFlagSet("reset-admin", flag.ContinueOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "配置文件路径")
	user := fs.String("user", "admin", "管理员用户名")
	pwFlag := fs.String("password", "", "指定新密码（为空则自动生成）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	app, err := openApp(*cfgPath, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pw := *pwFlag
	if pw == "" {
		pw = randomPassword()
	}
	hash, err := core.HashPassword(pw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "密码哈希失败:", err)
		return 1
	}
	var u model.SysUser
	if app.DB.Where("username = ?", *user).First(&u).Error != nil {
		u = model.SysUser{Username: *user, Role: "admin"}
	}
	u.PasswordHash, u.Enabled, u.Role = hash, true, "admin"
	if err := app.DB.Save(&u).Error; err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	app.DB.Where("user_id = ?", u.ID).Delete(&model.SysSession{})
	app.Audit(core.System, "auth", "reset-admin", u.Username, "命令行重置", true)
	fmt.Printf("管理员 %s 的新密码: %s\n", u.Username, pw)
	return 0
}
