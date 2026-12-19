package core

import (
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/secret"
)

type HookView struct {
	HookKind
	Config model.SvnRepoHook `json:"config"`
}

// ListHooks returns all 9 hooks of a repository with their configuration (unsaved ones get defaults).
func (a *App) ListHooks(repoID uint) ([]HookView, error) {
	var hooks []model.SvnRepoHook
	if err := a.DB.Where("repo_id = ?", repoID).Find(&hooks).Error; err != nil {
		return nil, err
	}
	byType := map[string]model.SvnRepoHook{}
	for _, h := range hooks {
		byType[h.HookType] = h
	}
	out := []HookView{}
	for _, k := range HookKinds {
		h, ok := byType[k.Type]
		if !ok {
			h = model.SvnRepoHook{RepoID: repoID, HookType: k.Type, Interpreter: "bash", TimeoutSec: a.Cfg.Get().Hooks.DefaultTimeoutSeconds}
		}
		out = append(out, HookView{HookKind: k, Config: h})
	}
	return out, nil
}

type HookInput struct {
	Enabled     bool   `json:"enabled"`
	Interpreter string `json:"interpreter"`
	Script      string `json:"script"`
	TimeoutSec  int    `json:"timeout_sec"`
	Secrets     string `json:"secrets"`
	TemplateID  uint   `json:"template_id"`
	Comment     string `json:"comment"`
}

func normalizeSecrets(s string) (string, error) {
	out := []string{}
	for _, n := range strings.Split(s, ",") {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if !secret.NameRe.MatchString(n) {
			return "", fmt.Errorf("密钥名称无效: %s", n)
		}
		out = append(out, n)
	}
	return strings.Join(out, ","), nil
}

// SaveHook stores the hook configuration; a script/interpreter change creates a new version snapshot.
func (a *App) SaveHook(repoID uint, hookType string, in HookInput, act Actor) (*model.SvnRepoHook, error) {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return nil, err
	}
	if _, ok := FindHookKind(hookType); !ok {
		return nil, errors.New("钩子类型无效")
	}
	if !validInterpreter(in.Interpreter) {
		return nil, errors.New("不支持的解释器")
	}
	if in.TimeoutSec <= 0 || in.TimeoutSec > 3600 {
		return nil, errors.New("超时时间需在 1-3600 秒之间")
	}
	if in.Secrets, err = normalizeSecrets(in.Secrets); err != nil {
		return nil, err
	}
	var h model.SvnRepoHook
	err = a.DB.Where("repo_id = ? AND hook_type = ?", repoID, hookType).First(&h).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	changed := h.ID == 0 || h.Script != in.Script || h.Interpreter != in.Interpreter
	h.RepoID, h.HookType = repoID, hookType
	h.Enabled, h.Interpreter, h.Script, h.TimeoutSec, h.Secrets, h.TemplateID = in.Enabled, in.Interpreter, in.Script, in.TimeoutSec, in.Secrets, in.TemplateID
	h.UpdatedBy = act.Name
	if changed {
		h.Version++
	}
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&h).Error; err != nil {
			return err
		}
		if !changed {
			return nil
		}
		return tx.Create(&model.SvnHookHistory{HookID: h.ID, Version: h.Version, Interpreter: h.Interpreter,
			Script: h.Script, Comment: in.Comment, CreatedBy: act.Name}).Error
	})
	if err != nil {
		return nil, err
	}
	a.Audit(act, "hook", "save", r.Name+"/"+hookType, fmt.Sprintf("enabled=%v version=%d", h.Enabled, h.Version), true)
	return &h, nil
}

func (a *App) HookHistory(repoID uint, hookType string) ([]model.SvnHookHistory, error) {
	var h model.SvnRepoHook
	if err := a.DB.Where("repo_id = ? AND hook_type = ?", repoID, hookType).First(&h).Error; err != nil {
		return []model.SvnHookHistory{}, nil
	}
	var list []model.SvnHookHistory
	err := a.DB.Where("hook_id = ?", h.ID).Order("version desc").Limit(100).Find(&list).Error
	return list, err
}

// RollbackHook restores the script of an old version as a new version.
func (a *App) RollbackHook(repoID uint, hookType string, historyID uint, act Actor) (*model.SvnRepoHook, error) {
	var h model.SvnRepoHook
	if err := a.DB.Where("repo_id = ? AND hook_type = ?", repoID, hookType).First(&h).Error; err != nil {
		return nil, ErrNotFound
	}
	var hist model.SvnHookHistory
	if err := a.DB.Where("hook_id = ?", h.ID).First(&hist, historyID).Error; err != nil {
		return nil, ErrNotFound
	}
	return a.SaveHook(repoID, hookType, HookInput{
		Enabled: h.Enabled, Interpreter: hist.Interpreter, Script: hist.Script, TimeoutSec: h.TimeoutSec,
		Secrets: h.Secrets, TemplateID: h.TemplateID, Comment: fmt.Sprintf("回滚到版本 %d", hist.Version),
	}, act)
}

type DryRunInput struct {
	Interpreter string   `json:"interpreter"`
	Script      string   `json:"script"`
	TimeoutSec  int      `json:"timeout_sec"`
	Secrets     string   `json:"secrets"`
	Args        []string `json:"args"`  // simulated positional args after REPOS
	Stdin       string   `json:"stdin"` // simulated stdin
}

// DryRunHook executes a script with simulated arguments. The real repository path is not passed as
// REPOS, so svnlook calls in the script fail instead of reading or modifying the real repository.
func (a *App) DryRunHook(repoID uint, hookType string, in DryRunInput, act Actor) (*HookResult, error) {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return nil, err
	}
	if _, ok := FindHookKind(hookType); !ok {
		return nil, errors.New("钩子类型无效")
	}
	secrets, err := normalizeSecrets(in.Secrets)
	if err != nil {
		return nil, err
	}
	sandbox := *r
	sandbox.Path = "dry-run://" + r.Name
	args := append([]string{sandbox.Path}, in.Args...)
	res, err := a.RunHook(&HookRequest{Repo: &sandbox, Type: hookType, Args: args, Stdin: []byte(in.Stdin), DryRun: true,
		Interpreter: in.Interpreter, Script: in.Script, TimeoutSec: in.TimeoutSec, Secrets: secrets})
	if err == nil {
		a.Audit(act, "hook", "dry-run", r.Name+"/"+hookType, fmt.Sprintf("exit=%d", res.ExitCode), true)
	}
	return res, err
}
