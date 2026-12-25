package backupstore

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type localStore struct {
	root string
}

func (s *localStore) Root() string { return s.root }

func (s *localStore) Join(elem ...string) string {
	return filepath.Join(elem...)
}

func (s *localStore) MkdirAll(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

func (s *localStore) PutFile(locator, localPath string) error {
	if err := os.MkdirAll(filepath.Dir(locator), 0o755); err != nil {
		return err
	}
	if sameFile(locator, localPath) {
		return nil
	}
	in, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := locator + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	_ = os.Remove(locator)
	if err := os.Rename(tmp, locator); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *localStore) Open(locator string) (io.ReadCloser, error) {
	return os.Open(locator)
}

func (s *localStore) Stat(locator string) (int64, error) {
	st, err := os.Stat(locator)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

func (s *localStore) Remove(locator string) error {
	err := os.Remove(locator)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (s *localStore) Test() error {
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return fmt.Errorf("无法创建备份目录: %w", err)
	}
	probe := filepath.Join(s.root, probeName)
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return fmt.Errorf("备份目录不可写: %w", err)
	}
	data, err := os.ReadFile(probe)
	_ = os.Remove(probe)
	if err != nil {
		return fmt.Errorf("备份目录不可读: %w", err)
	}
	if string(data) != "ok" {
		return fmt.Errorf("备份目录读写校验失败")
	}
	return nil
}

func (s *localStore) Close() error { return nil }

func sameFile(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
