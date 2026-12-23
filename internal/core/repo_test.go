package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyDir(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "copy")
	if err := os.MkdirAll(filepath.Join(src, "db", "revs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "format"), []byte("5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "db", "revs", "0"), []byte("rev0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyDir(src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "db", "revs", "0"))
	if err != nil {
		t.Fatalf("copied file missing: %v", err)
	}
	if string(got) != "rev0" {
		t.Fatalf("copied content = %q, want rev0", got)
	}
}

func TestSameDir(t *testing.T) {
	dir := t.TempDir()
	if !sameDir(dir, dir+string(filepath.Separator)) {
		t.Fatal("same directory with trailing separator must compare equal")
	}
	if sameDir(dir, filepath.Join(dir, "child")) {
		t.Fatal("different directories must not compare equal")
	}
}
