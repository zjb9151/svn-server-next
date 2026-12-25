package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
)

func (s *Server) listBackups(c *gin.Context) {
	page, size := pageParams(c)
	q := s.app.DB.Model(&model.SvnBackupRecord{})
	if v := c.Query("repo_id"); v != "" {
		q = q.Where("repo_id = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []model.SvnBackupRecord
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	for i := range list {
		list[i].File = core.BackupFileName(list[i].File)
	}
	ok(c, gin.H{"total": total, "list": list})
}

func (s *Server) getBackupTask(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	var t model.SvnBackupTask
	if s.app.DB.Where("repo_id = ?", r.ID).First(&t).Error != nil {
		t = model.SvnBackupTask{RepoID: r.ID, Cron: "0 2 * * *", Keep: s.app.Cfg.Get().Retention.BackupKeepDefault, Mode: model.BackupKindFull}
	}
	if t.Mode == "" {
		t.Mode = model.BackupKindFull
	}
	storages, defaultID, err := s.app.ListBackupStorages()
	if err != nil {
		failErr(c, err)
		return
	}
	if t.StorageID == 0 {
		t.StorageID = defaultID
	}
	missing := true
	for _, item := range storages {
		if item.ID == t.StorageID {
			missing = false
			break
		}
	}
	var next any
	if t.Enabled && !missing {
		next = core.NextRun(t.Cron)
	}
	ok(c, gin.H{"task": t, "next_run": next, "storages": storages, "default_storage_id": defaultID, "storage_missing": missing})
}

func (s *Server) previewCron(c *gin.Context) {
	times, err := core.NextRuns(c.Query("spec"), 5)
	if err != nil {
		fail(c, http.StatusBadRequest, "Cron 表达式无效")
		return
	}
	ok(c, gin.H{"times": times})
}

func (s *Server) saveBackupTask(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in core.BackupTaskInput
	if !bind(c, &in) {
		return
	}
	t, err := s.app.SaveBackupTask(id, in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, t)
}

func (s *Server) saveRepoBackupSettings(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in core.RepoBackupSettingsInput
	if !bind(c, &in) {
		return
	}
	t, err := s.app.SaveRepoBackupSettings(id, in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, t)
}

func (s *Server) saveRepoBackupPath(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in struct {
		StorageID uint `json:"storage_id"`
	}
	if !bind(c, &in) {
		return
	}
	t, err := s.app.SaveRepoBackupPath(id, in.StorageID, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, t)
}

func (s *Server) runBackup(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	kind := model.BackupKindFull
	if c.Request.ContentLength > 0 {
		var in struct {
			Kind string `json:"kind"`
		}
		if !bind(c, &in) {
			return
		}
		if in.Kind != "" {
			kind = in.Kind
		}
	}
	rec, err := s.app.Backup(id, "manual", actor(c), kind)
	if err != nil {
		failErr(c, err)
		return
	}
	rec.File = core.BackupFileName(rec.File)
	ok(c, rec)
}

func (s *Server) downloadBackup(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var rec model.SvnBackupRecord
	if s.app.DB.First(&rec, id).Error != nil || rec.Status != model.BackupSuccess {
		fail(c, http.StatusNotFound, "备份不存在或未成功")
		return
	}
	rc, size, err := s.app.OpenBackupFile(rec.File, rec.StorageID)
	if err != nil {
		fail(c, http.StatusNotFound, "备份文件已丢失")
		return
	}
	defer rc.Close()
	name := core.BackupFileName(rec.File)
	s.app.Audit(actor(c), "backup", "download", rec.RepoName, name, true)
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.DataFromReader(http.StatusOK, size, "application/gzip", rc, nil)
}

func (s *Server) restoreBackup(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if err := s.app.Restore(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) deleteBackup(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	if err := s.app.DeleteBackup(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) getBackupStorage(c *gin.Context) {
	list, defaultID, err := s.app.ListBackupStorages()
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, gin.H{"list": list, "default_id": defaultID})
}

func (s *Server) createBackupStorage(c *gin.Context) {
	var in core.BackupStorageInput
	if !bind(c, &in) {
		return
	}
	view, err := s.app.CreateBackupStorage(in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, view)
}

func (s *Server) updateBackupStorage(c *gin.Context) {
	id, okk := idParam(c, "sid")
	if !okk {
		return
	}
	var in core.BackupStorageInput
	if !bind(c, &in) {
		return
	}
	view, err := s.app.UpdateBackupStorage(id, in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, view)
}

func (s *Server) deleteBackupStorage(c *gin.Context) {
	id, okk := idParam(c, "sid")
	if !okk {
		return
	}
	if err := s.app.DeleteBackupStorage(id, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

func (s *Server) setDefaultBackupStorage(c *gin.Context) {
	id, okk := idParam(c, "sid")
	if !okk {
		return
	}
	view, err := s.app.SetDefaultBackupStorage(id, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, view)
}

func (s *Server) testBackupStorage(c *gin.Context) {
	var in struct {
		core.BackupStorageInput
		ID uint `json:"id"`
	}
	if !bind(c, &in) {
		return
	}
	var err error
	if in.ID != 0 {
		err = s.app.TestBackupStorageByID(in.ID, in.BackupStorageInput)
	} else {
		err = s.app.TestBackupStorage(in.BackupStorageInput)
	}
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, gin.H{"ok": true})
}
