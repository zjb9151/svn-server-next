// Package bundle ships a private Subversion + Apache httpd runtime inside the svn-server-next binary.
//
// The build script (scripts/build-runtime-windows.ps1) produces assets/runtime-<goos>-<goarch>.zip.
// At startup the archive is extracted once to <data_dir>/runtime/<id>/ and its programs are used
// unless the operator configured other paths. Builds without the archive fall back to programs on PATH.
package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/zjb9151/svn-server-next/internal/config"
)

//go:embed all:assets
var assets embed.FS

const manifestName = "bundle.json"

// manifest describes the archive layout; paths are relative to the archive root.
type manifest struct {
	Version      string `json:"version"`
	SVNDir       string `json:"svn_dir"`
	ApacheRoot   string `json:"apache_root"`
	ApacheBinary string `json:"apache_binary"`
	Modules      []struct {
		Name string `json:"name"`
		File string `json:"file"`
	} `json:"modules"`
}

// Runtime holds absolute paths of the extracted programs.
type Runtime struct {
	Version      string
	Root         string
	SVNBin       string
	ApacheRoot   string
	ApacheBinary string
	Modules      []config.ApacheModule
}

func archiveName() string { return fmt.Sprintf("runtime-%s-%s.zip", runtime.GOOS, runtime.GOARCH) }

// Prepare returns the bundled runtime, or nil when this build has none.
// With extract=false (hook-runner) it only uses an already extracted copy and never writes.
func Prepare(dataDir string, extract bool) (*Runtime, error) {
	data, err := assets.ReadFile("assets/" + archiveName())
	if err != nil || len(data) == 0 {
		return nil, nil
	}
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:6])
	base := filepath.Join(dataDir, "runtime")
	dir := filepath.Join(base, id)
	marker := filepath.Join(dir, ".complete")
	if _, err := os.Stat(marker); err != nil {
		if !extract {
			return nil, nil
		}
		if err := unpack(data, base, id); err != nil {
			return nil, fmt.Errorf("解压内置 Subversion/Apache 运行环境失败: %w", err)
		}
		removeOld(base, id)
	}
	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("内置运行环境清单无效: %w", err)
	}
	abs := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	rt := &Runtime{Version: m.Version, Root: dir, SVNBin: abs(m.SVNDir), ApacheRoot: abs(m.ApacheRoot), ApacheBinary: abs(m.ApacheBinary)}
	for _, mod := range m.Modules {
		rt.Modules = append(rt.Modules, config.ApacheModule{Name: mod.Name, File: filepath.ToSlash(filepath.Join(rt.ApacheRoot, filepath.FromSlash(mod.File)))})
	}
	return rt, nil
}

// unpack extracts into a temporary directory and renames it into place so a crash never leaves a half copy.
func unpack(data []byte, base, id string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(base, id+".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("非法路径 %q", f.Name)
		}
		target := filepath.Join(tmp, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := writeEntry(f, target); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, ".complete"), []byte(id), 0o644); err != nil {
		return err
	}
	dir := filepath.Join(base, id)
	_ = os.RemoveAll(dir) // stale copy without marker
	return os.Rename(tmp, dir)
}

func writeEntry(f *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if f.Mode()&0o111 != 0 || runtime.GOOS != "windows" && strings.Contains(f.Name, "/bin/") {
		mode = 0o755
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// removeOld deletes runtimes left by previous versions; files still in use are skipped.
func removeOld(base, keep string) {
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		if e.Name() != keep {
			_ = os.RemoveAll(filepath.Join(base, e.Name()))
		}
	}
}
