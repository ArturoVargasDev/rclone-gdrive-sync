# shellcheck shell=bash
# Menú interactivo (TUI) en terminal. Bash puro, compacto y bilingüe (es/en).
# Cada acción corre en una subshell para que un 'exit' interno no cierre el menú.

_MENU_FILTER_PRESETS=(
    '**/node_modules/**'
    '**/.git/**'
    '**/build/**'
    '**/venv*/**'
    '**/.venv/**'
    '**/__pycache__/**'
)

_MENU_RULE="────────────────────────────────────────────"

_menu_color() { # codigo texto
    if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
        printf '\033[%sm%s\033[0m' "$1" "$2"
    else
        printf '%s' "$2"
    fi
}

_menu_pause() {
    if [[ -t 0 ]]; then
        local _
        echo
        read -r -p "$(tr_msg "Presiona Enter para continuar..." "Press Enter to continue...")" _ || true
    fi
}

_menu_run() { # comando [args...]
    echo
    echo "$_MENU_RULE"
    echo
    ( "$@" ) || true
    _menu_pause
}

_menu_timer_is_active() {
    command -v systemctl &>/dev/null && systemctl --user is-active --quiet "$TIMER_UNIT" 2>/dev/null
}

_menu_timer_label() {
    if _menu_timer_is_active; then
        tr_msg "activo" "active"
    else
        tr_msg "inactivo" "inactive"
    fi
}

_menu_header() {
    echo
    echo "$_MENU_RULE"
    _menu_color "1;36" "  gdrive-sync v${VERSION}"
    echo "  ($(tr_msg "timer" "timer"): $(_menu_timer_label))"
    echo "  $LOCAL_DIR <-> $REMOTE"
    echo "$_MENU_RULE"
    echo
}

_menu_print_options() {
    local timer_opt
    if _menu_timer_is_active; then
        timer_opt="$(tr_msg "Pausar automático" "Pause auto-sync")"
    else
        timer_opt="$(tr_msg "Reanudar automático" "Resume auto-sync")"
    fi

    _menu_color "1;37" "  $(tr_msg "Configuración" "Setup")"; echo
    echo "    1) $(tr_msg "Asistente inicial (setup)" "Setup wizard (setup)")"
    echo "    2) $(tr_msg "Diagnóstico (doctor)" "System check (doctor)")"
    echo

    _menu_color "1;37" "  $(tr_msg "Sincronización" "Sync")"; echo
    echo "    3) $(tr_msg "Sincronizar ahora (sync)" "Sync now (sync)")"
    echo "    4) $(tr_msg "Simular sin cambios (dry-run)" "Dry run (dry-run)")"
    echo "    5) $timer_opt"
    echo "    6) $(tr_msg "Estado y logs (status)" "Status & logs (status)")"
    echo

    _menu_color "1;37" "  $(tr_msg "Archivos" "Files")"; echo
    echo "    7) $(tr_msg "Papelera local (trash)" "Local trash (trash)")"
    echo "    8) $(tr_msg "Exclusiones (filter.txt)" "Exclusions (filter.txt)")"
    echo

    echo "    0) $(tr_msg "Salir" "Exit")"
    echo
}

_menu_toggle_timer() {
    if _menu_timer_is_active; then
        cmd_pause
    else
        cmd_resume
    fi
}

_menu_trash() {
    local choice path
    while true; do
        echo
        echo "$_MENU_RULE"
        _menu_color "1;37" "  $(tr_msg "Papelera local (trash)" "Local trash (trash)")"; echo
        echo
        echo "    1) $(tr_msg "Listar archivos" "List files")"
        echo "    2) $(tr_msg "Restaurar un archivo" "Restore a file")"
        echo
        echo "    0) $(tr_msg "Volver" "Back")"
        echo
        read -r -p "$(tr_msg "Opción: " "Option: ")" choice || return 0
        case "$choice" in
            1)
                echo
                ( cmd_trash list ) || true
                ;;
            2)
                echo
                ( cmd_trash list ) || true
                echo
                read -r -p "$(tr_msg "Ruta a restaurar (AAAA-MM-DD/ruta): " "Path to restore (YYYY-MM-DD/path): ")" path || return 0
                if [[ -n "$path" ]]; then
                    echo
                    ( cmd_trash restore "$path" ) || true
                fi
                ;;
            0|q|Q) return 0 ;;
            *) echo "$(tr_msg "Opción inválida." "Invalid option.")" ;;
        esac
    done
}

_menu_filter_has() { # patron
    [[ -f "$FILTER_FILE" ]] && grep -qxF -- "- $1" "$FILTER_FILE"
}

_menu_filter_toggle() { # patron
    local pattern="$1" tmp="${FILTER_FILE}.tmp.$$"
    if _menu_filter_has "$pattern"; then
        grep -vxF -- "- $pattern" "$FILTER_FILE" > "$tmp" || true
        mv -f "$tmp" "$FILTER_FILE"
        echo
        echo "$(tr_msg "Exclusión desactivada" "Exclusion disabled"): $pattern"
    else
        if [[ -s "$FILTER_FILE" && -n "$(tail -c1 "$FILTER_FILE")" ]]; then
            echo >> "$FILTER_FILE"
        fi
        printf '%s\n' "- $pattern" >> "$FILTER_FILE"
        echo
        echo "$(tr_msg "Exclusión activada" "Exclusion enabled"): $pattern"
    fi
    echo "$(tr_msg "IMPORTANTE: tras cambiar filtros ejecuta 'gdrive-sync resync'." "IMPORTANT: after changing filters run 'gdrive-sync resync'.")"
}

_menu_filters() {
    if [[ ! -f "$FILTER_FILE" ]]; then
        echo
        echo "$(tr_msg "No existe $FILTER_FILE. Ejecuta primero la opción 1." "Missing $FILTER_FILE. Run option 1 first.")"
        return 0
    fi
    local choice i mark
    while true; do
        echo
        echo "$_MENU_RULE"
        _menu_color "1;37" "  $(tr_msg "Exclusiones" "Exclusions") ($FILTER_FILE)"; echo
        echo
        for i in "${!_MENU_FILTER_PRESETS[@]}"; do
            if _menu_filter_has "${_MENU_FILTER_PRESETS[$i]}"; then mark="x"; else mark=" "; fi
            echo "    $((i + 1))) [$mark] ${_MENU_FILTER_PRESETS[$i]}"
        done
        echo
        echo "    0) $(tr_msg "Volver" "Back")"
        echo
        read -r -p "$(tr_msg "Número para alternar: " "Number to toggle: ")" choice || return 0
        case "$choice" in
            0|q|Q) return 0 ;;
            *)
                if [[ "$choice" =~ ^[1-9][0-9]*$ ]] && (( choice <= ${#_MENU_FILTER_PRESETS[@]} )); then
                    _menu_filter_toggle "${_MENU_FILTER_PRESETS[$((choice - 1))]}"
                else
                    echo "$(tr_msg "Opción inválida." "Invalid option.")"
                fi
                ;;
        esac
    done
}

cmd_menu() {
    local choice
    while true; do
        _menu_header
        _menu_print_options
        read -r -p "$(tr_msg "Opción: " "Option: ")" choice || { echo; return 0; }
        case "$choice" in
            1) _menu_run cmd_setup ;;
            2) _menu_run cmd_doctor ;;
            3) _menu_run cmd_sync ;;
            4) _menu_run cmd_dry_run ;;
            5) _menu_run _menu_toggle_timer ;;
            6) _menu_run cmd_status ;;
            7) _menu_trash ;;
            8) _menu_filters ;;
            0|q|Q) return 0 ;;
            "") ;;
            *) echo "$(tr_msg "Opción inválida" "Invalid option"): '$choice'" ;;
        esac
    done
}
