//go:build windows

package autostart

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// TestTaskXML verifies the generated task definition is UTF-16LE with BOM, has a logon
// trigger for the current user, and embeds the executable/config paths as escaped XML.
func TestTaskXML(t *testing.T) {
	raw, err := taskXML("S-1-5-21-1-2-3-1001", `C:\Program Files\svn\svn-server-next.exe`, `C:\data & cfg\config.yaml`, `C:\data & cfg`)
	if err != nil {
		t.Fatalf("taskXML: %v", err)
	}
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatalf("missing UTF-16LE BOM: %x", raw[:4])
	}
	u := make([]uint16, (len(raw)-2)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(raw[2+i*2:])
	}
	doc := string(utf16.Decode(u))
	for _, want := range []string{
		"<LogonTrigger>",
		"<UserId>S-1-5-21-1-2-3-1001</UserId>",
		"<Command>C:\\Program Files\\svn\\svn-server-next.exe</Command>",
		"<Arguments>-config \"C:\\data &amp; cfg\\config.yaml\"</Arguments>",
		"<WorkingDirectory>C:\\data &amp; cfg</WorkingDirectory>",
		"<RestartOnIdle>false</RestartOnIdle>",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("task XML missing %q", want)
		}
	}
	if bytes.IndexByte(raw, 0) < 0 && !strings.Contains(doc, "\x00") {
		t.Log("ok")
	}
}

// TestCurrentUserSID ensures we can resolve the current account SID on a real Windows host.
func TestCurrentUserSID(t *testing.T) {
	sid, err := currentUserSID()
	if err != nil {
		t.Fatalf("currentUserSID: %v", err)
	}
	if !strings.HasPrefix(sid, "S-1-") {
		t.Fatalf("unexpected SID: %q", sid)
	}
}

// TestEnableDisableRoundTrip registers the logon task for the test binary, verifies it
// exists, then removes it again so the host is left untouched.
func TestEnableDisableRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping scheduled task round trip in short mode")
	}
	if taskExists() {
		t.Skip("an svn-server-web task already exists; not touching the live registration")
	}
	exe, _ := os.Executable()
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	defer func() { _ = Disable(exe, cfg) }()

	st, err := Enable(exe, cfg)
	if err != nil {
		t.Fatalf("Enable: %v (status=%+v)", err, st)
	}
	if !st.Enabled || !taskExists() {
		t.Fatalf("task not registered after Enable: %+v", st)
	}
	if err := Disable(exe, cfg); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if taskExists() {
		t.Fatal("task still present after Disable")
	}
}
