package api

import (
	"net/http"
	"os"
	"path/filepath"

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
		list[i].File = filepath.Base(list[i].File)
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
		t = model.SvnBackupTask{RepoID: r.ID, Cron: "0 2 * * *", Keep: s.app.Cfg.Get().Retention.BackupKeepDefault}
	}
	var next any
	if t.Enabled {
		next = core.NextRun(t.Cron)
	}
	ok(c, gin.H{"task": t, "next_run": next})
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

func (s *Server) runBackup(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	rec, err := s.app.Backup(id, "manual", actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	rec.File = filepath.Base(rec.File)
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
	if _, err := os.Stat(rec.File); err != nil {
		fail(c, http.StatusNotFound, "备份文件已丢失")
		return
	}
	s.app.Audit(actor(c), "backup", "download", rec.RepoName, filepath.Base(rec.File), true)
	c.FileAttachment(rec.File, filepath.Base(rec.File))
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
