package core

import (
	"testing"

	"github.com/zjb9151/svn-server-next/internal/model"
)

func TestAlertReadAndResolveFlow(t *testing.T) {
	app := newTestApp(t, t.TempDir())

	// Deduplication: the same unresolved source+message is stored once.
	app.Alert("error", "svnserve", "svnserve 端口 3690 已被其它程序占用")
	app.Alert("error", "svnserve", "svnserve 端口 3690 已被其它程序占用")
	app.Alert("warning", "apache", "Apache 配置校验失败")

	list, err := app.ListAlerts("unresolved", "", "", "")
	if err != nil {
		t.Fatalf("ListAlerts: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("unresolved alerts = %d, want 2", len(list))
	}
	for _, a := range list {
		if a.Read || a.Resolved {
			t.Fatalf("new alert %+v must start unread and unresolved", a)
		}
	}
	sum, err := app.AlertSummary()
	if err != nil {
		t.Fatalf("AlertSummary: %v", err)
	}
	if sum.Total != 2 || sum.Unresolved != 2 || sum.Unread != 2 || sum.Resolved != 0 {
		t.Fatalf("summary = %+v, want total=2 unresolved=2 unread=2 resolved=0", sum)
	}

	// Mark one alert read; an unread list must then skip it.
	act := Actor{Name: "admin", Type: "admin", IP: "127.0.0.1"}
	updated, err := app.MarkAlertRead(list[0].ID, act)
	if err != nil {
		t.Fatalf("MarkAlertRead: %v", err)
	}
	if !updated.Read || updated.ReadAt == nil {
		t.Fatalf("alert after MarkAlertRead = %+v, want read with read_at", updated)
	}
	if updated.Resolved {
		t.Fatalf("MarkAlertRead must not resolve the alert")
	}
	unread, _ := app.ListAlerts("unread", "", "", "")
	if len(unread) != 1 || unread[0].ID != list[1].ID {
		t.Fatalf("unread list = %+v, want only the second alert", unread)
	}

	// Resolving an unread alert implies read, records handler and timestamp.
	resolved, err := app.MarkAlertResolved(list[1].ID, act)
	if err != nil {
		t.Fatalf("MarkAlertResolved: %v", err)
	}
	if !resolved.Resolved || resolved.ResolvedAt == nil || resolved.ResolvedBy != "admin" {
		t.Fatalf("alert after MarkAlertResolved = %+v, want resolved metadata", resolved)
	}
	if !resolved.Read || resolved.ReadAt == nil {
		t.Fatalf("resolved alert must also be marked read: %+v", resolved)
	}
	sum, _ = app.AlertSummary()
	if sum.Unresolved != 1 || sum.Unread != 0 || sum.Resolved != 1 {
		t.Fatalf("summary after actions = %+v, want unresolved=1 unread=0 resolved=1", sum)
	}
	done, _ := app.ListAlerts("resolved", "", "", "")
	if len(done) != 1 || done[0].ID != list[1].ID {
		t.Fatalf("resolved list = %+v, want only the resolved alert", done)
	}

	// Source / keyword filters.
	bySource, _ := app.ListAlerts("all", "apache", "", "")
	if len(bySource) != 1 || bySource[0].Source != "apache" {
		t.Fatalf("source filter = %+v, want the apache alert", bySource)
	}
	byKeyword, _ := app.ListAlerts("all", "", "", "apache")
	if len(byKeyword) != 1 || byKeyword[0].Source != "apache" {
		t.Fatalf("keyword filter = %+v, want the apache alert", byKeyword)
	}
}

func TestBulkAlertActions(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	for _, msg := range []string{"a", "b", "c"} {
		app.Alert("warning", "cert", msg)
	}
	act := Actor{Name: "admin", Type: "admin"}

	// Empty ids marks every unread alert as read.
	n, err := app.MarkAlertsRead(nil, act)
	if err != nil {
		t.Fatalf("MarkAlertsRead: %v", err)
	}
	if n != 3 {
		t.Fatalf("MarkAlertsRead updated %d, want 3", n)
	}
	var unreadCount int64
	app.DB.Model(&model.SysAlert{}).Where("is_read = ?", false).Count(&unreadCount)
	if unreadCount != 0 {
		t.Fatalf("unread after bulk read = %d, want 0", unreadCount)
	}

	// Selective resolve only affects the given ids.
	list, _ := app.ListAlerts("unresolved", "", "", "")
	if len(list) != 3 {
		t.Fatalf("unresolved = %d, want 3", len(list))
	}
	n, err = app.MarkAlertsResolved([]uint{list[0].ID, list[1].ID}, act)
	if err != nil {
		t.Fatalf("MarkAlertsResolved: %v", err)
	}
	if n != 2 {
		t.Fatalf("MarkAlertsResolved updated %d, want 2", n)
	}
	sum, _ := app.AlertSummary()
	if sum.Unresolved != 1 || sum.Resolved != 2 {
		t.Fatalf("summary after selective resolve = %+v, want unresolved=1 resolved=2", sum)
	}

	// Passing arbitrary ids must not touch already resolved alerts or unknown ids.
	n, err = app.MarkAlertsResolved([]uint{list[0].ID, 9999}, act)
	if err != nil {
		t.Fatalf("MarkAlertsResolved (already resolved): %v", err)
	}
	if n != 0 {
		t.Fatalf("MarkAlertsResolved on already resolved alert updated %d, want 0", n)
	}

	// Bulk resolve with empty ids resolves all remaining alerts.
	n, _ = app.MarkAlertsResolved(nil, act)
	if n != 1 {
		t.Fatalf("MarkAlertsResolved(nil) updated %d, want 1", n)
	}
	sum, _ = app.AlertSummary()
	if sum.Unresolved != 0 || sum.Resolved != 3 {
		t.Fatalf("summary after resolve all = %+v, want unresolved=0 resolved=3", sum)
	}
}

func TestResolveAlertsRecordsSystemHandler(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	app.Alert("error", "apache", "配置校验失败")
	app.ResolveAlerts("apache")

	list, _ := app.ListAlerts("resolved", "apache", "", "")
	if len(list) != 1 {
		t.Fatalf("resolved apache alerts = %d, want 1", len(list))
	}
	if list[0].ResolvedBy != "system" || list[0].ResolvedAt == nil {
		t.Fatalf("auto-resolved alert = %+v, want system handler with timestamp", list[0])
	}

	// After the condition clears, a new occurrence of the same message creates a fresh alert.
	app.Alert("error", "apache", "配置校验失败")
	sum, _ := app.AlertSummary()
	if sum.Unresolved != 1 || sum.Resolved != 1 {
		t.Fatalf("summary after reoccurrence = %+v, want unresolved=1 resolved=1", sum)
	}
}
