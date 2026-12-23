// Package autostart registers the Web management service (svn-server-web) to
// start automatically when the host boots or the user logs in.
//
// Supported mechanisms:
//   - Windows: Task Scheduler logon task for the current user.
//   - Linux: systemd (system unit when root, user unit otherwise, with linger),
//     OpenRC, SysV init scripts, or a cron @reboot entry as a last resort.
package autostart

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Name is the identifier used for the task / systemd unit.
const Name = "svn-server-web"

// Label is the human readable service name shown in the Web UI.
const Label = "SVN Server Web"

// Status describes whether autostart is available and currently registered.
type Status struct {
	Platform  string `json:"platform"`
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Name      string `json:"name"`
	Mechanism string `json:"mechanism"`
	Location  string `json:"location"`
	Detail    string `json:"detail"`
	Error     string `json:"error,omitempty"`
}

func baseStatus(mechanism, location, detail string) Status {
	return Status{
		Platform:  platform(),
		Supported: true,
		Name:      Name,
		Mechanism: mechanism,
		Location:  location,
		Detail:    detail,
	}
}

func unsupported(detail string) Status {
	return Status{Platform: platform(), Supported: false, Name: Name, Detail: detail}
}

// cleanPaths normalizes the executable and config paths before they are embedded in a
// task definition or systemd unit.
func cleanPaths(exe, cfg string) (string, string, string, error) {
	exe = strings.TrimSpace(exe)
	cfg = strings.TrimSpace(cfg)
	if exe == "" {
		return "", "", "", fmt.Errorf("无法确定程序路径")
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	if abs, err := filepath.Abs(cfg); err == nil {
		cfg = abs
	}
	wd := filepath.Dir(cfg)
	return exe, cfg, wd, nil
}

// Ensure (re)registers autostart when the saved configuration enables it. It is called on
// server startup so the task/unit always points at the current executable and config path.
func Ensure(cfgPath, exe string) (Status, error) {
	if strings.TrimSpace(cfgPath) == "" {
		return Status{Platform: platform()}, fmt.Errorf("配置文件路径为空")
	}
	return Enable(exe, cfgPath)
}
