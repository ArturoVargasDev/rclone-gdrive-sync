# shellcheck shell=bash
# Diagnóstico del entorno. Estrictamente de solo lectura: no modifica archivos locales ni el remoto,
# y nunca imprime credenciales (client_secret, token).

_DOC_FAILS=0
_DOC_WARNS=0

doc_ok()   { echo "  [OK]   $1"; }
doc_warn() { echo "  [WARN] $1"; _DOC_WARNS=$((_DOC_WARNS + 1)); }
doc_fail() { echo "  [FAIL] $1"; _DOC_FAILS=$((_DOC_FAILS + 1)); }

_doctor_dependencies() {
    echo "== Dependencias =="
    local cmd
    for cmd in flock systemctl; do
        if command -v "$cmd" &>/dev/null; then
            doc_ok "$cmd instalado"
        else
            doc_fail "Falta '$cmd' (obligatorio)"
        fi
    done

    if command -v rclone &>/dev/null; then
        local rc=0
        check_rclone_min_version || rc=$?
        case "$rc" in
            0) doc_ok "rclone ${RCLONE_DETECTED_VERSION} (>= 1.68)" ;;
            1) doc_fail "rclone ${RCLONE_DETECTED_VERSION} es demasiado antiguo (se requiere >= 1.68). Actualiza: curl https://rclone.org/install.sh | sudo bash" ;;
            *) doc_warn "No se pudo determinar la versión de rclone ('${RCLONE_DETECTED_VERSION}'); se requiere >= 1.68" ;;
        esac
    else
        doc_fail "Falta 'rclone' (obligatorio)"
    fi

    for cmd in curl notify-send; do
        if command -v "$cmd" &>/dev/null; then
            doc_ok "$cmd instalado"
        else
            doc_warn "'$cmd' no encontrado (opcional: chequeo de red / notificaciones)"
        fi
    done
}

_doctor_config() {
    echo "== Configuración =="
    if [[ -f "$CONFIG_FILE" ]]; then
        doc_ok "config.conf encontrado ($CONFIG_FILE)"
    else
        doc_warn "No existe $CONFIG_FILE; se usan valores por defecto"
    fi

    local msg
    # Subshell: validate_config aborta con exit; aquí solo queremos el mensaje, sin logs ni notificaciones.
    if msg="$( ( log() { echo "$2"; }; notify() { :; }; validate_config ) 2>&1 )"; then
        doc_ok "Valores de configuración válidos"
    else
        doc_fail "Configuración inválida: ${msg}"
    fi

    if [[ -f "$FILTER_FILE" ]]; then
        doc_ok "Archivo de filtros encontrado ($FILTER_FILE)"
    else
        doc_fail "No existe el archivo de filtros: $FILTER_FILE"
    fi

    if [[ -d "$LOCAL_DIR" ]]; then
        doc_ok "Directorio local existe ($LOCAL_DIR)"
        if [[ -f "$LOCAL_DIR/RCLONE_TEST" ]]; then
            doc_ok "Centinela local RCLONE_TEST presente"
        else
            doc_fail "Falta el centinela $LOCAL_DIR/RCLONE_TEST"
        fi
    else
        doc_fail "No existe el directorio local: $LOCAL_DIR"
    fi
}

_doctor_remote() {
    echo "== Remote de rclone =="
    if ! command -v rclone &>/dev/null; then
        doc_warn "Se omite la revisión del remote (rclone no disponible)"
        return
    fi
    if [[ "$REMOTE" != *:* ]]; then
        doc_warn "Se omite la revisión del remote (REMOTE inválido: '$REMOTE')"
        return
    fi

    local remote_name="${REMOTE%%:*}"
    if ! rclone listremotes 2>/dev/null | grep -qxF "${remote_name}:"; then
        doc_fail "El remote '${remote_name}:' no existe en rclone (ejecuta 'rclone config')"
        return
    fi
    doc_ok "Remote '${remote_name}:' configurado"

    if rclone config show "$remote_name" 2>/dev/null | grep -qE '^client_id[[:space:]]*=[[:space:]]*[^[:space:]]'; then
        doc_ok "Usa un client_id propio"
    else
        doc_warn "Usa el client_id compartido de rclone (propenso a errores 403; crea el tuyo, ver README)"
    fi

    if rclone about "${remote_name}:" &>/dev/null; then
        doc_ok "Autenticación válida (rclone about responde)"
    else
        doc_fail "rclone about '${remote_name}:' falló (autenticación, red o cuota). Prueba 'rclone config reconnect ${remote_name}:'"
    fi

    local listing
    listing="$(rclone lsf "$(remote_join_path "RCLONE_TEST")" 2>/dev/null || true)"
    if grep -qxF "RCLONE_TEST" <<< "$listing"; then
        doc_ok "Centinela remoto RCLONE_TEST presente"
    else
        doc_fail "Falta RCLONE_TEST en el remoto. Súbelo con: rclone copyto \"$LOCAL_DIR/RCLONE_TEST\" \"$(remote_join_path "RCLONE_TEST")\""
    fi
}

_doctor_systemd() {
    echo "== systemd y entorno =="
    local unit_dir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
    local unit
    for unit in gdrive-sync.service gdrive-sync.timer; do
        if [[ -f "$unit_dir/$unit" ]]; then
            doc_ok "Unidad $unit instalada"
        else
            doc_warn "Unidad $unit no instalada en $unit_dir (ejecuta ./install.sh)"
        fi
    done

    if command -v systemctl &>/dev/null; then
        if systemctl --user is-active --quiet "$TIMER_UNIT" 2>/dev/null; then
            doc_ok "Timer $TIMER_UNIT activo"
        else
            doc_warn "Timer $TIMER_UNIT inactivo (systemctl --user enable --now $TIMER_UNIT)"
        fi
    fi

    if command -v loginctl &>/dev/null; then
        local linger
        linger="$(loginctl show-user "${USER:-$(id -un)}" -p Linger 2>/dev/null || true)"
        if [[ "$linger" == "Linger=yes" ]]; then
            doc_ok "linger habilitado (el timer corre sin sesión abierta)"
        else
            doc_warn "linger deshabilitado: el timer solo corre con sesión abierta (sudo loginctl enable-linger \"\$USER\")"
        fi
    fi

    case ":$PATH:" in
        *":$HOME/.local/bin:"*) doc_ok "$HOME/.local/bin está en el PATH" ;;
        *) doc_warn "$HOME/.local/bin no está en el PATH" ;;
    esac
}

cmd_doctor() {
    _DOC_FAILS=0
    _DOC_WARNS=0

    echo "gdrive-sync ${VERSION} — diagnóstico"
    _doctor_dependencies
    _doctor_config
    _doctor_remote
    _doctor_systemd

    echo
    echo "Resumen: ${_DOC_FAILS} fallos críticos, ${_DOC_WARNS} advertencias."
    [[ "$_DOC_FAILS" -eq 0 ]]
}
