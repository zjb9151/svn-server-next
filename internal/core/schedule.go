package core

import (
	"errors"
	"log/slog"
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
	id, err := a.sched.c.AddFunc(t.Cron, func() {
		now := time.Now()
		a.DB.Model(&model.SvnBackupTask{}).Where("repo_id = ?", repoID).Update("last_run_at", &now)
		if _, err := a.Backup(repoID, "scheduled", System); err != nil {
			slog.Error("定时备份失败", "repo_id", repoID, "err", err)
		}
	})
	if err != nil {
		slog.Error("注册备份任务失败", "repo_id", repoID, "err", err)
		return
	}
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
	Cron    string `json:"cron"`
	Enabled bool   `json:"enabled"`
	Keep    int    `json:"keep"`
}

// NextRun returns the next execution time of a cron spec, or nil when invalid.
func NextRun(spec string) *time.Time {
	s, err := cronParser.Parse(spec)
	if err != nil {
		return nil
	}
	t := s.Next(time.Now())
	return &t
}

func (a *App) SaveBackupTask(repoID uint, in BackupTaskInput, act Actor) (*model.SvnBackupTask, error) {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return nil, err
	}
	if _, err := cronParser.Parse(in.Cron); err != nil {
		return nil, errors.New("Cron 表达式无效（格式：分 时 日 月 周）")
	}
	if in.Keep <= 0 || in.Keep > 1000 {
		return nil, errors.New("保留份数需在 1-1000 之间")
	}
	var t model.SvnBackupTask
	a.DB.Where("repo_id = ?", repoID).First(&t)
	t.RepoID, t.Cron, t.Enabled, t.Keep = repoID, in.Cron, in.Enabled, in.Keep
	if err := a.DB.Save(&t).Error; err != nil {
		return nil, err
	}
	a.schedule(t)
	a.Audit(act, "backup", "task", r.Name, in.Cron, true)
	return &t, nil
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
