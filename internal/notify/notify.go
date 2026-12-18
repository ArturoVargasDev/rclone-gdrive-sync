package notify

import "os/exec"

type Urgency string

const (
	Normal   Urgency = "normal"
	Critical Urgency = "critical"
)

type Notifier interface {
	Send(urgency Urgency, title, body string)
}

type DesktopNotifier struct {
	Enabled bool
}

func (n DesktopNotifier) Send(urgency Urgency, title, body string) {
	if !n.Enabled {
		return
	}
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return
	}
	_ = exec.Command(bin, "-u", string(urgency), "-a", "Google Drive Sync", title, body).Run()
}
