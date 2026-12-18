#!/usr/bin/env bash
set -euo pipefail

BIN_PATH="$HOME/.local/bin/gdrive-sync"
LIB_DIR="$HOME/.local/lib/gdrive-sync"
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/gdrive-sync"
SYSTEMD_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"

echo "=== Desinstalador de rclone-gdrive-sync ==="

systemctl --user stop gdrive-sync.timer gdrive-sync.service 2>/dev/null || true
systemctl --user disable gdrive-sync.timer 2>/dev/null || true

rm -f "$BIN_PATH"
rm -rf "$LIB_DIR"
rm -f "$SYSTEMD_DIR/gdrive-sync.service" "$SYSTEMD_DIR/gdrive-sync.timer"
systemctl --user daemon-reload 2>/dev/null || true

echo "[OK] Binario, módulos y unidades systemd eliminados."
echo "[--] Tus archivos en ~/GoogleDrive y tu configuración en $CONFIG_DIR se conservaron intactos."
