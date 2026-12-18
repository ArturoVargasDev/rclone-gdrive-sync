package systemd

import (
	"os"
	"os/exec"
	"strings"
)

type Manager interface {
	IsActive(unit string) bool
	Start(unit string) error
	Stop(unit string) error
	EnableNow(unit string) error
	DaemonReload() error
	StatusText(unit string) string
	LingerEnabled(user string) (known bool, enabled bool)
}

type ExecManager struct{}

func (ExecManager) IsActive(unit string) bool {
	return exec.Command("systemctl", "--user", "is-active", "--quiet", unit).Run() == nil
}

func (ExecManager) Start(unit string) error {
	return exec.Command("systemctl", "--user", "start", unit).Run()
}

func (ExecManager) Stop(unit string) error {
	return exec.Command("systemctl", "--user", "stop", unit).Run()
}

func (ExecManager) EnableNow(unit string) error {
	return exec.Command("systemctl", "--user", "enable", "--now", unit).Run()
}

func (ExecManager) DaemonReload() error {
	return exec.Command("systemctl", "--user", "daemon-reload").Run()
}

func (ExecManager) StatusText(unit string) string {
	out, _ := exec.Command("systemctl", "--user", "status", unit, "--no-pager").CombinedOutput()
	return string(out)
}

func (ExecManager) LingerEnabled(user string) (bool, bool) {
	if _, err := exec.LookPath("loginctl"); err != nil {
		return false, false
	}
	if user == "" {
		user = os.Getenv("USER")
	}
	out, err := exec.Command("loginctl", "show-user", user, "-p", "Linger").Output()
	if err != nil {
		return false, false
	}
	return true, strings.TrimSpace(string(out)) == "Linger=yes"
}
