#!/usr/bin/env bash
# Suite de pruebas para bin/gdrive-sync usando mocks de rclone, systemctl, curl y notify-send.
# Sin dependencias externas (solo bash, flock y coreutils).
set -uo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SCRIPT="$REPO_DIR/bin/gdrive-sync"
ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT

PASS=0
FAIL=0
BG_PIDS=()

cleanup_bg() {
    local pid
    for pid in "${BG_PIDS[@]:-}"; do
        [[ -n "$pid" ]] && kill "$pid" 2>/dev/null
    done
    BG_PIDS=()
}

ok() { PASS=$((PASS + 1)); echo "  ok   - $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL - $1"; }

assert_eq() { # descripcion esperado obtenido
    if [[ "$2" == "$3" ]]; then ok "$1"; else ko "$1 (esperado '$2', obtenido '$3')"; fi
}

assert_calls_contain() { # descripcion patron
    if grep -qE -- "$2" "$T/mock/rclone.calls" 2>/dev/null; then ok "$1"; else ko "$1 (no se encontró '$2' en las llamadas a rclone)"; fi
}

assert_out_contains() { # descripcion patron  (busca en stdout+stderr de la última ejecución)
    if grep -qE -- "$2" "$T/stdout" "$T/stderr" 2>/dev/null; then ok "$1"; else ko "$1 (no se encontró '$2' en la salida)"; fi
}

assert_out_lacks() { # descripcion patron
    if grep -qE -- "$2" "$T/stdout" "$T/stderr" 2>/dev/null; then ko "$1 (se encontró '$2' en la salida)"; else ok "$1"; fi
}

assert_calls_lack() { # descripcion patron
    if grep -qE -- "$2" "$T/mock/rclone.calls" 2>/dev/null; then ko "$1 (se encontró '$2' en las llamadas a rclone)"; else ok "$1"; fi
}

# Crea un entorno aislado ($T) con mocks y configuración válida.
setup_env() {
    cleanup_bg
    T="$ROOT/$1"
    rm -rf "$T"
    mkdir -p "$T/mock/bin" "$T/home/GoogleDrive" "$T/config/gdrive-sync" "$T/run"

    cat > "$T/mock/bin/rclone" <<'MOCK'
#!/usr/bin/env bash
echo "$*" >> "$MOCK_DIR/rclone.calls"
case "${1:-}" in
    version) echo "rclone v${MOCK_RCLONE_VERSION:-1.74.0}"; exit 0 ;;
    listremotes) if [[ -z "${MOCK_NO_REMOTE:-}" || -f "$MOCK_DIR/remote_created" ]]; then echo "gdrive:"; fi; exit 0 ;;
    copyto) touch "$MOCK_DIR/sentinel_uploaded"; exit 0 ;;
    config)
        if [[ "${2:-}" == "create" ]]; then touch "$MOCK_DIR/remote_created"; exit 0; fi
        if [[ "${2:-}" == "update" || "${2:-}" == "reconnect" ]]; then exit 0; fi
        if [[ "${2:-}" == "show" ]]; then
            echo "[gdrive]"; echo "type = drive"
            [[ -n "${MOCK_NO_CLIENT_ID:-}" ]] || echo "client_id = id-propio.apps.googleusercontent.com"
            echo "client_secret = s3cr3t-value"
            echo "token = {\"access_token\":\"tok3n-value\"}"
            exit 0
        fi
        exit 0 ;;
    about) exit "${MOCK_ABOUT_EXIT:-0}" ;;
    lsf)
        if [[ -n "${MOCK_NO_SENTINEL:-}" && ! -f "$MOCK_DIR/sentinel_uploaded" ]]; then exit 3; fi
        echo "RCLONE_TEST"; exit 0 ;;
esac
lf=""; resync=false
args=("$@")
for ((i = 0; i < ${#args[@]}; i++)); do
    [[ "${args[i]}" == "--log-file" ]] && lf="${args[i+1]}"
    [[ "${args[i]}" == "--resync" ]] && resync=true
done
if $resync; then exit "${MOCK_RESYNC_EXIT:-0}"; fi
if [[ -n "${MOCK_ERR:-}" && -n "$lf" ]]; then echo "$MOCK_ERR" >> "$lf"; fi
exit "${MOCK_EXIT:-0}"
MOCK

    cat > "$T/mock/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
echo "$*" >> "$MOCK_DIR/systemctl.calls"
case "$*" in
    *is-active*) [[ -f "$MOCK_DIR/timer_active" ]]; exit $? ;;
    *" stop "*)  rm -f "$MOCK_DIR/timer_active" ;;
    *" start "*) touch "$MOCK_DIR/timer_active" ;;
    *" enable "*) touch "$MOCK_DIR/timer_active" ;;
esac
exit 0
MOCK

    printf '#!/usr/bin/env bash\nexit 0\n' > "$T/mock/bin/curl"
    printf '#!/usr/bin/env bash\nexit 0\n' > "$T/mock/bin/notify-send"
    chmod +x "$T"/mock/bin/*

    echo "- *.tmp" > "$T/config/gdrive-sync/filter.txt"
    echo "sentinel" > "$T/home/GoogleDrive/RCLONE_TEST"
    : > "$T/config/gdrive-sync/config.conf"
}

# Ejecuta gdrive-sync en el entorno aislado. Uso: run_sync [args...]; resultado en $RC.
run_sync() {
    RC=0
    env -i \
        PATH="$T/mock/bin:/usr/bin:/bin" \
        HOME="$T/home" \
        XDG_CONFIG_HOME="$T/config" \
        XDG_RUNTIME_DIR="$T/run" \
        LANG="${MOCK_LANG:-es_ES.UTF-8}" \
        GDRIVE_SYNC_LANG="${MOCK_GDRIVE_LANG:-}" \
        MOCK_DIR="$T/mock" \
        MOCK_ERR="${MOCK_ERR:-}" \
        MOCK_EXIT="${MOCK_EXIT:-0}" \
        MOCK_RESYNC_EXIT="${MOCK_RESYNC_EXIT:-0}" \
        MOCK_RCLONE_VERSION="${MOCK_RCLONE_VERSION:-1.74.0}" \
        MOCK_NO_REMOTE="${MOCK_NO_REMOTE:-}" \
        MOCK_NO_CLIENT_ID="${MOCK_NO_CLIENT_ID:-}" \
        MOCK_ABOUT_EXIT="${MOCK_ABOUT_EXIT:-0}" \
        MOCK_NO_SENTINEL="${MOCK_NO_SENTINEL:-}" \
        bash "$SCRIPT" "$@" > "$T/stdout" 2> "$T/stderr" || RC=$?
}

reset_mock_vars() {
    unset MOCK_LANG MOCK_GDRIVE_LANG MOCK_ERR MOCK_EXIT MOCK_RESYNC_EXIT MOCK_RCLONE_VERSION MOCK_NO_REMOTE MOCK_NO_CLIENT_ID MOCK_ABOUT_EXIT MOCK_NO_SENTINEL
}

# Simula un estado previo de bisync (evita la lógica de primera corrida).
with_prior_state() {
    mkdir -p "$T/home/.local/share/rclone/bisync_workdir"
    touch "$T/home/.local/share/rclone/bisync_workdir/test.path1.lst"
}

echo "== 1. Validación de config.conf inválido =="
reset_mock_vars
setup_env t1a; echo 'REMOTE="gdrive"' > "$T/config/gdrive-sync/config.conf"
run_sync; assert_eq "REMOTE sin ':' falla" 1 "$RC"; assert_calls_lack "no invoca rclone (REMOTE)" "bisync"

setup_env t1b; echo 'TRASH_BASE="/"' > "$T/config/gdrive-sync/config.conf"
run_sync; assert_eq "TRASH_BASE='/' falla" 1 "$RC"; assert_calls_lack "no invoca rclone (TRASH_BASE=/)" "bisync"

setup_env t1c; echo "TRASH_BASE=\"$T/home/\"" > "$T/config/gdrive-sync/config.conf"
run_sync; assert_eq "TRASH_BASE=\$HOME falla" 1 "$RC"

setup_env t1d; echo 'TRASH_RETENTION_DAYS="abc"' > "$T/config/gdrive-sync/config.conf"
run_sync; assert_eq "TRASH_RETENTION_DAYS no numérico falla" 1 "$RC"

setup_env t1e; echo 'TRANSFERS="0"' > "$T/config/gdrive-sync/config.conf"
run_sync; assert_eq "TRANSFERS=0 falla" 1 "$RC"

echo "== 2. Bloqueo concurrente =="
reset_mock_vars
setup_env t2; with_prior_state
( exec 9> "$T/run/rclone-gdrive.lock"; flock 9; sleep 10 ) &
BG_PIDS+=("$!")
sleep 0.5
run_sync
assert_eq "segunda instancia sale con 0" 0 "$RC"
assert_calls_lack "no invoca rclone con lock ocupado" "bisync"
cleanup_bg

echo "== 3. too many deletes =="
reset_mock_vars
setup_env t3; with_prior_state
MOCK_EXIT=1 MOCK_ERR="ERROR : Bisync aborted: too many deletes" run_sync
assert_eq "aborta con exit 1" 1 "$RC"
assert_calls_lack "no ejecuta --resync" "--resync"

echo "== 4. Error de cuota (403/429) =="
reset_mock_vars
for msg in "googleapi: Error 403: Rate Limit Exceeded, rateLimitExceeded" "Error 429: Too Many Requests"; do
    setup_env t4  # WORKDIR vacío a propósito
    MOCK_EXIT=1 MOCK_ERR="$msg" run_sync
    assert_eq "cuota ('$msg') aborta con exit 1" 1 "$RC"
    assert_calls_lack "cuota ('$msg') no ejecuta --resync con WORKDIR vacío" "--resync"
done

echo "== 5. Fallo de centinela =="
reset_mock_vars
setup_env t5  # WORKDIR vacío a propósito
MOCK_EXIT=1 MOCK_ERR="ERROR : Bisync critical error: check-access: access test failed, RCLONE_TEST not found" run_sync
assert_eq "aborta con exit 1" 1 "$RC"
assert_calls_lack "no ejecuta --resync con WORKDIR vacío" "--resync"

echo "== 6. Primera corrida =="
reset_mock_vars
setup_env t6
MOCK_EXIT=1 MOCK_ERR="ERROR : Bisync critical error: cannot find prior listings" run_sync
assert_eq "primera corrida termina con 0" 0 "$RC"
assert_calls_contain "ejecuta --resync" "--resync"

setup_env t6b; with_prior_state
MOCK_EXIT=1 MOCK_ERR="ERROR : fallo genérico" run_sync
assert_eq "fallo genérico con estado previo sale con 1" 1 "$RC"
assert_calls_lack "fallo genérico con estado previo no ejecuta --resync" "--resync"

echo "== 7. Restauración del timer en force/resync =="
reset_mock_vars
setup_env t7a; with_prior_state; touch "$T/mock/timer_active"
MOCK_EXIT=1 run_sync force <<< y
assert_eq "force propaga exit 1 de rclone" 1 "$RC"
assert_calls_contain "force pasa --force a rclone" "--force"
if [[ -f "$T/mock/timer_active" ]]; then ok "timer reactivado tras fallo de rclone"; else ko "timer NO reactivado tras fallo de rclone"; fi

setup_env t7b; touch "$T/mock/timer_active"; rm -f "$T/home/GoogleDrive/RCLONE_TEST"
run_sync resync <<< y
assert_eq "resync sin centinela sale con 1" 1 "$RC"
if [[ -f "$T/mock/timer_active" ]]; then ok "timer reactivado tras fallo de preflight"; else ko "timer NO reactivado tras fallo de preflight"; fi

setup_env t7c; with_prior_state
run_sync force <<< y
assert_eq "force exitoso sale con 0" 0 "$RC"
if grep -q " stop " "$T/mock/systemctl.calls" 2>/dev/null; then ko "no debe tocar el timer si estaba inactivo"; else ok "no toca el timer si estaba inactivo"; fi

setup_env t7d; with_prior_state; touch "$T/mock/timer_active"
run_sync force <<< n
assert_eq "cancelar sale con 0" 0 "$RC"
assert_calls_lack "cancelar no invoca rclone" "bisync"
if [[ -f "$T/mock/timer_active" ]]; then ok "cancelar no apaga el timer"; else ko "cancelar apagó el timer"; fi

echo "== 8. Flags de Google Drive opcionales =="
reset_mock_vars
setup_env t8a; with_prior_state
run_sync
assert_calls_contain "por defecto incluye --drive-export-formats" "--drive-export-formats docx,xlsx,pptx"
assert_calls_contain "por defecto incluye --drive-chunk-size" "--drive-chunk-size 64M"

setup_env t8b; with_prior_state
printf 'DRIVE_EXPORT_FORMATS=""\nDRIVE_CHUNK_SIZE=""\n' > "$T/config/gdrive-sync/config.conf"
run_sync
assert_eq "config vacía sincroniza con 0" 0 "$RC"
assert_calls_lack "vacío omite --drive-export-formats" "--drive-export-formats"
assert_calls_lack "vacío omite --drive-chunk-size" "--drive-chunk-size"

echo "== 9. version =="
reset_mock_vars
setup_env t9
run_sync --version
assert_eq "--version sale con 0" 0 "$RC"
assert_out_contains "muestra la versión" "^gdrive-sync [0-9]+\\.[0-9]+\\.[0-9]+$"

echo "== 10. dry-run =="
reset_mock_vars
setup_env t10; with_prior_state
run_sync dry-run
assert_eq "dry-run sale con 0" 0 "$RC"
assert_calls_contain "pasa --dry-run a rclone bisync" "bisync .*--dry-run"
assert_calls_lack "dry-run no ejecuta --resync" "--resync"

echo "== 11. doctor =="
reset_mock_vars
setup_env t11a
run_sync doctor
assert_eq "entorno sano sale con 0" 0 "$RC"
assert_out_contains "entorno sano reporta 0 fallos" "0 fallos críticos"
assert_out_lacks "doctor no imprime secretos" "s3cr3t-value|tok3n-value"
assert_calls_lack "doctor no ejecuta bisync" "bisync"

setup_env t11b
MOCK_NO_SENTINEL=1 run_sync doctor
assert_eq "falta RCLONE_TEST remoto sale con 1" 1 "$RC"
assert_out_contains "falta RCLONE_TEST remoto muestra [FAIL]" "\\[FAIL\\].*RCLONE_TEST"

setup_env t11c
MOCK_RCLONE_VERSION="1.60.1" run_sync doctor
assert_eq "rclone antiguo sale con 1" 1 "$RC"
assert_out_contains "rclone antiguo muestra [FAIL]" "\\[FAIL\\].*demasiado antiguo"

setup_env t11d
MOCK_NO_CLIENT_ID=1 run_sync doctor
assert_eq "sin client_id propio sale con 0" 0 "$RC"
assert_out_contains "sin client_id propio muestra [WARN]" "\\[WARN\\].*client_id compartido"
assert_out_lacks "sin client_id no imprime secretos" "s3cr3t-value|tok3n-value"

setup_env t11e
MOCK_NO_REMOTE=1 run_sync doctor
assert_eq "remote inexistente sale con 1" 1 "$RC"

setup_env t11f; echo 'REMOTE="gdrive"' > "$T/config/gdrive-sync/config.conf"
run_sync doctor
assert_eq "config inválida sale con 1" 1 "$RC"
assert_out_contains "config inválida muestra [FAIL]" "\\[FAIL\\].*REMOTE"

echo "== 12. trash =="
reset_mock_vars
setup_env t12a
run_sync trash list
assert_eq "papelera vacía sale con 0" 0 "$RC"
assert_out_contains "papelera vacía muestra aviso" "vacía"

setup_env t12b
TRASH="$T/home/.local/share/rclone/trash"
mkdir -p "$TRASH/2026-12-01/docs"; echo "contenido" > "$TRASH/2026-12-01/docs/nota.txt"
run_sync trash list
assert_eq "trash list sale con 0" 0 "$RC"
assert_out_contains "trash list muestra el archivo" "^2026-12-01/docs/nota.txt$"

run_sync trash restore 2026-12-01/docs/nota.txt
assert_eq "restore sale con 0" 0 "$RC"
if [[ "$(cat "$T/home/GoogleDrive/docs/nota.txt" 2>/dev/null)" == "contenido" ]]; then ok "restore deja el archivo en LOCAL_DIR"; else ko "restore no dejó el archivo en LOCAL_DIR"; fi
if [[ ! -e "$TRASH/2026-12-01/docs/nota.txt" ]]; then ok "restore retira el archivo de la papelera"; else ko "restore no retiró el archivo de la papelera"; fi

echo "contenido" > "$TRASH/2026-12-01/docs/nota.txt"; echo "version local" > "$T/home/GoogleDrive/docs/nota.txt"
run_sync trash restore 2026-12-01/docs/nota.txt
assert_eq "restore no sobreescribe sin --force (exit 1)" 1 "$RC"
if [[ "$(cat "$T/home/GoogleDrive/docs/nota.txt")" == "version local" ]]; then ok "archivo local intacto sin --force"; else ko "archivo local fue modificado sin --force"; fi
run_sync trash restore 2026-12-01/docs/nota.txt --force
assert_eq "restore --force sale con 0" 0 "$RC"
if [[ "$(cat "$T/home/GoogleDrive/docs/nota.txt")" == "contenido" ]]; then ok "--force sobreescribe"; else ko "--force no sobreescribió"; fi

for bad in "../evil" "2026-12-01/../../evil" "/etc/passwd" "2026-12-01/docs/../../x" "nota.txt" "2026-12-01"; do
    run_sync trash restore "$bad"
    assert_eq "restore rechaza ruta inválida '$bad'" 1 "$RC"
done
if [[ ! -e "$T/home/evil" && ! -e "$T/evil" ]]; then ok "no se escribió fuera de LOCAL_DIR"; else ko "se escribió fuera de LOCAL_DIR"; fi

echo "== 13. setup =="
reset_mock_vars
SECRET="GOCSPX-sup3rsecret"
setup_env t13a
MOCK_NO_REMOTE=1 MOCK_NO_SENTINEL=1 run_sync setup <<< $'\ny\nn\nid-test.apps.googleusercontent.com\n'"$SECRET"$'\ny'
assert_eq "setup remote nuevo sale con 0" 0 "$RC"
assert_calls_contain "crea el remote con client_id propio" "config create gdrive drive scope=drive client_id=id-test.apps.googleusercontent.com client_secret="
assert_calls_lack "navegador local: no usa config_is_local=false" "config_is_local=false"
assert_calls_contain "sube el centinela al remoto" "copyto .*RCLONE_TEST gdrive:RCLONE_TEST"
assert_out_lacks "setup no imprime el client_secret" "$SECRET"
if grep -rqF "$SECRET" "$T/home/.local" "$T/config" 2>/dev/null; then ko "client_secret quedó escrito en logs/config"; else ok "client_secret no se escribe en logs ni config"; fi
# shellcheck disable=SC2016
if grep -q '^LOCAL_DIR="\$HOME/GoogleDrive"$' "$T/config/gdrive-sync/config.conf"; then ok "guarda LOCAL_DIR en config.conf"; else ko "no guardó LOCAL_DIR en config.conf"; fi

setup_env t13b
MOCK_NO_REMOTE=1 run_sync setup <<< $'\ny\nn\nid-test\n'"$SECRET"$'\nn'
assert_eq "setup headless sale con 0" 0 "$RC"
assert_calls_contain "headless pasa config_is_local=false" "config_is_local=false"

setup_env t13c
MOCK_NO_REMOTE=1 run_sync setup <<< $'\nn\ny'
assert_eq "setup con client_id compartido sale con 0" 0 "$RC"
assert_calls_lack "client_id compartido no envía client_secret" "client_secret="

setup_env t13d
run_sync setup <<< $'\n2\nn\nid-nuevo\n'"$SECRET"
assert_eq "migrar a client_id propio sale con 0" 0 "$RC"
assert_calls_contain "ejecuta config update" "config update gdrive client_id=id-nuevo client_secret="
assert_calls_contain "ejecuta config reconnect" "config reconnect gdrive:"
assert_out_lacks "migración no imprime el client_secret" "$SECRET"

setup_env t13e
run_sync setup <<< $'\n1'
assert_eq "setup idempotente sale con 0" 0 "$RC"
assert_calls_lack "idempotente no ejecuta config create" "config create"
assert_calls_lack "idempotente no sube el centinela" "copyto"

setup_env t13f
run_sync setup <<< "$T/home/Nube"$'\n1'
assert_eq "setup con carpeta personalizada sale con 0" 0 "$RC"
if [[ -f "$T/home/Nube/RCLONE_TEST" ]]; then ok "crea la carpeta y el centinela local"; else ko "no creó la carpeta/centinela local"; fi
# shellcheck disable=SC2016
if grep -q '^LOCAL_DIR="\$HOME/Nube"$' "$T/config/gdrive-sync/config.conf"; then ok "guarda la carpeta personalizada"; else ko "no guardó la carpeta personalizada"; fi

setup_env t13g
run_sync setup <<< $'relativa/ruta'
assert_eq "ruta relativa es rechazada" 1 "$RC"

setup_env t13h
mkdir -p "$T/config/systemd/user"; touch "$T/config/systemd/user/gdrive-sync.timer"
run_sync setup <<< $'\n1\ny'
assert_eq "setup con activación de timer sale con 0" 0 "$RC"
if grep -q "enable --now gdrive-sync.timer" "$T/mock/systemctl.calls"; then ok "activa el timer"; else ko "no activó el timer"; fi

setup_env t13i
MOCK_NO_REMOTE=1 run_sync setup <<< $'\ny\nn\n\n'
assert_eq "credenciales vacías abortan con 1" 1 "$RC"
assert_calls_lack "credenciales vacías no ejecutan config create" "config create"

echo "== 14. menu =="
reset_mock_vars
setup_env t14a
run_sync menu <<< $'2\n0'
assert_eq "menu -> doctor -> salir sale con 0" 0 "$RC"
assert_out_contains "menu ejecuta doctor" "Resumen: "

setup_env t14b; with_prior_state
run_sync menu <<< $'4\n0'
assert_eq "menu -> dry-run -> salir sale con 0" 0 "$RC"
assert_calls_contain "menu ejecuta dry-run" "bisync .*--dry-run"

setup_env t14c; with_prior_state
MOCK_EXIT=1 run_sync menu <<< $'4\n2\n0'
assert_eq "menu sobrevive a un fallo interno y sale con 0" 0 "$RC"
assert_out_contains "menu continúa tras el fallo (corre doctor)" "Resumen: "

setup_env t14d
run_sync menu < /dev/null
assert_eq "EOF inmediato sale con 0" 0 "$RC"

setup_env t14e
run_sync menu <<< $'8\n1\n0\n0'
assert_eq "menu de exclusiones sale con 0" 0 "$RC"
if grep -qxF -- '- **/node_modules/**' "$T/config/gdrive-sync/filter.txt"; then ok "activa la exclusión"; else ko "no activó la exclusión"; fi
assert_out_contains "avisa que se requiere resync" "gdrive-sync resync"
run_sync menu <<< $'8\n1\n0\n0'
if grep -qxF -- '- **/node_modules/**' "$T/config/gdrive-sync/filter.txt"; then ko "no desactivó la exclusión"; else ok "desactiva la exclusión"; fi
if grep -qxF -- '- *.tmp' "$T/config/gdrive-sync/filter.txt"; then ok "conserva el resto de reglas"; else ko "perdió reglas existentes"; fi

setup_env t14f
run_sync menu <<< $'99\n0'
assert_eq "opción inválida no rompe el menú" 0 "$RC"
assert_out_contains "avisa opción inválida" "Opción inválida"

echo "== 15. i18n (en / es) =="
reset_mock_vars
setup_env t15a
MOCK_LANG="en_US.UTF-8" run_sync help
assert_eq "help en inglés sale con 0" 0 "$RC"
assert_out_contains "help en inglés usa Usage:" "^Usage: gdrive-sync"

MOCK_LANG="en_US.UTF-8" run_sync doctor
assert_eq "doctor en inglés sale con 0" 0 "$RC"
assert_out_contains "doctor en inglés muestra Summary" "Summary: 0 critical failures"

MOCK_LANG="en_US.UTF-8" run_sync trash list
assert_out_contains "trash en inglés muestra empty" "Local trash is empty"

MOCK_LANG="en_US.UTF-8" run_sync menu <<< $'0'
assert_eq "menu en inglés sale con 0" 0 "$RC"
assert_out_contains "menu en inglés muestra Setup wizard" "Setup wizard"
assert_out_contains "menu en inglés muestra Exit" "Exit"

MOCK_LANG="C" run_sync help
assert_out_contains "locale C usa inglés" "^Usage: gdrive-sync"

MOCK_LANG="es_MX.UTF-8" run_sync help
assert_out_contains "es_MX usa español" "^Uso: gdrive-sync"

MOCK_LANG="es_MX.UTF-8" MOCK_GDRIVE_LANG="en" run_sync help
assert_out_contains "GDRIVE_SYNC_LANG=en sobreescribe locale es" "^Usage: gdrive-sync"

echo "== 16. install.sh y uninstall.sh =="
reset_mock_vars
setup_env t16a
rm -rf "$T/home/GoogleDrive" "$T/config/gdrive-sync"
RC=0
env -i PATH="$T/mock/bin:/usr/bin:/bin" HOME="$T/home" XDG_CONFIG_HOME="$T/config" MOCK_DIR="$T/mock" MOCK_RCLONE_VERSION="1.60.0" bash "$REPO_DIR/install.sh" >/dev/null 2>&1 || RC=$?
assert_eq "install.sh rechaza rclone < 1.68" 1 "$RC"

setup_env t16b
rm -rf "$T/home/GoogleDrive" "$T/config/gdrive-sync"
RC=0
env -i PATH="$T/mock/bin:/usr/bin:/bin" HOME="$T/home" XDG_CONFIG_HOME="$T/config" MOCK_DIR="$T/mock" MOCK_RCLONE_VERSION="1.74.0" bash "$REPO_DIR/install.sh" >/dev/null 2>&1 || RC=$?
assert_eq "install.sh con rclone >= 1.68 sale con 0" 0 "$RC"
if [[ -x "$T/home/.local/bin/gdrive-sync" ]]; then ok "instala binario ejecutable"; else ko "no instaló binario ejecutable"; fi
if [[ -f "$T/home/.local/lib/gdrive-sync/core.sh" && -f "$T/home/.local/lib/gdrive-sync/menu.sh" ]]; then ok "instala módulos en ~/.local/lib/gdrive-sync"; else ko "no instaló módulos"; fi
if [[ -f "$T/config/gdrive-sync/config.conf" && -f "$T/config/gdrive-sync/filter.txt" ]]; then ok "instala config y filtros"; else ko "no instaló config o filtros"; fi
if [[ -f "$T/config/systemd/user/gdrive-sync.service" && -f "$T/config/systemd/user/gdrive-sync.timer" ]]; then ok "instala unidades systemd"; else ko "no instaló unidades systemd"; fi
if [[ -f "$T/home/GoogleDrive/RCLONE_TEST" ]]; then ok "crea RCLONE_TEST local"; else ko "no creó RCLONE_TEST local"; fi

inst_ver="$(env -i PATH="$T/mock/bin:/usr/bin:/bin" HOME="$T/home" XDG_CONFIG_HOME="$T/config" "$T/home/.local/bin/gdrive-sync" --version 2>/dev/null || true)"
assert_eq "binario instalado reporta versión 1.2.0" "gdrive-sync 1.2.0" "$inst_ver"

RC=0
env -i PATH="$T/mock/bin:/usr/bin:/bin" HOME="$T/home" XDG_CONFIG_HOME="$T/config" MOCK_DIR="$T/mock" bash "$REPO_DIR/uninstall.sh" >/dev/null 2>&1 || RC=$?
assert_eq "uninstall.sh sale con 0" 0 "$RC"
if [[ ! -e "$T/home/.local/bin/gdrive-sync" && ! -e "$T/home/.local/lib/gdrive-sync" ]]; then ok "uninstall elimina binario y módulos"; else ko "uninstall dejó binario o módulos"; fi
if [[ ! -e "$T/config/systemd/user/gdrive-sync.service" && ! -e "$T/config/systemd/user/gdrive-sync.timer" ]]; then ok "uninstall elimina unidades systemd"; else ko "uninstall dejó unidades systemd"; fi
if [[ -f "$T/home/GoogleDrive/RCLONE_TEST" && -f "$T/config/gdrive-sync/config.conf" ]]; then ok "uninstall conserva archivos y config"; else ko "uninstall borró archivos o config"; fi

cleanup_bg
echo
echo "Resultado: $PASS pasaron, $FAIL fallaron"
[[ "$FAIL" -eq 0 ]]
