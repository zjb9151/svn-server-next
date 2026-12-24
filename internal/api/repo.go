package api

import (
	"bytes"
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/zjb9151/svn-server-next/internal/core"
	"github.com/zjb9151/svn-server-next/internal/model"
	"github.com/zjb9151/svn-server-next/internal/svn"
)

type repoView struct {
	model.SvnRepo
	Revision int64  `json:"revision"`
	UUID     string `json:"uuid,omitempty"`
	SvnURL   string `json:"svn_url"`
	HTTPURL  string `json:"http_url"`
	HTTPSURL string `json:"https_url"`
	Size     int64  `json:"size"`
	Error    string `json:"error,omitempty"`
}

func (s *Server) repoURLs(c *gin.Context, v *repoView) {
	cfg := s.app.Cfg.Get()
	// apache.server_name is the single "site domain" setting; fall back to the request
	// Host when it is still the placeholder "localhost".
	host := strings.TrimSpace(cfg.Apache.ServerName)
	if host == "" || strings.EqualFold(host, "localhost") {
		if h := c.Request.Host; h != "" {
			host = strings.Split(h, ":")[0]
		}
	}
	loc := strings.TrimRight(cfg.Apache.LocationPath, "/")
	if cfg.Svnserve.Enabled && v.SvnEnabled {
		port := ""
		if cfg.Svnserve.Port != 3690 {
			port = ":" + strconv.Itoa(cfg.Svnserve.Port)
		}
		v.SvnURL = fmt.Sprintf("svn://%s%s/%s", host, port, v.Name)
	}
	if cfg.Apache.HTTPEnabled && v.HTTPEnabled {
		port := ""
		if cfg.Apache.HTTPPort != 80 {
			port = ":" + strconv.Itoa(cfg.Apache.HTTPPort)
		}
		v.HTTPURL = fmt.Sprintf("http://%s%s%s/%s", host, port, loc, v.Name)
	}
	if cfg.Apache.HTTPSEnabled && v.HTTPEnabled {
		port := ""
		if cfg.Apache.HTTPSPort != 443 {
			port = ":" + strconv.Itoa(cfg.Apache.HTTPSPort)
		}
		v.HTTPSURL = fmt.Sprintf("https://%s%s%s/%s", host, port, loc, v.Name)
	}
}

func (s *Server) listRepos(c *gin.Context) {
	var repos []model.SvnRepo
	q := s.app.DB.Order("name")
	if kw := c.Query("keyword"); kw != "" {
		q = q.Where("name LIKE ? OR description LIKE ?", "%"+kw+"%", "%"+kw+"%")
	}
	q.Find(&repos)
	out := make([]repoView, 0, len(repos))
	for _, r := range repos {
		v := repoView{SvnRepo: r}
		if rev, err := s.app.SVN.Youngest(r.Path); err == nil {
			v.Revision = rev
		} else {
			v.Error = err.Error()
		}
		v.Size = dirSize(r.Path)
		s.repoURLs(c, &v)
		out = append(out, v)
	}
	ok(c, out)
}

func (s *Server) repo(c *gin.Context) (*model.SvnRepo, bool) {
	id, okk := idParam(c, "id")
	if !okk {
		return nil, false
	}
	r, err := s.app.GetRepo(id)
	if err != nil {
		failErr(c, err)
		return nil, false
	}
	return r, true
}

// totalReposSize returns the combined on-disk size of all registered repositories.
// Walking every repository can be slow on large deployments, so the result is cached briefly.
const repoSizeTTL = 60 * time.Second

func (s *Server) totalReposSize() int64 {
	s.repoSizeMu.Lock()
	defer s.repoSizeMu.Unlock()
	if !s.repoSizeAt.IsZero() && time.Since(s.repoSizeAt) < repoSizeTTL {
		return s.repoSizeTotal
	}
	var repos []model.SvnRepo
	s.app.DB.Select("path").Find(&repos)
	var total int64
	for _, r := range repos {
		if r.Path == "" {
			continue
		}
		total += dirSize(r.Path)
	}
	s.repoSizeTotal, s.repoSizeAt = total, time.Now()
	return total
}

// dirSize returns the total size of regular files under dir (best effort).
func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func (s *Server) getRepo(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	v := repoView{SvnRepo: *r}
	if rev, err := s.app.SVN.Youngest(r.Path); err == nil {
		v.Revision = rev
	} else {
		v.Error = err.Error()
	}
	v.UUID, _ = s.app.SVN.UUID(r.Path)
	v.Size = dirSize(r.Path)
	s.repoURLs(c, &v)
	ok(c, v)
}

func (s *Server) createRepo(c *gin.Context) {
	var in core.RepoInput
	if !bind(c, &in) {
		return
	}
	r, err := s.app.CreateRepo(in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, r)
}

func (s *Server) importRepos(c *gin.Context) {
	names, err := s.app.ImportRepos(actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, names)
}

func (s *Server) scanRepos(c *gin.Context) {
	var in struct {
		Dir string `json:"dir"`
	}
	if !bind(c, &in) {
		return
	}
	result, err := s.app.ScanRepos(in.Dir, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, result)
}

func (s *Server) importReposDetailed(c *gin.Context) {
	var in struct {
		Dir string `json:"dir"`
	}
	if !bind(c, &in) {
		return
	}
	result, err := s.app.ImportReposDetailed(in.Dir, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, result)
}

func (s *Server) updateRepo(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in core.RepoUpdate
	if !bind(c, &in) {
		return
	}
	r, err := s.app.UpdateRepo(id, in, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, r)
}

func (s *Server) renameRepo(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in struct {
		Name string `json:"name" binding:"required"`
	}
	if !bind(c, &in) {
		return
	}
	r, err := s.app.RenameRepo(id, in.Name, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, r)
}

func (s *Server) deleteRepo(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	var in struct {
		Confirm       string `json:"confirm"`
		Permanent     bool   `json:"permanent"`
		DeleteBackups bool   `json:"delete_backups"`
	}
	if !bind(c, &in) {
		return
	}
	r, err := s.app.GetRepo(id)
	if err != nil {
		failErr(c, err)
		return
	}
	if in.Confirm != r.Name {
		fail(c, http.StatusBadRequest, "请输入仓库名称确认删除")
		return
	}
	if err := s.app.DeleteRepo(id, in.Permanent, in.DeleteBackups, actor(c)); err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

// Browsing ------------------------------------------------------------------

func cleanQueryPath(c *gin.Context) (string, bool) {
	p, err := svn.CleanPath(c.DefaultQuery("path", "/"))
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return "", false
	}
	return p, true
}

func (s *Server) repoTree(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	p, okk := cleanQueryPath(c)
	if !okk {
		return
	}
	entries, err := s.app.SVN.List(r.Path, p, c.Query("rev"))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, entries)
}

const maxPreview = 1 << 20 // 1 MiB

func isText(b []byte) bool {
	if bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	return utf8.Valid(b) || len(b) == 0
}

func (s *Server) repoFile(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	p, okk := cleanQueryPath(c)
	if !okk {
		return
	}
	rev := c.Query("rev")
	size, err := s.app.SVN.FileSize(r.Path, p, rev)
	if err != nil {
		failErr(c, err)
		return
	}
	res := gin.H{"path": p, "size": size, "name": path.Base(p)}
	if size > maxPreview {
		res["too_large"] = true
		ok(c, res)
		return
	}
	var buf bytes.Buffer
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()
	if err := s.app.SVN.Cat(ctx, r.Path, p, rev, &buf); err != nil {
		failErr(c, err)
		return
	}
	if !isText(buf.Bytes()) {
		res["binary"] = true
		ok(c, res)
		return
	}
	res["content"] = buf.String()
	ok(c, res)
}

func (s *Server) repoDownload(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	p, okk := cleanQueryPath(c)
	if !okk {
		return
	}
	rev := c.Query("rev")
	size, err := s.app.SVN.FileSize(r.Path, p, rev)
	if err != nil {
		failErr(c, err)
		return
	}
	name := path.Base(p)
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = "application/octet-stream"
	}
	c.Header("Content-Type", ct)
	c.Header("Content-Length", strconv.FormatInt(size, 10))
	c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	_ = s.app.SVN.Cat(c.Request.Context(), r.Path, p, rev, c.Writer)
}

func (s *Server) repoLog(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if limit <= 0 || limit > 1000 {
		limit = 50
	}
	q := svn.LogQuery{Top: c.Query("top"), Limit: limit, Search: c.Query("search"), Verbose: true}
	// time filter: from/to as yyyy-mm-dd, converted to {date} revisions
	if to := c.Query("to"); to != "" {
		if t, err := time.Parse("2006-01-02", to); err == nil {
			q.Top = "{" + t.AddDate(0, 0, 1).Format("2006-01-02") + "}"
		}
	}
	if from := c.Query("from"); from != "" {
		if _, err := time.Parse("2006-01-02", from); err == nil {
			q.Bottom = "{" + from + "}"
		}
	}
	if a := c.Query("author"); a != "" && q.Search == "" {
		q.Search = a
	}
	entries, err := s.app.SVN.Log(r.Path, q)
	if err != nil {
		failErr(c, err)
		return
	}
	// "{date}" ranges include the revision before the date; drop entries outside the window
	if from := c.Query("from"); from != "" {
		filtered := entries[:0]
		for _, e := range entries {
			if e.Date >= from {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	if a := c.Query("author"); a != "" {
		filtered := entries[:0]
		for _, e := range entries {
			if e.Author == a {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	ok(c, entries)
}

func (s *Server) repoRevision(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	rev, err := strconv.ParseInt(c.Param("rev"), 10, 64)
	if err != nil || rev < 1 {
		fail(c, http.StatusBadRequest, "版本号无效")
		return
	}
	entries, err := s.app.SVN.Log(r.Path, svn.LogQuery{Top: strconv.FormatInt(rev, 10), Bottom: strconv.FormatInt(rev, 10), Verbose: true})
	if err != nil || len(entries) == 0 {
		fail(c, http.StatusNotFound, "版本不存在")
		return
	}
	diff, truncated, _ := s.app.SVN.Diff(r.Path, rev, 512*1024)
	ok(c, gin.H{"log": entries[0], "diff": diff, "diff_truncated": truncated})
}

// repoHeatmap aggregates commits per day for the last N days (default 365).
// days=0 (or days=all) aggregates the entire history of the repository.
func (s *Server) repoHeatmap(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	now := time.Now()
	rawDays := c.DefaultQuery("days", "365")
	all := rawDays == "all"
	days, convErr := strconv.Atoi(rawDays)
	if convErr == nil && days == 0 {
		all = true
	}
	if !all && (convErr != nil || days < 0 || days > 3650) {
		days = 365
	}
	var from time.Time
	q := svn.LogQuery{Quiet: true}
	if !all {
		from = now.AddDate(0, 0, -days)
		q.Bottom = "{" + from.Format("2006-01-02") + "}"
	}
	entries, err := s.app.SVN.Log(r.Path, q)
	if err != nil {
		failErr(c, err)
		return
	}
	perDay := map[string]int{}
	authors := map[string]int{}
	hours := make([]int, 24)
	weekdays := make([]int, 7)
	total := 0
	var earliest time.Time
	author := c.Query("author")
	for _, e := range entries {
		t, err := time.Parse(time.RFC3339Nano, e.Date)
		if err != nil {
			continue
		}
		if !all && t.Before(from) {
			continue
		}
		authors[e.Author]++
		if author != "" && e.Author != author {
			continue
		}
		t = t.Local()
		perDay[t.Format("2006-01-02")]++
		hours[t.Hour()]++
		weekdays[int(t.Weekday())]++
		total++
		if all && (earliest.IsZero() || t.Before(earliest)) {
			earliest = t
		}
	}
	if all {
		if earliest.IsZero() {
			from = now
		} else {
			from = earliest
		}
	}
	ok(c, gin.H{"from": from.Format("2006-01-02"), "to": now.Format("2006-01-02"), "days": perDay,
		"authors": authors, "hours": hours, "weekdays": weekdays, "total": total})
}

// Locks ------------------------------------------------------------------------

func (s *Server) listLocks(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	locks, err := s.app.SVN.Locks(r.Path)
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, locks)
}

func (s *Server) lockPath(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	var in struct {
		Path    string `json:"path" binding:"required"`
		Owner   string `json:"owner"`
		Comment string `json:"comment"`
	}
	if !bind(c, &in) {
		return
	}
	p, err := svn.CleanPath(in.Path)
	if err != nil {
		failErr(c, err)
		return
	}
	owner := in.Owner
	if owner == "" {
		owner = actor(c).Name
	}
	if !core.NameRe.MatchString(owner) {
		fail(c, http.StatusBadRequest, "锁拥有者无效")
		return
	}
	err = s.app.SVN.LockPath(r.Path, p, owner, in.Comment)
	s.app.Audit(actor(c), "lock", "lock", r.Name+p, "owner="+owner, err == nil)
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, nil)
}

// unlockPath unlocks (with token check) or force-unlocks a path.
func (s *Server) unlockPath(c *gin.Context) {
	r, okk := s.repo(c)
	if !okk {
		return
	}
	var in struct {
		Paths []string `json:"paths" binding:"required"`
		Force bool     `json:"force"`
	}
	if !bind(c, &in) {
		return
	}
	locks, err := s.app.SVN.Locks(r.Path)
	if err != nil {
		failErr(c, err)
		return
	}
	byPath := map[string]svn.Lock{}
	for _, l := range locks {
		byPath[l.Path] = l
	}
	errs := []string{}
	for _, raw := range in.Paths {
		p, err := svn.CleanPath(raw)
		if err != nil {
			errs = append(errs, raw+": "+err.Error())
			continue
		}
		l, found := byPath[p]
		if !found {
			errs = append(errs, p+": 未加锁")
			continue
		}
		action := "unlock"
		if in.Force {
			action = "force-unlock"
			err = s.app.SVN.RemoveLock(r.Path, p)
		} else {
			err = s.app.SVN.UnlockPath(r.Path, p, l.Owner, l.Token)
		}
		s.app.Audit(actor(c), "lock", action, r.Name+p, "owner="+l.Owner, err == nil)
		if err != nil {
			errs = append(errs, p+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		fail(c, http.StatusBadRequest, strings.Join(errs, "；"))
		return
	}
	ok(c, nil)
}
