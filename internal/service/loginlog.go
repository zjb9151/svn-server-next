package service

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zjb9151/svn-server-next/internal/model"
)

const (
	svnserveAccessLogName = "svnserve-access.log"
	apacheAccessLogName   = "apache-access.log"
	// maxLoginLogRead caps how much of a log file is parsed in one scan so a long-lived
	// access log cannot stall requests or use unbounded memory.
	maxLoginLogRead = 4 << 20
)

// loginLogScanner incrementally tails the svnserve and Apache access logs to derive
// each SVN account's most recent successful authentication time.
type loginLogScanner struct {
	mu    sync.Mutex
	files map[string]*loginLogTail
}

type loginLogTail struct {
	offset  int64
	pending string
}

// ScanLoginLogs parses new access-log entries and stores the latest successful login
// time of every matched SVN account in svn_account.last_login_at.
func (m *Manager) ScanLoginLogs() {
	if m == nil || m.app == nil {
		return
	}
	m.loginLogs.mu.Lock()
	defer m.loginLogs.mu.Unlock()
	if m.loginLogs.files == nil {
		m.loginLogs.files = map[string]*loginLogTail{}
	}
	latest := map[string]time.Time{}
	logs := m.logDir()
	m.scanLoginFile(filepath.Join(logs, svnserveAccessLogName), parseSvnserveLoginLine, latest)
	loc := strings.TrimRight(m.app.Cfg.Get().Apache.LocationPath, "/")
	m.scanLoginFile(filepath.Join(logs, apacheAccessLogName), func(line string) (string, time.Time, bool) {
		return parseApacheLoginLine(line, loc)
	}, latest)
	m.recordLastLogins(latest)
}

func (m *Manager) scanLoginFile(path string, parse func(string) (string, time.Time, bool), latest map[string]time.Time) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	tail := m.loginLogs.files[path]
	if tail == nil {
		tail = &loginLogTail{}
		m.loginLogs.files[path] = tail
	}
	size := st.Size()
	if size < tail.offset { // truncated or rotated
		tail.offset, tail.pending = 0, ""
	}
	discardFirst := false
	if size-tail.offset > maxLoginLogRead {
		tail.offset, tail.pending = size-maxLoginLogRead, ""
		discardFirst = true
	}
	if size == tail.offset {
		return
	}
	if _, err := f.Seek(tail.offset, io.SeekStart); err != nil {
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, size-tail.offset))
	if err != nil {
		return
	}
	tail.offset += int64(len(data))
	buf := tail.pending + string(data)
	tail.pending = ""
	if discardFirst {
		i := strings.IndexByte(buf, '\n')
		if i < 0 {
			return
		}
		buf = buf[i+1:]
	}
	i := strings.LastIndexByte(buf, '\n')
	if i < 0 {
		tail.pending = buf
		return
	}
	tail.pending = buf[i+1:]
	for _, line := range strings.Split(buf[:i], "\n") {
		line = strings.TrimRight(line, "\r")
		if user, at, ok := parse(line); ok {
			if prev, exists := latest[user]; !exists || at.After(prev) {
				latest[user] = at
			}
		}
	}
}

func (m *Manager) recordLastLogins(latest map[string]time.Time) {
	if len(latest) == 0 {
		return
	}
	db := m.app.DB
	for user, at := range latest {
		at = at.In(time.Local)
		var acc model.SvnAccount
		if err := db.Select("id", "last_login_at").Where("username = ?", user).First(&acc).Error; err != nil {
			continue
		}
		if acc.LastLoginAt != nil && !at.After(*acc.LastLoginAt) {
			continue
		}
		db.Model(&model.SvnAccount{}).Where("id = ?", acc.ID).Update("last_login_at", &at)
	}
}

// parseSvnserveLoginLine parses a svnserve --log-file line:
// <pid> <RFC3339 timestamp> <ip> <user> <repo> <command> ...
// Failed authentications carry "-" in the user/repo columns and are ignored.
func parseSvnserveLoginLine(line string) (string, time.Time, bool) {
	fields := strings.Fields(line)
	if len(fields) < 6 {
		return "", time.Time{}, false
	}
	if fields[3] == "-" || fields[4] == "-" {
		return "", time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, fields[1])
	if err != nil {
		return "", time.Time{}, false
	}
	return fields[3], at, true
}

// parseApacheLoginLine parses an Apache "common" access-log line:
// %h %l %u %t "%r" %>s %b
// Only authenticated requests under the configured SVN location are counted.
func parseApacheLoginLine(line, locationPrefix string) (string, time.Time, bool) {
	lb := strings.IndexByte(line, '[')
	rb := strings.IndexByte(line, ']')
	if lb <= 0 || rb <= lb {
		return "", time.Time{}, false
	}
	head := strings.Fields(line[:lb])
	if len(head) < 3 || head[2] == "-" || head[2] == "" {
		return "", time.Time{}, false
	}
	at, err := time.Parse("02/Jan/2006:15:04:05 -0700", line[lb+1:rb])
	if err != nil {
		return "", time.Time{}, false
	}
	rest := strings.TrimSpace(line[rb+1:])
	if !strings.HasPrefix(rest, `"`) {
		return "", time.Time{}, false
	}
	end := strings.Index(rest[1:], `"`)
	if end < 0 {
		return "", time.Time{}, false
	}
	request := rest[1 : 1+end]
	after := strings.Fields(rest[1+end+1:])
	if len(after) == 0 || after[0] == "401" {
		return "", time.Time{}, false
	}
	parts := strings.Fields(request)
	if len(parts) < 2 {
		return "", time.Time{}, false
	}
	target := parts[1]
	if i := strings.IndexByte(target, '?'); i >= 0 {
		target = target[:i]
	}
	if locationPrefix != "" && target != locationPrefix && !strings.HasPrefix(target, locationPrefix+"/") {
		return "", time.Time{}, false
	}
	return head[2], at, true
}
