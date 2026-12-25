package backupstore

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestNormalizeLocalAndPastedURLs(t *testing.T) {
	dir := t.TempDir()
	local, err := Normalize(Dest{Protocol: ProtocolLocal, Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	if local.Path == "" {
		t.Fatal("local path empty")
	}

	sftp, err := Normalize(Dest{Path: "sftp://backup@nas.local:2222/data/svn"})
	if err != nil {
		t.Fatal(err)
	}
	if sftp.Protocol != ProtocolSFTP || sftp.Host != "nas.local" || sftp.Port != 2222 || sftp.Username != "backup" || sftp.Path != "/data/svn" {
		t.Fatalf("sftp dest = %+v", sftp)
	}

	smb, err := Normalize(Dest{Protocol: ProtocolSMB, Path: `\\fileserver\svn-bak\nightly`, Username: "bak"})
	if err != nil {
		t.Fatal(err)
	}
	if smb.Host != "fileserver" || smb.Share != "svn-bak" || smb.Path != "nightly" {
		t.Fatalf("smb dest = %+v", smb)
	}

	dav, err := Normalize(Dest{Protocol: ProtocolWebDAV, Path: "https://dav.example.com/remote/backups/"})
	if err != nil {
		t.Fatal(err)
	}
	if dav.Path != "https://dav.example.com/remote/backups" || dav.Port != 443 {
		t.Fatalf("webdav dest = %+v", dav)
	}
}

func TestSMBJoinKeepsShareRelativeRoot(t *testing.T) {
	s := &smbStore{dest: Dest{Protocol: ProtocolSMB, Host: "nas.local", Port: 445, Share: "svn-bak", Path: "nightly/sub"}}
	root := s.Root()
	if root != "smb://nas.local/svn-bak/nightly/sub" {
		t.Fatalf("root = %s", root)
	}
	got := s.Join(root, "demo", "demo.dump.gz")
	want := "smb://nas.local/svn-bak/nightly/sub/demo/demo.dump.gz"
	if got != want {
		t.Fatalf("join = %s, want %s", got, want)
	}
	if smbRel(s.dest, got) != "nightly/sub/demo/demo.dump.gz" {
		t.Fatalf("smbRel = %s", smbRel(s.dest, got))
	}
	if s.Join("/nightly/sub", "demo.dump.gz") != s.Join("nightly/sub", "demo.dump.gz") {
		t.Fatal("SMB share paths should stay share-relative")
	}
}

func TestBaseNameAndLocalDetection(t *testing.T) {
	if !IsLocal(`C:\backups\demo.dump.gz`) {
		t.Fatal("windows path should be local")
	}
	if IsLocal("sftp://nas/backups/demo.dump.gz") {
		t.Fatal("sftp locator should be remote")
	}
	if BaseName(`C:\backups\demo.dump.gz`) != "demo.dump.gz" {
		t.Fatalf("local base = %s", BaseName(`C:\backups\demo.dump.gz`))
	}
	if BaseName("sftp://nas/backups/repo/demo.dump.gz") != "demo.dump.gz" {
		t.Fatalf("remote base = %s", BaseName("sftp://nas/backups/repo/demo.dump.gz"))
	}
}

func TestLocalStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(Dest{Protocol: ProtocolLocal, Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Test(); err != nil {
		t.Fatalf("test: %v", err)
	}
	src := filepath.Join(t.TempDir(), "src.dump.gz")
	if err := os.WriteFile(src, []byte("dump"), 0o644); err != nil {
		t.Fatal(err)
	}
	repoDir := st.Join(st.Root(), "demo")
	if err := st.MkdirAll(repoDir); err != nil {
		t.Fatal(err)
	}
	loc := st.Join(repoDir, "demo.dump.gz")
	if err := st.PutFile(loc, src); err != nil {
		t.Fatal(err)
	}
	n, err := st.Stat(loc)
	if err != nil || n != 4 {
		t.Fatalf("stat = %d %v", n, err)
	}
	rc, err := st.Open(loc)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != "dump" {
		t.Fatalf("data = %q", data)
	}
	if err := st.Remove(loc); err != nil {
		t.Fatal(err)
	}
}

func TestWebDAVStoreRoundTrip(t *testing.T) {
	dav := newMemDAV()
	srv := httptest.NewServer(dav)
	defer srv.Close()

	st, err := Open(Dest{Protocol: ProtocolWebDAV, Path: srv.URL + "/backups"})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Test(); err != nil {
		t.Fatalf("test: %v", err)
	}
	src := filepath.Join(t.TempDir(), "src.dump.gz")
	if err := os.WriteFile(src, []byte("dav-dump"), 0o644); err != nil {
		t.Fatal(err)
	}
	repoDir := st.Join(st.Root(), "demo")
	if err := st.MkdirAll(repoDir); err != nil {
		t.Fatal(err)
	}
	loc := st.Join(repoDir, "demo.dump.gz")
	if err := st.PutFile(loc, src); err != nil {
		t.Fatal(err)
	}
	rc, err := st.Open(loc)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != "dav-dump" {
		t.Fatalf("data = %q", data)
	}
	if err := st.Remove(loc); err != nil {
		t.Fatal(err)
	}
}

type memDAV struct {
	mu    sync.Mutex
	files map[string][]byte
	dirs  map[string]bool
}

func newMemDAV() *memDAV {
	return &memDAV{files: map[string][]byte{}, dirs: map[string]bool{"/": true}}
}

func (d *memDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := r.URL.Path
	switch r.Method {
	case "MKCOL":
		d.dirs[strings.TrimRight(p, "/")] = true
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		d.files[p] = body
		w.WriteHeader(http.StatusCreated)
	case "MOVE":
		dst := r.Header.Get("Destination")
		if u, err := http.NewRequest(http.MethodGet, dst, nil); err == nil {
			dst = u.URL.Path
		}
		d.files[dst] = d.files[p]
		delete(d.files, p)
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		body, ok := d.files[p]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	case http.MethodHead:
		body, ok := d.files[p]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", itoa(len(body)))
		w.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		delete(d.files, p)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
