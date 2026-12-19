package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/zjb9151/svn-server-next/internal/model"
)

// HookRequest is one hook invocation, real (from svn) or simulated (dry run from the Web UI).
type HookRequest struct {
	Repo        *model.SvnRepo
	Type        string
	Args        []string // positional args as passed by svn, Args[0] = REPOS
	Stdin       []byte
	DryRun      bool
	Interpreter string // dry run may override the saved script
	Script      string
	TimeoutSec  int
	Secrets     string
}

type HookResult struct {
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMs int64  `json:"duration_ms"`
	TimedOut   bool   `json:"timed_out"`
	Builtin    bool   `json:"builtin"`
	Skipped    bool   `json:"skipped"`
}

func argAt(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// hookEnv builds the uniform environment injected into every hook script.
func (a *App) hookEnv(req *HookRequest, secrets string) ([]string, error) {
	k, _ := FindHookKind(req.Type)
	env := append(os.Environ(),
		"LC_ALL=C.UTF-8", "LANG=C.UTF-8", "PYTHONIOENCODING=utf-8",
		"SVN_REPO_NAME="+req.Repo.Name,
		"SVN_REPO_PATH="+req.Repo.Path,
		"SVN_HOOK_TYPE="+req.Type,
		"SVN_BIN_DIR="+filepath.Dir(a.SVN.Bin("svnlook")),
	)
	if req.DryRun {
		env = append(env, "SVN_DRY_RUN=1")
	}
	user := ""
	for i, name := range k.Args {
		v := argAt(req.Args, i)
		env = append(env, "SVN_ARG_"+name+"="+v)
		switch name {
		case "USER":
			user = v
		case "TXN":
			env = append(env, "SVN_TXN="+v)
		case "REV":
			env = append(env, "SVN_REV="+v)
		}
	}
	if user == "" && !req.DryRun {
		switch req.Type {
		case "pre-commit":
			user = a.SVN.Author(req.Repo.Path, "", argAt(req.Args, 1))
		case "post-commit":
			user = a.SVN.Author(req.Repo.Path, argAt(req.Args, 1), "")
		}
	}
	env = append(env, "SVN_USER="+user)
	for _, s := range strings.Split(secrets, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		v, err := a.Box.Get(s)
		if err != nil {
			return nil, fmt.Errorf("读取密钥 %s 失败: %w", s, err)
		}
		env = append(env, "SECRET_"+s+"="+v)
	}
	return env, nil
}

func hookUser(env []string) string {
	for _, e := range env {
		if strings.HasPrefix(e, "SVN_USER=") {
			return strings.TrimPrefix(e, "SVN_USER=")
		}
	}
	return ""
}

func interpreterCmd(interp, script string) (string, []string, string) {
	switch interp {
	case "python":
		bin := "python3"
		if runtime.GOOS == "windows" {
			bin = "python"
		}
		return bin, []string{script}, ".py"
	case "powershell":
		bin := "pwsh"
		if runtime.GOOS == "windows" {
			if _, err := exec.LookPath("pwsh"); err != nil {
				bin = "powershell"
			}
		}
		return bin, []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script}, ".ps1"
	case "sh":
		return "sh", []string{script}, ".sh"
	default:
		return "bash", []string{script}, ".sh"
	}
}

// limitedBuffer keeps at most max bytes and records truncation.
type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if room := l.max - l.buf.Len(); room > 0 {
		if len(p) > room {
			l.buf.Write(p[:room])
			l.truncated = true
		} else {
			l.buf.Write(p)
		}
	} else if len(p) > 0 {
		l.truncated = true
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	s := l.buf.String()
	if l.truncated {
		s += "\n...（输出已截断）"
	}
	return s
}

// builtinRevprop implements the default pre-revprop-change policy when no custom script is enabled:
// only svn:log modification is allowed and only when the repository allows it.
func builtinRevprop(r *model.SvnRepo, args []string) HookResult {
	prop, action := argAt(args, 3), argAt(args, 4)
	if r.AllowRevpropChange && prop == "svn:log" && action == "M" {
		return HookResult{Builtin: true}
	}
	msg := "禁止修改版本属性：本仓库不允许修改提交日志，如需修改请联系管理员开启“允许修改提交日志”。"
	if r.AllowRevpropChange {
		msg = "禁止修改版本属性：仅允许修改提交日志（svn:log）。"
	}
	return HookResult{ExitCode: 1, Stderr: msg, Builtin: true}
}

// RunHook resolves configuration, executes the script with timeout and output capture, and persists a run log.
func (a *App) RunHook(req *HookRequest) (*HookResult, error) {
	cfg := a.Cfg.Get().Hooks
	if !req.DryRun {
		var h model.SvnRepoHook
		err := a.DB.Where("repo_id = ? AND hook_type = ?", req.Repo.ID, req.Type).First(&h).Error
		if err != nil || !h.Enabled || strings.TrimSpace(h.Script) == "" {
			if req.Type == "pre-revprop-change" {
				res := builtinRevprop(req.Repo, req.Args)
				a.logHookRun(req, &res, hookUserFromArgs(req))
				return &res, nil
			}
			// Disabled hooks are not logged to avoid flooding the run log on every commit.
			return &HookResult{Skipped: true}, nil
		}
		req.Interpreter, req.Script, req.TimeoutSec, req.Secrets = h.Interpreter, h.Script, h.TimeoutSec, h.Secrets
	}
	if !validInterpreter(req.Interpreter) {
		return nil, errors.New("不支持的解释器: " + req.Interpreter)
	}
	if req.TimeoutSec <= 0 {
		req.TimeoutSec = cfg.DefaultTimeoutSeconds
	}
	env, err := a.hookEnv(req, req.Secrets)
	if err != nil {
		res := &HookResult{ExitCode: 1, Stderr: "钩子执行环境准备失败: " + err.Error()}
		a.logHookRun(req, res, "")
		return res, nil
	}
	user := hookUser(env)

	tmpDir, err := os.MkdirTemp("", "svn-hook-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	bin, _, ext := interpreterCmd(req.Interpreter, "")
	script := filepath.Join(tmpDir, req.Type+ext)
	body := req.Script
	if runtime.GOOS != "windows" || req.Interpreter != "powershell" {
		body = strings.ReplaceAll(body, "\r\n", "\n")
	}
	if req.Interpreter == "powershell" {
		body = "\ufeff" + body // BOM so Windows PowerShell reads UTF-8
	}
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		return nil, err
	}
	_, args, _ := interpreterCmd(req.Interpreter, script)
	args = append(args, req.Args...)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSec)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	cmd.Dir = tmpDir
	cmd.Stdin = bytes.NewReader(req.Stdin)
	setProcessGroup(cmd)
	maxOut := cfg.MaxOutputKB * 1024
	stdout, stderr := &limitedBuffer{max: maxOut}, &limitedBuffer{max: maxOut}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 2 * time.Second

	start := time.Now()
	runErr := cmd.Run()
	res := &HookResult{DurationMs: time.Since(start).Milliseconds()}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		res.ExitCode = 124
	} else if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode = 127
			stderr.Write([]byte("无法启动解释器 " + bin + ": " + runErr.Error()))
		}
	}
	res.Stdout, res.Stderr = stdout.String(), stderr.String()
	if res.TimedOut {
		res.Stderr = strings.TrimSpace(res.Stderr + fmt.Sprintf("\n钩子执行超时（%d 秒），已终止。", req.TimeoutSec))
	}
	a.logHookRun(req, res, user)
	return res, nil
}

func hookUserFromArgs(req *HookRequest) string {
	k, _ := FindHookKind(req.Type)
	for i, n := range k.Args {
		if n == "USER" {
			return argAt(req.Args, i)
		}
	}
	return ""
}

func (a *App) logHookRun(req *HookRequest, res *HookResult, user string) {
	stdin := string(req.Stdin)
	if len(stdin) > 4096 {
		stdin = stdin[:4096]
	}
	rec := model.SvnHookRunLog{
		RepoID: req.Repo.ID, RepoName: req.Repo.Name, HookType: req.Type, SvnUser: user,
		Args: strings.Join(req.Args, " "), Stdin: stdin, Stdout: res.Stdout, Stderr: res.Stderr,
		ExitCode: res.ExitCode, DurationMs: res.DurationMs, TimedOut: res.TimedOut, DryRun: req.DryRun, Builtin: res.Builtin,
	}
	if err := a.DB.Create(&rec).Error; err != nil {
		fmt.Fprintln(os.Stderr, "svn-server-next: 写入钩子日志失败:", err)
	}
}
