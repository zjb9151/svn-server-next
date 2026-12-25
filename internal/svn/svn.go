// Package svn wraps the official svnadmin/svnlook/svn command line tools.
// All repository operations go through these tools so the repository format stays native.
package svn

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	BinDir string
}

func (c *Client) Bin(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if c.BinDir == "" {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
		return name
	}
	return filepath.Join(c.BinDir, name)
}

func (c *Client) cmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Bin(name), args...)
	// Force UTF-8, non-interactive, and no user-level config influence.
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "LANG=C.UTF-8")
	return cmd
}

func (c *Client) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := c.cmd(ctx, name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("%s: %s", name, msg)
	}
	return stdout.Bytes(), nil
}

func ctxTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// Version returns the svnadmin version or an error when subversion is not installed.
func (c *Client) Version() (string, error) {
	ctx, cancel := ctxTimeout(10 * time.Second)
	defer cancel()
	out, err := c.run(ctx, "svnadmin", "--version", "--quiet")
	return strings.TrimSpace(string(out)), err
}

func (c *Client) Create(path string) error {
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	_, err := c.run(ctx, "svnadmin", "create", "--fs-type", "fsfs", path)
	return err
}

// Mkdirs creates top level directories in one revision through file:// access; the commit is attributed to user.
func (c *Client) Mkdirs(repo, user, msg string, dirs ...string) error {
	// The message goes through a UTF-8 file: some Windows builds decode argv with the ANSI code page.
	f, err := os.CreateTemp("", "svn-msg-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, _ = f.WriteString(msg)
	_ = f.Close()
	args := []string{"mkdir", "--non-interactive", "-F", f.Name(), "--encoding", "UTF-8", "--username", user}
	for _, d := range dirs {
		args = append(args, FileURL(repo)+"/"+url.PathEscape(d))
	}
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	_, err = c.run(ctx, "svn", args...)
	return err
}

func (c *Client) Youngest(repo string) (int64, error) {
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	out, err := c.run(ctx, "svnlook", "youngest", repo)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
}

func (c *Client) UUID(repo string) (string, error) {
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	out, err := c.run(ctx, "svnlook", "uuid", repo)
	return strings.TrimSpace(string(out)), err
}

// Author returns the author of a revision (rev) or transaction (txn).
func (c *Client) Author(repo, rev, txn string) string {
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	args := []string{"author", repo}
	if txn != "" {
		args = append(args, "-t", txn)
	} else {
		args = append(args, "-r", rev)
	}
	out, err := c.run(ctx, "svnlook", args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// FileURL converts a local repository directory to a file:// URL.
func FileURL(repo string) string {
	abs, err := filepath.Abs(repo)
	if err != nil {
		abs = repo
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

var ErrBadPath = errors.New("非法路径")

// CleanPath normalises an in-repository path to "/a/b" form and rejects traversal.
func CleanPath(p string) (string, error) {
	p = strings.ReplaceAll(p, "\\", "/")
	parts := []string{}
	for _, s := range strings.Split(p, "/") {
		switch s {
		case "", ".":
			continue
		case "..":
			return "", ErrBadPath
		}
		if strings.ContainsAny(s, "\x00\r\n") {
			return "", ErrBadPath
		}
		parts = append(parts, s)
	}
	return "/" + strings.Join(parts, "/"), nil
}

func itemURL(repo, path, rev string) string {
	u := FileURL(repo)
	for _, s := range strings.Split(strings.Trim(path, "/"), "/") {
		if s != "" {
			u += "/" + url.PathEscape(s)
		}
	}
	if rev == "" {
		rev = "HEAD"
	}
	// An explicit peg revision avoids misinterpreting '@' inside file names.
	return u + "@" + rev
}

var revRe = regexp.MustCompile(`^(HEAD|\d{1,12})$`)

func checkRev(rev string) (string, error) {
	if rev == "" {
		return "HEAD", nil
	}
	if !revRe.MatchString(rev) {
		return "", errors.New("版本号无效")
	}
	return rev, nil
}

type Commit struct {
	Revision int64  `xml:"revision,attr" json:"revision"`
	Author   string `xml:"author" json:"author"`
	Date     string `xml:"date" json:"date"`
}

type LockInfo struct {
	Token   string `xml:"token" json:"token"`
	Owner   string `xml:"owner" json:"owner"`
	Comment string `xml:"comment" json:"comment"`
	Created string `xml:"created" json:"created"`
}

type Entry struct {
	Kind   string    `xml:"kind,attr" json:"kind"`
	Name   string    `xml:"name" json:"name"`
	Size   int64     `xml:"size" json:"size"`
	Commit Commit    `xml:"commit" json:"commit"`
	Lock   *LockInfo `xml:"lock" json:"lock,omitempty"`
}

// List returns the direct children of a directory.
func (c *Client) List(repo, path, rev string) ([]Entry, error) {
	rev, err := checkRev(rev)
	if err != nil {
		return nil, err
	}
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	out, err := c.run(ctx, "svn", "list", "--xml", "--non-interactive", itemURL(repo, path, rev))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Lists []struct {
			Entries []Entry `xml:"entry"`
		} `xml:"list"`
	}
	if err := xml.Unmarshal(out, &doc); err != nil {
		return nil, err
	}
	if len(doc.Lists) == 0 || len(doc.Lists[0].Entries) == 0 {
		return []Entry{}, nil
	}
	return doc.Lists[0].Entries, nil
}

// FileSize uses the percent-encoded URL form so non-ASCII paths survive argv encoding on every platform.
func (c *Client) FileSize(repo, path, rev string) (int64, error) {
	rev, err := checkRev(rev)
	if err != nil {
		return 0, err
	}
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	out, err := c.run(ctx, "svn", "list", "--xml", "--non-interactive", itemURL(repo, path, rev))
	if err != nil {
		return 0, err
	}
	var doc struct {
		Entries []Entry `xml:"list>entry"`
	}
	if err := xml.Unmarshal(out, &doc); err != nil {
		return 0, err
	}
	if len(doc.Entries) != 1 || doc.Entries[0].Kind != "file" {
		return 0, errors.New("不是文件: " + path)
	}
	return doc.Entries[0].Size, nil
}

// Cat streams file content into w.
func (c *Client) Cat(ctx context.Context, repo, path, rev string, w io.Writer) error {
	rev, err := checkRev(rev)
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd := c.cmd(ctx, "svn", "cat", "--non-interactive", itemURL(repo, path, rev))
	cmd.Stdout = w
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("svn cat: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

type ChangedPath struct {
	Action   string `xml:"action,attr" json:"action"`
	Kind     string `xml:"kind,attr" json:"kind"`
	CopyFrom string `xml:"copyfrom-path,attr" json:"copy_from,omitempty"`
	CopyRev  string `xml:"copyfrom-rev,attr" json:"copy_rev,omitempty"`
	Path     string `xml:",chardata" json:"path"`
}

type LogEntry struct {
	Revision int64         `xml:"revision,attr" json:"revision"`
	Author   string        `xml:"author" json:"author"`
	Date     string        `xml:"date" json:"date"`
	Msg      string        `xml:"msg" json:"msg"`
	Paths    []ChangedPath `xml:"paths>path" json:"paths,omitempty"`
}

type LogQuery struct {
	Top     string // upper revision or {date}, default HEAD
	Bottom  string // lower revision or {date}, default 1
	Limit   int
	Search  string
	Verbose bool
	Quiet   bool
}

var dateRe = regexp.MustCompile(`^\{\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}:\d{2})?\}$`)

func checkRange(v, def string) (string, error) {
	if v == "" {
		return def, nil
	}
	if revRe.MatchString(v) || dateRe.MatchString(v) {
		return v, nil
	}
	return "", errors.New("版本范围无效")
}

func (c *Client) Log(repo string, q LogQuery) ([]LogEntry, error) {
	top, err := checkRange(q.Top, "HEAD")
	if err != nil {
		return nil, err
	}
	bottom, err := checkRange(q.Bottom, "1")
	if err != nil {
		return nil, err
	}
	yr, err := c.Youngest(repo)
	if err != nil {
		return nil, err
	}
	if yr == 0 {
		return []LogEntry{}, nil
	}
	args := []string{"log", "--xml", "--non-interactive", "-r", top + ":" + bottom}
	if q.Limit > 0 {
		args = append(args, "-l", strconv.Itoa(q.Limit))
	}
	if q.Verbose {
		args = append(args, "-v")
	}
	if q.Quiet {
		args = append(args, "-q")
	}
	if q.Search != "" {
		args = append(args, "--search", q.Search)
	}
	args = append(args, itemURL(repo, "/", "HEAD"))
	ctx, cancel := ctxTimeout(2 * time.Minute)
	defer cancel()
	out, err := c.run(ctx, "svn", args...)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Entries []LogEntry `xml:"logentry"`
	}
	if err := xml.Unmarshal(out, &doc); err != nil {
		return nil, err
	}
	if doc.Entries == nil {
		doc.Entries = []LogEntry{}
	}
	return doc.Entries, nil
}

// Diff returns the unified diff of a revision, truncated to maxBytes.
func (c *Client) Diff(repo string, rev int64, maxBytes int) (string, bool, error) {
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	cmd := c.cmd(ctx, "svnlook", "diff", "-r", strconv.FormatInt(rev, 10), repo)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", false, err
	}
	if err := cmd.Start(); err != nil {
		return "", false, err
	}
	buf, _ := io.ReadAll(io.LimitReader(out, int64(maxBytes)+1))
	truncated := len(buf) > maxBytes
	if truncated {
		buf = buf[:maxBytes]
		cancel()
	}
	_ = cmd.Wait()
	return string(buf), truncated, nil
}

type Lock struct {
	Path    string `json:"path"`
	Token   string `json:"token"`
	Owner   string `json:"owner"`
	Created string `json:"created"`
	Expires string `json:"expires"`
	Comment string `json:"comment"`
}

var commentHdr = regexp.MustCompile(`^Comment \((\d+) lines?\):$`)

func ParseLocks(out string) []Lock {
	locks := []Lock{}
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	var cur *Lock
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		switch {
		case strings.HasPrefix(l, "Path: "):
			locks = append(locks, Lock{Path: strings.TrimPrefix(l, "Path: ")})
			cur = &locks[len(locks)-1]
		case cur == nil:
		case strings.HasPrefix(l, "UUID Token: "):
			cur.Token = strings.TrimPrefix(l, "UUID Token: ")
		case strings.HasPrefix(l, "Owner: "):
			cur.Owner = strings.TrimPrefix(l, "Owner: ")
		case strings.HasPrefix(l, "Created: "):
			cur.Created = strings.TrimPrefix(l, "Created: ")
		case strings.HasPrefix(l, "Expires: "):
			cur.Expires = strings.TrimPrefix(l, "Expires: ")
		default:
			if m := commentHdr.FindStringSubmatch(l); m != nil {
				n, _ := strconv.Atoi(m[1])
				end := i + n
				if end >= len(lines) {
					end = len(lines) - 1
				}
				cur.Comment = strings.Join(lines[i+1:end+1], "\n")
				i = end
			}
		}
	}
	return locks
}

func (c *Client) Locks(repo string) ([]Lock, error) {
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	out, err := c.run(ctx, "svnadmin", "lslocks", repo)
	if err != nil {
		return nil, err
	}
	return ParseLocks(string(out)), nil
}

func (c *Client) LockPath(repo, path, user, comment string) error {
	f, err := os.CreateTemp("", "svn-lock-comment-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, _ = f.WriteString(comment)
	_ = f.Close()
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	_, err = c.run(ctx, "svnadmin", "lock", "--bypass-hooks", repo, path, user, f.Name())
	return err
}

func (c *Client) UnlockPath(repo, path, user, token string) error {
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	_, err := c.run(ctx, "svnadmin", "unlock", "--bypass-hooks", repo, path, user, token)
	return err
}

// RemoveLock force-removes a lock regardless of owner.
func (c *Client) RemoveLock(repo, path string) error {
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	_, err := c.run(ctx, "svnadmin", "rmlocks", repo, path)
	return err
}

// DumpOptions controls a repository dump. Incremental dumps cover FromRev:ToRev
// and must be loaded on top of a repository that already contains FromRev-1.
type DumpOptions struct {
	Incremental bool
	FromRev     int64
	ToRev       int64
}

// Dump writes a deltified dump of the repository into w.
func (c *Client) Dump(ctx context.Context, repo string, w io.Writer, opt DumpOptions) error {
	var stderr bytes.Buffer
	args := []string{"dump", "--quiet", "--deltas"}
	if opt.Incremental {
		args = append(args, "--incremental")
		from, to := opt.FromRev, opt.ToRev
		if from < 1 {
			from = 1
		}
		if to < from {
			return fmt.Errorf("svnadmin dump: 增量版本范围无效 r%d:r%d", from, to)
		}
		args = append(args, "-r", fmt.Sprintf("%d:%d", from, to))
	}
	args = append(args, repo)
	cmd := c.cmd(ctx, "svnadmin", args...)
	cmd.Stdout = w
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("svnadmin dump: %s %v", strings.TrimSpace(stderr.String()), err)
	}
	return nil
}

// Load loads a dump stream into an (empty) repository, keeping the original UUID.
// svnadmin load skips commit hooks unless --use-*-commit-hook is given.
func (c *Client) Load(ctx context.Context, repo string, r io.Reader) error {
	var stderr bytes.Buffer
	cmd := c.cmd(ctx, "svnadmin", "load", "--quiet", "--force-uuid", repo)
	cmd.Stdin = r
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("svnadmin load: %s %v", strings.TrimSpace(stderr.String()), err)
	}
	return nil
}
