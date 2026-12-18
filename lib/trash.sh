# shellcheck shell=bash
# Gestión de la papelera local (--backup-dir1): listar y restaurar archivos.

cmd_trash_help() {
    if [[ "$GDRIVE_SYNC_LANG" == "es" ]]; then
        cat << 'XEOF'
Uso: gdrive-sync trash <subcomando>

Subcomandos:
  list                          Lista los archivos en la papelera local (por defecto)
  restore <AAAA-MM-DD/ruta> [--force]
                                Restaura un archivo a LOCAL_DIR. Sin --force no sobreescribe
  help                          Muestra esta ayuda
XEOF
    else
        cat << 'XEOF'
Usage: gdrive-sync trash <subcommand>

Subcommands:
  list                          List files in local trash (default)
  restore <YYYY-MM-DD/path> [--force]
                                Restore a file to LOCAL_DIR. Refuses to overwrite without --force
  help                          Show this help
XEOF
    fi
}

_trash_list() {
    if [[ ! -d "$TRASH_BASE" ]] || [[ -z "$(find "$TRASH_BASE" -type f -print -quit 2>/dev/null)" ]]; then
        echo "$(tr_msg "La papelera local está vacía" "Local trash is empty") ($TRASH_BASE)."
        return 0
    fi
    find "$TRASH_BASE" -type f -printf '%P\n' | LC_ALL=C sort
}

_trash_restore() {
    local rel="" force=false arg
    for arg in "$@"; do
        case "$arg" in
            --force) force=true ;;
            *)
                if [[ -n "$rel" ]]; then
                    echo "$(tr_msg "Error: demasiados argumentos." "Error: too many arguments.")" >&2
                    return 1
                fi
                rel="$arg"
                ;;
        esac
    done

    if [[ -z "$rel" ]]; then
        echo "$(tr_msg "Error: indica la ruta a restaurar (ver gdrive-sync trash list)." "Error: specify the path to restore (see gdrive-sync trash list).")" >&2
        return 1
    fi
    if [[ "$rel" == /* || "/$rel/" == */../* || "/$rel/" == */./* || "/$rel/" == *//* ]]; then
        echo "$(tr_msg "Error: ruta inválida (no se permiten rutas absolutas, ., .. ni //)." "Error: invalid path (absolute paths, ., .., and // are not allowed).")" >&2
        return 1
    fi
    if ! [[ "$rel" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}/.+ ]]; then
        echo "$(tr_msg "Error: formato esperado AAAA-MM-DD/ruta/al/archivo." "Error: expected format YYYY-MM-DD/path/to/file.")" >&2
        return 1
    fi

    local src="$TRASH_BASE/$rel"
    if [[ -L "$src" || ! -f "$src" ]]; then
        echo "$(tr_msg "Error: no existe en la papelera:" "Error: not found in trash:") $rel" >&2
        return 1
    fi

    local dest="$LOCAL_DIR/${rel#*/}"
    if [[ ( -e "$dest" || -L "$dest" ) && "$force" != "true" ]]; then
        echo "$(tr_msg "Error: ya existe $dest. Usa --force para sobreescribirlo." "Error: $dest already exists. Use --force to overwrite.")" >&2
        return 1
    fi

    if ! mkdir -p "$(dirname "$dest")"; then
        echo "$(tr_msg "Error: no se pudo crear el directorio destino." "Error: failed to create destination directory.")" >&2
        return 1
    fi
    if ! mv -f -- "$src" "$dest"; then
        echo "$(tr_msg "Error: no se pudo restaurar el archivo." "Error: failed to restore file.")" >&2
        return 1
    fi
    echo "$(tr_msg "Restaurado" "Restored"): $dest"
}

cmd_trash() {
    local sub="${1:-list}"
    [[ $# -gt 0 ]] && shift

    case "$sub" in
        list)
            _trash_list
            ;;
        restore)
            validate_config
            _trash_restore "$@"
            ;;
        help|-h|--help)
            cmd_trash_help
            ;;
        *)
            echo "$(tr_msg "Subcomando desconocido" "Unknown subcommand"): $sub" >&2
            cmd_trash_help >&2
            return 1
            ;;
    esac
}
