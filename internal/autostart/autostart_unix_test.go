//go:build !windows

package autostart

import (
	"os"
	"strings"
	"testing"
)

func TestSystemdQuote(t *testing.T) {
	cases := map[string]string{
		"/usr/local/bin/svn-server-next": "/usr/local/bin/svn-server-next",
		"/opt/my app/svn-server-next":    `"/opt/my app/svn-server-next"`,
		"/opt/a%b/c":                     `"/opt/a%%b/c"`,
		"/opt/a$b/c":                     `"/opt/a$$b/c"`,
		"":                               `""`,
	}
	for in, want := range cases {
		if got := systemdQuote(in); got != want {
			t.Errorf("systemdQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShQuote(t *testing.T) {
	cases := map[string]string{
		"/usr/local/bin/svn-server-next": `'/usr/local/bin/svn-server-next'`,
		"/opt/my app/it's":               `'/opt/my app/it'\''s'`,
	}
	for in, want := range cases {
		if got := shQuote(in); got != want {
			t.Errorf("shQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderSystemdUnit(t *testing.T) {
	sys := renderSystemdUnit("/opt/svn-server-next", "/opt/config.yaml", "/opt", false)
	for _, want := range []string{
		"ExecStart=/opt/svn-server-next -config /opt/config.yaml",
		"WorkingDirectory=/opt",
		"WantedBy=multi-user.target",
		"Restart=on-failure",
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("system unit missing %q:\n%s", want, sys)
		}
	}
	user := renderSystemdUnit("/opt/my app/bin", "/opt/my cfg/config.yaml", "/opt/my cfg", true)
	if !strings.Contains(user, "WantedBy=default.target") {
		t.Errorf("user unit should target default.target:\n%s", user)
	}
	if !strings.Contains(user, `ExecStart="/opt/my app/bin" -config "/opt/my cfg/config.yaml"`) {
		t.Errorf("user unit should quote paths with spaces:\n%s", user)
	}
}

func TestRenderInitScripts(t *testing.T) {
	rc := renderOpenRCScript("/opt/svn", "/opt/my cfg/config.yaml", "/opt")
	if !strings.HasPrefix(rc, "#!/sbin/openrc-run") || !strings.Contains(rc, `command='/opt/svn'`) {
		t.Errorf("unexpected openrc script:\n%s", rc)
	}
	if !strings.Contains(rc, `command_args="-config '/opt/my cfg/config.yaml'"`) {
		t.Errorf("openrc command_args should keep config path quoted:\n%s", rc)
	}
	sv := renderSysVScript("/opt/svn", "/opt/my cfg/config.yaml", "/opt")
	if !strings.Contains(sv, "### BEGIN INIT INFO") || !strings.Contains(sv, "DAEMON='/opt/svn'") {
		t.Errorf("unexpected sysv script:\n%s", sv)
	}
	if !strings.Contains(sv, `CONFIG='/opt/my cfg/config.yaml'`) || !strings.Contains(sv, `nohup "$DAEMON" -config "$CONFIG"`) {
		t.Errorf("sysv script should pass the config path via a quoted variable:\n%s", sv)
	}
	if !strings.Contains(sv, "case \"$1\" in") {
		t.Errorf("sysv script missing action dispatch:\n%s", sv)
	}
}

func TestCronLine(t *testing.T) {
	line := cronLine("/opt/svn", "/opt/my cfg/config.yaml")
	if !strings.HasPrefix(line, "@reboot '/opt/svn' -config '/opt/my cfg/config.yaml'") {
		t.Errorf("unexpected cron line: %s", line)
	}
	if !strings.Contains(line, cronMarker) {
		t.Errorf("cron line missing marker: %s", line)
	}
}

func TestUnitPaths(t *testing.T) {
	if !strings.HasSuffix(systemUnitPath(), "/etc/systemd/system/svn-server-web.service") {
		t.Errorf("unexpected system unit path: %s", systemUnitPath())
	}
	if !strings.HasSuffix(systemWantsPath(), "multi-user.target.wants/svn-server-web.service") {
		t.Errorf("unexpected wants path: %s", systemWantsPath())
	}
	if p := userUnitPath(); p != "" && !strings.HasSuffix(p, ".config/systemd/user/svn-server-web.service") {
		t.Errorf("unexpected user unit path: %s", p)
	}
	if !strings.HasSuffix(initScriptPath(), "/etc/init.d/svn-server-web") {
		t.Errorf("unexpected init script path: %s", initScriptPath())
	}
}

// TestCronRoundTrip uses a fake crontab executable on PATH to exercise the cron
// mechanism (add is idempotent, disable removes only our line).
func TestCronRoundTrip(t *testing.T) {
	dir := t.TempDir()
	tabFile := dir + "/crontab.txt"
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"-l\" ]; then\n" +
		"  if [ -f " + tabFile + " ]; then cat " + tabFile + "; else echo 'no crontab for tester' >&2; exit 1; fi\n" +
		"elif [ \"$1\" = \"-\" ]; then cat > " + tabFile + "\n" +
		"fi\n"
	bin := dir + "/crontab"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if _, ok := cronMethod(); !ok {
		t.Fatal("cron method not detected with fake crontab")
	}
	if cronHasMarker() {
		t.Fatal("cron should not be enabled initially")
	}
	// Existing user entries must be preserved.
	if err := os.WriteFile(tabFile, []byte("0 1 * * * echo keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ := cronMethod()
	if err := m.enable("/opt/svn", "/opt/cfg.yaml", "/opt"); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if err := m.enable("/opt/svn", "/opt/cfg.yaml", "/opt"); err != nil {
		t.Fatalf("second enable: %v", err)
	}
	raw, _ := os.ReadFile(tabFile)
	data := string(raw)
	if strings.Count(data, cronMarker) != 1 {
		t.Fatalf("expected exactly one marker line, got:\n%s", data)
	}
	if !strings.Contains(data, "0 1 * * * echo keep") {
		t.Fatalf("existing crontab entry was lost:\n%s", data)
	}
	if err := m.disable(); err != nil {
		t.Fatalf("disable: %v", err)
	}
	raw, _ = os.ReadFile(tabFile)
	data = string(raw)
	if strings.Contains(data, cronMarker) {
		t.Fatalf("marker not removed:\n%s", data)
	}
	if !strings.Contains(data, "0 1 * * * echo keep") {
		t.Fatalf("existing entry lost after disable:\n%s", data)
	}
}
