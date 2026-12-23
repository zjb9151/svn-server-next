package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zjb9151/svn-server-next/internal/config"
	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/secret"
)

func TestParseSvnserveLoginLine(t *testing.T) {
	ok := "27744 2026-12-22T17:57:14.610572Z 127.0.0.1 alice repo open 2 cap=(edit-pipeline svndiff1) / SVN/1.15.0 -"
	user, at, got := parseSvnserveLoginLine(ok)
	if !got || user != "alice" {
		t.Fatalf("parseSvnserveLoginLine(ok) = %q, %v, %v", user, at, got)
	}
	want := time.Date(2026, 12, 22, 17, 57, 14, 610572000, time.UTC)
	if !at.Equal(want) {
		t.Fatalf("time = %v, want %v", at, want)
	}

	failed := "27744 2026-12-22T17:57:14.708005Z 127.0.0.1 - - ERR - 0 210002 Network connection closed unexpectedly"
	if _, _, got := parseSvnserveLoginLine(failed); got {
		t.Fatal("failed authentication line must be ignored")
	}
	if _, _, got := parseSvnserveLoginLine("garbage"); got {
		t.Fatal("malformed line must be ignored")
	}
}

func TestParseApacheLoginLine(t *testing.T) {
	ok := `192.168.50.50 - zjbin [19/Dec/2026:23:42:35 +0800] "GET /svn/123/ HTTP/1.1" 200 167`
	user, at, got := parseApacheLoginLine(ok, "/svn")
	if !got || user != "zjbin" {
		t.Fatalf("parseApacheLoginLine(ok) = %q, %v, %v", user, at, got)
	}
	if want := time.Date(2026, 12, 19, 23, 42, 35, 0, time.FixedZone("CST", 8*3600)); !at.Equal(want) {
		t.Fatalf("time = %v, want %v", at, want)
	}

	cases := map[string]string{
		"anonymous":    `192.168.50.50 - - [19/Dec/2026:23:42:35 +0800] "GET /svn/ HTTP/1.1" 200 167`,
		"unauthorized": `127.0.0.1 - zjbin [21/Dec/2026:15:35:41 +0800] "GET /svn/ HTTP/1.1" 401 421`,
		"other path":   `192.168.50.50 - zjbin [19/Dec/2026:23:42:35 +0800] "GET /favicon.ico HTTP/1.1" 403 239`,
		"garbage":      `not a log line`,
	}
	for name, line := range cases {
		if _, _, got := parseApacheLoginLine(line, "/svn"); got {
			t.Errorf("%s: line %q must be ignored", name, line)
		}
	}
}

func newLoginTestManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	store, err := config.Load(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(c *config.Config) { c.Storage.DataDir = dir }); err != nil {
		t.Fatal(err)
	}
	db, err := model.Open(store.Get().Database, true)
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	box, err := secret.Open(store.Get().Storage.SecretDir, true)
	if err != nil {
		t.Fatal(err)
	}
	return New(core.New(store, db, box, filepath.Join(dir, "svn-server-next")))
}

func TestScanLoginLogsIsIncremental(t *testing.T) {
	m := newLoginTestManager(t)
	if err := m.app.DB.Create(&model.SvnAccount{Username: "alice", PasswordHash: "x", PasswordEnc: "x", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(m.logDir(), svnserveAccessLogName)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	first := "1 2026-12-22T10:00:00Z 10.0.0.1 alice repo open 2 cap=() / SVN/1.15.0 -\n"
	if err := os.WriteFile(logPath, []byte(first), 0o644); err != nil {
		t.Fatal(err)
	}
	m.ScanLoginLogs()
	var acc model.SvnAccount
	if err := m.app.DB.Where("username = ?", "alice").First(&acc).Error; err != nil {
		t.Fatal(err)
	}
	if acc.LastLoginAt == nil {
		t.Fatal("first scan did not record last_login_at")
	}

	// Appending a partial line must not lose it when the remainder arrives later.
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("2 2026-12-22T12:00:00Z 10.0.0.1 alice repo op"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	m.ScanLoginLogs()
	f, err = os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("en\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	m.ScanLoginLogs()
	if err := m.app.DB.Where("username = ?", "alice").First(&acc).Error; err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if acc.LastLoginAt == nil || !acc.LastLoginAt.Equal(want) {
		t.Fatalf("last_login_at = %v, want %v", acc.LastLoginAt, want)
	}

	// A full line already seen in the same file must not move the timestamp backwards.
	if err := os.WriteFile(logPath, []byte(first), 0o644); err != nil {
		t.Fatal(err)
	}
	m.ScanLoginLogs()
	if err := m.app.DB.Where("username = ?", "alice").First(&acc).Error; err != nil {
		t.Fatal(err)
	}
	if acc.LastLoginAt == nil || !acc.LastLoginAt.Equal(want) {
		t.Fatalf("last_login_at rolled back to %v", acc.LastLoginAt)
	}
}

func TestScanLoginLogsApache(t *testing.T) {
	m := newLoginTestManager(t)
	if err := m.app.DB.Create(&model.SvnAccount{Username: "bob", PasswordHash: "x", PasswordEnc: "x", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(m.logDir(), apacheAccessLogName)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `192.168.50.50 - bob [19/Dec/2026:23:42:35 +0800] "PROPFIND /svn/demo HTTP/1.1" 207 500` + "\n"
	if err := os.WriteFile(logPath, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	m.ScanLoginLogs()
	var acc model.SvnAccount
	if err := m.app.DB.Where("username = ?", "bob").First(&acc).Error; err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 19, 23, 42, 35, 0, time.FixedZone("CST", 8*3600))
	if acc.LastLoginAt == nil || !acc.LastLoginAt.Equal(want) {
		t.Fatalf("last_login_at = %v, want %v", acc.LastLoginAt, want)
	}
}
