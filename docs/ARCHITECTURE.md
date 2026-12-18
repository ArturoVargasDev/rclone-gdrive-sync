# Architecture

`rclone-gdrive-sync` is a safety, lifecycle, and ergonomics layer on top of `rclone bisync` and `systemd --user`. It avoids reimplementing file synchronization and focuses on preventing data loss, quota storms, and silent failures.

## Design principles

1. **Unix philosophy**: `rclone` handles transfers and delta calculation; `systemd --user` handles scheduling and resource priority (`Nice=10`, `IOSchedulingClass=idle`); `gdrive-sync` enforces safety invariants and provides the CLI/TUI.
2. **Fail-closed by default**: any ambiguity (invalid config, missing sentinel, mass delete, quota limit, busy lock) aborts without touching user data.
3. **XDG declarative configuration**: plain-text config (`~/.config/gdrive-sync/`) and state (`~/.local/share/rclone/`), easily auditable and dotfile-friendly.
4. **Zero extra runtime dependencies**: pure Bash + `rclone >= 1.68`, `flock`, and `systemd` (`curl` and `notify-send` are optional).

## Module layout

```text
bin/gdrive-sync          # CLI entrypoint, config loader, command dispatcher
lib/
  i18n.sh                # Locale detection (en/es) and translation helpers
  core.sh                # Logging, notifications, config validation, flock, status/pause/resume
  sync.sh                # sync, dry-run, force/resync with trap-guarded timer recovery
  doctor.sh              # Read-only environment, auth, sentinel, and systemd diagnostics
  trash.sh               # Local trash (--backup-dir1) listing and path-safe restoration
  setup.sh               # Idempotent wizard automating rclone config create/update/reconnect
  menu.sh                # Pure-Bash interactive terminal menu
```

`bin/gdrive-sync` resolves `LIB_DIR` in order: `../lib` (repository), `../lib/gdrive-sync` (prefix install), and `~/.local/lib/gdrive-sync` (default user install).

## Key safety decisions

### 1. Dual sentinel (`--check-access` + `RCLONE_TEST`)
`rclone bisync --check-access` aborts before syncing if `RCLONE_TEST` is missing on either side. This prevents wiping local or remote files when a disk fails to mount or a path resolves to an empty directory.

### 2. Local trash (`--backup-dir1`) with retention
Files deleted from the remote are moved to `~/.local/share/rclone/trash/YYYY-MM-DD` instead of being permanently unlinked, and purged after `TRASH_RETENTION_DAYS` (default `30`). `gdrive-sync trash restore` validates relative paths against traversal (`..`, absolute paths, symlinks) and refuses to overwrite existing local files without `--force`.

### 3. No automatic `--resync` after failures
Running `--resync` blindly after a partial failure can re-download deleted files or duplicate conflicted copies. `cmd_sync` classifies failures in strict order:
1. `too many deletes` (>50% mass delete) → abort and require `gdrive-sync force`.
2. Quota/rate limit (`403`, `429`, `rateLimitExceeded`) → abort cleanly and retry next cycle.
3. Sentinel error (`access test failed` / `RCLONE_TEST`) → abort cleanly.
4. No prior state (`*.path1.lst` / `*.path1.lst-err` absent in `WORKDIR`) → run conservative initial `--resync`.
5. Any other failure → abort without `--resync`.

### 4. Lock discipline and timer recovery
- Scheduled runs use non-blocking `flock -n` and exit `0` if another sync is running.
- Manual overrides (`force` / `resync`) wait for any active sync with blocking `flock`, pause `gdrive-sync.timer` only if it was active, and register `trap restore_timer EXIT` so `Ctrl+C` or preflight failures never leave the timer disabled.

### 5. Configuration validation & credential hygiene
`validate_config` runs before lock acquisition or trash pruning: it requires `:` in `REMOTE`, positive integers for limits, and rejects empty, `/`, or `$HOME` values for `TRASH_BASE`. In `setup`, `client_secret` is read with `read -s`, cleared immediately after `rclone config`, and never written to stdout, stderr, config files, or logs.

## Testing & CI

- **Mocked integration suite** ([tests/run_tests.sh](../tests/run_tests.sh)): runs in isolated temporary directories with mocked `rclone`, `systemctl`, `curl`, and `notify-send`, covering config validation, locking, error classification, timer recovery, `doctor`, `dry-run`, `trash`, `setup`, `menu`, `i18n`, and `install.sh`/`uninstall.sh`.
- **CI** ([.github/workflows/lint.yml](../.github/workflows/lint.yml)): enforces `bash -n`, `shellcheck -x`, and runs the full suite across Ubuntu, Debian, Fedora, and Arch Linux containers.
