package core

import (
	"time"

	"gorm.io/gorm"

	"github.com/zjb9151/svn-server-next/internal/model"
)

// AlertSummary is the count of alerts by state, used by the alert center header.
type AlertSummary struct {
	Total      int64 `json:"total"`
	Unresolved int64 `json:"unresolved"`
	Resolved   int64 `json:"resolved"`
	Unread     int64 `json:"unread"`
}

// ListAlerts returns alerts filtered by status (all|unresolved|resolved|unread|read),
// source, level and keyword. The result is ordered from newest to oldest.
func (a *App) ListAlerts(status, source, level, keyword string) ([]model.SysAlert, error) {
	q := a.DB.Model(&model.SysAlert{})
	switch status {
	case "all":
	case "resolved":
		q = q.Where("resolved = ?", true)
	case "unread":
		q = q.Where("is_read = ?", false)
	case "read":
		q = q.Where("is_read = ?", true)
	default: // unresolved
		q = q.Where("resolved = ?", false)
	}
	if source != "" {
		q = q.Where("source = ?", source)
	}
	if level != "" {
		q = q.Where("level = ?", level)
	}
	if keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("message LIKE ? OR source LIKE ?", like, like)
	}
	list := []model.SysAlert{}
	if err := q.Order("id desc").Limit(500).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// AlertSummary counts alerts by read/resolved state.
func (a *App) AlertSummary() (AlertSummary, error) {
	var s AlertSummary
	db := a.DB
	if err := db.Model(&model.SysAlert{}).Count(&s.Total).Error; err != nil {
		return s, err
	}
	if err := db.Model(&model.SysAlert{}).Where("resolved = ?", false).Count(&s.Unresolved).Error; err != nil {
		return s, err
	}
	if err := db.Model(&model.SysAlert{}).Where("resolved = ?", true).Count(&s.Resolved).Error; err != nil {
		return s, err
	}
	if err := db.Model(&model.SysAlert{}).Where("is_read = ?", false).Count(&s.Unread).Error; err != nil {
		return s, err
	}
	return s, nil
}

// GetAlert loads one alert by id.
func (a *App) GetAlert(id uint) (*model.SysAlert, error) {
	var alert model.SysAlert
	if err := a.DB.First(&alert, id).Error; err != nil {
		return nil, ErrNotFound
	}
	return &alert, nil
}

// MarkAlertRead marks a single alert as read. The action is idempotent.
func (a *App) MarkAlertRead(id uint, act Actor) (*model.SysAlert, error) {
	var alert model.SysAlert
	if err := a.DB.First(&alert, id).Error; err != nil {
		return nil, ErrNotFound
	}
	if !alert.Read {
		now := time.Now()
		if err := a.DB.Model(&alert).Updates(map[string]any{"is_read": true, "read_at": &now}).Error; err != nil {
			return nil, err
		}
		alert.Read = true
		alert.ReadAt = &now
		a.Audit(act, "system", "read-alert", alert.Source, alert.Message, true)
	}
	return &alert, nil
}

// MarkAlertResolved marks a single alert as handled. Reading is implied: an alert the
// operator explicitly resolved is also recorded as read.
func (a *App) MarkAlertResolved(id uint, act Actor) (*model.SysAlert, error) {
	var alert model.SysAlert
	if err := a.DB.First(&alert, id).Error; err != nil {
		return nil, ErrNotFound
	}
	if alert.Resolved {
		return &alert, nil
	}
	now := time.Now()
	updates := map[string]any{
		"resolved":    true,
		"resolved_at": &now,
		"resolved_by": act.Name,
	}
	if !alert.Read {
		updates["is_read"] = true
		updates["read_at"] = &now
		alert.Read = true
		alert.ReadAt = &now
	}
	if err := a.DB.Model(&alert).Updates(updates).Error; err != nil {
		return nil, err
	}
	alert.Resolved = true
	alert.ResolvedAt = &now
	alert.ResolvedBy = act.Name
	a.Audit(act, "system", "resolve-alert", alert.Source, alert.Message, true)
	return &alert, nil
}

// MarkAlertsRead marks the given alerts (or every unread alert when ids is empty) as read.
func (a *App) MarkAlertsRead(ids []uint, act Actor) (int64, error) {
	build := func() *gorm.DB {
		q := a.DB.Model(&model.SysAlert{}).Where("is_read = ?", false)
		if len(ids) > 0 {
			q = q.Where("id IN ?", ids)
		}
		return q
	}
	now := time.Now()
	res := build().Updates(map[string]any{"is_read": true, "read_at": &now})
	if res.Error != nil {
		return 0, res.Error
	}
	a.Audit(act, "system", "read-alerts", "", "", true)
	return res.RowsAffected, nil
}

// MarkAlertsResolved marks the given alerts (or every unresolved alert when ids is empty)
// as handled. Unread alerts are also marked read.
func (a *App) MarkAlertsResolved(ids []uint, act Actor) (int64, error) {
	build := func() *gorm.DB {
		q := a.DB.Model(&model.SysAlert{}).Where("resolved = ?", false)
		if len(ids) > 0 {
			q = q.Where("id IN ?", ids)
		}
		return q
	}
	now := time.Now()
	if err := build().Where("is_read = ?", false).Updates(map[string]any{"is_read": true, "read_at": &now}).Error; err != nil {
		return 0, err
	}
	res := build().Updates(map[string]any{
		"resolved":    true,
		"resolved_at": &now,
		"resolved_by": act.Name,
	})
	if res.Error != nil {
		return 0, res.Error
	}
	a.Audit(act, "system", "resolve-alerts", "", "", true)
	return res.RowsAffected, nil
}
