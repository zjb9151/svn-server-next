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
	"github.com/zjb9151/svn-server-next/internal/svn"
)

// ErrNoNewRevision means an incremental backup was requested but the repository has no commits after the last backup.
var ErrNoNewRevision = errors.New("仓库没有新的提交，无需增量备份")

func backupKind(rec model.SvnBackupRecord) string {
	if rec.Kind == model.BackupKindIncremental {
		return model.BackupKindIncremental
	}
	return model.BackupKindFull
}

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

func (a *App) latestSuccessfulBackup(repoID uint) (*model.SvnBackupRecord, error) {
	var rec model.SvnBackupRecord
	err := a.DB.Where("repo_id = ? AND status = ?", repoID, model.BackupSuccess).
		Order("revision desc, id desc").First(&rec).Error
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// ScheduledBackup runs the repository backup using the task mode. Incremental tasks create a
// full dump when no usable base exists, and skip quietly when there is nothing new to dump.
func (a *App) ScheduledBackup(repoID uint) error {
	kind := model.BackupKindFull
	var t model.SvnBackupTask
	if a.DB.Where("repo_id = ?", repoID).First(&t).Error == nil && t.Mode == model.BackupKindIncremental {
		kind = model.BackupKindIncremental
	}
	_, err := a.Backup(repoID, "scheduled", System, kind)
	if errors.Is(err, ErrNoNewRevision) {
		return nil
	}
	return err
}

// Backup dumps the repository into <backup_dir>/<repo>/. Full dumps contain the whole history;
// incremental dumps contain only revisions after the latest successful backup.
func (a *App) Backup(repoID uint, trigger string, act Actor, kind string) (*model.SvnBackupRecord, error) {
	if kind == "" {
		kind = model.BackupKindFull
	}
	if kind != model.BackupKindFull && kind != model.BackupKindIncremental {
		return nil, errors.New("备份方式仅支持 full 或 incremental")
	}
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

	baseRev := int64(0)
	if kind == model.BackupKindIncremental {
		last, lastErr := a.latestSuccessfulBackup(r.ID)
		switch {
		case lastErr != nil:
			if trigger == "scheduled" {
				kind = model.BackupKindFull
			} else {
				return nil, errors.New("增量备份需要先有一份成功的全量备份")
			}
		case rev < last.Revision:
			if trigger == "scheduled" {
				kind = model.BackupKindFull
			} else {
				return nil, errors.New("当前仓库版本低于最近备份，请改用全量备份")
			}
		case rev == last.Revision:
			return nil, ErrNoNewRevision
		default:
			baseRev = last.Revision
		}
	}

	storageID, err := a.repoBackupStorageID(r.ID)
	if err != nil {
		if trigger == "scheduled" {
			a.stopBackupTask(r.ID, err.Error())
		}
		a.Audit(act, "backup", "backup", r.Name, err.Error(), false)
		a.Alert("error", "backup", fmt.Sprintf("仓库 %s 备份失败: %s", r.Name, err))
		return nil, err
	}
	store, _, storageRow, err := a.openBackupStore(storageID)
	if err != nil {
		if trigger == "scheduled" {
			a.stopBackupTask(r.ID, err.Error())
		}
		a.Audit(act, "backup", "backup", r.Name, err.Error(), false)
		a.Alert("error", "backup", fmt.Sprintf("仓库 %s 备份失败: %s", r.Name, err))
		return nil, err
	}
	defer store.Close()
	dir := store.Join(store.Root(), r.Name)
	if err := store.MkdirAll(dir); err != nil {
		return nil, err
	}
	stamp := time.Now().Format("20060102-150405")
	name := fmt.Sprintf("%s-r%d-%s.dump.gz", r.Name, rev, stamp)
	if kind == model.BackupKindIncremental {
		name = fmt.Sprintf("%s-incr-r%d-r%d-%s.dump.gz", r.Name, baseRev, rev, stamp)
	}
	file := store.Join(dir, name)
	rec := &model.SvnBackupRecord{
		RepoID: r.ID, RepoName: r.Name, Trigger: trigger, Kind: kind, File: file, StorageID: storageRow.ID,
		Revision: rev, BaseRevision: baseRev, Status: model.BackupRunning,
		Operator: act.Name, StartedAt: time.Now(),
	}
	a.DB.Create(rec)

	tmp, tmpErr := os.CreateTemp("", "svn-next-backup-*.dump.gz")
	if tmpErr != nil {
		now := time.Now()
		rec.FinishedAt = &now
		rec.Status, rec.Message = model.BackupFailed, tmpErr.Error()
		a.DB.Save(rec)
		return rec, tmpErr
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	err = func() error {
		f, err := os.Create(tmpPath)
		if err != nil {
			return err
		}
		defer f.Close()
		gz := gzip.NewWriter(f)
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		opt := svn.DumpOptions{}
		if kind == model.BackupKindIncremental {
			opt = svn.DumpOptions{Incremental: true, FromRev: baseRev + 1, ToRev: rev}
		}
		if err := a.SVN.Dump(ctx, r.Path, gz, opt); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		return store.PutFile(file, tmpPath)
	}()
	now := time.Now()
	rec.FinishedAt = &now
	if err != nil {
		_ = store.Remove(file)
		rec.Status, rec.Message = model.BackupFailed, err.Error()
		a.DB.Save(rec)
		a.Audit(act, "backup", "backup", r.Name, err.Error(), false)
		a.Alert("error", "backup", fmt.Sprintf("仓库 %s 备份失败: %s", r.Name, err))
		return rec, err
	}
	if size, err := store.Stat(file); err == nil {
		rec.Size = size
	} else if st, statErr := os.Stat(tmpPath); statErr == nil {
		rec.Size = st.Size()
	}
	rec.Status = model.BackupSuccess
	a.DB.Save(rec)
	detail := fmt.Sprintf("r%d %s", rev, backupBaseName(file))
	if kind == model.BackupKindIncremental {
		detail = fmt.Sprintf("增量 r%d→r%d %s", baseRev, rev, backupBaseName(file))
	}
	a.Audit(act, "backup", "backup", r.Name, detail, true)
	a.applyRetention(r.ID)
	return rec, nil
}

func (a *App) successfulBackups(repoID uint) []model.SvnBackupRecord {
	var list []model.SvnBackupRecord
	a.DB.Where("repo_id = ? AND status = ?", repoID, model.BackupSuccess).
		Order("revision asc, id asc").Find(&list)
	return list
}

func findBackupAtRevision(list []model.SvnBackupRecord, rev int64) *model.SvnBackupRecord {
	var fallback *model.SvnBackupRecord
	for i := range list {
		if list[i].Revision != rev {
			continue
		}
		if backupKind(list[i]) == model.BackupKindFull {
			return &list[i]
		}
		fallback = &list[i]
	}
	return fallback
}

// restoreChain returns the dumps that must be loaded, in order, to restore rec.
// Full dumps are self-contained. Incremental dumps require the preceding base chain.
func restoreChain(list []model.SvnBackupRecord, rec model.SvnBackupRecord) ([]model.SvnBackupRecord, error) {
	if rec.Status != model.BackupSuccess {
		return nil, errors.New("只能从成功的备份恢复")
	}
	if backupKind(rec) == model.BackupKindFull {
		return []model.SvnBackupRecord{rec}, nil
	}
	chain := []model.SvnBackupRecord{rec}
	seen := map[uint]bool{rec.ID: true}
	need := rec.BaseRevision
	for {
		prev := findBackupAtRevision(list, need)
		if prev == nil {
			return nil, fmt.Errorf("缺少 r%d 的基础备份，无法恢复该增量备份", need)
		}
		if seen[prev.ID] {
			return nil, errors.New("增量备份链存在循环，无法恢复")
		}
		seen[prev.ID] = true
		chain = append([]model.SvnBackupRecord{*prev}, chain...)
		if backupKind(*prev) == model.BackupKindFull {
			return chain, nil
		}
		need = prev.BaseRevision
	}
}

func (a *App) RestoreChain(backupID uint) ([]model.SvnBackupRecord, error) {
	var rec model.SvnBackupRecord
	if err := a.DB.First(&rec, backupID).Error; err != nil {
		return nil, ErrNotFound
	}
	return restoreChain(a.successfulBackups(rec.RepoID), rec)
}

func (a *App) backupDependedOn(rec model.SvnBackupRecord) bool {
	list := a.successfulBackups(rec.RepoID)
	for _, item := range list {
		if item.ID == rec.ID || backupKind(item) != model.BackupKindIncremental {
			continue
		}
		chain, err := restoreChain(list, item)
		if err != nil {
			continue
		}
		for _, part := range chain {
			if part.ID == rec.ID {
				return true
			}
		}
	}
	return false
}

// applyRetention keeps the newest N successful backups of a repository (N from its task or the global default).
// Ancestors required to restore those N backups are kept even when they fall outside the window.
func (a *App) applyRetention(repoID uint) {
	keep := a.Cfg.Get().Retention.BackupKeepDefault
	var task model.SvnBackupTask
	if a.DB.Where("repo_id = ?", repoID).First(&task).Error == nil {
		if task.Mode == model.BackupKindIncremental {
			return
		}
		if task.Keep > 0 {
			keep = task.Keep
		}
	}
	var newest []model.SvnBackupRecord
	a.DB.Where("repo_id = ? AND status = ?", repoID, model.BackupSuccess).Order("started_at desc").Limit(keep).Find(&newest)
	keepIDs := map[uint]bool{}
	list := a.successfulBackups(repoID)
	for _, rec := range newest {
		keepIDs[rec.ID] = true
		chain, err := restoreChain(list, rec)
		if err != nil {
			continue
		}
		for _, part := range chain {
			keepIDs[part.ID] = true
		}
	}
	var old []model.SvnBackupRecord
	a.DB.Where("repo_id = ? AND status = ?", repoID, model.BackupSuccess).Find(&old)
	for _, rec := range old {
		if keepIDs[rec.ID] {
			continue
		}
		_ = a.removeBackupFile(rec.File, rec.StorageID)
		a.DB.Delete(&rec)
	}
}

// purgeBackupsByKind removes historical backups of one kind when the repository switches backup mode.
// Dependency checks are skipped because the operator explicitly chose to discard that history.
func (a *App) purgeBackupsByKind(repoID uint, kind string, act Actor) error {
	unlock, err := a.lockBackup(repoID)
	if err != nil {
		return err
	}
	defer unlock()
	var recs []model.SvnBackupRecord
	q := a.DB.Where("repo_id = ?", repoID)
	if kind == model.BackupKindIncremental {
		q = q.Where("kind = ?", model.BackupKindIncremental)
	} else {
		q = q.Where("kind = ? OR kind = '' OR kind IS NULL", model.BackupKindFull)
	}
	if err := q.Find(&recs).Error; err != nil {
		return err
	}
	for _, rec := range recs {
		if rec.Status == model.BackupRunning {
			return errors.New("备份正在进行中，请稍后再切换备份方式")
		}
	}
	for _, rec := range recs {
		if rec.File != "" {
			_ = a.removeBackupFile(rec.File, rec.StorageID)
		}
		a.DB.Delete(&rec)
	}
	if len(recs) > 0 {
		label := "全量"
		if kind == model.BackupKindIncremental {
			label = "增量"
		}
		a.Audit(act, "backup", "delete", recs[0].RepoName, fmt.Sprintf("切换备份方式时删除 %d 份历史%s备份", len(recs), label), true)
	}
	return nil
}

func (a *App) DeleteBackup(id uint, act Actor) error {
	var rec model.SvnBackupRecord
	if err := a.DB.First(&rec, id).Error; err != nil {
		return ErrNotFound
	}
	if rec.Status == model.BackupRunning {
		return errors.New("备份正在进行中")
	}
	if rec.Status == model.BackupSuccess && a.backupDependedOn(rec) {
		return errors.New("该备份被后续增量备份依赖，请先删除依赖它的增量备份")
	}
	if err := a.removeBackupFile(rec.File, rec.StorageID); err != nil && !os.IsNotExist(err) {
		return err
	}
	a.DB.Delete(&rec)
	a.Audit(act, "backup", "delete", rec.RepoName, backupBaseName(rec.File), true)
	return nil
}

func (a *App) loadDumpFile(locator string, storageID uint, load func(io.Reader) error) error {
	f, _, err := a.openBackupFile(locator, storageID)
	if err != nil {
		return fmt.Errorf("备份文件不可用: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	return load(gz)
}

// Restore replaces the repository content with a backup. Incremental backups are restored by
// loading the base full dump and every following incremental dump in order. The current
// repository is moved aside first and put back if loading fails. Hook entries and UUID are preserved.
func (a *App) Restore(backupID uint, act Actor) error {
	var rec model.SvnBackupRecord
	if err := a.DB.First(&rec, backupID).Error; err != nil {
		return ErrNotFound
	}
	if rec.Status != model.BackupSuccess {
		return errors.New("只能从成功的备份恢复")
	}
	chain, err := restoreChain(a.successfulBackups(rec.RepoID), rec)
	if err != nil {
		return err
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
	for _, part := range chain {
		if _, err := a.statBackupFile(part.File, part.StorageID); err != nil {
			return fmt.Errorf("备份文件不可用: %s", backupBaseName(part.File))
		}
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
	for _, part := range chain {
		if err := a.loadDumpFile(part.File, part.StorageID, func(rd io.Reader) error {
			return a.SVN.Load(ctx, r.Path, rd)
		}); err != nil {
			return rollback(err)
		}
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
	a.Audit(act, "backup", "restore", r.Name, fmt.Sprintf("从 %s 恢复 (r%d)", backupBaseName(rec.File), rec.Revision), true)
	return nil
}
