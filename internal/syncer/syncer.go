package syncer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/lock"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/logrot"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/notify"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/systemd"
)

type Syncer struct {
	Cfg      *config.Config
	Rclone   rclone.Runner
	Systemd  systemd.Manager
	Notifier notify.Notifier
	Logger   *logrot.Logger
	OnlineFn func(ctx context.Context) bool
	NowFn    func() time.Time
	Stdout   io.Writer
	Stderr   io.Writer
}

func (s *Syncer) now() time.Time {
	if s.NowFn != nil {
		return s.NowFn()
	}
	return time.Now()
}

func (s *Syncer) prepare(waitLock bool) (*lock.Lock, error) {
	if err := s.Cfg.Validate(); err != nil {
		msg := i18n.T("Configuración inválida", "Invalid configuration") + ": " + err.Error()
		s.Logger.Log("ERROR", msg)
		s.Notifier.Send(notify.Critical, i18n.T("Google Drive Sync falló", "Google Drive Sync failed"), msg)
		return nil, err
	}
	if _, err := s.Rclone.LookPath(); err != nil {
		msg := i18n.T("Comando requerido no encontrado", "Required command not found") + ": rclone"
		s.Logger.Log("ERROR", msg)
		s.Notifier.Send(notify.Critical, i18n.T("Google Drive Sync falló", "Google Drive Sync failed"), msg)
		return nil, err
	}

	_ = os.MkdirAll(filepath.Dir(s.Cfg.LogFile), 0o755)
	_ = os.MkdirAll(s.Cfg.WorkDir, 0o755)
	_ = os.MkdirAll(s.Cfg.TrashBase, 0o755)

	if waitLock {
		lk, err := lock.Acquire(s.Cfg.LockFile, false)
		if errors.Is(err, lock.ErrBusy) {
			_, _ = fmt.Fprintln(s.Stderr, i18n.T("Esperando a que termine la sincronización en curso...", "Waiting for ongoing sync to finish..."))
			lk, err = lock.Acquire(s.Cfg.LockFile, true)
		}
		if err != nil {
			return nil, err
		}
		s.postLockPrepare()
		return lk, nil
	}

	lk, err := lock.Acquire(s.Cfg.LockFile, false)
	if err != nil {
		return nil, err
	}
	s.postLockPrepare()
	return lk, nil
}

func (s *Syncer) postLockPrepare() {
	if rotated, err := s.Logger.RotateIfNeeded(); err == nil && rotated {
		s.Logger.Log("INFO", i18n.T("Log rotado", "Log rotated"))
	}
	_ = logrot.PruneTrash(s.Cfg.TrashBase, s.Cfg.TrashRetentionDays)
	s.cleanStaleRcloneLocks()
}

func (s *Syncer) cleanStaleRcloneLocks() {
	matches, _ := filepath.Glob(filepath.Join(s.Cfg.WorkDir, "*.lck"))
	for _, p := range matches {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var info struct {
			PID string `json:"PID"`
		}
		if err := json.Unmarshal(data, &info); err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(info.PID))
		if err != nil || pid <= 0 {
			continue
		}
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			_ = os.Remove(p)
			s.Logger.Log("INFO", fmt.Sprintf(
				i18n.T("Lock huérfano eliminado (PID %d ya no existe): %s", "Removed stale lockfile (PID %d no longer exists): %s"),
				pid, filepath.Base(p),
			))
		}
	}
}

func (s *Syncer) preflight(ctx context.Context, checkNet bool) (online bool, err error) {
	info, err := os.Stat(s.Cfg.LocalDir)
	if err != nil || !info.IsDir() {
		msg := i18n.T("No existe el directorio local", "Local directory does not exist") + ": " + s.Cfg.LocalDir
		s.Logger.Log("ERROR", msg)
		s.Notifier.Send(notify.Critical, i18n.T("Google Drive Sync falló", "Google Drive Sync failed"), msg)
		return false, errors.New(msg)
	}
	sentinel := filepath.Join(s.Cfg.LocalDir, "RCLONE_TEST")
	if _, err := os.Stat(sentinel); err != nil {
		msg := i18n.T("Falta el archivo centinela "+sentinel+"; abortando por seguridad.", "Missing sentinel "+sentinel+"; aborting for safety.")
		s.Logger.Log("ERROR", msg)
		s.Notifier.Send(notify.Critical, i18n.T("Google Drive Sync abortado", "Google Drive Sync aborted"), i18n.T("Falta RCLONE_TEST en "+s.Cfg.LocalDir, "Missing RCLONE_TEST in "+s.Cfg.LocalDir))
		return false, errors.New(msg)
	}
	if _, err := os.Stat(s.Cfg.FilterFile); err != nil {
		msg := i18n.T("No existe el archivo de filtros", "Filter file does not exist") + ": " + s.Cfg.FilterFile
		s.Logger.Log("ERROR", msg)
		s.Notifier.Send(notify.Critical, i18n.T("Google Drive Sync falló", "Google Drive Sync failed"), msg)
		return false, errors.New(msg)
	}
	if checkNet && s.OnlineFn != nil && !s.OnlineFn(ctx) {
		s.Logger.Log("INFO", i18n.T("Sin conexión a internet, omitiendo corrida.", "No internet connection, skipping run."))
		return false, nil
	}
	return true, nil
}

func (s *Syncer) runBisync(ctx context.Context, mode string, mirrorOut io.Writer) ([]rclone.LogEvent, error) {
	args := rclone.BisyncArgs(s.Cfg, s.now(), mode)
	var events []rclone.LogEvent
	err := s.Rclone.RunStream(ctx, args, func(ev rclone.LogEvent) {
		events = append(events, ev)
		line := ev.FormatHuman()
		s.Logger.WriteRawLine(line)
		if mirrorOut != nil {
			_, _ = fmt.Fprintln(mirrorOut, line)
		}
	})
	return events, err
}

func (s *Syncer) Sync(ctx context.Context) error {
	lk, err := s.prepare(false)
	if err != nil {
		if errors.Is(err, lock.ErrBusy) {
			s.Logger.Log("INFO", i18n.T("Instancia anterior en ejecución, saliendo.", "Previous instance running, exiting."))
			return nil
		}
		return err
	}
	defer func() { _ = lk.Release() }()

	online, err := s.preflight(ctx, true)
	if err != nil || !online {
		return err
	}

	events, err := s.runBisync(ctx, "normal", nil)
	if err == nil {
		return nil
	}
	if s.Stderr != nil {
		for _, ev := range events {
			lvl := strings.ToLower(ev.Level)
			if lvl == "error" || lvl == "notice" || lvl == "critical" {
				_, _ = fmt.Fprintln(s.Stderr, ev.FormatHuman())
			}
		}
	}

	switch rclone.ClassifyFailure(events) {
	case rclone.FailTooManyDeletes:
		s.Logger.Log("ERROR", i18n.T("Abortado por seguridad (borrado masivo >50%). NO se auto-restaura.", "Aborted for safety (mass delete >50%). Will NOT auto-restore."))
		s.Notifier.Send(notify.Critical,
			i18n.T("Google Drive Sync abortado", "Google Drive Sync aborted"),
			i18n.T("Borrado masivo >50% detectado. Usa 'gdrive-sync force' si fue intencional.", "Mass delete >50% detected. Run 'gdrive-sync force' if intentional."),
		)
		return err
	case rclone.FailQuota:
		s.Logger.Log("ERROR", i18n.T("Límite de cuota de Google API alcanzado (403/429). Se reintentará en la próxima corrida.", "Google API rate limit reached (403/429). Will retry on next run."))
		s.Notifier.Send(notify.Normal,
			i18n.T("Google Drive Sync: límite de cuota", "Google Drive Sync: rate limit"),
			i18n.T("Reintentará en la próxima corrida. Considera crear tu propio client_id.", "Will retry on next run. Consider creating your own client_id."),
		)
		return err
	case rclone.FailSentinel:
		s.Logger.Log("ERROR", i18n.T("Falló la verificación del centinela RCLONE_TEST (¿falta en el remoto?). No se ejecuta --resync.", "RCLONE_TEST sentinel check failed (missing on remote?). Skipping --resync."))
		s.Notifier.Send(notify.Critical,
			i18n.T("Google Drive Sync abortado", "Google Drive Sync aborted"),
			i18n.T("Falló el chequeo de RCLONE_TEST. Verifica que exista en ambos lados.", "RCLONE_TEST check failed. Ensure it exists on both sides."),
		)
		return err
	case rclone.FailPriorLock:
		s.Logger.Log("ERROR", i18n.T("Existe un bloqueo previo de bisync en curso o interrumpido. Revisa el log.", "A prior bisync lockfile is still active or was interrupted. Check the log."))
		s.Notifier.Send(notify.Critical,
			i18n.T("Google Drive Sync bloqueado", "Google Drive Sync locked"),
			i18n.T("Bloqueo previo de rclone bisync detectado. Revisa ", "Prior rclone bisync lockfile found. Check ")+s.Cfg.LogFile,
		)
		return err
	default:
		if !rclone.HasPriorState(s.Cfg.WorkDir) {
			s.Logger.Log("WARN", i18n.T("Sin estado previo. Intentando --resync inicial.", "No prior state found. Running initial --resync."))
			if _, rerr := s.runBisync(ctx, "resync", nil); rerr != nil {
				s.Logger.Log("ERROR", i18n.T("--resync inicial también falló.", "Initial --resync also failed."))
				s.Notifier.Send(notify.Critical,
					i18n.T("Google Drive Sync falló", "Google Drive Sync failed"),
					i18n.T("Falló el --resync inicial. Revisa el log.", "Initial --resync failed. Check the log."),
				)
				return rerr
			}
			return nil
		}
		s.Logger.Log("ERROR", i18n.T("Bisync falló; no se ejecuta --resync automático para evitar duplicar archivos. Revisar el log.", "Bisync failed; skipping automatic --resync to avoid duplicates. Check the log."))
		s.Notifier.Send(notify.Critical,
			i18n.T("Google Drive Sync falló", "Google Drive Sync failed"),
			i18n.T("Revisa ", "Check ")+s.Cfg.LogFile,
		)
		return err
	}
}

func (s *Syncer) DryRun(ctx context.Context) error {
	lk, err := s.prepare(false)
	if err != nil {
		if errors.Is(err, lock.ErrBusy) {
			s.Logger.Log("INFO", i18n.T("Instancia anterior en ejecución, saliendo.", "Previous instance running, exiting."))
			return nil
		}
		return err
	}
	defer func() { _ = lk.Release() }()

	online, err := s.preflight(ctx, true)
	if err != nil || !online {
		return err
	}

	_, _ = fmt.Fprintf(s.Stdout, "=== %s ===\n", i18n.T("Resultado de la simulación (no se modificó ningún archivo)", "Dry run result (no files were modified)"))
	_, err = s.runBisync(ctx, "dry-run", s.Stdout)
	return err
}

// ResyncNow runs --resync without an interactive stdin prompt (used by the TUI after
// changing selective folders), safely pausing and restoring the systemd timer.
func (s *Syncer) ResyncNow(ctx context.Context) error {
	if err := s.Cfg.Validate(); err != nil {
		return err
	}
	if _, err := s.Rclone.LookPath(); err != nil {
		return err
	}
	if s.Systemd.IsActive(s.Cfg.TimerUnit) {
		_ = s.Systemd.Stop(s.Cfg.TimerUnit)
		defer func() {
			_ = s.Systemd.Start(s.Cfg.TimerUnit)
		}()
	}
	lk, err := s.prepare(true)
	if err != nil {
		return err
	}
	defer func() { _ = lk.Release() }()

	online, err := s.preflight(ctx, true)
	if err != nil || !online {
		return err
	}
	_, err = s.runBisync(ctx, "resync", s.Stdout)
	return err
}

func (s *Syncer) ManualOverride(ctx context.Context, mode string, in io.Reader) error {
	if err := s.Cfg.Validate(); err != nil {
		return err
	}
	if _, err := s.Rclone.LookPath(); err != nil {
		return err
	}

	_, _ = fmt.Fprintf(s.Stdout, "%s %s <-> %s.\n",
		i18n.T("Se pausará el timer y se ejecutará rclone bisync --"+mode+" de", "Timer will be paused and rclone bisync --"+mode+" will run for"),
		s.Cfg.LocalDir, s.Cfg.Remote)
	_, _ = fmt.Fprint(s.Stdout, i18n.T("¿Continuar? [s/N]: ", "Continue? [y/N]: "))

	sc := bufio.NewScanner(in)
	var ans string
	if sc.Scan() {
		ans = strings.TrimSpace(sc.Text())
	}
	if ans == "" || !strings.ContainsAny(strings.ToLower(ans[:1]), "ys") {
		_, _ = fmt.Fprintln(s.Stdout, i18n.T("Cancelado.", "Cancelled."))
		return nil
	}

	if s.Systemd.IsActive(s.Cfg.TimerUnit) {
		_ = s.Systemd.Stop(s.Cfg.TimerUnit)
		defer func() {
			_ = s.Systemd.Start(s.Cfg.TimerUnit)
			_, _ = fmt.Fprintln(s.Stdout, i18n.T("Timer reactivado.", "Timer resumed."))
		}()
	}

	lk, err := s.prepare(true)
	if err != nil {
		return err
	}
	defer func() { _ = lk.Release() }()

	online, err := s.preflight(ctx, true)
	if err != nil || !online {
		return err
	}

	_, err = s.runBisync(ctx, mode, s.Stdout)
	return err
}

func (s *Syncer) Status() error {
	_, _ = fmt.Fprintf(s.Stdout, "=== %s ===\n", i18n.T("Estado del timer", "Timer status"))
	_, _ = fmt.Fprint(s.Stdout, s.Systemd.StatusText(s.Cfg.TimerUnit))
	_, _ = fmt.Fprintf(s.Stdout, "\n=== %s (%s) ===\n", i18n.T("Últimas 15 líneas del log", "Last 15 log lines"), s.Cfg.LogFile)

	data, err := os.ReadFile(s.Cfg.LogFile)
	if err != nil {
		_, _ = fmt.Fprintln(s.Stdout, i18n.T("Aún no existe archivo de log.", "Log file does not exist yet."))
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) > 15 {
		lines = lines[len(lines)-15:]
	}
	for _, l := range lines {
		_, _ = fmt.Fprintln(s.Stdout, l)
	}
	return nil
}

func (s *Syncer) Pause() error {
	if err := s.Systemd.Stop(s.Cfg.TimerUnit); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(s.Stdout, "%s (%s).\n", i18n.T("Timer pausado", "Timer paused"), s.Cfg.TimerUnit)
	return nil
}

func (s *Syncer) Resume() error {
	if err := s.Systemd.Start(s.Cfg.TimerUnit); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(s.Stdout, "%s (%s).\n", i18n.T("Timer reactivado", "Timer resumed"), s.Cfg.TimerUnit)
	return nil
}

func (s *Syncer) Logs(ctx context.Context) error {
	f, err := os.Open(s.Cfg.LogFile)
	if err != nil {
		return fmt.Errorf("%s: %s", i18n.T("No existe el log todavía", "Log file does not exist yet"), s.Cfg.LogFile)
	}
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()

	if _, err := io.Copy(s.Stdout, f); err != nil {
		return err
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	buf := make([]byte, 4096)
	readPending := func() {
		for {
			n, rerr := f.Read(buf)
			if n > 0 {
				_, _ = s.Stdout.Write(buf[:n])
			}
			if rerr != nil {
				break
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			readPending()

			curInfo, err1 := f.Stat()
			pathInfo, err2 := os.Stat(s.Cfg.LogFile)
			if err1 == nil && err2 == nil {
				offset, _ := f.Seek(0, io.SeekCurrent)
				if !os.SameFile(curInfo, pathInfo) || pathInfo.Size() < offset {
					if nf, oerr := os.Open(s.Cfg.LogFile); oerr == nil {
						_ = f.Close()
						f = nf
						readPending()
					}
				}
			}
		}
	}
}
