package core

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/zjb9151/svn-server-next/internal/model"
)

const minPasswordLen = 8

func checkPassword(pw string) error {
	if len(pw) < minPasswordLen {
		return fmt.Errorf("密码长度不能少于 %d 位", minPasswordLen)
	}
	if strings.ContainsAny(pw, "\r\n") {
		return errors.New("密码不能包含换行符")
	}
	return nil
}

type AccountInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Remark   string `json:"remark"`
	Enabled  *bool  `json:"enabled"`
	GroupIDs []uint `json:"group_ids"`
}

func (a *App) setPassword(acc *model.SvnAccount, pw string) error {
	if err := checkPassword(pw); err != nil {
		return err
	}
	h, err := HashPassword(pw)
	if err != nil {
		return err
	}
	enc, err := a.Box.Encrypt(pw)
	if err != nil {
		return err
	}
	now := time.Now()
	acc.PasswordHash, acc.PasswordEnc, acc.PasswordAt = h, enc, &now
	return nil
}

func (a *App) groupsByIDs(ids []uint) ([]model.SvnGroup, error) {
	groups := []model.SvnGroup{}
	if len(ids) == 0 {
		return groups, nil
	}
	if err := a.DB.Where("id IN ?", ids).Find(&groups).Error; err != nil {
		return nil, err
	}
	return groups, nil
}

func (a *App) CreateAccount(in AccountInput, act Actor) (*model.SvnAccount, error) {
	if err := validName("账号", in.Username); err != nil {
		return nil, err
	}
	var n int64
	a.DB.Model(&model.SvnAccount{}).Where("username = ?", in.Username).Count(&n)
	if n > 0 {
		return nil, errors.New("账号已存在")
	}
	acc := &model.SvnAccount{Username: in.Username, FullName: in.FullName, Email: in.Email, Remark: in.Remark, Enabled: true}
	if in.Enabled != nil {
		acc.Enabled = *in.Enabled
	}
	if err := a.setPassword(acc, in.Password); err != nil {
		return nil, err
	}
	groups, err := a.groupsByIDs(in.GroupIDs)
	if err != nil {
		return nil, err
	}
	acc.Groups = groups
	if err := a.DB.Create(acc).Error; err != nil {
		return nil, err
	}
	a.Audit(act, "account", "create", acc.Username, "", true)
	return acc, a.SyncAccess()
}

func (a *App) UpdateAccount(id uint, in AccountInput, act Actor) (*model.SvnAccount, error) {
	var acc model.SvnAccount
	if err := a.DB.First(&acc, id).Error; err != nil {
		return nil, ErrNotFound
	}
	acc.FullName, acc.Email, acc.Remark = in.FullName, in.Email, in.Remark
	detail := []string{}
	if in.Enabled != nil && acc.Enabled != *in.Enabled {
		acc.Enabled = *in.Enabled
		detail = append(detail, fmt.Sprintf("enabled=%v", acc.Enabled))
	}
	if in.Password != "" {
		if err := a.setPassword(&acc, in.Password); err != nil {
			return nil, err
		}
		a.Audit(act, "account", "password", acc.Username, "管理员重置密码", true)
	}
	var groups []model.SvnGroup
	if in.GroupIDs != nil {
		var err error
		if groups, err = a.groupsByIDs(in.GroupIDs); err != nil {
			return nil, err
		}
		detail = append(detail, fmt.Sprintf("groups=%v", in.GroupIDs))
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&acc).Error; err != nil {
			return err
		}
		if in.GroupIDs != nil {
			return tx.Model(&acc).Association("Groups").Replace(groups)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.Audit(act, "account", "update", acc.Username, strings.Join(detail, ", "), true)
	return &acc, a.SyncAccess()
}

func (a *App) DeleteAccount(id uint, act Actor) error {
	var acc model.SvnAccount
	if err := a.DB.First(&acc, id).Error; err != nil {
		return ErrNotFound
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&acc).Association("Groups").Clear(); err != nil {
			return err
		}
		tx.Where("subject_type = ? AND subject_id = ?", model.SubjectUser, acc.ID).Delete(&model.SvnRepoPermission{})
		return tx.Delete(&acc).Error
	})
	if err != nil {
		return err
	}
	a.Audit(act, "account", "delete", acc.Username, "", true)
	return a.SyncAccess()
}

// VerifyAccount checks SVN account credentials (used by the self-service password page).
func (a *App) VerifyAccount(username, pw string) (*model.SvnAccount, error) {
	var acc model.SvnAccount
	if err := a.DB.Where("username = ?", username).First(&acc).Error; err != nil {
		return nil, errors.New("账号或密码错误")
	}
	if !acc.Enabled || !CheckPassword(acc.PasswordHash, pw) {
		return nil, errors.New("账号或密码错误")
	}
	return &acc, nil
}

// ChangeOwnPassword lets an SVN account user change their password after verifying the old one.
func (a *App) ChangeOwnPassword(username, oldPw, newPw, ip string) error {
	act := Actor{Name: username, Type: "svn", IP: ip}
	acc, err := a.VerifyAccount(username, oldPw)
	if err != nil {
		a.Audit(act, "account", "password", username, "自助修改密码：原密码错误", false)
		return err
	}
	if err := a.setPassword(acc, newPw); err != nil {
		return err
	}
	if err := a.DB.Save(acc).Error; err != nil {
		return err
	}
	a.Audit(act, "account", "password", username, "自助修改密码", true)
	return a.SyncAccess()
}

type GroupInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	MemberIDs   []uint `json:"member_ids"`
}

func (a *App) SaveGroup(id uint, in GroupInput, act Actor) (*model.SvnGroup, error) {
	if err := validName("分组", in.Name); err != nil {
		return nil, err
	}
	var g model.SvnGroup
	if id > 0 {
		if err := a.DB.First(&g, id).Error; err != nil {
			return nil, ErrNotFound
		}
	}
	var n int64
	a.DB.Model(&model.SvnGroup{}).Where("name = ? AND id <> ?", in.Name, id).Count(&n)
	if n > 0 {
		return nil, errors.New("分组名称已存在")
	}
	members := []model.SvnAccount{}
	if len(in.MemberIDs) > 0 {
		if err := a.DB.Where("id IN ?", in.MemberIDs).Find(&members).Error; err != nil {
			return nil, err
		}
	}
	g.Name, g.Description = in.Name, in.Description
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&g).Error; err != nil {
			return err
		}
		return tx.Model(&g).Association("Members").Replace(members)
	})
	if err != nil {
		return nil, err
	}
	action := "update"
	if id == 0 {
		action = "create"
	}
	a.Audit(act, "group", action, g.Name, fmt.Sprintf("成员数: %d", len(members)), true)
	return &g, a.SyncAccess()
}

func (a *App) DeleteGroup(id uint, act Actor) error {
	var g model.SvnGroup
	if err := a.DB.First(&g, id).Error; err != nil {
		return ErrNotFound
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&g).Association("Members").Clear(); err != nil {
			return err
		}
		tx.Where("subject_type = ? AND subject_id = ?", model.SubjectGroup, g.ID).Delete(&model.SvnRepoPermission{})
		return tx.Delete(&g).Error
	})
	if err != nil {
		return err
	}
	a.Audit(act, "group", "delete", g.Name, "", true)
	return a.SyncAccess()
}
