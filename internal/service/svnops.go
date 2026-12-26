package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/svn"
)

const apacheSVNActionLogName = "apache-svn-actions.log"

var apacheCommitRevRe = regexp.MustCompile(`(?i)\b(?:committed|commit)\s+r(\d+)\b`)

// svnOpScanner incrementally tails svnserve and Apache operational logs.
type svnOpScanner struct {
	mu         sync.Mutex
	files      map[string]*loginLogTail
	backfilled bool
}

type svnClientOp struct {
	Actor       string
	Action      string // checkout | update | commit
	Repo        string
	Path        string
	Revision    string
	IP          string
	Protocol    string
	Detail      string
	At          time.Time
	Fingerprint string
}

// ScanSvnClientOps imports recent SVN checkout, update and commit operations
// from protocol logs so the dashboard and audit page can show client activity.
func (m *Manager) ScanSvnClientOps() {
	if m == nil || m.app == nil {
		return
	}
	m.svnOps.mu.Lock()
	defer m.svnOps.mu.Unlock()
	if m.svnOps.files == nil {
		m.svnOps.files = map[string]*loginLogTail{}
	}
	logs := m.logDir()
	prefix := strings.Trim(m.app.Cfg.Get().AccessPathPrefix(), "/")
	m.scanSvnOpFile(filepath.Join(logs, svnserveAccessLogName), parseSvnserveClientOp)
	m.scanSvnOpFile(filepath.Join(logs, apacheSVNActionLogName), func(line string) (svnClientOp, bool) {
		return parseApacheSVNActionLine(line, prefix)
	})
	if !m.svnOps.backfilled {
		m.backfillRecentCommits()
		m.svnOps.backfilled = true
	}
}

func (m *Manager) scanSvnOpFile(path string, parse func(string) (svnClientOp, bool)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	tail := m.svnOps.files[path]
	if tail == nil {
		tail = &loginLogTail{}
		m.svnOps.files[path] = tail
	}
	size := st.Size()
	if size < tail.offset {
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
		if op, ok := parse(line); ok {
			m.recordSvnClientOp(op)
		}
	}
}

func (m *Manager) recordSvnClientOp(op svnClientOp) {
	if op.Fingerprint == "" || op.Actor == "" || op.Action == "" {
		return
	}
	fp := op.Fingerprint
	rec := model.SysAuditLog{
		Actor:       op.Actor,
		ActorType:   "svn",
		Category:    "svn",
		Action:      op.Action,
		Target:      svnOpTarget(op),
		Detail:      svnOpDetail(op),
		IP:          op.IP,
		Success:     true,
		CreatedAt:   op.At.In(time.Local),
		Fingerprint: &fp,
	}
	if err := m.app.DB.Create(&rec).Error; err != nil {
		return
	}
}

func svnOpTarget(op svnClientOp) string {
	target := op.Repo
	if op.Action == "commit" && op.Revision != "" {
		if target == "" {
			return "r" + op.Revision
		}
		return target + " r" + op.Revision
	}
	if op.Path != "" && op.Path != "/" {
		if target == "" {
			return op.Path
		}
		return target + " " + op.Path
	}
	if target == "" {
		return op.Path
	}
	if op.Path == "/" {
		return target + " /"
	}
	return target
}

func svnOpDetail(op svnClientOp) string {
	if op.Detail != "" {
		return op.Detail
	}
	parts := make([]string, 0, 3)
	if op.Protocol != "" {
		parts = append(parts, op.Protocol)
	}
	switch op.Action {
	case "checkout":
		parts = append(parts, "检出")
	case "update":
		parts = append(parts, "更新")
	case "commit":
		parts = append(parts, "提交")
	}
	if op.Revision != "" {
		parts = append(parts, "r"+op.Revision)
	}
	return strings.Join(parts, " ")
}

func (m *Manager) backfillRecentCommits() {
	var repos []model.SvnRepo
	if err := m.app.DB.Find(&repos).Error; err != nil {
		return
	}
	for _, r := range repos {
		entries, err := m.app.SVN.Log(r.Path, svn.LogQuery{Limit: 20})
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Revision <= 0 {
				continue
			}
			at, err := time.Parse(time.RFC3339Nano, e.Date)
			if err != nil {
				at, err = time.Parse(time.RFC3339, e.Date)
			}
			if err != nil {
				at = time.Now()
			}
			author := e.Author
			if author == "" {
				author = "-"
			}
			rev := fmt.Sprintf("%d", e.Revision)
			m.recordSvnClientOp(svnClientOp{
				Actor:       author,
				Action:      "commit",
				Repo:        r.Name,
				Revision:    rev,
				Detail:      strings.TrimSpace(e.Msg),
				At:          at,
				Fingerprint: commitFingerprint(r.Name, rev),
			})
		}
	}
}

func commitFingerprint(repo, rev string) string {
	return "commit:" + repo + ":r" + rev
}

func shortRepoName(repo string) string {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" || repo == "-" {
		return ""
	}
	if i := strings.LastIndexByte(repo, '/'); i >= 0 {
		return repo[i+1:]
	}
	return repo
}

func revNumber(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "r")
	v = strings.TrimPrefix(v, "R")
	if v == "" {
		return ""
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return v
}

// parseSvnserveClientOp extracts checkout, update and commit operations from a
// svnserve --log-file line:
// <pid> <RFC3339 timestamp> <ip> <user> <repo> checkout-or-export / r1
// <pid> <RFC3339 timestamp> <ip> <user> <repo> update / r2
// <pid> <RFC3339 timestamp> <ip> <user> <repo> commit r2
func parseSvnserveClientOp(line string) (svnClientOp, bool) {
	fields := strings.Fields(line)
	if len(fields) < 6 {
		return svnClientOp{}, false
	}
	user, repo := fields[3], shortRepoName(fields[4])
	if user == "-" || user == "" || repo == "" {
		return svnClientOp{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, fields[1])
	if err != nil {
		return svnClientOp{}, false
	}
	op := svnClientOp{
		Actor:    user,
		Repo:     repo,
		IP:       fields[2],
		Protocol: "svn",
		At:       at,
	}
	switch fields[5] {
	case "checkout-or-export":
		op.Action = "checkout"
		if len(fields) > 6 {
			op.Path = fields[6]
		}
		if len(fields) > 7 {
			op.Revision = revNumber(fields[7])
		}
		op.Fingerprint = fmt.Sprintf("checkout:svn:%s:%s:%s:%s:%s", at.UTC().Format(time.RFC3339Nano), user, repo, op.Path, op.Revision)
	case "update":
		op.Action = "update"
		if len(fields) > 6 {
			op.Path = fields[6]
		}
		if len(fields) > 7 {
			op.Revision = revNumber(fields[7])
		}
		op.Fingerprint = fmt.Sprintf("update:svn:%s:%s:%s:%s:%s", at.UTC().Format(time.RFC3339Nano), user, repo, op.Path, op.Revision)
	case "commit":
		op.Action = "commit"
		if len(fields) > 6 {
			op.Revision = revNumber(fields[6])
		}
		if op.Revision == "" && len(fields) > 7 {
			op.Revision = revNumber(fields[7])
		}
		if op.Revision == "" {
			return svnClientOp{}, false
		}
		op.Fingerprint = commitFingerprint(repo, op.Revision)
	default:
		return svnClientOp{}, false
	}
	return op, true
}

var apacheSVNActionLineRe = regexp.MustCompile(`^\[([^\]]+)\] (\S+) (\S+) "([^"]*)"(?: "([^"]*)")?$`)

// parseApacheSVNActionLine parses a CustomLog line written with SVN-ACTION:
// [time] user ip "/svn/repo" "checkout-or-export / r1"
// The request URI is required because SVN-ACTION paths are repository-relative.
func parseApacheSVNActionLine(line, locationPrefix string) (svnClientOp, bool) {
	m := apacheSVNActionLineRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return svnClientOp{}, false
	}
	at, err := time.Parse("02/Jan/2006:15:04:05 -0700", m[1])
	if err != nil {
		return svnClientOp{}, false
	}
	user, ip, uri, actionText := m[2], m[3], m[4], m[5]
	if actionText == "" {
		// Backward-compatible form without the request URI.
		actionText, uri = uri, ""
	}
	if user == "-" || user == "" || actionText == "" || actionText == "-" {
		return svnClientOp{}, false
	}
	op := svnClientOp{Actor: user, IP: ip, Protocol: "http", At: at}
	lower := strings.ToLower(actionText)
	switch {
	case strings.Contains(lower, "checkout"):
		op.Action = "checkout"
		op.Path, op.Repo, op.Revision = parseApacheActionPath(actionText, locationPrefix)
	case strings.HasPrefix(lower, "update ") || strings.Contains(lower, "update of"):
		op.Action = "update"
		op.Path, op.Repo, op.Revision = parseApacheActionPath(actionText, locationPrefix)
	case strings.Contains(lower, "commit"):
		op.Action = "commit"
		op.Path, op.Repo, op.Revision = parseApacheActionPath(actionText, locationPrefix)
		if op.Revision == "" {
			if hit := apacheCommitRevRe.FindStringSubmatch(actionText); len(hit) == 2 {
				op.Revision = hit[1]
			}
		}
	default:
		return svnClientOp{}, false
	}
	if uri != "" {
		uriRepo, _ := splitRepoPath(uri, locationPrefix)
		if op.Repo == "" {
			op.Repo = uriRepo
		}
	}
	if op.Repo == "" {
		return svnClientOp{}, false
	}
	if op.Action == "commit" {
		if op.Revision == "" {
			return svnClientOp{}, false
		}
		op.Fingerprint = commitFingerprint(op.Repo, op.Revision)
		return op, true
	}
	op.Fingerprint = fmt.Sprintf("%s:http:%s:%s:%s:%s:%s", op.Action, at.UTC().Format(time.RFC3339Nano), user, op.Repo, op.Path, op.Revision)
	return op, true
}

func parseApacheActionPath(action, locationPrefix string) (path, repo, rev string) {
	fields := strings.Fields(strings.ReplaceAll(action, "'", " "))
	best := ""
	for _, f := range fields {
		if strings.HasPrefix(f, "/") && len(f) >= len(best) {
			best = f
		}
		if n := revNumber(f); n != "" {
			rev = n
		}
	}
	repo, path = splitRepoPath(best, locationPrefix)
	if path == "" {
		path = "/"
	}
	return path, repo, rev
}

func splitRepoPath(raw, locationPrefix string) (repo, path string) {
	p := strings.Trim(strings.TrimSpace(raw), "/")
	prefix := strings.Trim(locationPrefix, "/")
	if prefix != "" {
		if p == prefix {
			return "", "/"
		}
		if strings.HasPrefix(p, prefix+"/") {
			p = strings.TrimPrefix(p, prefix+"/")
		}
	}
	if p == "" {
		return "", "/"
	}
	name, rest, ok := strings.Cut(p, "/")
	if !ok || rest == "" {
		return name, "/"
	}
	return name, "/" + rest
}
