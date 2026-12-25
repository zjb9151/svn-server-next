package backupstore

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type webdavStore struct {
	dest   Dest
	client *http.Client
}

func openWebDAV(d Dest) (*webdavStore, error) {
	tr := &http.Transport{
		DialContext: (&net.Dialer{Timeout: dialTimeout}).DialContext,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: d.InsecureTLS,
		},
	}
	return &webdavStore{dest: d, client: &http.Client{Transport: tr, Timeout: 0}}, nil
}

func (s *webdavStore) Root() string { return strings.TrimRight(s.dest.Path, "/") }

func (s *webdavStore) Join(elem ...string) string {
	if len(elem) == 0 {
		return s.Root()
	}
	base := elem[0]
	if !strings.Contains(base, "://") {
		base = strings.TrimRight(s.dest.Path, "/") + "/" + strings.Trim(base, "/")
	}
	for _, e := range elem[1:] {
		base = strings.TrimRight(base, "/") + "/" + strings.Trim(strings.ReplaceAll(e, `\`, `/`), "/")
	}
	return base
}

func (s *webdavStore) MkdirAll(dir string) error {
	root, err := url.Parse(s.dest.Path)
	if err != nil {
		return err
	}
	target, err := url.Parse(dir)
	if err != nil {
		return err
	}
	base := strings.TrimRight(root.Path, "/")
	full := strings.TrimRight(target.Path, "/")
	rel := strings.TrimPrefix(full, base)
	rel = strings.Trim(rel, "/")
	cur := strings.TrimRight(s.dest.Path, "/")
	if rel == "" {
		return s.mkcol(cur)
	}
	for _, part := range strings.Split(rel, "/") {
		cur += "/" + part
		if err := s.mkcol(cur); err != nil {
			return err
		}
	}
	return nil
}

func (s *webdavStore) mkcol(u string) error {
	req, err := http.NewRequest("MKCOL", ensureSlashless(u), nil)
	if err != nil {
		return err
	}
	s.auth(req)
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("创建 WebDAV 目录失败: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusCreated, http.StatusOK, http.StatusMethodNotAllowed, http.StatusConflict:
		return nil
	default:
		if resp.StatusCode == http.StatusMovedPermanently || resp.StatusCode == http.StatusFound {
			return nil
		}
		return fmt.Errorf("创建 WebDAV 目录失败: HTTP %d", resp.StatusCode)
	}
}

func (s *webdavStore) PutFile(locator, localPath string) error {
	if err := s.MkdirAll(parentURL(locator)); err != nil {
		return err
	}
	in, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := locator + ".part"
	if err := s.put(tmp, in); err != nil {
		_ = s.deleteURL(tmp)
		return err
	}
	if err := s.move(tmp, locator); err != nil {
		// some servers reject MOVE; fall back to a direct overwrite
		_ = s.deleteURL(locator)
		in2, openErr := os.Open(localPath)
		if openErr != nil {
			_ = s.deleteURL(tmp)
			return openErr
		}
		putErr := s.put(locator, in2)
		_ = in2.Close()
		_ = s.deleteURL(tmp)
		if putErr != nil {
			return putErr
		}
	}
	return nil
}

func (s *webdavStore) put(u string, r io.Reader) error {
	req, err := http.NewRequest(http.MethodPut, u, r)
	if err != nil {
		return err
	}
	s.auth(req)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("上传 WebDAV 备份失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("上传 WebDAV 备份失败: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *webdavStore) move(from, to string) error {
	req, err := http.NewRequest("MOVE", from, nil)
	if err != nil {
		return err
	}
	s.auth(req)
	req.Header.Set("Destination", to)
	req.Header.Set("Overwrite", "T")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *webdavStore) Open(locator string) (io.ReadCloser, error) {
	req, err := http.NewRequest(http.MethodGet, locator, nil)
	if err != nil {
		return nil, err
	}
	s.auth(req)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("读取备份失败: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (s *webdavStore) Stat(locator string) (int64, error) {
	req, err := http.NewRequest(http.MethodHead, locator, nil)
	if err != nil {
		return 0, err
	}
	s.auth(req)
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return 0, fmt.Errorf("备份文件不可用: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength >= 0 {
		return resp.ContentLength, nil
	}
	return 0, nil
}

func (s *webdavStore) Remove(locator string) error {
	return s.deleteURL(locator)
}

func (s *webdavStore) deleteURL(u string) error {
	req, err := http.NewRequest(http.MethodDelete, u, nil)
	if err != nil {
		return err
	}
	s.auth(req)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("删除备份失败: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *webdavStore) Test() error {
	if err := s.MkdirAll(s.Root()); err != nil {
		return err
	}
	probe := s.Join(s.Root(), probeName)
	tmp, err := os.CreateTemp("", "svn-dav-probe-*")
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
		return fmt.Errorf("WebDAV 备份路径不可读: %w", err)
	}
	defer rc.Close()
	buf := make([]byte, 8)
	n, _ := rc.Read(buf)
	if string(buf[:n]) != "ok" {
		return fmt.Errorf("WebDAV 备份路径读写校验失败")
	}
	return nil
}

func (s *webdavStore) Close() error { return nil }

func (s *webdavStore) auth(req *http.Request) {
	if s.dest.Username != "" {
		req.SetBasicAuth(s.dest.Username, s.dest.Password)
	}
}

func parentURL(u string) string {
	parsed, err := url.Parse(u)
	if err != nil {
		return u
	}
	parsed.Path = parentRemote(parsed.Path)
	return parsed.String()
}

func ensureSlashless(u string) string {
	return strings.TrimRight(u, "/")
}
