# shellcheck shell=bash
# Comandos de sincronización: sync, dry-run, force y resync.

run_bisync_normal() {
    rclone bisync "$LOCAL_DIR" "$REMOTE" \
        "${COMMON_ARGS[@]}" \
        --tpslimit "$TPSLIMIT" --tpslimit-burst "$TPSLIMIT_BURST" \
        --transfers "$TRANSFERS" --checkers "$CHECKERS"
}

run_bisync_resync() {
    log "WARN " "Iniciando --resync."
    rclone bisync "$LOCAL_DIR" "$REMOTE" \
        "${COMMON_ARGS[@]}" \
        --resync \
        --tpslimit 3 --tpslimit-burst 3 --transfers 2 --checkers 4
}

cmd_sync() {
    validate_config
    check_required_commands
    acquire_lock_and_prepare
    preflight_checks true
    build_common_args

    local log_start_line
    log_start_line=$(wc -l < "$LOG_FILE" 2>/dev/null || echo 0)

    local sync_exit=0
    run_bisync_normal || sync_exit=$?

    if [[ $sync_exit -ne 0 ]]; then
        local run_log
        run_log=$(tail -n +"$((log_start_line + 1))" "$LOG_FILE" 2>/dev/null || true)

        if grep -qi "too many deletes" <<< "$run_log"; then
            log "ERROR" "Abortado por seguridad (borrado masivo >50%). NO se auto-restaura."
            notify critical "Google Drive Sync abortado" "Borrado masivo >50% detectado. Usa 'gdrive-sync force' si fue intencional."
            exit 1
        elif grep -qiE "rate_?limit_?exceeded|Error 403|Error 429|Too Many Requests" <<< "$run_log"; then
            log "ERROR" "Límite de cuota de Google API alcanzado (403/429). Se reintentará en la próxima corrida."
            notify normal "Google Drive Sync: límite de cuota" "Reintentará en la próxima corrida. Considera crear tu propio client_id."
            exit 1
        elif grep -qiE "access test failed|RCLONE_TEST" <<< "$run_log"; then
            log "ERROR" "Falló la verificación del centinela RCLONE_TEST (¿falta en el remoto?). No se ejecuta --resync."
            notify critical "Google Drive Sync abortado" "Falló el chequeo de RCLONE_TEST. Verifica que exista en ambos lados."
            exit 1
        elif ! compgen -G "$WORKDIR/*.path1.lst" > /dev/null && ! compgen -G "$WORKDIR/*.path1.lst-err" > /dev/null; then
            log "WARN " "Sin estado previo. Intentando --resync inicial."
            if ! run_bisync_resync; then
                log "ERROR" "--resync inicial también falló."
                notify critical "Google Drive Sync falló" "Falló el --resync inicial. Revisa el log."
                exit 1
            fi
        else
            log "ERROR" "Bisync falló; no se ejecuta --resync automático para evitar duplicar archivos. Revisar el log."
            notify critical "Google Drive Sync falló" "Revisa $LOG_FILE"
            exit 1
        fi
    fi
}

_RESTORE_TIMER=false

restore_timer() {
    if [[ "$_RESTORE_TIMER" == "true" ]]; then
        _RESTORE_TIMER=false
        systemctl --user start "$TIMER_UNIT" 2>/dev/null || true
        echo "Timer reactivado."
    fi
}

cmd_manual_override() {
    local mode="$1"
    local confirm=""

    validate_config
    check_required_commands

    echo "Se pausará el timer y se ejecutará 'rclone bisync --$mode' de $LOCAL_DIR <-> $REMOTE."
    read -r -p "¿Continuar? [y/N]: " confirm
    if [[ ! "$confirm" =~ ^[YySs]$ ]]; then
        echo "Cancelado."
        exit 0
    fi

    if systemctl --user is-active --quiet "$TIMER_UNIT"; then
        _RESTORE_TIMER=true
        trap restore_timer EXIT
        systemctl --user stop "$TIMER_UNIT"
    fi

    acquire_lock_and_prepare true
    preflight_checks true
    build_common_args

    local exit_code=0
    rclone bisync "$LOCAL_DIR" "$REMOTE" \
        "${COMMON_ARGS[@]}" \
        "--$mode" \
        --tpslimit 3 --tpslimit-burst 3 --transfers 2 --checkers 4 || exit_code=$?

    exit "$exit_code"
}

cmd_dry_run() {
    validate_config
    check_required_commands
    acquire_lock_and_prepare
    preflight_checks true
    build_common_args

    local log_start_line
    log_start_line=$(wc -l < "$LOG_FILE" 2>/dev/null || echo 0)

    local exit_code=0
    rclone bisync "$LOCAL_DIR" "$REMOTE" \
        "${COMMON_ARGS[@]}" \
        --dry-run \
        --tpslimit "$TPSLIMIT" --tpslimit-burst "$TPSLIMIT_BURST" \
        --transfers "$TRANSFERS" --checkers "$CHECKERS" || exit_code=$?

    echo "=== Resultado de la simulación (no se modificó ningún archivo) ==="
    tail -n +"$((log_start_line + 1))" "$LOG_FILE" 2>/dev/null || true
    exit "$exit_code"
}
