// Package backupstore writes, reads and deletes repository dumps on local disks
// and on common remote protocols (SMB, FTP, FTPS, SFTP, WebDAV).
package backupstore

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	ProtocolLocal  = "local"
	ProtocolSMB    = "smb"
	ProtocolFTP    = "ftp"
	ProtocolFTPS   = "ftps"
	ProtocolSFTP   = "sftp"
	ProtocolWebDAV = "webdav"

	dialTimeout = 20 * time.Second
	probeName   = ".svn-server-next-backup-probe"
)

// Dest describes where new backup files are stored.
type Dest struct {
	Protocol    string
	Path        string
	Host        string
	Port        int
	Share       string
	Domain      string
	Username    string
	Password    string
	InsecureTLS bool
}

// Store is an open destination used for one backup, restore or download.
type Store interface {
	Root() string
	Join(elem ...string) string
	MkdirAll(dir string) error
	PutFile(locator, localPath string) error
	Open(locator string) (io.ReadCloser, error)
	Stat(locator string) (int64, error)
	Remove(locator string) error
	Test() error
	Close() error
}

// DefaultPort returns the usual port of a remote protocol.
func DefaultPort(protocol string) int {
	switch protocol {
	case ProtocolSMB:
		return 445
	case ProtocolFTP, ProtocolFTPS:
		return 21
	case ProtocolSFTP:
		return 22
	case ProtocolWebDAV:
		return 80
	default:
		return 0
	}
}

// IsLocal reports whether locator is a local filesystem path, including UNC shares.
func IsLocal(locator string) bool {
	locator = strings.TrimSpace(locator)
	if locator == "" {
		return true
	}
	if strings.HasPrefix(locator, `\\`) || strings.HasPrefix(locator, "//") {
		return !strings.Contains(locator, "://")
	}
	return !strings.Contains(locator, "://")
}

// BaseName returns the backup file name from a local path or remote locator.
func BaseName(locator string) string {
	locator = strings.TrimSpace(locator)
	if locator == "" {
		return ""
	}
	if i := strings.Index(locator, "://"); i >= 0 {
		if u, err := url.Parse(locator); err == nil && u.Path != "" {
			return path.Base(u.Path)
		}
	}
	locator = strings.ReplaceAll(locator, `\`, `/`)
	return path.Base(locator)
}

// Display returns a human-readable destination summary without credentials.
func Display(d Dest) string {
	d = mustNormalize(d)
	switch d.Protocol {
	case ProtocolLocal:
		return d.Path
	case ProtocolSMB:
		p := strings.Trim(strings.ReplaceAll(d.Path, `\`, `/`), "/")
		if p == "" {
			return fmt.Sprintf("smb://%s/%s", hostPort(d), d.Share)
		}
		return fmt.Sprintf("smb://%s/%s/%s", hostPort(d), d.Share, p)
	case ProtocolWebDAV:
		return strings.TrimRight(d.Path, "/")
	default:
		p := strings.Trim(strings.ReplaceAll(d.Path, `\`, `/`), "/")
		if p == "" {
			return fmt.Sprintf("%s://%s", d.Protocol, hostPort(d))
		}
		return fmt.Sprintf("%s://%s/%s", d.Protocol, hostPort(d), p)
	}
}

func hostPort(d Dest) string {
	if d.Port <= 0 || d.Port == DefaultPort(d.Protocol) {
		return d.Host
	}
	return net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
}

func mustNormalize(d Dest) Dest {
	out, err := Normalize(d)
	if err != nil {
		return d
	}
	return out
}

// Normalize validates and fills defaults. Pasted URLs and UNC paths are accepted.
func Normalize(d Dest) (Dest, error) {
	d.Protocol = strings.ToLower(strings.TrimSpace(d.Protocol))
	d.Path = strings.TrimSpace(d.Path)
	d.Host = strings.TrimSpace(d.Host)
	d.Share = strings.TrimSpace(d.Share)
	d.Domain = strings.TrimSpace(d.Domain)
	d.Username = strings.TrimSpace(d.Username)
	d.Password = strings.TrimSpace(d.Password)
	if d.Protocol == "" {
		d.Protocol = ProtocolLocal
	}
	if err := absorbPastedPath(&d); err != nil {
		return Dest{}, err
	}
	switch d.Protocol {
	case ProtocolLocal:
		if d.Path == "" {
			return Dest{}, fmt.Errorf("请填写本地备份路径")
		}
		if !isUNC(d.Path) {
			if abs, err := filepath.Abs(d.Path); err == nil {
				d.Path = abs
			}
		}
		d.Host, d.Share, d.Port = "", "", 0
	case ProtocolSMB:
		if d.Host == "" || d.Share == "" {
			return Dest{}, fmt.Errorf("SMB 备份需要填写主机和共享名")
		}
		if d.Username == "" {
			return Dest{}, fmt.Errorf("SMB 备份需要填写用户名")
		}
		if d.Port <= 0 {
			d.Port = DefaultPort(ProtocolSMB)
		}
		d.Path = strings.Trim(strings.ReplaceAll(d.Path, `\`, `/`), "/")
	case ProtocolFTP, ProtocolFTPS, ProtocolSFTP:
		if d.Host == "" {
			return Dest{}, fmt.Errorf("%s 备份需要填写主机", strings.ToUpper(d.Protocol))
		}
		if d.Protocol == ProtocolSFTP && d.Username == "" {
			return Dest{}, fmt.Errorf("SFTP 备份需要填写用户名")
		}
		if d.Port <= 0 {
			d.Port = DefaultPort(d.Protocol)
		}
		d.Path = strings.TrimSpace(strings.ReplaceAll(d.Path, `\`, `/`))
	case ProtocolWebDAV:
		if d.Path == "" {
			return Dest{}, fmt.Errorf("WebDAV 备份需要填写地址")
		}
		u, err := url.Parse(d.Path)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return Dest{}, fmt.Errorf("WebDAV 地址无效，请使用 http:// 或 https:// 开头的完整地址")
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return Dest{}, fmt.Errorf("WebDAV 仅支持 http 或 https")
		}
		d.Host = u.Hostname()
		if p := u.Port(); p != "" {
			d.Port, _ = strconv.Atoi(p)
		} else if u.Scheme == "https" {
			d.Port = 443
		} else {
			d.Port = 80
		}
		d.Path = strings.TrimRight(u.String(), "/")
	default:
		return Dest{}, fmt.Errorf("不支持的备份协议: %s", d.Protocol)
	}
	return d, nil
}

func absorbPastedPath(d *Dest) error {
	raw := d.Path
	if raw == "" {
		return nil
	}
	if isUNC(raw) && (d.Protocol == ProtocolLocal || d.Protocol == ProtocolSMB || d.Protocol == "") {
		host, share, rest, ok := splitUNC(raw)
		if !ok {
			return nil
		}
		if d.Protocol == ProtocolSMB || d.Protocol == "" {
			d.Protocol = ProtocolSMB
			d.Host, d.Share, d.Path = host, share, rest
		}
		return nil
	}
	if !strings.Contains(raw, "://") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("备份路径无效: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "file":
		d.Protocol = ProtocolLocal
		d.Path = u.Path
		if len(d.Path) >= 3 && d.Path[0] == '/' && d.Path[2] == ':' {
			d.Path = d.Path[1:]
		}
	case "smb", "cifs":
		d.Protocol = ProtocolSMB
		d.Host = u.Hostname()
		if p := u.Port(); p != "" {
			d.Port, _ = strconv.Atoi(p)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 0 && parts[0] != "" {
			d.Share = parts[0]
			d.Path = strings.Join(parts[1:], "/")
		}
	case "ftp", "ftps", "sftp":
		d.Protocol = scheme
		d.Host = u.Hostname()
		if p := u.Port(); p != "" {
			d.Port, _ = strconv.Atoi(p)
		}
		if u.User != nil {
			if d.Username == "" {
				d.Username = u.User.Username()
			}
			if pw, ok := u.User.Password(); ok && d.Password == "" {
				d.Password = pw
			}
		}
		d.Path = u.Path
	case "http", "https", "webdav", "webdavs":
		d.Protocol = ProtocolWebDAV
		if scheme == "webdav" {
			u.Scheme = "http"
		}
		if scheme == "webdavs" {
			u.Scheme = "https"
		}
		d.Path = strings.TrimRight(u.String(), "/")
	}
	return nil
}

func isUNC(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

func splitUNC(p string) (host, share, rest string, ok bool) {
	p = strings.ReplaceAll(p, `/`, `\`)
	p = strings.TrimPrefix(p, `\\`)
	parts := strings.Split(p, `\`)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", "", false
	}
	return parts[0], parts[1], strings.Join(parts[2:], "/"), true
}

// Open connects to the configured destination.
func Open(d Dest) (Store, error) {
	d, err := Normalize(d)
	if err != nil {
		return nil, err
	}
	switch d.Protocol {
	case ProtocolLocal:
		return &localStore{root: d.Path}, nil
	case ProtocolSMB:
		return openSMB(d)
	case ProtocolFTP, ProtocolFTPS:
		return openFTP(d)
	case ProtocolSFTP:
		return openSFTP(d)
	case ProtocolWebDAV:
		return openWebDAV(d)
	default:
		return nil, fmt.Errorf("不支持的备份协议: %s", d.Protocol)
	}
}

// OpenLocator opens the store that owns an existing backup file locator.
// Remote locators reuse the current credentials.
func OpenLocator(locator string, cred Dest) (Store, error) {
	if IsLocal(locator) {
		return &localStore{root: filepath.Dir(locator)}, nil
	}
	d, err := destFromLocator(locator, cred)
	if err != nil {
		return nil, err
	}
	return Open(d)
}

func destFromLocator(locator string, cred Dest) (Dest, error) {
	u, err := url.Parse(locator)
	if err != nil {
		return Dest{}, fmt.Errorf("备份文件路径无效: %w", err)
	}
	d := cred
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "smb", "cifs":
		d.Protocol = ProtocolSMB
		d.Host = u.Hostname()
		if p := u.Port(); p != "" {
			d.Port, _ = strconv.Atoi(p)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 0 || parts[0] == "" {
			return Dest{}, fmt.Errorf("SMB 备份路径缺少共享名")
		}
		d.Share = parts[0]
		d.Path = strings.Join(parts[1:], "/")
	case "ftp", "ftps", "sftp":
		d.Protocol = scheme
		d.Host = u.Hostname()
		if p := u.Port(); p != "" {
			d.Port, _ = strconv.Atoi(p)
		}
		d.Path = path.Dir(u.Path)
	case "http", "https":
		d.Protocol = ProtocolWebDAV
		u.Path = path.Dir(u.Path)
		d.Path = strings.TrimRight(u.String(), "/")
	default:
		return Dest{}, fmt.Errorf("不支持的备份路径: %s", locator)
	}
	return d, nil
}

func remoteJoin(absFirst bool, elem ...string) string {
	var parts []string
	abs := absFirst
	for i, e := range elem {
		e = strings.ReplaceAll(strings.TrimSpace(e), `\`, `/`)
		if i == 0 && strings.HasPrefix(e, "/") {
			abs = true
		}
		e = strings.Trim(e, "/")
		if e != "" && e != "." {
			parts = append(parts, e)
		}
	}
	out := strings.Join(parts, "/")
	if abs && out != "" {
		return "/" + out
	}
	if abs {
		return "/"
	}
	return out
}

func copyToLocal(r io.Reader, dest string) error {
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dest)
		return copyErr
	}
	return closeErr
}

type closeChain struct {
	io.ReadCloser
	extra []io.Closer
}

func (c *closeChain) Close() error {
	err := c.ReadCloser.Close()
	for _, x := range c.extra {
		_ = x.Close()
	}
	return err
}

func closerFunc(fn func() error) io.Closer { return closeFn{fn} }

type closeFn struct{ fn func() error }

func (c closeFn) Close() error { return c.fn() }
