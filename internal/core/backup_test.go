package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zjb9151/svn-server-next/internal/config"
	"github.com/zjb9151/svn-server-next/internal/model"
)

func TestRestoreChainFullAndIncremental(t *testing.T) {
	full := model.SvnBackupRecord{ID: 1, Kind: model.BackupKindFull, Revision: 3, Status: model.BackupSuccess}
	incr1 := model.SvnBackupRecord{ID: 2, Kind: model.BackupKindIncremental, BaseRevision: 3, Revision: 5, Status: model.BackupSuccess}
	incr2 := model.SvnBackupRecord{ID: 3, Kind: model.BackupKindIncremental, BaseRevision: 5, Revision: 8, Status: model.BackupSuccess}
	list := []model.SvnBackupRecord{full, incr1, incr2}

	chain, err := restoreChain(list, incr2)
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) != 3 || chain[0].ID != 1 || chain[1].ID != 2 || chain[2].ID != 3 {
		t.Fatalf("chain = %+v", chain)
	}

	onlyFull, err := restoreChain(list, full)
	if err != nil {
		t.Fatal(err)
	}
	if len(onlyFull) != 1 || onlyFull[0].ID != 1 {
		t.Fatalf("full chain = %+v", onlyFull)
	}
}

func TestRestoreChainMissingBase(t *testing.T) {
	incr := model.SvnBackupRecord{ID: 2, Kind: model.BackupKindIncremental, BaseRevision: 3, Revision: 5, Status: model.BackupSuccess}
	if _, err := restoreChain([]model.SvnBackupRecord{incr}, incr); err == nil {
		t.Fatal("expected missing base error")
	}
}

func TestIncrementalBackupAndRestore(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	if _, err := app.SVN.Version(); err != nil {
		t.Skip("svnadmin not available")
	}
	if _, err := app.Cfg.Update(func(c *config.Config) {
		c.Storage.BackupDir = filepath.Join(t.TempDir(), "backups")
	}); err != nil {
		t.Fatalf("set backup dir: %v", err)
	}

	repoPath := filepath.Join(reposDir, "incr")
	createNativeRepo(t, app, repoPath)
	repo := &model.SvnRepo{Name: "incr", Path: repoPath, Enabled: true, SvnEnabled: true, HTTPEnabled: true}
	if err := app.DB.Create(repo).Error; err != nil {
		t.Fatalf("save repo: %v", err)
	}

	if _, err := app.Backup(repo.ID, "manual", System, model.BackupKindIncremental); err == nil {
		t.Fatal("incremental backup without a full base must fail")
	}

	full, err := app.Backup(repo.ID, "manual", System, model.BackupKindFull)
	if err != nil {
		t.Fatalf("full backup: %v", err)
	}
	if backupKind(*full) != model.BackupKindFull {
		t.Fatalf("kind = %s", full.Kind)
	}
	if _, err := os.Stat(full.File); err != nil {
		t.Fatalf("full dump missing: %v", err)
	}

	if err := app.SVN.Mkdirs(repo.Path, "admin", "more", "extra"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	incr, err := app.Backup(repo.ID, "manual", System, model.BackupKindIncremental)
	if err != nil {
		t.Fatalf("incremental backup: %v", err)
	}
	if incr.Kind != model.BackupKindIncremental || incr.BaseRevision != full.Revision || incr.Revision <= full.Revision {
		t.Fatalf("incremental record = %+v, full rev %d", incr, full.Revision)
	}

	if _, err := app.Backup(repo.ID, "manual", System, model.BackupKindIncremental); !errors.Is(err, ErrNoNewRevision) {
		t.Fatalf("second incremental without commits: %v", err)
	}

	if err := app.SVN.Mkdirs(repo.Path, "admin", "later", "later"); err != nil {
		t.Fatalf("later commit: %v", err)
	}
	head, err := app.SVN.Youngest(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	if head <= incr.Revision {
		t.Fatalf("expected newer head, got %d", head)
	}

	if err := app.Restore(incr.ID, System); err != nil {
		t.Fatalf("Restore incremental: %v", err)
	}
	got, err := app.SVN.Youngest(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	if got != incr.Revision {
		t.Fatalf("after restore youngest = %d, want %d", got, incr.Revision)
	}

	if err := app.DeleteBackup(full.ID, System); err == nil {
		t.Fatal("deleting a full backup still required by an incremental dump must fail")
	}

	if _, err := app.SaveBackupTask(repo.ID, BackupTaskInput{Cron: "0 2 * * *", Keep: 0, Mode: model.BackupKindIncremental, HistoryAction: "keep"}, System); err != nil {
		t.Fatalf("save incremental task: %v", err)
	}
	if _, err := app.SaveBackupTask(repo.ID, BackupTaskInput{Cron: "0 2 * * *", Keep: 7, Mode: model.BackupKindFull}, System); err == nil {
		t.Fatal("switching backup mode without history_action must fail")
	}
	if _, err := app.SaveBackupTask(repo.ID, BackupTaskInput{Cron: "0 2 * * *", Keep: 7, Mode: model.BackupKindFull, HistoryAction: "delete"}, System); err != nil {
		t.Fatalf("switch to full and delete incrementals: %v", err)
	}
	var left []model.SvnBackupRecord
	app.DB.Where("repo_id = ?", repo.ID).Find(&left)
	for _, rec := range left {
		if rec.Kind == model.BackupKindIncremental {
			t.Fatalf("incremental backup still present: %+v", rec)
		}
	}
	if len(left) == 0 {
		t.Fatal("full backups should be kept when deleting historical incremental backups")
	}
}

func TestBackupUsesConfiguredLocalPath(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	if _, err := app.SVN.Version(); err != nil {
		t.Skip("svnadmin not available")
	}
	firstDir := filepath.Join(t.TempDir(), "backups-a")
	secondDir := filepath.Join(t.TempDir(), "backups-b")
	if _, err := app.SaveBackupStorage(BackupStorageInput{Protocol: "local", Path: firstDir}, System); err != nil {
		t.Fatalf("save first path: %v", err)
	}

	repoPath := filepath.Join(reposDir, "pathrepo")
	createNativeRepo(t, app, repoPath)
	repo := &model.SvnRepo{Name: "pathrepo", Path: repoPath, Enabled: true, SvnEnabled: true, HTTPEnabled: true}
	if err := app.DB.Create(repo).Error; err != nil {
		t.Fatalf("save repo: %v", err)
	}
	first, err := app.Backup(repo.ID, "manual", System, model.BackupKindFull)
	if err != nil {
		t.Fatalf("first backup: %v", err)
	}
	if _, err := os.Stat(first.File); err != nil {
		t.Fatalf("first dump missing: %v", err)
	}
	if filepath.Dir(first.File) != filepath.Join(firstDir, repo.Name) {
		t.Fatalf("first dump dir = %s, want %s", first.File, filepath.Join(firstDir, repo.Name))
	}

	if _, err := app.SaveBackupStorage(BackupStorageInput{Protocol: "local", Path: secondDir}, System); err != nil {
		t.Fatalf("save second path: %v", err)
	}
	second, err := app.Backup(repo.ID, "manual", System, model.BackupKindFull)
	if err != nil {
		t.Fatalf("second backup: %v", err)
	}
	if filepath.Dir(second.File) != filepath.Join(secondDir, repo.Name) {
		t.Fatalf("second dump dir = %s, want %s", second.File, filepath.Join(secondDir, repo.Name))
	}
	if _, err := os.Stat(first.File); err != nil {
		t.Fatalf("old dump should remain readable: %v", err)
	}
}

func TestDefaultBackupStorageCannotBeDeleted(t *testing.T) {
	app := newTestApp(t, filepath.Join(t.TempDir(), "repos"))
	list, defaultID, err := app.ListBackupStorages()
	if err != nil {
		t.Fatal(err)
	}
	if defaultID == 0 || len(list) == 0 {
		t.Fatal("expected a default backup path")
	}
	if err := app.DeleteBackupStorage(defaultID, System); err == nil {
		t.Fatal("default backup path must not be deleted")
	}
}

func TestManualBackupUsesRepoPathWithoutSchedule(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	if _, err := app.SVN.Version(); err != nil {
		t.Skip("svnadmin not available")
	}
	extraDir := filepath.Join(t.TempDir(), "manual-backups")
	extra, err := app.CreateBackupStorage(BackupStorageInput{Name: "manual-path", Protocol: "local", Path: extraDir}, System)
	if err != nil {
		t.Fatalf("create extra path: %v", err)
	}
	repoPath := filepath.Join(reposDir, "manualrepo")
	createNativeRepo(t, app, repoPath)
	repo := &model.SvnRepo{Name: "manualrepo", Path: repoPath, Enabled: true, SvnEnabled: true, HTTPEnabled: true}
	if err := app.DB.Create(repo).Error; err != nil {
		t.Fatalf("save repo: %v", err)
	}
	task, err := app.SaveRepoBackupPath(repo.ID, extra.ID, System)
	if err != nil {
		t.Fatalf("save repo path: %v", err)
	}
	if task.Enabled {
		t.Fatal("saving a backup path must not enable scheduled backup")
	}
	rec, err := app.Backup(repo.ID, "manual", System, model.BackupKindFull)
	if err != nil {
		t.Fatalf("manual backup: %v", err)
	}
	if filepath.Dir(rec.File) != filepath.Join(extraDir, repo.Name) {
		t.Fatalf("dump dir = %s, want %s", rec.File, filepath.Join(extraDir, repo.Name))
	}
}

func TestSaveRepoBackupSettingsWithoutSchedule(t *testing.T) {
	app := newTestApp(t, filepath.Join(t.TempDir(), "repos"))
	repo := &model.SvnRepo{Name: "settingsrepo", Path: filepath.Join(t.TempDir(), "settingsrepo"), Enabled: true, SvnEnabled: true, HTTPEnabled: true}
	if err := app.DB.Create(repo).Error; err != nil {
		t.Fatal(err)
	}
	_, defaultID, err := app.ListBackupStorages()
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.SaveRepoBackupSettings(repo.ID, RepoBackupSettingsInput{StorageID: defaultID, Mode: model.BackupKindIncremental, Keep: 0, HistoryAction: "keep"}, System)
	if err != nil {
		t.Fatalf("save settings: %v", err)
	}
	if task.Enabled {
		t.Fatal("saving backup settings must not enable scheduled backup")
	}
	if task.Mode != model.BackupKindIncremental {
		t.Fatalf("mode = %s, want incremental", task.Mode)
	}
	on := true
	saved, err := app.SaveRepoBackupSettings(repo.ID, RepoBackupSettingsInput{StorageID: defaultID, Mode: model.BackupKindIncremental, Keep: 0, Enabled: &on, Cron: "0 3 * * *"}, System)
	if err != nil {
		t.Fatalf("enable schedule from settings: %v", err)
	}
	if !saved.Enabled || saved.Cron != "0 3 * * *" || saved.Mode != model.BackupKindIncremental {
		t.Fatalf("enabled settings = %+v", saved)
	}
	off := false
	saved, err = app.SaveRepoBackupSettings(repo.ID, RepoBackupSettingsInput{StorageID: defaultID, Mode: model.BackupKindIncremental, Keep: 0, Enabled: &off, Cron: "0 3 * * *"}, System)
	if err != nil {
		t.Fatalf("disable schedule from settings: %v", err)
	}
	if saved.Enabled {
		t.Fatal("scheduled backup should be off")
	}
}

func TestRepoBackupStopsWhenStorageDeleted(t *testing.T) {
	reposDir := filepath.Join(t.TempDir(), "repos")
	app := newTestApp(t, reposDir)
	if _, err := app.SVN.Version(); err != nil {
		t.Skip("svnadmin not available")
	}
	extraDir := filepath.Join(t.TempDir(), "extra-backups")
	extra, err := app.CreateBackupStorage(BackupStorageInput{Name: "extra", Protocol: "local", Path: extraDir}, System)
	if err != nil {
		t.Fatalf("create extra path: %v", err)
	}
	repoPath := filepath.Join(reposDir, "stoprepo")
	createNativeRepo(t, app, repoPath)
	repo := &model.SvnRepo{Name: "stoprepo", Path: repoPath, Enabled: true, SvnEnabled: true, HTTPEnabled: true}
	if err := app.DB.Create(repo).Error; err != nil {
		t.Fatalf("save repo: %v", err)
	}
	if _, err := app.SaveBackupTask(repo.ID, BackupTaskInput{Cron: "0 2 * * *", Keep: 7, Mode: model.BackupKindFull, Enabled: true, StorageID: extra.ID}, System); err != nil {
		t.Fatalf("save task: %v", err)
	}
	rec, err := app.Backup(repo.ID, "manual", System, model.BackupKindFull)
	if err != nil {
		t.Fatalf("backup to extra path: %v", err)
	}
	if filepath.Dir(rec.File) != filepath.Join(extraDir, repo.Name) {
		t.Fatalf("dump dir = %s, want %s", rec.File, filepath.Join(extraDir, repo.Name))
	}
	if err := app.DeleteBackupStorage(extra.ID, System); err != nil {
		t.Fatalf("delete extra path: %v", err)
	}
	var task model.SvnBackupTask
	if err := app.DB.Where("repo_id = ?", repo.ID).First(&task).Error; err != nil {
		t.Fatal(err)
	}
	if task.Enabled {
		t.Fatal("backup task should stop after its path is deleted")
	}
	if _, err := app.Backup(repo.ID, "manual", System, model.BackupKindFull); err == nil {
		t.Fatal("backup must fail after the selected path is deleted")
	}
}
