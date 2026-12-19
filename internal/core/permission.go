package core

import (
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/svn"
)

type PermissionView struct {
	model.SvnRepoPermission
	SubjectName string `json:"subject_name"`
}

func (a *App) ListPermissions(repoID uint) ([]PermissionView, error) {
	var perms []model.SvnRepoPermission
	if err := a.DB.Where("repo_id = ?", repoID).Order("path, subject_type, subject_id").Find(&perms).Error; err != nil {
		return nil, err
	}
	users := map[uint]string{}
	groups := map[uint]string{}
	var accs []model.SvnAccount
	a.DB.Select("id, username").Find(&accs)
	for _, u := range accs {
		users[u.ID] = u.Username
	}
	var gs []model.SvnGroup
	a.DB.Select("id, name").Find(&gs)
	for _, g := range gs {
		groups[g.ID] = g.Name
	}
	out := make([]PermissionView, 0, len(perms))
	for _, p := range perms {
		v := PermissionView{SvnRepoPermission: p}
		switch p.SubjectType {
		case model.SubjectUser:
			v.SubjectName = users[p.SubjectID]
		case model.SubjectGroup:
			v.SubjectName = "@" + groups[p.SubjectID]
		case model.SubjectAll:
			v.SubjectName = "*（所有账号）"
		}
		out = append(out, v)
	}
	return out, nil
}

type PermissionInput struct {
	Path        string `json:"path"`
	SubjectType string `json:"subject_type"`
	SubjectID   uint   `json:"subject_id"`
	Access      string `json:"access"`
}

func (a *App) validatePermission(in *PermissionInput) error {
	p, err := svn.CleanPath(in.Path)
	if err != nil {
		return err
	}
	if strings.ContainsAny(p, "[]") {
		return errors.New("路径不能包含方括号")
	}
	in.Path = p
	switch in.Access {
	case model.AccessNone, model.AccessRead, model.AccessRW:
	default:
		return errors.New("权限只能是 none、r 或 rw")
	}
	switch in.SubjectType {
	case model.SubjectUser:
		var n int64
		a.DB.Model(&model.SvnAccount{}).Where("id = ?", in.SubjectID).Count(&n)
		if n == 0 {
			return errors.New("账号不存在")
		}
	case model.SubjectGroup:
		var n int64
		a.DB.Model(&model.SvnGroup{}).Where("id = ?", in.SubjectID).Count(&n)
		if n == 0 {
			return errors.New("分组不存在")
		}
	case model.SubjectAll:
		in.SubjectID = 0
	default:
		return errors.New("授权对象类型无效")
	}
	return nil
}

func upsertPermission(tx *gorm.DB, repoID uint, in PermissionInput) error {
	var p model.SvnRepoPermission
	err := tx.Where("repo_id = ? AND path = ? AND subject_type = ? AND subject_id = ?",
		repoID, in.Path, in.SubjectType, in.SubjectID).First(&p).Error
	if err == nil {
		p.Access = in.Access
		return tx.Save(&p).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return tx.Create(&model.SvnRepoPermission{RepoID: repoID, Path: in.Path, SubjectType: in.SubjectType,
		SubjectID: in.SubjectID, Access: in.Access}).Error
}

// SavePermission adds or updates one rule (unique per repo+path+subject).
func (a *App) SavePermission(repoID uint, in PermissionInput, act Actor) error {
	r, err := a.GetRepo(repoID)
	if err != nil {
		return err
	}
	if err := a.validatePermission(&in); err != nil {
		return err
	}
	if err := upsertPermission(a.DB, repoID, in); err != nil {
		return err
	}
	a.Audit(act, "permission", "save", r.Name, fmt.Sprintf("%s %s:%d = %s", in.Path, in.SubjectType, in.SubjectID, in.Access), true)
	return a.SyncAccess()
}

func (a *App) DeletePermission(repoID, permID uint, act Actor) error {
	var p model.SvnRepoPermission
	if err := a.DB.Where("repo_id = ?", repoID).First(&p, permID).Error; err != nil {
		return ErrNotFound
	}
	r, _ := a.GetRepo(repoID)
	if err := a.DB.Delete(&p).Error; err != nil {
		return err
	}
	name := ""
	if r != nil {
		name = r.Name
	}
	a.Audit(act, "permission", "delete", name, fmt.Sprintf("%s %s:%d", p.Path, p.SubjectType, p.SubjectID), true)
	return a.SyncAccess()
}

type BatchGrantInput struct {
	GroupIDs []uint `json:"group_ids"`
	RepoIDs  []uint `json:"repo_ids"`
	Path     string `json:"path"`
	Access   string `json:"access"`
}

// BatchGrant assigns the same path permission to several groups on several repositories.
func (a *App) BatchGrant(in BatchGrantInput, act Actor) error {
	if len(in.GroupIDs) == 0 || len(in.RepoIDs) == 0 {
		return errors.New("请选择分组和仓库")
	}
	if in.Path == "" {
		in.Path = "/"
	}
	// Validate before opening the transaction: SQLite uses a single connection, so queries
	// through a.DB inside the transaction would block.
	inputs := []PermissionInput{}
	for _, rid := range in.RepoIDs {
		if _, err := a.GetRepo(rid); err != nil {
			return err
		}
	}
	for _, gid := range in.GroupIDs {
		pi := PermissionInput{Path: in.Path, SubjectType: model.SubjectGroup, SubjectID: gid, Access: in.Access}
		if err := a.validatePermission(&pi); err != nil {
			return err
		}
		inputs = append(inputs, pi)
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		for _, rid := range in.RepoIDs {
			for _, pi := range inputs {
				if err := upsertPermission(tx, rid, pi); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.Audit(act, "permission", "batch", fmt.Sprintf("repos=%v", in.RepoIDs),
		fmt.Sprintf("groups=%v path=%s access=%s", in.GroupIDs, in.Path, in.Access), true)
	return a.SyncAccess()
}
