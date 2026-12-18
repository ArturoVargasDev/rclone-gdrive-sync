package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/systemd"
)

type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

type Check struct {
	Section string `json:"section"`
	Status  Status `json:"status"`
	Message string `json:"message"`
}

type Report struct {
	Version  string  `json:"version"`
	Checks   []Check `json:"checks"`
	Failures int     `json:"failures"`
	Warnings int     `json:"warnings"`
}

func (r *Report) add(section string, st Status, msg string) {
	r.Checks = append(r.Checks, Check{Section: section, Status: st, Message: msg})
	switch st {
	case StatusWarn:
		r.Warnings++
	case StatusFail:
		r.Failures++
	}
}

func (r Report) FormatText(w io.Writer) {
	_, _ = fmt.Fprintf(w, "gdrive-sync %s — %s\n", r.Version, i18n.T("diagnóstico", "diagnostics"))
	lastSection := ""
	for _, c := range r.Checks {
		if c.Section != lastSection {
			_, _ = fmt.Fprintf(w, "== %s ==\n", c.Section)
			lastSection = c.Section
		}
		tag := "[OK]  "
		switch c.Status {
		case StatusWarn:
			tag = "[WARN]"
		case StatusFail:
			tag = "[FAIL]"
		}
		_, _ = fmt.Fprintf(w, "  %s %s\n", tag, c.Message)
	}
	_, _ = fmt.Fprintf(w, "\n%s\n", fmt.Sprintf(
		i18n.T("Resumen: %d fallos críticos, %d advertencias.", "Summary: %d critical failures, %d warnings."),
		r.Failures, r.Warnings,
	))
}

func (r Report) FormatJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

type Doctor struct {
	Cfg        *config.Config
	Rclone     rclone.Runner
	Systemd    systemd.Manager
	LookPathFn func(file string) (string, error)
	PathEnv    string
	Version    string
}

var clientIDPattern = regexp.MustCompile(`(?m)^client_id\s*=\s*\S`)

func (d *Doctor) lookPath(file string) (string, error) {
	if d.LookPathFn != nil {
		return d.LookPathFn(file)
	}
	return exec.LookPath(file)
}

func (d *Doctor) Run(ctx context.Context) Report {
	r := Report{Version: d.Version}
	d.checkDeps(ctx, &r)
	d.checkConfig(&r)
	d.checkRemote(ctx, &r)
	d.checkSystemd(&r)
	return r
}

func (d *Doctor) checkDeps(ctx context.Context, r *Report) {
	sec := i18n.T("Dependencias", "Dependencies")
	if _, err := d.lookPath("systemctl"); err == nil {
		r.add(sec, StatusOK, "systemctl "+i18n.T("instalado", "installed"))
	} else {
		r.add(sec, StatusFail, i18n.T("Falta systemctl (obligatorio)", "Missing systemctl (required)"))
	}

	if _, err := d.Rclone.LookPath(); err != nil {
		r.add(sec, StatusFail, i18n.T("Falta rclone (obligatorio)", "Missing rclone (required)"))
	} else {
		out, stderr, err := d.Rclone.Run(ctx, []string{"version"})
		if err != nil {
			detail := strings.TrimSpace(stderr)
			if detail == "" {
				detail = err.Error()
			}
			r.add(sec, StatusFail, fmt.Sprintf(i18n.T("Error ejecutando rclone version: %s", "Failed running rclone version: %s"), detail))
		} else {
			maj, min, raw, ok := rclone.ParseVersion(out)
			switch {
			case !ok:
			r.add(sec, StatusWarn, fmt.Sprintf(i18n.T("No se pudo determinar la versión de rclone (%s); se requiere >= 1.68", "Could not determine rclone version (%s); >= 1.68 required"), raw))
		case !rclone.MinVersionOK(maj, min):
			r.add(sec, StatusFail, fmt.Sprintf(i18n.T("rclone %s es demasiado antiguo (se requiere >= 1.68). Actualiza: curl https://rclone.org/install.sh | sudo bash", "rclone %s is too old (>= 1.68 required). Update: curl https://rclone.org/install.sh | sudo bash"), raw))
			default:
				r.add(sec, StatusOK, fmt.Sprintf("rclone %s (>= 1.68)", raw))
			}
		}
	}

	if _, err := d.lookPath("notify-send"); err == nil {
		r.add(sec, StatusOK, "notify-send "+i18n.T("instalado", "installed"))
	} else {
		r.add(sec, StatusWarn, i18n.T("notify-send no encontrado (opcional: notificaciones)", "notify-send not found (optional: notifications)"))
	}
}

func (d *Doctor) checkConfig(r *Report) {
	sec := i18n.T("Configuración", "Configuration")
	if _, err := os.Stat(d.Cfg.ConfigFile); err == nil {
		r.add(sec, StatusOK, fmt.Sprintf("%s (%s)", i18n.T("config.conf encontrado", "config.conf found"), d.Cfg.ConfigFile))
	} else {
		r.add(sec, StatusWarn, fmt.Sprintf(i18n.T("No existe %s; se usan valores por defecto", "Missing %s; using defaults"), d.Cfg.ConfigFile))
	}

	if err := d.Cfg.Validate(); err == nil {
		r.add(sec, StatusOK, i18n.T("Valores de configuración válidos", "Configuration values valid"))
	} else {
		r.add(sec, StatusFail, i18n.T("Configuración inválida", "Invalid configuration")+": "+err.Error())
	}

	if _, err := os.Stat(d.Cfg.FilterFile); err == nil {
		r.add(sec, StatusOK, fmt.Sprintf("%s (%s)", i18n.T("Archivo de filtros encontrado", "Filter file found"), d.Cfg.FilterFile))
	} else {
		r.add(sec, StatusFail, i18n.T("No existe el archivo de filtros", "Missing filter file")+": "+d.Cfg.FilterFile)
	}

	if info, err := os.Stat(d.Cfg.LocalDir); err == nil && info.IsDir() {
		r.add(sec, StatusOK, fmt.Sprintf("%s (%s)", i18n.T("Directorio local existe", "Local directory exists"), d.Cfg.LocalDir))
		sentinel := filepath.Join(d.Cfg.LocalDir, "RCLONE_TEST")
		if _, serr := os.Stat(sentinel); serr == nil {
			r.add(sec, StatusOK, i18n.T("Centinela local RCLONE_TEST presente", "Local sentinel RCLONE_TEST present"))
		} else {
			r.add(sec, StatusFail, i18n.T("Falta el centinela", "Missing sentinel")+" "+sentinel)
		}
	} else {
		r.add(sec, StatusFail, i18n.T("No existe el directorio local", "Local directory does not exist")+": "+d.Cfg.LocalDir)
	}
}

func (d *Doctor) checkRemote(ctx context.Context, r *Report) {
	sec := i18n.T("Remote de rclone", "rclone remote")
	if _, err := d.Rclone.LookPath(); err != nil {
		r.add(sec, StatusWarn, i18n.T("Se omite la revisión del remote (rclone no disponible)", "Skipping remote check (rclone unavailable)"))
		return
	}
	if !strings.Contains(d.Cfg.Remote, ":") {
		r.add(sec, StatusWarn, fmt.Sprintf(i18n.T("Se omite la revisión del remote (REMOTE inválido: %s)", "Skipping remote check (invalid REMOTE: %s)"), d.Cfg.Remote))
		return
	}

	remoteName := strings.SplitN(d.Cfg.Remote, ":", 2)[0]
	remotesOut, stderr, err := d.Rclone.Run(ctx, []string{"listremotes"})
	if err != nil {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = err.Error()
		}
		r.add(sec, StatusFail, fmt.Sprintf(i18n.T("Error ejecutando rclone listremotes: %s", "Failed running rclone listremotes: %s"), detail))
		return
	}
	if !hasExactLine(remotesOut, remoteName+":") {
		r.add(sec, StatusFail, fmt.Sprintf(i18n.T("El remote %s: no existe en rclone (ejecuta gdrive-sync setup)", "Remote %s: does not exist in rclone (run gdrive-sync setup)"), remoteName))
		return
	}
	r.add(sec, StatusOK, fmt.Sprintf(i18n.T("Remote %s: configurado", "Remote %s: configured"), remoteName))

	showOut, _, _ := d.Rclone.Run(ctx, []string{"config", "show", remoteName})
	if clientIDPattern.MatchString(showOut) {
		r.add(sec, StatusOK, i18n.T("Usa un client_id propio", "Using custom client_id"))
	} else {
		r.add(sec, StatusWarn, i18n.T("Usa el client_id compartido de rclone (propenso a errores 403; crea el tuyo, ver README)", "Using shared rclone client_id (prone to 403 rate limits; create your own, see README)"))
	}

	if _, _, err := d.Rclone.Run(ctx, []string{"about", remoteName + ":"}); err == nil {
		r.add(sec, StatusOK, i18n.T("Autenticación válida (rclone about responde)", "Authentication valid (rclone about succeeded)"))
	} else {
		r.add(sec, StatusFail, fmt.Sprintf(i18n.T("rclone about %s: falló (autenticación, red o cuota). Prueba rclone config reconnect %s:", "rclone about %s: failed (auth, network, or quota). Try rclone config reconnect %s:"), remoteName, remoteName))
	}

	remoteSentinel := d.Cfg.RemoteJoinPath("RCLONE_TEST")
	lsfOut, _, _ := d.Rclone.Run(ctx, []string{"lsf", remoteSentinel})
	if hasExactLine(lsfOut, "RCLONE_TEST") {
		r.add(sec, StatusOK, i18n.T("Centinela remoto RCLONE_TEST presente", "Remote sentinel RCLONE_TEST present"))
	} else {
		localSentinel := filepath.Join(d.Cfg.LocalDir, "RCLONE_TEST")
		r.add(sec, StatusFail, fmt.Sprintf("%s rclone copyto %q %q",
			i18n.T("Falta RCLONE_TEST en el remoto. Súbelo con:", "Missing RCLONE_TEST on remote. Upload with:"),
			localSentinel, remoteSentinel))
	}
}

func (d *Doctor) checkSystemd(r *Report) {
	sec := i18n.T("systemd y entorno", "systemd & environment")
	xdgCfg := os.Getenv("XDG_CONFIG_HOME")
	if xdgCfg == "" {
		xdgCfg = filepath.Join(d.Cfg.Home, ".config")
	}
	userUnitDir := filepath.Join(xdgCfg, "systemd", "user")

	for _, unit := range []string{"gdrive-sync.service", "gdrive-sync.timer"} {
		if fileExists(filepath.Join(userUnitDir, unit)) || fileExists(filepath.Join("/usr/lib/systemd/user", unit)) {
			r.add(sec, StatusOK, fmt.Sprintf(i18n.T("Unidad %s instalada", "Unit %s installed"), unit))
		} else {
			r.add(sec, StatusWarn, fmt.Sprintf(i18n.T("Unidad %s no instalada en %s", "Unit %s not installed in %s"), unit, userUnitDir))
		}
	}

	if _, err := d.lookPath("systemctl"); err == nil {
		if d.Systemd.IsActive(d.Cfg.TimerUnit) {
			r.add(sec, StatusOK, fmt.Sprintf(i18n.T("Timer %s activo", "Timer %s active"), d.Cfg.TimerUnit))
		} else {
			r.add(sec, StatusWarn, fmt.Sprintf(i18n.T("Timer %s inactivo (systemctl --user enable --now %s)", "Timer %s inactive (systemctl --user enable --now %s)"), d.Cfg.TimerUnit, d.Cfg.TimerUnit))
		}
	}

	if known, enabled := d.Systemd.LingerEnabled(""); known {
		if enabled {
			r.add(sec, StatusOK, i18n.T("linger habilitado (el timer corre sin sesión abierta)", "linger enabled (timer runs when logged out)"))
		} else {
			r.add(sec, StatusWarn, i18n.T("linger deshabilitado: el timer solo corre con sesión abierta (sudo loginctl enable-linger $USER)", "linger disabled: timer only runs while logged in (sudo loginctl enable-linger $USER)"))
		}
	}

	localBin := filepath.Clean(filepath.Join(d.Cfg.Home, ".local", "bin"))
	pathEnv := d.PathEnv
	if pathEnv == "" {
		pathEnv = os.Getenv("PATH")
	}
	inPath := false
	for _, p := range filepath.SplitList(pathEnv) {
		cleanP := filepath.Clean(p)
		if cleanP == localBin {
			inPath = true
			break
		}
		if cleanP == "/usr/bin" {
			if _, err := os.Stat(filepath.Join("/usr/bin", "gdrive-sync")); err == nil {
				inPath = true
				break
			}
		}
	}
	if inPath {
		r.add(sec, StatusOK, i18n.T("gdrive-sync accesible en PATH", "gdrive-sync reachable in PATH"))
	} else {
		r.add(sec, StatusWarn, localBin+" "+i18n.T("no está en el PATH", "is not in PATH"))
	}
}

func hasExactLine(text, want string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
