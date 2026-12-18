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
            log "ERROR" "$(tr_msg "Abortado por seguridad (borrado masivo >50%). NO se auto-restaura." "Aborted for safety (mass delete >50%). Will NOT auto-restore.")"
            notify critical "$(tr_msg "Google Drive Sync abortado" "Google Drive Sync aborted")" "$(tr_msg "Borrado masivo >50% detectado. Usa gdrive-sync force si fue intencional." "Mass delete >50% detected. Run gdrive-sync force if intentional.")"
            exit 1
        elif grep -qiE "rate_?limit_?exceeded|Error 403|Error 429|Too Many Requests" <<< "$run_log"; then
            log "ERROR" "$(tr_msg "Límite de cuota de Google API alcanzado (403/429). Se reintentará en la próxima corrida." "Google API rate limit reached (403/429). Will retry on next run.")"
            notify normal "$(tr_msg "Google Drive Sync: límite de cuota" "Google Drive Sync: rate limit")" "$(tr_msg "Reintentará en la próxima corrida. Considera crear tu propio client_id." "Will retry on next run. Consider creating your own client_id.")"
            exit 1
        elif grep -qiE "access test failed|RCLONE_TEST" <<< "$run_log"; then
            log "ERROR" "$(tr_msg "Falló la verificación del centinela RCLONE_TEST (¿falta en el remoto?). No se ejecuta --resync." "RCLONE_TEST sentinel check failed (missing on remote?). Skipping --resync.")"
            notify critical "$(tr_msg "Google Drive Sync abortado" "Google Drive Sync aborted")" "$(tr_msg "Falló el chequeo de RCLONE_TEST. Verifica que exista en ambos lados." "RCLONE_TEST check failed. Ensure it exists on both sides.")"
            exit 1
        elif ! compgen -G "$WORKDIR/*.path1.lst" > /dev/null && ! compgen -G "$WORKDIR/*.path1.lst-err" > /dev/null; then
            log "WARN " "$(tr_msg "Sin estado previo. Intentando --resync inicial." "No prior state found. Running initial --resync.")"
            if ! run_bisync_resync; then
                log "ERROR" "$(tr_msg "--resync inicial también falló." "Initial --resync also failed.")"
                notify critical "$(tr_msg "Google Drive Sync falló" "Google Drive Sync failed")" "$(tr_msg "Falló el --resync inicial. Revisa el log." "Initial --resync failed. Check the log.")"
                exit 1
            fi
        else
            log "ERROR" "$(tr_msg "Bisync falló; no se ejecuta --resync automático para evitar duplicar archivos. Revisar el log." "Bisync failed; skipping automatic --resync to avoid duplicates. Check the log.")"
            notify critical "$(tr_msg "Google Drive Sync falló" "Google Drive Sync failed")" "$(tr_msg "Revisa" "Check") $LOG_FILE"
            exit 1
        fi
    fi
}

_RESTORE_TIMER=false

restore_timer() {
    if [[ "$_RESTORE_TIMER" == "true" ]]; then
        _RESTORE_TIMER=false
        systemctl --user start "$TIMER_UNIT" 2>/dev/null || true
        echo "$(tr_msg "Timer reactivado." "Timer resumed.")"
    fi
}

cmd_manual_override() {
    local mode="$1"
    local confirm=""

    validate_config
    check_required_commands

    echo "$(tr_msg "Se pausará el timer y se ejecutará rclone bisync --$mode de" "Timer will be paused and rclone bisync --$mode will run for") $LOCAL_DIR <-> $REMOTE."
    read -r -p "$(tr_msg "¿Continuar? [s/N]: " "Continue? [y/N]: ")" confirm
    if [[ ! "$confirm" =~ ^[YySs]$ ]]; then
        echo "$(tr_msg "Cancelado." "Cancelled.")"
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

    echo "=== $(tr_msg "Resultado de la simulación (no se modificó ningún archivo)" "Dry run result (no files were modified)") ==="
    tail -n +"$((log_start_line + 1))" "$LOG_FILE" 2>/dev/null || true
    exit "$exit_code"
}
