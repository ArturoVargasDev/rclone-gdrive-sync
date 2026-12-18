package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/doctor"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/logrot"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/netcheck"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/notify"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/setup"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/syncer"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/systemd"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/trash"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/tui"
)

var Version = "2.1.1"

func printHelp() {
	if i18n.Current() == i18n.ES {
		fmt.Print(`Uso: gdrive-sync [comando]

Comandos:
  menu        Abre el menú interactivo en terminal
  setup       Asistente: configura carpeta local, remote de Google Drive, centinela y timer
  sync        Ejecuta una sincronización incremental (por defecto)
  dry-run     Simula la sincronización sin modificar archivos
  doctor      Diagnostica dependencias, configuración, remote y systemd (--json opcional)
  status      Muestra el estado del timer de systemd y las últimas líneas del log
  pause       Pausa el timer automático
  resume      Reactiva el timer automático
  logs        Muestra el log en tiempo real
  force       Confirma manualmente un borrado/cambio masivo (>50%) con --force
  resync      Ejecuta un --resync manual pausando el timer de forma segura
  folders     Elige qué carpetas de Google Drive sincronizar (TUI selectivo)
  trash       Gestiona la papelera local (list | restore <AAAA-MM-DD/ruta> [--force])
  version     Muestra la versión
  help        Muestra esta ayuda
`)
		return
	}
	fmt.Print(`Usage: gdrive-sync [command]

Commands:
  menu        Open interactive terminal menu
  setup       Setup wizard: local folder, Google Drive remote, sentinel, and timer
  sync        Run incremental sync (default)
  dry-run     Simulate sync without modifying files
  doctor      Check dependencies, config, remote, and systemd (optional --json)
  status      Show systemd timer status and recent log lines
  pause       Pause automatic sync timer
  resume      Resume automatic sync timer
  logs        Follow log output in real time
  force       Confirm mass delete/change (>50%) manually with --force
  resync      Run manual --resync safely pausing the timer
  folders     Choose which Google Drive folders to sync (selective TUI)
  trash       Manage local trash (list | restore <YYYY-MM-DD/path> [--force])
  version     Show version
  help        Show this help
`)
}

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.LoadDefault()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		return 1
	}
	i18n.Set(i18n.Detect(cfg.Lang))

	cmd := "sync"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	} else if _, serr := os.Stat(cfg.ConfigFile); os.IsNotExist(serr) {
		if fi, ferr := os.Stdin.Stat(); ferr == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
			fmt.Println(i18n.T("Primera vez detectada. Abriendo el menú...", "First run detected. Opening menu..."))
			cmd = "menu"
		}
	}

	switch cmd {
	case "version", "-v", "--version":
		fmt.Printf("gdrive-sync %s\n", Version)
		return 0
	case "help", "-h", "--help":
		printHelp()
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner := rclone.ExecRunner{}
	sysd := systemd.ExecManager{}

	switch cmd {
	case "doctor":
		jsonOut := len(os.Args) > 2 && os.Args[2] == "--json"
		doc := &doctor.Doctor{Cfg: cfg, Rclone: runner, Systemd: sysd, Version: Version}
		rep := doc.Run(ctx)
		if jsonOut {
			_ = rep.FormatJSON(os.Stdout)
		} else {
			rep.FormatText(os.Stdout)
		}
		if rep.Failures > 0 {
			return 1
		}
		return 0
	case "trash":
		return runTrash(cfg, os.Args[2:])
	case "setup":
		if err := setup.RunCLI(ctx, cfg, runner, sysd, Version, os.Stdin, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	case "folders":
		err = tui.RunFolderPicker(context.Background(), tui.Deps{
			Cfg:     cfg,
			Rclone:  runner,
			Systemd: sysd,
			Online:  func(c context.Context) bool { return netcheck.Online(c, netcheck.DefaultURL, 5*time.Second) },
			Version: Version,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	case "menu":
		err = tui.Run(context.Background(), tui.Deps{
			Cfg:     cfg,
			Rclone:  runner,
			Systemd: sysd,
			Online:  func(c context.Context) bool { return netcheck.Online(c, netcheck.DefaultURL, 5*time.Second) },
			Version: Version,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}

	s := &syncer.Syncer{
		Cfg:      cfg,
		Rclone:   runner,
		Systemd:  sysd,
		Notifier: notify.DesktopNotifier{Enabled: cfg.EnableNotifications},
		Logger:   &logrot.Logger{Path: cfg.LogFile, MaxBytes: cfg.LogMaxBytes},
		OnlineFn: func(c context.Context) bool { return netcheck.Online(c, netcheck.DefaultURL, 5*time.Second) },
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
	}

	switch cmd {
	case "sync":
		err = s.Sync(ctx)
	case "dry-run":
		err = s.DryRun(ctx)
	case "status":
		err = s.Status()
	case "pause":
		err = s.Pause()
	case "resume":
		err = s.Resume()
	case "logs":
		err = s.Logs(ctx)
	case "force", "resync":
		err = s.ManualOverride(ctx, cmd, os.Stdin)
	default:
		fmt.Fprintf(os.Stderr, "%s: %s\n", i18n.T("Comando desconocido", "Unknown command"), cmd)
		printHelp()
		return 1
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func runTrash(cfg *config.Config, args []string) int {
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	switch sub {
	case "list":
		items, err := trash.List(cfg.TrashBase)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		if len(items) == 0 {
			fmt.Printf("%s (%s).\n", i18n.T("La papelera local está vacía", "Local trash is empty"), cfg.TrashBase)
			return 0
		}
		for _, it := range items {
			fmt.Println(it)
		}
		return 0
	case "restore":
		if err := cfg.Validate(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		var rel string
		force := false
		for _, a := range args {
			if a == "--force" {
				force = true
			} else if rel == "" {
				rel = a
			} else {
				fmt.Fprintln(os.Stderr, i18n.T("Error: demasiados argumentos.", "Error: too many arguments."))
				return 1
			}
		}
		dest, err := trash.Restore(cfg.TrashBase, cfg.LocalDir, rel, force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Printf("%s: %s\n", i18n.T("Restaurado", "Restored"), dest)
		return 0
	case "help", "-h", "--help":
		fmt.Println(i18n.T("Uso: gdrive-sync trash [list | restore <AAAA-MM-DD/ruta> [--force]]", "Usage: gdrive-sync trash [list | restore <YYYY-MM-DD/path> [--force]]"))
		return 0
	default:
		fmt.Fprintf(os.Stderr, "%s: %s\n", i18n.T("Subcomando desconocido", "Unknown subcommand"), sub)
		return 1
	}
}
