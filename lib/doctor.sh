# shellcheck shell=bash
# Diagnóstico del entorno. Estrictamente de solo lectura: no modifica archivos locales ni el remoto,
# y nunca imprime credenciales (client_secret, token).

_DOC_FAILS=0
_DOC_WARNS=0

doc_ok()   { echo "  [OK]   $1"; }
doc_warn() { echo "  [WARN] $1"; _DOC_WARNS=$((_DOC_WARNS + 1)); }
doc_fail() { echo "  [FAIL] $1"; _DOC_FAILS=$((_DOC_FAILS + 1)); }

_doctor_dependencies() {
    echo "== $(tr_msg "Dependencias" "Dependencies") =="
    local cmd
    for cmd in flock systemctl; do
        if command -v "$cmd" &>/dev/null; then
            doc_ok "$cmd $(tr_msg "instalado" "installed")"
        else
            doc_fail "$(tr_msg "Falta $cmd (obligatorio)" "Missing $cmd (required)")"
        fi
    done

    if command -v rclone &>/dev/null; then
        local rc=0
        check_rclone_min_version || rc=$?
        case "$rc" in
            0) doc_ok "rclone ${RCLONE_DETECTED_VERSION} (>= 1.68)" ;;
            1) doc_fail "$(tr_msg "rclone ${RCLONE_DETECTED_VERSION} es demasiado antiguo (se requiere >= 1.68). Actualiza: curl https://rclone.org/install.sh | sudo bash" "rclone ${RCLONE_DETECTED_VERSION} is too old (>= 1.68 required). Update: curl https://rclone.org/install.sh | sudo bash")" ;;
            *) doc_warn "$(tr_msg "No se pudo determinar la versión de rclone (${RCLONE_DETECTED_VERSION}); se requiere >= 1.68" "Could not determine rclone version (${RCLONE_DETECTED_VERSION}); >= 1.68 required")" ;;
        esac
    else
        doc_fail "$(tr_msg "Falta rclone (obligatorio)" "Missing rclone (required)")"
    fi

    for cmd in curl notify-send; do
        if command -v "$cmd" &>/dev/null; then
            doc_ok "$cmd instalado"
        else
            doc_warn "$(tr_msg "$cmd no encontrado (opcional: chequeo de red / notificaciones)" "$cmd not found (optional: network check / notifications)")"
        fi
    done
}

_doctor_config() {
    echo "== $(tr_msg "Configuración" "Configuration") =="
    if [[ -f "$CONFIG_FILE" ]]; then
        doc_ok "$(tr_msg "config.conf encontrado" "config.conf found") ($CONFIG_FILE)"
    else
        doc_warn "$(tr_msg "No existe $CONFIG_FILE; se usan valores por defecto" "Missing $CONFIG_FILE; using defaults")"
    fi

    local msg
    # Subshell: validate_config aborta con exit; aquí solo queremos el mensaje, sin logs ni notificaciones.
    # shellcheck disable=SC2329
    if msg="$( ( log() { echo "$2"; }; notify() { :; }; validate_config ) 2>&1 )"; then
        doc_ok "$(tr_msg "Valores de configuración válidos" "Configuration values valid")"
    else
        doc_fail "$(tr_msg "Configuración inválida" "Invalid configuration"): ${msg}"
    fi

    if [[ -f "$FILTER_FILE" ]]; then
        doc_ok "$(tr_msg "Archivo de filtros encontrado" "Filter file found") ($FILTER_FILE)"
    else
        doc_fail "$(tr_msg "No existe el archivo de filtros" "Missing filter file"): $FILTER_FILE"
    fi

    if [[ -d "$LOCAL_DIR" ]]; then
        doc_ok "$(tr_msg "Directorio local existe" "Local directory exists") ($LOCAL_DIR)"
        if [[ -f "$LOCAL_DIR/RCLONE_TEST" ]]; then
            doc_ok "$(tr_msg "Centinela local RCLONE_TEST presente" "Local sentinel RCLONE_TEST present")"
        else
            doc_fail "$(tr_msg "Falta el centinela" "Missing sentinel") $LOCAL_DIR/RCLONE_TEST"
        fi
    else
        doc_fail "$(tr_msg "No existe el directorio local" "Local directory does not exist"): $LOCAL_DIR"
    fi
}

_doctor_remote() {
    echo "== $(tr_msg "Remote de rclone" "rclone remote") =="
    if ! command -v rclone &>/dev/null; then
        doc_warn "$(tr_msg "Se omite la revisión del remote (rclone no disponible)" "Skipping remote check (rclone unavailable)")"
        return
    fi
    if [[ "$REMOTE" != *:* ]]; then
        doc_warn "$(tr_msg "Se omite la revisión del remote (REMOTE inválido: $REMOTE)" "Skipping remote check (invalid REMOTE: $REMOTE)")"
        return
    fi

    local remote_name="${REMOTE%%:*}"
    if ! rclone listremotes 2>/dev/null | grep -qxF "${remote_name}:"; then
        doc_fail "$(tr_msg "El remote ${remote_name}: no existe en rclone (ejecuta gdrive-sync setup)" "Remote ${remote_name}: does not exist in rclone (run gdrive-sync setup)")"
        return
    fi
    doc_ok "$(tr_msg "Remote ${remote_name}: configurado" "Remote ${remote_name}: configured")"

    if rclone config show "$remote_name" 2>/dev/null | grep -qE '^client_id[[:space:]]*=[[:space:]]*[^[:space:]]'; then
        doc_ok "$(tr_msg "Usa un client_id propio" "Using custom client_id")"
    else
        doc_warn "$(tr_msg "Usa el client_id compartido de rclone (propenso a errores 403; crea el tuyo, ver README)" "Using shared rclone client_id (prone to 403 rate limits; create your own, see README)")"
    fi

    if rclone about "${remote_name}:" &>/dev/null; then
        doc_ok "$(tr_msg "Autenticación válida (rclone about responde)" "Authentication valid (rclone about succeeded)")"
    else
        doc_fail "$(tr_msg "rclone about ${remote_name}: falló (autenticación, red o cuota). Prueba rclone config reconnect ${remote_name}:" "rclone about ${remote_name}: failed (auth, network, or quota). Try rclone config reconnect ${remote_name}:")"
    fi

    local listing
    listing="$(rclone lsf "$(remote_join_path "RCLONE_TEST")" 2>/dev/null || true)"
    if grep -qxF "RCLONE_TEST" <<< "$listing"; then
        doc_ok "$(tr_msg "Centinela remoto RCLONE_TEST presente" "Remote sentinel RCLONE_TEST present")"
    else
        doc_fail "$(tr_msg "Falta RCLONE_TEST en el remoto. Súbelo con:" "Missing RCLONE_TEST on remote. Upload with:") rclone copyto \"$LOCAL_DIR/RCLONE_TEST\" \"$(remote_join_path "RCLONE_TEST")\""
    fi
}

_doctor_systemd() {
    echo "== $(tr_msg "systemd y entorno" "systemd & environment") =="
    local unit_dir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
    local unit
    for unit in gdrive-sync.service gdrive-sync.timer; do
        if [[ -f "$unit_dir/$unit" ]]; then
            doc_ok "$(tr_msg "Unidad $unit instalada" "Unit $unit installed")"
        else
            doc_warn "$(tr_msg "Unidad $unit no instalada en $unit_dir (ejecuta ./install.sh)" "Unit $unit not installed in $unit_dir (run ./install.sh)")"
        fi
    done

    if command -v systemctl &>/dev/null; then
        if systemctl --user is-active --quiet "$TIMER_UNIT" 2>/dev/null; then
            doc_ok "$(tr_msg "Timer $TIMER_UNIT activo" "Timer $TIMER_UNIT active")"
        else
            doc_warn "$(tr_msg "Timer $TIMER_UNIT inactivo (systemctl --user enable --now $TIMER_UNIT)" "Timer $TIMER_UNIT inactive (systemctl --user enable --now $TIMER_UNIT)")"
        fi
    fi

    if command -v loginctl &>/dev/null; then
        local linger
        linger="$(loginctl show-user "${USER:-$(id -un)}" -p Linger 2>/dev/null || true)"
        if [[ "$linger" == "Linger=yes" ]]; then
            doc_ok "$(tr_msg "linger habilitado (el timer corre sin sesión abierta)" "linger enabled (timer runs when logged out)")"
        else
            doc_warn "$(tr_msg "linger deshabilitado: el timer solo corre con sesión abierta (sudo loginctl enable-linger \$USER)" "linger disabled: timer only runs while logged in (sudo loginctl enable-linger \$USER)")"
        fi
    fi

    case ":$PATH:" in
        *":$HOME/.local/bin:"*) doc_ok "$HOME/.local/bin $(tr_msg "está en el PATH" "is in PATH")" ;;
        *) doc_warn "$HOME/.local/bin $(tr_msg "no está en el PATH" "is not in PATH")" ;;
    esac
}

cmd_doctor() {
    _DOC_FAILS=0
    _DOC_WARNS=0

    echo "gdrive-sync ${VERSION} — $(tr_msg "diagnóstico" "diagnostics")"
    _doctor_dependencies
    _doctor_config
    _doctor_remote
    _doctor_systemd

    echo
    tr_echo "Resumen: ${_DOC_FAILS} fallos críticos, ${_DOC_WARNS} advertencias." "Summary: ${_DOC_FAILS} critical failures, ${_DOC_WARNS} warnings."
    [[ "$_DOC_FAILS" -eq 0 ]]
}
