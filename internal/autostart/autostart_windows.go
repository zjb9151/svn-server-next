//go:build windows

package autostart

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"syscall"
	"unicode/utf16"
)

func platform() string { return "windows" }

func taskName() string { return Name }

func runHidden(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return msg, fmt.Errorf("%s", msg)
	}
	return string(out), nil
}

func taskExists() bool {
	_, err := runHidden("schtasks", "/Query", "/TN", taskName())
	return err == nil
}

// Status reports whether the logon scheduled task exists.
func Query(exe, cfg string) Status {
	st := baseStatus("Windows 任务计划程序", `\`+taskName(),
		"登录当前系统用户后自动启动 Web 管理服务（"+Label+"）")
	st.Enabled = taskExists()
	return st
}

// Enable (re)creates the logon scheduled task pointing at the current executable and config.
func Enable(exe, cfg string) (Status, error) {
	exe, cfg, wd, err := cleanPaths(exe, cfg)
	if err != nil {
		return Query(exe, cfg), err
	}
	sid, err := currentUserSID()
	if err != nil {
		st := Query(exe, cfg)
		st.Error = err.Error()
		return st, err
	}
	xmlData, err := taskXML(sid, exe, cfg, wd)
	if err != nil {
		st := Query(exe, cfg)
		st.Error = err.Error()
		return st, err
	}
	tmp, err := os.CreateTemp("", "svn-server-web-task-*.xml")
	if err != nil {
		st := Query(exe, cfg)
		st.Error = err.Error()
		return st, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(xmlData); err != nil {
		tmp.Close()
		st := Query(exe, cfg)
		st.Error = err.Error()
		return st, err
	}
	tmp.Close()
	if _, err := runHidden("schtasks", "/Create", "/TN", taskName(), "/XML", tmpName, "/F"); err != nil {
		st := Query(exe, cfg)
		st.Error = err.Error()
		return st, err
	}
	return Query(exe, cfg), nil
}

// Disable removes the logon scheduled task.
func Disable(exe, cfg string) error {
	if !taskExists() {
		return nil
	}
	_, err := runHidden("schtasks", "/Delete", "/TN", taskName(), "/F")
	return err
}

func currentUserSID() (string, error) {
	if u, err := user.Current(); err == nil && strings.HasPrefix(u.Uid, "S-") {
		return u.Uid, nil
	}
	out, err := runHidden("whoami", "/user", "/fo", "csv", "/nh")
	if err != nil {
		return "", fmt.Errorf("无法获取当前用户 SID: %w", err)
	}
	// Format: "DOMAIN\\user","S-1-5-21-..."
	parts := strings.Split(strings.TrimSpace(out), ",")
	if len(parts) >= 2 {
		sid := strings.Trim(strings.TrimSpace(parts[1]), `"`)
		if strings.HasPrefix(sid, "S-") {
			return sid, nil
		}
	}
	return "", fmt.Errorf("无法解析当前用户 SID: %s", strings.TrimSpace(out))
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// taskXML renders a Task Scheduler 1.2 definition with a logon trigger for the current user.
// The file must be UTF-16LE with BOM for schtasks /XML to accept Chinese paths.
func taskXML(sid, exe, cfg, wd string) ([]byte, error) {
	tpl := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>` + esc(Label) + ` 开机自启（Web 管理服务）</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>` + esc(sid) + `</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + esc(sid) + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + esc(exe) + `</Command>
      <Arguments>-config "` + esc(cfg) + `"</Arguments>
      <WorkingDirectory>` + esc(wd) + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`
	return utf16LEBOM([]byte(tpl)), nil
}

func utf16LEBOM(data []byte) []byte {
	u := utf16.Encode([]rune(string(data)))
	out := make([]byte, 2+len(u)*2)
	out[0], out[1] = 0xFF, 0xFE
	for i, v := range u {
		binary.LittleEndian.PutUint16(out[2+i*2:], v)
	}
	return out
}
