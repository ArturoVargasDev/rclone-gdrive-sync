**English** | [Español](README.es.md)

# rclone-gdrive-sync

[![Lint and Test](https://github.com/ArturoVargasDev/rclone-gdrive-sync/actions/workflows/lint.yml/badge.svg)](https://github.com/ArturoVargasDev/rclone-gdrive-sync/actions/workflows/lint.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Free, reliable, safety-first two-way sync between Linux and Google Drive (or other `rclone` remotes) powered by `rclone bisync` + `systemd --user`.

Built to fill the gap of free, stable Google Drive clients on Linux without risking data loss from network drops, API rate limits, or accidental deletes. Includes an automated setup wizard (`setup`), read-only diagnostics (`doctor`), a terminal menu (`menu`), and automatic bilingual output (English / Spanish).

![gdrive-sync demo](docs/demo.gif)

## Safety features

- **Automatic local trash (`--backup-dir1`)**: files deleted from the remote are moved to `~/.local/share/rclone/trash/YYYY-MM-DD` and kept for 30 days before purging. List and restore them with `gdrive-sync trash`.
- **Sentinel file (`--check-access`)**: requires `RCLONE_TEST` on both sides; if a drive fails to mount or a path appears empty, sync aborts before deleting anything.
- **Mass-delete protection (`>50%`)**: if more than 50% of files are deleted or moved at once, `bisync` aborts and notifies you to confirm manually with `gdrive-sync force`.
- **No destructive auto `--resync`**: `--resync` only runs on the very first run (when no prior state exists). Network, sentinel, or quota (`403`/`429`) errors never overwrite or re-download deleted files.
- **Built-in resilience**: uses `--resilient --recover --max-lock 2h`, pre-flight internet check, `flock` before log rotation, and desktop notifications (`notify-send`).
- **Low system impact**: the `systemd` service runs with `Nice=10`, `IOSchedulingClass=idle`, and `TimeoutStartSec=2h`.

## Requirements

- `rclone` (`>= 1.68` for `--recover` and `--resilient`)
- `systemd` (user session)
- Optional: `libnotify` (`notify-send` for desktop notifications) and `go >= 1.24` (only if building from source)

## Installation

### Option A — Package / Binary (GitHub Releases)
Download the `.deb`, `.rpm`, or `.tar.gz` for `amd64` / `arm64` from [Releases](https://github.com/ArturoVargasDev/rclone-gdrive-sync/releases):

```bash
# Debian / Ubuntu
sudo apt install ./rclone-gdrive-sync_*_amd64.deb

# Fedora
sudo dnf install ./rclone-gdrive-sync_*_amd64.rpm
```

### Option B — Arch / CachyOS (PKGBUILD)
```bash
git clone https://github.com/ArturoVargasDev/rclone-gdrive-sync.git
cd rclone-gdrive-sync/packaging/aur && makepkg -si
```

### Option C — From source
```bash
git clone https://github.com/ArturoVargasDev/rclone-gdrive-sync.git
cd rclone-gdrive-sync
./install.sh
```

Compiles a single static Go binary to `~/.local/bin/gdrive-sync`, copies config templates to `~/.config/gdrive-sync/` (without overwriting existing files), and installs user units to `~/.config/systemd/user/`.

## Configure Google Drive (100% free, no credit card)

> **Shortcut:** `gdrive-sync setup` automates steps 6–8 (creates/updates the remote via `rclone config create`, uploads `RCLONE_TEST`, and enables the timer) while reading `client_secret` with hidden input. Creating the project and OAuth credentials in Google Cloud (steps 1–5) is still done in the browser.

Using `rclone`'s shared `client_id` often triggers `403 RATE_LIMIT_EXCEEDED` errors and will be restricted further starting April 2027. Creating your own in Google Cloud Console is free and requires no billing:

1. Open [Google Cloud Console](https://console.cloud.google.com/) and create a new project (e.g. `rclone-personal`).
2. Go to **APIs & Services → Library**, search for **Google Drive API**, and click **Enable**.
3. Go to **Google Auth Platform → Branding**:
   - **App name**: `Rclone` (or any name you prefer)
   - **User support email** and **Developer contact**: your Gmail address
   - **App logo**: leave **empty**
   - **Application home page**: e.g. `https://rclone.org`
   - **Privacy policy link**: e.g. `https://rclone.org/privacy/`
   - **Authorized domains**: add the domain used above (e.g. `rclone.org`) and save.
4. Go to **Google Auth Platform → Audience**, choose **External**, and click **Publish App** so tokens do not expire every 7 days (app verification is not required).
5. Go to **Google Auth Platform → Clients → + Create Client**, choose **Desktop app**, and copy your **Client ID** and **Client Secret**.
6. Run the automated setup wizard:
   ```bash
   gdrive-sync setup
   ```
   *(Or do it manually: `rclone config`, upload `rclone copyto ~/GoogleDrive/RCLONE_TEST gdrive:RCLONE_TEST`, and enable the timer with `systemctl --user enable --now gdrive-sync.timer`).*
7. (Optional) Keep the timer running even when logged out:
   ```bash
   sudo loginctl enable-linger "$USER"
   ```

## Daily usage

```bash
gdrive-sync menu      # Interactive terminal menu (setup, doctor, sync, trash, exclusions...)
gdrive-sync setup     # Wizard: local folder, Google Drive remote (custom client_id), sentinel & timer
gdrive-sync           # Run incremental sync immediately
gdrive-sync doctor    # Read-only check (dependencies, config, remote, sentinel, systemd; supports --json)
gdrive-sync dry-run   # Simulate sync without modifying files
gdrive-sync folders   # Choose specific Drive folders to sync (selective sync TUI)
gdrive-sync trash list                        # List files in local trash
gdrive-sync trash restore YYYY-MM-DD/path     # Restore a file (pass --force to overwrite)
gdrive-sync version   # Show version
gdrive-sync status    # Show systemd timer status and recent log lines
gdrive-sync pause     # Pause automatic sync
gdrive-sync resume    # Resume automatic sync
gdrive-sync logs      # Follow log output in real time (tail -F)
gdrive-sync force     # Safely confirm mass delete/change (>50%) with --force
gdrive-sync resync    # Run manual --resync safely pausing the timer
```

## Customization

Edit `~/.config/gdrive-sync/config.conf` to adjust:
- `LOCAL_DIR` (default `~/GoogleDrive`)
- `REMOTE` (default `gdrive:`, works with any `rclone` remote)
- `TRASH_RETENTION_DAYS` (default `30`)
- `TPSLIMIT`, `TRANSFERS`, `CHECKERS`, `ENABLE_NOTIFICATIONS`
- `GDRIVE_SYNC_LANG` (`"es"` or `"en"`; empty auto-detects your system locale)

Edit `~/.config/gdrive-sync/filter.txt` (or toggle common exclusions in `gdrive-sync menu`) and remember to run `gdrive-sync resync` after changing filters.

## Uninstall

```bash
./uninstall.sh
```

Stops and removes the binary, modules, and `systemd` units while keeping your files in `~/GoogleDrive` and configuration in `~/.config/gdrive-sync/` untouched.

## Troubleshooting

- **First run**: simply run `gdrive-sync` (or `gdrive-sync menu`) to launch the guided setup.
- **Mass delete protection (`>50%`)**: if intentional, confirm with `gdrive-sync force`.
- **Expired token / 403 rate limits**: run `gdrive-sync setup` and choose option 2 or 3.
- **Recover deleted files**: run `gdrive-sync menu` → *Local trash*, or `gdrive-sync trash restore YYYY-MM-DD/path`.

## Architecture

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for module layout, safety invariants, and failure handling.

## License

[MIT](LICENSE)
