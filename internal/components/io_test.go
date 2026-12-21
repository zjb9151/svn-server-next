package components

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCopyFileSamePathIsNoop(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mod_dav_svn.so")
	write(t, p, []byte("payload"))
	if err := copyFile(p, p); err != nil {
		t.Fatalf("copyFile same path: %v", err)
	}
	data, err := os.ReadFile(p)
	if err != nil || string(data) != "payload" {
		t.Fatalf("file was truncated: %q err=%v", data, err)
	}
}

func TestCopyFileEmptySource(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.so")
	dst := filepath.Join(dir, "dst.so")
	write(t, src, nil)
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(dst); st.Size() != 0 {
		t.Fatalf("dst size %d", st.Size())
	}
}
