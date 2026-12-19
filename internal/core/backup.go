package core

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/zjb9151/svn-server-next/internal/model"
)

// lockBackup prevents concurrent backup/restore/rename/delete on the same repository.
func (a *App) lockBackup(repoID uint) (func(), error) {
	a.backupMu.Lock()
	defer a.backupMu.Unlock()
	if a.backupRun[repoID] {
		return nil, errors.New("该仓库正在执行备份或恢复，请稍后再试")
	}
	a.backupRun[repoID] = true
	return func() {
		a.backupMu.Lock()
		delete(a.backupRun, repoID)
		a.backupMu.Unlock()
	}, nil
}

func (a *App) backupDir(repoName string) string {
	return filepath.Join(a.Cfg.Get().Storage.BackupDir, repoName)
}

// Backup dumps the repository into <backup_dir>/<repo>/<repo>-r<rev>-<time>.dump.gz.
func (a *App) Backup(repoID uint, trigger string, act Actor) (*model.SvnBackupRecord, error) {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return nil, err
	}
	unlock, err := a.lockBackup(r.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	rev, err := a.SVN.Youngest(r.Path)
	if err != nil {
		return nil, err
	}
	dir := a.backupDir(r.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, fmt.Sprintf("%s-r%d-%s.dump.gz", r.Name, rev, time.Now().Format("20060102-150405")))
	rec := &model.SvnBackupRecord{RepoID: r.ID, RepoName: r.Name, Trigger: trigger, File: file, Revision: rev,
		Status: model.BackupRunning, Operator: act.Name, StartedAt: time.Now()}
	a.DB.Create(rec)

	err = func() error {
		f, err := os.Create(file + ".part")
		if err != nil {
			return err
		}
		defer f.Close()
		gz := gzip.NewWriter(f)
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		if err := a.SVN.Dump(ctx, r.Path, gz); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		return os.Rename(file+".part", file)
	}()
	now := time.Now()
	rec.FinishedAt = &now
	if err != nil {
		_ = os.Remove(file + ".part")
		rec.Status, rec.Message = model.BackupFailed, err.Error()
		a.DB.Save(rec)
		a.Audit(act, "backup", "backup", r.Name, err.Error(), false)
		a.Alert("error", "backup", fmt.Sprintf("仓库 %s 备份失败: %s", r.Name, err))
		return rec, err
	}
	if st, err := os.Stat(file); err == nil {
		rec.Size = st.Size()
	}
	rec.Status = model.BackupSuccess
	a.DB.Save(rec)
	a.Audit(act, "backup", "backup", r.Name, fmt.Sprintf("r%d %s", rev, filepath.Base(file)), true)
	a.applyRetention(r.ID)
	return rec, nil
}

// applyRetention keeps the newest N successful backups of a repository (N from its task or the global default).
func (a *App) applyRetention(repoID uint) {
	keep := a.Cfg.Get().Retention.BackupKeepDefault
	var task model.SvnBackupTask
	if a.DB.Where("repo_id = ?", repoID).First(&task).Error == nil && task.Keep > 0 {
		keep = task.Keep
	}
	var old []model.SvnBackupRecord
	a.DB.Where("repo_id = ? AND status = ?", repoID, model.BackupSuccess).Order("started_at desc").Offset(keep).Find(&old)
	for _, rec := range old {
		_ = os.Remove(rec.File)
		a.DB.Delete(&rec)
	}
}

func (a *App) DeleteBackup(id uint, act Actor) error {
	var rec model.SvnBackupRecord
	if err := a.DB.First(&rec, id).Error; err != nil {
		return ErrNotFound
	}
	if rec.Status == model.BackupRunning {
		return errors.New("备份正在进行中")
	}
	if err := os.Remove(rec.File); err != nil && !os.IsNotExist(err) {
		return err
	}
	a.DB.Delete(&rec)
	a.Audit(act, "backup", "delete", rec.RepoName, filepath.Base(rec.File), true)
	return nil
}

// Restore replaces the repository content with a backup. The current repository is moved aside first and
// put back if loading fails. Hook entries and UUID are preserved.
func (a *App) Restore(backupID uint, act Actor) error {
	var rec model.SvnBackupRecord
	if err := a.DB.First(&rec, backupID).Error; err != nil {
		return ErrNotFound
	}
	if rec.Status != model.BackupSuccess {
		return errors.New("只能从成功的备份恢复")
	}
	r, err := a.GetRepo(rec.RepoID)
	if err != nil {
		return errors.New("备份所属仓库不存在")
	}
	unlock, err := a.lockBackup(r.ID)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := os.Open(rec.File)
	if err != nil {
		return fmt.Errorf("备份文件不可用: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	aside := fmt.Sprintf("%s.restore-%d", r.Path, time.Now().Unix())
	if err := os.Rename(r.Path, aside); err != nil {
		return fmt.Errorf("无法移动当前仓库（可能有客户端正在访问）: %w", err)
	}
	rollback := func(cause error) error {
		_ = os.RemoveAll(r.Path)
		if err := os.Rename(aside, r.Path); err != nil {
			slog.Error("恢复失败且无法还原原仓库", "aside", aside, "err", err)
		}
		a.Audit(act, "backup", "restore", r.Name, cause.Error(), false)
		return cause
	}
	if err := a.SVN.Create(r.Path); err != nil {
		return rollback(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
	defer cancel()
	if err := a.SVN.Load(ctx, r.Path, io.Reader(gz)); err != nil {
		return rollback(err)
	}
	// keep repository-local conf (svnserve.conf) from the original repository
	if data, err := os.ReadFile(filepath.Join(aside, "conf", "svnserve.conf")); err == nil {
		_ = os.WriteFile(filepath.Join(r.Path, "conf", "svnserve.conf"), data, 0o644)
	}
	if err := a.InstallHookEntries(r); err != nil {
		return rollback(err)
	}
	a.Chown(r.Path, true)
	_ = os.RemoveAll(aside)
	a.Audit(act, "backup", "restore", r.Name, fmt.Sprintf("从 %s 恢复 (r%d)", filepath.Base(rec.File), rec.Revision), true)
	return nil
}
