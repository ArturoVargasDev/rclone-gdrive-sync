# Architecture (v2.0)

`rclone-gdrive-sync` is a single static Go binary providing a safety, lifecycle, and TUI layer on top of `rclone bisync` and `systemd --user`.

## Design principles

1. **Unix philosophy**: `rclone` handles transfers and delta calculation; `systemd --user` handles scheduling and resource priority (`Nice=10`, `IOSchedulingClass=idle`); `gdrive-sync` enforces safety invariants and provides the CLI/TUI.
2. **Fail-closed by default**: any ambiguity (invalid config, missing sentinel, mass delete, quota limit, busy lock) aborts without touching user data.
3. **XDG declarative configuration**: plain-text config (`~/.config/gdrive-sync/config.conf`, `filter.txt`) parsed safely without shell execution (`source`), keeping full backwards compatibility with `v1.x`.
4. **Minimal runtime footprint**: compiled as a static binary (`CGO_ENABLED=0`) using `syscall.Flock`, `net/http`, and stdlib filesystem/JSON packages. Only `rclone >= 1.68` and `systemd` are required at runtime (`notify-send` is optional).

## Package layout

```text
cmd/gdrive-sync/
  main.go                 # CLI entrypoint, config loader, signal-safe context, command router
internal/
  i18n/                   # Locale detection (en/es) and T() helper
  config/                 # Safe KEY=VALUE parser, defaults, validation, atomic SetKey()
  lock/                   # Native syscall.Flock (non-blocking for sync, blocking for force/resync)
  logrot/                 # Concurrent logger, atomic 500-line rotation, trash retention pruning
  netcheck/               # Native net/http 204 connectivity probe
  notify/                 # Optional notify-send wrapper (no-op on headless systems)
  rclone/                 # ExecRunner + --use-json-log stream parser & failure classifier
  systemd/                # systemctl --user & loginctl wrapper
  syncer/                 # sync, dry-run, force/resync (defer-guarded timer recovery), status, logs
  doctor/                 # Read-only diagnostics (text & --json)
  trash/                  # Local trash listing and traversal-safe restoration
  setup/                  # Reusable Google Drive setup helpers + CLI wizard
  tui/                    # Bubble Tea + Lip Gloss interactive terminal UI
packaging/
  aur/PKGBUILD            # Arch Linux AUR recipe
  systemd/                # System-wide user unit (/usr/bin/gdrive-sync)
```

## Key safety decisions

### 1. Dual sentinel (`--check-access` + `RCLONE_TEST`)
`rclone bisync --check-access` aborts before syncing if `RCLONE_TEST` is missing on either side.

### 2. Local trash (`--backup-dir1`) with retention
Files deleted from the remote are moved to `~/.local/share/rclone/trash/YYYY-MM-DD` and purged after `TRASH_RETENTION_DAYS` (default `30`). `trash.Restore` validates relative paths against traversal (`..`, absolute paths, symlinks) and refuses to overwrite existing local files without `--force`.

### 3. Structured failure classification (`--use-json-log`)
`rclone.ClassifyFailure` parses `--use-json-log` events in strict priority order:
1. `too many deletes` (>50% mass delete) → abort and require `gdrive-sync force`.
2. Quota/rate limit (`403`, `429`, `rateLimitExceeded`) → abort cleanly and retry next cycle.
3. Sentinel error (`access test failed` / `RCLONE_TEST`) → abort cleanly.
4. No prior state (`*.path1.lst` / `*.path1.lst-err` absent in `WORKDIR`) → run conservative initial `--resync`.
5. Any other failure → abort without `--resync`.

### 4. Lock discipline and `defer`-guaranteed timer recovery
- Scheduled runs use non-blocking `flock` (`LOCK_EX|LOCK_NB`) and exit `0` if another sync is running.
- Manual overrides (`force` / `resync`) wait for any active sync with blocking `flock`, pause `gdrive-sync.timer` only if active, and use `defer` + `signal.NotifyContext` so `Ctrl+C` or preflight failures always restore the timer.

### 5. Packaging & CI
- **CI** ([.github/workflows/lint.yml](../.github/workflows/lint.yml)): runs `go vet ./...`, `go test -race -v ./...`, `shellcheck -x`, and verifies the static binary across Ubuntu, Debian, Fedora, and Arch Linux containers.
- **Releases** ([.goreleaser.yaml](../.goreleaser.yaml) + [.github/workflows/release.yml](../.github/workflows/release.yml)): builds `linux/amd64` and `linux/arm64` static binaries, `.deb`, `.rpm`, `.tar.gz`, and `SHA256SUMS`.
