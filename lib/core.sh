# shellcheck shell=bash
# Núcleo compartido: logging, validación, preflight, lock y comandos de estado.

log() {
    local line
    line="$(date '+%Y/%m/%d %H:%M:%S') $1 : $2"
    mkdir -p "$(dirname "$LOG_FILE")" 2>/dev/null || true
    echo "$line" >> "$LOG_FILE" 2>/dev/null || true
    if [[ -t 2 ]]; then
        echo "$line" >&2
    fi
}

notify() {
    if [[ "$ENABLE_NOTIFICATIONS" == "true" ]] && command -v notify-send &>/dev/null; then
        notify-send -u "$1" -a "Google Drive Sync" "$2" "$3" 2>/dev/null || true
    fi
}

build_common_args() {
    COMMON_ARGS=(
        --workdir "$WORKDIR"
        --create-empty-src-dirs
        --compare "size,modtime"
        --fast-list
        --conflict-resolve newer
        --conflict-loser num
        --filter-from "$FILTER_FILE"
        --check-access
        --resilient
        --recover
        --max-lock 2h
        --backup-dir1 "$TRASH_DIR"
        --log-level INFO
        --log-file "$LOG_FILE"
    )
    if [[ -n "$DRIVE_EXPORT_FORMATS" ]]; then
        COMMON_ARGS+=(--drive-export-formats "$DRIVE_EXPORT_FORMATS")
    fi
    if [[ -n "$DRIVE_CHUNK_SIZE" ]]; then
        COMMON_ARGS+=(--drive-chunk-size "$DRIVE_CHUNK_SIZE")
    fi
}

fail_config() {
    log "ERROR" "$(tr_msg "Configuración inválida" "Invalid configuration"): $1"
    notify critical "$(tr_msg "Google Drive Sync falló" "Google Drive Sync failed")" "$(tr_msg "Configuración inválida" "Invalid configuration"): $1"
    exit 1
}

validate_config() {
    [[ -n "$LOCAL_DIR" ]] || fail_config "LOCAL_DIR está vacío"
    [[ "$REMOTE" == *:* ]] || fail_config "REMOTE debe contener ':' (ej. gdrive:)"
    [[ "$TRASH_RETENTION_DAYS" =~ ^[0-9]+$ ]] || fail_config "TRASH_RETENTION_DAYS debe ser un entero >= 0"

    local var
    for var in LOG_MAX_BYTES TPSLIMIT TPSLIMIT_BURST TRANSFERS CHECKERS; do
        [[ "${!var}" =~ ^[1-9][0-9]*$ ]] || fail_config "$var debe ser un entero positivo"
    done

    local trash_norm="${TRASH_BASE%/}" home_norm="${HOME%/}"
    if [[ -z "$trash_norm" || "$trash_norm" == "$home_norm" ]]; then
        fail_config "TRASH_BASE no puede ser vacío, / ni \$HOME"
    fi
}

check_required_commands() {
    local cmd
    for cmd in rclone flock; do
        if ! command -v "$cmd" &>/dev/null; then
            log "ERROR" "$(tr_msg "Comando requerido no encontrado" "Required command not found"): $cmd"
            notify critical "$(tr_msg "Google Drive Sync falló" "Google Drive Sync failed")" "$(tr_msg "Falta el comando requerido" "Missing required command"): $cmd"
            exit 1
        fi
    done
}

preflight_checks() {
    local check_net="${1:-true}"

    if [[ ! -d "$LOCAL_DIR" ]]; then
        log "ERROR" "$(tr_msg "No existe el directorio local" "Local directory does not exist"): $LOCAL_DIR"
        notify critical "$(tr_msg "Google Drive Sync falló" "Google Drive Sync failed")" "$(tr_msg "No existe el directorio local" "Local directory does not exist"): $LOCAL_DIR"
        exit 1
    fi

    if [[ ! -f "$LOCAL_DIR/RCLONE_TEST" ]]; then
        log "ERROR" "$(tr_msg "Falta el archivo centinela $LOCAL_DIR/RCLONE_TEST; abortando por seguridad." "Missing sentinel $LOCAL_DIR/RCLONE_TEST; aborting for safety.")"
        notify critical "$(tr_msg "Google Drive Sync abortado" "Google Drive Sync aborted")" "$(tr_msg "Falta RCLONE_TEST en $LOCAL_DIR" "Missing RCLONE_TEST in $LOCAL_DIR")"
        exit 1
    fi

    if [[ ! -f "$FILTER_FILE" ]]; then
        log "ERROR" "$(tr_msg "No existe el archivo de filtros" "Filter file does not exist"): $FILTER_FILE"
        notify critical "$(tr_msg "Google Drive Sync falló" "Google Drive Sync failed")" "$(tr_msg "No existe" "Missing") $FILTER_FILE"
        exit 1
    fi

    if [[ "$check_net" == "true" ]] && command -v curl &>/dev/null; then
        if ! curl -fsS --max-time 5 https://clients3.google.com/generate_204 -o /dev/null; then
            log "INFO " "$(tr_msg "Sin conexión a internet, omitiendo corrida." "No internet connection, skipping run.")"
            exit 0
        fi
    fi
}

acquire_lock_and_prepare() {
    local wait_for_lock="${1:-false}"
    mkdir -p "$(dirname "$LOG_FILE")" "$WORKDIR" "$TRASH_BASE"

    exec 9>"$LOCK_FILE"
    if ! flock -n 9; then
        if [[ "$wait_for_lock" == "true" ]]; then
            tr_echo "Esperando a que termine la sincronización en curso..." "Waiting for ongoing sync to finish..." >&2
            flock 9
        else
            log "INFO " "$(tr_msg "Instancia anterior en ejecución, saliendo." "Previous instance running, exiting.")"
            exit 0
        fi
    fi

    if [[ -f "$LOG_FILE" && $(stat -c%s "$LOG_FILE") -gt $LOG_MAX_BYTES ]]; then
        tail -n 500 "$LOG_FILE" > "${LOG_FILE}.tmp" && mv "${LOG_FILE}.tmp" "$LOG_FILE"
        log "INFO " "Log rotado"
    fi

    find "$TRASH_BASE" -mindepth 1 -maxdepth 1 -type d -mtime +"$TRASH_RETENTION_DAYS" -exec rm -rf {} + 2>/dev/null || true
}

# Une REMOTE con un nombre de archivo ("gdrive:" + "X" -> "gdrive:X"; "gdrive:dir" + "X" -> "gdrive:dir/X").
remote_join_path() {
    local file="$1"
    if [[ "$REMOTE" == *: || "$REMOTE" == */ ]]; then
        printf '%s%s\n' "$REMOTE" "$file"
    else
        printf '%s/%s\n' "$REMOTE" "$file"
    fi
}

# Compara la versión de rclone con el mínimo requerido (1.68).
# Retorna 0 si cumple, 1 si es menor, 2 si no se pudo determinar. Deja la versión en RCLONE_DETECTED_VERSION.
check_rclone_min_version() {
    local ver major rest minor
    ver="$(rclone version 2>/dev/null | head -n 1 | sed -E 's/^rclone v?//')"
    # shellcheck disable=SC2034
    RCLONE_DETECTED_VERSION="$ver"
    major="${ver%%.*}"
    rest="${ver#*.}"
    minor="${rest%%.*}"
    if ! [[ "$major" =~ ^[0-9]+$ && "$minor" =~ ^[0-9]+$ ]]; then
        return 2
    fi
    if (( major < 1 || (major == 1 && minor < 68) )); then
        return 1
    fi
    return 0
}

cmd_status() {
    echo "=== $(tr_msg "Estado del timer" "Timer status") ==="
    systemctl --user status "$TIMER_UNIT" --no-pager || true
    echo
    echo "=== $(tr_msg "Últimas 15 líneas del log" "Last 15 log lines") ($LOG_FILE) ==="
    if [[ -f "$LOG_FILE" ]]; then
        tail -n 15 "$LOG_FILE"
    else
        tr_echo "Aún no existe archivo de log." "Log file does not exist yet."
    fi
}

cmd_pause() {
    systemctl --user stop "$TIMER_UNIT"
    echo "$(tr_msg "Timer pausado" "Timer paused") ($TIMER_UNIT)."
}

cmd_resume() {
    systemctl --user start "$TIMER_UNIT"
    echo "$(tr_msg "Timer reactivado" "Timer resumed") ($TIMER_UNIT)."
}

cmd_logs() {
    if [[ ! -f "$LOG_FILE" ]]; then
        echo "$(tr_msg "No existe el log todavía" "Log file does not exist yet"): $LOG_FILE"
        exit 1
    fi
    tail -F "$LOG_FILE"
}
