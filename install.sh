#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_DIR="$HOME/.local/bin"
LIB_DIR="$HOME/.local/lib/gdrive-sync"
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/gdrive-sync"
SYSTEMD_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
LOCAL_DIR="$HOME/GoogleDrive"

echo "=== Instalador de rclone-gdrive-sync ==="

# 1. Verificar dependencias obligatorias
missing=()
for cmd in rclone flock systemctl; do
    if ! command -v "$cmd" &>/dev/null; then
        missing+=("$cmd")
    fi
done

if [[ ${#missing[@]} -gt 0 ]]; then
    echo "Faltan dependencias requeridas: ${missing[*]}"
    echo "Instálalas según tu distribución:"
    echo "  Arch / CachyOS : sudo pacman -S rclone util-linux systemd"
    echo "  Ubuntu / Debian: sudo apt install rclone util-linux systemd"
    echo "  Fedora         : sudo dnf install rclone util-linux systemd"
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

for opt in curl notify-send; do
    if ! command -v "$opt" &>/dev/null; then
        echo "Aviso: dependencia opcional no encontrada ($opt). Algunas funciones (chequeo de red / notificaciones) se omitirán."
    fi
done

# 2. Instalar binario
mkdir -p "$BIN_DIR"
cp "$REPO_DIR/bin/gdrive-sync" "$BIN_DIR/gdrive-sync"
chmod +x "$BIN_DIR/gdrive-sync"
echo "[OK] Binario instalado en $BIN_DIR/gdrive-sync"

mkdir -p "$LIB_DIR"
cp "$REPO_DIR"/lib/*.sh "$LIB_DIR/"
echo "[OK] Módulos instalados en $LIB_DIR"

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
systemctl --user daemon-reload
echo "[OK] Unidades systemd instaladas y recargadas"

# 5. Preparar carpeta local y archivo centinela
if [[ -f "$CONFIG_DIR/config.conf" ]]; then
    # Respetar LOCAL_DIR si el usuario ya lo personalizó
    configured_dir="$(bash -c 'source "$1" >/dev/null 2>&1; printf %s "${LOCAL_DIR:-}"' _ "$CONFIG_DIR/config.conf")"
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
2. Configura tu remote en rclone llamado "gdrive" (recomendado usar tu propio client_id):
     rclone config
3. Sube el archivo centinela a tu remote (obligatorio para --check-access):
     rclone copyto ~/GoogleDrive/RCLONE_TEST gdrive:RCLONE_TEST
4. Ejecuta la primera sincronización manual:
     gdrive-sync
5. Activa el timer automático cada 15 minutos:
     systemctl --user enable --now gdrive-sync.timer
6. (Opcional) Mantener el timer activo sin sesión gráfica:
     sudo loginctl enable-linger "$USER"
EOF

case ":$PATH:" in
    *":$BIN_DIR:"*) ;;
    *)
        echo
        echo "AVISO: $BIN_DIR no está en tu PATH. Agrégalo para poder usar 'gdrive-sync'."
        ;;
esac
