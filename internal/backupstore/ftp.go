package backupstore

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/jlaffaye/ftp"
)

type ftpStore struct {
	dest Dest
	conn *ftp.ServerConn
}

func openFTP(d Dest) (*ftpStore, error) {
	addr := net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
	opts := []ftp.DialOption{ftp.DialWithTimeout(dialTimeout)}
	if d.Protocol == ProtocolFTPS {
		cfg := &tls.Config{ServerName: d.Host, InsecureSkipVerify: d.InsecureTLS}
		opts = append(opts, ftp.DialWithExplicitTLS(cfg))
	}
	conn, err := ftp.Dial(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败: %w", strings.ToUpper(d.Protocol), err)
	}
	user, pass := d.Username, d.Password
	if user == "" {
		user, pass = "anonymous", "anonymous@"
	}
	if err := conn.Login(user, pass); err != nil {
		_ = conn.Quit()
		return nil, fmt.Errorf("%s 登录失败: %w", strings.ToUpper(d.Protocol), err)
	}
	return &ftpStore{dest: d, conn: conn}, nil
}

func (s *ftpStore) Root() string {
	return ftpLocator(s.dest, s.dest.Path)
}

func (s *ftpStore) Join(elem ...string) string {
	if len(elem) > 0 && strings.Contains(elem[0], "://") {
		return ftpLocator(s.dest, remoteJoin(strings.HasPrefix(ftpPath(s.dest, elem[0]), "/"), append([]string{ftpPath(s.dest, elem[0])}, elem[1:]...)...))
	}
	return ftpLocator(s.dest, remoteJoin(strings.HasPrefix(s.dest.Path, "/"), elem...))
}

func ftpLocator(d Dest, p string) string {
	p = strings.ReplaceAll(p, `\`, `/`)
	if p != "" && !strings.HasPrefix(p, "/") && strings.HasPrefix(d.Path, "/") {
		p = "/" + strings.TrimPrefix(p, "/")
	}
	u := url.URL{Scheme: d.Protocol, Host: hostPort(d), Path: p}
	return u.String()
}

func ftpPath(d Dest, locator string) string {
	if strings.Contains(locator, "://") {
		if u, err := url.Parse(locator); err == nil {
			return u.Path
		}
	}
	return strings.ReplaceAll(locator, `\`, `/`)
}

func (s *ftpStore) MkdirAll(dir string) error {
	p := strings.Trim(ftpPath(s.dest, dir), "/")
	if p == "" {
		return nil
	}
	cur := ""
	if strings.HasPrefix(ftpPath(s.dest, dir), "/") {
		cur = "/"
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" {
			continue
		}
		if cur == "" || cur == "/" {
			if cur == "/" {
				cur = "/" + part
			} else {
				cur = part
			}
		} else {
			cur += "/" + part
		}
		_ = s.conn.MakeDir(cur)
	}
	return nil
}

func (s *ftpStore) PutFile(locator, localPath string) error {
	p := ftpPath(s.dest, locator)
	if err := s.MkdirAll(parentRemote(p)); err != nil {
		return err
	}
	in, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := p + ".part"
	if err := s.conn.Stor(tmp, in); err != nil {
		_ = s.conn.Delete(tmp)
		return fmt.Errorf("上传备份失败: %w", err)
	}
	_ = s.conn.Delete(p)
	if err := s.conn.Rename(tmp, p); err != nil {
		_ = s.conn.Delete(tmp)
		return fmt.Errorf("保存备份失败: %w", err)
	}
	return nil
}

func (s *ftpStore) Open(locator string) (io.ReadCloser, error) {
	r, err := s.conn.Retr(ftpPath(s.dest, locator))
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *ftpStore) Stat(locator string) (int64, error) {
	n, err := s.conn.FileSize(ftpPath(s.dest, locator))
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (s *ftpStore) Remove(locator string) error {
	err := s.conn.Delete(ftpPath(s.dest, locator))
	if err != nil && !isFTPMissing(err) {
		return err
	}
	return nil
}

func (s *ftpStore) Test() error {
	if err := s.conn.NoOp(); err != nil {
		return fmt.Errorf("%s 连接不可用: %w", strings.ToUpper(s.dest.Protocol), err)
	}
	if err := s.MkdirAll(s.Root()); err != nil {
		return err
	}
	probe := s.Join(s.Root(), probeName)
	tmp, err := os.CreateTemp("", "svn-ftp-probe-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_, _ = tmp.Write([]byte("ok"))
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	if err := s.PutFile(probe, tmpPath); err != nil {
		return err
	}
	defer s.Remove(probe)
	if _, err := s.Stat(probe); err != nil {
		// some servers omit SIZE; try a download instead
		rc, openErr := s.Open(probe)
		if openErr != nil {
			return fmt.Errorf("备份路径不可读: %w", openErr)
		}
		_ = rc.Close()
	}
	return nil
}

func (s *ftpStore) Close() error {
	if s.conn == nil {
		return nil
	}
	err := s.conn.Quit()
	s.conn = nil
	return err
}

func parentRemote(p string) string {
	p = strings.ReplaceAll(p, `\`, `/`)
	p = strings.TrimRight(p, "/")
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	if i == 0 {
		return "/"
	}
	return p[:i]
}

func isFTPMissing(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") || strings.Contains(msg, "no such") || strings.Contains(msg, "550")
}
