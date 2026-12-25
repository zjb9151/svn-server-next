package core

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/zjb9151/svn-server-next/internal/model"
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Scheduler wraps cron for backup tasks and periodic system jobs.
type Scheduler struct {
	c       *cron.Cron
	mu      sync.Mutex
	entries map[uint]cron.EntryID
}

func (a *App) StartScheduler() {
	a.sched = &Scheduler{c: cron.New(cron.WithParser(cronParser)), entries: map[uint]cron.EntryID{}}
	var tasks []model.SvnBackupTask
	a.DB.Where("enabled = ?", true).Find(&tasks)
	for _, t := range tasks {
		a.schedule(t)
	}
	a.sched.c.Start()
}

func (a *App) StopScheduler() {
	if a.sched != nil {
		<-a.sched.c.Stop().Done()
	}
}

// AddJob registers a periodic system job (certificate renewal, log cleanup, monitoring).
func (a *App) AddJob(spec, name string, fn func()) {
	_, err := a.sched.c.AddFunc(spec, func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("定时任务异常", "job", name, "panic", r)
			}
		}()
		fn()
	})
	if err != nil {
		slog.Error("注册定时任务失败", "job", name, "err", err)
	}
}

func (a *App) schedule(t model.SvnBackupTask) {
	if a.sched == nil {
		return
	}
	a.sched.mu.Lock()
	defer a.sched.mu.Unlock()
	if id, ok := a.sched.entries[t.RepoID]; ok {
		a.sched.c.Remove(id)
		delete(a.sched.entries, t.RepoID)
	}
	if !t.Enabled {
		return
	}
	repoID := t.RepoID
	sched, err := parseBackupCron(t.Cron)
	if err != nil {
		slog.Error("注册备份任务失败", "repo_id", repoID, "err", err)
		return
	}
	id := a.sched.c.Schedule(sched, cron.FuncJob(func() {
		now := time.Now()
		a.DB.Model(&model.SvnBackupTask{}).Where("repo_id = ?", repoID).Update("last_run_at", &now)
		if err := a.ScheduledBackup(repoID); err != nil {
			slog.Error("定时备份失败", "repo_id", repoID, "err", err)
		}
	}))
	a.sched.entries[t.RepoID] = id
}

func (a *App) Unschedule(repoID uint) {
	if a.sched == nil {
		return
	}
	a.sched.mu.Lock()
	defer a.sched.mu.Unlock()
	if id, ok := a.sched.entries[repoID]; ok {
		a.sched.c.Remove(id)
		delete(a.sched.entries, repoID)
	}
}

type BackupTaskInput struct {
	Cron          string `json:"cron"`
	Enabled       bool   `json:"enabled"`
	Keep          int    `json:"keep"`
	Mode          string `json:"mode"`
	StorageID     uint   `json:"storage_id"`
	HistoryAction string `json:"history_action"` // keep | delete; required when backup mode changes
}

// NextRun returns the next execution time of a cron spec, or nil when invalid.
func NextRun(spec string) *time.Time {
	s, err := parseBackupCron(spec)
	if err != nil {
		return nil
	}
	t := s.Next(time.Now())
	if t.IsZero() {
		return nil
	}
	return &t
}

func (a *App) SaveBackupTask(repoID uint, in BackupTaskInput, act Actor) (*model.SvnBackupTask, error) {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return nil, err
	}
	if _, err := parseBackupCron(in.Cron); err != nil {
		return nil, errors.New("Cron 表达式无效")
	}
	var t model.SvnBackupTask
	_ = a.DB.Where("repo_id = ?", repoID).First(&t)
	mode := in.Mode
	if mode == "" {
		mode = t.Mode
	}
	keep := in.Keep
	if keep <= 0 {
		keep = t.Keep
	}
	mode, keep, err = a.normalizeBackupModeKeep(mode, keep)
	if err != nil {
		return nil, err
	}
	if err := a.applyBackupModeChange(repoID, t.Mode, mode, in.HistoryAction, act); err != nil {
		return nil, err
	}
	storageID := in.StorageID
	if storageID == 0 {
		storageID = t.StorageID
	}
	if storageID == 0 {
		def, err := a.ensureDefaultBackupStorage()
		if err != nil {
			return nil, err
		}
		storageID = def.ID
	}
	if in.Enabled {
		if _, err := a.loadBackupStorage(storageID); err != nil {
			return nil, errors.New("请先选择有效的备份路径后再启用定时备份")
		}
	} else if in.StorageID != 0 {
		if _, err := a.loadBackupStorage(in.StorageID); err != nil && in.StorageID != t.StorageID {
			return nil, err
		}
	}
	t.RepoID, t.Cron, t.Enabled, t.Keep, t.Mode, t.StorageID = repoID, in.Cron, in.Enabled, keep, mode, storageID
	if err := a.DB.Save(&t).Error; err != nil {
		return nil, err
	}
	a.schedule(t)
	a.Audit(act, "backup", "task", r.Name, in.Cron, true)
	return &t, nil
}

// SaveRepoBackupPath stores the repository backup destination used by both manual and scheduled backups.
func (a *App) SaveRepoBackupPath(repoID, storageID uint, act Actor) (*model.SvnBackupTask, error) {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return nil, err
	}
	if storageID == 0 {
		def, err := a.ensureDefaultBackupStorage()
		if err != nil {
			return nil, err
		}
		storageID = def.ID
	}
	row, err := a.loadBackupStorage(storageID)
	if err != nil {
		return nil, err
	}
	var t model.SvnBackupTask
	created := a.DB.Where("repo_id = ?", repoID).First(&t).Error != nil
	if created {
		t = model.SvnBackupTask{
			RepoID: repoID, Cron: "0 2 * * *", Enabled: false,
			Keep: a.Cfg.Get().Retention.BackupKeepDefault, Mode: model.BackupKindFull,
		}
	}
	t.StorageID = storageID
	if err := a.DB.Save(&t).Error; err != nil {
		return nil, err
	}
	if created {
		if err := a.DB.Model(&t).Update("enabled", false).Error; err != nil {
			return nil, err
		}
		t.Enabled = false
	}
	a.Audit(act, "backup", "storage", r.Name, "备份路径: "+row.Name, true)
	return &t, nil
}

// RepoBackupSettingsInput is the repository-level backup destination, mode, retention and schedule.
type RepoBackupSettingsInput struct {
	StorageID     uint   `json:"storage_id"`
	Mode          string `json:"mode"`
	Keep          int    `json:"keep"`
	Enabled       *bool  `json:"enabled"`
	Cron          string `json:"cron"`
	HistoryAction string `json:"history_action"`
}

// SaveRepoBackupSettings stores path, mode and keep count used by both manual and scheduled backups.
func (a *App) SaveRepoBackupSettings(repoID uint, in RepoBackupSettingsInput, act Actor) (*model.SvnBackupTask, error) {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return nil, err
	}
	storageID := in.StorageID
	if storageID == 0 {
		def, err := a.ensureDefaultBackupStorage()
		if err != nil {
			return nil, err
		}
		storageID = def.ID
	}
	row, err := a.loadBackupStorage(storageID)
	if err != nil {
		return nil, err
	}
	var t model.SvnBackupTask
	created := a.DB.Where("repo_id = ?", repoID).First(&t).Error != nil
	if created {
		t = model.SvnBackupTask{
			RepoID: repoID, Cron: "0 2 * * *", Enabled: false,
			Keep: a.Cfg.Get().Retention.BackupKeepDefault, Mode: model.BackupKindFull,
		}
	}
	keep := in.Keep
	if keep <= 0 {
		keep = t.Keep
	}
	mode, keep, err := a.normalizeBackupModeKeep(in.Mode, keep)
	if err != nil {
		return nil, err
	}
	if err := a.applyBackupModeChange(repoID, t.Mode, mode, in.HistoryAction, act); err != nil {
		return nil, err
	}
	enabled := t.Enabled
	if created {
		enabled = false
	}
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	cronSpec := strings.TrimSpace(in.Cron)
	if cronSpec == "" {
		cronSpec = t.Cron
	}
	if cronSpec == "" {
		cronSpec = "0 2 * * *"
	}
	if enabled {
		if _, err := parseBackupCron(cronSpec); err != nil {
			return nil, errors.New("Cron 表达式无效")
		}
	} else if strings.TrimSpace(in.Cron) != "" {
		if _, err := parseBackupCron(cronSpec); err != nil {
			return nil, errors.New("Cron 表达式无效")
		}
	}
	t.StorageID, t.Mode, t.Keep, t.Enabled, t.Cron = storageID, mode, keep, enabled, cronSpec
	if err := a.DB.Save(&t).Error; err != nil {
		return nil, err
	}
	if err := a.DB.Model(&t).Update("enabled", enabled).Error; err != nil {
		return nil, err
	}
	t.Enabled = enabled
	a.schedule(t)
	a.Audit(act, "backup", "settings", r.Name, fmt.Sprintf("备份设置: %s / %s", row.Name, mode), true)
	return &t, nil
}

func (a *App) normalizeBackupModeKeep(mode string, keep int) (string, int, error) {
	if mode == "" {
		mode = model.BackupKindFull
	}
	if mode != model.BackupKindFull && mode != model.BackupKindIncremental {
		return "", 0, errors.New("备份方式仅支持 full 或 incremental")
	}
	if mode == model.BackupKindIncremental {
		if keep <= 0 {
			keep = a.Cfg.Get().Retention.BackupKeepDefault
		}
		return mode, keep, nil
	}
	if keep <= 0 || keep > 1000 {
		return "", 0, errors.New("保留份数需在 1-1000 之间")
	}
	return mode, keep, nil
}

func (a *App) applyBackupModeChange(repoID uint, oldMode, mode, historyAction string, act Actor) error {
	if oldMode == "" {
		oldMode = model.BackupKindFull
	}
	if oldMode == mode {
		return nil
	}
	switch historyAction {
	case "keep":
		return nil
	case "delete":
		kind := model.BackupKindIncremental
		if mode == model.BackupKindIncremental {
			kind = model.BackupKindFull
		}
		return a.purgeBackupsByKind(repoID, kind, act)
	default:
		return errors.New("切换备份方式时请选择保留或删除历史备份")
	}
}

// CleanupLogs applies retention to audit logs, hook run logs, sessions and resolved alerts.
func (a *App) CleanupLogs() {
	ret := a.Cfg.Get().Retention
	now := time.Now()
	a.DB.Where("created_at < ?", now.AddDate(0, 0, -ret.AuditLogDays)).Delete(&model.SysAuditLog{})
	a.DB.Where("created_at < ?", now.AddDate(0, 0, -ret.HookLogDays)).Delete(&model.SvnHookRunLog{})
	a.DB.Where("expires_at < ?", now).Delete(&model.SysSession{})
	a.DB.Where("resolved = ? AND created_at < ?", true, now.AddDate(0, 0, -30)).Delete(&model.SysAlert{})
}
