#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_DIR="$HOME/.local/bin"
OLD_LIB_DIR="$HOME/.local/lib/gdrive-sync"
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/gdrive-sync"
SYSTEMD_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
LOCAL_DIR="$HOME/GoogleDrive"
VERSION="2.1.1"

echo "=== Instalador de rclone-gdrive-sync v${VERSION} ==="

# 1. Verificar dependencias obligatorias
missing=()
for cmd in rclone systemctl; do
    if ! command -v "$cmd" &>/dev/null; then
        missing+=("$cmd")
    fi
done

if [[ ${#missing[@]} -gt 0 ]]; then
    echo "Faltan dependencias requeridas: ${missing[*]}"
    echo "Instálalas según tu distribución:"
    echo "  Arch / CachyOS : sudo pacman -S rclone systemd"
    echo "  Ubuntu / Debian: sudo apt install rclone systemd"
    echo "  Fedora         : sudo dnf install rclone systemd"
    exit 1
fi

# Versión mínima de rclone (>= 1.68 para --recover y --resilient)
rclone_ver="$(rclone version 2>/dev/null | head -n 1 | sed -E 's/^rclone v?//')"
rclone_major="${rclone_ver%%.*}"
rclone_rest="${rclone_ver#*.}"
rclone_minor="${rclone_rest%%.*}"
if ! [[ "$rclone_major" =~ ^[0-9]+$ && "$rclone_minor" =~ ^[0-9]+$ ]]; then
    echo "Aviso: no se pudo determinar la versión de rclone ('$rclone_ver'). Se requiere >= 1.68."
elif (( rclone_major < 1 || (rclone_major == 1 && rclone_minor < 68) )); then
    echo "Error: rclone $rclone_ver es demasiado antiguo (se requiere >= 1.68 para --recover y --resilient)."
    echo "Actualiza con: curl https://rclone.org/install.sh | sudo bash"
    exit 1
fi

if ! command -v notify-send &>/dev/null; then
    echo "Aviso: notify-send no encontrado (opcional: notificaciones de escritorio)."
fi

# 2. Instalar o compilar binario estático
mkdir -p "$BIN_DIR"
if [[ -f "$REPO_DIR/gdrive-sync" && -x "$REPO_DIR/gdrive-sync" ]]; then
    cp "$REPO_DIR/gdrive-sync" "$BIN_DIR/gdrive-sync"
    chmod +x "$BIN_DIR/gdrive-sync"
    echo "[OK] Binario precompilado instalado en $BIN_DIR/gdrive-sync"
else
    if ! command -v go &>/dev/null; then
        echo "Error: no hay binario precompilado ni 'go' instalado para compilar." >&2
        echo "Instala Go o descarga un binario desde GitHub Releases." >&2
        exit 1
    fi
    (
        cd "$REPO_DIR"
        CGO_ENABLED=0 go build -ldflags "-s -w -X main.Version=${VERSION}" -o "$BIN_DIR/gdrive-sync.tmp.$$" ./cmd/gdrive-sync
    )
    mv -f "$BIN_DIR/gdrive-sync.tmp.$$" "$BIN_DIR/gdrive-sync"
    chmod +x "$BIN_DIR/gdrive-sync"
    echo "[OK] Binario compilado e instalado en $BIN_DIR/gdrive-sync"
fi

# Limpiar módulos Bash heredados de v1.x si existían
if [[ -d "$OLD_LIB_DIR" ]]; then
    rm -rf "$OLD_LIB_DIR"
    echo "[OK] Módulos antiguos eliminados ($OLD_LIB_DIR)"
fi

# 3. Instalar configuración (sin sobreescribir si ya existe)
mkdir -p "$CONFIG_DIR"
if [[ ! -f "$CONFIG_DIR/config.conf" ]]; then
    cp "$REPO_DIR/config/config.conf.example" "$CONFIG_DIR/config.conf"
    echo "[OK] Configuración creada en $CONFIG_DIR/config.conf"
else
    echo "[--] Se conservó $CONFIG_DIR/config.conf existente"
fi

if [[ ! -f "$CONFIG_DIR/filter.txt" ]]; then
    cp "$REPO_DIR/config/filter.txt.example" "$CONFIG_DIR/filter.txt"
    echo "[OK] Filtros creados en $CONFIG_DIR/filter.txt"
else
    echo "[--] Se conservó $CONFIG_DIR/filter.txt existente"
fi

# 4. Instalar unidades systemd --user
mkdir -p "$SYSTEMD_DIR"
cp "$REPO_DIR/systemd/gdrive-sync.service" "$SYSTEMD_DIR/gdrive-sync.service"
cp "$REPO_DIR/systemd/gdrive-sync.timer" "$SYSTEMD_DIR/gdrive-sync.timer"
systemctl --user daemon-reload 2>/dev/null || true
echo "[OK] Unidades systemd instaladas"

# 5. Preparar carpeta local y archivo centinela
if [[ -f "$CONFIG_DIR/config.conf" ]]; then
    configured_dir="$(bash -c 'source "$1" >/dev/null 2>&1; printf %s "${LOCAL_DIR:-}"' _ "$CONFIG_DIR/config.conf" || true)"
    if [[ -n "$configured_dir" ]]; then
        LOCAL_DIR="$configured_dir"
    fi
fi
mkdir -p "$LOCAL_DIR"
if [[ ! -f "$LOCAL_DIR/RCLONE_TEST" ]]; then
    echo "# Archivo centinela para rclone bisync --check-access. No borrar." > "$LOCAL_DIR/RCLONE_TEST"
    echo "[OK] Centinela creado en $LOCAL_DIR/RCLONE_TEST"
else
    echo "[--] Ya existe $LOCAL_DIR/RCLONE_TEST"
fi

cat << 'EOF'

=== Siguientes pasos ===
1. Asegúrate de que ~/.local/bin esté en tu PATH.
2. Ejecuta el asistente interactivo (o abre 'gdrive-sync menu'):
     gdrive-sync setup
3. Verifica que todo esté listo:
     gdrive-sync doctor
EOF

case ":$PATH:" in
    *":$BIN_DIR:"*) ;;
    *)
        echo
        echo "AVISO: $BIN_DIR no está en tu PATH. Agrégalo para poder usar 'gdrive-sync'."
        ;;
esac
