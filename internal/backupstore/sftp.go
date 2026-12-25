package backupstore

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type sftpStore struct {
	dest   Dest
	ssh    *ssh.Client
	client *sftp.Client
}

func openSFTP(d Dest) (*sftpStore, error) {
	cfg := &ssh.ClientConfig{
		User:            d.Username,
		Auth:            []ssh.AuthMethod{ssh.Password(d.Password)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         dialTimeout,
	}
	addr := net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
	conn, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return nil, fmt.Errorf("连接 SFTP 失败: %w", err)
	}
	client, err := sftp.NewClient(conn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("打开 SFTP 会话失败: %w", err)
	}
	return &sftpStore{dest: d, ssh: conn, client: client}, nil
}

func (s *sftpStore) Root() string {
	return sftpLocator(s.dest, s.dest.Path)
}

func (s *sftpStore) Join(elem ...string) string {
	if len(elem) > 0 && strings.Contains(elem[0], "://") {
		return sftpLocator(s.dest, remoteJoin(strings.HasPrefix(sftpPath(elem[0]), "/"), append([]string{sftpPath(elem[0])}, elem[1:]...)...))
	}
	return sftpLocator(s.dest, remoteJoin(strings.HasPrefix(s.dest.Path, "/"), elem...))
}

func sftpLocator(d Dest, p string) string {
	p = strings.ReplaceAll(p, `\`, `/`)
	u := url.URL{Scheme: "sftp", Host: hostPort(d), Path: p}
	return u.String()
}

func sftpPath(locator string) string {
	if strings.Contains(locator, "://") {
		if u, err := url.Parse(locator); err == nil {
			return u.Path
		}
	}
	return strings.ReplaceAll(locator, `\`, `/`)
}

func (s *sftpStore) MkdirAll(dir string) error {
	p := sftpPath(dir)
	if p == "" || p == "/" || p == "." {
		return nil
	}
	if err := s.client.MkdirAll(p); err != nil {
		return fmt.Errorf("创建 SFTP 目录失败: %w", err)
	}
	return nil
}

func (s *sftpStore) PutFile(locator, localPath string) error {
	p := sftpPath(locator)
	if err := s.MkdirAll(parentRemote(p)); err != nil {
		return err
	}
	in, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := p + ".part"
	out, err := s.client.Create(tmp)
	if err != nil {
		return fmt.Errorf("写入 SFTP 备份失败: %w", err)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = s.client.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = s.client.Remove(tmp)
		return closeErr
	}
	_ = s.client.Remove(p)
	if err := s.client.Rename(tmp, p); err != nil {
		_ = s.client.Remove(tmp)
		return fmt.Errorf("保存 SFTP 备份失败: %w", err)
	}
	return nil
}

func (s *sftpStore) Open(locator string) (io.ReadCloser, error) {
	return s.client.Open(sftpPath(locator))
}

func (s *sftpStore) Stat(locator string) (int64, error) {
	st, err := s.client.Stat(sftpPath(locator))
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

func (s *sftpStore) Remove(locator string) error {
	err := s.client.Remove(sftpPath(locator))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *sftpStore) Test() error {
	if err := s.MkdirAll(s.Root()); err != nil {
		return err
	}
	probe := s.Join(s.Root(), probeName)
	tmp, err := os.CreateTemp("", "svn-sftp-probe-*")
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
		// some servers fail Stat/Fstat even when the file is readable
		rc, openErr := s.Open(probe)
		if openErr != nil {
			return fmt.Errorf("SFTP 备份路径不可读: %w", openErr)
		}
		_ = rc.Close()
	}
	return nil
}

func (s *sftpStore) Close() error {
	var clientErr, sshErr error
	if s.client != nil {
		clientErr = s.client.Close()
		s.client = nil
	}
	if s.ssh != nil {
		sshErr = s.ssh.Close()
		s.ssh = nil
	}
	return errors.Join(clientErr, sshErr)
}
