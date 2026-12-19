package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/zjb9151/svn-server-next/internal/model"
)

// HookKind describes one of the 9 native SVN hooks.
type HookKind struct {
	Type     string   `json:"type"`
	Group    string   `json:"group"`    // commit | lock | revprop
	Blocking bool     `json:"blocking"` // non-zero exit blocks the operation
	Args     []string `json:"args"`     // names of positional arguments svn passes
	Stdin    string   `json:"stdin"`    // description of stdin content, empty if none
	Desc     string   `json:"desc"`
}

var HookKinds = []HookKind{
	{"start-commit", "commit", true, []string{"REPOS", "USER", "CAPABILITIES", "TXN"}, "", "提交开始前触发"},
	{"pre-commit", "commit", true, []string{"REPOS", "TXN"}, "锁令牌列表", "事务提交前触发，可阻断提交，stderr 返回给客户端"},
	{"post-commit", "commit", false, []string{"REPOS", "REV", "TXN"}, "", "提交成功后执行，失败不影响提交结果"},
	{"pre-lock", "lock", true, []string{"REPOS", "PATH", "USER", "COMMENT", "STEAL"}, "", "文件加锁前校验阻断"},
	{"post-lock", "lock", false, []string{"REPOS", "USER"}, "已加锁的路径列表", "加锁成功后执行"},
	{"pre-unlock", "lock", true, []string{"REPOS", "PATH", "USER", "TOKEN", "BREAK_UNLOCK"}, "", "解锁前校验阻断"},
	{"post-unlock", "lock", false, []string{"REPOS", "USER"}, "已解锁的路径列表", "解锁成功后执行"},
	{"pre-revprop-change", "revprop", true, []string{"REPOS", "REV", "USER", "PROPNAME", "ACTION"}, "新属性值", "修改版本属性前校验阻断，默认拒绝修改日志"},
	{"post-revprop-change", "revprop", false, []string{"REPOS", "REV", "USER", "PROPNAME", "ACTION"}, "旧属性值", "版本属性修改完成后审计通知"},
}

func FindHookKind(t string) (HookKind, bool) {
	for _, k := range HookKinds {
		if k.Type == t {
			return k, true
		}
	}
	return HookKind{}, false
}

// Interpreters supported by hook-runner. "bash"/"sh" need a POSIX shell, "powershell" Windows/pwsh, "python" python3.
var Interpreters = []string{"bash", "sh", "python", "powershell"}

func validInterpreter(i string) bool {
	for _, v := range Interpreters {
		if v == i {
			return true
		}
	}
	return false
}

// InstallHookEntries writes fixed entry scripts for all 9 hooks into <repo>/hooks.
// The entries only exec "svn-server-next hook-runner <type> <args...>"; all logic lives in the runner.
func (a *App) InstallHookEntries(r *model.SvnRepo) error {
	dir := filepath.Join(r.Path, "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cfgPath := a.Cfg.Path()
	for _, k := range HookKinds {
		var name, body string
		if runtime.GOOS == "windows" {
			name = k.Type + ".bat"
			body = fmt.Sprintf("@echo off\r\nrem 由 svn-server-next 生成，请勿修改\r\n\"%s\" hook-runner --config \"%s\" %s %%*\r\nexit /b %%ERRORLEVEL%%\r\n",
				a.ExeBin, cfgPath, k.Type)
		} else {
			name = k.Type
			body = fmt.Sprintf("#!/bin/sh\n# 由 svn-server-next 生成，请勿修改\nexec %s hook-runner --config %s %s \"$@\"\n",
				shellQuote(a.ExeBin), shellQuote(cfgPath), k.Type)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			return err
		}
		a.Chown(p, false)
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
