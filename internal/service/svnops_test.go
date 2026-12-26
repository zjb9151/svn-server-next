package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zjb9151/svn-server-next/internal/model"
)

func TestParseSvnserveClientOp(t *testing.T) {
	checkout, ok := parseSvnserveClientOp("11608 2026-12-26T11:16:45.292088Z 127.0.0.1 zjbin svn/123 checkout-or-export / r1")
	if !ok || checkout.Action != "checkout" || checkout.Actor != "zjbin" || checkout.Repo != "123" || checkout.Path != "/" || checkout.Revision != "1" {
		t.Fatalf("checkout = %+v, ok=%v", checkout, ok)
	}

	commit, ok := parseSvnserveClientOp("11608 2026-12-26T11:16:53.723706Z 127.0.0.1 zjbin svn/123 commit r2")
	if !ok || commit.Action != "commit" || commit.Repo != "123" || commit.Revision != "2" {
		t.Fatalf("commit = %+v, ok=%v", commit, ok)
	}
	if commit.Fingerprint != "commit:123:r2" {
		t.Fatalf("commit fingerprint = %q", commit.Fingerprint)
	}

	update, ok := parseSvnserveClientOp("11608 2026-12-26T11:16:54.908169Z 127.0.0.1 zjbin svn/123 update / r2")
	if !ok || update.Action != "update" || update.Revision != "2" {
		t.Fatalf("update = %+v, ok=%v", update, ok)
	}

	if _, ok := parseSvnserveClientOp("11608 2026-12-26T11:16:45.248111Z 127.0.0.1 zjbin svn/123 get-latest-rev"); ok {
		t.Fatal("non client-op commands must be ignored")
	}
	if _, ok := parseSvnserveClientOp("27744 2026-12-22T17:57:14.708005Z 127.0.0.1 - - ERR - 0 210002 closed"); ok {
		t.Fatal("failed authentication line must be ignored")
	}
}

func TestParseApacheSVNActionLine(t *testing.T) {
	checkout, ok := parseApacheSVNActionLine(`[26/Dec/2026:19:22:06 +0800] zjbin 127.0.0.1 "/svn/123/!svn/me" "checkout-or-export / r2"`, "svn")
	if !ok || checkout.Action != "checkout" || checkout.Actor != "zjbin" || checkout.Repo != "123" || checkout.Path != "/" || checkout.Revision != "2" {
		t.Fatalf("checkout = %+v, ok=%v", checkout, ok)
	}

	legacy, ok := parseApacheSVNActionLine(`[26/Dec/2026:19:20:01 +0800] zjbin 127.0.0.1 "checkout or export of '/svn/123/trunk'"`, "svn")
	if !ok || legacy.Action != "checkout" || legacy.Repo != "123" || legacy.Path != "/trunk" {
		t.Fatalf("legacy checkout = %+v, ok=%v", legacy, ok)
	}

	commit, ok := parseApacheSVNActionLine(`[26/Dec/2026:19:21:00 +0800] zjbin 127.0.0.1 "/svn/123" "commit r6"`, "svn")
	if !ok || commit.Action != "commit" || commit.Repo != "123" || commit.Revision != "6" {
		t.Fatalf("commit = %+v, ok=%v", commit, ok)
	}

	committed, ok := parseApacheSVNActionLine(`[26/Dec/2026:19:21:00 +0800] zjbin 127.0.0.1 "committed r12"`, "svn")
	if ok {
		t.Fatalf("commit without repository must be ignored, got %+v", committed)
	}

	update, ok := parseApacheSVNActionLine(`[26/Dec/2026:19:22:00 +0800] zjbin 127.0.0.1 "/svn/123" "update / r2"`, "svn")
	if !ok || update.Action != "update" || update.Repo != "123" {
		t.Fatalf("update = %+v, ok=%v", update, ok)
	}

	if _, ok := parseApacheSVNActionLine(`[26/Dec/2026:19:22:00 +0800] - 127.0.0.1 "/svn/123" "checkout-or-export / r1"`, "svn"); ok {
		t.Fatal("anonymous action must be ignored")
	}
}

func TestScanSvnClientOpsRecordsCheckoutAndCommit(t *testing.T) {
	m := newLoginTestManager(t)
	logPath := filepath.Join(m.logDir(), svnserveAccessLogName)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "" +
		"1 2026-12-26T11:16:45.292088Z 127.0.0.1 zjbin svn/123 checkout-or-export / r1\n" +
		"1 2026-12-26T11:16:53.723706Z 127.0.0.1 zjbin svn/123 commit r2\n" +
		"1 2026-12-26T11:16:53.723706Z 127.0.0.1 zjbin svn/123 commit r2\n"
	if err := os.WriteFile(logPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m.ScanSvnClientOps()
	m.ScanSvnClientOps()

	var list []model.SysAuditLog
	if err := m.app.DB.Where("category = ?", "svn").Order("id").Find(&list).Error; err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("got %d svn audit rows, want 2: %+v", len(list), list)
	}
	if list[0].Action != "checkout" || list[0].Actor != "zjbin" || list[0].Target != "123 /" {
		t.Fatalf("checkout row = %+v", list[0])
	}
	if list[1].Action != "commit" || list[1].Target != "123 r2" {
		t.Fatalf("commit row = %+v", list[1])
	}
	want := time.Date(2026, 12, 26, 11, 16, 45, 292088000, time.UTC)
	if !list[0].CreatedAt.Equal(want) && !list[0].CreatedAt.Equal(want.Local()) {
		// Stored in local time; compare unix timestamps to avoid zone representation issues.
		if list[0].CreatedAt.UnixNano() != want.UnixNano() {
			t.Fatalf("created_at = %v, want %v", list[0].CreatedAt, want)
		}
	}
}
