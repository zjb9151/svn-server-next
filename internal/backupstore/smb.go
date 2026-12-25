package backupstore

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/hirochachacha/go-smb2"
)

type smbStore struct {
	dest Dest
	conn net.Conn
	sess *smb2.Session
	fs   *smb2.Share
}

func openSMB(d Dest) (*smbStore, error) {
	addr := net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
	conn, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return nil, fmt.Errorf("连接 SMB 失败: %w", err)
	}
	dialer := &smb2.Dialer{Initiator: &smb2.NTLMInitiator{
		User: d.Username, Password: d.Password, Domain: d.Domain,
	}}
	sess, err := dialer.Dial(conn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("SMB 登录失败: %w", err)
	}
	fs, err := sess.Mount(d.Share)
	if err != nil {
		_ = sess.Logoff()
		_ = conn.Close()
		return nil, fmt.Errorf("挂载 SMB 共享失败: %w", err)
	}
	return &smbStore{dest: d, conn: conn, sess: sess, fs: fs}, nil
}

func (s *smbStore) Root() string {
	return smbLocator(s.dest, s.dest.Path)
}

func (s *smbStore) Join(elem ...string) string {
	if len(elem) == 0 {
		return s.Root()
	}
	if strings.Contains(elem[0], "://") {
		return smbLocator(s.dest, remoteJoin(false, append([]string{smbRel(s.dest, elem[0])}, elem[1:]...)...))
	}
	return smbLocator(s.dest, remoteJoin(false, elem...))
}

func smbLocator(d Dest, rel string) string {
	rel = strings.Trim(strings.ReplaceAll(rel, `\`, `/`), "/")
	u := url.URL{Scheme: "smb", Host: hostPort(d), Path: "/" + d.Share}
	if rel != "" {
		u.Path += "/" + rel
	}
	return u.String()
}

func smbRel(d Dest, locator string) string {
	if IsLocal(locator) {
		return strings.Trim(strings.ReplaceAll(locator, `\`, `/`), "/")
	}
	u, err := url.Parse(locator)
	if err != nil {
		return strings.Trim(locator, "/")
	}
	p := strings.Trim(u.Path, "/")
	prefix := d.Share
	if strings.HasPrefix(strings.ToLower(p), strings.ToLower(prefix)+"/") {
		return p[len(prefix)+1:]
	}
	if strings.EqualFold(p, prefix) {
		return ""
	}
	return p
}

func (s *smbStore) MkdirAll(dir string) error {
	rel := smbRel(s.dest, dir)
	if rel == "" {
		return nil
	}
	if err := s.fs.MkdirAll(rel, 0o755); err != nil {
		return fmt.Errorf("创建 SMB 目录失败: %w", err)
	}
	return nil
}

func (s *smbStore) PutFile(locator, localPath string) error {
	rel := smbRel(s.dest, locator)
	if err := s.MkdirAll(smbLocator(s.dest, parentRel(rel))); err != nil {
		return err
	}
	in, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := rel + ".part"
	out, err := s.fs.Create(tmp)
	if err != nil {
		return fmt.Errorf("写入 SMB 备份失败: %w", err)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = s.fs.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = s.fs.Remove(tmp)
		return closeErr
	}
	_ = s.fs.Remove(rel)
	if err := s.fs.Rename(tmp, rel); err != nil {
		_ = s.fs.Remove(tmp)
		return fmt.Errorf("保存 SMB 备份失败: %w", err)
	}
	return nil
}

func (s *smbStore) Open(locator string) (io.ReadCloser, error) {
	f, err := s.fs.Open(smbRel(s.dest, locator))
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (s *smbStore) Stat(locator string) (int64, error) {
	st, err := s.fs.Stat(smbRel(s.dest, locator))
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

func (s *smbStore) Remove(locator string) error {
	err := s.fs.Remove(smbRel(s.dest, locator))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *smbStore) Test() error {
	if err := s.MkdirAll(s.Root()); err != nil {
		return err
	}
	probe := s.Join(s.Root(), probeName)
	tmp, err := os.CreateTemp("", "svn-smb-probe-*")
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
	rc, err := s.Open(probe)
	if err != nil {
		return fmt.Errorf("SMB 备份路径不可读: %w", err)
	}
	defer rc.Close()
	buf := make([]byte, 8)
	n, _ := rc.Read(buf)
	if string(buf[:n]) != "ok" {
		return fmt.Errorf("SMB 备份路径读写校验失败")
	}
	return nil
}

func (s *smbStore) Close() error {
	if s.fs != nil {
		_ = s.fs.Umount()
	}
	if s.sess != nil {
		_ = s.sess.Logoff()
	}
	if s.conn != nil {
		return s.conn.Close()
	}
	return nil
}

func parentRel(rel string) string {
	rel = strings.Trim(strings.ReplaceAll(rel, `\`, `/`), "/")
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return ""
	}
	return rel[:i]
}
